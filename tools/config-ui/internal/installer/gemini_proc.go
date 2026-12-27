package installer

import (
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// RunningProcess represents a live OS process entry parsed from `ps`.
type RunningProcess struct {
	PID  int
	Path string
}

// ParseRunningGeminiPID picks the best running Gemini main app PID from `ps -axo pid=,comm=` output.
// It matches both Veneer-wrapped clones (e.g. .../Library/Caches/Veneer/clones/.../Gemini.app/Contents/MacOS/Gemini)
// and standard Gemini.app main executables, excluding helper/widget/launcher processes.
// When multiple instances exist, Veneer-wrapped instances are strictly preferred.
func ParseRunningGeminiPID(psOutput string) (pid int, path string, ok bool) {
	var fallbackPID int
	var fallbackPath string

	for _, rawLine := range strings.Split(psOutput, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, " ", 2)
		if len(fields) < 2 {
			continue
		}
		p, err := strconv.Atoi(strings.TrimSpace(fields[0]))
		if err != nil || p <= 0 {
			continue
		}
		comm := strings.TrimSpace(fields[1])
		if !isGeminiMainExecutable(comm) {
			continue
		}
		if strings.Contains(comm, "/Veneer/") || strings.Contains(strings.ToLower(comm), "veneer") {
			return p, comm, true
		}
		if fallbackPID == 0 {
			fallbackPID = p
			fallbackPath = comm
		}
	}
	if fallbackPID > 0 {
		return fallbackPID, fallbackPath, true
	}
	return 0, "", false
}

func isGeminiMainExecutable(comm string) bool {
	// Match exact main binary suffix inside any Gemini.app bundle (including Veneer clones),
	// excluding PlugIns (GeminiWidgetExtension) and Helpers (GeminiAppLauncher, crashpad_handler).
	return strings.HasSuffix(comm, "/Gemini.app/Contents/MacOS/Gemini")
}

// FindRunningGeminiPID probes running macOS processes for an existing Gemini instance
// (including Veneer-wrapped clones) without launching any application.
func FindRunningGeminiPID(ctx context.Context) (int, string, bool) {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(cctx, "ps", "-axo", "pid=,comm=")
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return 0, "", false
	}
	return ParseRunningGeminiPID(out.String())
}

// ActivateRunningGemini activates an already-running Gemini process (preferring Veneer clones).
// It NEVER launches /Applications/Gemini.app.
func ActivateRunningGemini(ctx context.Context) (int, string, bool) {
	pid, path, ok := FindRunningGeminiPID(ctx)
	if !ok {
		return 0, "", false
	}
	_ = activateProcessByPID(pid)
	return pid, path, true
}
