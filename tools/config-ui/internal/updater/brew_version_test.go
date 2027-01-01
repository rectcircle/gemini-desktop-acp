package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func writePlistWithVersion(t *testing.T, appPath, shortVer string) {
	t.Helper()
	contents := filepath.Join(appPath, "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatalf("mkdir Contents: %v", err)
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key>
	<string>cn.rectcircle.geminidesktopacp</string>
	<key>CFBundleShortVersionString</key>
	<string>%s</string>
	<key>CFBundleVersion</key>
	<string>%s</string>
</dict>
</plist>
`, shortVer, shortVer)
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatalf("write Info.plist: %v", err)
	}
}

func TestShouldAutoCloseAfterBrewUpgrade(t *testing.T) {
	cases := []struct {
		installed string
		latest    string
		want      bool
	}{
		{"0.2.0", "0.2.0", true},
		{"v0.2.0", "0.2.0", true},
		{"0.2.0", "V0.2.0", true},
		{" 0.2.0 ", " 0.2.0 ", true},
		{"0.1.0", "0.2.0", false},
		{"0.2.1", "0.2.0", false},
		{"", "0.2.0", false},
		{"0.2.0", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		if got := ShouldAutoCloseAfterBrewUpgrade(tc.installed, tc.latest); got != tc.want {
			t.Fatalf("ShouldAutoCloseAfterBrewUpgrade(%q, %q) = %v, want %v", tc.installed, tc.latest, got, tc.want)
		}
	}
}

func TestReadBundleShortVersionAndCaskroomFallback(t *testing.T) {
	td := t.TempDir()
	appsBundle := filepath.Join(td, "Applications", "Gemini ACP.app")
	caskDir := filepath.Join(td, "Caskroom", "gemini-acp")
	caskBundle := filepath.Join(caskDir, "0.1.0", "Gemini ACP.app")

	writePlistWithVersion(t, appsBundle, "0.1.0")
	writePlistWithVersion(t, caskBundle, "0.1.0")

	if got := ReadBundleShortVersion(appsBundle); got != "0.1.0" {
		t.Fatalf("ReadBundleShortVersion(appsBundle) = %q, want 0.1.0", got)
	}
	if got := ReadBundleShortVersion(filepath.Join(td, "Missing.app")); got != "" {
		t.Fatalf("expected empty for missing app, got %q", got)
	}

	// Simulate brew upgrade updating /Applications/Gemini ACP.app to 0.2.0 while
	// the running process originally launched from Caskroom 0.1.0.
	writePlistWithVersion(t, appsBundle, "0.2.0")

	gotFromApps := readInstalledVersionOnDisk(appsBundle, []string{caskDir}, appsBundle)
	if gotFromApps != "0.2.0" {
		t.Fatalf("apps path should read 0.2.0, got %q", gotFromApps)
	}
	gotFromCask := readInstalledVersionOnDisk(caskBundle, []string{caskDir}, appsBundle)
	if gotFromCask != "0.2.0" {
		t.Fatalf("caskroom path should prefer upgraded /Applications bundle 0.2.0, got %q", gotFromCask)
	}
}
