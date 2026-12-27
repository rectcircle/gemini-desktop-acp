package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveGeminiLaunchAppFromVeneerRegistry(t *testing.T) {
	dir := t.TempDir()
	oldApp := filepath.Join(dir, "Gemini-Old.app")
	newApp := filepath.Join(dir, "Gemini (代理).app")
	sysApp := filepath.Join(dir, "Gemini.app")
	for _, p := range []string{oldApp, newApp, sysApp} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	regPath := filepath.Join(dir, "registry.json")
	regJSON := `[
		{
			"id": "web.gemini.1",
			"name": "Gemini Web",
			"installed_path": "` + oldApp + `",
			"updated_at": "2026-12-27T10:00:00+08:00",
			"config": {"kind": "webapp", "target_app": {"bundle_id": "com.google.GeminiMacOS"}}
		},
		{
			"id": "gemini-old.1111",
			"name": "Gemini-Old",
			"installed_path": "` + oldApp + `",
			"updated_at": "2026-12-10T10:00:00+08:00",
			"config": {"kind": "desktop", "target_app": {"path": "/Applications/Gemini.app", "bundle_id": "com.google.GeminiMacOS"}}
		},
		{
			"id": "gemini-custom.2222",
			"name": "Gemini (代理)",
			"installed_path": "` + newApp + `",
			"updated_at": "2026-12-20T10:00:00+08:00",
			"config": {"kind": "desktop", "target_app": {"path": "/Applications/Gemini.app", "bundle_id": "com.google.GeminiMacOS"}}
		},
		{
			"id": "gemini-missing.3333",
			"name": "Gemini-Deleted",
			"installed_path": "` + filepath.Join(dir, "Deleted.app") + `",
			"updated_at": "2026-12-25T10:00:00+08:00",
			"config": {"kind": "desktop", "target_app": {"path": "/Applications/Gemini.app", "bundle_id": "com.google.GeminiMacOS"}}
		}
	]`
	if err := os.WriteFile(regPath, []byte(regJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	got := resolveGeminiLaunchAppFrom(regPath, []string{sysApp}, os.Stat)
	if got != newApp {
		t.Fatalf("expected newest existing Veneer desktop app %q, got %q", newApp, got)
	}
}

func TestResolveGeminiLaunchAppFallbackToSystemDefault(t *testing.T) {
	dir := t.TempDir()
	sysApp := filepath.Join(dir, "Gemini.app")
	if err := os.MkdirAll(sysApp, 0o755); err != nil {
		t.Fatal(err)
	}

	missingReg := filepath.Join(dir, "nonexistent-registry.json")
	got := resolveGeminiLaunchAppFrom(missingReg, []string{filepath.Join(dir, "Gemini-Proxy.app"), sysApp}, os.Stat)
	if got != sysApp {
		t.Fatalf("expected system fallback %q, got %q", sysApp, got)
	}
}
