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

func TestAuditLoggerPerTurnIsolationAndPruning(t *testing.T) {
	dir := t.TempDir()
	turnsDir := filepath.Join(dir, "turns")
	if err := os.MkdirAll(turnsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	expiredTurn := filepath.Join(turnsDir, "turn-oldexpired01.jsonl")
	if err := os.WriteFile(expiredTurn, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().AddDate(0, 0, -20)
	if err := os.Chtimes(expiredTurn, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	logger := NewAuditLogger(dir)
	wrapped := auditedTool(logger, "run_shell_command", func(in RunShellCommandInput, r *AuditRecord) {
		r.TurnID = strings.TrimSpace(in.TurnID)
		r.Command = in.Command
		r.RawInput = map[string]any{"command": in.Command}
	}, func(ctx context.Context, req *mcp.CallToolRequest, in RunShellCommandInput) (*mcp.CallToolResult, any, error) {
		return textResult("exit_code: 0\nhello"), nil, nil
	})

	// Valid turn_id writes in_progress + ok to turns/<turn_id>.jsonl.
	if _, _, err := wrapped(context.Background(), nil, RunShellCommandInput{TurnID: "turn-abc12345", Command: "echo hi"}); err != nil {
		t.Fatalf("wrapped valid turn_id failed: %v", err)
	}
	turnFile := TurnAuditPath(dir, "turn-abc12345")
	raw, err := os.ReadFile(turnFile)
	if err != nil {
		t.Fatalf("expected turn audit file %s: %v", turnFile, err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lifecycle lines (in_progress + ok), got %d:\n%s", len(lines), string(raw))
	}
	var startRec, endRec AuditRecord
	if err := json.Unmarshal([]byte(lines[0]), &startRec); err != nil {
		t.Fatalf("unmarshal start record: %v", err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &endRec); err != nil {
		t.Fatalf("unmarshal end record: %v", err)
	}
	if startRec.Status != "in_progress" || endRec.Status != "ok" {
		t.Fatalf("unexpected statuses: start=%q end=%q", startRec.Status, endRec.Status)
	}
	if startRec.CallID == "" || startRec.CallID != endRec.CallID {
		t.Fatalf("expected matching non-empty call_id, got start=%q end=%q", startRec.CallID, endRec.CallID)
	}
	if startRec.RawInput["command"] != "echo hi" || endRec.RawInput != nil {
		t.Fatalf("expected raw_input only on start record, got start=%v end=%v", startRec.RawInput, endRec.RawInput)
	}
	if startRec.Title != "Run shell command" {
		t.Fatalf("expected clean action title without duplicated command, got %q", startRec.Title)
	}
	if endRec.Summary != "exit_code: 0\nhello" {
		t.Fatalf("expected multiline summary preserved without first-newline truncation, got %q", endRec.Summary)
	}
	if _, err := os.Stat(expiredTurn); !os.IsNotExist(err) {
		t.Fatalf("expected expired turn audit file %s to be pruned", expiredTurn)
	}

	// Invalid/traversal turn_id degrades gracefully to daily YYYY-MM-DD.jsonl without failing execution.
	if _, _, err := wrapped(context.Background(), nil, RunShellCommandInput{TurnID: "../escape", Command: "pwd"}); err != nil {
		t.Fatalf("wrapped invalid turn_id should degrade gracefully: %v", err)
	}
	dailyFile := filepath.Join(dir, time.Now().Format("2006-01-02")+".jsonl")
	if _, err := os.Stat(dailyFile); err != nil {
		t.Fatalf("expected fallback daily audit file %s: %v", dailyFile, err)
	}
}

