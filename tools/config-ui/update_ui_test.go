package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gemini-desktop-acp-config-ui/internal/cfgstore"
	"gemini-desktop-acp-config-ui/internal/updater"
)

func TestConfigServiceSetAutoCheckUpdatesTogglesLaunchAgent(t *testing.T) {
	td := t.TempDir()
	cfgPath := filepath.Join(td, "config.json")
	cfg := cfgstore.DefaultConfig()
	if err := cfgstore.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	var calls []string
	la := &updater.LaunchAgentManager{
		HomeDir: td,
		UID:     "501",
		GOOS:    "darwin",
		RunCmd: func(name string, args ...string) error {
			calls = append(calls, name+" "+strings.Join(args, " "))
			return nil
		},
	}
	svc := &ConfigService{
		configPath:     cfgPath,
		updaterMgr:     updater.NewManager("0.1.0", td, filepath.Join(td, "Downloads"), "/Applications/Gemini ACP.app"),
		launchAgentMgr: la,
	}

	enabled, err := svc.SetAutoCheckUpdates(true)
	if err != nil || !enabled {
		t.Fatalf("SetAutoCheckUpdates(true) failed: enabled=%v err=%v", enabled, err)
	}
	if !la.IsRegistered() {
		t.Fatalf("expected LaunchAgent registered when enabled")
	}
	loaded, _, err := cfgstore.Load(cfgPath)
	if err != nil || !loaded.AutoCheckUpdatesEnabled() {
		t.Fatalf("expected config auto_check_updates=true persisted, got %v err=%v", loaded.AutoCheckUpdatesEnabled(), err)
	}

	enabled, err = svc.SetAutoCheckUpdates(false)
	if err != nil || enabled {
		t.Fatalf("SetAutoCheckUpdates(false) failed: enabled=%v err=%v", enabled, err)
	}
	if la.IsRegistered() {
		t.Fatalf("expected LaunchAgent unregistered when disabled")
	}
}

func TestResolveAppBundlePath(t *testing.T) {
	got := resolveAppBundlePath("/Applications/Gemini ACP.app/Contents/MacOS/GeminiACP")
	if got != "/Applications/Gemini ACP.app" {
		t.Fatalf("resolveAppBundlePath got %q", got)
	}
	if got := resolveAppBundlePath("/usr/local/bin/GeminiACP"); got != "" {
		t.Fatalf("expected empty bundle path for non-bundle binary, got %q", got)
	}
}

func TestUpdateBannerMarkupPresent(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("frontend", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)
	for _, id := range []string{
		"globalUpdateBanner",
		"btnCheckUpdates",
		"chkAutoCheckUpdates",
		"handleUpdatePrimaryAction",
		"manualCheckUpdates",
		"toggleAutoCheckUpdates",
		"setAutoUpdateSwitchUI",
	} {
		if !strings.Contains(html, id) {
			t.Fatalf("frontend/index.html missing %q", id)
		}
	}
	// Guardrail: auto-check switch must reuse the native button.switch + role="switch" pattern
	// (no raw <input type="checkbox"> or orphaned .slider class).
	if !strings.Contains(html, `<button class="switch" id="chkAutoCheckUpdates" type="button" role="switch" aria-checked="false"`) {
		t.Fatalf("chkAutoCheckUpdates must use button.switch with role=switch and aria-checked")
	}
	if strings.Contains(html, `type="checkbox" id="chkAutoCheckUpdates"`) || strings.Contains(html, `<span class="slider">`) {
		t.Fatalf("chkAutoCheckUpdates must not use raw checkbox/.slider markup")
	}
}
