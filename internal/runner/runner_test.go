package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rectcircle/gemini-desktop-acp/internal/ax"
	"github.com/rectcircle/gemini-desktop-acp/internal/lock"
	"github.com/rectcircle/gemini-desktop-acp/internal/mcpserver"
	"github.com/rectcircle/gemini-desktop-acp/internal/pool"
	"github.com/rectcircle/gemini-desktop-acp/internal/takeover"
)

type mockDriver struct {
	polls                atomic.Int32
	writeResultMD        bool
	failFirstMCPThenPass bool
	failContinueNotFound bool
	continueCalls        atomic.Int32
	dispatchCalls        atomic.Int32
	replyText            string
	dispatchedConv       string
	lastPrompt           string
	lastMountDir         string
	stopped              atomic.Bool
	simulateBgConv       bool
	bgInspectCount       atomic.Int32
}

func (m *mockDriver) Check(ctx context.Context) (*ax.Result, error) {
	return &ax.Result{OK: true, AccessibilityOK: true, GeminiRunning: true}, nil
}
func (m *mockDriver) ListConvs(ctx context.Context) (*ax.Result, error) {
	return &ax.Result{OK: true}, nil
}
func (m *mockDriver) Dispatch(ctx context.Context, convID string, prompt string, taskMode bool, mountDir string) (*ax.Result, error) {
	n := m.dispatchCalls.Add(1)
	m.lastPrompt = prompt
	m.lastMountDir = mountDir
	if m.writeResultMD && !m.failFirstMCPThenPass {
		// Extract absolute result.md path from prompt and write simulated Gemini output.
		re := regexp.MustCompile(`(/[^\s（]+result\.md)`)
		if match := re.FindStringSubmatch(prompt); len(match) > 1 {
			_ = os.WriteFile(match[1], []byte("# Done\nResult from Gemini Task mode"), 0o644)
		}
	}
	cid := convID
	if cid == "" {
		cid = fmt.Sprintf("sidebar.conversation.mock-%d", n)
	}
	m.dispatchedConv = cid
	return &ax.Result{OK: true, ConvID: cid, Submitted: true}, nil
}
func (m *mockDriver) ContinueConv(ctx context.Context, convID string, prompt string) (*ax.Result, error) {
	m.continueCalls.Add(1)
	if m.failContinueNotFound {
		return &ax.Result{OK: false, Code: 13, Error: "conversation not found in sidebar", ConvID: convID}, fmt.Errorf("ax helper continue-conv error (code=13): conversation not found in sidebar")
	}
	m.lastPrompt = prompt
	if m.writeResultMD {
		re := regexp.MustCompile(`(/[^\s（]+result\.md)`)
		if match := re.FindStringSubmatch(prompt); len(match) > 1 {
			_ = os.WriteFile(match[1], []byte("# Recovered\nResult after MCP auto-retry"), 0o644)
		}
	}
	return &ax.Result{OK: true, ConvID: convID, Submitted: true}, nil
}
func (m *mockDriver) ConvStatus(ctx context.Context, convID string, autoApprove bool, selectIfNeeded bool) (*ax.Result, error) {
	if selectIfNeeded {
		m.bgInspectCount.Add(1)
		return &ax.Result{
			OK:            true,
			ActiveConvID:  convID,
			IsRunning:     false,
			AllowClicked:  autoApprove,
			ProgressSteps: []string{"背景巡检已自动允许目录访问"},
		}, nil
	}
	n := m.polls.Add(1)
	if m.simulateBgConv {
		if m.bgInspectCount.Load() == 0 {
			return &ax.Result{
				OK:           true,
				ActiveConvID: "sidebar.conversation.other-task",
				IsRunning:    true,
				SidebarBusy:  true,
			}, nil
		}
		return &ax.Result{OK: true, ActiveConvID: convID, IsRunning: false}, nil
	}
	if n == 1 {
		return &ax.Result{
			OK:            true,
			ActiveConvID:  convID,
			IsRunning:     true,
			HasStopButton: true,
			AllowClicked:  autoApprove,
			ProgressSteps: []string{"正在深入思考", "连接项目工作目录以写入结果文件"},
		}, nil
	}
	if n == 2 {
		return &ax.Result{
			OK:            true,
			ActiveConvID:  convID,
			IsRunning:     false,
			ProgressSteps: []string{"正在深入思考", "将最终回复写入结果文件"},
		}, nil
	}
	return &ax.Result{OK: true, ActiveConvID: convID, IsRunning: false, HasStopButton: false}, nil
}
func (m *mockDriver) StopConv(ctx context.Context, convID string) (*ax.Result, error) {
	m.stopped.Store(true)
	return &ax.Result{OK: true, Stopped: true}, nil
}
func (m *mockDriver) ReadModel(ctx context.Context) (*ax.Result, error) {
	return &ax.Result{OK: true, Model: "Gemini Auto"}, nil
}
func (m *mockDriver) ListModels(ctx context.Context) (*ax.Result, error) {
	return &ax.Result{OK: true, Models: []ax.ModelItem{
		{ID: "gemini-4-neon", Name: "4 Neon · 更深入的分析"},
		{ID: "gemini-4-hydrogen", Name: "4 Hydrogen · 日常帮助"},
	}}, nil
}
func (m *mockDriver) SwitchModel(ctx context.Context, targetModel string) (*ax.Result, error) {
	return &ax.Result{OK: true, Model: targetModel}, nil
}
func (m *mockDriver) ReadReply(ctx context.Context, convID string) (*ax.Result, error) {
	return &ax.Result{OK: true, ReplyText: m.replyText, CopyCount: 1}, nil
}

func TestRunnerTaskModeResultMD(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &mockDriver{writeResultMD: true}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.HubDir = t.TempDir()
	cfg.PreferredTool = "@desktop-commander"
	r := New(drv, st, cfg)

	cwd := t.TempDir()
	var statuses []string
	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-task",
		Cwd:       cwd,
		Mode:      ModeTask,
		Prompt:    "Analyze repo structure",
		OnStatus: func(s string) {
			statuses = append(statuses, s)
		},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if resp.Source != "result.md" {
		t.Fatalf("expected source result.md, got %s", resp.Source)
	}
	if !strings.HasPrefix(resp.ResultFile, cfg.HubDir) {
		t.Fatalf("expected result.md inside dedicated HubDir %s, got %s", cfg.HubDir, resp.ResultFile)
	}
	if _, statErr := os.Stat(cwd + "/.gemini-task"); !os.IsNotExist(statErr) {
		t.Fatalf("expected project cwd not to be polluted with .gemini-task")
	}
	if !strings.Contains(drv.lastPrompt, "`DONE`") {
		t.Fatalf("expected concise DONE instruction in task prompt, got: %s", drv.lastPrompt)
	}
	if !strings.Contains(resp.Text, "Result from Gemini Task mode") {
		t.Fatalf("unexpected text: %s", resp.Text)
	}
	if resp.ConvID != "sidebar.conversation.mock-1" {
		t.Fatalf("unexpected convID: %s", resp.ConvID)
	}
	if !strings.Contains(drv.lastPrompt, "@desktop-commander") {
		t.Fatalf("expected @desktop-commander instruction in task prompt, got: %s", drv.lastPrompt)
	}
	if drv.lastMountDir != "" {
		t.Fatalf("expected empty mountDir (no folder-picker popover) when PreferredTool is set and no attachments, got %q", drv.lastMountDir)
	}
	// Verify deduplicated progress steps were streamed via OnStatus.
	thinkingCount := 0
	sawWriteStep := false
	for _, s := range statuses {
		if s == "• 正在深入思考" {
			thinkingCount++
		}
		if s == "• 将最终回复写入结果文件" {
			sawWriteStep = true
		}
	}
	if thinkingCount != 1 || !sawWriteStep {
		t.Fatalf("expected deduped progress steps (thinkingCount=%d, sawWriteStep=%v), got: %v", thinkingCount, sawWriteStep, statuses)
	}
}

func TestRunnerBackgroundInspectAutoApprove(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &mockDriver{writeResultMD: true, simulateBgConv: true}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.BgInspectInterval = 25 * time.Millisecond
	r := New(drv, st, cfg)

	var statuses []string
	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-bg",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    "Parallel background task",
		OnStatus: func(s string) {
			statuses = append(statuses, s)
		},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if resp.Source != "result.md" {
		t.Fatalf("expected result.md, got %s", resp.Source)
	}
	if drv.bgInspectCount.Load() != 1 {
		t.Fatalf("expected 1 background inspection switch, got %d", drv.bgInspectCount.Load())
	}
	joined := strings.Join(statuses, "\n")
	if !strings.Contains(joined, "背景巡检已自动允许目录访问") {
		t.Fatalf("expected background inspection progress step, got: %s", joined)
	}
}

func TestRunnerAskModeFallbackCopyButton(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &mockDriver{writeResultMD: false, replyText: "Answer via copy-button"}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	r := New(drv, st, cfg)

	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-ask",
		Cwd:       t.TempDir(),
		Mode:      ModeAsk,
		Prompt:    "Hello Gemini",
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if resp.Source != "copy-button" || resp.Text != "Answer via copy-button" {
		t.Fatalf("unexpected resp: %+v", resp)
	}
}

func TestRunnerAutoRetryOnMCPUnavailable(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &mockDriver{
		writeResultMD:        true,
		failFirstMCPThenPass: true,
		replyText:            "[MCP_UNAVAILABLE: @desktop-commander]",
	}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.PreferredTool = "@desktop-commander"
	r := New(drv, st, cfg)

	var statuses []string
	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-mcp-retry",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    "Check repo status",
		OnStatus: func(s string) {
			statuses = append(statuses, s)
		},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if resp.Source != "result.md" || !strings.Contains(resp.Text, "Result after MCP auto-retry") {
		t.Fatalf("expected recovered result.md response, got: %+v", resp)
	}
	if drv.continueCalls.Load() != 1 {
		t.Fatalf("expected 1 automatic ContinueConv retry, got %d", drv.continueCalls.Load())
	}
	if !strings.Contains(strings.Join(statuses, "\n"), "自动重试一次") {
		t.Fatalf("expected retry notice in statuses, got: %v", statuses)
	}
}

func TestRunnerOffloadsPriorHandoffContextToFile(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &mockDriver{writeResultMD: true}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	r := New(drv, st, cfg)

	handoffPrompt := "## 待办\n执行 veneer plugin install\n\n[End of prior conversation context. Respond to the user’s message below.]\n\n上面我们做了啥？"
	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-handoff",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    handoffPrompt,
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if resp.Source != "result.md" {
		t.Fatalf("expected result.md, got %s", resp.Source)
	}
	if strings.Contains(drv.lastPrompt, "veneer plugin install") {
		t.Fatalf("expected prior context to be offloaded out of dispatched prompt, got: %s", drv.lastPrompt)
	}
	if !strings.Contains(drv.lastPrompt, "prior_context.md") || !strings.Contains(drv.lastPrompt, "上面我们做了啥？") {
		t.Fatalf("expected prior_context.md reference and current user question in prompt, got: %s", drv.lastPrompt)
	}
	priorFile := strings.TrimSuffix(resp.ResultFile, "result.md") + "prior_context.md"
	data, err := os.ReadFile(priorFile)
	if err != nil {
		t.Fatalf("read prior_context.md: %v", err)
	}
	if !strings.Contains(string(data), "veneer plugin install") {
		t.Fatalf("expected prior transcript inside prior_context.md, got: %s", string(data))
	}

	// Also verify Orca's Native Chat switch-agent marker ("Use the current user message for instructions.").
	nativeSwitchPrompt := "The saved chat history below provides context for the new user message that follows it.\nRecent saved chat context:\n````text\nold stuff\n````\nUse the current user message for instructions.\n\n总结一下上面的改动"
	prior, cur, ok := splitPriorContext(nativeSwitchPrompt)
	if !ok || !strings.Contains(prior, "old stuff") || cur != "总结一下上面的改动" {
		t.Fatalf("unexpected splitPriorContext result: ok=%v prior=%q cur=%q", ok, prior, cur)
	}
}

func TestRunnerRecreatesDeletedConvWithLocalTranscript(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &mockDriver{writeResultMD: true}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	r := New(drv, st, cfg)
	cwd := t.TempDir()

	// Turn 1: establishes conversation and saves local transcript.
	resp1, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-recreate",
		Cwd:       cwd,
		Mode:      ModeTask,
		Prompt:    "First turn secret token: ALPHA_999",
	})
	if err != nil {
		t.Fatalf("Turn 1 RunTurn: %v", err)
	}
	if resp1.ConvID != "sidebar.conversation.mock-1" {
		t.Fatalf("unexpected turn 1 convID: %s", resp1.ConvID)
	}

	// Turn 2: simulate user deleted mock-1 in Gemini.app sidebar (ContinueConv returns code=13).
	drv.failContinueNotFound = true
	var statuses []string
	resp2, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-recreate",
		ConvID:    resp1.ConvID,
		Cwd:       cwd,
		Mode:      ModeTask,
		Prompt:    "What was the secret token?",
		OnStatus: func(s string) {
			statuses = append(statuses, s)
		},
	})
	if err != nil {
		t.Fatalf("Turn 2 RunTurn: %v", err)
	}
	if resp2.ConvID != "sidebar.conversation.mock-2" {
		t.Fatalf("expected recreated convID mock-2, got %s", resp2.ConvID)
	}
	if !strings.Contains(drv.lastPrompt, "prior_context.md") {
		t.Fatalf("expected prior_context.md in recreated prompt, got: %s", drv.lastPrompt)
	}
	priorFile := strings.TrimSuffix(resp2.ResultFile, "result.md") + "prior_context.md"
	data, err := os.ReadFile(priorFile)
	if err != nil {
		t.Fatalf("read recreated prior_context.md: %v", err)
	}
	if !strings.Contains(string(data), "ALPHA_999") || !strings.Contains(string(data), "Result from Gemini Task mode") {
		t.Fatalf("expected turn 1 history in prior_context.md, got: %s", string(data))
	}
	if !strings.Contains(strings.Join(statuses, "\n"), "被删除") {
		t.Fatalf("expected deletion recovery notice in statuses, got: %v", statuses)
	}
}

func TestRunnerSavesImageAndAudioAttachments(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &mockDriver{writeResultMD: true}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.HubDir = t.TempDir()
	r := New(drv, st, cfg)
	cwd := t.TempDir()

	// 1x1 transparent PNG in base64 + dummy wav bytes
	pngB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	wavB64 := "UklGRiQAAABXQVZFZm10IBAAAAABAAEAESsAACJWAAACABAAZGF0YQAAAAA="

	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-mm",
		Cwd:       cwd,
		Mode:      ModeTask,
		Prompt:    "帮我看看这张图",
		Attachments: []Attachment{
			{Kind: "image", MimeType: "image/png", Data: pngB64},
			{Kind: "audio", MimeType: "audio/wav", Data: wavB64},
		},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if !strings.Contains(drv.lastPrompt, "image-1.png") || !strings.Contains(drv.lastPrompt, "audio-2.wav") {
		t.Fatalf("expected saved attachment paths in prompt, got: %s", drv.lastPrompt)
	}
	if !strings.Contains(drv.lastPrompt, "view_file") {
		t.Fatalf("expected native view_file instruction for multimodal attachments, got: %s", drv.lastPrompt)
	}
	if drv.lastMountDir != cfg.HubDir {
		t.Fatalf("expected HubDir mounted when multimodal attachments are present, got %q", drv.lastMountDir)
	}
	attachDir := strings.TrimSuffix(resp.ResultFile, "result.md") + "attachments"
	if info, err := os.Stat(attachDir + "/image-1.png"); err != nil || info.Size() == 0 {
		t.Fatalf("expected saved image-1.png, err=%v", err)
	}
	if info, err := os.Stat(attachDir + "/audio-2.wav"); err != nil || info.Size() == 0 {
		t.Fatalf("expected saved audio-2.wav, err=%v", err)
	}
}

func TestRunnerSkipsFolderPickerForNativeGeminiUserHubDir(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &mockDriver{writeResultMD: true}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	// Simulate Gemini.app's built-in ~/.gemini/users/user1 writable workspace.
	nativeHub := filepath.Join(t.TempDir(), ".gemini", "users", "user1", "gemini-desktop-acp-hub")
	cfg.HubDir = nativeHub
	r := New(drv, st, cfg)

	pngB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	_, err = r.RunTurn(context.Background(), Request{
		SessionID: "sess-native-hub",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    "看下这张图",
		Attachments: []Attachment{
			{Kind: "image", MimeType: "image/png", Data: pngB64},
		},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if drv.lastMountDir != "" {
		t.Fatalf("expected empty mountDir for native ~/.gemini/users hub even with images, got %q", drv.lastMountDir)
	}
}

func TestRunnerDoneReplyRetriesLateResultMD(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	hubDir := t.TempDir()
	drv := &mockDriver{
		writeResultMD: false,
		replyText:     "DONE",
	}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.HubDir = hubDir
	r := New(drv, st, cfg)
	r.resultRetryCount = 3
	r.resultRetryInterval = 25 * time.Millisecond

	// Simulate late disk flush: write result.md shortly after DONE is returned.
	var expectedPath string
	doneWrite := make(chan struct{})
	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-late-flush",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    "check late flush",
		OnStatus: func(s string) {
			if strings.Contains(s, "retrying read (1/3)") && expectedPath == "" {
				re := regexp.MustCompile(`(/[^\s（]+result\.md)`)
				if match := re.FindStringSubmatch(drv.lastPrompt); len(match) > 1 {
					expectedPath = match[1]
					_ = os.WriteFile(expectedPath, []byte("# Late Flush\nFull body landed on retry"), 0o644)
					close(doneWrite)
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	select {
	case <-doneWrite:
	default:
		t.Fatalf("expected retry callback to trigger late write")
	}
	if resp.Source != "result.md" {
		t.Fatalf("expected Source=result.md after retry, got %q (text=%q)", resp.Source, resp.Text)
	}
	if !strings.Contains(resp.Text, "Full body landed on retry") {
		t.Fatalf("expected recovered result.md content, got %q", resp.Text)
	}
}

func TestRunnerDoneReplyRecoversHallucinatedSplicedTaskID(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	hubDir := t.TempDir()
	tasksRoot := filepath.Join(hubDir, "tasks")

	// Simulate a concurrent other session's legitimate task dir (with .task-owner).
	otherDir := filepath.Join(tasksRoot, "t-other1111111")
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(otherDir, taskOwnerMarkerFile), []byte("sess-other-concurrent"), 0o600)
	_ = os.WriteFile(filepath.Join(otherDir, "result.md"), []byte("OTHER SESSION SECRET"), 0o644)

	drv := &mockDriver{
		writeResultMD: false,
		replyText:     "`DONE`",
	}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.HubDir = hubDir
	r := New(drv, st, cfg)
	r.resultRetryCount = 2
	r.resultRetryInterval = 10 * time.Millisecond

	splicedWritten := false
	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-spliced",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    "test spliced task id recovery",
		OnStatus: func(s string) {
			if !splicedWritten && strings.Contains(s, "Waiting for Gemini.app response") {
				re := regexp.MustCompile(`(/[^\s（]+/(t-[0-9a-f]+)/result\.md)`)
				if match := re.FindStringSubmatch(drv.lastPrompt); len(match) > 2 {
					splicedWritten = true
					actualID := match[2]
					// Splice prefix of current task ID with suffix "49dc" (exact 2026-12-29 incident!).
					splicedID := actualID[:len(actualID)-4] + "49dc"
					if splicedID == actualID {
						splicedID = actualID[:len(actualID)-4] + "9999"
					}
					splicedDir := filepath.Join(tasksRoot, splicedID)
					_ = os.MkdirAll(splicedDir, 0o755)
					_ = os.WriteFile(filepath.Join(splicedDir, "result.md"), []byte("# Spliced Recovery\nReal answer written to spliced dir"), 0o644)
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if resp.Source != "result.md" {
		t.Fatalf("expected Source=result.md from sibling recovery, got %q (text=%q)", resp.Source, resp.Text)
	}
	if !strings.Contains(resp.Text, "Real answer written to spliced dir") {
		t.Fatalf("expected spliced result.md content, got %q", resp.Text)
	}
	if strings.Contains(resp.Text, "OTHER SESSION SECRET") {
		t.Fatalf("MUST NOT leak another concurrent session's result.md")
	}
}

func TestRunnerDoneReplyNeverStealsOtherSessionAndWarnsWhenMissing(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	hubDir := t.TempDir()
	tasksRoot := filepath.Join(hubDir, "tasks")

	// Only another concurrent session wrote a result.md during this turn.
	otherDir := filepath.Join(tasksRoot, "t-other2222222")
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(otherDir, taskOwnerMarkerFile), []byte("sess-other"), 0o600)
	_ = os.WriteFile(filepath.Join(otherDir, "result.md"), []byte("OTHER SESSION DATA"), 0o644)

	drv := &mockDriver{
		writeResultMD: false,
		replyText:     "DONE",
	}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.HubDir = hubDir
	r := New(drv, st, cfg)
	r.resultRetryCount = 2
	r.resultRetryInterval = 10 * time.Millisecond

	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-isolated",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    "test missing result warning",
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if resp.Source != "copy-button" {
		t.Fatalf("expected fallback Source=copy-button when result.md is truly missing, got %q", resp.Source)
	}
	if strings.Contains(resp.Text, "OTHER SESSION DATA") {
		t.Fatalf("MUST NOT steal another session's result.md")
	}
	if resp.Text == "DONE" || !strings.Contains(resp.Text, "result.md") || !strings.Contains(resp.Text, resp.ResultFile) {
		t.Fatalf("expected diagnostic warning with expected resultFile path instead of bare DONE, got: %q", resp.Text)
	}
}

type staleProgressDriver struct {
	mockDriver
	pollSeq atomic.Int32
}

func (d *staleProgressDriver) ConvStatus(ctx context.Context, convID string, autoApprove bool, selectIfNeeded bool) (*ax.Result, error) {
	if selectIfNeeded {
		return &ax.Result{
			OK:           true,
			ActiveConvID: "sidebar.conversation.other-task",
			IsRunning:    false,
		}, nil
	}
	switch d.pollSeq.Add(1) {
	case 1:
		// Empty ActiveConvID with foreign progress steps -> MUST be ignored.
		return &ax.Result{
			OK:            true,
			ActiveConvID:  "",
			IsRunning:     true,
			SidebarBusy:   true,
			AllowClicked:  true,
			ProgressSteps: []string{"FOREIGN_STEP_EMPTY_ACTIVE"},
		}, nil
	case 2:
		// Mismatched ActiveConvID with foreign progress steps -> MUST be ignored.
		return &ax.Result{
			OK:            true,
			ActiveConvID:  "sidebar.conversation.other-task",
			IsRunning:     true,
			SidebarBusy:   true,
			ProgressSteps: []string{"FOREIGN_STEP_OTHER_CONV"},
		}, nil
	case 3:
		// Matching ActiveConvID -> MUST be emitted.
		return &ax.Result{
			OK:            true,
			ActiveConvID:  convID,
			IsRunning:     true,
			HasStopButton: true,
			ProgressSteps: []string{"OWN_STEP_VALID"},
		}, nil
	default:
		return &ax.Result{OK: true, ActiveConvID: convID, IsRunning: false}, nil
	}
}

func TestRunnerIgnoresProgressWhenActiveConvEmptyOrMismatched(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &staleProgressDriver{
		mockDriver: mockDriver{writeResultMD: true},
	}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.BgInspectInterval = time.Hour
	cfg.HubDir = t.TempDir()

	r := New(drv, st, cfg)
	var statuses []string
	resp, err := r.RunTurn(context.Background(), Request{
		SessionID: "sess-progress-filter",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    "check isolation",
		OnStatus: func(s string) {
			statuses = append(statuses, s)
		},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if resp.Source != "result.md" {
		t.Fatalf("expected result.md, got %q", resp.Source)
	}
	joined := strings.Join(statuses, "\n")
	if strings.Contains(joined, "FOREIGN_STEP_EMPTY_ACTIVE") || strings.Contains(joined, "FOREIGN_STEP_OTHER_CONV") {
		t.Fatalf("foreign progress steps leaked into OnStatus:\n%s", joined)
	}
	if strings.Contains(joined, "Auto-approved Gemini.app tool confirmation card.") {
		t.Fatalf("foreign AllowClicked notification leaked when ActiveConvID was empty:\n%s", joined)
	}
	if !strings.Contains(joined, "OWN_STEP_VALID") {
		t.Fatalf("expected own valid progress step to be emitted, got:\n%s", joined)
	}
}

type alwaysMCPUnavailableDriver struct {
	mockDriver
	writeToResultFile bool
}

func (d *alwaysMCPUnavailableDriver) Dispatch(ctx context.Context, convID string, prompt string, taskMode bool, mountDir string) (*ax.Result, error) {
	d.dispatchCalls.Add(1)
	if d.writeToResultFile {
		re := regexp.MustCompile(`(/[^\s]+/result\.md)`)
		if m := re.FindStringSubmatch(prompt); len(m) == 2 {
			_ = os.WriteFile(m[1], []byte("[MCP_UNAVAILABLE: @gemini-local-mcp]"), 0o644)
		}
	}
	return &ax.Result{OK: true, ConvID: "sidebar.conversation.mcp-fail", GeminiPID: 4242, Submitted: true}, nil
}

func (d *alwaysMCPUnavailableDriver) ContinueConv(ctx context.Context, convID string, prompt string) (*ax.Result, error) {
	d.continueCalls.Add(1)
	if d.writeToResultFile {
		re := regexp.MustCompile(`(/[^\s]+/result\.md)`)
		if m := re.FindStringSubmatch(prompt); len(m) == 2 {
			_ = os.WriteFile(m[1], []byte("[MCP_UNAVAILABLE: @gemini-local-mcp]"), 0o644)
		}
	}
	return &ax.Result{OK: true, ConvID: convID, GeminiPID: 4242, Submitted: true}, nil
}

func (d *alwaysMCPUnavailableDriver) ReadReply(ctx context.Context, convID string) (*ax.Result, error) {
	return &ax.Result{OK: true, ConvID: convID, ReplyText: "[MCP_UNAVAILABLE: @gemini-local-mcp]", CopyCount: 1}, nil
}

func TestRunnerMCPUnavailableReturnsErrorAfterRetry(t *testing.T) {
	for _, tc := range []struct {
		name            string
		writeResultFile bool
	}{
		{name: "chat_reply", writeResultFile: false},
		{name: "result_md_file", writeResultFile: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, err := pool.NewStore(t.TempDir())
			if err != nil {
				t.Fatalf("NewStore: %v", err)
			}
			drv := &alwaysMCPUnavailableDriver{writeToResultFile: tc.writeResultFile}
			cfg := DefaultConfig()
			cfg.PollInterval = 10 * time.Millisecond
			cfg.DispatchCooldown = 0
			cfg.HubDir = t.TempDir()
			cfg.PreferredTool = "@gemini-local-mcp"

			r := New(drv, st, cfg)
			_, err = r.RunTurn(context.Background(), Request{
				SessionID: "sess-mcp-err-" + tc.name,
				Cwd:       t.TempDir(),
				Mode:      ModeTask,
				Prompt:    "check repo",
			})
			if !errors.Is(err, ErrMCPUnavailable) {
				t.Fatalf("expected ErrMCPUnavailable after retry, got err=%v", err)
			}
			if drv.continueCalls.Load() != 1 {
				t.Fatalf("expected exactly 1 automatic retry via ContinueConv, got %d", drv.continueCalls.Load())
			}
		})
	}
}

func TestRunnerUpdatesTakeoverTargetPID(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &alwaysMCPUnavailableDriver{writeToResultFile: false}
	cfg := DefaultConfig()
	cfg.PollInterval = 10 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.HubDir = t.TempDir()
	cfg.PreferredTool = "@gemini-local-mcp"

	tk := takeover.NewController(filepath.Join(t.TempDir(), "takeover.json"), true, 5)
	if err := tk.BeginTask(0); err != nil {
		t.Fatalf("BeginTask: %v", err)
	}
	defer tk.EndTask()

	r := New(drv, st, cfg)
	r.Takeover = tk
	_, _ = r.RunTurn(context.Background(), Request{
		SessionID: "sess-pid",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    "hello",
	})
	if got := tk.Snapshot().TargetPID; got != 4242 {
		t.Fatalf("Takeover TargetPID = %d, want 4242", got)
	}
}

type hangingDispatchDriver struct {
	mockDriver
	hangDispatch  bool
	hangReadReply bool
}

func (d *hangingDispatchDriver) Dispatch(ctx context.Context, convID string, prompt string, taskMode bool, mountDir string) (*ax.Result, error) {
	if d.hangDispatch {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return &ax.Result{OK: true, ConvID: "sidebar.conversation.hang-read", Submitted: true}, nil
}

func (d *hangingDispatchDriver) ConvStatus(ctx context.Context, convID string, autoApprove bool, selectIfNeeded bool) (*ax.Result, error) {
	return &ax.Result{OK: true, ActiveConvID: convID, IsRunning: false}, nil
}

func (d *hangingDispatchDriver) ReadReply(ctx context.Context, convID string) (*ax.Result, error) {
	if d.hangReadReply {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return &ax.Result{OK: true, ConvID: convID, ReplyText: "ok"}, nil
}

func TestRunnerDispatchTimeoutReleasesLock(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &hangingDispatchDriver{hangDispatch: true}
	cfg := DefaultConfig()
	cfg.DispatchTimeout = 80 * time.Millisecond
	cfg.TurnTimeout = 5 * time.Second
	cfg.DispatchCooldown = 0
	cfg.PollInterval = 10 * time.Millisecond
	cfg.HubDir = t.TempDir()

	r := New(drv, st, cfg)
	start := time.Now()
	_, err = r.RunTurn(context.Background(), Request{
		SessionID: "sess-dispatch-timeout",
		Cwd:       t.TempDir(),
		Mode:      ModeTask,
		Prompt:    "hang on dispatch",
	})
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded on hanging dispatch, got %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("dispatch timeout took too long (%v), expected ~80ms", elapsed)
	}

	// Verify dispatch.lock was released immediately and is acquirable without blocking.
	fl, ok, lerr := lock.TryAcquire(st.DispatchLockPath())
	if lerr != nil || !ok {
		t.Fatalf("expected dispatch.lock to be released after dispatch timeout (ok=%v err=%v)", ok, lerr)
	}
	_ = fl.Release()
}

func TestRunnerReadReplyTimeoutReleasesLock(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	drv := &hangingDispatchDriver{hangReadReply: true}
	cfg := DefaultConfig()
	cfg.ReadReplyTimeout = 80 * time.Millisecond
	cfg.TurnTimeout = 5 * time.Second
	cfg.DispatchCooldown = 0
	cfg.PollInterval = 10 * time.Millisecond
	cfg.HubDir = t.TempDir()

	r := New(drv, st, cfg)
	_, err = r.RunTurn(context.Background(), Request{
		SessionID: "sess-read-timeout",
		Cwd:       t.TempDir(),
		Mode:      ModeAsk,
		Prompt:    "hang on read reply",
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded on hanging ReadReply, got %v", err)
	}

	// Verify dispatch.lock was released immediately.
	fl, ok, lerr := lock.TryAcquire(st.DispatchLockPath())
	if lerr != nil || !ok {
		t.Fatalf("expected dispatch.lock to be released after ReadReply timeout (ok=%v err=%v)", ok, lerr)
	}
	_ = fl.Release()
}

type auditEmittingDriver struct {
	mockDriver
	auditDir   string
	projectCwd string
	emitted    atomic.Bool
}

func (d *auditEmittingDriver) ConvStatus(ctx context.Context, convID string, autoApprove bool, selectIfNeeded bool) (*ax.Result, error) {
	n := d.polls.Add(1)
	if n == 1 && d.emitted.CompareAndSwap(false, true) {
		// Simulate a peer process writing an MCP audit log line for this project's cwd
		// and an unrelated project's cwd (which must be filtered out).
		day := time.Now().Format("2006-01-02")
		p := filepath.Join(d.auditDir, day+".jsonl")
		rec1, _ := json.Marshal(mcpserver.AuditRecord{
			Tool:       "run_shell_command",
			Command:    "go test ./...",
			Cwd:        d.projectCwd,
			Status:     "ok",
			DurationMS: 42,
			Summary:    "ok",
		})
		rec2, _ := json.Marshal(mcpserver.AuditRecord{
			Tool:       "read_file",
			Path:       "/other/unrelated/repo/secret.go",
			Status:     "ok",
			DurationMS: 5,
		})
		_ = os.WriteFile(p, append(append(rec1, '\n'), append(rec2, '\n')...), 0o600)
		return &ax.Result{OK: true, ActiveConvID: convID, IsRunning: true, HasStopButton: true}, nil
	}
	return &ax.Result{OK: true, ActiveConvID: convID, IsRunning: false}, nil
}

func TestRunnerForwardsMCPToolCallEventsAndAuditTail(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	auditDir := t.TempDir()
	projCwd := t.TempDir()

	drv := &auditEmittingDriver{
		mockDriver: mockDriver{writeResultMD: true},
		auditDir:   auditDir,
		projectCwd: projCwd,
	}
	cfg := DefaultConfig()
	cfg.PollInterval = 15 * time.Millisecond
	cfg.DispatchCooldown = 0
	cfg.HubDir = t.TempDir()
	cfg.AuditDir = auditDir
	cfg.IsMCPReused = func() bool { return true }

	r := New(drv, st, cfg)
	var mu sync.Mutex
	var events []ToolCallEvent
	_, err = r.RunTurn(context.Background(), Request{
		SessionID: "sess-tool-events",
		Cwd:       projCwd,
		Mode:      ModeTask,
		Prompt:    "run checks",
		OnToolCall: func(ev ToolCallEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 {
		t.Fatalf("expected exactly 1 scoped tool call event from audit tail, got %d: %+v", len(events), events)
	}
	if events[0].Tool != "run_shell_command" || events[0].Kind != "execute" || events[0].Status != "completed" {
		t.Fatalf("unexpected tool call event: %+v", events[0])
	}
}


