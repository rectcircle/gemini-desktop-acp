package cfgstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	DefaultMode                = "task"
	DefaultModel               = "gemini-4-neon"
	DefaultAutoApprove         = true
	DefaultAutoPauseOnActivity = true
	DefaultAutoCheckUpdates    = false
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

// Config represents the unified ~/.local/share/gemini-desktop-acp/config.json.
type Config struct {
	Mode                string `json:"mode"`
	Model               string `json:"model"`
	AutoApprove         *bool  `json:"auto_approve,omitempty"`
	AutoPauseOnActivity *bool  `json:"auto_pause_on_activity,omitempty"`
	AutoPauseResumeSec  int    `json:"auto_pause_resume_sec,omitempty"`
	AutoCheckUpdates    *bool  `json:"auto_check_updates,omitempty"`
	PreferredTool       string `json:"preferred_tool"`
	PromptLang          string `json:"prompt_lang"`
	HubDir              string `json:"hub_dir"`
	StateDir            string `json:"state_dir"`
	MaxConcurrency      int    `json:"max_concurrency"`
	DispatchCooldownMS  int    `json:"dispatch_cooldown_ms"`
	BgInspectSec        int    `json:"bg_inspect_sec"`
	TurnTimeoutSec      int    `json:"turn_timeout_sec"`
	LaunchApp           string `json:"launch_app"`
	BundleMatch         string `json:"bundle_match"`
	AxHelper            string `json:"ax_helper"`
	AcpBin              string `json:"acp_bin"`
	MCPHTTPAddr         string `json:"mcp_http_addr,omitempty"`

	MCPDisclaimerAcceptedAt string `json:"mcp_disclaimer_accepted_at,omitempty"`
	MCPAppConnectedAt       string `json:"mcp_app_connected_at,omitempty"`
}

// ModelOption is one selectable model entry for the UI dropdown.
type ModelOption struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func BoolPtr(v bool) *bool { return &v }

func ShareDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ".gemini-desktop-acp"
	}
	return filepath.Join(home, ".local", "share", "gemini-desktop-acp")
}

func DefaultPath() string {
	return filepath.Join(ShareDir(), "config.json")
}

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

func DefaultConfig() Config {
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
	if bundled := bundledBinPath("gemini-desktop-acp"); bundled != "" {
		acpBin = bundled
	}
	launchApp := ResolveGeminiLaunchApp()
	return Config{
		Mode:                DefaultMode,
		Model:               DefaultModel,
		AutoApprove:         BoolPtr(DefaultAutoApprove),
		AutoPauseOnActivity: BoolPtr(DefaultAutoPauseOnActivity),
		AutoPauseResumeSec:  DefaultAutoPauseResumeSec,
		AutoCheckUpdates:    BoolPtr(DefaultAutoCheckUpdates),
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

func (c Config) AutoApproveEnabled() bool {
	if c.AutoApprove == nil {
		return DefaultAutoApprove
	}
	return *c.AutoApprove
}

func (c Config) AutoPauseEnabled() bool {
	if c.AutoPauseOnActivity == nil {
		return DefaultAutoPauseOnActivity
	}
	return *c.AutoPauseOnActivity
}

func (c Config) AutoCheckUpdatesEnabled() bool {
	if c.AutoCheckUpdates == nil {
		return DefaultAutoCheckUpdates
	}
	return *c.AutoCheckUpdates
}

func (c *Config) Normalize() {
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
		c.AutoApprove = BoolPtr(DefaultAutoApprove)
	}
	if c.AutoPauseOnActivity == nil {
		c.AutoPauseOnActivity = BoolPtr(DefaultAutoPauseOnActivity)
	}
	if c.AutoCheckUpdates == nil {
		c.AutoCheckUpdates = BoolPtr(DefaultAutoCheckUpdates)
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
func (c *Config) clampBounds() {
	c.MaxConcurrency = clampInt(c.MaxConcurrency, 1, 20)
	c.DispatchCooldownMS = clampInt(c.DispatchCooldownMS, 100, 60000)
	c.BgInspectSec = clampInt(c.BgInspectSec, 3, 300)
	c.TurnTimeoutSec = clampInt(c.TurnTimeoutSec, 30, 86400)
}

func (c Config) Validate() error {
	if c.Mode != "task" && c.Mode != "ask" {
		return fmt.Errorf("invalid mode %q", c.Mode)
	}
	if strings.TrimSpace(c.Model) == "" {
		return errors.New("model must not be empty")
	}
	if c.PromptLang != "auto" && c.PromptLang != "zh" && c.PromptLang != "en" {
		return fmt.Errorf("invalid prompt_lang %q", c.PromptLang)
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
	if err := ValidateMCPHTTPAddr(c.MCPHTTPAddr); err != nil {
		return err
	}
	return nil
}

// ValidateMCPHTTPAddr ensures the configured local MCP address is a valid loopback host:port.
func ValidateMCPHTTPAddr(addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid mcp_http_addr %q: expected host:port (e.g. 127.0.0.1:47321)", addr)
	}
	if host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return fmt.Errorf("invalid mcp_http_addr %q: must use loopback host (127.0.0.1, localhost, or ::1)", addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid mcp_http_addr %q: port must be between 1 and 65535", addr)
	}
	return nil
}

// BuildLoopbackMCPURL constructs the full Streamable HTTP MCP endpoint URL for addr.
func BuildLoopbackMCPURL(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		addr = DefaultMCPHTTPAddr
	}
	return "http://" + addr + "/mcp"
}

func Load(path string) (Config, bool, error) {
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
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig(), true, fmt.Errorf("parse %s: %w", path, err)
	}
	cfg.Normalize()
	cfg.clampBounds()
	return cfg, true, nil
}

func Save(path string, cfg Config) error {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".config-*.json.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	_ = tmp.Chmod(0o600)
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

// bundledBinPath returns Contents/Resources/bin/<name> when running inside a macOS .app bundle.
func bundledBinPath(name string) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	cand := filepath.Clean(filepath.Join(filepath.Dir(exe), "..", "Resources", "bin", name))
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

// ResolveHelperPath locates gemini-ax-helper, syncing the app bundle's embedded binary
// into the stable share directory (~/.local/share/gemini-desktop-acp/gemini-ax-helper)
// by internal version so app updates do not invalidate macOS Accessibility grants.
func ResolveHelperPath(configured string) string {
	if env := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_AX_HELPER")); env != "" {
		return ExpandHome(env)
	}
	if bundled := bundledBinPath("gemini-ax-helper"); bundled != "" {
		if res := EnsureStableHelper(bundled, ShareDir()); res.Path != "" {
			return res.Path
		}
		return bundled
	}
	if c := ExpandHome(configured); c != "" {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, cand := range []string{
			filepath.Join(dir, "gemini-ax-helper"),
			filepath.Join(dir, "..", "bin", "gemini-ax-helper"),
		} {
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		p := filepath.Join(home, ".local", "share", "gemini-desktop-acp", "gemini-ax-helper")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("gemini-ax-helper"); err == nil {
		return p
	}
	if c := ExpandHome(configured); c != "" {
		return c
	}
	return filepath.Join(ShareDir(), "gemini-ax-helper")
}

// ResolveACPBin locates the gemini-desktop-acp executable, preferring the app bundle's embedded binary.
func ResolveACPBin(configured string) string {
	if env := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_ACP_BIN")); env != "" {
		return ExpandHome(env)
	}
	if bundled := bundledBinPath("gemini-desktop-acp"); bundled != "" {
		return bundled
	}
	for _, cand := range []string{
		ExpandHome(configured),
		filepath.Join(ShareDir(), "gemini-desktop-acp"),
		ExpandHome("~/.local/bin/gemini-desktop-acp"),
	} {
		if cand == "" {
			continue
		}
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath("gemini-desktop-acp"); err == nil {
		return p
	}
	return filepath.Join(ShareDir(), "gemini-desktop-acp")
}

// EnsureStableACPPath returns a space-free path to the gemini-desktop-acp binary
// for external clients (such as Orca) that split command strings on whitespace.
// When target contains spaces (e.g. inside "/Applications/Gemini ACP.app/..."),
// it maintains a symlink at ~/.local/share/gemini-desktop-acp/gemini-desktop-acp
// pointing to target so upgrades to the .app bundle take effect automatically.
func EnsureStableACPPath(target string) string {
	target = ExpandHome(target)
	if target == "" || !strings.ContainsAny(target, " \t") {
		return target
	}
	if st, err := os.Stat(target); err != nil || st.IsDir() {
		return target
	}
	shareDir := ShareDir()
	linkPath := filepath.Join(shareDir, "gemini-desktop-acp")
	if strings.ContainsAny(linkPath, " \t") {
		return target
	}
	if cur, err := os.Readlink(linkPath); err == nil && cur == target {
		return linkPath
	}
	if err := os.MkdirAll(shareDir, 0o755); err != nil {
		return target
	}
	_ = os.Remove(linkPath)
	if err := os.Symlink(target, linkPath); err != nil {
		return target
	}
	return linkPath
}

// ResolveOrcaWrapper returns the canonical space-free gemini-desktop-acp binary path.
// The legacy orca-slot-wrapper.sh shell script has been removed; gemini-desktop-acp
// natively handles --version probes and arbitrary Orca slot flags.
func ResolveOrcaWrapper() string {
	return EnsureStableACPPath(ResolveACPBin(""))
}

// BuiltinModels returns the fallback model catalog.
func BuiltinModels() []ModelOption {
	return []ModelOption{
		{ID: "gemini-4-neon", Name: "gemini-4-neon"},
		{ID: "gemini-4-carbon", Name: "gemini-4-carbon"},
		{ID: "gemini-4-helium", Name: "gemini-4-helium"},
		{ID: "gemini-auto", Name: "gemini-auto"},
	}
}

// LoadCachedModels reads models_cache.json from stateDir and appends gemini-auto if missing.
func LoadCachedModels(stateDir string) []ModelOption {
	return LoadCachedModelsResult(stateDir).Models
}
