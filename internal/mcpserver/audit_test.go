package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAuditLoggerRecordsAndPrunes(t *testing.T) {
	dir := t.TempDir()
	// Pre-create an expired audit log (30 days old) and a recent one (3 days old).
	now := time.Date(2026, 12, 30, 3, 20, 0, 0, time.UTC)
	oldFile := filepath.Join(dir, "2026-11-30.jsonl")
	recentFile := filepath.Join(dir, "2026-12-27.jsonl")
	if err := os.WriteFile(oldFile, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recentFile, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	logger := NewAuditLogger(dir)
	logger.nowFn = func() time.Time { return now }

	wrapped := auditedTool(logger, "run_shell_command", func(in RunShellCommandInput, r *AuditRecord) {
		r.Command = in.Command
		r.Cwd = in.DirPath
	}, func(ctx context.Context, req *mcp.CallToolRequest, in RunShellCommandInput) (*mcp.CallToolResult, any, error) {
		return textResult("exit_code: 0\nhello"), nil, nil
	})

	_, _, err := wrapped(context.Background(), nil, RunShellCommandInput{
		Command: "go test ./...",
		DirPath: "/tmp/demo",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	todayFile := filepath.Join(dir, "2026-12-30.jsonl")
	data, err := os.ReadFile(todayFile)
	if err != nil {
		t.Fatalf("expected audit log %s: %v", todayFile, err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 audit record, got %d", len(lines))
	}
	var rec AuditRecord
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatalf("unmarshal audit record: %v", err)
	}
	if rec.Tool != "run_shell_command" || rec.Command != "go test ./..." || rec.Cwd != "/tmp/demo" || rec.Status != "ok" {
		t.Fatalf("unexpected audit record: %+v", rec)
	}

	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("expected expired audit file %s to be pruned", oldFile)
	}
	if _, err := os.Stat(recentFile); err != nil {
		t.Fatalf("expected recent audit file %s to be kept: %v", recentFile, err)
	}
}

func TestAuditLoggerWarnsOnceOnWriteFailure(t *testing.T) {
	// Point audit dir to a regular file so os.MkdirAll fails consistently.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	var warnings []string
	logger := NewAuditLogger(blocker)
	logger.warnFn = func(msg string) {
		warnings = append(warnings, msg)
	}

	wrapped := auditedTool(logger, "read_file", func(in ReadFileInput, r *AuditRecord) {
		r.Path = in.FilePath
	}, func(ctx context.Context, req *mcp.CallToolRequest, in ReadFileInput) (*mcp.CallToolResult, any, error) {
		return textResult("ok"), nil, nil
	})

	for i := 0; i < 3; i++ {
		res, _, err := wrapped(context.Background(), nil, ReadFileInput{FilePath: "/tmp/a.txt"})
		if err != nil || res == nil || res.IsError {
			t.Fatalf("audit failure must not disrupt tool call %d: res=%+v err=%v", i, res, err)
		}
	}

	if len(warnings) != 1 {
		t.Fatalf("expected exactly 1 one-time warning across 3 failed writes, got %d: %v", len(warnings), warnings)
	}
	if !strings.Contains(warnings[0], "audit log write failed") {
		t.Fatalf("unexpected warning content: %q", warnings[0])
	}
}

func TestAuditedToolEmitsToolCallLifecycleEvents(t *testing.T) {
	logger := NewAuditLogger(t.TempDir())
	var events []ToolCallEvent
	unsub := SubscribeToolEvents(func(ev ToolCallEvent) {
		events = append(events, ev)
	})
	defer unsub()

	okTool := auditedTool(logger, "read_file", func(in ReadFileInput, r *AuditRecord) {
		r.Path = in.FilePath
	}, func(ctx context.Context, req *mcp.CallToolRequest, in ReadFileInput) (*mcp.CallToolResult, any, error) {
		return textResult("hello world"), nil, nil
	})
	if _, _, err := okTool(context.Background(), nil, ReadFileInput{FilePath: "/tmp/proj/runner.go"}); err != nil {
		t.Fatalf("okTool: %v", err)
	}

	failTool := auditedTool(logger, "run_shell_command", func(in RunShellCommandInput, r *AuditRecord) {
		r.Command = in.Command
		r.Cwd = in.DirPath
	}, func(ctx context.Context, req *mcp.CallToolRequest, in RunShellCommandInput) (*mcp.CallToolResult, any, error) {
		return errResult("exit 1"), nil, nil
	})
	if _, _, err := failTool(context.Background(), nil, RunShellCommandInput{Command: "false", DirPath: "/tmp/proj"}); err != nil {
		t.Fatalf("failTool: %v", err)
	}

	if len(events) != 4 {
		t.Fatalf("expected 4 lifecycle events (2x start+end), got %d: %+v", len(events), events)
	}
	if events[0].Status != "in_progress" || events[1].Status != "completed" || events[0].ID != events[1].ID {
		t.Fatalf("unexpected read_file lifecycle: %+v -> %+v", events[0], events[1])
	}
	if events[0].Kind != "read" || !strings.Contains(events[0].Title, "runner.go") {
		t.Fatalf("unexpected read_file kind/title: %+v", events[0])
	}
	if events[2].Status != "in_progress" || events[3].Status != "failed" || events[2].ID != events[3].ID {
		t.Fatalf("unexpected run_shell_command lifecycle: %+v -> %+v", events[2], events[3])
	}
	if events[2].Kind != "execute" || !strings.Contains(events[2].Title, "false") {
		t.Fatalf("unexpected run_shell_command kind/title: %+v", events[2])
	}
}

