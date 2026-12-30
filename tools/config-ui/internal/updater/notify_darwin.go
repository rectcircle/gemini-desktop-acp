//go:build darwin

package updater

import (
	"fmt"
	"os/exec"
	"strings"
)

func escapeAppleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return s
}

// SendNativeNotification delivers a macOS Notification Center alert without requiring CGO or WKWebView.
func SendNativeNotification(title, body string) error {
	script := fmt.Sprintf(
		`display notification "%s" with title "%s"`,
		escapeAppleScriptString(body),
		escapeAppleScriptString(title),
	)
	return exec.Command("/usr/bin/osascript", "-e", script).Run()
}
