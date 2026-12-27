package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultWhenMissing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nonexistent.json")
	cfg, exists, err := Load(p)
	if err != nil {
		t.Fatalf("Load missing file returned error: %v", err)
	}
	if exists {
		t.Fatal("expected exists=false for missing file")
	}
	if cfg.Mode != DefaultMode || cfg.Model != DefaultModel || !cfg.AutoApproveEnabled() {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.MaxConcurrency != DefaultMaxConcurrency || cfg.DispatchCooldownMS != DefaultDispatchCooldownMS || cfg.BgInspectSec != DefaultBgInspectSec {
		t.Fatalf("unexpected numeric defaults: %+v", cfg)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	off := false
	in := DefaultConfig()
	in.Mode = "ask"
	in.Model = "gemini-4-carbon"
	in.AutoApprove = &off
	in.PreferredTool = "@gemini-local-mcp"
	in.PromptLang = "zh"
	in.MaxConcurrency = 5
	in.DispatchCooldownMS = 1200
	in.BgInspectSec = 30
	in.BundleMatch = ""
	in.MCPDisclaimerAcceptedAt = "2026-12-24T00:00:00Z"

	if err := Save(p, in); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	got, exists, err := Load(p)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if !exists {
		t.Fatal("expected exists=true")
	}
	if got.Mode != "ask" || got.Model != "gemini-4-carbon" || got.AutoApproveEnabled() {
		t.Fatalf("basic fields mismatch: %+v", got)
	}
	if got.PreferredTool != "@gemini-local-mcp" || got.PromptLang != "zh" {
		t.Fatalf("tool/lang mismatch: %+v", got)
	}
	if got.MaxConcurrency != 5 || got.DispatchCooldownMS != 1200 || got.BgInspectSec != 30 {
		t.Fatalf("numeric fields mismatch: %+v", got)
	}
	if got.BundleMatch != "" {
		t.Fatalf("expected explicit empty BundleMatch to be preserved, got %q", got.BundleMatch)
	}
	if got.MCPDisclaimerAcceptedAt != "2026-12-24T00:00:00Z" {
		t.Fatalf("expected disclaimer timestamp preserved, got %q", got.MCPDisclaimerAcceptedAt)
	}
}

func TestValidateRejectsOutOfBounds(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxConcurrency = 99
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for max_concurrency=99")
	}
	cfg = DefaultConfig()
	cfg.Mode = "invalid"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for invalid mode")
	}
}

func TestApplyFileDefaultsEnvPrecedence(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	cfg := DefaultConfig()
	cfg.Model = "gemini-4-carbon"
	cfg.Mode = "ask"
	cfg.PreferredTool = "@gemini-local-mcp"
	if err := Save(p, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	// Explicit process env should override config.json; unset env should be populated from config.json.
	t.Setenv("GEMINI_DESKTOP_MODEL", "gemini-4-helium")
	os.Unsetenv("GEMINI_DESKTOP_MODE")
	os.Unsetenv("GEMINI_DESKTOP_PREFERRED_TOOL")
	t.Cleanup(func() {
		os.Unsetenv("GEMINI_DESKTOP_MODE")
		os.Unsetenv("GEMINI_DESKTOP_PREFERRED_TOOL")
	})

	if err := ApplyFileDefaults(p); err != nil {
		t.Fatalf("ApplyFileDefaults failed: %v", err)
	}
	if got := os.Getenv("GEMINI_DESKTOP_MODEL"); got != "gemini-4-helium" {
		t.Fatalf("env override failed: got %q, want gemini-4-helium", got)
	}
	if got := os.Getenv("GEMINI_DESKTOP_MODE"); got != "ask" {
		t.Fatalf("config default not applied: got %q, want ask", got)
	}
	if got := os.Getenv("GEMINI_DESKTOP_PREFERRED_TOOL"); got != "@gemini-local-mcp" {
		t.Fatalf("preferred_tool not applied: got %q", got)
	}
}
