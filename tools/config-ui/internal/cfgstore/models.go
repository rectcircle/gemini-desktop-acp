package cfgstore

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const defaultModelDiscoverTimeout = 8 * time.Second

// ModelDiscoveryResult describes the resolved model catalog and its origin.
type ModelDiscoveryResult struct {
	Models    []ModelOption `json:"models"`
	Source    string        `json:"source"` // "live" | "cache" | "builtin"
	UpdatedAt string        `json:"updated_at,omitempty"`
	Fallback  bool          `json:"fallback"`
	Message   string        `json:"message"`
}

// ModelDiscoverOptions controls dynamic model discovery and cache fallback.
type ModelDiscoverOptions struct {
	StateDir     string
	ACPBin       string
	ForceRefresh bool
	Timeout      time.Duration
	// RunCommand can be overridden in unit tests to simulate live fetch / failure.
	RunCommand func(ctx context.Context, bin string, args ...string) ([]byte, error)
}

type modelsCachePayload struct {
	UpdatedAt string        `json:"updated_at,omitempty"`
	Models    []ModelOption `json:"models"`
}

type cliModelsOutput struct {
	Source string `json:"source"`
	Models []struct {
		ModelID     string `json:"modelId"`
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"models"`
}

func isPollutedModelOption(id, name string) bool {
	lowID := strings.ToLower(strings.TrimSpace(id))
	trimmedName := strings.TrimSpace(name)
	lowName := strings.ToLower(trimmedName)
	// Double-prefixed IDs (e.g. "gemini-gemini-orca-...") come from scraping sidebar
	// conversation titles or the "Gemini" new-chat header button.
	if strings.HasPrefix(lowID, "gemini-gemini-") || strings.EqualFold(trimmedName, "Gemini") {
		return true
	}
	for _, marker := range []string{"【", "】", "“", "”", "，已固定", "，准备就绪", ", pinned", ", ready", "家庭组", "共享额度"} {
		if strings.Contains(lowName, marker) {
			return true
		}
	}
	return false
}

// NormalizeModelOptions trims, deduplicates, filters polluted entries, and ensures gemini-auto is always available.
func NormalizeModelOptions(in []ModelOption) []ModelOption {
	seen := make(map[string]struct{}, len(in)+1)
	out := make([]ModelOption, 0, len(in)+1)
	for _, m := range in {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = id
		}
		if isPollutedModelOption(id, name) {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, ModelOption{
			ID:          id,
			Name:        name,
			Description: strings.TrimSpace(m.Description),
		})
	}
	if len(out) == 0 {
		return BuiltinModels()
	}
	if _, ok := seen["gemini-auto"]; !ok {
		out = append(out, ModelOption{
			ID:   "gemini-auto",
			Name: "自动选择 (gemini-auto)",
		})
	}
	return out
}

// LoadCachedModelsResult reads models_cache.json synchronously without blocking startup.
func LoadCachedModelsResult(stateDir string) ModelDiscoveryResult {
	p := filepath.Join(ExpandHome(stateDir), "models_cache.json")
	data, err := os.ReadFile(p)
	if err != nil {
		return ModelDiscoveryResult{
			Models:   NormalizeModelOptions(BuiltinModels()),
			Source:   "builtin",
			Fallback: true,
			Message:  "当前使用默认模型列表",
		}
	}
	var payload modelsCachePayload
	if err := json.Unmarshal(data, &payload); err != nil || len(payload.Models) == 0 {
		return ModelDiscoveryResult{
			Models:   NormalizeModelOptions(BuiltinModels()),
			Source:   "builtin",
			Fallback: true,
			Message:  "缓存不可用，已使用默认模型列表",
		}
	}
	return ModelDiscoveryResult{
		Models:    NormalizeModelOptions(payload.Models),
		Source:    "cache",
		UpdatedAt: strings.TrimSpace(payload.UpdatedAt),
		Fallback:  false,
		Message:   "已加载本地缓存列表",
	}
}

// SaveModelsCache atomically persists discovered models to <stateDir>/models_cache.json.
func SaveModelsCache(stateDir string, models []ModelOption, updatedAt time.Time) error {
	dir := ExpandHome(stateDir)
	if strings.TrimSpace(dir) == "" {
		dir = filepath.Join(ShareDir(), "state")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir state dir: %w", err)
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	// Persist the discovered models cleanly (excluding synthetic auto entry if added only for UI).
	toStore := make([]ModelOption, 0, len(models))
	seen := make(map[string]struct{}, len(models))
	for _, m := range models {
		id := strings.TrimSpace(m.ID)
		if id == "" || id == "gemini-auto" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = id
		}
		toStore = append(toStore, ModelOption{
			ID:          id,
			Name:        name,
			Description: strings.TrimSpace(m.Description),
		})
	}
	if len(toStore) == 0 {
		return fmt.Errorf("no models to cache")
	}

	payload := modelsCachePayload{
		UpdatedAt: updatedAt.UTC().Format(time.RFC3339Nano),
		Models:    toStore,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal models cache: %w", err)
	}
	raw = append(raw, '\n')

	target := filepath.Join(dir, "models_cache.json")
	tmp, err := os.CreateTemp(dir, "models_cache.*.tmp")
	if err != nil {
		return fmt.Errorf("create temp cache: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp cache: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp cache: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename models cache: %w", err)
	}
	return nil
}

// DiscoverModels fetches the user's currently selectable models via gemini-desktop-acp,
// updates models_cache.json on live success, and gracefully falls back to local cache
// or builtin defaults on any error or timeout.
func DiscoverModels(ctx context.Context, opts ModelDiscoverOptions) ModelDiscoveryResult {
	stateDir := opts.StateDir
	if strings.TrimSpace(stateDir) == "" {
		stateDir = filepath.Join(ShareDir(), "state")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultModelDiscoverTimeout
	}
	runCmd := opts.RunCommand
	if runCmd == nil {
		runCmd = defaultRunModelsCmd
	}

	bin := strings.TrimSpace(opts.ACPBin)
	if bin == "" {
		bin = ResolveACPBin("")
	}

	args := []string{"models"}
	if opts.ForceRefresh {
		args = append(args, "--refresh")
	}

	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out, err := runCmd(tctx, bin, args...)
	if err != nil {
		return fallbackModelsResult(stateDir)
	}

	parsed, ok := parseCLIModelsOutput(out)
	if !ok || len(parsed.models) == 0 {
		return fallbackModelsResult(stateDir)
	}

	switch parsed.source {
	case "live":
		now := time.Now().UTC()
		_ = SaveModelsCache(stateDir, parsed.models, now)
		return ModelDiscoveryResult{
			Models:    NormalizeModelOptions(parsed.models),
			Source:    "live",
			UpdatedAt: now.Format(time.RFC3339),
			Fallback:  false,
			Message:   "已同步当前可用模型列表",
		}
	case "cache":
		cached := LoadCachedModelsResult(stateDir)
		updatedAt := cached.UpdatedAt
		if updatedAt == "" {
			updatedAt = time.Now().UTC().Format(time.RFC3339)
		}
		return ModelDiscoveryResult{
			Models:    NormalizeModelOptions(parsed.models),
			Source:    "cache",
			UpdatedAt: updatedAt,
			Fallback:  false,
			Message:   "已加载本地缓存列表",
		}
	case "stale-cache":
		cached := LoadCachedModelsResult(stateDir)
		return ModelDiscoveryResult{
			Models:    NormalizeModelOptions(parsed.models),
			Source:    "cache",
			UpdatedAt: cached.UpdatedAt,
			Fallback:  true,
			Message:   "实时获取失败，已回退本地缓存列表",
		}
	case "fallback":
		return fallbackModelsResult(stateDir)
	default:
		// Treat valid non-empty unknown source as live discovery and cache it.
		now := time.Now().UTC()
		_ = SaveModelsCache(stateDir, parsed.models, now)
		return ModelDiscoveryResult{
			Models:    NormalizeModelOptions(parsed.models),
			Source:    "live",
			UpdatedAt: now.Format(time.RFC3339),
			Fallback:  false,
			Message:   "已同步当前可用模型列表",
		}
	}
}

type parsedCLIModels struct {
	source string
	models []ModelOption
}

func parseCLIModelsOutput(raw []byte) (parsedCLIModels, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return parsedCLIModels{}, false
	}
	// Tolerate any leading non-JSON log lines by locating the first '{'.
	if idx := strings.IndexByte(trimmed, '{'); idx > 0 {
		trimmed = trimmed[idx:]
	}
	var payload cliModelsOutput
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return parsedCLIModels{}, false
	}
	models := make([]ModelOption, 0, len(payload.Models))
	for _, item := range payload.Models {
		id := strings.TrimSpace(item.ModelID)
		if id == "" {
			id = strings.TrimSpace(item.ID)
		}
		if id == "" {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = id
		}
		models = append(models, ModelOption{
			ID:          id,
			Name:        name,
			Description: strings.TrimSpace(item.Description),
		})
	}
	return parsedCLIModels{
		source: strings.TrimSpace(payload.Source),
		models: models,
	}, len(models) > 0
}

func fallbackModelsResult(stateDir string) ModelDiscoveryResult {
	cached := LoadCachedModelsResult(stateDir)
	if cached.Source == "cache" {
		cached.Fallback = true
		cached.Message = "实时获取失败，已回退本地缓存列表"
		return cached
	}
	return ModelDiscoveryResult{
		Models:   NormalizeModelOptions(BuiltinModels()),
		Source:   "builtin",
		Fallback: true,
		Message:  "实时获取失败，已回退默认模型列表",
	}
}

func defaultRunModelsCmd(ctx context.Context, bin string, args ...string) ([]byte, error) {
	if strings.TrimSpace(bin) == "" {
		return nil, fmt.Errorf("acp binary path is empty")
	}
	if _, err := os.Stat(bin); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	return cmd.Output()
}
