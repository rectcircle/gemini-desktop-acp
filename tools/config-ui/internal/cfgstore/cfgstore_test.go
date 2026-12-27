package cfgstore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigSaveLoadAndValidate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	cfg, exists, err := Load(p)
	if err != nil || exists {
		t.Fatalf("expected missing default config, got exists=%v err=%v", exists, err)
	}
	if cfg.Model != DefaultModel || cfg.Mode != DefaultMode {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	cfg.Model = "gemini-4-carbon"
	cfg.Mode = "ask"
	cfg.PreferredTool = DefaultPreferredToolName
	cfg.AutoApprove = BoolPtr(false)
	cfg.MaxConcurrency = 4
	if err := Save(p, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	got, exists, err := Load(p)
	if err != nil || !exists {
		t.Fatalf("Load failed: exists=%v err=%v", exists, err)
	}
	if got.Model != "gemini-4-carbon" || got.Mode != "ask" || got.AutoApproveEnabled() || got.MaxConcurrency != 4 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
}

func TestLoadCachedModelsFallbackAndFile(t *testing.T) {
	dir := t.TempDir()
	if got := LoadCachedModels(dir); len(got) < 3 {
		t.Fatalf("expected builtin fallback models, got %+v", got)
	}
	raw := `{"models":[{"id":"gemini-4-neon","name":"Neon"},{"id":"gemini-4-carbon","name":"Carbon"}]}`
	if err := os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	got := LoadCachedModels(dir)
	if len(got) != 3 || got[2].ID != "gemini-auto" {
		t.Fatalf("expected 2 cached + gemini-auto, got %+v", got)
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
		raw := `{"max_concurrency":20,"dispatch_cooldown_ms":100,"bg_inspect_sec":300,"turn_timeout_sec":86400}`
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		got, exists, err := Load(p)
		if err != nil || !exists {
			t.Fatalf("Load failed: exists=%v err=%v", exists, err)
		}
		if got.MaxConcurrency != 20 || got.DispatchCooldownMS != 100 || got.BgInspectSec != 300 || got.TurnTimeoutSec != 86400 {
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
		mutate func(*Config)
	}{
		{"turn_timeout_sec below min", func(c *Config) { c.TurnTimeoutSec = 10 }},
		{"turn_timeout_sec above max", func(c *Config) { c.TurnTimeoutSec = 86401 }},
		{"max_concurrency above max", func(c *Config) { c.MaxConcurrency = 21 }},
		{"dispatch_cooldown_ms below min", func(c *Config) { c.DispatchCooldownMS = 50 }},
		{"dispatch_cooldown_ms above max", func(c *Config) { c.DispatchCooldownMS = 60001 }},
		{"bg_inspect_sec below min", func(c *Config) { c.BgInspectSec = 2 }},
		{"bg_inspect_sec above max", func(c *Config) { c.BgInspectSec = 301 }},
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
