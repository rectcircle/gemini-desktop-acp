package main

import (
	"errors"
	"os"
	"os/exec"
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
		"openNativeUpdateDialog",
		"hideUpdateBannerForSession",
		"manualCheckUpdates",
		"toggleAutoCheckUpdates",
		"setAutoUpdateSwitchUI",
		"update-state-changed",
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
	// Guardrail (F-1): collectConfigFromForm must preserve auto_check_updates so saving other settings never resets it.
	if !strings.Contains(html, `auto_check_updates: !!base.auto_check_updates`) {
		t.Fatalf("collectConfigFromForm must include auto_check_updates: !!base.auto_check_updates")
	}
	// Guardrail (F-3): frontend must subscribe to throttled update-download-progress events.
	if !strings.Contains(html, `window.mygo.on('update-download-progress'`) {
		t.Fatalf("frontend/index.html must subscribe to update-download-progress")
	}
	// Guardrail: manual update check feedback must live inside the version row (#aboutVersionRow),
	// never inside the auto-check updates row (#aboutAutoUpdateRow).
	if strings.Contains(html, `id="updateCheckStatus"`) {
		t.Fatalf("legacy #updateCheckStatus inside auto-check row must be removed")
	}
	verIdx := strings.Index(html, `id="aboutVersionRow"`)
	autoIdx := strings.Index(html, `id="aboutAutoUpdateRow"`)
	fbIdx := strings.Index(html, `id="manualUpdateFeedback"`)
	if verIdx < 0 || autoIdx < 0 || fbIdx < 0 {
		t.Fatalf("missing required about card markers: verIdx=%d autoIdx=%d fbIdx=%d", verIdx, autoIdx, fbIdx)
	}
	if !(verIdx < fbIdx && fbIdx < autoIdx) {
		t.Fatalf("#manualUpdateFeedback (idx=%d) must be inside #aboutVersionRow (%d..%d), not inside #aboutAutoUpdateRow", fbIdx, verIdx, autoIdx)
	}
	if !strings.Contains(html, `renderManualUpdateFeedback()`) {
		t.Fatalf("frontend/index.html must call renderManualUpdateFeedback() for bilingual updates")
	}
}

func TestSaveConfigPreservesAutoCheckUpdatesAndResetUnregistersLaunchAgent(t *testing.T) {
	td := t.TempDir()
	cfgPath := filepath.Join(td, "config.json")
	mcpPath := filepath.Join(td, "mcp_config.json")
	settingsPath := filepath.Join(td, "settings.json")
	if err := cfgstore.Save(cfgPath, cfgstore.DefaultConfig()); err != nil {
		t.Fatal(err)
	}

	la := &updater.LaunchAgentManager{
		HomeDir: td,
		UID:     "501",
		GOOS:    "darwin",
		LogPath: filepath.Join(td, "updater.log"),
		RunCmd:  func(string, ...string) error { return nil },
	}
	svc := &ConfigService{
		configPath:     cfgPath,
		mcpConfigPath:  mcpPath,
		settingsPath:   settingsPath,
		updaterMgr:     updater.NewManager("0.1.0", td, filepath.Join(td, "Downloads"), "/Applications/Gemini ACP.app"),
		launchAgentMgr: la,
	}

	// 1. Enable auto-check updates -> config=true & LaunchAgent registered.
	if enabled, err := svc.SetAutoCheckUpdates(true); err != nil || !enabled {
		t.Fatalf("SetAutoCheckUpdates(true) failed: enabled=%v err=%v", enabled, err)
	}
	if !la.IsRegistered() {
		t.Fatalf("expected LaunchAgent registered")
	}

	// 2. SaveConfig with AutoCheckUpdates == nil (partial/legacy form payload) MUST preserve true.
	partial := cfgstore.DefaultConfig()
	partial.AutoCheckUpdates = nil
	partial.MaxConcurrency = 4
	saved, err := svc.SaveConfig(partial)
	if err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	if !saved.AutoCheckUpdatesEnabled() {
		t.Fatalf("SaveConfig silently reset auto_check_updates to false")
	}
	if !la.IsRegistered() {
		t.Fatalf("SaveConfig unexpectedly unregistered LaunchAgent")
	}

	// 3. ResetConfig resets auto_check_updates to false AND unregisters LaunchAgent (no split-brain).
	resetCfg, err := svc.ResetConfig()
	if err != nil {
		t.Fatalf("ResetConfig failed: %v", err)
	}
	if resetCfg.AutoCheckUpdatesEnabled() {
		t.Fatalf("expected ResetConfig to reset auto_check_updates to false")
	}
	if la.IsRegistered() {
		t.Fatalf("expected ResetConfig to unregister LaunchAgent")
	}
}

func TestSetAutoCheckUpdatesDoesNotPersistTrueWhenRegisterFails(t *testing.T) {
	td := t.TempDir()
	cfgPath := filepath.Join(td, "config.json")
	if err := cfgstore.Save(cfgPath, cfgstore.DefaultConfig()); err != nil {
		t.Fatal(err)
	}

	la := &updater.LaunchAgentManager{
		HomeDir: td,
		UID:     "501",
		GOOS:    "darwin",
		LogPath: filepath.Join(td, "updater.log"),
		RunCmd: func(name string, args ...string) error {
			if len(args) > 0 && args[0] == "bootstrap" {
				return errors.New("bootstrap denied")
			}
			return nil
		},
	}
	svc := &ConfigService{
		configPath:     cfgPath,
		updaterMgr:     updater.NewManager("0.1.0", td, filepath.Join(td, "Downloads"), "/Applications/Gemini ACP.app"),
		launchAgentMgr: la,
	}

	enabled, err := svc.SetAutoCheckUpdates(true)
	if err == nil || enabled {
		t.Fatalf("expected error and enabled=false when Register fails, got enabled=%v err=%v", enabled, err)
	}
	loaded, _, err := cfgstore.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AutoCheckUpdatesEnabled() {
		t.Fatalf("config.json must not persist auto_check_updates=true when LaunchAgent registration fails")
	}
}

func TestI18nEmptyAndMissingKeyFallbackRuntime(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available in PATH; skipping JS runtime i18n verification")
	}
	data, err := os.ReadFile(filepath.Join("frontend", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)
	start := strings.Index(html, "const I18N = {")
	end := strings.Index(html, "function applyLocale(")
	if start < 0 || end < 0 || end <= start {
		t.Fatalf("failed to locate I18N and t() block in frontend/index.html")
	}
	fbStart := strings.Index(html, "function formatVersionLabel(")
	fbEnd := strings.Index(html, "async function manualCheckUpdates(")
	if fbStart < 0 || fbEnd < 0 || fbEnd <= fbStart {
		t.Fatalf("failed to locate renderManualUpdateFeedback block in frontend/index.html")
	}

	script := `
const state = { locale: 'zh', manualUpdateFeedback: null };
const escHTML = (s) => String(s || '');
const fakeEl = { style: {}, className: '', innerHTML: '' };
const document = { getElementById: (id) => (id === 'manualUpdateFeedback' ? fakeEl : null) };
` + html[start:end] + "\n" + html[fbStart:fbEnd] + `
function assertEq(name, got, want) {
  if (got !== want) {
    console.error('FAIL ' + name + ': got=' + JSON.stringify(got) + ' want=' + JSON.stringify(want));
    process.exit(1);
  }
}

// 1. Key parity between zh and en
const zhKeys = Object.keys(I18N.zh).sort();
const enKeys = Object.keys(I18N.en).sort();
assertEq('i18n-key-parity', JSON.stringify(zhKeys), JSON.stringify(enKeys));

// 2. Empty-string values must NOT penetrate fallback chain
state.locale = 'zh';
assertEq('zh-empty-value', t('updateUpToDateSuffix'), '');
state.locale = 'en';
assertEq('en-empty-value', t('updateCheckedAtSuffix'), '');

// 3. Missing key must NOT leak literal key name
state.locale = 'zh';
assertEq('zh-missing-key-default', t('__nonexistent_key__'), '');
assertEq('zh-missing-key-fallback', t('__nonexistent_key__', 'Safe fallback'), 'Safe fallback');
state.locale = 'en';
assertEq('en-missing-key-default', t('__nonexistent_key__'), '');
assertEq('en-missing-key-fallback', t('__nonexistent_key__', 'Safe fallback'), 'Safe fallback');

// 4. Runtime rendered manual update feedback (all 3 states x 2 locales)
const extractText = (h) => h.replace(/<[^>]+>/g, '');

state.locale = 'zh';
state.manualUpdateFeedback = { kind: 'up_to_date', version: '0.1.0', checkedAt: '11:15' };
renderManualUpdateFeedback();
assertEq('zh-uptodate-rendered', extractText(fakeEl.innerHTML), '已是线上最新 v0.1.0 · 11:15 检查');

state.manualUpdateFeedback = { kind: 'available', version: '0.1.0', checkedAt: '11:15' };
renderManualUpdateFeedback();
assertEq('zh-available-rendered', extractText(fakeEl.innerHTML), '线上最新 v0.1.0 · 11:15 检查');

state.manualUpdateFeedback = { kind: 'error', checkedAt: '11:15' };
renderManualUpdateFeedback();
assertEq('zh-error-rendered', extractText(fakeEl.innerHTML), '检查更新失败，请稍后再试 · 11:15');

state.locale = 'en';
state.manualUpdateFeedback = { kind: 'up_to_date', version: '0.1.0', checkedAt: '11:15' };
renderManualUpdateFeedback();
assertEq('en-uptodate-rendered', extractText(fakeEl.innerHTML), 'Matches latest v0.1.0 · Checked 11:15');

state.manualUpdateFeedback = { kind: 'available', version: '0.1.0', checkedAt: '11:15' };
renderManualUpdateFeedback();
assertEq('en-available-rendered', extractText(fakeEl.innerHTML), 'Online latest: v0.1.0 · Checked 11:15');

state.manualUpdateFeedback = { kind: 'error', checkedAt: '11:15' };
renderManualUpdateFeedback();
assertEq('en-error-rendered', extractText(fakeEl.innerHTML), 'Update check failed, please try again later · 11:15');
`
	cmd := exec.Command(nodeBin, "-e", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node i18n runtime check failed: %v\n%s", err, string(out))
	}
}
