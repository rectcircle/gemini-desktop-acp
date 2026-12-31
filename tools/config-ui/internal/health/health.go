package health

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gemini-desktop-acp-config-ui/internal/cfgstore"
	"gemini-desktop-acp-config-ui/internal/installer"
	"gemini-desktop-acp-config-ui/internal/orca"
)

// CheckItem represents one row in the 7-item overview health checklist.
type CheckItem struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Status  string `json:"status"` // "ok", "warn", "err"
	Action  string `json:"action,omitempty"`
	Pane    string `json:"pane,omitempty"`
}

// LocalMCPStatus describes the optional built-in local MCP status shown on Pane 2.
type LocalMCPStatus struct {
	Enabled        bool   `json:"enabled"`
	AppConnected   bool   `json:"app_connected"`
	Partial        bool   `json:"partial"`
	CLIRegistered  bool   `json:"cli_registered"`
	PreferredTool  string `json:"preferred_tool"`
	BinaryReady    bool   `json:"binary_ready"`
	DisclaimerTime string `json:"disclaimer_accepted_at,omitempty"`
	AppConnectedAt string `json:"app_connected_at,omitempty"`
}

// ChainCheckResult captures the end-to-end runtime Accessibility chain status:
// Gemini ACP.app --(disclaimed posix_spawn)--> gemini-desktop-acp check --> gemini-ax-helper serve.
//
// GUARDRAIL: Never regress this to a point check that invokes gemini-ax-helper directly.
// A direct file check cannot detect broken TCC responsibility inheritance, missing disclaim,
// or helper path drift between Config UI and the live gemini-desktop-acp runtime.
type ChainCheckResult struct {
	Trusted        bool   `json:"trusted"`
	HelperExists   bool   `json:"helper_exists"`
	ACPBinExists   bool   `json:"acp_bin_exists"`
	ExpectedHelper string `json:"expected_helper"`
	RuntimeHelper  string `json:"runtime_helper,omitempty"`
	GeminiRunning  bool   `json:"gemini_running"`
	GeminiModel    string `json:"gemini_model,omitempty"`
	BrokenStage    string `json:"broken_stage,omitempty"` // "", "helper_missing", "acp_missing", "spawn_failed", "path_mismatch", "tcc_untrusted"
	Diagnosis      string `json:"diagnosis,omitempty"`
}

// Report is the full health check payload returned to the UI.
type Report struct {
	Items                  []CheckItem    `json:"items"`
	OKCount                int            `json:"ok_count"`
	TotalCount             int            `json:"total_count"`
	Accessibility          bool           `json:"accessibility_ok"`
	AccessibilityStage     string         `json:"accessibility_stage,omitempty"`
	AccessibilityDiagnosis string         `json:"accessibility_diagnosis,omitempty"`
	HelperPath             string         `json:"helper_path"`
	RuntimeHelperPath      string         `json:"runtime_helper_path,omitempty"`
	HelperExists           bool           `json:"helper_exists"`
	GeminiInstalled        bool           `json:"gemini_installed"`
	GeminiRunning          bool           `json:"gemini_running"`
	GeminiModel            string         `json:"gemini_model"`
	OrcaStatus             orca.Status    `json:"orca"`
	LocalMCP               LocalMCPStatus `json:"local_mcp"`
	ConfigExists           bool           `json:"config_exists"`
	CheckedAt              string         `json:"checked_at"`
}

// Checker runs the environment and permission health check.
type Checker struct {
	ConfigPath            string
	SettingsPath          string
	MCPConfigPath         string
	OrcaManager           *orca.Manager
	RunCmdFn              func(ctx context.Context, name string, args ...string) ([]byte, error)
	RunDisclaimedCmdFn    func(ctx context.Context, name string, args ...string) ([]byte, error)
	RunDisclaimedEnvCmdFn func(ctx context.Context, extraEnv []string, name string, args ...string) ([]byte, error)
	GeminiInstalledFn     func() bool
}

func NewChecker(configPath string, orcaMgr *orca.Manager) *Checker {
	return &Checker{
		ConfigPath:    configPath,
		SettingsPath:  installer.DefaultGeminiSettingsPath(),
		MCPConfigPath: installer.DefaultGeminiMCPConfigPath(),
		OrcaManager:   orcaMgr,
	}
}

func defaultRunCmdWithEnv(ctx context.Context, extraEnv []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return out.Bytes(), err
}

func (c *Checker) runDisclaimedCmdWithEnv(ctx context.Context, extraEnv []string, name string, args ...string) ([]byte, error) {
	if c.RunDisclaimedEnvCmdFn != nil {
		return c.RunDisclaimedEnvCmdFn(ctx, extraEnv, name, args...)
	}
	if c.RunDisclaimedCmdFn != nil {
		return c.RunDisclaimedCmdFn(ctx, name, args...)
	}
	if c.RunCmdFn != nil {
		return c.RunCmdFn(ctx, name, args...)
	}
	return runDisclaimedCmdWithEnv(ctx, extraEnv, name, args...)
}

func canonicalPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(p)
}

// CheckAccessibilityChain verifies Accessibility end-to-end through the exact same
// runtime spawn chain used by Chat Test:
//   Gemini ACP.app --(disclaimed posix_spawn + GEMINI_DESKTOP_AX_HELPER)--> gemini-desktop-acp check --> gemini-ax-helper serve
//
// GUARDRAIL: Do NOT bypass gemini-desktop-acp to invoke gemini-ax-helper directly.
// Any break in binary presence, spawn/disclaim chain, helper path alignment, or TCC trust
// is surfaced with BrokenStage and Diagnosis before the user ever opens Chat Test.
func (c *Checker) CheckAccessibilityChain(ctx context.Context, acpBin, expectedHelperPath string) ChainCheckResult {
	res := ChainCheckResult{
		ExpectedHelper: expectedHelperPath,
		HelperExists:   isExecutableFile(expectedHelperPath),
		ACPBinExists:   isExecutableFile(acpBin),
	}
	if !res.HelperExists {
		res.BrokenStage = "helper_missing"
		res.Diagnosis = "未找到辅助组件文件（gemini-ax-helper），请先重新安装"
		return res
	}
	if !res.ACPBinExists {
		res.BrokenStage = "acp_missing"
		res.Diagnosis = "未找到本地对话服务（gemini-desktop-acp），无法校验运行时权限链"
		return res
	}

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	extraEnv := []string{"GEMINI_DESKTOP_AX_HELPER=" + expectedHelperPath}
	out, runErr := c.runDisclaimedCmdWithEnv(cctx, extraEnv, acpBin, "check")

	var parsed struct {
		OK         bool   `json:"ok"`
		HelperPath string `json:"helper_path"`
		Error      string `json:"error"`
		Result     *struct {
			AccessibilityOK bool   `json:"accessibility_ok"`
			GeminiRunning   bool   `json:"gemini_running"`
			Model           string `json:"model"`
		} `json:"result"`
	}
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 || json.Unmarshal(trimmed, &parsed) != nil {
		res.BrokenStage = "spawn_failed"
		if runErr != nil {
			res.Diagnosis = "运行时链路自检启动失败，请确认本地对话服务可执行"
		} else {
			res.Diagnosis = "运行时链路自检返回异常，请检查本地对话服务"
		}
		return res
	}

	res.RuntimeHelper = strings.TrimSpace(parsed.HelperPath)
	if parsed.Result != nil {
		res.GeminiRunning = parsed.Result.GeminiRunning
		res.GeminiModel = strings.TrimSpace(parsed.Result.Model)
	}

	if res.RuntimeHelper != "" && canonicalPath(res.RuntimeHelper) != canonicalPath(expectedHelperPath) {
		res.BrokenStage = "path_mismatch"
		res.Diagnosis = "运行时使用的辅助组件路径与配置不一致，请重新配置"
		return res
	}

	if parsed.Result == nil || !parsed.Result.AccessibilityOK {
		res.BrokenStage = "tcc_untrusted"
		res.Diagnosis = "运行时权限链未生效（辅助功能未授权或责任进程未继承），请重新拖拽授权"
		return res
	}

	res.Trusted = true
	return res
}

func isExecutableFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

func isWritableDir(dir string) bool {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return false
	}
	f, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// CheckAll runs the slimmed 4-item user-facing health check while still probing internal binary/config state.
func (c *Checker) CheckAll(ctx context.Context, orcaSlot string) Report {
	cfg, cfgExists, _ := cfgstore.Load(c.ConfigPath)
	acpBin := cfgstore.ResolveACPBin(cfg.AcpBin)
	helperPath := cfgstore.ResolveHelperPath(cfg.AxHelper)

	acpOK := isExecutableFile(acpBin)

	// 1. 辅助功能权限（端到端运行时链路检查：配置 UI --disclaim--> gemini-desktop-acp check --> gemini-ax-helper）
	chain := c.CheckAccessibilityChain(ctx, acpBin, helperPath)
	axTrusted := chain.Trusted
	helperExists := chain.HelperExists
	item1 := CheckItem{ID: "accessibility", Title: "辅助功能权限", Pane: "setup"}
	if axTrusted {
		item1.Status = "ok"
		item1.Summary = "已开启"
	} else {
		item1.Status = "err"
		item1.Summary = "未开启"
		if chain.Diagnosis != "" {
			item1.Summary = chain.Diagnosis
		}
		item1.Action = "去授权"
	}

	// 2. Gemini 应用（复用同一次运行时链路自检返回的进程与模型状态，并在未运行时检测是否已安装）
	geminiRunning := chain.GeminiRunning
	geminiModel := chain.GeminiModel
	geminiInstalled := geminiRunning
	if !geminiInstalled {
		if c.GeminiInstalledFn != nil {
			geminiInstalled = c.GeminiInstalledFn()
		} else {
			geminiInstalled = cfgstore.IsGeminiAppInstalled()
		}
	}
	item2 := CheckItem{ID: "gemini_app", Title: "Gemini 应用", Pane: "setup"}
	if geminiRunning {
		item2.Status = "ok"
		if geminiModel != "" {
			item2.Summary = "已在运行 · " + geminiModel
		} else {
			item2.Summary = "已在运行"
		}
	} else if !geminiInstalled {
		item2.Status = "warn"
		item2.Summary = "未安装"
		item2.Action = "下载 Gemini"
	} else {
		item2.Status = "warn"
		item2.Summary = "未运行"
		item2.Action = "打开应用"
	}

	// 3. 本地免授权工具
	// Enabled means ~/.gemini/config/mcp_config.json has a valid 0600 entry and the
	// local binary is ready. We honestly report config-written status (not "verified connected").
	cliReg := installer.IsRegisteredInSettings(c.SettingsPath, installer.DefaultServerName)
	appConfigWritten := installer.IsRegisteredInMCPConfig(c.MCPConfigPath, installer.DefaultServerName)
	preferredMatch := strings.TrimSpace(cfg.PreferredTool) == cfgstore.DefaultPreferredToolName
	localEnabled := appConfigWritten && acpOK
	localPartial := !localEnabled && (cliReg || preferredMatch)
	localMCP := LocalMCPStatus{
		Enabled:        localEnabled,
		AppConnected:   appConfigWritten,
		Partial:        localPartial,
		CLIRegistered:  cliReg,
		PreferredTool:  cfg.PreferredTool,
		BinaryReady:    acpOK,
		DisclaimerTime: cfg.MCPDisclaimerAcceptedAt,
		AppConnectedAt: cfg.MCPAppConnectedAt,
	}
	item3 := CheckItem{ID: "local_mcp", Title: "本地免授权工具", Pane: "setup"}
	if localEnabled {
		item3.Status = "ok"
		item3.Summary = "已写入配置"
	} else if localPartial {
		item3.Status = "warn"
		item3.Summary = "部分完成 · 待写入应用配置"
		item3.Action = "继续配置"
	} else {
		item3.Status = "warn"
		item3.Summary = "未启用"
		item3.Action = "去启用"
	}

	// 4. Orca 接入
	orcaMgr := c.OrcaManager
	if orcaMgr == nil {
		orcaMgr = orca.NewManager(cfgstore.ResolveOrcaWrapper())
	}
	orcaSt := orcaMgr.ReadStatus(orcaSlot, cfg.PreferredTool)
	item4 := CheckItem{ID: "orca", Title: "Orca 接入", Pane: "clients"}
	if orcaSt.Configured {
		item4.Status = "ok"
		item4.Summary = fmt.Sprintf("已接入 %s", orcaSt.Slot)
	} else if orcaSt.StaleEnv || orcaSt.StalePath {
		item4.Status = "warn"
		item4.Summary = "配置过旧"
		item4.Action = "重新配置"
	} else {
		item4.Status = "warn"
		item4.Summary = "未配置"
		item4.Action = "去配置"
	}

	items := []CheckItem{item1, item2, item3, item4}
	okCount := 0
	for _, it := range items {
		if it.Status == "ok" {
			okCount++
		}
	}

	return Report{
		Items:                  items,
		OKCount:                okCount,
		TotalCount:             len(items),
		Accessibility:          axTrusted,
		AccessibilityStage:     chain.BrokenStage,
		AccessibilityDiagnosis: chain.Diagnosis,
		HelperPath:             helperPath,
		RuntimeHelperPath:      chain.RuntimeHelper,
		HelperExists:           helperExists,
		GeminiInstalled:        geminiInstalled,
		GeminiRunning:          geminiRunning,
		GeminiModel:            geminiModel,
		OrcaStatus:             orcaSt,
		LocalMCP:               localMCP,
		ConfigExists:           cfgExists,
		CheckedAt:              time.Now().Format(time.RFC3339),
	}
}

// EnsureHubDir creates the shared hub workspace directory if it does not exist.
func EnsureHubDir(hubDir string) error {
	p := cfgstore.ExpandHome(hubDir)
	if p == "" {
		p = filepath.Join(cfgstore.ShareDir(), "workspace")
	}
	return os.MkdirAll(p, 0o755)
}
