package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const MaxLogBytes = 64 * 1024

var logMu sync.Mutex

// DefaultLogPath returns ~/.local/share/gemini-desktop-acp/updater.log.
func DefaultLogPath(homeDir string) string {
	h := strings.TrimSpace(homeDir)
	if h == "" {
		h, _ = os.UserHomeDir()
	}
	if strings.TrimSpace(h) == "" {
		return ""
	}
	return filepath.Join(h, ".local", "share", "gemini-desktop-acp", "updater.log")
}

// Logf appends a single timestamped diagnostic line to logPath (0600, 64KB cap).
// It never panics and silently ignores I/O failures so logging never breaks updates.
func Logf(logPath, format string, args ...any) {
	p := strings.TrimSpace(logPath)
	if p == "" {
		return
	}
	msg := strings.TrimSpace(fmt.Sprintf(format, args...))
	if msg == "" {
		return
	}
	line := fmt.Sprintf("[%s] [updater] %s\n", time.Now().UTC().Format(time.RFC3339), msg)

	logMu.Lock()
	defer logMu.Unlock()

	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	if info, err := os.Stat(p); err == nil && info.Size() >= MaxLogBytes {
		_ = os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}
