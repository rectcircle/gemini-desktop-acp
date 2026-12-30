package main

import (
	"os"
	"path/filepath"
	"testing"

	"gemini-desktop-acp-config-ui/internal/cfgstore"
	"gemini-desktop-acp-config-ui/internal/installer"
)

// TestGuardrail_ResetConfigAlignsWithInstalledMCP verifies Scheme A:
// - When gemini-local-mcp is registered in mcp_config.json, ResetConfig() MUST keep
//   preferred_tool aligned to "@gemini-local-mcp" (never silently clearing it).
// - When not registered, ResetConfig() leaves preferred_tool empty.
func TestGuardrail_ResetConfigAlignsWithInstalledMCP(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	mcpPath := filepath.Join(dir, "mcp_config.json")
	settingsPath := filepath.Join(dir, "settings.json")

	svc := &ConfigService{
		configPath:    cfgPath,
		mcpConfigPath: mcpPath,
		settingsPath:  settingsPath,
	}

	// Case 1: Not registered -> preferred_tool is empty, defaults applied (10 / 7200).
	got, err := svc.ResetConfig()
	if err != nil {
		t.Fatalf("ResetConfig (unregistered): %v", err)
	}
	if got.PreferredTool != "" {
		t.Fatalf("expected empty preferred_tool when MCP is not installed, got %q", got.PreferredTool)
	}
	if got.MaxConcurrency != 10 {
		t.Fatalf("expected default MaxConcurrency=10, got %d", got.MaxConcurrency)
	}
	if got.TurnTimeoutSec != 7200 {
		t.Fatalf("expected default TurnTimeoutSec=7200, got %d", got.TurnTimeoutSec)
	}

	// Case 2: Registered in mcp_config.json -> ResetConfig MUST align preferred_tool to @gemini-local-mcp.
	mcpJSON := `{"mcpServers":{"` + installer.DefaultServerName + `":{"command":"/usr/local/bin/gemini-desktop-acp","args":["mcp-serve"]}}}`
	if err := os.WriteFile(mcpPath, []byte(mcpJSON), 0o600); err != nil {
		t.Fatalf("write mcp_config.json: %v", err)
	}

	got2, err := svc.ResetConfig()
	if err != nil {
		t.Fatalf("ResetConfig (registered): %v", err)
	}
	if got2.PreferredTool != cfgstore.DefaultPreferredToolName {
		t.Fatalf("expected preferred_tool=%q when MCP is registered, got %q", cfgstore.DefaultPreferredToolName, got2.PreferredTool)
	}
	loaded, exists, err := cfgstore.Load(cfgPath)
	if err != nil || !exists {
		t.Fatalf("reload saved config: exists=%v err=%v", exists, err)
	}
	if loaded.PreferredTool != cfgstore.DefaultPreferredToolName {
		t.Fatalf("persisted preferred_tool mismatch: got %q", loaded.PreferredTool)
	}
}
