package runner

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/rectcircle/gemini-desktop-acp/internal/config"
)

func TestTurnTimeoutDefaultAndLiveConfig(t *testing.T) {
	t.Setenv("GEMINI_DESKTOP_TURN_TIMEOUT_SEC", "")

	def := DefaultConfig()
	if def.TurnTimeout != 2*time.Hour {
		t.Fatalf("expected DefaultConfig().TurnTimeout=2h, got %v", def.TurnTimeout)
	}

	r := New(nil, nil, Config{})
	if r.Cfg.TurnTimeout != 2*time.Hour {
		t.Fatalf("expected New() fallback TurnTimeout=2h, got %v", r.Cfg.TurnTimeout)
	}

	// Verify live reload from config.json overrides TurnTimeout.
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	fc := config.DefaultConfig()
	fc.TurnTimeoutSec = 1800
	if err := config.Save(cfgPath, fc); err != nil {
		t.Fatalf("save config: %v", err)
	}
	r.Cfg.LiveConfigPath = cfgPath
	live := r.reloadLiveConfig()
	if live.TurnTimeout != 30*time.Minute {
		t.Fatalf("expected live reloaded TurnTimeout=30m, got %v", live.TurnTimeout)
	}

	// Verify env var override.
	t.Setenv("GEMINI_DESKTOP_TURN_TIMEOUT_SEC", "900")
	if got := DefaultConfig().TurnTimeout; got != 15*time.Minute {
		t.Fatalf("expected env TurnTimeout=15m, got %v", got)
	}
}
