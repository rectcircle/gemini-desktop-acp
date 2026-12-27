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
