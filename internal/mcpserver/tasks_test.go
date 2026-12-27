package mcpserver

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestTaskManagerShortCommandNoLogFile(t *testing.T) {
	dir := t.TempDir()
	tm := NewTaskManager(dir)
	defer tm.CleanupAll()

	res, err := tm.Run(context.Background(), RunShellCommandInput{
		Command: "echo hello-sync",
		WaitMS:  5000,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Backgrounded {
		t.Fatalf("expected synchronous completion, got backgrounded=%v", res.Backgrounded)
	}
	if res.ExitCode != 0 || !strings.Contains(res.Output, "hello-sync") {
		t.Fatalf("unexpected sync result: %+v", res)
	}
	if res.LogPath != "" {
		t.Fatalf("expected no log file for fast sync command, got %q", res.LogPath)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("expected 0 log files in tasksDir for fast sync command, got %d", len(entries))
	}
}

func TestTaskManagerAutoBackgroundListAndKill(t *testing.T) {
	dir := t.TempDir()
	tm := NewTaskManager(dir)
	defer tm.CleanupAll()

	res, err := tm.Run(context.Background(), RunShellCommandInput{
		Command: "echo started-bg; sleep 60",
		WaitMS:  250,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Backgrounded || res.Status != TaskStatusRunning || res.TaskID == "" {
		t.Fatalf("expected running background task, got %+v", res)
	}
	if res.LogPath == "" {
		t.Fatalf("expected log_path to be created on background promotion")
	}
	if _, err := os.Stat(res.LogPath); err != nil {
		t.Fatalf("log file does not exist: %v", err)
	}

	listed := tm.List()
	if !strings.Contains(listed, res.TaskID) || !strings.Contains(listed, "status=running") {
		t.Fatalf("expected task in List(), got:\n%s", listed)
	}

	killedOut, err := tm.Kill(res.TaskID)
	if err != nil {
		t.Fatalf("Kill: %v", err)
	}
	if !strings.Contains(killedOut, "status: killed") {
		t.Fatalf("expected status: killed, got:\n%s", killedOut)
	}
}

func TestTaskManagerSendInputAndWait(t *testing.T) {
	dir := t.TempDir()
	tm := NewTaskManager(dir)
	defer tm.CleanupAll()

	res, err := tm.Run(context.Background(), RunShellCommandInput{
		Command:    `read line; echo "got:$line"`,
		Background: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Backgrounded || res.Status != TaskStatusRunning {
		t.Fatalf("expected running task waiting for stdin, got %+v", res)
	}

	if _, err := tm.SendInput(res.TaskID, "ping-from-test\n"); err != nil {
		t.Fatalf("SendInput: %v", err)
	}

	waitOut, err := tm.Wait(context.Background(), res.TaskID, 5000, 40)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if !strings.Contains(waitOut, "status: completed") || !strings.Contains(waitOut, "got:ping-from-test") {
		t.Fatalf("expected completed with echoed stdin, got:\n%s", waitOut)
	}
	logBytes, err := os.ReadFile(res.LogPath)
	if err != nil || !strings.Contains(string(logBytes), "got:ping-from-test") {
		t.Fatalf("expected full output persisted in log file %s, got err=%v content=%q", res.LogPath, err, string(logBytes))
	}
}
