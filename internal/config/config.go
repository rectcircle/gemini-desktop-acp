package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	DefaultMode                = "task"
	DefaultModel               = "gemini-4-neon"
	DefaultAutoApprove         = true
	DefaultAutoPauseOnActivity = true
	DefaultAutoPauseResumeSec  = 5
	DefaultPromptLang          = "auto"
	DefaultMaxConcurrency      = 10
	DefaultDispatchCooldownMS  = 2500
	DefaultBgInspectSec        = 18
	DefaultTurnTimeoutSec      = 7200
	DefaultBundleMatch         = "/Veneer/"
	DefaultPreferredToolName   = "@gemini-local-mcp"
	DefaultMCPHTTPAddr         = "127.0.0.1:47321"
)

// FileConfig represents the unified ~/.local/share/gemini-desktop-acp/config.json schema
// shared by gemini-desktop-acp CLI, ACP clients, and the Config UI.
type FileConfig struct {
	// 6 Basic settings
	Mode          string `json:"mode"`
	Model         string `json:"model"`
	AutoApprove   *bool  `json:"auto_approve,omitempty"`
	PreferredTool string `json:"preferred_tool"`
	PromptLang    string `json:"prompt_lang"`
	HubDir        string `json:"hub_dir"`

	// Takeover UX settings
	AutoPauseOnActivity *bool `json:"auto_pause_on_activity,omitempty"`
	AutoPauseResumeSec  int   `json:"auto_pause_resume_sec,omitempty"`

	// 8 Advanced settings
	StateDir           string `json:"state_dir"`
	MaxConcurrency     int    `json:"max_concurrency"`
	DispatchCooldownMS int    `json:"dispatch_cooldown_ms"`
	BgInspectSec       int    `json:"bg_inspect_sec"`
	TurnTimeoutSec     int    `json:"turn_timeout_sec"`
	LaunchApp          string `json:"launch_app"`
	BundleMatch        string `json:"bundle_match"`
	AxHelper           string `json:"ax_helper"`
	AcpBin             string `json:"acp_bin"`
	MCPHTTPAddr        string `json:"mcp_http_addr,omitempty"`

	// Metadata
	MCPDisclaimerAcceptedAt string `json:"mcp_disclaimer_accepted_at,omitempty"`
	MCPAppConnectedAt       string `json:"mcp_app_connected_at,omitempty"`
}

func boolPtr(v bool) *bool { return &v }

// DefaultPath returns ~/.local/share/gemini-desktop-acp/config.json.
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "config.json"
	}
	return filepath.Join(home, ".local", "share", "gemini-desktop-acp", "config.json")
}

// DefaultConfig returns a FileConfig populated with canonical default values.
func DefaultConfig() FileConfig {
	home, _ := os.UserHomeDir()
	hubDir := "~/.gemini/users/user1/gemini-desktop-acp-hub"
	stateDir := "~/.local/share/gemini-desktop-acp/state"
	axHelper := "~/.local/share/gemini-desktop-acp/gemini-ax-helper"
	acpBin := "~/.local/bin/gemini-desktop-acp"
	if home != "" {
		hubDir = filepath.Join(home, ".gemini", "users", "user1", "gemini-desktop-acp-hub")
		stateDir = filepath.Join(home, ".local", "share", "gemini-desktop-acp", "state")
		axHelper = filepath.Join(home, ".local", "share", "gemini-desktop-acp", "gemini-ax-helper")
		acpBin = filepath.Join(home, ".local", "bin", "gemini-desktop-acp")
	}
	launchApp := ResolveGeminiLaunchApp()
	return FileConfig{
		Mode:                DefaultMode,
		Model:               DefaultModel,
		AutoApprove:         boolPtr(DefaultAutoApprove),
		AutoPauseOnActivity: boolPtr(DefaultAutoPauseOnActivity),
		AutoPauseResumeSec:  DefaultAutoPauseResumeSec,
		PreferredTool:       "",
		PromptLang:          DefaultPromptLang,
		HubDir:              hubDir,
		StateDir:            stateDir,
		MaxConcurrency:      DefaultMaxConcurrency,
		DispatchCooldownMS:  DefaultDispatchCooldownMS,
		BgInspectSec:        DefaultBgInspectSec,
		TurnTimeoutSec:      DefaultTurnTimeoutSec,
		LaunchApp:           launchApp,
		BundleMatch:         DefaultBundleMatch,
		AxHelper:            axHelper,
		AcpBin:              acpBin,
		MCPHTTPAddr:         DefaultMCPHTTPAddr,
	}
}

// ExpandHome replaces a leading "~/" with the user's home directory.
func ExpandHome(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// AutoApproveEnabled returns the effective boolean value of AutoApprove (default true).
func (c FileConfig) AutoApproveEnabled() bool {
	if c.AutoApprove == nil {
		return DefaultAutoApprove
	}
	return *c.AutoApprove
}

// AutoPauseEnabled returns the effective boolean value of AutoPauseOnActivity (default true).
func (c FileConfig) AutoPauseEnabled() bool {
	if c.AutoPauseOnActivity == nil {
		return DefaultAutoPauseOnActivity
	}
	return *c.AutoPauseOnActivity
}

// Normalize fills missing or zero values with canonical defaults.
func (c *FileConfig) Normalize() {
	def := DefaultConfig()
	c.Mode = strings.TrimSpace(c.Mode)
	if c.Mode != "task" && c.Mode != "ask" {
		c.Mode = def.Mode
	}
	c.Model = strings.TrimSpace(c.Model)
	if c.Model == "" {
		c.Model = def.Model
	}
	if c.AutoApprove == nil {
		c.AutoApprove = boolPtr(DefaultAutoApprove)
	}
	if c.AutoPauseOnActivity == nil {
		c.AutoPauseOnActivity = boolPtr(DefaultAutoPauseOnActivity)
	}
	if c.AutoPauseResumeSec <= 0 {
		c.AutoPauseResumeSec = DefaultAutoPauseResumeSec
	}
	c.PreferredTool = strings.TrimSpace(c.PreferredTool)
	c.PromptLang = strings.TrimSpace(c.PromptLang)
	if c.PromptLang != "auto" && c.PromptLang != "zh" && c.PromptLang != "en" {
		c.PromptLang = def.PromptLang
	}
	if strings.TrimSpace(c.HubDir) == "" {
		c.HubDir = def.HubDir
	}
	if strings.TrimSpace(c.StateDir) == "" {
		c.StateDir = def.StateDir
	}
	if c.MaxConcurrency <= 0 {
		c.MaxConcurrency = def.MaxConcurrency
	}
	if c.DispatchCooldownMS <= 0 {
		c.DispatchCooldownMS = def.DispatchCooldownMS
	}
	if c.BgInspectSec <= 0 {
		c.BgInspectSec = def.BgInspectSec
	}
	if c.TurnTimeoutSec <= 0 {
		c.TurnTimeoutSec = def.TurnTimeoutSec
	}
	if strings.TrimSpace(c.LaunchApp) == "" {
		c.LaunchApp = def.LaunchApp
	}
	if strings.TrimSpace(c.AxHelper) == "" {
		c.AxHelper = def.AxHelper
	}
	if strings.TrimSpace(c.AcpBin) == "" {
		c.AcpBin = def.AcpBin
	}
	c.MCPHTTPAddr = strings.TrimSpace(c.MCPHTTPAddr)
	if c.MCPHTTPAddr == "" {
		c.MCPHTTPAddr = DefaultMCPHTTPAddr
	}
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

// clampBounds clamps bounded numeric fields into their valid Validate() ranges.
// It is invoked only on Load (after Normalize), keeping Save's Validate() strict.
func (c *FileConfig) clampBounds() {
	c.MaxConcurrency = clampInt(c.MaxConcurrency, 1, 20)
	c.DispatchCooldownMS = clampInt(c.DispatchCooldownMS, 100, 60000)
	c.BgInspectSec = clampInt(c.BgInspectSec, 3, 300)
	c.TurnTimeoutSec = clampInt(c.TurnTimeoutSec, 30, 86400)
}

// Validate checks bounds and enum constraints on FileConfig.
func (c FileConfig) Validate() error {
	if c.Mode != "task" && c.Mode != "ask" {
		return fmt.Errorf("invalid mode %q: must be task or ask", c.Mode)
	}
	if strings.TrimSpace(c.Model) == "" {
		return errors.New("model must not be empty")
	}
	if c.PromptLang != "auto" && c.PromptLang != "zh" && c.PromptLang != "en" {
		return fmt.Errorf("invalid prompt_lang %q: must be auto, zh, or en", c.PromptLang)
	}
	if c.MaxConcurrency < 1 || c.MaxConcurrency > 20 {
		return fmt.Errorf("max_concurrency %d out of range [1, 20]", c.MaxConcurrency)
	}
	if c.DispatchCooldownMS < 100 || c.DispatchCooldownMS > 60000 {
		return fmt.Errorf("dispatch_cooldown_ms %d out of range [100, 60000]", c.DispatchCooldownMS)
	}
	if c.BgInspectSec < 3 || c.BgInspectSec > 300 {
		return fmt.Errorf("bg_inspect_sec %d out of range [3, 300]", c.BgInspectSec)
	}
	if c.TurnTimeoutSec < 30 || c.TurnTimeoutSec > 86400 {
		return fmt.Errorf("turn_timeout_sec %d out of range [30, 86400]", c.TurnTimeoutSec)
	}
	if err := validateLoopbackAddr(c.MCPHTTPAddr); err != nil {
		return err
	}
	return nil
}

func validateLoopbackAddr(addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid mcp_http_addr %q: expected host:port", addr)
	}
	if host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return fmt.Errorf("invalid mcp_http_addr %q: must use loopback host (127.0.0.1, localhost, or ::1)", addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid mcp_http_addr %q: port must be 1..65535", addr)
	}
	return nil
}

// Load reads config.json from path. If the file does not exist, it returns
// DefaultConfig() with exists=false and nil error.
func Load(path string) (FileConfig, bool, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultConfig(), false, nil
		}
		return DefaultConfig(), false, err
	}
	cfg := DefaultConfig()
	// Allow explicit empty string for bundle_match or preferred_tool when present in JSON.
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig(), true, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.Normalize()
	cfg.clampBounds()
	return cfg, true, nil
}

// Save atomically writes cfg to path using a temp file + rename.
func Save(path string, cfg FileConfig) error {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".config-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// EnvMap converts FileConfig into the corresponding GEMINI_DESKTOP_* environment variable map.
func (c FileConfig) EnvMap() map[string]string {
	autoApprove := "1"
	if !c.AutoApproveEnabled() {
		autoApprove = "0"
	}
	autoPause := "1"
	if !c.AutoPauseEnabled() {
		autoPause = "0"
	}
	m := map[string]string{
		"GEMINI_DESKTOP_MODE":                 c.Mode,
		"GEMINI_DESKTOP_MODEL":                c.Model,
		"GEMINI_DESKTOP_AUTO_APPROVE":         autoApprove,
		"GEMINI_DESKTOP_AUTO_PAUSE":           autoPause,
		"GEMINI_DESKTOP_AUTO_PAUSE_RESUME_S":  strconv.Itoa(c.AutoPauseResumeSec),
		"GEMINI_DESKTOP_PROMPT_LANG":          c.PromptLang,
		"GEMINI_DESKTOP_HUB_DIR":              ExpandHome(c.HubDir),
		"GEMINI_DESKTOP_STATE_DIR":            ExpandHome(c.StateDir),
		"GEMINI_DESKTOP_MAX_CONCURRENCY":      strconv.Itoa(c.MaxConcurrency),
		"GEMINI_DESKTOP_DISPATCH_COOLDOWN_MS": strconv.Itoa(c.DispatchCooldownMS),
		"GEMINI_DESKTOP_BG_INSPECT_SEC":       strconv.Itoa(c.BgInspectSec),
		"GEMINI_DESKTOP_TURN_TIMEOUT_SEC":     strconv.Itoa(c.TurnTimeoutSec),
		"GEMINI_DESKTOP_LAUNCH_APP":           ExpandHome(c.LaunchApp),
		"GEMINI_DESKTOP_BUNDLE_MATCH":         c.BundleMatch,
		"GEMINI_DESKTOP_AX_HELPER":            ExpandHome(c.AxHelper),
		"GEMINI_DESKTOP_ACP_BIN":              ExpandHome(c.AcpBin),
		"GEMINI_DESKTOP_MCP_HTTP_ADDR":        c.MCPHTTPAddr,
	}
	if strings.TrimSpace(c.PreferredTool) != "" {
		m["GEMINI_DESKTOP_PREFERRED_TOOL"] = strings.TrimSpace(c.PreferredTool)
	}
	return m
}

// ApplyFileDefaults loads config.json (if present) and populates any unset
// GEMINI_DESKTOP_* process environment variables so explicit environment
// variables always take precedence over config.json.
func ApplyFileDefaults(path string) error {
	cfg, exists, err := Load(path)
	if err != nil || !exists {
		return err
	}
	for k, v := range cfg.EnvMap() {
		if _, present := os.LookupEnv(k); !present {
			_ = os.Setenv(k, v)
		}
	}
	return nil
}
