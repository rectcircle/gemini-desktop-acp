package installer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPathAMergePreservesExistingKeysAndPrunesBackups(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	initial := `{
  "security": {"auth": "oauth"},
  "hooks": [],
  "mcpServers": {
    "other-mcp": {"command": "/usr/local/bin/other", "args": ["serve"]}
  }
}`
	if err := os.WriteFile(settingsPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	baseTime := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 6; i++ {
		if _, err := BackupSettings(settingsPath, baseTime.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatalf("BackupSettings %d: %v", i, err)
		}
	}
	entries, _ := os.ReadDir(dir)
	bakCount := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "settings.json.bak.") {
			bakCount++
		}
	}
	if bakCount != MaxBackupRetention {
		t.Fatalf("expected %d retained backups, got %d", MaxBackupRetention, bakCount)
	}

	binPath := "/Users/test/.local/share/gemini-desktop-acp/gemini-desktop-acp"
	res := InstallPathA(context.Background(), PathAOptions{
		SettingsPath: settingsPath,
		AbsBinPath:   binPath,
		Trust:        true,
		SkipCLI:      true,
		NowFn:        func() time.Time { return baseTime.Add(10 * time.Second) },
	})
	if !res.OK || !res.Verified || res.Method != "json" {
		t.Fatalf("InstallPathA failed: %+v", res)
	}

	res2 := InstallPathA(context.Background(), PathAOptions{
		SettingsPath: settingsPath,
		AbsBinPath:   binPath,
		Trust:        true,
		SkipCLI:      true,
	})
	if !res2.OK || res2.Method != "already_registered" {
		t.Fatalf("expected already_registered on second call, got %+v", res2)
	}

	raw, _ := os.ReadFile(settingsPath)
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["security"]; !ok {
		t.Fatal("security key lost")
	}
	servers := doc["mcpServers"].(map[string]any)
	if _, ok := servers["other-mcp"]; !ok {
		t.Fatal("other-mcp entry lost")
	}
	if _, ok := servers[DefaultServerName]; !ok {
		t.Fatal("gemini-local-mcp entry missing")
	}

	if err := RemoveFromSettingsJSON(settingsPath, DefaultServerName); err != nil {
		t.Fatalf("RemoveFromSettingsJSON failed: %v", err)
	}
	if IsRegisteredInSettings(settingsPath, DefaultServerName) {
		t.Fatal("expected gemini-local-mcp removed")
	}
	if !IsRegisteredInSettings(settingsPath, "other-mcp") {
		t.Fatal("other-mcp should still exist after remove")
	}
}

func TestInstallPathB_MCPConfigMergeStrict0600AndRollback(t *testing.T) {
	dir := t.TempDir()
	srcBin := filepath.Join(dir, "src", "gemini-desktop-acp")
	sandboxBin := filepath.Join(dir, "share", "gemini-desktop-acp")
	mcpCfg := filepath.Join(dir, "config", "mcp_config.json")

	if err := os.MkdirAll(filepath.Dir(srcBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcBin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Start with an existing 0644 file containing another MCP server (also tests 0644 -> 0600 tightening).
	if err := os.MkdirAll(filepath.Dir(mcpCfg), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := `{"mcpServers":{"keep-me":{"command":"/usr/local/bin/keep","args":["serve"]}}}`
	if err := os.WriteFile(mcpCfg, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	res := InstallPathB(PathBOptions{
		MCPConfigPath:  mcpCfg,
		SourceBinPath:  srcBin,
		SandboxBinPath: sandboxBin,
	})
	if !res.OK || !res.Verified || res.Method != "mcp_config_json" {
		t.Fatalf("InstallPathB failed: %+v", res)
	}
	if res.BackupPath == "" {
		t.Fatal("expected backup file to be created before write")
	}

	// Verify strict 0600 permission (0644 is rejected by Gemini.app McpServerRegistry).
	fi, err := os.Lstat(mcpCfg)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mcp_config.json mode = %04o, want 0600", fi.Mode().Perm())
	}
	if !IsRegisteredInMCPConfig(mcpCfg, DefaultServerName) {
		t.Fatal("IsRegisteredInMCPConfig returned false after InstallPathB")
	}

	// Verify existing other server preserved and gemini-local-mcp uses loopback HTTP URL.
	raw, _ := os.ReadFile(mcpCfg)
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	servers := doc["mcpServers"].(map[string]any)
	if _, ok := servers["keep-me"]; !ok {
		t.Fatal("existing keep-me entry was overwritten")
	}
	localEntry, ok := servers[DefaultServerName].(map[string]any)
	if !ok {
		t.Fatal("gemini-local-mcp entry missing")
	}
	if cmd, _ := localEntry["command"].(string); cmd != DefaultLoopbackMCPURL {
		t.Fatalf("expected loopback HTTP command %q, got %q", DefaultLoopbackMCPURL, cmd)
	}

	// Verify 0644 fails verification.
	if err := os.Chmod(mcpCfg, 0o644); err != nil {
		t.Fatal(err)
	}
	if IsRegisteredInMCPConfig(mcpCfg, DefaultServerName) {
		t.Fatal("0644 mcp_config.json must fail strict 0600 verification")
	}

	// Re-running InstallPathB tightens 0644 back to 0600 and reports already_registered.
	res2 := InstallPathB(PathBOptions{
		MCPConfigPath:  mcpCfg,
		SourceBinPath:  srcBin,
		SandboxBinPath: sandboxBin,
	})
	if !res2.OK || res2.Method != "already_registered" {
		t.Fatalf("expected already_registered + chmod 0600, got %+v", res2)
	}
	if !IsRegisteredInMCPConfig(mcpCfg, DefaultServerName) {
		t.Fatal("expected 0600 restored after second InstallPathB")
	}

	// RemoveFromMCPConfigJSON removes gemini-local-mcp while keeping keep-me and 0600 mode.
	if err := RemoveFromMCPConfigJSON(mcpCfg, DefaultServerName); err != nil {
		t.Fatalf("RemoveFromMCPConfigJSON failed: %v", err)
	}
	if IsRegisteredInMCPConfig(mcpCfg, DefaultServerName) {
		t.Fatal("expected gemini-local-mcp removed from mcp_config.json")
	}
	if fi2, err := os.Lstat(mcpCfg); err != nil || fi2.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 preserved after remove, err=%v mode=%04o", err, fi2.Mode().Perm())
	}
	raw2, _ := os.ReadFile(mcpCfg)
	if !strings.Contains(string(raw2), "keep-me") {
		t.Fatalf("keep-me lost after remove: %s", string(raw2))
	}

	// Corrupt existing JSON -> InstallPathB fails cleanly and rolls back to backup.
	if err := os.WriteFile(mcpCfg, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	resErr := InstallPathB(PathBOptions{
		MCPConfigPath:  mcpCfg,
		SourceBinPath:  srcBin,
		SandboxBinPath: sandboxBin,
	})
	if resErr.OK {
		t.Fatalf("expected failure on corrupt mcp_config.json, got %+v", resErr)
	}
}

func TestInstallPathB_HandlesZeroByteMCPConfig(t *testing.T) {
	dir := t.TempDir()
	srcBin := filepath.Join(dir, "gemini-desktop-acp")
	mcpCfg := filepath.Join(dir, "mcp_config.json")
	if err := os.WriteFile(srcBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Simulate Gemini.app's default 0-byte 0644 placeholder file.
	if err := os.WriteFile(mcpCfg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	res := InstallPathB(PathBOptions{
		MCPConfigPath:  mcpCfg,
		SourceBinPath:  srcBin,
		SandboxBinPath: srcBin,
	})
	if !res.OK || !IsRegisteredInMCPConfig(mcpCfg, DefaultServerName) {
		t.Fatalf("expected 0-byte mcp_config.json to be upgraded to valid 0600 config, got %+v", res)
	}
}

func TestParseRunningGeminiPIDPrefersVeneerAndIgnoresHelpers(t *testing.T) {
	psOut := strings.Join([]string{
		" 1254 /Applications/Gemini.app/Contents/PlugIns/GeminiWidgetExtension.appex/Contents/MacOS/GeminiWidgetExtension",
		"53619 /Applications/Gemini.app/Contents/Helpers/GeminiAppLauncher.app/Contents/MacOS/GeminiAppLauncher",
		"20001 /Applications/Gemini.app/Contents/MacOS/Gemini",
		"13097 /Users/bytedance/Library/Caches/Veneer/clones/gemini-proxy.22552619/Gemini.app/Contents/MacOS/Gemini",
	}, "\n")
	pid, path, ok := ParseRunningGeminiPID(psOut)
	if !ok || pid != 13097 || !strings.Contains(path, "/Veneer/") {
		t.Fatalf("expected Veneer PID 13097, got ok=%v pid=%d path=%q", ok, pid, path)
	}

	helpersOnly := strings.Join([]string{
		" 1254 /Applications/Gemini.app/Contents/PlugIns/GeminiWidgetExtension.appex/Contents/MacOS/GeminiWidgetExtension",
		"53619 /Applications/Gemini.app/Contents/Helpers/GeminiAppLauncher.app/Contents/MacOS/GeminiAppLauncher",
	}, "\n")
	if pid, _, ok := ParseRunningGeminiPID(helpersOnly); ok {
		t.Fatalf("helpers/widgets must not match as Gemini main app, got pid=%d", pid)
	}
}
