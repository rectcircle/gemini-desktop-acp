package cfgstore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveGeminiLaunchAppVeneerFirst(t *testing.T) {
	dir := t.TempDir()
	veneerApp := filepath.Join(dir, "MyGeminiVeneer.app")
	sysApp := filepath.Join(dir, "Gemini.app")
	for _, p := range []string{veneerApp, sysApp} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	regPath := filepath.Join(dir, "registry.json")
	regJSON := `[{"id":"g.1","name":"MyGeminiVeneer","installed_path":"` + veneerApp + `","updated_at":"2026-12-20T00:00:00Z","config":{"kind":"desktop","target_app":{"bundle_id":"com.google.GeminiMacOS","path":"/Applications/Gemini.app"}}}]`
	if err := os.WriteFile(regPath, []byte(regJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := resolveGeminiLaunchAppFrom(regPath, []string{sysApp}, os.Stat); got != veneerApp {
		t.Fatalf("expected Veneer app %q, got %q", veneerApp, got)
	}
	if got := resolveGeminiLaunchAppFrom(filepath.Join(dir, "none.json"), []string{sysApp}, os.Stat); got != sysApp {
		t.Fatalf("expected system fallback %q, got %q", sysApp, got)
	}
}

func TestIsGeminiAppInstalled(t *testing.T) {
	dir := t.TempDir()
	veneerApp := filepath.Join(dir, "MyGeminiVeneer.app")
	sysApp := filepath.Join(dir, "Gemini.app")
	missingApp := filepath.Join(dir, "MissingGemini.app")
	for _, p := range []string{veneerApp, sysApp} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	regPath := filepath.Join(dir, "registry.json")
	regJSON := `[{"id":"g.1","name":"MyGeminiVeneer","installed_path":"` + veneerApp + `","updated_at":"2026-12-20T00:00:00Z","config":{"kind":"desktop","target_app":{"bundle_id":"com.google.GeminiMacOS","path":"/Applications/Gemini.app"}}}]`
	if err := os.WriteFile(regPath, []byte(regJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	if !isGeminiAppInstalledFrom(regPath, []string{missingApp}, os.Stat) {
		t.Fatalf("expected installed=true when Veneer shortcut exists")
	}
	if !isGeminiAppInstalledFrom(filepath.Join(dir, "none.json"), []string{missingApp, sysApp}, os.Stat) {
		t.Fatalf("expected installed=true when fallback Gemini.app exists")
	}
	if isGeminiAppInstalledFrom(filepath.Join(dir, "none.json"), []string{missingApp}, os.Stat) {
		t.Fatalf("expected installed=false when neither Veneer nor fallback app exists")
	}
}
