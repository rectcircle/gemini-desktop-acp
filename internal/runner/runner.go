package runner

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gemini-desktop-acp/internal/ax"
	"gemini-desktop-acp/internal/lock"
	"gemini-desktop-acp/internal/pool"
)

const (
	ModeTask             = "task"
	ModeAsk              = "ask"
	mcpUnavailableMarker = "[MCP_UNAVAILABLE"
	maxTranscriptBytes   = 200 * 1024
	keepTranscriptBytes  = 160 * 1024
)

var errConvNotFound = errors.New("conversation not found in Gemini.app sidebar")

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

// Config controls timeouts and behavior of the Gemini Desktop runner.
type Config struct {
	DefaultMode       string
	DispatchLock      time.Duration
	DispatchCooldown  time.Duration
	MaxConcurrency    int
	BgInspectInterval time.Duration
	TurnTimeout       time.Duration
	PollInterval      time.Duration
	AutoApprove       bool
	TaskDirName       string
	HubDir            string
	PreferredTool     string
	PromptLang        string // "auto" (default), "zh", or "en"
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
		return filepath.Join(home, ".local", "share", "gemini-desktop-acp", "workspace")
	}
	return filepath.Join(os.TempDir(), "gemini-desktop-acp-workspace")
}

// DefaultConfig returns sensible production defaults with optional env overrides.
func DefaultConfig() Config {
	cooldownMs := envInt("GEMINI_DESKTOP_DISPATCH_COOLDOWN_MS", 2500)
	maxConc := envInt("GEMINI_DESKTOP_MAX_CONCURRENCY", 3)
	bgInspectSec := envInt("GEMINI_DESKTOP_BG_INSPECT_SEC", 18)
	preferredTool := envString("GEMINI_DESKTOP_PREFERRED_TOOL", "")
	promptLang := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_PROMPT_LANG"))
	return Config{
		DefaultMode:       ModeTask,
		DispatchLock:      60 * time.Second,
		DispatchCooldown:  time.Duration(cooldownMs) * time.Millisecond,
		MaxConcurrency:    maxConc,
		BgInspectInterval: time.Duration(bgInspectSec) * time.Second,
		TurnTimeout:       10 * time.Minute,
		PollInterval:      1500 * time.Millisecond,
		AutoApprove:       true,
		TaskDirName:       ".gemini-task",
		HubDir:            defaultHubDir(),
		PreferredTool:     preferredTool,
		PromptLang:        promptLang,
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
	OnStatus    func(status string) // optional progress callback for ACP updates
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
	Driver ax.Driver
	Store  *pool.Store
	Cfg    Config
}

// New creates a Runner.
func New(driver ax.Driver, store *pool.Store, cfg Config) *Runner {
	if cfg.DefaultMode == "" {
		cfg.DefaultMode = ModeTask
	}
	if cfg.DispatchLock <= 0 {
		cfg.DispatchLock = 60 * time.Second
	}
	if cfg.TurnTimeout <= 0 {
		cfg.TurnTimeout = 10 * time.Minute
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
		sb.WriteString(" 下的图片/音频/视频附件、prior_context.md 与下方 result.md）：优先使用 Gemini 原生文件工具读写（原生支持完整的多模态看图与听音频，且只需对该固定专属目录授权一次）。\n")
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
		sb.WriteString("（仅当用户明确要求修改代码或执行操作时才改动业务项目文件）。\n")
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
	sb.WriteString(" (only modify project files when explicitly requested).\n")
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

// RunTurn dispatches one user turn to macOS Gemini.app and returns the reply.
// Following GeminiDock's concurrency pattern, dispatch.lock is held ONLY during
// the UI submission window and released immediately before waiting for completion.
func (r *Runner) RunTurn(ctx context.Context, req Request) (*Response, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("prompt is empty")
	}
	mode := req.Mode
	if mode == "" {
		mode = r.Cfg.DefaultMode
	}
	cwd := req.Cwd
	if cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cwd = wd
		}
	}

	turnCtx, cancel := context.WithTimeout(ctx, r.Cfg.TurnTimeout)
	defer cancel()

	notify := func(msg string) {
		if req.OnStatus != nil {
			req.OnStatus(msg)
		}
	}

	// Prepare Task-mode handoff directory inside the dedicated global HubDir
	// (never pollutes project repositories or triggers large-repo backups in Gemini.app).
	stateDir := filepath.Dir(r.Store.DispatchLockPath())
	hubDir := r.Cfg.HubDir
	if strings.TrimSpace(hubDir) == "" {
		hubDir = defaultHubDir()
	}
	tasksRoot := filepath.Join(hubDir, "tasks")
	pruneOldTaskDirs(tasksRoot, 24*time.Hour)

	zh := useChinesePrompt(r.Cfg.PromptLang)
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
		payloadPrompt = buildTaskPrompt(cwd, hubDir, taskID, resultFile, priorContextFile, actualUserPrompt, r.Cfg.PreferredTool, savedAttachments, req.ConvID != "", zh)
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
	if r.Cfg.MaxConcurrency > 0 {
		slotLock, serr := lock.AcquireSlot(turnCtx, stateDir, r.Cfg.MaxConcurrency)
		if serr != nil {
			return nil, fmt.Errorf("acquire concurrency slot: %w", serr)
		}
		defer func() { _ = slotLock.Release() }()
	}

	convID := req.ConvID
	currentPrompt := payloadPrompt
	recreatedDeleted := false
	mcpRetried := false
	for attempt := 0; attempt < 3; attempt++ {
		resp, err := r.executeAttempt(turnCtx, req, mode, cwd, convID, currentPrompt, resultFile, stateDir, notify)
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
					currentPrompt = buildTaskPrompt(cwd, hubDir, taskID, resultFile, priorContextFile, actualUserPrompt, r.Cfg.PreferredTool, savedAttachments, false, zh)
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
		// If result.md was not written and the reply indicates the preferred MCP tool was
		// temporarily unmounted (e.g. first turn after context compaction), silently retry
		// once on the same conversation so the client re-injects the MCP tool catalog.
		if !mcpRetried && resp.Source != "result.md" && convID != "" &&
			isMCPUnavailableReply(resp.Text, r.Cfg.PreferredTool) {
			mcpRetried = true
			notify(fmt.Sprintf("检测到 %s 暂时未挂载（可能刚触发上下文压缩），正在同一会话自动重试一次...", r.Cfg.PreferredTool))
			currentPrompt = buildMCPRetryPrompt(r.Cfg.PreferredTool, resultFile, zh)
			continue
		}
		appendTranscript(stateDir, req.SessionID, priorContextText, actualUserPrompt, resp.Text)
		return resp, nil
	}
	return nil, errors.New("unexpected retry loop termination")
}

func (r *Runner) executeAttempt(
	turnCtx context.Context,
	req Request,
	mode, cwd, convID, payloadPrompt, resultFile, stateDir string,
	notify func(string),
) (*Response, error) {
	// Acquire instant dispatch lock ONLY for cooldown pacing + model switch + UI submission.
	notify("Acquiring Gemini.app dispatch lock...")
	lockCtx, lockCancel := context.WithTimeout(turnCtx, r.Cfg.DispatchLock)
	fl, err := lock.Acquire(lockCtx, r.Store.DispatchLockPath())
	lockCancel()
	if err != nil {
		return nil, fmt.Errorf("acquire dispatch lock: %w", err)
	}

	// Enforce minimum pacing between UI dispatches across all processes.
	lastDispatchFile := filepath.Join(stateDir, "last_dispatch.ts")
	if r.Cfg.DispatchCooldown > 0 {
		if raw, rerr := os.ReadFile(lastDispatchFile); rerr == nil {
			if prevMs, perr := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); perr == nil {
				elapsed := time.Since(time.UnixMilli(prevMs))
				if wait := r.Cfg.DispatchCooldown - elapsed; wait > 0 {
					select {
					case <-turnCtx.Done():
						_ = fl.Release()
						return nil, turnCtx.Err()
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
		if swRes, merr := r.Driver.SwitchModel(turnCtx, req.Model); merr != nil {
			if turnCtx.Err() != nil {
				_ = fl.Release()
				return nil, turnCtx.Err()
			}
			notify(fmt.Sprintf("Model switch to %s skipped: %v", req.Model, merr))
		} else if swRes != nil && swRes.ModelFallback {
			fallbackModelID = swRes.FallbackModelID
			fallbackLabel := fallbackModelID
			if fallbackLabel == "" {
				fallbackLabel = swRes.Model
			}
			notify(fmt.Sprintf("模型 %s 未解锁或触发跳转浏览器，已自动降级回上一个模型：%s", req.Model, swRes.Model))
			dispatchPrompt = buildModelFallbackPrompt(req.Model, fallbackLabel, swRes.Model, payloadPrompt, useChinesePrompt(r.Cfg.PromptLang))
		}
	}

	notify("Dispatching prompt to Gemini.app in background...")
	var submitRes *ax.Result
	if convID != "" {
		submitRes, err = r.Driver.ContinueConv(turnCtx, convID, dispatchPrompt)
	} else {
		mountDir := ""
		if mode == ModeTask {
			mountDir = r.Cfg.HubDir
			if strings.TrimSpace(mountDir) == "" {
				mountDir = defaultHubDir()
			}
		}
		submitRes, err = r.Driver.Dispatch(turnCtx, "", dispatchPrompt, mode == ModeTask, mountDir)
	}
	_ = os.WriteFile(lastDispatchFile, []byte(strconv.FormatInt(time.Now().UnixMilli(), 10)), 0o600)
	// Release dispatch lock immediately after UI submission so other Orca tabs can dispatch!
	_ = fl.Release()

	if err != nil {
		if convID != "" && isConvNotFoundErr(submitRes, err) {
			return nil, fmt.Errorf("%w: %v", errConvNotFound, err)
		}
		return nil, fmt.Errorf("submit to Gemini.app: %w", err)
	}
	if submitRes != nil && submitRes.ConvID != "" {
		convID = submitRes.ConvID
		_ = r.Store.RegisterSlot(convID, cwd)
	}

	// Wait for Gemini.app to finish generating (without holding dispatch.lock).
	notify(fmt.Sprintf("Waiting for Gemini.app response (conv=%s)...", convID))
	ticker := time.NewTicker(r.Cfg.PollInterval)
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
			// Best-effort stop if canceled by Orca user.
			stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = r.Driver.StopConv(stopCtx, convID)
			stopCancel()
			return nil, turnCtx.Err()

		case <-ticker.C:
			st, serr := r.Driver.ConvStatus(turnCtx, convID, r.Cfg.AutoApprove, false)
			if serr != nil {
				consecutiveErrs++
				notify(fmt.Sprintf("conv-status poll error (%d/5): %v", consecutiveErrs, serr))
				if consecutiveErrs >= 5 {
					return nil, fmt.Errorf("conv-status failed %d times: %w", consecutiveErrs, serr)
				}
				continue
			}
			consecutiveErrs = 0
			emitProgress(st.ProgressSteps)
			if st.AllowClicked {
				notify("Auto-approved Gemini.app tool confirmation card.")
			}

			isCurrentConv := convID == "" || st.ActiveConvID == "" || st.ActiveConvID == convID
			if isCurrentConv {
				lastActiveOrInspect = time.Now()
			} else if r.Cfg.BgInspectInterval > 0 && time.Since(lastActiveOrInspect) >= r.Cfg.BgInspectInterval {
				// Low-frequency background inspection: briefly acquire dispatch.lock, switch to this
				// conversation to check/approve any waiting confirmation card and sync progress steps.
				inspectCtx, inspectCancel := context.WithTimeout(turnCtx, 10*time.Second)
				ifl, ilerr := lock.Acquire(inspectCtx, r.Store.DispatchLockPath())
				inspectCancel()
				if ilerr == nil {
					ist, iserr := r.Driver.ConvStatus(turnCtx, convID, r.Cfg.AutoApprove, true)
					_ = ifl.Release()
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
				inspectCtx, inspectCancel := context.WithTimeout(turnCtx, 10*time.Second)
				ifl, ilerr := lock.Acquire(inspectCtx, r.Store.DispatchLockPath())
				inspectCancel()
				if ilerr == nil {
					ist, iserr := r.Driver.ConvStatus(turnCtx, convID, r.Cfg.AutoApprove, true)
					_ = ifl.Release()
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
			readLockCtx, readLockCancel := context.WithTimeout(turnCtx, 15*time.Second)
			rfl, rlerr := lock.Acquire(readLockCtx, r.Store.DispatchLockPath())
			readLockCancel()
			if rlerr != nil {
				return nil, fmt.Errorf("acquire lock to read reply: %w", rlerr)
			}
			replyRes, rerr := r.Driver.ReadReply(turnCtx, convID)
			_ = rfl.Release()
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
			if strings.EqualFold(replyText, "DONE") {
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
