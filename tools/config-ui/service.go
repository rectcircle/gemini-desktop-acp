package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"gemini-desktop-acp-config-ui/internal/acpclient"
	"gemini-desktop-acp-config-ui/internal/cfgstore"
	"gemini-desktop-acp-config-ui/internal/health"
	"gemini-desktop-acp-config-ui/internal/installer"
	"gemini-desktop-acp-config-ui/internal/orca"
	"gemini-desktop-acp-config-ui/internal/updater"
)

// AppVersion and AppCommit are injected via -ldflags "-X main.AppVersion=... -X main.AppCommit=..." during packaging.
var (
	AppVersion = "0.1.0"
	AppCommit  = "dev"
)

func resolvedAppCommit() string {
	c := strings.TrimSpace(AppCommit)
	if c != "" && c != "dev" && c != "unknown" {
		if len(c) > 7 {
			return c[:7]
		}
		return c
	}
	if info, ok := debug.ReadBuildInfo(); ok && info != nil {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				rev := strings.TrimSpace(setting.Value)
				if len(rev) > 7 {
					return rev[:7]
				}
				if rev != "" {
					return rev
				}
			}
		}
	}
	return "dev"
}

// BootstrapState is the fast, zero-subprocess startup payload returned immediately
// so the UI can populate config, version, and cached models without blocking on
// Accessibility or subprocess health probes.
type BootstrapState struct {
	AppVersion    string                        `json:"app_version"`
	AppCommit     string                        `json:"app_commit"`
	Config        cfgstore.Config               `json:"config"`
	Models        []cfgstore.ModelOption        `json:"models"`
	ModelState    cfgstore.ModelDiscoveryResult `json:"model_state"`
	Takeover      TakeoverSnapshot              `json:"takeover"`
	ZedSnippet    string                        `json:"zed_snippet"`
	WrapperPath   string                        `json:"wrapper_path"`
	MCPConfigPath string                        `json:"mcp_config_path"`
}

// InitialState is returned when the caller requests both bootstrap data and health report.
type InitialState struct {
	AppVersion    string                        `json:"app_version"`
	AppCommit     string                        `json:"app_commit"`
	Config        cfgstore.Config               `json:"config"`
	Models        []cfgstore.ModelOption        `json:"models"`
	ModelState    cfgstore.ModelDiscoveryResult `json:"model_state"`
	Report        health.Report                 `json:"report"`
	Takeover      TakeoverSnapshot              `json:"takeover"`
	SpaceProbe    SpaceProbeReport              `json:"space_probe"`
	ZedSnippet    string                        `json:"zed_snippet"`
	WrapperPath   string                        `json:"wrapper_path"`
	MCPConfigPath string                        `json:"mcp_config_path"`
}

// EnableMCPResult aggregates Path A (Gemini CLI settings.json) + Path B (Gemini.app mcp_config.json) results.
type EnableMCPResult struct {
	OK               bool                  `json:"ok"`
	PathA            installer.PathAResult `json:"path_a"`
	PathB            installer.PathBResult `json:"path_b"`
	PreferredToolSet bool                  `json:"preferred_tool_set"`
	Message          string                `json:"message"`
}

var chatStreamEvent = mygo.NewEvent[acpclient.StreamEvent]("chat-stream")

// ConfigService is bound to the MyGo WKWebView frontend as "ConfigService".
type ConfigService struct {
	configPath     string
	settingsPath   string
	mcpConfigPath  string
	sandboxBinPath string
	mainWin        *mygo.Window
	checker        *health.Checker
	orcaMgr        *orca.Manager
	dragMgr        *DragHelperManager
	takeoverMgr    *TakeoverOverlayManager
	chatClient     *acpclient.Client
	updaterMgr      *updater.Manager
	launchAgentMgr  *updater.LaunchAgentManager
	updateDialogMgr *UpdateDialogManager
	quitFn          func()
}

func (s *ConfigService) resolvedSettingsPath() string {
	if strings.TrimSpace(s.settingsPath) != "" {
		return s.settingsPath
	}
	return installer.DefaultGeminiSettingsPath()
}

func (s *ConfigService) resolvedMCPConfigPath() string {
	if strings.TrimSpace(s.mcpConfigPath) != "" {
		return s.mcpConfigPath
	}
	return installer.DefaultGeminiMCPConfigPath()
}

func (s *ConfigService) resolvedSandboxBinPath() string {
	if strings.TrimSpace(s.sandboxBinPath) != "" {
		return s.sandboxBinPath
	}
	return installer.DefaultSandboxMCPBinPath()
}

func NewConfigService(quitFn func()) *ConfigService {
	cfgPath := cfgstore.DefaultPath()
	cfg, _, _ := cfgstore.Load(cfgPath)
	acpBin := cfgstore.EnsureStableACPPath(cfgstore.ResolveACPBin(cfg.AcpBin))
	orcaMgr := orca.NewManager(acpBin)
	checker := health.NewChecker(cfgPath, orcaMgr)
	svc := &ConfigService{
		configPath:  cfgPath,
		checker:     checker,
		orcaMgr:     orcaMgr,
		dragMgr:     NewDragHelperManager(checker),
		takeoverMgr: NewTakeoverOverlayManager(cfgPath),
		quitFn:      quitFn,
	}
	svc.chatClient = acpclient.NewClient(
		func() string {
			cfg, _, _ := cfgstore.Load(svc.configPath)
			return cfgstore.ResolveACPBin(cfg.AcpBin)
		},
		func() string {
			cfg, _, _ := cfgstore.Load(svc.configPath)
			if d := cfgstore.ExpandHome(cfg.HubDir); strings.TrimSpace(d) != "" {
				return d
			}
			return cfgstore.ShareDir()
		},
		func(ev acpclient.StreamEvent) {
			if svc.mainWin != nil && !svc.mainWin.IsDestroyed() {
				_ = chatStreamEvent.Emit(svc.mainWin, ev)
			}
		},
	)
	svc.chatClient.SetEnvFn(func() []string {
		cfg, _, _ := cfgstore.Load(svc.configPath)
		helperPath := cfgstore.ResolveHelperPath(cfg.AxHelper)
		if strings.TrimSpace(helperPath) == "" {
			return nil
		}
		return []string{"GEMINI_DESKTOP_AX_HELPER=" + helperPath}
	})
	svc.takeoverMgr.SetChatActiveFn(svc.chatClient.IsActiveTurn)
	svc.updateDialogMgr = NewUpdateDialogManager(
		func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult {
			res, _ := svc.ensureUpdater().DownloadLatest(ctx, onProgress)
			return res
		},
		func(version string) error {
			return svc.IgnoreUpdateVersion(version)
		},
		func(path string) error {
			return svc.OpenDownloadedUpdate(path)
		},
		func(text string) error {
			return svc.CopyText(text)
		},
		func(res updater.CheckResult) {
			if svc.mainWin != nil && !svc.mainWin.IsDestroyed() {
				_ = updateStateChangedEvent.Emit(svc.mainWin, UpdateCheckResponse{CheckResult: res})
			}
		},
	)
	svc.updateDialogMgr.SetInstallFn(func(path string) error {
		return svc.InstallDownloadedUpdate(path)
	})
	svc.updateDialogMgr.SetInstalledVersionFn(func() string {
		return svc.ensureUpdater().InstalledVersionOnDisk()
	})
	go svc.healLaunchAgentIfMoved()
	return svc
}

func (s *ConfigService) attachMainWindow(w *mygo.Window) {
	s.mainWin = w
	if s.dragMgr != nil {
		s.dragMgr.AttachMainWindow(w)
	}
	if s.takeoverMgr != nil {
		s.takeoverMgr.AttachMainWindow(w)
	}
	if s.updateDialogMgr != nil {
		s.updateDialogMgr.AttachMainWindow(w)
	}
}

// SetWindowTitle updates the native macOS window title to stay in sync with UI locale.
func (s *ConfigService) SetWindowTitle(title string) {
	title = strings.TrimSpace(title)
	if title == "" || s.mainWin == nil {
		return
	}
	s.mainWin.SetTitle(title)
}

func buildZedSnippet(acpBinPath, _ string) string {
	// Zero env vars by default: gemini-desktop-acp reads ~/.local/share/gemini-desktop-acp/config.json live on every turn.
	doc := map[string]any{
		"agent_servers": map[string]any{
			"gemini-desktop": map[string]any{
				"command": acpBinPath,
			},
		},
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	return string(b)
}

// GetBootstrapState returns local config, cached models, version, and takeover snapshot
// without spawning any external subprocesses so startup first paint is never blocked.
func (s *ConfigService) GetBootstrapState() BootstrapState {
	cfg, _, _ := cfgstore.Load(s.configPath)
	acpBin := cfgstore.EnsureStableACPPath(cfgstore.ResolveACPBin(cfg.AcpBin))
	modelState := cfgstore.LoadCachedModelsResult(cfg.StateDir)
	return BootstrapState{
		AppVersion:    AppVersion,
		AppCommit:     resolvedAppCommit(),
		Config:        cfg,
		Models:        modelState.Models,
		ModelState:    modelState,
		Takeover:      s.takeoverMgr.Snapshot(),
		ZedSnippet:    buildZedSnippet(acpBin, cfg.PreferredTool),
		WrapperPath:   acpBin,
		MCPConfigPath: s.resolvedMCPConfigPath(),
	}
}

func (s *ConfigService) GetInitialState(slot string) InitialState {
	if strings.TrimSpace(slot) == "" {
		slot = "gemini"
	}
	boot := s.GetBootstrapState()
	rep := s.checker.CheckAll(context.Background(), slot)
	return InitialState{
		AppVersion:    boot.AppVersion,
		AppCommit:     boot.AppCommit,
		Config:        boot.Config,
		Models:        boot.Models,
		ModelState:    boot.ModelState,
		Report:        rep,
		Takeover:      boot.Takeover,
		ZedSnippet:    boot.ZedSnippet,
		WrapperPath:   boot.WrapperPath,
		MCPConfigPath: boot.MCPConfigPath,
	}
}

// RefreshModels discovers the user's selectable models dynamically with cache/builtin fallback.
func (s *ConfigService) RefreshModels(force bool) cfgstore.ModelDiscoveryResult {
	cfg, _, _ := cfgstore.Load(s.configPath)
	acpBin := cfgstore.ResolveACPBin(cfg.AcpBin)
	return cfgstore.DiscoverModels(context.Background(), cfgstore.ModelDiscoverOptions{
		StateDir:     cfg.StateDir,
		ACPBin:       acpBin,
		ForceRefresh: force,
	})
}

func (s *ConfigService) GetTakeoverState() TakeoverSnapshot {
	return s.takeoverMgr.Snapshot()
}

func (s *ConfigService) OpenTakeoverBar() TakeoverSnapshot {
	return s.takeoverMgr.OpenBar()
}

func (s *ConfigService) CloseTakeoverOverlays() {
	if s.takeoverMgr != nil {
		s.takeoverMgr.CloseAll()
	}
}

func (s *ConfigService) PauseTakeover() TakeoverSnapshot {
	return s.takeoverMgr.PauseManual()
}

func (s *ConfigService) ResumeTakeover() TakeoverSnapshot {
	return s.takeoverMgr.Resume()
}

func (s *ConfigService) SetAutoPauseOnActivity(enabled bool) (TakeoverSnapshot, error) {
	cfg, _, _ := cfgstore.Load(s.configPath)
	cfg.AutoPauseOnActivity = cfgstore.BoolPtr(enabled)
	if err := cfgstore.Save(s.configPath, cfg); err != nil {
		return s.takeoverMgr.Snapshot(), err
	}
	return s.takeoverMgr.SetAutoPauseEnabled(enabled), nil
}

func (s *ConfigService) ProbePrivateSpace() SpaceProbeReport {
	return s.takeoverMgr.ProbePrivateSpace()
}

func (s *ConfigService) CheckStatus(slot string) health.Report {
	if strings.TrimSpace(slot) == "" {
		slot = "gemini"
	}
	return s.checker.CheckAll(context.Background(), slot)
}

func (s *ConfigService) CheckAccessibility() map[string]any {
	cfg, _, _ := cfgstore.Load(s.configPath)
	acpBin := cfgstore.ResolveACPBin(cfg.AcpBin)
	helperPath := cfgstore.ResolveHelperPath(cfg.AxHelper)
	chain := s.checker.CheckAccessibilityChain(context.Background(), acpBin, helperPath)
	return map[string]any{
		"trusted":        chain.Trusted,
		"helper_exists":  chain.HelperExists,
		"helper_path":    helperPath,
		"runtime_helper": chain.RuntimeHelper,
		"broken_stage":   chain.BrokenStage,
		"diagnosis":      chain.Diagnosis,
	}
}

func (s *ConfigService) LoadConfig() cfgstore.Config {
	cfg, _, _ := cfgstore.Load(s.configPath)
	return cfg
}

func (s *ConfigService) SaveConfig(cfg cfgstore.Config) (cfgstore.Config, error) {
	// Preserve disclaimer acceptance, app-connection metadata, and auto-update opt-in when omitted by form payload.
	existing, exists, _ := cfgstore.Load(s.configPath)
	if exists {
		if cfg.MCPDisclaimerAcceptedAt == "" {
			cfg.MCPDisclaimerAcceptedAt = existing.MCPDisclaimerAcceptedAt
		}
		if cfg.AutoCheckUpdates == nil {
			cfg.AutoCheckUpdates = existing.AutoCheckUpdates
		}
		if strings.TrimSpace(cfg.PreferredTool) != cfgstore.DefaultPreferredToolName {
			cfg.MCPAppConnectedAt = ""
		} else if cfg.MCPAppConnectedAt == "" {
			cfg.MCPAppConnectedAt = existing.MCPAppConnectedAt
		}
	}
	if err := cfgstore.Save(s.configPath, cfg); err != nil {
		return cfg, err
	}
	saved, _, _ := cfgstore.Load(s.configPath)

	// When built-in local MCP is already registered in ~/.gemini/config/mcp_config.json
	// and the loopback address changed, sync ONLY our entry without touching user entries.
	mcpConfigPath := s.resolvedMCPConfigPath()
	addrChanged := saved.MCPHTTPAddr != existing.MCPHTTPAddr
	if addrChanged &&
		installer.IsRegisteredInMCPConfig(mcpConfigPath, installer.DefaultServerName) {
		endpointURL := cfgstore.BuildLoopbackMCPURL(saved.MCPHTTPAddr)
		if _, err := installer.MergeMCPConfigJSON(mcpConfigPath, installer.DefaultServerName, endpointURL); err != nil {
			return saved, fmt.Errorf("配置已保存，但同步 ~/.gemini/config/mcp_config.json 失败：%w", err)
		}
	}
	// Belt-and-suspenders: close idle Chat Test ACP subprocess so next chat binds the new port immediately;
	// if a turn is actively in flight, leave it alive so DynamicLoopbackHTTP hot-rebinds without interruption.
	if addrChanged && s.chatClient != nil && !s.chatClient.IsActiveTurn() {
		s.CloseChatClient()
	}
	return saved, nil
}

func (s *ConfigService) ResetConfig() (cfgstore.Config, error) {
	def := cfgstore.DefaultConfig()
	existing, exists, _ := cfgstore.Load(s.configPath)
	// Scheme A: align default preferred_tool with locally installed built-in MCP
	// so resetting preferences never silently disables an already-registered gemini-local-mcp.
	mcpConfigPath := s.resolvedMCPConfigPath()
	mcpRegistered := installer.IsRegisteredInMCPConfig(mcpConfigPath, installer.DefaultServerName) ||
		installer.IsRegisteredInSettings(s.resolvedSettingsPath(), installer.DefaultServerName)
	if mcpRegistered {
		def.PreferredTool = cfgstore.DefaultPreferredToolName
		if exists {
			def.MCPDisclaimerAcceptedAt = existing.MCPDisclaimerAcceptedAt
			def.MCPAppConnectedAt = existing.MCPAppConnectedAt
		}
	}
	if err := cfgstore.Save(s.configPath, def); err != nil {
		return def, err
	}
	addrChanged := !exists || existing.MCPHTTPAddr != def.MCPHTTPAddr
	if installer.IsRegisteredInMCPConfig(mcpConfigPath, installer.DefaultServerName) && addrChanged {
		endpointURL := cfgstore.BuildLoopbackMCPURL(def.MCPHTTPAddr)
		if _, err := installer.MergeMCPConfigJSON(mcpConfigPath, installer.DefaultServerName, endpointURL); err != nil {
			return def, fmt.Errorf("已恢复默认设置，但同步 ~/.gemini/config/mcp_config.json 失败：%w", err)
		}
	}
	if addrChanged && s.chatClient != nil && !s.chatClient.IsActiveTurn() {
		s.CloseChatClient()
	}
	// ResetConfig sets auto_check_updates back to default (false); unregister LaunchAgent so launchd stays in sync.
	if s.launchAgentMgr != nil || existing.AutoCheckUpdatesEnabled() {
		if err := s.ensureLaunchAgent().Unregister(s.ensureUpdater().DownloadsDir); err != nil {
			updater.Logf(s.ensureUpdater().LogPath, "reset-config launchagent unregister failed: %v", err)
		}
	}
	return def, nil
}

func (s *ConfigService) OpenAccessibilitySettings() error {
	return exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility").Start()
}

// StartAccessibilityGuide opens macOS Accessibility settings AND shows the always-on-top
// floating drag helper bar with a native file-drag handle for gemini-ax-helper.
func (s *ConfigService) StartAccessibilityGuide() error {
	cfg, _, _ := cfgstore.Load(s.configPath)
	helperPath := cfgstore.ResolveHelperPath(cfg.AxHelper)
	if s.dragMgr != nil {
		s.dragMgr.Open(helperPath)
	}
	return s.OpenAccessibilitySettings()
}

// CloseAccessibilityGuide closes the floating drag helper bar if open.
func (s *ConfigService) CloseAccessibilityGuide() {
	if s.dragMgr != nil {
		s.dragMgr.Close()
	}
}

// BringToFront brings the main configuration window back to the foreground.
func (s *ConfigService) BringToFront() {
	if s.dragMgr != nil {
		s.dragMgr.bringMainToFront()
	}
}

func (s *ConfigService) RevealHelperInFinder() error {
	cfg, _, _ := cfgstore.Load(s.configPath)
	p := cfgstore.ResolveHelperPath(cfg.AxHelper)
	return exec.Command("open", "-R", p).Start()
}

func (s *ConfigService) RevealFileInFinder(path string) error {
	p := cfgstore.ExpandHome(path)
	if strings.TrimSpace(p) == "" {
		p = s.resolvedMCPConfigPath()
	}
	return exec.Command("open", "-R", p).Start()
}

func (s *ConfigService) CopyText(text string) error {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// OpenExternalURL opens an http(s) URL in the user's default system browser.
func (s *ConfigService) OpenExternalURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("不支持的外部链接：%s", rawURL)
	}
	return exec.Command("open", u.String()).Start()
}

// OpenAuditLogDir ensures the local MCP audit log directory exists and opens it in Finder.
func (s *ConfigService) OpenAuditLogDir() error {
	dir := filepath.Join(cfgstore.ShareDir(), "audit")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return exec.Command("open", dir).Start()
}

func (s *ConfigService) LaunchGeminiApp() error {
	// Always prefer activating an already-running Gemini instance (Veneer clone first, then system default).
	if _, _, ok := installer.ActivateRunningGemini(context.Background()); ok {
		return nil
	}
	// Resolve launch target dynamically with hardcoded Veneer-first priority,
	// falling back to system default /Applications/Gemini.app when Veneer is not installed.
	appPath := cfgstore.ResolveGeminiLaunchApp()
	if _, err := os.Stat(appPath); err != nil {
		return fmt.Errorf("未找到 Gemini 应用（已尝试 Veneer 快捷方式与 %s），请先安装 Gemini 应用", appPath)
	}
	return exec.Command("open", "-a", appPath).Start()
}

func (s *ConfigService) CreateHubDir() error {
	cfg, _, _ := cfgstore.Load(s.configPath)
	return health.EnsureHubDir(cfg.HubDir)
}

func (s *ConfigService) ApplyOrcaConfig(slot string) orca.ApplyResult {
	cfg, _, _ := cfgstore.Load(s.configPath)
	return s.orcaMgr.Apply(slot, cfg.PreferredTool)
}

func (s *ConfigService) ApplyOrcaConfigWithRestart(slot string) orca.ApplyResult {
	cfg, _, _ := cfgstore.Load(s.configPath)
	return s.orcaMgr.ApplyWithRestart(slot, cfg.PreferredTool)
}

// EnableLocalMCP records disclaimer acceptance, installs the MCP binary into the
// Seatbelt-permitted directory, writes ~/.gemini/config/mcp_config.json (0600) for Gemini.app
// and ~/.gemini/settings.json for Gemini CLI.
func (s *ConfigService) EnableLocalMCP(acceptedDisclaimer bool) EnableMCPResult {
	if !acceptedDisclaimer {
		return EnableMCPResult{
			Message: "请先阅读并勾选免责声明后再启用。",
		}
	}

	cfg, _, _ := cfgstore.Load(s.configPath)
	cfg.MCPDisclaimerAcceptedAt = time.Now().UTC().Format(time.RFC3339)
	_ = cfgstore.Save(s.configPath, cfg)

	acpBin := cfgstore.ResolveACPBin(cfg.AcpBin)
	if abs, err := filepath.Abs(acpBin); err == nil {
		acpBin = abs
	}

	settingsPath := s.resolvedSettingsPath()
	mcpConfigPath := s.resolvedMCPConfigPath()
	sandboxBinPath := s.resolvedSandboxBinPath()

	pathBRes := installer.InstallPathB(installer.PathBOptions{
		MCPConfigPath:  mcpConfigPath,
		ServerName:     installer.DefaultServerName,
		SourceBinPath:  acpBin,
		SandboxBinPath: sandboxBinPath,
		EndpointURL:    cfgstore.BuildLoopbackMCPURL(cfg.MCPHTTPAddr),
	})

	binForCLI := pathBRes.BinaryPath
	if strings.TrimSpace(binForCLI) == "" {
		binForCLI = acpBin
	}
	pathARes := installer.InstallPathA(context.Background(), installer.PathAOptions{
		SettingsPath: settingsPath,
		ServerName:   installer.DefaultServerName,
		AbsBinPath:   binForCLI,
		Trust:        true,
	})

	if !pathBRes.OK {
		if cfg.MCPAppConnectedAt != "" || strings.TrimSpace(cfg.PreferredTool) == cfgstore.DefaultPreferredToolName {
			cfg.MCPAppConnectedAt = ""
			if strings.TrimSpace(cfg.PreferredTool) == cfgstore.DefaultPreferredToolName {
				cfg.PreferredTool = ""
			}
			_ = cfgstore.Save(s.configPath, cfg)
		}
		return EnableMCPResult{
			OK:               false,
			PathA:            pathARes,
			PathB:            pathBRes,
			PreferredToolSet: false,
			Message:          pathBRes.Message,
		}
	}

	preferredSet := false
	cfg.PreferredTool = cfgstore.DefaultPreferredToolName
	cfg.MCPAppConnectedAt = time.Now().UTC().Format(time.RFC3339)
	if err := cfgstore.Save(s.configPath, cfg); err == nil {
		preferredSet = true
	}

	return EnableMCPResult{
		OK:               true,
		PathA:            pathARes,
		PathB:            pathBRes,
		PreferredToolSet: preferredSet,
		Message:          "已写入 Gemini 配置文件（0600 权限），请在 Gemini 对话输入框中输入 @ 查看并使用 @gemini-local-mcp。",
	}
}

// DisableLocalMCP clears GEMINI_DESKTOP_PREFERRED_TOOL + config marker and removes
// gemini-local-mcp from both ~/.gemini/settings.json and ~/.gemini/config/mcp_config.json.
func (s *ConfigService) DisableLocalMCP() error {
	cfg, _, _ := cfgstore.Load(s.configPath)
	cfg.PreferredTool = ""
	cfg.MCPAppConnectedAt = ""
	if err := cfgstore.Save(s.configPath, cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	_ = installer.RemoveFromSettingsJSON(s.resolvedSettingsPath(), installer.DefaultServerName)
	_ = installer.RemoveFromMCPConfigJSON(s.resolvedMCPConfigPath(), installer.DefaultServerName)
	return nil
}

func (s *ConfigService) ChatListSessions() []acpclient.Session {
	if s.chatClient == nil {
		return nil
	}
	return s.chatClient.ListSessions()
}

func (s *ConfigService) ChatNewSession() (acpclient.Session, error) {
	if s.chatClient == nil {
		return acpclient.Session{}, fmt.Errorf("对话服务未初始化")
	}
	return s.chatClient.CreateSession(context.Background())
}

func (s *ConfigService) ChatDeleteSession(sessionID string) error {
	if s.chatClient == nil {
		return nil
	}
	return s.chatClient.DeleteSession(context.Background(), sessionID)
}

func (s *ConfigService) ChatSendPrompt(sessionID, text string, images []acpclient.ImageAttachment) (acpclient.Session, error) {
	if s.chatClient == nil {
		return acpclient.Session{}, fmt.Errorf("对话服务未初始化")
	}
	return s.chatClient.SendPrompt(context.Background(), sessionID, text, images)
}

func (s *ConfigService) ChatCancelTurn(sessionID string) error {
	if s.chatClient == nil {
		return nil
	}
	return s.chatClient.CancelTurn(sessionID)
}

func (s *ConfigService) ChatSetModel(sessionID, modelID string) (acpclient.Session, error) {
	if s.chatClient == nil {
		return acpclient.Session{}, fmt.Errorf("对话服务未初始化")
	}
	return s.chatClient.SetModel(context.Background(), sessionID, modelID)
}

func (s *ConfigService) CloseChatClient() {
	if s.chatClient != nil {
		s.chatClient.Close()
	}
}

func (s *ConfigService) Quit() {
	s.CloseChatClient()
	if s.quitFn != nil {
		s.quitFn()
	}
}
