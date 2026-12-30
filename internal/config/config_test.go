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

func TestLoadClampsOutOfBoundsHandEditedConfig(t *testing.T) {
	t.Run("below min clamped", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "config.json")
		raw := `{"max_concurrency":1,"dispatch_cooldown_ms":10,"bg_inspect_sec":1,"turn_timeout_sec":5}`
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		got, exists, err := Load(p)
		if err != nil || !exists {
			t.Fatalf("Load failed: exists=%v err=%v", exists, err)
		}
		if got.MaxConcurrency != 1 || got.DispatchCooldownMS != 100 || got.BgInspectSec != 3 || got.TurnTimeoutSec != 30 {
			t.Fatalf("expected lower bounds clamped, got: %+v", got)
		}
	})

	t.Run("above max clamped", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "config.json")
		raw := `{"max_concurrency":999,"dispatch_cooldown_ms":999999,"bg_inspect_sec":9999,"turn_timeout_sec":999999999}`
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		got, exists, err := Load(p)
		if err != nil || !exists {
			t.Fatalf("Load failed: exists=%v err=%v", exists, err)
		}
		if got.MaxConcurrency != 20 || got.DispatchCooldownMS != 60000 || got.BgInspectSec != 300 || got.TurnTimeoutSec != 86400 {
			t.Fatalf("expected upper bounds clamped, got: %+v", got)
		}
	})

	t.Run("valid and boundary values preserved", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "config.json")
		raw := `{"max_concurrency":20,"dispatch_cooldown_ms":100,"bg_inspect_sec":300,"turn_timeout_sec":30}`
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		got, exists, err := Load(p)
		if err != nil || !exists {
			t.Fatalf("Load failed: exists=%v err=%v", exists, err)
		}
		if got.MaxConcurrency != 20 || got.DispatchCooldownMS != 100 || got.BgInspectSec != 300 || got.TurnTimeoutSec != 30 {
			t.Fatalf("expected boundary values preserved, got: %+v", got)
		}
	})

	t.Run("non-positive still falls back to default", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "config.json")
		raw := `{"max_concurrency":-3,"dispatch_cooldown_ms":0,"bg_inspect_sec":-1,"turn_timeout_sec":-5}`
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		got, exists, err := Load(p)
		if err != nil || !exists {
			t.Fatalf("Load failed: exists=%v err=%v", exists, err)
		}
		if got.MaxConcurrency != DefaultMaxConcurrency || got.DispatchCooldownMS != DefaultDispatchCooldownMS || got.BgInspectSec != DefaultBgInspectSec || got.TurnTimeoutSec != DefaultTurnTimeoutSec {
			t.Fatalf("expected defaults for non-positive values, got: %+v", got)
		}
	})
}

func TestSaveStillRejectsOutOfBounds(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*FileConfig)
	}{
		{"turn_timeout_sec below min", func(c *FileConfig) { c.TurnTimeoutSec = 10 }},
		{"turn_timeout_sec above max", func(c *FileConfig) { c.TurnTimeoutSec = 86401 }},
		{"max_concurrency above max", func(c *FileConfig) { c.MaxConcurrency = 21 }},
		{"dispatch_cooldown_ms below min", func(c *FileConfig) { c.DispatchCooldownMS = 50 }},
		{"dispatch_cooldown_ms above max", func(c *FileConfig) { c.DispatchCooldownMS = 60001 }},
		{"bg_inspect_sec below min", func(c *FileConfig) { c.BgInspectSec = 2 }},
		{"bg_inspect_sec above max", func(c *FileConfig) { c.BgInspectSec = 301 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.json")
			cfg := DefaultConfig()
			tc.mutate(&cfg)
			if err := Save(p, cfg); err == nil {
				t.Fatalf("expected Save to reject %s, got nil error", tc.name)
			}
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("expected config file not written on Save rejection")
			}
		})
	}
}
