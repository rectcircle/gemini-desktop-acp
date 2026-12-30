package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gemini-desktop-acp-config-ui/internal/acpclient"
	"gemini-desktop-acp-config-ui/internal/cfgstore"
	"gemini-desktop-acp-config-ui/internal/health"
	"gemini-desktop-acp-config-ui/internal/installer"
	"gemini-desktop-acp-config-ui/internal/orca"
)

func newTestConfigService(t *testing.T) (*ConfigService, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	acpBin := filepath.Join(dir, "src", "gemini-desktop-acp")
	sandboxBin := filepath.Join(dir, "share", "gemini-desktop-acp")
	axBin := filepath.Join(dir, "gemini-ax-helper")
	cfgPath := filepath.Join(dir, "config.json")
	settingsPath := filepath.Join(dir, "settings.json")
	mcpConfigPath := filepath.Join(dir, "config", "mcp_config.json")

	if err := os.MkdirAll(filepath.Dir(acpBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(acpBin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(axBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := cfgstore.DefaultConfig()
	cfg.AcpBin = acpBin
	cfg.AxHelper = axBin
	if err := cfgstore.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GEMINI_DESKTOP_ACP_BIN", acpBin)
	t.Setenv("GEMINI_DESKTOP_AX_HELPER", axBin)

	orcaMgr := &orca.Manager{
		AppSupportDir: filepath.Join(dir, "no-orca"),
		WrapperPath:   filepath.Join(dir, "orca-slot-wrapper.sh"),
		IsRunningFn:   func() bool { return false },
	}
	chk := health.NewChecker(cfgPath, orcaMgr)
	chk.SettingsPath = settingsPath
	chk.MCPConfigPath = mcpConfigPath
	chk.RunCmdFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == axBin {
			return []byte(`{"ok":true,"trusted":true,"accessibility_ok":true}`), nil
		}
		if name == acpBin {
			return []byte(`{"ok":true,"result":{"gemini_running":true,"model":"gemini-4-neon"}}`), nil
		}
		return nil, nil
	}

	svc := &ConfigService{
		configPath:     cfgPath,
		settingsPath:   settingsPath,
		mcpConfigPath:  mcpConfigPath,
		sandboxBinPath: sandboxBin,
		checker:        chk,
		orcaMgr:        orcaMgr,
	}
	return svc, cfgPath, settingsPath, mcpConfigPath
}

func TestEnableAndDisableLocalMCPViaMCPConfigJSON(t *testing.T) {
	svc, cfgPath, settingsPath, mcpConfigPath := newTestConfigService(t)

	// Disclaimer not accepted -> rejected.
	if res := svc.EnableLocalMCP(false); res.OK {
		t.Fatalf("expected EnableLocalMCP(false) to fail")
	}

	// Enable writes sandbox binary, 0600 mcp_config.json, settings.json, and config.json.
	res := svc.EnableLocalMCP(true)
	if !res.OK || !res.PathB.OK || !res.PreferredToolSet {
		t.Fatalf("expected EnableLocalMCP(true) success, got %+v", res)
	}
	if !installer.IsRegisteredInMCPConfig(mcpConfigPath, installer.DefaultServerName) {
		t.Fatalf("expected valid 0600 mcp_config.json at %s", mcpConfigPath)
	}
	if !installer.IsRegisteredInSettings(settingsPath, installer.DefaultServerName) {
		t.Fatalf("expected valid settings.json at %s", settingsPath)
	}
	cfg, _, err := cfgstore.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PreferredTool != cfgstore.DefaultPreferredToolName || cfg.MCPAppConnectedAt == "" {
		t.Fatalf("expected preferred_tool and timestamp recorded: %+v", cfg)
	}

	rep := svc.CheckStatus("gemini")
	if !rep.LocalMCP.Enabled || rep.LocalMCP.Partial {
		t.Fatalf("expected LocalMCP.Enabled=true Partial=false, got %+v", rep.LocalMCP)
	}

	// Disable removes from both settings.json and mcp_config.json and clears config.json.
	if err := svc.DisableLocalMCP(); err != nil {
		t.Fatalf("DisableLocalMCP failed: %v", err)
	}
	if installer.IsRegisteredInMCPConfig(mcpConfigPath, installer.DefaultServerName) {
		t.Fatal("expected gemini-local-mcp removed from mcp_config.json")
	}
	if installer.IsRegisteredInSettings(settingsPath, installer.DefaultServerName) {
		t.Fatal("expected gemini-local-mcp removed from settings.json")
	}
	repAfter := svc.CheckStatus("gemini")
	if repAfter.LocalMCP.Enabled || repAfter.LocalMCP.Partial {
		t.Fatalf("expected Enabled=false Partial=false after disable, got %+v", repAfter.LocalMCP)
	}
}

func TestTakeoverVeilTriggerAndAlignmentRules(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	mgr := NewTakeoverOverlayManager(cfgPath)

	controlled := TakeoverSnapshot{
		State:       "controlled",
		ActiveTasks: 1,
		TargetPID:   13097,
	}

	// 1. Gemini visible on Space but NOT frontmost -> veil MUST stay hidden (no click interception).
	fgRect := syncRect{X: 300, Y: 120, Width: 1020, Height: 740}
	mgr.queryGeminiFn = func(int) (syncRect, bool, bool) { return fgRect, true, false }
	mgr.SetChatActiveFn(func() bool { return false })
	if b, show := mgr.resolveControlledVeilBounds(controlled); show {
		t.Fatalf("veil must NOT show when Gemini is behind another app, got %+v", b)
	}

	// 2. Gemini in foreground + controlled (regardless of Orca or Chat Test) -> aligned to exact live Gemini bounds.
	mgr.queryGeminiFn = func(int) (syncRect, bool, bool) { return fgRect, true, true }
	mgr.SetChatActiveFn(func() bool { return true })
	b, show := mgr.resolveControlledVeilBounds(controlled)
	if !show {
		t.Fatal("expected veil to show when controlled and Gemini is foreground even during Chat Test")
	}
	if b.X != fgRect.X || b.Y != fgRect.Y || b.Width != fgRect.Width || b.Height != fgRect.Height {
		t.Fatalf("veil bounds %+v did not match foreground Gemini bounds %+v", b, fgRect)
	}

	// 4. Non-controlled state -> hidden.
	idle := TakeoverSnapshot{State: "idle", ActiveTasks: 0}
	if _, show := mgr.resolveControlledVeilBounds(idle); show {
		t.Fatal("veil must NOT show when idle")
	}

	// 5. Floating bar copy must flip to "恢复接管" whenever paused and back on resume.
	if st, _, btn := barCopyForState("paused_manual"); st != "已手动暂停" || btn != "恢复接管" {
		t.Fatalf("unexpected paused_manual bar copy: %q / %q", st, btn)
	}
	if st, _, btn := barCopyForState("paused_auto_idle"); st != "活跃临时暂停" || btn != "恢复接管" {
		t.Fatalf("unexpected paused_auto_idle bar copy: %q / %q", st, btn)
	}
	if _, _, btn := barCopyForState("controlled"); btn != "暂停接管" {
		t.Fatalf("unexpected controlled bar btn: %q", btn)
	}

	// 6. Floating pause/resume bar ONLY shows when Gemini is the frontmost window,
	//    and hides immediately when another app (e.g. Orca or fullscreen window) is in front.
	pausedSnap := TakeoverSnapshot{State: "paused_manual", TargetPID: 13097}
	mgr.queryGeminiFn = func(int) (syncRect, bool, bool) { return fgRect, true, false }
	if b, show := mgr.resolveBarBounds(pausedSnap); show {
		t.Fatalf("floating bar must stay hidden when Gemini is behind another window, got %+v", b)
	}
	mgr.queryGeminiFn = func(int) (syncRect, bool, bool) { return fgRect, true, true }
	barBounds, show := mgr.resolveBarBounds(pausedSnap)
	if !show {
		t.Fatal("floating bar must show when paused and Gemini is frontmost")
	}
	wantX, wantY := computeTakeoverBarAnchor(fgRect)
	if barBounds.X != wantX || barBounds.Y != wantY {
		t.Fatalf("bar bounds (%d,%d) did not match Gemini anchor (%d,%d)", barBounds.X, barBounds.Y, wantX, wantY)
	}

	// 7. During controlled state, floating bar stays hidden (veil itself shows pause control -> no duplicate UI).
	if _, showBarWhileControlled := mgr.resolveBarBounds(controlled); showBarWhileControlled {
		t.Fatal("floating bar must stay hidden while controlled veil is active to avoid duplicate controls")
	}

	// 8. Fullscreen Gemini (Y=0): bar docks safely below titlebar/menubar (Y+44).
	fsRect := syncRect{X: 0, Y: 0, Width: 2048, Height: 1152}
	_, fsY := computeTakeoverBarAnchor(fsRect)
	if fsY != 44 {
		t.Fatalf("expected fullscreen bar Y=44, got %d", fsY)
	}
}

func TestTakeoverLoadsOlderDiskStateOnStartup(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.json")
	cfg := cfgstore.DefaultConfig()
	cfg.StateDir = stateDir
	if err := cfgstore.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	// Write a paused_manual takeover.json with an older timestamp (10 minutes ago).
	diskJSON := `{"state":"paused_manual","active_tasks":0,"auto_pause_enabled":true,"auto_resume_sec":5,"reason":"用户手动暂停接管","updated_at_ms":1000}`
	if err := os.WriteFile(filepath.Join(stateDir, "takeover.json"), []byte(diskJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	mgr := NewTakeoverOverlayManager(cfgPath)
	snap := mgr.Snapshot()
	if snap.State != "paused_manual" {
		t.Fatalf("expected startup syncFromDisk to adopt older paused_manual state from takeover.json, got %+v", snap)
	}
}

func TestSaveConfigSyncsMCPHTTPAddrPreservingOtherEntries(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	mcpCfgPath := filepath.Join(dir, "mcp_config.json")
	settingsPath := filepath.Join(dir, "settings.json")

	// Pre-populate mcp_config.json with both gemini-local-mcp and a third-party user entry.
	initialMCP := `{
  "mcpServers": {
    "gemini-local-mcp": {
      "command": "http://127.0.0.1:47321/mcp"
    },
    "user-custom-mcp": {
      "command": "/usr/local/bin/my-mcp",
      "args": ["--serve"]
    }
  }
}`
	if err := os.WriteFile(mcpCfgPath, []byte(initialMCP), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := &ConfigService{
		configPath:    cfgPath,
		mcpConfigPath: mcpCfgPath,
		settingsPath:  settingsPath,
	}

	cfg := cfgstore.DefaultConfig()
	cfg.MCPHTTPAddr = "127.0.0.1:48123"
	saved, err := svc.SaveConfig(cfg)
	if err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	if saved.MCPHTTPAddr != "127.0.0.1:48123" {
		t.Fatalf("expected saved MCPHTTPAddr=127.0.0.1:48123, got %q", saved.MCPHTTPAddr)
	}

	raw, err := os.ReadFile(mcpCfgPath)
	if err != nil {
		t.Fatalf("read mcp_config.json: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse mcp_config.json: %v", err)
	}
	servers := doc["mcpServers"].(map[string]any)
	local := servers["gemini-local-mcp"].(map[string]any)
	if local["command"] != "http://127.0.0.1:48123/mcp" {
		t.Fatalf("expected updated URL http://127.0.0.1:48123/mcp, got %v", local["command"])
	}
	other, ok := servers["user-custom-mcp"].(map[string]any)
	if !ok || other["command"] != "/usr/local/bin/my-mcp" {
		t.Fatalf("expected user-custom-mcp entry to be preserved untouched, got %+v", other)
	}
}

func TestSaveConfigRejectsNonLoopbackMCPHTTPAddr(t *testing.T) {
	dir := t.TempDir()
	svc := &ConfigService{
		configPath:    filepath.Join(dir, "config.json"),
		mcpConfigPath: filepath.Join(dir, "mcp_config.json"),
		settingsPath:  filepath.Join(dir, "settings.json"),
	}
	for _, bad := range []string{"0.0.0.0:47321", "192.168.1.10:47321", "127.0.0.1:99999", "not-a-host-port"} {
		cfg := cfgstore.DefaultConfig()
		cfg.MCPHTTPAddr = bad
		if _, err := svc.SaveConfig(cfg); err == nil {
			t.Fatalf("expected SaveConfig to reject invalid mcp_http_addr %q", bad)
		}
	}
}

func TestSaveConfigChatClientClosePolicyOnPortChange(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	mcpCfgPath := filepath.Join(dir, "mcp_config.json")
	settingsPath := filepath.Join(dir, "settings.json")

	// Seed initial config with 127.0.0.1:47321.
	initCfg := cfgstore.DefaultConfig()
	if err := cfgstore.Save(cfgPath, initCfg); err != nil {
		t.Fatal(err)
	}

	// Case 1: Idle connected chatClient must be closed on port change.
	idleClient := acpclient.NewClient(func() string { return "/nonexistent" }, func() string { return dir }, nil)
	idleClient.SetTestStateForTesting(true, false)
	svc := &ConfigService{
		configPath:    cfgPath,
		mcpConfigPath: mcpCfgPath,
		settingsPath:  settingsPath,
		chatClient:    idleClient,
	}
	if !idleClient.IsConnected() || idleClient.IsActiveTurn() {
		t.Fatal("expected idleClient to start connected and idle")
	}
	cfg := cfgstore.DefaultConfig()
	cfg.MCPHTTPAddr = "127.0.0.1:48201"
	if _, err := svc.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig (idle client) failed: %v", err)
	}
	if idleClient.IsConnected() {
		t.Fatal("expected SaveConfig to close idle chatClient when mcp_http_addr changed")
	}

	// Case 2: Busy connected chatClient must NOT be interrupted during an active turn.
	busyClient := acpclient.NewClient(func() string { return "/nonexistent" }, func() string { return dir }, nil)
	busyClient.SetTestStateForTesting(true, true)
	svc.chatClient = busyClient
	cfg.MCPHTTPAddr = "127.0.0.1:48202"
	if _, err := svc.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig (busy client) failed: %v", err)
	}
	if !busyClient.IsConnected() || !busyClient.IsActiveTurn() {
		t.Fatal("expected SaveConfig not to close busy chatClient during an active turn")
	}
}

func TestOverlaySyncStateMachine_NoFlickerAndDebounce(t *testing.T) {
	b1 := TakeoverBounds{X: 100, Y: 100, Width: 900, Height: 700}
	b2 := TakeoverBounds{X: 140, Y: 120, Width: 900, Height: 700}

	// 1. First appearance creates windows once.
	op, showing, miss := computeOverlaySyncOp(false, false, TakeoverBounds{}, true, true, b1, 0)
	if op != overlayOpShowNew || !showing || miss != 0 {
		t.Fatalf("first show = (%v, %v, %d), want (ShowNew, true, 0)", op, showing, miss)
	}

	// 2. Steady-state 150ms ticks at identical bounds MUST be pure no-op (zero Z-order swap flicker).
	for i := 0; i < 20; i++ {
		op, showing, miss = computeOverlaySyncOp(true, true, b1, true, true, b1, miss)
		if op != overlayOpNoop || !showing || miss != 0 {
			t.Fatalf("steady tick %d = (%v, %v, %d), want (Noop, true, 0)", i, op, showing, miss)
		}
	}

	// 3. Window moved while already visible -> MoveOnly (never ShowExisting / ShowInactive).
	op, showing, miss = computeOverlaySyncOp(true, true, b1, true, true, b2, 0)
	if op != overlayOpMoveOnly || !showing || miss != 0 {
		t.Fatalf("move while visible = (%v, %v, %d), want (MoveOnly, true, 0)", op, showing, miss)
	}

	// 4. Single-tick transient query miss while state=controlled -> debounced (stays visible).
	op, showing, miss = computeOverlaySyncOp(true, true, b2, true, false, TakeoverBounds{}, 0)
	if op != overlayOpNoop || !showing || miss != 1 {
		t.Fatalf("transient single miss = (%v, %v, %d), want (Noop, true, 1)", op, showing, miss)
	}

	// 5. Recovery on next tick resets miss counter with zero flicker.
	op, showing, miss = computeOverlaySyncOp(true, true, b2, true, true, b2, miss)
	if op != overlayOpNoop || !showing || miss != 0 {
		t.Fatalf("recovery tick = (%v, %v, %d), want (Noop, true, 0)", op, showing, miss)
	}

	// 6. Two consecutive misses hide cleanly.
	_, showing, miss = computeOverlaySyncOp(true, true, b2, true, false, TakeoverBounds{}, 0)
	op, showing, miss = computeOverlaySyncOp(showing, true, b2, true, false, TakeoverBounds{}, miss)
	if op != overlayOpHide || showing || miss != 0 {
		t.Fatalf("second consecutive miss = (%v, %v, %d), want (Hide, false, 0)", op, showing, miss)
	}

	// 7. Re-appearing from hidden uses ShowExisting once.
	op, showing, miss = computeOverlaySyncOp(false, true, b2, true, true, b2, 0)
	if op != overlayOpShowExisting || !showing || miss != 0 {
		t.Fatalf("re-show from hidden = (%v, %v, %d), want (ShowExisting, true, 0)", op, showing, miss)
	}

	// 8. Explicit state exit (idle/paused) hides immediately with zero debounce.
	op, showing, miss = computeOverlaySyncOp(true, true, b2, false, false, TakeoverBounds{}, 0)
	if op != overlayOpHide || showing || miss != 0 {
		t.Fatalf("explicit state exit = (%v, %v, %d), want (Hide, false, 0)", op, showing, miss)
	}

	// 9. Already hidden + not wanted -> Noop (no redundant Hide calls).
	op, showing, miss = computeOverlaySyncOp(false, true, b2, false, false, TakeoverBounds{}, 0)
	if op != overlayOpNoop || showing || miss != 0 {
		t.Fatalf("already hidden = (%v, %v, %d), want (Noop, false, 0)", op, showing, miss)
	}
}

func TestGetBootstrapState_ZeroSubprocessFastPath(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := cfgstore.DefaultConfig()
	cfg.StateDir = filepath.Join(dir, "state")
	if err := cfgstore.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	// checker is intentionally nil: GetBootstrapState must never invoke health.Checker or ProbePrivateSpace.
	svc := &ConfigService{
		configPath:    cfgPath,
		mcpConfigPath: filepath.Join(dir, "mcp_config.json"),
		takeoverMgr:   NewTakeoverOverlayManager(cfgPath),
	}
	boot := svc.GetBootstrapState()
	if boot.AppVersion == "" {
		t.Fatal("expected non-empty AppVersion from GetBootstrapState")
	}
	if boot.Config.MCPHTTPAddr != cfg.MCPHTTPAddr {
		t.Fatalf("expected MCPHTTPAddr=%q, got %q", cfg.MCPHTTPAddr, boot.Config.MCPHTTPAddr)
	}
	if boot.ZedSnippet == "" {
		t.Fatal("expected non-empty ZedSnippet from GetBootstrapState")
	}
}
