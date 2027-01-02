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

const (
	auditRetentionDays = 14
	maxAuditTextLen    = 1600
)

var auditCallSeq atomic.Int64

// AuditRecord is one NDJSON line recording a local MCP tool execution lifecycle event.
type AuditRecord struct {
	Timestamp  string         `json:"ts"`
	CallID     string         `json:"call_id,omitempty"`
	TurnID     string         `json:"turn_id,omitempty"`
	Tool       string         `json:"tool"`
	Kind       string         `json:"kind,omitempty"`
	Title      string         `json:"title,omitempty"`
	Path       string         `json:"path,omitempty"`
	Command    string         `json:"command,omitempty"`
	Cwd        string         `json:"cwd,omitempty"`
	Pattern    string         `json:"pattern,omitempty"`
	Action     string         `json:"action,omitempty"`
	TaskID     string         `json:"task_id,omitempty"`
	Bytes      int            `json:"bytes,omitempty"`
	RawInput   map[string]any `json:"raw_input,omitempty"`
	Status     string         `json:"status"` // "in_progress", "ok", or "error"
	DurationMS int64          `json:"duration_ms,omitempty"`
	Summary    string         `json:"summary,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// IsValidTurnID validates that turnID is a safe single path segment (no slashes or traversal).
func IsValidTurnID(turnID string) bool {
	if len(turnID) < 4 || len(turnID) > 64 {
		return false
	}
	for i := 0; i < len(turnID); i++ {
		c := turnID[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

// TurnAuditPath returns the per-turn JSONL audit file path under auditDir.
func TurnAuditPath(auditDir, turnID string) string {
	return filepath.Join(auditDir, "turns", turnID+".jsonl")
}

// ToolKind maps a local MCP tool name to the ACP tool_call kind vocabulary.
func ToolKind(tool string) string {
	switch tool {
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

// FormatToolTitle builds a concise human-readable action title for an MCP tool call.
// Primary arguments (command/file_path/pattern) are intentionally omitted here because
// ACP clients (such as Orca) render rawInput alongside title on the same row.
func FormatToolTitle(rec AuditRecord) string {
	switch rec.Tool {
	case "read_file":
		return "Read file"
	case "write_file":
		return "Write file"
	case "replace":
		return "Edit file"
	case "list_directory":
		return "List directory"
	case "grep_search":
		return "Grep search"
	case "glob":
		return "Glob"
	case "run_shell_command":
		return "Run shell command"
	case "manage_shell_task":
		if rec.Action != "" {
			return "Shell task (" + rec.Action + ")"
		}
		return "Manage shell task"
	default:
		if rec.Tool != "" {
			return rec.Tool
		}
		return "MCP tool"
	}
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

// Record appends rec as one JSON line. When rec.TurnID is a valid turn ID, it writes
// to <dir>/turns/<turn_id>.jsonl (per-turn isolated, no midnight rollover); otherwise it
// falls back to <dir>/YYYY-MM-DD.jsonl. Errors are best-effort and emit at most one
// stderr warning so they never disrupt MCP tool execution.
func (l *AuditLogger) Record(rec AuditRecord) {
	if l == nil || strings.TrimSpace(l.dir) == "" {
		return
	}
	now := l.now()
	if rec.Timestamp == "" {
		rec.Timestamp = now.Format(time.RFC3339)
	}
	if rec.Kind == "" {
		rec.Kind = ToolKind(rec.Tool)
	}
	if rec.Title == "" {
		rec.Title = FormatToolTitle(rec)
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

	day := now.Format("2006-01-02")
	var targetDir, logPath string
	if IsValidTurnID(rec.TurnID) {
		targetDir = filepath.Join(l.dir, "turns")
		logPath = TurnAuditPath(l.dir, rec.TurnID)
	} else {
		targetDir = l.dir
		logPath = filepath.Join(l.dir, day+".jsonl")
	}

	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		l.warnWriteError(err)
		return
	}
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
	cutoffTime := now.AddDate(0, 0, -l.retentionDay)
	cutoff := cutoffTime.Format("2006-01-02")
	if entries, err := os.ReadDir(l.dir); err == nil {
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
	turnsDir := filepath.Join(l.dir, "turns")
	if entries, err := os.ReadDir(turnsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			if info, ierr := e.Info(); ierr == nil && info.ModTime().Before(cutoffTime) {
				_ = os.Remove(filepath.Join(turnsDir, e.Name()))
			}
		}
	}
}

func truncateAuditText(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" || max <= 0 {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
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
		base := AuditRecord{
			Tool: toolName,
			Kind: ToolKind(toolName),
		}
		if populate != nil {
			populate(in, &base)
		}
		base.Title = FormatToolTitle(base)
		hasTurn := IsValidTurnID(base.TurnID)
		if hasTurn {
			base.CallID = fmt.Sprintf("tc-%s-%d", base.TurnID, auditCallSeq.Add(1))
			startRec := base
			startRec.Status = "in_progress"
			logger.Record(startRec)
		}

		start := time.Now()
		res, out, err := fn(ctx, req, in)

		endRec := base
		endRec.Status = "ok"
		endRec.DurationMS = time.Since(start).Milliseconds()
		if err != nil {
			endRec.Status = "error"
			endRec.Error = err.Error()
		} else if res != nil && res.IsError {
			endRec.Status = "error"
			endRec.Error = extractResultText(res)
		} else {
			endRec.Summary = extractResultText(res)
		}
		// Keep raw_input on the start record; omit redundant copy on completion for per-turn logs.
		if hasTurn {
			endRec.RawInput = nil
		}
		logger.Record(endRec)
		return res, out, err
	}
}
