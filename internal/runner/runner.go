package runner

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rectcircle/gemini-desktop-acp/internal/ax"
	"github.com/rectcircle/gemini-desktop-acp/internal/config"
	"github.com/rectcircle/gemini-desktop-acp/internal/lock"
	"github.com/rectcircle/gemini-desktop-acp/internal/mcpserver"
	"github.com/rectcircle/gemini-desktop-acp/internal/pool"
	"github.com/rectcircle/gemini-desktop-acp/internal/takeover"
)

const (
	ModeTask             = "task"
	ModeAsk              = "ask"
	mcpUnavailableMarker = "[MCP_UNAVAILABLE"
	maxTranscriptBytes   = 200 * 1024
	keepTranscriptBytes  = 160 * 1024
)

var (
	errConvNotFound = errors.New("conversation not found in Gemini.app sidebar")
	// ErrMCPUnavailable is returned when the configured preferred MCP tool remains
	// unavailable/unmounted after automatic retry instead of returning raw marker text as success.
	ErrMCPUnavailable = errors.New("MCP tool unavailable")
)

func isConvNotFoundErr(res *ax.Result, err error) bool {
	if res != nil && res.Code == 13 {
		return true
	}
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "code=13") || strings.Contains(msg, "conversation not found")
}

func safeSessionFilename(sessionID string) string {
	var sb strings.Builder
	for _, r := range sessionID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	if sb.Len() == 0 {
		return "default"
	}
	return sb.String()
}

func transcriptFilePath(stateDir, sessionID string) string {
	return filepath.Join(stateDir, "transcripts", safeSessionFilename(sessionID)+".md")
}

func readTranscript(stateDir, sessionID string) string {
	if strings.TrimSpace(sessionID) == "" {
		return ""
	}
	data, err := os.ReadFile(transcriptFilePath(stateDir, sessionID))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func appendTranscript(stateDir, sessionID, priorContext, userPrompt, assistantReply string) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	p := transcriptFilePath(stateDir, sessionID)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	existing, _ := os.ReadFile(p)
	var sb strings.Builder
	if len(existing) == 0 && strings.TrimSpace(priorContext) != "" {
		sb.WriteString("## Imported Prior Context\n\n")
		sb.WriteString(strings.TrimSpace(priorContext))
		sb.WriteString("\n\n")
	} else if len(existing) > 0 {
		sb.Write(existing)
		if existing[len(existing)-1] != '\n' {
			sb.WriteByte('\n')
		}
	}
	sb.WriteString(fmt.Sprintf("## Turn (%s)\n\n### User\n%s\n\n### Assistant\n%s\n\n",
		time.Now().Format("2006-01-02 15:04:05"),
		strings.TrimSpace(userPrompt),
		strings.TrimSpace(assistantReply),
	))
	out := []byte(sb.String())
	if len(out) > maxTranscriptBytes {
		out = out[len(out)-keepTranscriptBytes:]
		if nl := strings.IndexByte(string(out), '\n'); nl > 0 && nl < len(out)-1 {
			out = out[nl+1:]
		}
	}
	_ = os.WriteFile(p, out, 0o600)
}

// ToolCallEvent mirrors a real-time local MCP tool call lifecycle event.
type ToolCallEvent = mcpserver.ToolCallEvent

// Config controls timeouts and behavior of the Gemini Desktop runner.
type Config struct {
	DefaultMode       string
	DispatchLock      time.Duration
	DispatchTimeout   time.Duration // Max time allowed while holding dispatch.lock for SwitchModel + Dispatch/ContinueConv.
	InspectTimeout    time.Duration // Max time allowed while holding dispatch.lock for background ConvStatus inspection.
	ReadReplyTimeout  time.Duration // Max time allowed while holding dispatch.lock for ReadReply.
	DispatchCooldown  time.Duration
	MaxConcurrency    int
	BgInspectInterval time.Duration
	TurnTimeout       time.Duration
	PollInterval      time.Duration
	AutoApprove       bool
	TaskDirName       string
	HubDir            string
	PreferredTool     string
	PromptLang        string                // "auto" (default), "zh", or "en"
	LiveConfigPath    string                // When set, reloaded before every turn so Config UI saves take effect immediately.
	OnBeforeTurn      func(context.Context) // Optional hook invoked at start of every turn (e.g. MCP port hot-rebind).
	IsMCPReused       func() bool           // Optional check reporting whether loopback MCP is owned by another process.
	AuditDir          string                // Optional override for MCP audit log directory (cross-process tool_call tailing).
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func envString(key string, fallback string) string {
	v, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	trimmed := strings.TrimSpace(v)
	if strings.EqualFold(trimmed, "none") || strings.EqualFold(trimmed, "off") {
		return ""
	}
	return trimmed
}

func defaultHubDir() string {
	if env := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_HUB_DIR")); env != "" {
		return env
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		// Gemini.app natively owns ~/.gemini/users/user1 with built-in read/write access
		// (no folder-picker NSPopover mount needed for either text or multimodal attachments).
		return filepath.Join(home, ".gemini", "users", "user1", "gemini-desktop-acp-hub")
	}
	return filepath.Join(os.TempDir(), "gemini-desktop-acp-workspace")
}

// isNativeGeminiUserDir reports whether dir lives inside Gemini.app's built-in
// writable workspace (~/.gemini/users/...), which needs zero folder-picker mounting.
func isNativeGeminiUserDir(dir string) bool {
	clean := filepath.Clean(strings.TrimSpace(dir))
	if clean == "" {
		return false
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		prefix := filepath.Join(home, ".gemini", "users") + string(filepath.Separator)
		if strings.HasPrefix(clean+string(filepath.Separator), prefix) {
			return true
		}
	}
	return strings.Contains(clean, string(filepath.Separator)+".gemini"+string(filepath.Separator)+"users"+string(filepath.Separator))
}

// DefaultConfig returns sensible production defaults with optional env overrides.
func DefaultConfig() Config {
	cooldownMs := envInt("GEMINI_DESKTOP_DISPATCH_COOLDOWN_MS", 2500)
	dispatchTimeoutSec := envInt("GEMINI_DESKTOP_DISPATCH_TIMEOUT_SEC", 45)
	maxConc := envInt("GEMINI_DESKTOP_MAX_CONCURRENCY", 10)
	bgInspectSec := envInt("GEMINI_DESKTOP_BG_INSPECT_SEC", 18)
	turnTimeoutSec := envInt("GEMINI_DESKTOP_TURN_TIMEOUT_SEC", config.DefaultTurnTimeoutSec)
	preferredTool := envString("GEMINI_DESKTOP_PREFERRED_TOOL", "")
	promptLang := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_PROMPT_LANG"))
	return Config{
		DefaultMode:       ModeTask,
		DispatchLock:      60 * time.Second,
		DispatchTimeout:   time.Duration(dispatchTimeoutSec) * time.Second,
		InspectTimeout:    15 * time.Second,
		ReadReplyTimeout:  20 * time.Second,
		DispatchCooldown:  time.Duration(cooldownMs) * time.Millisecond,
		MaxConcurrency:    maxConc,
		BgInspectInterval: time.Duration(bgInspectSec) * time.Second,
		TurnTimeout:       time.Duration(turnTimeoutSec) * time.Second,
		PollInterval:      1500 * time.Millisecond,
		AutoApprove:       true,
		TaskDirName:       ".gemini-task",
		HubDir:            defaultHubDir(),
		PreferredTool:     preferredTool,
		PromptLang:        promptLang,
		AuditDir:          mcpserver.DefaultAuditDir(),
	}
}

// Attachment represents an inline multimodal payload (image or audio) sent via ACP.
type Attachment struct {
	Kind     string // "image" or "audio"
	MimeType string
	Data     string // base64-encoded payload
	URI      string // optional file:// or URL reference
	Name     string
}

// SavedAttachment is a materialized attachment file on disk.
type SavedAttachment struct {
	Kind     string
	MimeType string
	Path     string
}

// Request represents one ACP turn to execute against Gemini.app.
type Request struct {
	SessionID   string
	ConvID      string // optional existing Gemini conversation ID for follow-up
	Cwd         string
	Model       string
	Mode        string // "task" or "ask"
	Prompt      string
	Attachments []Attachment
	OnStatus    func(status string)    // optional progress callback for ACP updates
	OnToolCall  func(ev ToolCallEvent) // optional structured MCP tool call callback for ACP tool_call updates
}

// Response is the completed output of one turn.
type Response struct {
	ConvID          string
	Text            string
	ResultFile      string
	Source          string // "result.md" or "copy-button"
	FallbackModelID string // non-empty when requested model was locked and fell back to previous model
}

// Runner coordinates instant dispatch locking, session pool leasing,
// Task-mode result.md handoff, and Ask-mode reply extraction.
type Runner struct {
	Driver   ax.Driver
	Store    *pool.Store
	Cfg      Config
	Takeover *takeover.Controller

	// Optional overrides for unit tests (defaults: 3 retries x 2s).
	resultRetryCount    int
	resultRetryInterval time.Duration
}

const taskOwnerMarkerFile = ".task-owner"

func (r *Runner) waitIfPaused(ctx context.Context, notify func(string)) error {
	if r.Takeover == nil {
		return nil
	}
	if err := r.Takeover.CheckAcceptable(); err == nil {
		return nil
	}
	notify("接管已暂停，当前任务已挂起等待恢复...")
	if err := r.Takeover.WaitIfPaused(ctx); err != nil {
		return err
	}
	notify("接管已恢复，继续执行...")
	return nil
}

// New creates a Runner.
func New(driver ax.Driver, store *pool.Store, cfg Config) *Runner {
	if cfg.DefaultMode == "" {
		cfg.DefaultMode = ModeTask
	}
	if cfg.DispatchLock <= 0 {
		cfg.DispatchLock = 60 * time.Second
	}
	if cfg.DispatchTimeout <= 0 {
		cfg.DispatchTimeout = 45 * time.Second
	}
	if cfg.InspectTimeout <= 0 {
		cfg.InspectTimeout = 15 * time.Second
	}
	if cfg.ReadReplyTimeout <= 0 {
		cfg.ReadReplyTimeout = 20 * time.Second
	}
	if cfg.TurnTimeout <= 0 {
		cfg.TurnTimeout = time.Duration(config.DefaultTurnTimeoutSec) * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 1500 * time.Millisecond
	}
	if cfg.TaskDirName == "" {
		cfg.TaskDirName = ".gemini-task"
	}
	if strings.TrimSpace(cfg.HubDir) == "" {
		cfg.HubDir = defaultHubDir()
	}
	return &Runner{
		Driver: driver,
		Store:  store,
		Cfg:    cfg,
	}
}

func randomID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(b))
}

var priorContextEndRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\[End of prior conversation context\.\s*Respond to the user['’]s message below\.\]`),
	regexp.MustCompile(`(?i)Use the current user message for instructions\.`),
}

// splitPriorContext detects Orca's cross-agent handoff boundary and separates
// historical conversation transcript from the user's actual current message.
func splitPriorContext(prompt string) (priorContext, currentMsg string, ok bool) {
	bestStart, bestEnd := -1, -1
	for _, re := range priorContextEndRes {
		matches := re.FindAllStringIndex(prompt, -1)
		if len(matches) == 0 {
			continue
		}
		last := matches[len(matches)-1]
		if last[1] > bestEnd {
			bestStart, bestEnd = last[0], last[1]
		}
	}
	if bestStart < 0 {
		return "", prompt, false
	}
	prior := strings.TrimSpace(prompt[:bestStart])
	cur := strings.TrimSpace(prompt[bestEnd:])
	if prior == "" || cur == "" {
		return "", prompt, false
	}
	return prior, cur, true
}

func extForMime(kind, mime string) string {
	m := strings.ToLower(strings.TrimSpace(mime))
	switch m {
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	case "audio/mpeg", "audio/mp3":
		return ".mp3"
	case "audio/mp4", "audio/m4a", "audio/x-m4a":
		return ".m4a"
	case "audio/ogg":
		return ".ogg"
	case "audio/webm":
		return ".webm"
	}
	if kind == "audio" {
		return ".wav"
	}
	return ".png"
}

func saveAttachments(attachDir string, items []Attachment) ([]SavedAttachment, error) {
	if len(items) == 0 {
		return nil, nil
	}
	if err := os.MkdirAll(attachDir, 0o755); err != nil {
		return nil, fmt.Errorf("create attachments dir %s: %w", attachDir, err)
	}
	var saved []SavedAttachment
	for i, it := range items {
		kind := it.Kind
		if kind == "" {
			kind = "image"
		}
		if strings.TrimSpace(it.Data) != "" {
			rawB64 := strings.TrimSpace(it.Data)
			if comma := strings.IndexByte(rawB64, ','); strings.HasPrefix(rawB64, "data:") && comma > 0 {
				rawB64 = rawB64[comma+1:]
			}
			decoded, err := base64.StdEncoding.DecodeString(rawB64)
			if err != nil {
				decoded, err = base64.RawStdEncoding.DecodeString(rawB64)
				if err != nil {
					return nil, fmt.Errorf("decode %s attachment #%d base64: %w", kind, i+1, err)
				}
			}
			ext := extForMime(kind, it.MimeType)
			fname := fmt.Sprintf("%s-%d%s", kind, i+1, ext)
			p := filepath.Join(attachDir, fname)
			if err := os.WriteFile(p, decoded, 0o644); err != nil {
				return nil, fmt.Errorf("write attachment %s: %w", p, err)
			}
			saved = append(saved, SavedAttachment{Kind: kind, MimeType: it.MimeType, Path: p})
		} else if strings.TrimSpace(it.URI) != "" {
			p := strings.TrimPrefix(strings.TrimSpace(it.URI), "file://")
			saved = append(saved, SavedAttachment{Kind: kind, MimeType: it.MimeType, Path: p})
		}
	}
	return saved, nil
}

func pruneOldTaskDirs(tasksRoot string, maxAge time.Duration) {
	entries, err := os.ReadDir(tasksRoot)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(tasksRoot, e.Name()))
		}
	}
}

func formatAttachmentsBlock(attachments []SavedAttachment, zh bool) string {
	if len(attachments) == 0 {
		return ""
	}
	var sb strings.Builder
	if zh {
		sb.WriteString("【附带的多模态媒体文件（位于专属目录内）】\n")
		for _, a := range attachments {
			sb.WriteString(fmt.Sprintf("- [%s] %s\n", a.Kind, a.Path))
		}
		sb.WriteString("请直接使用 Gemini 原生文件查看工具（view_file）读取上述图片/音频/视频附件，以获得完整的多模态理解能力，再回答下方用户请求。\n")
		return sb.String()
	}
	sb.WriteString("[Attached Multimodal Media Files (in dedicated workspace)]\n")
	for _, a := range attachments {
		sb.WriteString(fmt.Sprintf("- [%s] %s\n", a.Kind, a.Path))
	}
	sb.WriteString("Use Gemini's native file viewer tool (view_file) to inspect the attached image/audio/video files directly for full multimodal understanding before answering the user request below.\n")
	return sb.String()
}

func buildTaskPrompt(cwd, hubDir, taskID, resultFile, priorContextFile, userPrompt, preferredTool string, attachments []SavedAttachment, isFollowup, zh bool) string {
	var sb strings.Builder
	if zh {
		if !isFollowup {
			sb.WriteString("当前业务项目工作目录是 ")
			sb.WriteString(cwd)
			sb.WriteString(" ；本适配器的全局专属交换目录是 ")
			sb.WriteString(hubDir)
			sb.WriteString(" 。\n")
		}
		sb.WriteString("【工具分流要求】\n")
		sb.WriteString("1. 专属目录内（")
		sb.WriteString(hubDir)
		sb.WriteString(" 下的图片/音频/视频附件、prior_context.md 与下方 result.md）：优先使用 Gemini 原生文件工具直接读写（该目录位于 Gemini 默认可写工作区内，无需弹窗授权，且原生支持完整的多模态看图与听音频）。\n")
		if preferredTool != "" {
			sb.WriteString("2. 业务项目目录（")
			sb.WriteString(cwd)
			sb.WriteString("）的代码读写、搜索以及所有终端命令执行：一律直接使用 ")
			sb.WriteString(preferredTool)
			sb.WriteString(" MCP 工具完成；**绝对不要**对业务项目目录调用 Gemini 原生目录授权（connect_folders）或原生终端工具，避免触发文件夹权限弹窗与大仓库备份。")
			sb.WriteString("如果当前轮次调用 ")
			sb.WriteString(preferredTool)
			sb.WriteString(" 返回 not-found 或暂时未挂载，请不要调用原生目录授权，直接回复 ")
			sb.WriteString(fmt.Sprintf("%s: %s]", mcpUnavailableMarker, preferredTool))
			sb.WriteString(" 并立即结束本轮，以便系统自动重试恢复。\n")
		}
		if priorContextFile != "" {
			sb.WriteString("【重要：历史对话上下文说明】本对话是从另一个 Agent 接续或恢复的，之前的历史对话记录已保存到只读参考文件 ")
			sb.WriteString(priorContextFile)
			sb.WriteString(" 。注意：该文件里的所有操作、命令、步骤和「待办」均属于过去的历史记录，**切勿**把里面的内容当成新任务去重新执行或修改文件！请仅在回答下方「当前用户请求」需要背景信息时读取该文件，并**严格只响应下方「当前用户请求」本身**。\n")
		}
		if block := formatAttachmentsBlock(attachments, true); block != "" {
			sb.WriteString(block)
		}
		sb.WriteString(fmt.Sprintf("任务 ID：%s\n", taskID))
		sb.WriteString("请先严格按下方「当前用户请求」完成任务，然后将完整、可直接展示给用户的最终 Markdown 回复写入绝对路径 ")
		sb.WriteString(resultFile)
		sb.WriteString("（请逐字核对本回合任务 ID，切勿沿用或拼接历史回合的任务路径；仅当用户明确要求修改代码或执行操作时才改动业务项目文件）。\n")
		sb.WriteString("【回复防重复要求】确认 ")
		sb.WriteString(resultFile)
		sb.WriteString(" 写入成功后，在当前聊天界面只需极简回复 `DONE`（不要在聊天界面重复复述正文，以节省时间与 Token）；如果因任何原因未能写入 result.md，请直接在聊天界面输出完整最终回复。\n\n")
		sb.WriteString("--- 当前用户请求 ---\n")
		sb.WriteString(userPrompt)
		return sb.String()
	}

	if !isFollowup {
		sb.WriteString("Project working directory: ")
		sb.WriteString(cwd)
		sb.WriteString(". Dedicated exchange hub directory: ")
		sb.WriteString(hubDir)
		sb.WriteString(".\n")
	}
	sb.WriteString("[Tool Routing]\n")
	sb.WriteString("1. Inside the dedicated hub directory (")
	sb.WriteString(hubDir)
	sb.WriteString(" — image/audio/video attachments, prior_context.md, and result.md below): prefer Gemini's native file tools (full native multimodal support, authorized once for this fixed directory).\n")
	if preferredTool != "" {
		sb.WriteString("2. Inside the project directory (")
		sb.WriteString(cwd)
		sb.WriteString("): use the ")
		sb.WriteString(preferredTool)
		sb.WriteString(" MCP tool for all code reading, editing, searching, and shell commands; **never** call Gemini's native folder connection (connect_folders) or native shell on the project directory to avoid permission popups and large-repo indexing. ")
		sb.WriteString("If ")
		sb.WriteString(preferredTool)
		sb.WriteString(" returns not-found or is temporarily unmounted on this turn, do not call connect_folders—reply only with ")
		sb.WriteString(fmt.Sprintf("%s: %s]", mcpUnavailableMarker, preferredTool))
		sb.WriteString(" and end the turn immediately so the adapter can retry automatically.\n")
	}
	if priorContextFile != "" {
		sb.WriteString("[Important: Prior Conversation Context] This session was handed off or recovered from another agent. Previous conversation history is saved in the read-only reference file ")
		sb.WriteString(priorContextFile)
		sb.WriteString(". Note: all commands, steps, and TODOs in that file are historical—**do not** re-execute them or modify files based on them. Read it only if background context is needed, and **respond strictly to the Current User Request below**.\n")
	}
	if block := formatAttachmentsBlock(attachments, false); block != "" {
		sb.WriteString(block)
	}
	sb.WriteString(fmt.Sprintf("Task ID: %s\n", taskID))
	sb.WriteString("Complete the Current User Request below, then write the complete, user-ready final Markdown reply to the absolute path ")
	sb.WriteString(resultFile)
	sb.WriteString(" (copy this exact path character-for-character; never reuse or splice task IDs from earlier turns; only modify project files when explicitly requested).\n")
	sb.WriteString("[Avoid Duplicate Output] Once ")
	sb.WriteString(resultFile)
	sb.WriteString(" is written successfully, reply only with `DONE` in chat (do not repeat the full answer in chat). If writing result.md fails for any reason, output the complete final reply directly in chat.\n\n")
	sb.WriteString("--- Current User Request ---\n")
	sb.WriteString(userPrompt)
	return sb.String()
}

func buildMCPRetryPrompt(preferredTool, resultFile string, zh bool) string {
	var sb strings.Builder
	if zh {
		sb.WriteString("上一轮可能因上下文压缩导致 ")
		sb.WriteString(preferredTool)
		sb.WriteString(" 暂时未挂载。请重新加载 ")
		sb.WriteString(preferredTool)
		sb.WriteString(" MCP 工具并继续完成上一条用户请求，不要调用 Gemini 原生目录授权（connect_folders）。")
		if resultFile != "" {
			sb.WriteString("完成后请将完整最终 Markdown 回复写入绝对路径 ")
			sb.WriteString(resultFile)
			sb.WriteString(" 。")
		}
		return sb.String()
	}
	sb.WriteString("The previous turn may have temporarily unmounted ")
	sb.WriteString(preferredTool)
	sb.WriteString(" after context compaction. Please reload the ")
	sb.WriteString(preferredTool)
	sb.WriteString(" MCP tool and complete the previous user request without calling Gemini's native connect_folders.")
	if resultFile != "" {
		sb.WriteString(" When finished, write the complete final Markdown reply to the absolute path ")
		sb.WriteString(resultFile)
		sb.WriteString(" .")
	}
	return sb.String()
}

func buildAskRecoveryPrompt(savedTranscript, actualUserPrompt string, zh bool) string {
	if zh {
		return "【以下为历史对话参考，请仅响应最后的当前用户请求】\n" + savedTranscript + "\n--- 当前用户请求 ---\n" + actualUserPrompt
	}
	return "[Prior Conversation Reference — respond ONLY to the final Current User Request]\n" + savedTranscript + "\n--- Current User Request ---\n" + actualUserPrompt
}

func buildModelFallbackPrompt(reqModel, fallbackLabel, fallbackName, payloadPrompt string, zh bool) string {
	if zh {
		return fmt.Sprintf(
			"【系统提醒】用户当前选择的模型 `%s` 未解锁/不可用，系统已自动降级为 `%s`（%s）执行。请在最终回复开头用一句话简短提醒用户该模型当前不可用、已降级并建议在模型下拉框中切换，然后再正常回答下方请求。\n\n%s",
			reqModel, fallbackLabel, fallbackName, payloadPrompt,
		)
	}
	return fmt.Sprintf(
		"[System Notice] The selected model `%s` is locked or unavailable, so the request was automatically switched to `%s` (%s). Briefly mention this fallback in one sentence at the start of your final reply and suggest switching models in the selector, then answer the request below normally.\n\n%s",
		reqModel, fallbackLabel, fallbackName, payloadPrompt,
	)
}

func isMCPUnavailableReply(text, preferredTool string) bool {
	if preferredTool == "" {
		return false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	if strings.Contains(trimmed, mcpUnavailableMarker) {
		return true
	}
	// Heuristic fallback for short replies reporting MCP tool missing/disconnected.
	if len(trimmed) > 800 {
		return false
	}
	lower := strings.ToLower(trimmed)
	toolName := strings.ToLower(strings.TrimPrefix(preferredTool, "@"))
	if !strings.Contains(lower, strings.ToLower(preferredTool)) && !strings.Contains(lower, toolName) {
		return false
	}
	for _, kw := range []string{"not-found", "not found", "unavailable", "disconnected", "unmounted", "未挂载", "不可用", "断开"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// reloadLiveConfig re-reads config.json before each turn when LiveConfigPath is configured,
// so settings edited in Config UI take effect immediately without restarting Orca or ACP.
func (r *Runner) reloadLiveConfig() Config {
	cfg := r.Cfg
	if strings.TrimSpace(cfg.LiveConfigPath) == "" {
		return cfg
	}
	fc, exists, err := config.Load(cfg.LiveConfigPath)
	if err != nil || !exists {
		return cfg
	}
	if fc.Mode == ModeTask || fc.Mode == ModeAsk {
		cfg.DefaultMode = fc.Mode
	}
	cfg.AutoApprove = fc.AutoApproveEnabled()
	cfg.PreferredTool = strings.TrimSpace(fc.PreferredTool)
	if strings.TrimSpace(fc.PromptLang) != "" {
		cfg.PromptLang = strings.TrimSpace(fc.PromptLang)
	}
	if h := config.ExpandHome(fc.HubDir); strings.TrimSpace(h) != "" {
		cfg.HubDir = h
	}
	if fc.MaxConcurrency > 0 {
		cfg.MaxConcurrency = fc.MaxConcurrency
	}
	if fc.DispatchCooldownMS > 0 {
		cfg.DispatchCooldown = time.Duration(fc.DispatchCooldownMS) * time.Millisecond
	}
	if fc.BgInspectSec > 0 {
		cfg.BgInspectInterval = time.Duration(fc.BgInspectSec) * time.Second
	}
	if fc.TurnTimeoutSec > 0 {
		cfg.TurnTimeout = time.Duration(fc.TurnTimeoutSec) * time.Second
	}
	return cfg
}

// RunTurn dispatches one user turn to macOS Gemini.app and returns the reply.
// Following GeminiDock's concurrency pattern, dispatch.lock is held ONLY during
// the UI submission window and released immediately before waiting for completion.
func (r *Runner) RunTurn(ctx context.Context, req Request) (*Response, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("prompt is empty")
	}
	if r.Cfg.OnBeforeTurn != nil {
		r.Cfg.OnBeforeTurn(ctx)
	}
	liveCfg := r.reloadLiveConfig()
	mode := req.Mode
	if mode == "" {
		mode = liveCfg.DefaultMode
	}
	cwd := req.Cwd
	if cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cwd = wd
		}
	}

	turnCtx, cancel := context.WithTimeout(ctx, liveCfg.TurnTimeout)
	defer cancel()

	notify := func(msg string) {
		if req.OnStatus != nil {
			req.OnStatus(msg)
		}
	}

	// Prepare Task-mode handoff directory inside the dedicated global HubDir
	// (never pollutes project repositories or triggers large-repo backups in Gemini.app).
	stateDir := filepath.Dir(r.Store.DispatchLockPath())
	hubDir := liveCfg.HubDir
	if strings.TrimSpace(hubDir) == "" {
		hubDir = defaultHubDir()
	}
	tasksRoot := filepath.Join(hubDir, "tasks")
	pruneOldTaskDirs(tasksRoot, 24*time.Hour)

	zh := useChinesePrompt(liveCfg.PromptLang)
	var taskID, taskDir, resultFile, priorContextFile, priorContextText string
	var savedAttachments []SavedAttachment
	actualUserPrompt := req.Prompt
	payloadPrompt := req.Prompt
	if mode == ModeTask {
		taskID = randomID("t")
		taskDir = filepath.Join(tasksRoot, taskID)
		if err := os.MkdirAll(taskDir, 0o755); err != nil {
			return nil, fmt.Errorf("create task dir %s: %w", taskDir, err)
		}
		// Mark legitimate runner-owned task directories with the session ID so
		// sibling recovery can safely distinguish hallucinated model-created dirs
		// from concurrent turns belonging to other sessions.
		_ = os.WriteFile(filepath.Join(taskDir, taskOwnerMarkerFile), []byte(strings.TrimSpace(req.SessionID)), 0o600)
		resultFile = filepath.Join(taskDir, "result.md")
		if len(req.Attachments) > 0 {
			var aerr error
			savedAttachments, aerr = saveAttachments(filepath.Join(taskDir, "attachments"), req.Attachments)
			if aerr != nil {
				return nil, aerr
			}
			notify(fmt.Sprintf("Saved %d media attachment(s) in dedicated hub workspace.", len(savedAttachments)))
		}
		if prior, cur, ok := splitPriorContext(req.Prompt); ok {
			priorContextText = prior
			priorContextFile = filepath.Join(taskDir, "prior_context.md")
			if err := os.WriteFile(priorContextFile, []byte(prior), 0o644); err != nil {
				return nil, fmt.Errorf("write prior_context.md: %w", err)
			}
			actualUserPrompt = cur
			notify(fmt.Sprintf("Saved prior handoff context to %s", priorContextFile))
		}
		payloadPrompt = buildTaskPrompt(cwd, hubDir, taskID, resultFile, priorContextFile, actualUserPrompt, liveCfg.PreferredTool, savedAttachments, req.ConvID != "", zh)
	} else if len(req.Attachments) > 0 {
		attachID := randomID("m")
		var aerr error
		savedAttachments, aerr = saveAttachments(filepath.Join(tasksRoot, attachID, "attachments"), req.Attachments)
		if aerr != nil {
			return nil, aerr
		}
		payloadPrompt = formatAttachmentsBlock(savedAttachments, zh) + "\n" + req.Prompt
	}

	// Acquire cross-process concurrency slot (if MaxConcurrency > 0) to avoid burst rate-limit risk.
	if liveCfg.MaxConcurrency > 0 {
		slotLock, serr := lock.AcquireSlot(turnCtx, stateDir, liveCfg.MaxConcurrency)
		if serr != nil {
			return nil, fmt.Errorf("acquire concurrency slot: %w", serr)
		}
		defer func() { _ = slotLock.Release() }()
	}

	// Subscribe to live in-process MCP tool call events so ACP clients receive structured
	// tool_call / tool_call_update notifications instead of silence during tool execution.
	var tailer *auditLogTailer
	if req.OnToolCall != nil {
		unsub := mcpserver.SubscribeToolEvents(func(ev ToolCallEvent) {
			if toolEventMatchesScope(ev, cwd, hubDir) {
				req.OnToolCall(ev)
			}
		})
		defer unsub()
		if liveCfg.AuditDir != "" && liveCfg.IsMCPReused != nil {
			tailer = newAuditLogTailer(liveCfg.AuditDir, cwd, hubDir, liveCfg.IsMCPReused, req.OnToolCall)
		}
	}

	convID := req.ConvID
	currentPrompt := payloadPrompt
	recreatedDeleted := false
	mcpRetried := false
	for attempt := 0; attempt < 3; attempt++ {
		resp, err := r.executeAttempt(turnCtx, liveCfg, req, mode, cwd, convID, currentPrompt, resultFile, stateDir, notify, tailer)
		if err != nil {
			// If the bound Gemini.app conversation was manually deleted by the user,
			// recreate a fresh conversation and replay our local transcript via prior_context.md.
			if errors.Is(err, errConvNotFound) && !recreatedDeleted {
				recreatedDeleted = true
				convID = ""
				if mode == ModeTask && taskDir != "" {
					if priorContextFile == "" {
						if saved := readTranscript(stateDir, req.SessionID); saved != "" {
							priorContextFile = filepath.Join(taskDir, "prior_context.md")
							if werr := os.WriteFile(priorContextFile, []byte(saved), 0o644); werr == nil {
								notify(fmt.Sprintf("原 Gemini 对话已在 App 中被删除，已携带本地历史记录（%s）自动新建对话继续...", priorContextFile))
							} else {
								priorContextFile = ""
							}
						}
					}
					if priorContextFile == "" {
						notify("原 Gemini 对话已在 App 中被删除，正在自动新建对话继续...")
					}
					currentPrompt = buildTaskPrompt(cwd, hubDir, taskID, resultFile, priorContextFile, actualUserPrompt, liveCfg.PreferredTool, savedAttachments, false, zh)
				} else {
					notify("原 Gemini 对话已在 App 中被删除，正在自动新建对话继续...")
					if saved := readTranscript(stateDir, req.SessionID); saved != "" {
						currentPrompt = buildAskRecoveryPrompt(saved, actualUserPrompt, zh)
					} else {
						currentPrompt = actualUserPrompt
					}
				}
				continue
			}
			return nil, err
		}
		if resp.ConvID != "" {
			convID = resp.ConvID
		}
		// Detect MCP unavailable replies regardless of whether the model replied in chat
		// or wrote the marker into result.md. Retry once on the same conversation; if it
		// still reports MCP unavailable, surface ErrMCPUnavailable instead of succeeding.
		if isMCPUnavailableReply(resp.Text, liveCfg.PreferredTool) {
			if !mcpRetried && convID != "" {
				mcpRetried = true
				notify(fmt.Sprintf("检测到 %s 暂时未挂载（可能刚触发上下文压缩），正在同一会话自动重试一次...", liveCfg.PreferredTool))
				currentPrompt = buildMCPRetryPrompt(liveCfg.PreferredTool, resultFile, zh)
				continue
			}
			return nil, fmt.Errorf("%w: %s (%s)", ErrMCPUnavailable, liveCfg.PreferredTool, strings.TrimSpace(resp.Text))
		}
		appendTranscript(stateDir, req.SessionID, priorContextText, actualUserPrompt, resp.Text)
		return resp, nil
	}
	return nil, errors.New("unexpected retry loop termination")
}

func (r *Runner) updateTakeoverPID(res *ax.Result) {
	if r.Takeover != nil && res != nil && res.GeminiPID > 0 {
		r.Takeover.UpdateTarget(res.GeminiPID, nil)
	}
}

func (r *Runner) dispatchUnderLock(
	turnCtx context.Context,
	cfg Config,
	req Request,
	mode, convID, payloadPrompt, stateDir string,
	notify func(string),
) (*ax.Result, string, error) {
	notify("Acquiring Gemini.app dispatch lock...")
	lockCtx, lockCancel := context.WithTimeout(turnCtx, cfg.DispatchLock)
	fl, err := lock.Acquire(lockCtx, r.Store.DispatchLockPath())
	lockCancel()
	if err != nil {
		return nil, "", fmt.Errorf("acquire dispatch lock: %w", err)
	}
	// Always release dispatch.lock on any exit path (success, error, timeout, or cancel).
	defer func() { _ = fl.Release() }()

	dispatchTimeout := cfg.DispatchTimeout
	if dispatchTimeout <= 0 {
		dispatchTimeout = 45 * time.Second
	}
	dispatchCtx, dispatchCancel := context.WithTimeout(turnCtx, dispatchTimeout)
	defer dispatchCancel()

	// Enforce minimum pacing between UI dispatches across all processes.
	lastDispatchFile := filepath.Join(stateDir, "last_dispatch.ts")
	if cfg.DispatchCooldown > 0 {
		if raw, rerr := os.ReadFile(lastDispatchFile); rerr == nil {
			if prevMs, perr := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); perr == nil {
				elapsed := time.Since(time.UnixMilli(prevMs))
				if wait := cfg.DispatchCooldown - elapsed; wait > 0 {
					select {
					case <-dispatchCtx.Done():
						if turnCtx.Err() != nil {
							return nil, "", turnCtx.Err()
						}
						return nil, "", fmt.Errorf("dispatch cooldown timed out after %s: %w", dispatchTimeout, dispatchCtx.Err())
					case <-time.After(wait):
					}
				}
			}
		}
	}

	// Optional zero-popup model switch inside the dispatch lock.
	var fallbackModelID string
	dispatchPrompt := payloadPrompt
	if req.Model != "" && req.Model != "gemini-auto" {
		if swRes, merr := r.Driver.SwitchModel(dispatchCtx, req.Model); merr != nil {
			if turnCtx.Err() != nil {
				return nil, "", turnCtx.Err()
			}
			if dispatchCtx.Err() != nil {
				return nil, "", fmt.Errorf("switch model timed out after %s: %w", dispatchTimeout, dispatchCtx.Err())
			}
			notify(fmt.Sprintf("Model switch to %s skipped: %v", req.Model, merr))
		} else if swRes != nil && swRes.ModelFallback {
			fallbackModelID = swRes.FallbackModelID
			fallbackLabel := fallbackModelID
			if fallbackLabel == "" {
				fallbackLabel = swRes.Model
			}
			notify(fmt.Sprintf("模型 %s 未解锁或触发跳转浏览器，已自动降级回上一个模型：%s", req.Model, swRes.Model))
			dispatchPrompt = buildModelFallbackPrompt(req.Model, fallbackLabel, swRes.Model, payloadPrompt, useChinesePrompt(cfg.PromptLang))
		}
	}

	notify("Dispatching prompt to Gemini.app in background...")
	var submitRes *ax.Result
	if convID != "" {
		submitRes, err = r.Driver.ContinueConv(dispatchCtx, convID, dispatchPrompt)
	} else {
		mountDir := ""
		hub := cfg.HubDir
		if strings.TrimSpace(hub) == "" {
			hub = defaultHubDir()
		}
		// Never open Gemini's folder-picker NSPopover when HubDir is inside Gemini's
		// native writable user workspace (~/.gemini/users/...) — works uniformly for both
		// text and multimodal attachments with zero cross-Space popover interruption.
		if mode == ModeTask && !isNativeGeminiUserDir(hub) {
			needNativeHub := strings.TrimSpace(cfg.PreferredTool) == "" || len(req.Attachments) > 0
			if needNativeHub {
				mountDir = hub
			}
		}
		submitRes, err = r.Driver.Dispatch(dispatchCtx, "", dispatchPrompt, mode == ModeTask, mountDir)
	}
	_ = os.WriteFile(lastDispatchFile, []byte(strconv.FormatInt(time.Now().UnixMilli(), 10)), 0o600)
	r.updateTakeoverPID(submitRes)

	if err != nil {
		if turnCtx.Err() == nil && errors.Is(dispatchCtx.Err(), context.DeadlineExceeded) {
			return submitRes, fallbackModelID, fmt.Errorf("dispatch to Gemini.app timed out after %s: %w", dispatchTimeout, context.DeadlineExceeded)
		}
		if convID != "" && isConvNotFoundErr(submitRes, err) {
			return submitRes, fallbackModelID, fmt.Errorf("%w: %v", errConvNotFound, err)
		}
		return submitRes, fallbackModelID, fmt.Errorf("submit to Gemini.app: %w", err)
	}
	return submitRes, fallbackModelID, nil
}

func (r *Runner) inspectConvUnderLock(turnCtx context.Context, inspectTimeout time.Duration, convID string, autoApprove bool) (*ax.Result, error, bool) {
	if inspectTimeout <= 0 {
		inspectTimeout = 15 * time.Second
	}
	lockCtx, lockCancel := context.WithTimeout(turnCtx, 10*time.Second)
	ifl, ilerr := lock.Acquire(lockCtx, r.Store.DispatchLockPath())
	lockCancel()
	if ilerr != nil {
		return nil, ilerr, false
	}
	defer func() { _ = ifl.Release() }()

	opCtx, opCancel := context.WithTimeout(turnCtx, inspectTimeout)
	defer opCancel()
	ist, iserr := r.Driver.ConvStatus(opCtx, convID, autoApprove, true)
	r.updateTakeoverPID(ist)
	return ist, iserr, true
}

func (r *Runner) readReplyUnderLock(turnCtx context.Context, readTimeout time.Duration, convID string) (*ax.Result, error) {
	if readTimeout <= 0 {
		readTimeout = 20 * time.Second
	}
	readLockCtx, readLockCancel := context.WithTimeout(turnCtx, 15*time.Second)
	rfl, rlerr := lock.Acquire(readLockCtx, r.Store.DispatchLockPath())
	readLockCancel()
	if rlerr != nil {
		return nil, fmt.Errorf("acquire lock to read reply: %w", rlerr)
	}
	defer func() { _ = rfl.Release() }()

	opCtx, opCancel := context.WithTimeout(turnCtx, readTimeout)
	defer opCancel()
	res, err := r.Driver.ReadReply(opCtx, convID)
	r.updateTakeoverPID(res)
	if err != nil && turnCtx.Err() == nil && errors.Is(opCtx.Err(), context.DeadlineExceeded) {
		return res, fmt.Errorf("read reply timed out after %s: %w", readTimeout, context.DeadlineExceeded)
	}
	return res, err
}

func (r *Runner) executeAttempt(
	turnCtx context.Context,
	cfg Config,
	req Request,
	mode, cwd, convID, payloadPrompt, resultFile, stateDir string,
	notify func(string),
	tailer *auditLogTailer,
) (*Response, error) {
	// Respect takeover pause before acquiring dispatch lock.
	if err := r.waitIfPaused(turnCtx, notify); err != nil {
		return nil, err
	}

	attemptStartedAt := time.Now()
	submitRes, fallbackModelID, err := r.dispatchUnderLock(turnCtx, cfg, req, mode, convID, payloadPrompt, stateDir, notify)
	if err != nil {
		return nil, err
	}
	if submitRes != nil && submitRes.ConvID != "" {
		convID = submitRes.ConvID
		_ = r.Store.RegisterSlot(convID, cwd)
	}

	// Wait for Gemini.app to finish generating (without holding dispatch.lock).
	notify(fmt.Sprintf("Waiting for Gemini.app response (conv=%s)...", convID))
	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	seenSteps := make(map[string]struct{})
	emitProgress := func(steps []string) {
		for _, step := range steps {
			s := strings.TrimSpace(step)
			if s == "" {
				continue
			}
			if _, ok := seenSteps[s]; ok {
				continue
			}
			seenSteps[s] = struct{}{}
			notify("• " + s)
		}
	}

	sawRunning := false
	stableIdlePolls := 0
	consecutiveErrs := 0
	copyNotFoundRetries := 0
	lastActiveOrInspect := time.Now()
	readResultFile := func() (string, bool) {
		if resultFile == "" {
			return "", false
		}
		data, rerr := os.ReadFile(resultFile)
		if rerr != nil {
			return "", false
		}
		text := strings.TrimSpace(string(data))
		if text == "" {
			return "", false
		}
		return text, true
	}
	for {
		select {
		case <-turnCtx.Done():
			// Best-effort stop if canceled by Orca user. Acquire dispatch.lock briefly so we
			// don't race with another concurrent process switching conversations.
			stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
			lockCtx, lockCancel := context.WithTimeout(stopCtx, 2500*time.Millisecond)
			sfl, slerr := lock.Acquire(lockCtx, r.Store.DispatchLockPath())
			lockCancel()
			if slerr == nil {
				_, _ = r.Driver.StopConv(stopCtx, convID)
				_ = sfl.Release()
			}
			stopCancel()
			return nil, turnCtx.Err()

		case <-ticker.C:
			if tailer != nil {
				tailer.Poll()
			}
			if err := r.waitIfPaused(turnCtx, notify); err != nil {
				return nil, err
			}
			st, serr := r.Driver.ConvStatus(turnCtx, convID, cfg.AutoApprove, false)
			if serr != nil {
				consecutiveErrs++
				notify(fmt.Sprintf("conv-status poll error (%d/5): %v", consecutiveErrs, serr))
				if consecutiveErrs >= 5 {
					return nil, fmt.Errorf("conv-status failed %d times: %w", consecutiveErrs, serr)
				}
				continue
			}
			consecutiveErrs = 0
			r.updateTakeoverPID(st)

			isCurrentConv := convID == "" || (st.ActiveConvID != "" && st.ActiveConvID == convID)
			if isCurrentConv {
				emitProgress(st.ProgressSteps)
				if st.AllowClicked {
					notify("Auto-approved Gemini.app tool confirmation card.")
				}
				lastActiveOrInspect = time.Now()
			} else if cfg.BgInspectInterval > 0 && time.Since(lastActiveOrInspect) >= cfg.BgInspectInterval {
				// Low-frequency background inspection: briefly acquire dispatch.lock, switch to this
				// conversation to check/approve any waiting confirmation card and sync progress steps.
				if ist, iserr, acquired := r.inspectConvUnderLock(turnCtx, cfg.InspectTimeout, convID, cfg.AutoApprove); acquired {
					lastActiveOrInspect = time.Now()
					if iserr == nil && ist != nil {
						st = ist
						emitProgress(st.ProgressSteps)
						if st.AllowClicked {
							notify("Auto-approved Gemini.app tool confirmation card (background check).")
						}
					}
				}
			}

			if st.IsRunning || st.HasStopButton || st.SidebarBusy || st.HasAllowButton || st.AllowClicked {
				sawRunning = true
				stableIdlePolls = 0
				continue
			}
			stableIdlePolls++

			// Completed? Prefer result.md in Task mode (zero clipboard interference).
			if stableIdlePolls >= 2 {
				if text, ok := readResultFile(); ok {
					return &Response{
						ConvID:          convID,
						Text:            text,
						ResultFile:      resultFile,
						Source:          "result.md",
						FallbackModelID: fallbackModelID,
					}, nil
				}
			}

			// Avoid prematurely declaring a turn finished right after submission before
			// Gemini.app has rendered stop_button / sidebar busy status (10 polls ≈ 15s),
			// or during brief tool-call transitions in Task mode (4 polls ≈ 6s).
			minIdlePolls := 2
			if !sawRunning {
				minIdlePolls = 10
			} else if mode == ModeTask && resultFile != "" {
				minIdlePolls = 4
			}
			if stableIdlePolls < minIdlePolls {
				continue
			}

			// Before concluding a background conversation (!isCurrentConv) is finished without result.md,
			// inspect it once with --select-if-needed so a waiting confirmation card (e.g. "允许") is
			// auto-approved instead of prematurely failing or hanging.
			if !isCurrentConv && convID != "" {
				if ist, iserr, acquired := r.inspectConvUnderLock(turnCtx, cfg.InspectTimeout, convID, cfg.AutoApprove); acquired {
					lastActiveOrInspect = time.Now()
					if iserr == nil && ist != nil {
						emitProgress(ist.ProgressSteps)
						if ist.AllowClicked {
							notify("Auto-approved Gemini.app tool confirmation card (background check).")
						}
						if ist.IsRunning || ist.HasStopButton || ist.SidebarBusy || ist.HasAllowButton || ist.AllowClicked {
							sawRunning = true
							stableIdlePolls = 0
							continue
						}
					}
				}
			}

			// Re-check result.md right before taking the read lock in case it just landed.
			if text, ok := readResultFile(); ok {
				return &Response{
					ConvID:          convID,
					Text:            text,
					ResultFile:      resultFile,
					Source:          "result.md",
					FallbackModelID: fallbackModelID,
				}, nil
			}

			// Fallback (or Ask mode): read reply via native AX helper (copy-button with clipboard restore).
			replyRes, rerr := r.readReplyUnderLock(turnCtx, cfg.ReadReplyTimeout, convID)
			if rerr != nil {
				if text, ok := readResultFile(); ok {
					return &Response{
						ConvID:          convID,
						Text:            text,
						ResultFile:      resultFile,
						Source:          "result.md",
						FallbackModelID: fallbackModelID,
					}, nil
				}
				// If ReadReply saw stop/allow buttons on the selected conversation, Gemini is still running.
				if replyRes != nil && replyRes.IsRunning {
					sawRunning = true
					stableIdlePolls = 0
					continue
				}
				// If copy-button is not rendered yet (e.g. still generating or mid-tool gap), keep polling
				// up to 6 times instead of prematurely failing the turn.
				isCopyNotFound := (replyRes != nil && replyRes.Code == 15) || strings.Contains(strings.ToLower(rerr.Error()), "copy-button not found")
				if isCopyNotFound && copyNotFoundRetries < 6 {
					copyNotFoundRetries++
					stableIdlePolls = 0
					if copyNotFoundRetries == 1 {
						notify("Waiting for Gemini.app to finish rendering response...")
					}
					continue
				}
				return nil, fmt.Errorf("read reply from Gemini.app: %w", rerr)
			}
			replyText := strings.TrimSpace(replyRes.ReplyText)
			if mode == ModeTask && resultFile != "" && isBareDoneReply(replyText) {
				if text, ok := readResultFile(); ok {
					return &Response{
						ConvID:          convID,
						Text:            text,
						ResultFile:      resultFile,
						Source:          "result.md",
						FallbackModelID: fallbackModelID,
					}, nil
				}
				retryCount := r.resultRetryCount
				if retryCount <= 0 {
					retryCount = 3
				}
				retryInterval := r.resultRetryInterval
				if retryInterval <= 0 {
					retryInterval = 2 * time.Second
				}
				for i := 1; i <= retryCount; i++ {
					notify(fmt.Sprintf("Gemini replied DONE before result.md appeared; retrying read (%d/%d)...", i, retryCount))
					select {
					case <-turnCtx.Done():
						return nil, turnCtx.Err()
					case <-time.After(retryInterval):
					}
					if text, ok := readResultFile(); ok {
						return &Response{
							ConvID:          convID,
							Text:            text,
							ResultFile:      resultFile,
							Source:          "result.md",
							FallbackModelID: fallbackModelID,
						}, nil
					}
				}
				// Last-resort recovery: check if Gemini hallucinated/spliced the task ID
				// (creating an unmarked sibling dir) or overwrote an earlier dir owned by
				// this exact same session during this attempt.
				if recoveredText, recoveredPath, ok := recoverMismatchedResultFile(resultFile, req.SessionID, attemptStartedAt); ok {
					notify(fmt.Sprintf("Recovered result.md from mismatched task path %s (expected %s)", recoveredPath, resultFile))
					return &Response{
						ConvID:          convID,
						Text:            recoveredText,
						ResultFile:      recoveredPath,
						Source:          "result.md",
						FallbackModelID: fallbackModelID,
					}, nil
				}
				return &Response{
					ConvID:          convID,
					Text:            fmt.Sprintf("[gemini-desktop-acp] Warning: Gemini replied DONE, but expected result file was not found at %s (after %d retries). Please check the conversation in Gemini.app or retry.", resultFile, retryCount),
					ResultFile:      resultFile,
					Source:          "copy-button",
					FallbackModelID: fallbackModelID,
				}, nil
			}
			return &Response{
				ConvID:          convID,
				Text:            replyText,
				ResultFile:      resultFile,
				Source:          "copy-button",
				FallbackModelID: fallbackModelID,
			}, nil
		}
	}
}

func isBareDoneReply(text string) bool {
	s := strings.TrimSpace(text)
	s = strings.Trim(s, "`*_~\"' \t\r\n")
	s = strings.TrimRight(s, ".!。！")
	return strings.EqualFold(strings.TrimSpace(s), "DONE")
}

func commonPrefixLen(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// recoverMismatchedResultFile safely recovers a result.md written during the current
// attempt when the LLM hallucinated/spliced the task directory ID (producing an unmarked
// sibling t-* directory without .task-owner) or overwrote a previous task directory owned
// by the exact same sessionID. Task directories belonging to other concurrent sessions
// (with a differing .task-owner) are strictly skipped.
func recoverMismatchedResultFile(expectedResultFile, sessionID string, attemptStartedAt time.Time) (string, string, bool) {
	expectedTaskDir := filepath.Dir(expectedResultFile)
	expectedTaskID := filepath.Base(expectedTaskDir)
	tasksRoot := filepath.Dir(expectedTaskDir)

	entries, err := os.ReadDir(tasksRoot)
	if err != nil {
		return "", "", false
	}

	cutoff := attemptStartedAt.Add(-2 * time.Second)
	wantSess := strings.TrimSpace(sessionID)

	type candidate struct {
		path      string
		text      string
		unowned   bool
		prefixLen int
		modTime   time.Time
	}
	var best *candidate

	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "t-") || e.Name() == expectedTaskID {
			continue
		}
		dirPath := filepath.Join(tasksRoot, e.Name())
		candResult := filepath.Join(dirPath, "result.md")
		fi, serr := os.Stat(candResult)
		if serr != nil || fi.IsDir() || fi.Size() == 0 {
			continue
		}
		if fi.ModTime().Before(cutoff) {
			continue
		}

		unowned := false
		ownerRaw, oerr := os.ReadFile(filepath.Join(dirPath, taskOwnerMarkerFile))
		if oerr != nil {
			if !os.IsNotExist(oerr) {
				continue
			}
			// No .task-owner marker -> directory was created by the model itself (not runner.go).
			unowned = true
		} else {
			// Legitimate runner-created dir: only recover if owned by this exact session.
			ownerSess := strings.TrimSpace(string(ownerRaw))
			if wantSess == "" || ownerSess != wantSess {
				continue
			}
		}

		raw, rerr := os.ReadFile(candResult)
		if rerr != nil {
			continue
		}
		text := strings.TrimSpace(string(raw))
		if text == "" {
			continue
		}

		c := candidate{
			path:      candResult,
			text:      text,
			unowned:   unowned,
			prefixLen: commonPrefixLen(e.Name(), expectedTaskID),
			modTime:   fi.ModTime(),
		}
		if best == nil ||
			(c.unowned && !best.unowned) ||
			(c.unowned == best.unowned && c.prefixLen > best.prefixLen) ||
			(c.unowned == best.unowned && c.prefixLen == best.prefixLen && c.modTime.After(best.modTime)) {
			cp := c
			best = &cp
		}
	}

	if best == nil {
		return "", "", false
	}
	return best.text, best.path, true
}

func pathWithinDir(target, dir string) bool {
	target = strings.TrimSpace(target)
	dir = strings.TrimSpace(dir)
	if target == "" || dir == "" {
		return false
	}
	cleanTarget := filepath.Clean(target)
	cleanDir := filepath.Clean(dir)
	if cleanTarget == cleanDir {
		return true
	}
	return strings.HasPrefix(cleanTarget, cleanDir+string(filepath.Separator))
}

func toolEventMatchesScope(ev ToolCallEvent, cwd, hubDir string) bool {
	if strings.TrimSpace(cwd) == "" {
		return true
	}
	if strings.TrimSpace(ev.Path) == "" && strings.TrimSpace(ev.Cwd) == "" {
		return true
	}
	if pathWithinDir(ev.Path, cwd) || pathWithinDir(ev.Cwd, cwd) {
		return true
	}
	if hubDir != "" && (pathWithinDir(ev.Path, hubDir) || pathWithinDir(ev.Cwd, hubDir)) {
		return true
	}
	return false
}

var auditTailSeq atomic.Int64

// auditLogTailer tails today's MCP JSONL audit log when this process is reusing
// another process's loopback MCP server so tool_call updates are still emitted.
type auditLogTailer struct {
	auditDir   string
	cwd        string
	hubDir     string
	isReused   func() bool
	onToolCall func(ToolCallEvent)
	day        string
	offset     int64
}

func newAuditLogTailer(auditDir, cwd, hubDir string, isReused func() bool, onToolCall func(ToolCallEvent)) *auditLogTailer {
	day := time.Now().Format("2006-01-02")
	var offset int64
	if st, err := os.Stat(filepath.Join(auditDir, day+".jsonl")); err == nil && !st.IsDir() {
		offset = st.Size()
	}
	return &auditLogTailer{
		auditDir:   auditDir,
		cwd:        cwd,
		hubDir:     hubDir,
		isReused:   isReused,
		onToolCall: onToolCall,
		day:        day,
		offset:     offset,
	}
}

func (t *auditLogTailer) Poll() {
	if t == nil || t.onToolCall == nil || t.auditDir == "" {
		return
	}
	if t.isReused != nil && !t.isReused() {
		return
	}
	day := time.Now().Format("2006-01-02")
	if day != t.day {
		t.day = day
		t.offset = 0
	}
	p := filepath.Join(t.auditDir, day+".jsonl")
	f, err := os.Open(p)
	if err != nil {
		return
	}
	defer f.Close()
	if st, serr := f.Stat(); serr == nil && st.Size() < t.offset {
		t.offset = 0
	}
	if _, err := f.Seek(t.offset, io.SeekStart); err != nil {
		return
	}
	reader := bufio.NewReader(f)
	for {
		line, rerr := reader.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			t.offset += int64(len(line))
			var rec mcpserver.AuditRecord
			if jerr := json.Unmarshal(line, &rec); jerr == nil && rec.Tool != "" {
				status := "completed"
				if rec.Status == "error" {
					status = "failed"
				}
				ev := ToolCallEvent{
					ID:         fmt.Sprintf("mcp-audit-%d", auditTailSeq.Add(1)),
					Tool:       rec.Tool,
					Kind:       mcpserver.ToolKind(rec.Tool),
					Title:      mcpserver.FormatToolTitle(rec),
					Status:     status,
					Path:       rec.Path,
					Cwd:        rec.Cwd,
					Command:    rec.Command,
					DurationMS: rec.DurationMS,
					Summary:    rec.Summary,
					Error:      rec.Error,
				}
				if toolEventMatchesScope(ev, t.cwd, t.hubDir) {
					t.onToolCall(ev)
				}
			}
		}
		if rerr != nil {
			break
		}
	}
}

