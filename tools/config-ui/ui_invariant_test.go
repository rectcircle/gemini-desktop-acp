package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

func isEmojiRune(r rune) bool {
	switch {
	case r >= 0x1F300 && r <= 0x1FAFF: // Misc Symbols & Pictographs, Emoticons, Transport, Supplemental Symbols
		return true
	case r >= 0x2600 && r <= 0x27BF: // Misc Symbols & Dingbats (except standard punctuation)
		return true
	case r == 0xFE0F || r == 0x200D: // Variation Selector-16 / ZWJ used in emoji sequences
		return true
	case r >= 0x2300 && r <= 0x23FF: // Misc Technical (e.g. hourglass, watch)
		return true
	}
	return false
}

// TestInvariant_NoEmojiInUI enforces Owner redline: zero Emoji anywhere in UI HTML/CSS/JS or Go UI code.
func TestInvariant_NoEmojiInUI(t *testing.T) {
	files := []string{
		"frontend/index.html",
		"main.go",
		"service.go",
		"drag_helper.go",
		"window_sync.go",
		"sys_settings_darwin.go",
		"takeover_overlay.go",
		filepath.Join("internal", "health", "health.go"),
		filepath.Join("internal", "health", "disclaim_darwin.go"),
		filepath.Join("internal", "orca", "orca.go"),
		filepath.Join("internal", "installer", "installer.go"),
		filepath.Join("internal", "installer", "gemini_proc.go"),
		filepath.Join("internal", "installer", "activate_darwin.go"),
		filepath.Join("internal", "acpclient", "client.go"),
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		for idx, r := range string(data) {
			if isEmojiRune(r) {
				t.Errorf("emoji rune U+%04X (%q) found in %s at byte offset %d", r, r, f, idx)
			}
		}
	}
}

var (
	reStyleTag  = regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style>`)
	reScriptTag = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`)
	reCodeBlock = regexp.MustCompile(`(?is)<div\b[^>]*class="code-block"[^>]*>.*?</div>`)
	reModalBox  = regexp.MustCompile(`(?is)<div\b[^>]*id="mcpModal"[^>]*>.*?</div>\s*</div>\s*</div>`)
	reHTMLTag   = regexp.MustCompile(`(?s)<[^>]+>`)
)

// TestInvariant_NoJargonInUI enforces Owner redline: zero protocol/internal jargon in regular UI copy.
// Technical code snippets (.code-block) and the Owner-approved verbatim D7 disclaimer modal (#mcpModal)
// are excluded from the regular-UI jargon scan.
func TestInvariant_NoJargonInUI(t *testing.T) {
	raw, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	s := string(raw)
	s = reStyleTag.ReplaceAllString(s, " ")
	s = reScriptTag.ReplaceAllString(s, " ")
	s = reCodeBlock.ReplaceAllString(s, " ")
	// Strip the D7 verbatim disclaimer modal (Owner-approved Section 5.6 copy).
	if start := strings.Index(s, `id="mcpModal"`); start >= 0 {
		s = s[:start]
	}
	visibleText := reHTMLTag.ReplaceAllString(s, " ")
	// Owner explicitly approved the app brand name "Gemini ACP".
	visibleText = strings.ReplaceAll(visibleText, "Gemini ACP 配置", "Gemini")
	visibleText = strings.ReplaceAll(visibleText, "Gemini ACP Config", "Gemini")
	visibleText = strings.ReplaceAll(visibleText, "Gemini ACP", "Gemini")

	forbidden := []string{
		"ACP",
		"TCC",
		"SQLite",
		"WAL",
		"JSON-RPC",
		"stdio",
		"AXUIElement",
		"Mach-O",
		"content_hash",
		"dispatch.lock",
		"GEMINI_DESKTOP_",
	}
	for _, term := range forbidden {
		if strings.Contains(visibleText, term) {
			t.Errorf("forbidden jargon %q found in visible UI copy", term)
		}
	}

	// Ensure no stray control characters in visible text.
	for _, r := range visibleText {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			t.Errorf("unexpected control rune U+%04X in visible UI text", r)
		}
	}
}

// TestInvariant_TwoThemesOnlyAndSystemFollow verifies only aqua-light & obsidian-dark exist
// and theme auto-follows system appearance (no vibrancy-glass / nordic-slate / preview stage-bar).
func TestInvariant_TwoThemesOnlyAndSystemFollow(t *testing.T) {
	raw, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	s := string(raw)
	for _, mustHave := range []string{
		`[data-theme="aqua-light"]`,
		`[data-theme="obsidian-dark"]`,
		`prefers-color-scheme: dark`,
	} {
		if !strings.Contains(s, mustHave) {
			t.Errorf("frontend/index.html missing required theme rule %q", mustHave)
		}
	}
	for _, mustNotHave := range []string{
		"vibrancy-glass",
		"nordic-slate",
		"stage-bar",
		"simAxFail",
		"simOrcaFail",
		"模拟切换",
		"模拟 Orca 运行中",
	} {
		if strings.Contains(s, mustNotHave) {
			t.Errorf("frontend/index.html must not contain demo-only token %q", mustNotHave)
		}
	}
}

// TestInvariant_D7DisclaimerVerbatim verifies Section 5.6 D7 finalized disclaimer copy and default-locked button.
func TestInvariant_D7DisclaimerVerbatim(t *testing.T) {
	raw, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	s := string(raw)
	requiredPhrases := []string{
		"高权限风险提示与免责声明",
		"内置本地 MCP 工具（含文件读写、搜索与终端执行等核心能力）",
		"相当于授予模型对当前 macOS 用户环境的完全访问权限",
		"文件与数据风险",
		"系统与环境风险",
		"隐私与凭据风险",
		"我已阅读并理解上述风险，确认授予模型本机文件与终端访问权限并自愿承担后果",
		`id="mcpConfirmBtn" disabled`,
	}
	for _, phrase := range requiredPhrases {
		if !strings.Contains(s, phrase) {
			t.Errorf("D7 disclaimer missing required phrase %q", phrase)
		}
	}
	for _, forbidden := range []string{
		"gemini-desktop-acp mcp-serve",
		"6 项核心能力",
	} {
		if strings.Contains(s, forbidden) {
			t.Errorf("frontend/index.html must not contain %q", forbidden)
		}
	}
}

// TestInvariant_TitleBarUsesMyGoAppRegion ensures the title bar uses MyGo's --app-region
// instead of Electron's -webkit-app-region so the main window can be dragged by its title bar.
func TestInvariant_TitleBarUsesMyGoAppRegion(t *testing.T) {
	raw, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	s := string(raw)
	if !strings.Contains(s, "--app-region: drag") || !strings.Contains(s, "--app-region: no-drag") {
		t.Errorf("frontend/index.html must use --app-region: drag / no-drag for MyGo title bar dragging")
	}
	if strings.Contains(s, "-webkit-app-region") {
		t.Errorf("frontend/index.html must not use unsupported -webkit-app-region")
	}
}

// TestInvariant_QuickSetupFirstTabFourSteps verifies the first active tab is "快速设置" with 4 wizard steps.
func TestInvariant_QuickSetupFirstTabFourSteps(t *testing.T) {
	raw, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	s := string(raw)
	for _, must := range []string{
		`<button class="nav-item active" data-pane="setup"`,
		`<section class="pane active" id="pane-setup">`,
		`id="stepCard1"`,
		`id="stepCard2"`,
		`id="stepCard3"`,
		`id="stepCard4"`,
		`StartAccessibilityGuide`,
	} {
		if !strings.Contains(s, must) {
			t.Errorf("Quick Setup wizard missing required marker %q", must)
		}
	}
}

// TestInvariant_TakeoverUXOverlayAndPauseBar verifies Takeover UX controls, cross-Space floating bar,
// click-blocking overlay, toggleable active auto-pause, and exact rejection copy.
func TestInvariant_TakeoverUXOverlayAndPauseBar(t *testing.T) {
	htmlBytes, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	html := string(htmlBytes)
	for _, must := range []string{
		`id="globalTakeoverBanner"`,
		`id="chatPausedBanner"`,
		`ResumeTakeover`,
	} {
		if !strings.Contains(html, must) {
			t.Errorf("frontend/index.html missing Takeover UX recovery entry %q", must)
		}
	}
	for _, removed := range []string{
		`id="takeoverCard"`,
		`id="spaceProbeBadge"`,
		`id="spaceGuideRow"`,
		`id="cfgStateDir"`,
		`id="cfgLaunchApp"`,
		`id="cfgBundleMatch"`,
		`id="cfgAxHelper"`,
		`id="cfgAcpBin"`,
	} {
		if strings.Contains(html, removed) {
			t.Errorf("frontend/index.html must not contain removed settings block %q", removed)
		}
	}

	overlayBytes, err := os.ReadFile("takeover_overlay.go")
	if err != nil {
		t.Fatalf("read takeover_overlay.go: %v", err)
	}
	overlay := string(overlayBytes)
	if strings.Contains(overlay, `SetVisibleOnAllWorkspaces(true)`) {
		t.Errorf("takeover_overlay.go must NOT set SetVisibleOnAllWorkspaces(true); floating bar must strictly follow foreground Gemini window")
	}
	for _, must := range []string{
		`queryVisibleGeminiWindow`,
		`resolveBarBounds`,
		`resolveControlledVeilBounds`,
		`SetIgnoreMouseEvents(false)`,
		`SetIgnoreMouseEvents(true)`,
		`DisableFocus: true`,
		`AlwaysOnTop:  true`,
		`用户已暂停接管，请手动恢复`,
	} {
		if !strings.Contains(overlay, must) {
			t.Errorf("takeover_overlay.go missing required Takeover UX invariant %q", must)
		}
	}
}

// TestInvariant_QuickSetupFocusAndRestrainedPalette verifies Quick Setup Prototype 1 visual hierarchy:
// progress merged into vertical timeline (no separate top progress bar), sole white focal card
// for current step with smooth transition animation, completed steps collapsed to clickable
// bare summary rows, upcoming steps muted/non-interactive, and restrained neutral palette.
func TestInvariant_QuickSetupFocusAndRestrainedPalette(t *testing.T) {
	raw, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	s := string(raw)
	for _, must := range []string{
		`.setup-timeline`,
		`.step-rail`,
		`.step-line`,
		`.step-box`,
		`@keyframes stepCardFocusIn`,
		`.step-card.step-current`,
		`.step-card.step-done`,
		`.step-card.step-upcoming`,
		`.step-card.step-done .step-body { display: none; }`,
		`.step-card.step-upcoming .step-body { display: none; }`,
		`pointer-events: none;`,
		`id="setupDoneBanner"`,
		`.badge-neutral`,
		`.dot-neutral`,
		`.dot-hidden`,
		`function applyStepFocus(`,
		`function toggleDoneStep(`,
	} {
		if !strings.Contains(s, must) {
			t.Errorf("frontend/index.html missing Quick Setup Prototype 1 rule %q", must)
		}
	}
	for _, mustNot := range []string{
		`id="setupBarFill"`,
		`id="setupSummaryCount"`,
		`id="setupSummaryTitle"`,
	} {
		if strings.Contains(s, mustNot) {
			t.Errorf("frontend/index.html must not contain removed Quick Setup top progress bar token %q", mustNot)
		}
	}
}

// TestInvariant_DynamicModelDropdownAndCustomInput verifies dynamic model dropdown,
// TestInvariant_DynamicModelDropdownAndCustomInput verifies dynamic model list refresh
// and that the removed custom model input / disabled mode & hubDir guardrails hold.
func TestInvariant_DynamicModelDropdownAndCustomInput(t *testing.T) {
	raw, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	s := string(raw)
	for _, must := range []string{
		`id="cfgModel"`,
		`id="btnRefreshModels"`,
		`id="cfgModelSub"`,
		`RefreshModels`,
		`function refreshModels(`,
		`function onModelSelectChange(`,
		`id="segToolMode"`,
		`id="prefBuiltinMcpRow"`,
		`id="prefCustomMcpRow"`,
		`id="cfgHubDir" disabled`,
	} {
		if !strings.Contains(s, must) {
			t.Errorf("frontend/index.html missing preferences UI marker %q", must)
		}
	}
	for _, removed := range []string{
		`id="cfgModelCustomRow"`,
		`id="cfgModelCustom"`,
		`__custom__`,
		`自定义模型…`,
	} {
		if strings.Contains(s, removed) {
			t.Errorf("frontend/index.html must not contain removed custom model marker %q", removed)
		}
	}
}

// TestInvariant_DragHelperBidirectionalWindowSync verifies Round 3 drag-helper window sync guardrails:
// Float follows Main (one-way) and bidirectionally follows macOS System Settings (CGWindow+AX),
// while Main and System Settings remain strictly independent, with full teardown on Close.
func TestInvariant_DragHelperBidirectionalWindowSync(t *testing.T) {
	dragBytes, err := os.ReadFile("drag_helper.go")
	if err != nil {
		t.Fatalf("read drag_helper.go: %v", err)
	}
	dragSrc := string(dragBytes)
	for _, must := range []string{
		`mainWin.OnMove`,
		`fw.OnMove`,
		`computeFloatAnchorForSettings`,
		`newWindowSyncCoordinator`,
		`coord.Start()`,
		`coord.Stop()`,
		`runWindowSyncLoop`,
	} {
		if !strings.Contains(dragSrc, must) {
			t.Errorf("drag_helper.go missing required window sync marker %q", must)
		}
	}
	for _, mustNot := range []string{
		`mainWin.SetPosition`,
		`SetMainPosition`,
		`Style(barStyle).DragWindow()`,
	} {
		if strings.Contains(dragSrc, mustNot) {
			t.Errorf("drag_helper.go must not contain forbidden pattern %q", mustNot)
		}
	}

	syncBytes, err := os.ReadFile("window_sync.go")
	if err != nil {
		t.Fatalf("read window_sync.go: %v", err)
	}
	syncSrc := string(syncBytes)
	if strings.Contains(syncSrc, "SetMainPosition") {
		t.Errorf("window_sync.go must not contain SetMainPosition (main window must stay independent)")
	}

	sysBytes, err := os.ReadFile("sys_settings_darwin.go")
	if err != nil {
		t.Fatalf("read sys_settings_darwin.go: %v", err)
	}
	sysSrc := string(sysBytes)
	for _, must := range []string{
		`CGWindowListCopyWindowInfo`,
		`kAXPositionAttribute`,
		`AXUIElementSetAttributeValue`,
		`/System Settings.app/`,
	} {
		if !strings.Contains(sysSrc, must) {
			t.Errorf("sys_settings_darwin.go missing required macOS window sync marker %q", must)
		}
	}

	disclaimBytes, err := os.ReadFile(filepath.Join("internal", "health", "disclaim_darwin.go"))
	if err != nil {
		t.Fatalf("read internal/health/disclaim_darwin.go: %v", err)
	}
	if !strings.Contains(string(disclaimBytes), "responsibility_spawnattrs_setdisclaim") {
		t.Errorf("disclaim_darwin.go must disclaim TCC responsibility when probing gemini-ax-helper")
	}

	instBytes, err := os.ReadFile(filepath.Join("internal", "installer", "installer.go"))
	if err != nil {
		t.Fatalf("read internal/installer/installer.go: %v", err)
	}
	instSrc := string(instBytes)
	if strings.Contains(instSrc, `"open", "-b"`) {
		t.Errorf("installer.go must never launch /Applications/Gemini.app via open -b")
	}
	for _, must := range []string{
		`mcp_config.json`,
		`MCPConfigFilePerm  os.FileMode = 0o600`,
		`InstallPathB`,
		`EnsureSandboxBinary`,
	} {
		if !strings.Contains(instSrc, must) {
			t.Errorf("installer.go missing required mcp_config.json guardrail %q", must)
		}
	}
	for _, forbidden := range []string{
		`HelperAXRunner`,
		`RunPathB`,
		`DefaultPathBSteps`,
		`local-mcp.json`,
		`0o644`,
	} {
		if strings.Contains(instSrc, forbidden) {
			t.Errorf("installer.go must not contain removed AX-install or 0644 token %q", forbidden)
		}
	}
}

// TestInvariant_StatusSemanticsHonest verifies that:
// 1. Step 2 ("确认 Gemini 应用已打开") clearly labels process-running state ("Gemini 已在运行").
// 2. Step 3 ("启用本地免授权工具") uses honest "已写入配置" semantics (never claiming "已验证连接"),
//    never treats Path A (settings.json) alone as enabled, and has no removed AX-install fallback UI.
func TestInvariant_StatusSemanticsHonest(t *testing.T) {
	htmlBytes, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	html := string(htmlBytes)
	for _, must := range []string{
		`Gemini 已在运行`,
		`启用完全访问 MCP 工具`,
		`注入免授权的完全访问的文件读写命令执行工具，绕过 Gemini 关联文件夹权限机制`,
		`已写入配置`,
		`请在 Gemini 对话输入框中输入 @ 查看并使用 @gemini-local-mcp`,
		`部分完成 · 待写入应用配置`,
	} {
		if !strings.Contains(html, must) {
			t.Errorf("frontend/index.html missing honest status semantic marker %q", must)
		}
	}
	for _, forbidden := range []string{
		`step-running-only`,
		`已验证连接`,
		`CompleteLocalMCPManual`,
		`renderPartialMcpGuide`,
		`id="pane-overview"`,
		`data-pane="overview"`,
		`btnSetupApplyOrca.disabled = !!orca.running`,
		`仅在受控开发环境中使用并做好重要数据备份`,
		`请在 Gemini 应用的「关联的应用」中查看`,
	} {
		if strings.Contains(html, forbidden) {
			t.Errorf("frontend/index.html must not contain forbidden token %q", forbidden)
		}
	}
	for _, mustChat := range []string{
		`id="pane-chat"`,
		`data-pane="chat"`,
		`聊天测试`,
		`chatNewSession`,
		`chatHandlePaste`,
		`配置过旧`,
	} {
		if !strings.Contains(html, mustChat) {
			t.Errorf("frontend/index.html missing required chat/orca marker %q", mustChat)
		}
	}

	healthBytes, err := os.ReadFile(filepath.Join("internal", "health", "health.go"))
	if err != nil {
		t.Fatalf("read internal/health/health.go: %v", err)
	}
	healthSrc := string(healthBytes)
	if strings.Contains(healthSrc, "== cfgstore.DefaultPreferredToolName || cliReg") {
		t.Errorf("health.go must not treat Path A cliReg alone as LocalMCP.Enabled")
	}
	if !strings.Contains(healthSrc, "IsRegisteredInMCPConfig") {
		t.Errorf("health.go must verify ~/.gemini/config/mcp_config.json via IsRegisteredInMCPConfig")
	}

	svcBytes, err := os.ReadFile("service.go")
	if err != nil {
		t.Fatalf("read service.go: %v", err)
	}
	svcSrc := string(svcBytes)
	for _, forbidden := range []string{
		`if pathARes.OK || pathBRes.OK`,
		`HelperAXRunner`,
		`RunPathB`,
		`CompleteLocalMCPManual`,
	} {
		if strings.Contains(svcSrc, forbidden) {
			t.Errorf("service.go must not contain removed AX-install token %q", forbidden)
		}
	}
}

// TestInvariant_AccessibilityChainCheck guards against regressing Step 1 health checks
// back to a point check that invokes gemini-ax-helper directly instead of verifying
// the full runtime spawn chain (Config UI --disclaim--> gemini-desktop-acp check --> gemini-ax-helper).
func TestInvariant_AccessibilityChainCheck(t *testing.T) {
	healthBytes, err := os.ReadFile(filepath.Join("internal", "health", "health.go"))
	if err != nil {
		t.Fatalf("read internal/health/health.go: %v", err)
	}
	healthSrc := string(healthBytes)
	if strings.Contains(healthSrc, "CheckAccessibilityOnly") {
		t.Errorf("health.go must not regress to point-check CheckAccessibilityOnly")
	}
	if !strings.Contains(healthSrc, "CheckAccessibilityChain") {
		t.Errorf("health.go must implement end-to-end CheckAccessibilityChain")
	}
	if !strings.Contains(healthSrc, `GEMINI_DESKTOP_AX_HELPER=`) {
		t.Errorf("health.go must pass GEMINI_DESKTOP_AX_HELPER when running chain check")
	}

	htmlBytes, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	html := string(htmlBytes)
	if !strings.Contains(html, "window-focused") || !strings.Contains(html, "runRecheck()") {
		t.Errorf("frontend/index.html must re-run chain health check on window-focused")
	}
}

// TestInvariant_BilingualI18nAndDisposableNote enforces accurate disposable-app wording
// (replacing "关闭即退出 · 不驻留") and presence of bilingual zh/en i18n with system-language detection.
func TestInvariant_BilingualI18nAndDisposableNote(t *testing.T) {
	raw, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatalf("read frontend/index.html: %v", err)
	}
	s := string(raw)
	if strings.Contains(s, "关闭即退出") {
		t.Errorf("frontend/index.html must not contain misleading copy \"关闭即退出\"")
	}
	for _, mustHave := range []string{
		"Gemini ACP",
		"sb-brand-blue",
		"配完可完全退出",
		"Safe to quit after setup",
		`id="btnLangToggle"`,
		"const I18N = {",
		"navigator.language",
		"initLocale()",
		"toggleLocale()",
		"chipGranted:",
		"chipGeminiRunning:",
		"chipMcpWritten:",
		"chipOrcaConnected:",
		"renderReport(state.report)",
		"SetWindowTitle",
	} {
		if !strings.Contains(s, mustHave) {
			t.Errorf("frontend/index.html missing required i18n/copy marker %q", mustHave)
		}
	}
}

// TestInvariant_PaneVisibleWithoutOpacityZeroAnimation prevents WKWebView background
// compositing regressions (E2E R13 O-1) where an opacity:0 keyframe animation on .pane.active
// can freeze the Preferences pane at blank pixels while DOM/AX remains populated.
func TestInvariant_PaneVisibleWithoutOpacityZeroAnimation(t *testing.T) {
	s := indexHTML
	if strings.Contains(s, "@keyframes paneFade") {
		t.Errorf("frontend/index.html must not use @keyframes paneFade (opacity:0 start can freeze blank in background WKWebView)")
	}
	if !strings.Contains(s, ".pane.active { display: block; opacity: 1; }") {
		t.Errorf("frontend/index.html must render .pane.active synchronously at opacity: 1")
	}
	if strings.Contains(s, `id="advCard" style="display:none;"`) {
		t.Errorf("Advanced Options card (#advCard) must remain permanently expanded without display:none")
	}
}

// TestInvariant_StartupNoWhiteFlashAndOverlayStability guards against regressions of:
// 1. Startup white screen (window must start Hidden with matching light-dark BackgroundColor and reveal on OnReadyToShow,
//    and frontend must use zero-subprocess GetBootstrapState + async health check).
// 2. Takeover overlay banner flicker (syncVeilWindow/syncBarWindow must be serialized with syncMu and gated by computeOverlaySyncOp).
func TestInvariant_StartupNoWhiteFlashAndOverlayStability(t *testing.T) {
	mainBytes, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	mainSrc := string(mainBytes)
	for _, must := range []string{
		`BackgroundColor: "light-dark(#f5f5f7, #1c1c1e)"`,
		`Hidden:          true`,
		`OnReadyToShow`,
		`newLockFreeRevealOnce`,
	} {
		if !strings.Contains(mainSrc, must) {
			t.Errorf("main.go missing startup white-screen/deadlock prevention guard %q", must)
		}
	}
	if strings.Contains(mainSrc, `var showOnce sync.Once`) {
		t.Errorf("main.go must NOT wrap win.Show() in sync.Once across OnReadyToShow and time.AfterFunc (causes AB-BA main-thread deadlock)")
	}

	if !strings.Contains(indexHTML, `callGo('GetBootstrapState')`) {
		t.Errorf("frontend/index.html must use fast GetBootstrapState on startup")
	}
	if !strings.Contains(indexHTML, `let lastFocusRecheckAt = Date.now();`) {
		t.Errorf("frontend/index.html must suppress duplicate window-focused CheckAll on startup")
	}

	overlayBytes, err := os.ReadFile("takeover_overlay.go")
	if err != nil {
		t.Fatalf("read takeover_overlay.go: %v", err)
	}
	overlaySrc := string(overlayBytes)
	for _, must := range []string{
		`syncMu`,
		`computeOverlaySyncOp`,
		`overlayOpMoveOnly`,
		`overlayHideMissThreshold`,
	} {
		if !strings.Contains(overlaySrc, must) {
			t.Errorf("takeover_overlay.go missing anti-flicker state machine guard %q", must)
		}
	}
}

// TestInvariant_ManualUpdateFeedbackAndStep2Guide guards:
// 1. Manual update check feedback is isolated inside #aboutVersionRow (never mixed into #aboutAutoUpdateRow).
// 2. Quick Setup Step 2 detects uninstalled Gemini.app, offers the official Google Gemini macOS download URL,
//    and triggers model list refresh via existing refreshModels(true) once Gemini is launched/running.
func TestInvariant_ManualUpdateFeedbackAndStep2Guide(t *testing.T) {
	s := indexHTML

	// 1. Manual update feedback placement & semantics
	verIdx := strings.Index(s, `id="aboutVersionRow"`)
	autoIdx := strings.Index(s, `id="aboutAutoUpdateRow"`)
	fbIdx := strings.Index(s, `id="manualUpdateFeedback"`)
	if verIdx < 0 || autoIdx < 0 || fbIdx < 0 || !(verIdx < fbIdx && fbIdx < autoIdx) {
		t.Errorf("manual update feedback (#manualUpdateFeedback) must be placed inside #aboutVersionRow before #aboutAutoUpdateRow")
	}
	if strings.Contains(s, `id="updateCheckStatus"`) {
		t.Errorf("legacy #updateCheckStatus inside auto-check row must not exist")
	}
	for _, must := range []string{
		`renderManualUpdateFeedback`,
		`updateUpToDatePrefix`,
		`updateAvailablePrefix`,
		`updateCheckedAtPrefix`,
	} {
		if !strings.Contains(s, must) {
			t.Errorf("frontend/index.html missing manual update feedback marker %q", must)
		}
	}

	// 2. Step 2 not-installed guide + official URL + post-launch & unified refresh
	for _, must := range []string{
		`const GEMINI_DOWNLOAD_URL = 'https://gemini.google.com/app/download';`,
		`id="btnDownloadGemini"`,
		`id="btnRefreshStep2"`,
		`async function refreshStep2()`,
		`function openGeminiDownload()`,
		`rep.gemini_installed === false`,
		`chipNotInstalled`,
		`step2SubNotInstalled`,
		`btnDownloadGemini`,
		`pendingModelRefreshAfterLaunch`,
		`refreshModels(true, { silent: true })`,
		`white-space: normal;`,
	} {
		if !strings.Contains(s, must) {
			t.Errorf("frontend/index.html missing Step 2 guide / model refresh marker %q", must)
		}
	}
	if strings.Contains(s, `仅检测进程运行状态`) {
		t.Errorf("frontend/index.html must not contain verbose truncated Step 2 copy")
	}

	// 2b. Native MyGo UI update dialog (zero WebView)
	dialogBytes, err := os.ReadFile("update_dialog.go")
	if err != nil {
		t.Fatalf("read update_dialog.go: %v", err)
	}
	dialogSrc := string(dialogBytes)
	for _, must := range []string{
		`ui.View(`,
		`ui.ScrollView()`,
		`ui.PrimaryButton(`,
		`buildUpdateDialogCopy`,
		`formatReleaseNotesBlock`,
		`handleCancelDownload`,
		`downloadingSig`,
		`cancelLabelSig`,
		`Parent: parentWin`,
		`w.Invalidate()`,
	} {
		if !strings.Contains(dialogSrc, must) {
			t.Errorf("update_dialog.go missing native MyGo UI marker %q", must)
		}
	}
	clientBytes, err := os.ReadFile(filepath.Join("internal", "updater", "client.go"))
	if err != nil {
		t.Fatalf("read internal/updater/client.go: %v", err)
	}
	clientSrc := string(clientBytes)
	for _, must := range []string{
		`DefaultDownloadRaceWindow`,
		`runRaceBatch`,
		`os.CreateTemp(`,
	} {
		if !strings.Contains(clientSrc, must) {
			t.Errorf("internal/updater/client.go missing concurrent racing download marker %q", must)
		}
	}
	if !strings.Contains(s, `if (typeof renderUpdateBanner === 'function') renderUpdateBanner();`) {
		t.Errorf("frontend/index.html applyLocale must re-render update banner on live locale switch")
	}
	if strings.Contains(dialogSrc, `LoadHTML`) {
		t.Errorf("update_dialog.go must render with native MyGo UI, not WebView LoadHTML")
	}

	// 3. i18n t() empty-string & missing-key guardrail (prevents literal key / cross-locale leakage)
	if strings.Contains(s, `return dict[key] || I18N.zh[key] || key;`) {
		t.Errorf("t() must not use || fallback chain that breaks empty-string i18n values or leaks literal keys")
	}
	for _, must := range []string{
		`function t(key, fallback)`,
		`Object.prototype.hasOwnProperty.call(dict, key)`,
		`return typeof fallback === 'string' ? fallback : '';`,
	} {
		if !strings.Contains(s, must) {
			t.Errorf("frontend/index.html missing safe i18n t() guardrail %q", must)
		}
	}

	// 4. Concise AX diagnosis copy (no verbose internal TCC/chain jargon)
	healthBytes, err := os.ReadFile(filepath.Join("internal", "health", "health.go"))
	if err != nil {
		t.Fatalf("read internal/health/health.go: %v", err)
	}
	if strings.Contains(string(healthBytes), "运行时权限链未生效（辅助功能未授权或责任进程未继承）") {
		t.Errorf("health.go must use concise actionable AX diagnosis copy without internal jargon")
	}

	// 5. Latest-authoritative updater policy (no SemVer gate blocking rollback)
	updaterBytes, err := os.ReadFile(filepath.Join("internal", "updater", "updater.go"))
	if err != nil {
		t.Fatalf("read internal/updater/updater.go: %v", err)
	}
	if strings.Contains(string(updaterBytes), "CompareSemVer(") {
		t.Errorf("updater.go must follow latest-authoritative equality check rather than CompareSemVer gate")
	}
}
