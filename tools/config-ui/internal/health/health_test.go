package health

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gemini-desktop-acp-config-ui/internal/cfgstore"
	"gemini-desktop-acp-config-ui/internal/orca"
)

func TestCheckAllFourCoreItems(t *testing.T) {
	dir := t.TempDir()
	acpBin := filepath.Join(dir, "gemini-desktop-acp")
	axBin := filepath.Join(dir, "gemini-ax-helper")
	hubDir := filepath.Join(dir, "workspace")
	cfgPath := filepath.Join(dir, "config.json")

	if err := os.WriteFile(acpBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(axBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(hubDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := cfgstore.DefaultConfig()
	cfg.AcpBin = acpBin
	cfg.AxHelper = axBin
	cfg.HubDir = hubDir
	if err := cfgstore.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GEMINI_DESKTOP_AX_HELPER", axBin)
	t.Setenv("GEMINI_DESKTOP_ACP_BIN", acpBin)

	orcaMgr := &orca.Manager{
		AppSupportDir: filepath.Join(dir, "no-orca"),
		WrapperPath:   filepath.Join(dir, "orca-slot-wrapper.sh"),
		IsRunningFn:   func() bool { return false },
	}
	chk := NewChecker(cfgPath, orcaMgr)
	chk.SettingsPath = filepath.Join(dir, "settings.json")
	chk.MCPConfigPath = filepath.Join(dir, "mcp_config.json")
	chk.RunDisclaimedEnvCmdFn = func(_ context.Context, extraEnv []string, name string, args ...string) ([]byte, error) {
		if name == axBin {
			t.Fatalf("health check must NOT invoke gemini-ax-helper directly; must run chain check via gemini-desktop-acp check")
		}
		if name == acpBin && len(args) > 0 && args[0] == "check" {
			foundEnv := false
			for _, kv := range extraEnv {
				if kv == "GEMINI_DESKTOP_AX_HELPER="+axBin {
					foundEnv = true
				}
			}
			if !foundEnv {
				t.Fatalf("expected GEMINI_DESKTOP_AX_HELPER=%s in extraEnv, got %v", axBin, extraEnv)
			}
			return []byte(`{"ok":true,"helper_path":"` + axBin + `","result":{"accessibility_ok":true,"gemini_running":true,"model":"gemini-4-neon"}}`), nil
		}
		return nil, nil
	}

	rep := chk.CheckAll(context.Background(), "gemini")
	if rep.TotalCount != 4 || len(rep.Items) != 4 {
		t.Fatalf("expected 4 core health check items, got %d", rep.TotalCount)
	}
	wantIDs := []string{"accessibility", "gemini_app", "local_mcp", "orca"}
	for i, want := range wantIDs {
		if rep.Items[i].ID != want {
			t.Fatalf("item[%d] id = %q, want %q", i, rep.Items[i].ID, want)
		}
	}
	if !rep.Accessibility || !rep.GeminiRunning || rep.GeminiModel != "gemini-4-neon" {
		t.Fatalf("unexpected report flags: %+v", rep)
	}
	// 2 items OK (accessibility, gemini_app), 2 warn (local_mcp, orca).
	if rep.OKCount != 2 {
		t.Fatalf("expected 2/4 ok, got %d/4: %+v", rep.OKCount, rep.Items)
	}
}

func TestRunDisclaimedCmd(t *testing.T) {
	out, err := runDisclaimedCmd(context.Background(), "/bin/echo", "disclaimed-ok")
	if err != nil {
		t.Fatalf("runDisclaimedCmd(/bin/echo) failed: %v", err)
	}
	if string(out) != "disclaimed-ok\n" {
		t.Fatalf("unexpected stdout: %q", string(out))
	}

	if _, err := runDisclaimedCmd(context.Background(), "/usr/bin/false"); err == nil {
		t.Fatalf("expected non-zero exit error from /usr/bin/false")
	}
}

func TestLocalMCPStatusSemantics(t *testing.T) {
	dir := t.TempDir()
	acpBin := filepath.Join(dir, "gemini-desktop-acp")
	axBin := filepath.Join(dir, "gemini-ax-helper")
	cfgPath := filepath.Join(dir, "config.json")
	settingsPath := filepath.Join(dir, "settings.json")
	mcpConfigPath := filepath.Join(dir, "mcp_config.json")

	if err := os.WriteFile(acpBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(axBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, []byte(`{"mcpServers":{"gemini-local-mcp":{"command":"`+acpBin+`","args":["mcp-serve"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GEMINI_DESKTOP_AX_HELPER", axBin)
	t.Setenv("GEMINI_DESKTOP_ACP_BIN", acpBin)

	orcaMgr := &orca.Manager{
		AppSupportDir: filepath.Join(dir, "no-orca"),
		WrapperPath:   filepath.Join(dir, "orca-slot-wrapper.sh"),
		IsRunningFn:   func() bool { return false },
	}
	chk := NewChecker(cfgPath, orcaMgr)
	chk.SettingsPath = settingsPath
	chk.MCPConfigPath = mcpConfigPath
	chk.RunDisclaimedEnvCmdFn = func(_ context.Context, _ []string, name string, args ...string) ([]byte, error) {
		if name == acpBin && len(args) > 0 && args[0] == "check" {
			return []byte(`{"ok":true,"helper_path":"` + axBin + `","result":{"accessibility_ok":true,"gemini_running":true,"model":"gemini-4-neon"}}`), nil
		}
		return nil, nil
	}

	// Case 1: Path A registered in settings.json only (no mcp_config.json) -> Partial, NOT Enabled.
	cfg := cfgstore.DefaultConfig()
	cfg.AcpBin = acpBin
	cfg.AxHelper = axBin
	if err := cfgstore.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	rep := chk.CheckAll(context.Background(), "gemini")
	if rep.LocalMCP.Enabled || !rep.LocalMCP.Partial || !rep.LocalMCP.CLIRegistered {
		t.Fatalf("Path A only must be Partial=true Enabled=false, got %+v", rep.LocalMCP)
	}
	if rep.Items[2].Status != "warn" || rep.Items[2].Summary != "部分完成 · 待写入应用配置" {
		t.Fatalf("unexpected item3 for Path A only: %+v", rep.Items[2])
	}
	if rep.Items[1].Summary != "已在运行 · gemini-4-neon" {
		t.Fatalf("unexpected item2 summary: %+v", rep.Items[1])
	}

	// Case 2: mcp_config.json with 0644 permission -> rejected, still Partial, NOT Enabled.
	if err := os.WriteFile(mcpConfigPath, []byte(`{"mcpServers":{"gemini-local-mcp":{"command":"`+acpBin+`","args":["mcp-serve"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rep2 := chk.CheckAll(context.Background(), "gemini")
	if rep2.LocalMCP.Enabled || !rep2.LocalMCP.Partial {
		t.Fatalf("0644 mcp_config.json must not be Enabled, got %+v", rep2.LocalMCP)
	}

	// Case 3: mcp_config.json with strict 0600 permission + executable binary -> Enabled=true ("已写入配置").
	if err := os.Chmod(mcpConfigPath, 0o600); err != nil {
		t.Fatal(err)
	}
	rep3 := chk.CheckAll(context.Background(), "gemini")
	if !rep3.LocalMCP.Enabled || rep3.LocalMCP.Partial || !rep3.LocalMCP.AppConnected {
		t.Fatalf("valid 0600 mcp_config.json must be Enabled=true Partial=false, got %+v", rep3.LocalMCP)
	}
	if rep3.Items[2].Status != "ok" || rep3.Items[2].Summary != "已写入配置" {
		t.Fatalf("unexpected item3 when config written: %+v", rep3.Items[2])
	}
}

func TestCheckAccessibilityChainBrokenStages(t *testing.T) {
	dir := t.TempDir()
	acpBin := filepath.Join(dir, "gemini-desktop-acp")
	axBin := filepath.Join(dir, "gemini-ax-helper")
	otherAxBin := filepath.Join(dir, "other-ax-helper")

	chk := NewChecker(filepath.Join(dir, "config.json"), nil)

	// 1. helper_missing
	res := chk.CheckAccessibilityChain(context.Background(), acpBin, axBin)
	if res.Trusted || res.BrokenStage != "helper_missing" || res.Diagnosis == "" {
		t.Fatalf("expected helper_missing, got %+v", res)
	}

	// 2. acp_missing
	if err := os.WriteFile(axBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	res = chk.CheckAccessibilityChain(context.Background(), acpBin, axBin)
	if res.Trusted || res.BrokenStage != "acp_missing" || res.Diagnosis == "" {
		t.Fatalf("expected acp_missing, got %+v", res)
	}

	// Create executable acpBin
	if err := os.WriteFile(acpBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 3. spawn_failed
	chk.RunDisclaimedEnvCmdFn = func(_ context.Context, _ []string, _ string, _ ...string) ([]byte, error) {
		return nil, errors.New("exec error")
	}
	res = chk.CheckAccessibilityChain(context.Background(), acpBin, axBin)
	if res.Trusted || res.BrokenStage != "spawn_failed" {
		t.Fatalf("expected spawn_failed, got %+v", res)
	}

	// 4. path_mismatch (runtime used a different helper binary than configured)
	chk.RunDisclaimedEnvCmdFn = func(_ context.Context, _ []string, _ string, _ ...string) ([]byte, error) {
		return []byte(`{"ok":true,"helper_path":"` + otherAxBin + `","result":{"accessibility_ok":true,"gemini_running":true}}`), nil
	}
	res = chk.CheckAccessibilityChain(context.Background(), acpBin, axBin)
	if res.Trusted || res.BrokenStage != "path_mismatch" || !strings.Contains(res.Diagnosis, "路径与配置不一致") {
		t.Fatalf("expected path_mismatch, got %+v", res)
	}

	// 5. tcc_untrusted (chain ran, path matched, but runtime AX check returned false)
	chk.RunDisclaimedEnvCmdFn = func(_ context.Context, _ []string, _ string, _ ...string) ([]byte, error) {
		return []byte(`{"ok":false,"helper_path":"` + axBin + `","error":"macOS Accessibility permission not granted","result":{"accessibility_ok":false,"gemini_running":true}}`), errors.New("exit status 1")
	}
	res = chk.CheckAccessibilityChain(context.Background(), acpBin, axBin)
	if res.Trusted || res.BrokenStage != "tcc_untrusted" || !res.GeminiRunning {
		t.Fatalf("expected tcc_untrusted with gemini_running=true, got %+v", res)
	}

	// 6. Trusted even when Gemini.app is NOT running (exit status 1, but accessibility_ok=true)
	chk.RunDisclaimedEnvCmdFn = func(_ context.Context, _ []string, _ string, _ ...string) ([]byte, error) {
		return []byte(`{"ok":false,"helper_path":"` + axBin + `","error":"Gemini.app is not running","result":{"accessibility_ok":true,"gemini_running":false}}`), errors.New("exit status 1")
	}
	res = chk.CheckAccessibilityChain(context.Background(), acpBin, axBin)
	if !res.Trusted || res.BrokenStage != "" || res.GeminiRunning {
		t.Fatalf("expected Trusted=true even when Gemini.app not running, got %+v", res)
	}
}

func TestCheckAllGeminiInstalledStates(t *testing.T) {
	dir := t.TempDir()
	acpBin := filepath.Join(dir, "gemini-desktop-acp")
	axBin := filepath.Join(dir, "gemini-ax-helper")
	cfgPath := filepath.Join(dir, "config.json")
	for _, bin := range []string{acpBin, axBin} {
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := cfgstore.DefaultConfig()
	cfg.AcpBin = acpBin
	cfg.AxHelper = axBin
	if err := cfgstore.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	orcaMgr := &orca.Manager{
		AppSupportDir: filepath.Join(dir, "no-orca"),
		WrapperPath:   filepath.Join(dir, "orca-slot-wrapper.sh"),
		IsRunningFn:   func() bool { return false },
	}
	chk := NewChecker(cfgPath, orcaMgr)
	chk.SettingsPath = filepath.Join(dir, "settings.json")
	chk.MCPConfigPath = filepath.Join(dir, "mcp_config.json")
	chk.RunDisclaimedEnvCmdFn = func(_ context.Context, _ []string, _ string, _ ...string) ([]byte, error) {
		return []byte(`{"ok":false,"helper_path":"` + axBin + `","error":"Gemini.app is not running","result":{"accessibility_ok":true,"gemini_running":false}}`), errors.New("exit status 1")
	}

	// Case 1: Not installed
	chk.GeminiInstalledFn = func() bool { return false }
	repNotInstalled := chk.CheckAll(context.Background(), "gemini")
	if repNotInstalled.GeminiInstalled || repNotInstalled.GeminiRunning {
		t.Fatalf("expected GeminiInstalled=false GeminiRunning=false, got %+v", repNotInstalled)
	}
	if repNotInstalled.Items[1].Summary != "未安装" || repNotInstalled.Items[1].Action != "下载 Gemini" {
		t.Fatalf("unexpected item2 when not installed: %+v", repNotInstalled.Items[1])
	}

	// Case 2: Installed, not running
	chk.GeminiInstalledFn = func() bool { return true }
	repInstalled := chk.CheckAll(context.Background(), "gemini")
	if !repInstalled.GeminiInstalled || repInstalled.GeminiRunning {
		t.Fatalf("expected GeminiInstalled=true GeminiRunning=false, got %+v", repInstalled)
	}
	if repInstalled.Items[1].Summary != "未运行" || repInstalled.Items[1].Action != "打开应用" {
		t.Fatalf("unexpected item2 when installed but not running: %+v", repInstalled.Items[1])
	}

	// Case 3: Running implies installed even if GeminiInstalledFn returns false
	chk.GeminiInstalledFn = func() bool { return false }
	chk.RunDisclaimedEnvCmdFn = func(_ context.Context, _ []string, _ string, _ ...string) ([]byte, error) {
		return []byte(`{"ok":true,"helper_path":"` + axBin + `","result":{"accessibility_ok":true,"gemini_running":true,"model":"gemini-2.5-pro"}}`), nil
	}
	repRunning := chk.CheckAll(context.Background(), "gemini")
	if !repRunning.GeminiInstalled || !repRunning.GeminiRunning {
		t.Fatalf("expected GeminiInstalled=true GeminiRunning=true when running, got %+v", repRunning)
	}
	if repRunning.Items[1].Status != "ok" || repRunning.Items[1].Summary != "已在运行 · gemini-2.5-pro" {
		t.Fatalf("unexpected item2 when running: %+v", repRunning.Items[1])
	}
}
