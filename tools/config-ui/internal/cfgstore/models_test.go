package cfgstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiscoverModels_LiveSuccessWritesCache(t *testing.T) {
	stateDir := t.TempDir()
	var gotArgs []string
	res := DiscoverModels(context.Background(), ModelDiscoverOptions{
		StateDir:     stateDir,
		ACPBin:       "/fake/gemini-desktop-acp",
		ForceRefresh: true,
		RunCommand: func(ctx context.Context, bin string, args ...string) ([]byte, error) {
			gotArgs = append([]string(nil), args...)
			return []byte(`{
				"source": "live",
				"models": [
					{"modelId": "gemini-4-helium", "name": "日常帮助、Helium", "description": "Discovered from macOS Gemini.app"},
					{"modelId": "gemini-4-neon", "name": "更深入的分析、Neon"},
					{"modelId": "gemini-4-carbon", "name": "代码和复杂工作、Carbon"}
				]
			}`), nil
		},
	})

	if len(gotArgs) != 2 || gotArgs[0] != "models" || gotArgs[1] != "--refresh" {
		t.Fatalf("expected args [models --refresh], got %v", gotArgs)
	}
	if res.Source != "live" || res.Fallback {
		t.Fatalf("expected live non-fallback result, got source=%q fallback=%v", res.Source, res.Fallback)
	}
	// 3 live models + auto-appended gemini-auto
	if len(res.Models) != 4 {
		t.Fatalf("expected 4 models (3 live + gemini-auto), got %d: %+v", len(res.Models), res.Models)
	}
	if res.Models[3].ID != "gemini-auto" {
		t.Fatalf("expected trailing gemini-auto, got %q", res.Models[3].ID)
	}

	// Verify cache file was written and can be read back synchronously.
	cached := LoadCachedModelsResult(stateDir)
	if cached.Source != "cache" || cached.Fallback {
		t.Fatalf("expected cache hit after live write, got source=%q fallback=%v", cached.Source, cached.Fallback)
	}
	if len(cached.Models) != 4 || cached.Models[0].ID != "gemini-4-helium" {
		t.Fatalf("unexpected cached models: %+v", cached.Models)
	}
}

func TestDiscoverModels_LiveFailureFallsBackToCache(t *testing.T) {
	stateDir := t.TempDir()
	seed := []ModelOption{
		{ID: "gemini-5-preview", Name: "Gemini 5 Preview"},
		{ID: "gemini-4-carbon", Name: "Carbon"},
	}
	if err := SaveModelsCache(stateDir, seed, time.Now().UTC()); err != nil {
		t.Fatalf("seed cache: %v", err)
	}

	res := DiscoverModels(context.Background(), ModelDiscoverOptions{
		StateDir:     stateDir,
		ACPBin:       "/fake/gemini-desktop-acp",
		ForceRefresh: true,
		RunCommand: func(ctx context.Context, bin string, args ...string) ([]byte, error) {
			return nil, errors.New("Gemini.app not running")
		},
	})

	if res.Source != "cache" || !res.Fallback {
		t.Fatalf("expected fallback to cache, got source=%q fallback=%v", res.Source, res.Fallback)
	}
	if len(res.Models) != 3 || res.Models[0].ID != "gemini-5-preview" {
		t.Fatalf("expected cached model list preserved on failure, got %+v", res.Models)
	}
}

func TestDiscoverModels_LiveFailureAndNoCacheFallsBackToBuiltin(t *testing.T) {
	stateDir := t.TempDir()

	res := DiscoverModels(context.Background(), ModelDiscoverOptions{
		StateDir:     stateDir,
		ACPBin:       "/fake/gemini-desktop-acp",
		ForceRefresh: true,
		RunCommand: func(ctx context.Context, bin string, args ...string) ([]byte, error) {
			return nil, errors.New("timeout")
		},
	})

	if res.Source != "builtin" || !res.Fallback {
		t.Fatalf("expected fallback to builtin, got source=%q fallback=%v", res.Source, res.Fallback)
	}
	if len(res.Models) < 3 {
		t.Fatalf("expected builtin models, got %+v", res.Models)
	}
}

func TestDiscoverModels_CorruptCacheAndBadJSONFallbackToBuiltin(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "models_cache.json"), []byte("{corrupt"), 0o644); err != nil {
		t.Fatalf("write corrupt cache: %v", err)
	}

	res := DiscoverModels(context.Background(), ModelDiscoverOptions{
		StateDir: stateDir,
		ACPBin:   "/fake/gemini-desktop-acp",
		RunCommand: func(ctx context.Context, bin string, args ...string) ([]byte, error) {
			return []byte("not json at all"), nil
		},
	})

	if res.Source != "builtin" || !res.Fallback {
		t.Fatalf("expected builtin fallback on corrupt cache + invalid stdout, got source=%q fallback=%v", res.Source, res.Fallback)
	}
}

func TestDiscoverModels_FollowsDynamicListChangeAndPreservesCustomModelConfig(t *testing.T) {
	stateDir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "config.json")

	// User configures a custom GEMINI_DESKTOP_MODEL value.
	cfg := DefaultConfig()
	cfg.Model = "gemini-experimental-custom"
	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("save custom model config: %v", err)
	}
	loaded, exists, err := Load(cfgPath)
	if err != nil || !exists {
		t.Fatalf("reload config: exists=%v err=%v", exists, err)
	}
	if loaded.Model != "gemini-experimental-custom" {
		t.Fatalf("custom model not preserved: got %q", loaded.Model)
	}

	// First discovery returns model A.
	res1 := DiscoverModels(context.Background(), ModelDiscoverOptions{
		StateDir:     stateDir,
		ACPBin:       "/fake/gemini-desktop-acp",
		ForceRefresh: true,
		RunCommand: func(ctx context.Context, bin string, args ...string) ([]byte, error) {
			return []byte(`{"source":"live","models":[{"modelId":"gemini-a","name":"Model A"}]}`), nil
		},
	})
	if res1.Models[0].ID != "gemini-a" {
		t.Fatalf("expected gemini-a, got %+v", res1.Models)
	}

	// Second discovery reflects list change to model B and updates cache.
	res2 := DiscoverModels(context.Background(), ModelDiscoverOptions{
		StateDir:     stateDir,
		ACPBin:       "/fake/gemini-desktop-acp",
		ForceRefresh: true,
		RunCommand: func(ctx context.Context, bin string, args ...string) ([]byte, error) {
			return []byte(`{"source":"live","models":[{"modelId":"gemini-b","name":"Model B"}]}`), nil
		},
	})
	if res2.Models[0].ID != "gemini-b" {
		t.Fatalf("expected updated gemini-b, got %+v", res2.Models)
	}
	cached := LoadCachedModelsResult(stateDir)
	if cached.Models[0].ID != "gemini-b" {
		t.Fatalf("expected cache updated to gemini-b, got %+v", cached.Models)
	}
}

func TestLoadCachedModelsSanitizesPollutedSidebarEntries(t *testing.T) {
	dir := t.TempDir()
	polluted := `{
  "updated_at": "2026-12-29T03:11:43.87047Z",
  "models": [
    {"id": "gemini-gemini-gemini", "name": "Gemini"},
    {"id": "gemini-gemini-orca-gemini-orca", "name": "【完成】Gemini 桌面端 Orca 接入，已固定"},
    {"id": "gemini-gemini-acp-gemini-acp", "name": "“Gemini ACP 配置状态修正”，准备就绪"},
    {"id": "gemini-pro", "name": "AI Pro家庭组共享额度"},
    {"id": "gemini-4-helium", "name": "日常帮助、Helium"},
    {"id": "gemini-4-neon", "name": "更深入的分析、Neon"},
    {"id": "gemini-4-carbon", "name": "代码和复杂工作、Carbon"}
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(polluted), 0o600); err != nil {
		t.Fatal(err)
	}
	res := LoadCachedModelsResult(dir)
	if len(res.Models) != 4 {
		t.Fatalf("expected 3 real models + gemini-auto (4 total), got %d: %+v", len(res.Models), res.Models)
	}
	for _, m := range res.Models {
		if strings.HasPrefix(m.ID, "gemini-gemini-") || strings.Contains(m.Name, "Orca") || strings.Contains(m.Name, "家庭组") || m.Name == "Gemini" {
			t.Fatalf("polluted entry should have been filtered out: %+v", m)
		}
	}
}
