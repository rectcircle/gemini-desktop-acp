package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolCallEvent represents a real-time lifecycle event for a local MCP tool call.
type ToolCallEvent struct {
	ID         string
	Tool       string
	Kind       string // ACP tool kind: "read", "edit", "search", "execute", "other"
	Title      string
	Status     string // "in_progress", "completed", "failed"
	Path       string
	Cwd        string
	Command    string
	DurationMS int64
	Summary    string
	Error      string
}

var (
	toolEventMu    sync.RWMutex
	toolEventNext  atomic.Int64
	toolEventSeq   atomic.Int64
	toolEventSubs  = map[int64]func(ToolCallEvent){}
)

// SubscribeToolEvents registers a listener for live in-process MCP tool call events
// and returns an unsubscribe function.
func SubscribeToolEvents(fn func(ToolCallEvent)) func() {
	if fn == nil {
		return func() {}
	}
	id := toolEventNext.Add(1)
	toolEventMu.Lock()
	toolEventSubs[id] = fn
	toolEventMu.Unlock()
	return func() {
		toolEventMu.Lock()
		delete(toolEventSubs, id)
		toolEventMu.Unlock()
	}
}

func emitToolEvent(ev ToolCallEvent) {
	toolEventMu.RLock()
	if len(toolEventSubs) == 0 {
		toolEventMu.RUnlock()
		return
	}
	subs := make([]func(ToolCallEvent), 0, len(toolEventSubs))
	for _, fn := range toolEventSubs {
		subs = append(subs, fn)
	}
	toolEventMu.RUnlock()
	for _, fn := range subs {
		fn(ev)
	}
}

// ToolKind maps a local MCP tool name to the standard ACP tool_call kind.
func ToolKind(toolName string) string {
	switch toolName {
	case "read_file", "list_directory":
		return "read"
	case "write_file", "replace":
		return "edit"
	case "grep_search", "glob":
		return "search"
	case "run_shell_command", "manage_shell_task":
		return "execute"
	default:
		return "other"
	}
}

// FormatToolTitle produces a concise human-readable title for a tool call event.
func FormatToolTitle(rec AuditRecord) string {
	switch rec.Tool {
	case "run_shell_command":
		if cmd := truncateAuditText(rec.Command, 80); cmd != "" {
			return fmt.Sprintf("run_shell_command: %s", cmd)
		}
	case "manage_shell_task":
		if rec.Action != "" && rec.TaskID != "" {
			return fmt.Sprintf("manage_shell_task: %s (%s)", rec.Action, rec.TaskID)
		}
		if rec.Action != "" {
			return fmt.Sprintf("manage_shell_task: %s", rec.Action)
		}
	case "grep_search", "glob":
		if pat := truncateAuditText(rec.Pattern, 60); pat != "" {
			return fmt.Sprintf("%s: %s", rec.Tool, pat)
		}
	}
	if rec.Path != "" {
		base := filepath.Base(rec.Path)
		if base != "" && base != "." && base != string(filepath.Separator) {
			return fmt.Sprintf("%s: %s", rec.Tool, base)
		}
		return fmt.Sprintf("%s: %s", rec.Tool, truncateAuditText(rec.Path, 80))
	}
	return rec.Tool
}

const (
	auditRetentionDays = 14
	maxAuditTextLen    = 240
)

// AuditRecord is one NDJSON line recording a local MCP tool execution.
type AuditRecord struct {
	Timestamp  string `json:"ts"`
	Tool       string `json:"tool"`
	Path       string `json:"path,omitempty"`
	Command    string `json:"command,omitempty"`
	Cwd        string `json:"cwd,omitempty"`
	Pattern    string `json:"pattern,omitempty"`
	Action     string `json:"action,omitempty"`
	TaskID     string `json:"task_id,omitempty"`
	Bytes      int    `json:"bytes,omitempty"`
	Status     string `json:"status"` // "ok" or "error"
	DurationMS int64  `json:"duration_ms"`
	Summary    string `json:"summary,omitempty"`
	Error      string `json:"error,omitempty"`
}

// AuditLogger appends daily JSONL audit logs with 0600 permissions and automatic retention pruning.
type AuditLogger struct {
	mu           sync.Mutex
	dir          string
	retentionDay int
	lastPruned   string
	nowFn        func() time.Time
	warnOnce     sync.Once
	warnFn       func(string)
}

var (
	defaultAuditOnce   sync.Once
	defaultAuditLogger *AuditLogger
)

// DefaultAuditDir returns ~/.local/share/gemini-desktop-acp/audit (or GEMINI_DESKTOP_AUDIT_DIR).
func DefaultAuditDir() string {
	if env := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_AUDIT_DIR")); env != "" {
		return expandPath(env)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), "gemini-desktop-acp-audit")
	}
	return filepath.Join(home, ".local", "share", "gemini-desktop-acp", "audit")
}

// DefaultAuditLogger returns the process-wide AuditLogger writing to DefaultAuditDir().
func DefaultAuditLogger() *AuditLogger {
	defaultAuditOnce.Do(func() {
		defaultAuditLogger = NewAuditLogger(DefaultAuditDir())
	})
	return defaultAuditLogger
}

// NewAuditLogger creates an AuditLogger writing daily YYYY-MM-DD.jsonl files under dir.
func NewAuditLogger(dir string) *AuditLogger {
	return &AuditLogger{
		dir:          dir,
		retentionDay: auditRetentionDays,
		nowFn:        time.Now,
	}
}

func (l *AuditLogger) now() time.Time {
	if l != nil && l.nowFn != nil {
		return l.nowFn()
	}
	return time.Now()
}

func (l *AuditLogger) warnWriteError(err error) {
	if err == nil {
		return
	}
	l.warnOnce.Do(func() {
		msg := fmt.Sprintf("[gemini-local-mcp] warning: audit log write failed (%s): %v", l.dir, err)
		if l.warnFn != nil {
			l.warnFn(msg)
			return
		}
		fmt.Fprintln(os.Stderr, msg)
	})
}

// Record appends rec as one JSON line to today's audit log file. Errors are best-effort
// and emit at most one stderr warning so they never disrupt MCP tool execution.
func (l *AuditLogger) Record(rec AuditRecord) {
	if l == nil || strings.TrimSpace(l.dir) == "" {
		return
	}
	now := l.now()
	if rec.Timestamp == "" {
		rec.Timestamp = now.Format(time.RFC3339)
	}
	rec.Summary = truncateAuditText(rec.Summary, maxAuditTextLen)
	rec.Error = truncateAuditText(rec.Error, maxAuditTextLen)

	line, err := json.Marshal(rec)
	if err != nil {
		l.warnWriteError(err)
		return
	}
	line = append(line, '\n')

	l.mu.Lock()
	defer l.mu.Unlock()

	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		l.warnWriteError(err)
		return
	}
	day := now.Format("2006-01-02")
	logPath := filepath.Join(l.dir, day+".jsonl")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		l.warnWriteError(err)
		return
	}
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		l.warnWriteError(err)
		return
	}
	if err := f.Close(); err != nil {
		l.warnWriteError(err)
		return
	}

	if l.lastPruned != day {
		l.lastPruned = day
		l.pruneOldLocked(now)
	}
}

func (l *AuditLogger) pruneOldLocked(now time.Time) {
	if l.retentionDay <= 0 {
		return
	}
	cutoff := now.AddDate(0, 0, -l.retentionDay).Format("2006-01-02")
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		stem := strings.TrimSuffix(e.Name(), ".jsonl")
		if len(stem) == 10 && stem < cutoff {
			_ = os.Remove(filepath.Join(l.dir, e.Name()))
		}
	}
}

func truncateAuditText(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" || max <= 0 {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if idx := strings.IndexByte(s, '\n'); idx >= 0 && idx < max {
		// Keep first line for concise summary, appending ellipsis if multiline.
		rest := strings.TrimSpace(s[idx+1:])
		if rest != "" {
			s = strings.TrimSpace(s[:idx]) + " ..."
		} else {
			s = strings.TrimSpace(s[:idx])
		}
	}
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "..."
	}
	return s
}

func extractResultText(res *mcp.CallToolResult) string {
	if res == nil || len(res.Content) == 0 {
		return ""
	}
	if tc, ok := res.Content[0].(*mcp.TextContent); ok && tc != nil {
		return tc.Text
	}
	return ""
}

func auditedTool[In any](
	logger *AuditLogger,
	toolName string,
	populate func(In, *AuditRecord),
	fn func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, any, error),
) func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, any, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		callID := fmt.Sprintf("mcp-%d", toolEventSeq.Add(1))
		rec := AuditRecord{
			Tool:   toolName,
			Status: "ok",
		}
		if populate != nil {
			populate(in, &rec)
		}
		kind := ToolKind(toolName)
		title := FormatToolTitle(rec)
		emitToolEvent(ToolCallEvent{
			ID:      callID,
			Tool:    toolName,
			Kind:    kind,
			Title:   title,
			Status:  "in_progress",
			Path:    rec.Path,
			Cwd:     rec.Cwd,
			Command: rec.Command,
		})

		res, out, err := fn(ctx, req, in)
		rec.DurationMS = time.Since(start).Milliseconds()
		evStatus := "completed"
		if err != nil {
			rec.Status = "error"
			rec.Error = err.Error()
			evStatus = "failed"
		} else if res != nil && res.IsError {
			rec.Status = "error"
			rec.Error = extractResultText(res)
			evStatus = "failed"
		} else {
			rec.Summary = extractResultText(res)
		}
		logger.Record(rec)
		emitToolEvent(ToolCallEvent{
			ID:         callID,
			Tool:       toolName,
			Kind:       kind,
			Title:      title,
			Status:     evStatus,
			Path:       rec.Path,
			Cwd:        rec.Cwd,
			Command:    rec.Command,
			DurationMS: rec.DurationMS,
			Summary:    truncateAuditText(rec.Summary, maxAuditTextLen),
			Error:      truncateAuditText(rec.Error, maxAuditTextLen),
		})
		return res, out, err
	}
}
