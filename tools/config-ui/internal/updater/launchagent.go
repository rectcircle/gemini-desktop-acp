package updater

import (
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	LaunchAgentLabel         = "cn.rectcircle.geminidesktopacp.updater"
	LaunchAgentIntervalSec   = 21600 // 6 hours
	LaunchAgentNiceValue     = 10
	BackgroundCheckArg       = "--update-check"
)

type LaunchAgentManager struct {
	HomeDir string
	UID     string
	GOOS    string
	RunCmd  func(name string, args ...string) error
}

func NewLaunchAgentManager() *LaunchAgentManager {
	home, _ := os.UserHomeDir()
	return &LaunchAgentManager{
		HomeDir: home,
		UID:     strconv.Itoa(os.Getuid()),
		GOOS:    runtime.GOOS,
		RunCmd: func(name string, args ...string) error {
			return exec.Command(name, args...).Run()
		},
	}
}

func (l *LaunchAgentManager) PlistPath() string {
	return filepath.Join(l.HomeDir, "Library", "LaunchAgents", LaunchAgentLabel+".plist")
}

func RenderLaunchAgentPlist(execPath string) string {
	escapedExec := html.EscapeString(strings.TrimSpace(execPath))
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>%s</string>
	</array>
	<key>StartInterval</key>
	<integer>%d</integer>
	<key>RunAtLoad</key>
	<false/>
	<key>ProcessType</key>
	<string>Background</string>
	<key>LowPriorityIO</key>
	<true/>
	<key>LowPriorityBackgroundIO</key>
	<true/>
	<key>Nice</key>
	<integer>%d</integer>
	<key>StandardOutPath</key>
	<string>/dev/null</string>
	<key>StandardErrorPath</key>
	<string>/dev/null</string>
</dict>
</plist>
`, LaunchAgentLabel, escapedExec, BackgroundCheckArg, LaunchAgentIntervalSec, LaunchAgentNiceValue)
}

func (l *LaunchAgentManager) domainTarget() string {
	uid := strings.TrimSpace(l.UID)
	if uid == "" {
		uid = strconv.Itoa(os.Getuid())
	}
	return "gui/" + uid
}

func (l *LaunchAgentManager) Register(execPath string) error {
	if l.GOOS != "darwin" {
		return nil
	}
	execPath = strings.TrimSpace(execPath)
	if execPath == "" {
		return fmt.Errorf("empty executable path for LaunchAgent")
	}
	plistPath := l.PlistPath()
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return err
	}
	content := RenderLaunchAgentPlist(execPath)
	tmp := plistPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, plistPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	domain := l.domainTarget()
	// Idempotent unload of any existing registration before bootstrapping.
	_ = l.RunCmd("launchctl", "bootout", domain, plistPath)
	return l.RunCmd("launchctl", "bootstrap", domain, plistPath)
}

func (l *LaunchAgentManager) Unregister(downloadsDir string) error {
	if l.GOOS == "darwin" {
		plistPath := l.PlistPath()
		_ = l.RunCmd("launchctl", "bootout", l.domainTarget(), plistPath)
		_ = os.Remove(plistPath)
	}
	cleanupPartFiles(downloadsDir)
	return nil
}

func (l *LaunchAgentManager) IsRegistered() bool {
	if l.GOOS != "darwin" {
		return false
	}
	_, err := os.Stat(l.PlistPath())
	return err == nil
}

func (l *LaunchAgentManager) NeedsRepair(execPath string) bool {
	if l.GOOS != "darwin" {
		return false
	}
	data, err := os.ReadFile(l.PlistPath())
	if err != nil {
		return true
	}
	want := "<string>" + html.EscapeString(strings.TrimSpace(execPath)) + "</string>"
	return !strings.Contains(string(data), want)
}

// IsAppRemovedOrTrashed reports whether the executable path is inside Trash or no longer exists.
func IsAppRemovedOrTrashed(execPath string) bool {
	p := filepath.Clean(strings.TrimSpace(execPath))
	if p == "" || p == "." {
		return true
	}
	if strings.Contains(p, "/.Trash/") || strings.HasSuffix(p, "/.Trash") {
		return true
	}
	if _, err := os.Stat(p); err != nil {
		return true
	}
	return false
}

func cleanupPartFiles(downloadsDir string) {
	if strings.TrimSpace(downloadsDir) == "" {
		return
	}
	matches, err := filepath.Glob(filepath.Join(downloadsDir, "GeminiACP-*.dmg.part"))
	if err != nil {
		return
	}
	for _, m := range matches {
		_ = os.Remove(m)
	}
}
