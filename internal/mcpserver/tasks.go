package mcpserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	defaultWaitMS      = 15000
	maxWaitMS          = 30000
	backgroundProbeMS  = 500
	defaultTailLines   = 80
	maxTailLines       = 500
	maxInlineLogBytes  = 8192
	maxRetainedTasks   = 50
	maxInMemoryLogCap  = 256 * 1024
)

// TaskStatus represents the lifecycle state of a shell task.
type TaskStatus string

const (
	TaskStatusRunning   TaskStatus = "running"
	TaskStatusCompleted TaskStatus = "completed"
	TaskStatusFailed    TaskStatus = "failed"
	TaskStatusKilled    TaskStatus = "killed"
	TaskStatusTimedOut  TaskStatus = "timed_out"
)

// hybridLogWriter buffers output in memory for fast synchronous commands, and
// switches seamlessly to streaming directly into a log file when promoted to background.
type hybridLogWriter struct {
	mu       sync.Mutex
	mem      bytes.Buffer
	file     *os.File
	logPath  string
	totalLen int64
}

func (w *hybridLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.totalLen += int64(len(p))
	if w.file != nil {
		return w.file.Write(p)
	}
	if w.mem.Len() < maxInMemoryLogCap {
		remain := maxInMemoryLogCap - w.mem.Len()
		if len(p) > remain {
			w.mem.Write(p[:remain])
		} else {
			w.mem.Write(p)
		}
	}
	return len(p), nil
}

// promoteToFile flushes buffered output to logPath and redirects all subsequent writes to disk.
func (w *hybridLogWriter) promoteToFile(logPath string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if w.mem.Len() > 0 {
		if _, err := f.Write(w.mem.Bytes()); err != nil {
			_ = f.Close()
			return err
		}
		w.mem.Reset()
	}
	w.file = f
	w.logPath = logPath
	return nil
}

func (w *hybridLogWriter) closeFile() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
}

func (w *hybridLogWriter) readAllMemory() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.mem.String()
}

func (w *hybridLogWriter) tail(maxLines, maxBytes int) string {
	w.mu.Lock()
	logPath := w.logPath
	if w.file != nil {
		_ = w.file.Sync()
	}
	memSnap := ""
	if logPath == "" {
		memSnap = w.mem.String()
	}
	w.mu.Unlock()

	if logPath != "" {
		return readTailFromFile(logPath, maxLines, maxBytes)
	}
	return tailString(memSnap, maxLines, maxBytes)
}

func readTailFromFile(path string, maxLines, maxBytes int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() == 0 {
		return ""
	}
	// Read at most 64KB from the tail of the file to bound I/O.
	readCap := int64(65536)
	if int64(maxBytes)*4 > readCap {
		readCap = int64(maxBytes) * 4
	}
	start := int64(0)
	if fi.Size() > readCap {
		start = fi.Size() - readCap
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return ""
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	return tailString(string(buf), maxLines, maxBytes)
}

func tailString(s string, maxLines, maxBytes int) string {
	if s == "" {
		return ""
	}
	if maxLines <= 0 {
		maxLines = defaultTailLines
	}
	if maxBytes <= 0 {
		maxBytes = maxInlineLogBytes
	}
	lines := strings.Split(s, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	out := strings.Join(lines, "\n")
	if len(out) > maxBytes {
		out = out[len(out)-maxBytes:]
	}
	return out
}

// ShellTask tracks one running or recently finished background shell command.
type ShellTask struct {
	mu        sync.Mutex
	ID        string
	Command   string
	DirPath   string
	PID       int
	PGID      int
	StartedAt time.Time
	EndedAt   time.Time
	Status    TaskStatus
	ExitCode  int
	LogPath   string

	cmd    *exec.Cmd
	stdin  io.WriteCloser
	logW   *hybridLogWriter
	done   chan struct{}
	cancel context.CancelFunc
	killed bool
}

func (t *ShellTask) snapshot() (status TaskStatus, exitCode int, startedAt, endedAt time.Time, logPath string, pid int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Status, t.ExitCode, t.StartedAt, t.EndedAt, t.LogPath, t.PID
}

// TaskManager owns the process-wide table of background shell tasks.
type TaskManager struct {
	mu       sync.Mutex
	tasksDir string
	tasks    map[string]*ShellTask
}

var (
	defaultTMOnce sync.Once
	defaultTM     *TaskManager
)

// DefaultTasksDir returns ~/.local/share/gemini-desktop-acp/state/tasks.
func DefaultTasksDir() string {
	if stateDir := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_STATE_DIR")); stateDir != "" {
		return filepath.Join(expandPath(stateDir), "tasks")
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return filepath.Join(os.TempDir(), "gemini-local-mcp-tasks")
	}
	return filepath.Join(home, ".local", "share", "gemini-desktop-acp", "state", "tasks")
}

// DefaultTaskManager returns the process-wide singleton TaskManager shared across
// all stateless HTTP MCP requests.
func DefaultTaskManager() *TaskManager {
	defaultTMOnce.Do(func() {
		defaultTM = NewTaskManager(DefaultTasksDir())
	})
	return defaultTM
}

// NewTaskManager creates a TaskManager storing background task logs under tasksDir.
func NewTaskManager(tasksDir string) *TaskManager {
	if strings.TrimSpace(tasksDir) == "" {
		tasksDir = DefaultTasksDir()
	}
	return &TaskManager{
		tasksDir: tasksDir,
		tasks:    make(map[string]*ShellTask),
	}
}

var strippedChildEnvKeys = map[string]bool{
	"ORCA_AGENT_SESSION_ID":          true,
	"ORCA_AGENT_SESSION_SPAWN_TOKEN": true,
	"ORCA_BOT_TOOLS_TOKEN":           true,
	"ORCA_PROVIDER_TREE":             true,
}

func sanitizedChildEnv(base []string) []string {
	out := make([]string, 0, len(base))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if ok && strippedChildEnvKeys[k] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func newTaskID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "task_" + hex.EncodeToString(b[:])
}

// RunResult is returned by TaskManager.Run for both synchronous and backgrounded commands.
type RunResult struct {
	Backgrounded bool
	TaskID       string
	PID          int
	Status       TaskStatus
	ExitCode     int
	TimedOut     bool
	Output       string
	LogPath      string
	Elapsed      time.Duration
}

// Run executes a shell command. If it completes within waitMS (and background=false),
// it returns synchronously with zero disk files created. Otherwise it promotes the task
// to background, flushes logs to a file under tasksDir, and returns immediately with task_id + log_path.
func (m *TaskManager) Run(reqCtx context.Context, in RunShellCommandInput) (*RunResult, error) {
	if strings.TrimSpace(in.Command) == "" {
		return nil, errors.New("command is required")
	}

	waitMS := in.WaitMS
	if in.Background {
		if waitMS <= 0 || waitMS > backgroundProbeMS {
			waitMS = backgroundProbeMS
		}
	} else {
		if waitMS <= 0 {
			waitMS = defaultWaitMS
		}
		if waitMS > maxWaitMS {
			waitMS = maxWaitMS
		}
	}

	var procCtx context.Context
	var procCancel context.CancelFunc
	if in.TimeoutSec > 0 {
		timeout := in.TimeoutSec
		if timeout > 86400 {
			timeout = 86400
		}
		procCtx, procCancel = context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	} else {
		procCtx, procCancel = context.WithCancel(context.Background())
	}

	shell := resolveUserShell()
	cmd := exec.CommandContext(procCtx, shell, "-c", in.Command)
	cmd.Env = sanitizedChildEnv(os.Environ())
	if cwd := expandPath(in.DirPath); cwd != "" {
		cmd.Dir = cwd
	}
	// Run each command in its own process group so Kill terminates the entire process tree.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	logW := &hybridLogWriter{}
	cmd.Stdout = logW
	cmd.Stderr = logW
	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		procCancel()
		return nil, fmt.Errorf("create stdin pipe: %w", err)
	}

	startedAt := time.Now()
	if err := cmd.Start(); err != nil {
		_ = stdinPipe.Close()
		procCancel()
		return nil, fmt.Errorf("start command: %w", err)
	}

	pid := cmd.Process.Pid
	pgid := pid
	if g, gerr := syscall.Getpgid(pid); gerr == nil && g > 0 {
		pgid = g
	}

	task := &ShellTask{
		ID:        newTaskID(),
		Command:   in.Command,
		DirPath:   expandPath(in.DirPath),
		PID:       pid,
		PGID:      pgid,
		StartedAt: startedAt,
		Status:    TaskStatusRunning,
		cmd:       cmd,
		stdin:     stdinPipe,
		logW:      logW,
		done:      make(chan struct{}),
		cancel:    procCancel,
	}

	go func() {
		defer close(task.done)
		waitErr := cmd.Wait()
		endedAt := time.Now()
		exitCode := 0
		status := TaskStatusCompleted
		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				exitCode = exitErr.ExitCode()
			} else {
				exitCode = -1
			}
			status = TaskStatusFailed
		}

		task.mu.Lock()
		if task.killed {
			status = TaskStatusKilled
		} else if errors.Is(procCtx.Err(), context.DeadlineExceeded) {
			status = TaskStatusTimedOut
		}
		task.Status = status
		task.ExitCode = exitCode
		task.EndedAt = endedAt
		if task.stdin != nil {
			_ = task.stdin.Close()
			task.stdin = nil
		}
		task.mu.Unlock()
		logW.closeFile()
		procCancel()
	}()

	waitTimer := time.NewTimer(time.Duration(waitMS) * time.Millisecond)
	defer waitTimer.Stop()

	select {
	case <-task.done:
		// Fast path: finished synchronously within waitMS — zero disk files created!
		st, code, _, ended, _, _ := task.snapshot()
		return &RunResult{
			Backgrounded: false,
			PID:          pid,
			Status:       st,
			ExitCode:     code,
			TimedOut:     st == TaskStatusTimedOut,
			Output:       logW.readAllMemory(),
			Elapsed:      ended.Sub(startedAt),
		}, nil

	case <-waitTimer.C:
		// Slow/long command: promote to tracked background task and stream output to log file.
		return m.promoteToBackground(task), nil

	case <-reqCtx.Done():
		// Caller canceled the MCP request: promote so output isn't lost, or let caller manage it.
		return m.promoteToBackground(task), nil
	}
}

func (m *TaskManager) promoteToBackground(task *ShellTask) *RunResult {
	logPath := filepath.Join(m.tasksDir, task.ID+".log")
	if err := task.logW.promoteToFile(logPath); err == nil {
		task.mu.Lock()
		task.LogPath = logPath
		task.mu.Unlock()
	}

	m.mu.Lock()
	m.tasks[task.ID] = task
	m.pruneLocked()
	m.mu.Unlock()

	st, code, started, _, lp, pid := task.snapshot()
	return &RunResult{
		Backgrounded: true,
		TaskID:       task.ID,
		PID:          pid,
		Status:       st,
		ExitCode:     code,
		Output:       task.logW.tail(defaultTailLines, maxInlineLogBytes),
		LogPath:      lp,
		Elapsed:      time.Since(started),
	}
}

func (m *TaskManager) pruneLocked() {
	if len(m.tasks) <= maxRetainedTasks {
		return
	}
	var completed []*ShellTask
	for _, t := range m.tasks {
		st, _, _, _, _, _ := t.snapshot()
		if st != TaskStatusRunning {
			completed = append(completed, t)
		}
	}
	sort.Slice(completed, func(i, j int) bool {
		return completed[i].StartedAt.Before(completed[j].StartedAt)
	})
	for len(m.tasks) > maxRetainedTasks && len(completed) > 0 {
		oldest := completed[0]
		completed = completed[1:]
		delete(m.tasks, oldest.ID)
		_, _, _, _, lp, _ := oldest.snapshot()
		if lp != "" {
			_ = os.Remove(lp)
		}
	}
}

func (m *TaskManager) get(taskID string) (*ShellTask, error) {
	id := strings.TrimSpace(taskID)
	if id == "" {
		return nil, errors.New("task_id is required")
	}
	m.mu.Lock()
	t, ok := m.tasks[id]
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("task %q not found", id)
	}
	return t, nil
}

// List returns a formatted summary of all tracked background tasks (newest first).
func (m *TaskManager) List() string {
	m.mu.Lock()
	list := make([]*ShellTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		list = append(list, t)
	}
	m.mu.Unlock()

	if len(list) == 0 {
		return "No background shell tasks."
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].StartedAt.After(list[j].StartedAt)
	})
	var sb strings.Builder
	for _, t := range list {
		st, code, started, ended, lp, pid := t.snapshot()
		elapsed := time.Since(started)
		if !ended.IsZero() {
			elapsed = ended.Sub(started)
		}
		cmdPreview := t.Command
		if len(cmdPreview) > 80 {
			cmdPreview = cmdPreview[:80] + "..."
		}
		sb.WriteString(fmt.Sprintf("- %s | status=%s | pid=%d | exit_code=%d | elapsed=%s | cmd=%q | log=%s\n",
			t.ID, st, pid, code, elapsed.Round(time.Millisecond), cmdPreview, lp))
	}
	return sb.String()
}

// Status returns the current state and recent tail output of taskID.
func (m *TaskManager) Status(taskID string, tailLines int) (string, error) {
	t, err := m.get(taskID)
	if err != nil {
		return "", err
	}
	return formatTaskStatus(t, tailLines), nil
}

// Wait blocks up to waitMS for taskID to finish, returning its latest status and tail output.
func (m *TaskManager) Wait(ctx context.Context, taskID string, waitMS, tailLines int) (string, error) {
	t, err := m.get(taskID)
	if err != nil {
		return "", err
	}
	if waitMS <= 0 {
		waitMS = defaultWaitMS
	}
	if waitMS > maxWaitMS {
		waitMS = maxWaitMS
	}
	timer := time.NewTimer(time.Duration(waitMS) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-t.done:
	case <-timer.C:
	case <-ctx.Done():
	}
	return formatTaskStatus(t, tailLines), nil
}

// SendInput writes input to the stdin pipe of a running task.
func (m *TaskManager) SendInput(taskID, input string) (string, error) {
	t, err := m.get(taskID)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	if t.Status != TaskStatusRunning || t.stdin == nil {
		st := t.Status
		t.mu.Unlock()
		return "", fmt.Errorf("task %s is not running (status=%s)", taskID, st)
	}
	w := t.stdin
	t.mu.Unlock()

	if _, err := io.WriteString(w, input); err != nil {
		return "", fmt.Errorf("write stdin to %s: %w", taskID, err)
	}
	return fmt.Sprintf("Sent %d bytes to %s.", len(input), taskID), nil
}

// Kill terminates the entire process group of taskID (SIGTERM -> 1.5s -> SIGKILL).
func (m *TaskManager) Kill(taskID string) (string, error) {
	t, err := m.get(taskID)
	if err != nil {
		return "", err
	}
	killTaskGroup(t)
	return formatTaskStatus(t, 40), nil
}

// CleanupAll terminates all still-running background tasks (called on ACP / HTTP server shutdown).
func (m *TaskManager) CleanupAll() {
	m.mu.Lock()
	running := make([]*ShellTask, 0)
	for _, t := range m.tasks {
		st, _, _, _, _, _ := t.snapshot()
		if st == TaskStatusRunning {
			running = append(running, t)
		}
	}
	m.mu.Unlock()

	for _, t := range running {
		killTaskGroup(t)
	}
}

func killTaskGroup(t *ShellTask) {
	t.mu.Lock()
	if t.Status != TaskStatusRunning {
		t.mu.Unlock()
		return
	}
	t.killed = true
	pgid := t.PGID
	if t.stdin != nil {
		_ = t.stdin.Close()
		t.stdin = nil
	}
	t.mu.Unlock()

	if pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}
	select {
	case <-t.done:
		return
	case <-time.After(1500 * time.Millisecond):
	}
	if pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
	t.cancel()
	select {
	case <-t.done:
	case <-time.After(500 * time.Millisecond):
	}
}

func formatTaskStatus(t *ShellTask, tailLines int) string {
	if tailLines <= 0 {
		tailLines = defaultTailLines
	}
	if tailLines > maxTailLines {
		tailLines = maxTailLines
	}
	st, code, started, ended, lp, pid := t.snapshot()
	elapsed := time.Since(started)
	if !ended.IsZero() {
		elapsed = ended.Sub(started)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("task_id: %s\n", t.ID))
	sb.WriteString(fmt.Sprintf("status: %s\n", st))
	sb.WriteString(fmt.Sprintf("pid: %d\n", pid))
	if st != TaskStatusRunning {
		sb.WriteString(fmt.Sprintf("exit_code: %d\n", code))
	}
	sb.WriteString(fmt.Sprintf("elapsed: %s\n", elapsed.Round(time.Millisecond)))
	if lp != "" {
		sb.WriteString(fmt.Sprintf("log_path: %s\n", lp))
	}
	tailOut := t.logW.tail(tailLines, maxInlineLogBytes)
	if tailOut != "" {
		sb.WriteString("--- output (tail) ---\n")
		sb.WriteString(tailOut)
		if !strings.HasSuffix(tailOut, "\n") {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}
