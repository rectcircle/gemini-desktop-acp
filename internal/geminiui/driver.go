package geminiui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gemini-desktop-acp/internal/ax"
)

const (
	GeminiBundleID = "com.google.GeminiMacOS"
)

var (
	pruneHeavyContainers = []string{"AXScrollArea", "AXOutline", "AXTable", "AXWebArea"}
	pruneChatContent     = []string{"AXOutline", "AXTable", "AXWebArea", "AXRow"}
	popoverRoles         = []string{"AXPopover", "AXMenu", "AXSheet"}
	buttonLikeRoles      = []string{"AXButton", "AXPopUpButton", "AXMenuButton"}
	menuItemRoles        = []string{"AXMenuItem", "AXButton", "AXRadioButton"}
)

// Driver implements ax.Driver by driving macOS Gemini.app through the generic
// app-agnostic ax.Transport executor. All Gemini-specific selectors, workflows,
// and fallback heuristics live here in Go so iterating on UI logic never requires
// recompiling Swift or re-granting macOS Accessibility permissions.
type Driver struct {
	ax      ax.Transport
	now     func() time.Time
	sleepFn func(time.Duration)
}

// NewDriver creates a Gemini.app UI driver backed by a generic ax.Transport.
func NewDriver(transport ax.Transport) *Driver {
	return &Driver{
		ax:      transport,
		now:     time.Now,
		sleepFn: time.Sleep,
	}
}

// BinPath returns the underlying generic AX helper binary path.
func (d *Driver) BinPath() string {
	return d.ax.BinPath()
}

func (d *Driver) sleep(dur time.Duration) {
	if d.sleepFn != nil {
		d.sleepFn(dur)
		return
	}
	time.Sleep(dur)
}

func (d *Driver) waitUntil(ctx context.Context, timeout, interval time.Duration, cond func() bool) bool {
	deadline := d.now().Add(timeout)
	for d.now().Before(deadline) {
		if ctx.Err() != nil {
			return false
		}
		if cond() {
			return true
		}
		d.sleep(interval)
	}
	return cond()
}

func (d *Driver) clearRefs(ctx context.Context) {
	// Best-effort ref cleanup; use a short detached timeout in case ctx was cancelled.
	cctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_ = d.ax.ClearRefs(cctx)
}

func resolveLaunchAppPath() string {
	if env := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_LAUNCH_APP")); env != "" {
		return env
	}
	for _, c := range []string{"/Applications/Gemini-Proxy.app", "/Applications/Gemini.app"} {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "/Applications/Gemini.app"
}

func bundleMatchHint() string {
	if v, ok := os.LookupEnv("GEMINI_DESKTOP_BUNDLE_MATCH"); ok {
		return v
	}
	return "/Veneer/"
}

func (d *Driver) findGeminiApp(ctx context.Context) (*ax.AppInfo, error) {
	apps, err := d.ax.FindApps(ctx, GeminiBundleID, bundleMatchHint())
	if err != nil {
		return nil, err
	}
	if len(apps) == 0 {
		return nil, nil
	}
	return &apps[0], nil
}

func (d *Driver) getMainWindow(ctx context.Context, appRef string) (*ax.NodeInfo, error) {
	wins, err := d.ax.Windows(ctx, appRef)
	if err != nil {
		return nil, err
	}
	if len(wins) == 0 {
		return nil, nil
	}
	for i := range wins {
		if wins[i].ID != "open-panel" {
			return &wins[i], nil
		}
	}
	return &wins[0], nil
}

func (d *Driver) ensureGeminiRunning(ctx context.Context, timeout time.Duration) (*ax.AppInfo, *ax.NodeInfo, error) {
	trusted, err := d.ax.Check(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !trusted {
		return nil, nil, fmt.Errorf("macOS Accessibility permission not granted to %s", d.ax.BinPath())
	}

	if app, err := d.findGeminiApp(ctx); err == nil && app != nil {
		if mw, werr := d.getMainWindow(ctx, app.Ref); werr == nil && mw != nil {
			return app, mw, nil
		}
	}

	launchPath := resolveLaunchAppPath()
	_ = d.ax.Launch(ctx, launchPath, true)

	var foundApp *ax.AppInfo
	var foundMW *ax.NodeInfo
	d.waitUntil(ctx, timeout, 200*time.Millisecond, func() bool {
		app, err := d.findGeminiApp(ctx)
		if err != nil || app == nil {
			return false
		}
		mw, werr := d.getMainWindow(ctx, app.Ref)
		if werr != nil || mw == nil {
			return false
		}
		foundApp = app
		foundMW = mw
		return true
	})
	if foundApp == nil || foundMW == nil {
		return nil, nil, fmt.Errorf("Gemini.app main window not found after launching %s", launchPath)
	}
	return foundApp, foundMW, nil
}

// Check verifies Accessibility trust and inspects whether Gemini.app is running.
func (d *Driver) Check(ctx context.Context) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	trusted, err := d.ax.Check(ctx)
	if err != nil {
		return &ax.Result{OK: false, Code: 10, Error: err.Error()}, err
	}
	app, err := d.findGeminiApp(ctx)
	if err != nil {
		return &ax.Result{OK: false, Code: 11, Error: err.Error(), AccessibilityOK: trusted}, err
	}
	if app == nil {
		res := &ax.Result{
			OK:              false,
			Code:            11,
			Error:           "Gemini.app (com.google.GeminiMacOS) is not running",
			AccessibilityOK: trusted,
			GeminiRunning:   false,
		}
		return res, fmt.Errorf("%s", res.Error)
	}

	res := &ax.Result{
		OK:              trusted,
		Code:            0,
		AccessibilityOK: trusted,
		GeminiRunning:   true,
		GeminiPID:       app.PID,
	}
	if !trusted {
		res.Code = 10
		res.Error = "macOS Accessibility permission not granted to gemini-ax-helper"
		return res, fmt.Errorf("%s", res.Error)
	}

	if mw, werr := d.getMainWindow(ctx, app.Ref); werr == nil && mw != nil {
		if nodes, _ := d.ax.Query(ctx, ax.QueryOpts{
			RootRef:    mw.Ref,
			MaxDepth:   15,
			Limit:      1,
			PruneRoles: pruneChatContent,
			Match:      ax.QueryMatch{IDExact: "chat-input-mode-assign"},
		}); len(nodes) > 0 {
			res.HasTaskModeButton = true
		}
		if sel := d.findModelSelector(ctx, mw.Ref); sel != nil {
			res.Model = sel.Desc
		}
	}
	return res, nil
}

// MARK: - Sidebar & Conversations

func normalizeConvID(raw string) string {
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "sidebar.conversation.") {
		return raw
	}
	return "sidebar.conversation." + raw
}

func (d *Driver) listSidebarConversations(ctx context.Context, mwRef string) []ax.NodeInfo {
	// Scope search to the sidebar pane (parent of sidebar_toggle) so we never traverse
	// the potentially huge 100+ turn chat history AXScrollArea in the right split pane.
	rootRef := mwRef
	if toggles, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:    mwRef,
		MaxDepth:   10,
		Limit:      1,
		PruneRoles: pruneHeavyContainers,
		Match:      ax.QueryMatch{IDExact: "sidebar_toggle"},
	}); len(toggles) > 0 {
		if parent, err := d.ax.Parent(ctx, toggles[0].Ref); err == nil && parent != nil {
			rootRef = parent.Ref
		}
	}
	nodes, err := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:  rootRef,
		MaxDepth: 14,
		Match:    ax.QueryMatch{IDPrefix: "sidebar.conversation."},
	})
	if err != nil {
		return nil
	}
	return nodes
}

func (d *Driver) ensureSidebarOpen(ctx context.Context, mwRef string) {
	if len(d.listSidebarConversations(ctx, mwRef)) > 0 {
		return
	}
	toggles, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:    mwRef,
		MaxDepth:   10,
		Limit:      1,
		PruneRoles: pruneHeavyContainers,
		Match:      ax.QueryMatch{IDExact: "sidebar_toggle"},
	})
	if len(toggles) > 0 {
		_, _ = d.ax.Action(ctx, toggles[0].Ref, "AXPress")
		d.waitUntil(ctx, 1500*time.Millisecond, 100*time.Millisecond, func() bool {
			return len(d.listSidebarConversations(ctx, mwRef)) > 0
		})
	}
}

func (d *Driver) sidebarSelectionState(ctx context.Context, mwRef, target string) (found bool, targetSelected bool, anySelected bool, row *ax.NodeInfo) {
	rows := d.listSidebarConversations(ctx, mwRef)
	for i := range rows {
		if rows[i].Selected {
			anySelected = true
		}
		if rows[i].ID == target {
			found = true
			targetSelected = rows[i].Selected
			cp := rows[i]
			row = &cp
		}
	}
	return found, targetSelected, anySelected, row
}

func (d *Driver) selectConversation(ctx context.Context, mwRef string, convID string) bool {
	_, selected := d.selectConversationStatus(ctx, mwRef, convID)
	return selected
}

func (d *Driver) selectConversationStatus(ctx context.Context, mwRef string, convID string) (found bool, selected bool) {
	if convID == "" {
		return true, true
	}
	target := normalizeConvID(convID)
	d.ensureSidebarOpen(ctx, mwRef)

	found, targetSelected, anySelectedBefore, row := d.sidebarSelectionState(ctx, mwRef, target)
	if !found || row == nil {
		return false, false
	}
	if targetSelected {
		return true, true
	}

	waitSelected := func(timeout time.Duration) bool {
		return d.waitUntil(ctx, timeout, 80*time.Millisecond, func() bool {
			_, sel, _, _ := d.sidebarSelectionState(ctx, mwRef, target)
			return sel
		})
	}
	tryAction := func(ref, action string) bool {
		act, err := d.ax.Action(ctx, ref, action)
		return err == nil && act.Success
	}
	trySelectAttr := func(ref string) bool {
		act, err := d.ax.SetBoolAttr(ctx, ref, "AXSelected", true)
		return err == nil && act.Success
	}
	collectAncestors := func(ref string) []*ax.NodeInfo {
		var out []*ax.NodeInfo
		cur := ref
		for depth := 0; depth < 3; depth++ {
			p, err := d.ax.Parent(ctx, cur)
			if err != nil || p == nil {
				break
			}
			if p.Role == "AXOutline" || p.Role == "AXScrollArea" || p.Role == "AXWindow" {
				break
			}
			out = append(out, p)
			cur = p.Ref
		}
		return out
	}

	// Strategy 1: AXPress on the conversation node itself.
	succeeded := tryAction(row.Ref, "AXPress")
	if waitSelected(800 * time.Millisecond) {
		d.sleep(150 * time.Millisecond)
		return true, true
	}

	// Strategy 2: Scroll the row into view (off-screen/virtualized NSOutlineView rows
	// silently ignore AXPress until AXScrollToVisible brings them into the viewport),
	// then re-query a fresh ref and press again.
	_ = tryAction(row.Ref, "AXScrollToVisible")
	ancestors := collectAncestors(row.Ref)
	for _, anc := range ancestors {
		_ = tryAction(anc.Ref, "AXScrollToVisible")
	}
	d.sleep(150 * time.Millisecond)

	if f, sel, _, fresh := d.sidebarSelectionState(ctx, mwRef, target); f {
		if sel {
			d.sleep(150 * time.Millisecond)
			return true, true
		}
		if fresh != nil {
			row = fresh
			ancestors = collectAncestors(row.Ref)
		}
	}
	if tryAction(row.Ref, "AXPress") {
		succeeded = true
		if waitSelected(800 * time.Millisecond) {
			d.sleep(150 * time.Millisecond)
			return true, true
		}
	}

	// Strategy 3: Walk up enclosing AXCell -> AXRow (in Gemini.app the sidebar hierarchy is
	// AXOutline -> AXRow(AXOutlineRow) -> AXCell -> AXButton). Setting AXSelected=true on
	// the grandparent AXRow is the native NSOutlineView selection path.
	for i := len(ancestors) - 1; i >= 0; i-- {
		anc := ancestors[i]
		if anc.Role == "AXRow" || anc.Role == "AXCell" || anc.Role == "AXGroup" {
			if trySelectAttr(anc.Ref) {
				succeeded = true
				if waitSelected(600 * time.Millisecond) {
					d.sleep(150 * time.Millisecond)
					return true, true
				}
			}
			if tryAction(anc.Ref, "AXPress") {
				succeeded = true
				if waitSelected(600 * time.Millisecond) {
					d.sleep(150 * time.Millisecond)
					return true, true
				}
			}
		}
	}

	// Strategy 4: Set AXSelected=true and AXConfirm on the conversation node itself.
	if trySelectAttr(row.Ref) {
		succeeded = true
		if waitSelected(600 * time.Millisecond) {
			d.sleep(150 * time.Millisecond)
			return true, true
		}
	}
	if tryAction(row.Ref, "AXConfirm") {
		succeeded = true
		if waitSelected(600 * time.Millisecond) {
			d.sleep(150 * time.Millisecond)
			return true, true
		}
	}

	// Strategy 5: Try AXPress on a direct child AXButton / AXStaticText / AXGroup.
	if kids, err := d.ax.Children(ctx, row.Ref, []string{"AXButton", "AXStaticText", "AXGroup"}, false); err == nil {
		for _, k := range kids {
			if tryAction(k.Ref, "AXPress") {
				succeeded = true
				if waitSelected(600 * time.Millisecond) {
					d.sleep(150 * time.Millisecond)
					return true, true
				}
				break
			}
		}
	}

	// Safety gate: if Gemini.app exposes AXSelected on sidebar rows, never return true
	// unless the target actually became selected — preventing prompts from leaking into
	// whichever unrelated conversation happens to be open.
	_, targetSelectedAfter, anySelectedAfter, _ := d.sidebarSelectionState(ctx, mwRef, target)
	if targetSelectedAfter {
		d.sleep(150 * time.Millisecond)
		return true, true
	}
	if anySelectedBefore || anySelectedAfter {
		return true, false
	}
	if succeeded {
		d.sleep(250 * time.Millisecond)
		return true, true
	}
	return true, false
}

func isSidebarRowBusy(desc string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(desc))
	// Only match Gemini.app's trailing status suffix, never words inside the conversation title.
	suffixes := []string{
		"，进行中", ", 进行中",
		"，正在生成", ", 正在生成",
		"，需要输入", ", 需要输入",
		"，需要输入内容", ", 需要输入内容",
		"，等待输入", ", 等待输入",
		"，正在等待输入", ", 正在等待输入",
		", in progress", "，in progress",
		", working", "，working",
		", needs input", "，needs input",
		", waiting for input", "，waiting for input",
		", requires input", "，requires input",
	}
	for _, s := range suffixes {
		if strings.HasSuffix(trimmed, s) {
			return true
		}
	}
	return false
}

func (d *Driver) ListConvs(ctx context.Context) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	app, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	d.ensureSidebarOpen(ctx, mw.Ref)
	rows := d.listSidebarConversations(ctx, mw.Ref)
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return &ax.Result{
		OK:            true,
		Code:          0,
		GeminiRunning: true,
		GeminiPID:     app.PID,
		Conversations: ids,
	}, nil
}

// MARK: - Button Matchers & Toolbar Helpers

func (d *Driver) findModelSelector(ctx context.Context, mwRef string) *ax.NodeInfo {
	nodes, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:    mwRef,
		MaxDepth:   16,
		Limit:      1,
		PruneRoles: pruneChatContent,
		Match:      ax.QueryMatch{IDExact: "tab_stop_model_selector"},
	})
	if len(nodes) == 0 {
		return nil
	}
	return &nodes[0]
}

func (d *Driver) composerToolbarParent(ctx context.Context, mwRef string) *ax.NodeInfo {
	sel := d.findModelSelector(ctx, mwRef)
	if sel == nil {
		return nil
	}
	parent, err := d.ax.Parent(ctx, sel.Ref)
	if err != nil {
		return nil
	}
	return parent
}

func isNewChatNode(n ax.NodeInfo) bool {
	if n.Role != "AXButton" {
		return false
	}
	id := strings.ToLower(n.ID)
	desc := strings.ToLower(strings.TrimSpace(n.Desc))
	title := strings.ToLower(strings.TrimSpace(n.Title))
	return strings.Contains(id, "new_chat") || strings.Contains(id, "newchat") ||
		desc == "发起新对话" || desc == "新建对话" || desc == "new chat" ||
		title == "发起新对话" || title == "新建对话" || title == "new chat"
}

func isCopyNode(n ax.NodeInfo) bool {
	if n.ID == "copy-button" {
		return true
	}
	if n.Role != "AXButton" {
		return false
	}
	return n.Desc == "复制回答" || strings.EqualFold(n.Desc, "copy response")
}

func isStopNode(n ax.NodeInfo) bool {
	if n.ID == "stop_button" {
		return true
	}
	if n.Role != "AXButton" {
		return false
	}
	low := strings.ToLower(n.Desc)
	return n.Desc == "停止回答" || low == "stop responding" || low == "stop generating"
}

func isAllowNode(n ax.NodeInfo) bool {
	if n.Role != "AXButton" || !n.Enabled {
		return false
	}
	if n.ID == "tab_stop_继续" || n.ID == "tab_stop_Continue" {
		return true
	}
	combined := strings.ToLower(n.ID + " " + n.Title + " " + n.Desc)
	return strings.Contains(combined, "允许") || strings.Contains(combined, "allow")
}

func isFolderPickerNode(n ax.NodeInfo) bool {
	if n.Role != "AXButton" && n.Role != "AXPopUpButton" && n.Role != "AXMenuButton" {
		return false
	}
	if !n.Enabled {
		return false
	}
	id := strings.ToLower(n.ID)
	switch id {
	case "tab_stop_model_selector", "send_button", "stop_button", "mic_button", "expand_button":
		return false
	}
	combined := strings.ToLower(strings.TrimSpace(id + " " + n.Title + " " + n.Desc + " " + n.Help))
	return strings.Contains(combined, "文件夹") || strings.Contains(combined, "folder")
}

func (d *Driver) popoverCandidateRoots(ctx context.Context, appRef, mwRef, triggerRef string) []string {
	var roots []string
	seen := map[string]bool{}
	add := func(ref string) {
		if ref != "" && !seen[ref] {
			seen[ref] = true
			roots = append(roots, ref)
		}
	}

	// 1. Any separate popover/panel/menu windows owned by Gemini.app (skip the primary main window).
	if wins, err := d.ax.Windows(ctx, appRef); err == nil {
		skippedPrimary := false
		for _, w := range wins {
			if w.ID == "open-panel" {
				continue
			}
			if !skippedPrimary {
				skippedPrimary = true
				continue
			}
			add(w.Ref)
		}
	}

	// 2. Direct AXPopover/AXMenu/AXSheet children of the composer toolbar parent.
	if toolbar := d.composerToolbarParent(ctx, mwRef); toolbar != nil {
		if kids, err := d.ax.Children(ctx, toolbar.Ref, popoverRoles, false); err == nil {
			for _, k := range kids {
				add(k.Ref)
			}
		}
	}

	// 3. Any AXPopover/AXMenu/AXSheet inside main window (pruned: skips chat rows & sidebar outline).
	if pops, err := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:     mwRef,
		MaxDepth:    14,
		PruneRoles:  pruneChatContent,
		StopOnMatch: true,
		Match:       ax.QueryMatch{Roles: popoverRoles},
	}); err == nil {
		for _, p := range pops {
			add(p.Ref)
		}
	}

	// 4. Direct popover/menu children of the trigger button itself.
	if triggerRef != "" {
		if kids, err := d.ax.Children(ctx, triggerRef, []string{"AXPopover", "AXMenu"}, false); err == nil {
			for _, k := range kids {
				add(k.Ref)
			}
		}
	}
	return roots
}

// MARK: - Models (Read, List, Switch with Upward Fallback)

func modelKeywords(raw string) []string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "gemini-auto" || s == "auto" {
		return nil
	}
	for _, prefix := range []string{"gemini-4-", "gemini-3-", "gemini-2.5-", "gemini-"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimPrefix(s, prefix)
			break
		}
	}
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == '_' || r == ' '
	})
	var out []string
	for _, p := range parts {
		if p != "" && p != "desktop" {
			out = append(out, p)
		}
	}
	return out
}

type elementAlias struct {
	en string
	zh string
}

// elementModelAliases maps periodic-table codenames used by macOS Gemini.app
// (in either English or localized Chinese) to canonical model IDs.
var elementModelAliases = []elementAlias{
	{en: "helium", zh: "氦"},
	{en: "hydrogen", zh: "氢"},
	{en: "neon", zh: "氖"},
	{en: "carbon", zh: "碳"},
	{en: "argon", zh: "氩"},
	{en: "lithium", zh: "锂"},
	{en: "beryllium", zh: "铍"},
	{en: "boron", zh: "硼"},
	{en: "nitrogen", zh: "氮"},
	{en: "oxygen", zh: "氧"},
	{en: "fluorine", zh: "氟"},
	{en: "silicon", zh: "硅"},
	{en: "krypton", zh: "氪"},
	{en: "xenon", zh: "氙"},
}

func textMatchesKeywords(text string, keywords []string) bool {
	if len(keywords) == 0 {
		return false
	}
	low := strings.ToLower(text)
	for _, kw := range keywords {
		if strings.Contains(low, kw) {
			continue
		}
		matchedAlias := false
		for _, el := range elementModelAliases {
			if (kw == el.en && strings.Contains(low, el.zh)) || (kw == el.zh && strings.Contains(low, el.en)) {
				matchedAlias = true
				break
			}
		}
		if !matchedAlias {
			return false
		}
	}
	return true
}

func normalizeModelID(label string) string {
	low := strings.ToLower(label)
	for _, el := range elementModelAliases {
		if strings.Contains(low, el.en) || strings.Contains(low, el.zh) {
			return "gemini-4-" + el.en
		}
	}
	switch {
	case strings.Contains(low, "thinking"):
		return "gemini-thinking"
	case strings.Contains(low, "pro"):
		return "gemini-pro"
	case strings.Contains(low, "flash"):
		return "gemini-flash"
	}
	var b strings.Builder
	for _, ch := range low {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			b.WriteRune(ch)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "gemini-custom"
	}
	return "gemini-" + slug
}

func looksLikeModelLabel(label string) bool {
	low := strings.ToLower(label)
	for _, el := range elementModelAliases {
		if strings.Contains(low, el.en) || strings.Contains(low, el.zh) {
			return true
		}
	}
	for _, kw := range []string{"pro", "flash", "thinking", "gemini", "日常帮助", "更深入的分析", "代码和复杂工作"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func isLockedModelLabel(label string) bool {
	low := strings.ToLower(label)
	for _, m := range []string{
		"已锁定", "锁定", "未解锁", "锁", "已停用", "不可用", "升级", "订阅",
		"locked", "lock", "padlock", "disabled", "unavailable", "upgrade", "subscribe",
	} {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

type popoverModelEntry struct {
	ref   string
	label string
	id    string
}

func (d *Driver) collectPopoverModelButtons(ctx context.Context, appRef, mwRef, selRef string) []popoverModelEntry {
	roots := d.popoverCandidateRoots(ctx, appRef, mwRef, selRef)
	var collected []ax.NodeInfo
	for _, r := range roots {
		nodes, _ := d.ax.Query(ctx, ax.QueryOpts{
			RootRef:            r,
			MaxDepth:           10,
			IncludeStaticTexts: true,
			Match:              ax.QueryMatch{Roles: menuItemRoles},
		})
		collected = append(collected, nodes...)
	}
	var items []popoverModelEntry
	seen := map[string]bool{}
	for _, n := range collected {
		if n.ID == "tab_stop_model_selector" {
			continue
		}
		parts := nonEmptyTrimmed(n.Title, n.Desc, n.Value, strings.Join(n.StaticTexts, " "))
		label := strings.Join(parts, " ")
		if len(label) < 2 || len(label) > 200 || !looksLikeModelLabel(label) {
			continue
		}
		id := normalizeModelID(label)
		if !seen[id] {
			seen[id] = true
			items = append(items, popoverModelEntry{ref: n.Ref, label: label, id: id})
		}
	}
	return items
}

func (d *Driver) openPopoverAndCollectModels(ctx context.Context, appRef, mwRef, selRef string) []popoverModelEntry {
	res, err := d.ax.Action(ctx, selRef, "AXPress")
	if err != nil || !res.Success {
		return nil
	}
	d.sleep(150 * time.Millisecond)
	var items []popoverModelEntry
	d.waitUntil(ctx, 1500*time.Millisecond, 80*time.Millisecond, func() bool {
		items = d.collectPopoverModelButtons(ctx, appRef, mwRef, selRef)
		return len(items) > 0
	})
	return items
}

func (d *Driver) ReadModel(ctx context.Context) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	_, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	model := ""
	if sel := d.findModelSelector(ctx, mw.Ref); sel != nil {
		model = sel.Desc
	}
	return &ax.Result{OK: true, Code: 0, Model: model}, nil
}

func (d *Driver) ListModels(ctx context.Context) (*ax.Result, error) {
	return d.ListModelsWithDebug(ctx, false)
}

func (d *Driver) ListModelsWithDebug(ctx context.Context, debug bool) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	app, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	sel := d.findModelSelector(ctx, mw.Ref)
	if sel == nil {
		return &ax.Result{OK: true, Code: 0, Detail: "selector not found"}, nil
	}
	if act, aerr := d.ax.Action(ctx, sel.Ref, "AXPress"); aerr != nil || !act.Success {
		return &ax.Result{OK: true, Code: 0, Model: sel.Desc, Detail: "axPress selector failed"}, nil
	}
	d.sleep(150 * time.Millisecond)

	var found []ax.ModelItem
	seen := map[string]bool{}
	var debugLines []string

	d.waitUntil(ctx, 1800*time.Millisecond, 100*time.Millisecond, func() bool {
		roots := d.popoverCandidateRoots(ctx, app.Ref, mw.Ref, sel.Ref)
		var collected []ax.NodeInfo
		for _, r := range roots {
			if debug && len(debugLines) == 0 {
				if lines, _ := d.ax.Tree(ctx, r, 8, nil); len(lines) > 0 {
					debugLines = append(debugLines, lines...)
				}
			}
			nodes, _ := d.ax.Query(ctx, ax.QueryOpts{
				RootRef:            r,
				MaxDepth:           12,
				IncludeStaticTexts: true,
				Match:              ax.QueryMatch{Roles: menuItemRoles},
			})
			collected = append(collected, nodes...)
		}
		if len(collected) == 0 {
			nodes, _ := d.ax.Query(ctx, ax.QueryOpts{
				RootRef:            mw.Ref,
				MaxDepth:           14,
				PruneRoles:         pruneHeavyContainers,
				IncludeStaticTexts: true,
				Match:              ax.QueryMatch{Roles: []string{"AXMenuItem"}},
			})
			collected = append(collected, nodes...)
		}
		for _, n := range collected {
			if n.ID == "tab_stop_model_selector" {
				continue
			}
			metaParts := append(nonEmptyTrimmed(n.Title, n.Desc), n.StaticTexts...)
			combinedMeta := strings.Join(metaParts, " · ")
			if len(combinedMeta) < 2 || len(combinedMeta) > 200 || !looksLikeModelLabel(combinedMeta) {
				continue
			}
			if !n.Enabled || isLockedModelLabel(combinedMeta) {
				continue
			}
			displayName := strings.Join(nonEmptyTrimmed(n.Title, n.Desc), " · ")
			if len(n.StaticTexts) > 0 {
				displayName = strings.Join(n.StaticTexts, " · ")
			}
			id := normalizeModelID(displayName + " " + combinedMeta)
			if !seen[id] {
				seen[id] = true
				found = append(found, ax.ModelItem{
					ID:          id,
					Name:        displayName,
					Description: "Discovered from macOS Gemini.app",
				})
			}
		}
		return len(found) > 0
	})

	_, _ = d.ax.Action(ctx, sel.Ref, "AXCancel")
	d.sleep(120 * time.Millisecond)

	cur := sel.Desc
	if fresh, err := d.ax.Node(ctx, sel.Ref, false); err == nil && fresh.Desc != "" {
		cur = fresh.Desc
	}
	res := &ax.Result{
		OK:     true,
		Code:   0,
		Model:  cur,
		Models: found,
	}
	if debug {
		res.Detail = strings.Join(debugLines, "\n")
	}
	return res, nil
}

func (d *Driver) SwitchModel(ctx context.Context, targetModel string) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	app, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	switched, current, detail, fallback, fallbackID := d.switchModelOnWindow(ctx, app.Ref, mw.Ref, targetModel)
	if current == "" && !switched {
		return &ax.Result{OK: false, Code: 12, Error: detail}, fmt.Errorf("switch-model error: %s", detail)
	}
	return &ax.Result{
		OK:              true,
		Code:            0,
		Detail:          detail,
		Model:           current,
		ModelFallback:   fallback,
		FallbackModelID: fallbackID,
	}, nil
}

func (d *Driver) switchModelOnWindow(ctx context.Context, appRef, mwRef, target string) (switched bool, current, detail string, fallback bool, fallbackID string) {
	keywords := modelKeywords(target)
	sel := d.findModelSelector(ctx, mwRef)
	if sel == nil {
		return false, "", "tab_stop_model_selector not found", false, ""
	}
	current = sel.Desc
	if len(keywords) == 0 || textMatchesKeywords(current, keywords) {
		return false, current, "already using matching model", false, ""
	}

	prevFront, _ := d.ax.Frontmost(ctx)
	prevFrontBundle := prevFront.BundleID

	items := d.openPopoverAndCollectModels(ctx, appRef, mwRef, sel.Ref)
	targetIdx := -1
	for i, it := range items {
		if textMatchesKeywords(it.label, keywords) {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		_, _ = d.ax.Action(ctx, sel.Ref, "AXCancel")
		d.sleep(100 * time.Millisecond)
		return false, current, "no matching model item found for " + target, false, ""
	}

	_, _ = d.ax.Action(ctx, items[targetIdx].ref, "AXPress")

	updated := current
	afterFrontBundle := prevFrontBundle
	jumpedToOtherApp := false
	switchedOK := false
	d.waitUntil(ctx, 1800*time.Millisecond, 80*time.Millisecond, func() bool {
		if n, err := d.ax.Node(ctx, sel.Ref, false); err == nil {
			updated = n.Desc
		}
		if fm, err := d.ax.Frontmost(ctx); err == nil {
			afterFrontBundle = fm.BundleID
		}
		jumpedToOtherApp = afterFrontBundle != "" && afterFrontBundle != prevFrontBundle && afterFrontBundle != GeminiBundleID
		switchedOK = textMatchesKeywords(updated, keywords)
		return switchedOK || jumpedToOtherApp
	})

	if !jumpedToOtherApp && switchedOK {
		return true, updated, "switched model via selector menu", false, ""
	}

	// Target model failed (likely locked and opened external browser).
	_, _ = d.ax.Action(ctx, sel.Ref, "AXCancel")
	if jumpedToOtherApp && prevFrontBundle != "" {
		d.sleep(200 * time.Millisecond)
		_, _ = d.ax.Activate(ctx, prevFrontBundle, 2)
	}

	// Step upwards in the model list (targetIdx - 1 down to 0) to fall back to the nearest unlocked model.
	for idx := targetIdx - 1; idx >= 0; idx-- {
		candidateID := items[idx].id
		candKeywords := modelKeywords(candidateID)
		curNow := updated
		if n, err := d.ax.Node(ctx, sel.Ref, false); err == nil {
			curNow = n.Desc
		}
		if len(candKeywords) > 0 && textMatchesKeywords(curNow, candKeywords) {
			if prevFrontBundle != "" {
				_, _ = d.ax.Activate(ctx, prevFrontBundle, 2)
			}
			reason := fmt.Sprintf("target model unavailable; fell back to previous model in list (%s)", candidateID)
			if jumpedToOtherApp {
				reason = fmt.Sprintf("target model opened external app (%s); fell back to previous model in list (%s)", afterFrontBundle, candidateID)
			}
			return false, curNow, reason, true, candidateID
		}

		freshItems := d.openPopoverAndCollectModels(ctx, appRef, mwRef, sel.Ref)
		var candItem *popoverModelEntry
		for i := range freshItems {
			if freshItems[i].id == candidateID {
				candItem = &freshItems[i]
				break
			}
		}
		if candItem == nil && idx < len(freshItems) {
			candItem = &freshItems[idx]
		}
		if candItem == nil {
			_, _ = d.ax.Action(ctx, sel.Ref, "AXCancel")
			continue
		}
		_, _ = d.ax.Action(ctx, candItem.ref, "AXPress")
		afterCand := curNow
		candFront := prevFrontBundle
		candJumped := false
		candOK := false
		d.waitUntil(ctx, 1400*time.Millisecond, 80*time.Millisecond, func() bool {
			if n, err := d.ax.Node(ctx, sel.Ref, false); err == nil {
				afterCand = n.Desc
			}
			if fm, err := d.ax.Frontmost(ctx); err == nil {
				candFront = fm.BundleID
			}
			candJumped = candFront != "" && candFront != prevFrontBundle && candFront != GeminiBundleID
			candOK = textMatchesKeywords(afterCand, candKeywords)
			return candOK || candJumped
		})
		if !candJumped && candOK {
			if prevFrontBundle != "" {
				_, _ = d.ax.Activate(ctx, prevFrontBundle, 2)
			}
			reason := fmt.Sprintf("target model unavailable; switched to previous model in list (%s)", candidateID)
			if jumpedToOtherApp {
				reason = fmt.Sprintf("target model opened external app (%s); switched to previous model in list (%s)", afterFrontBundle, candidateID)
			}
			return true, afterCand, reason, true, candidateID
		}
		_, _ = d.ax.Action(ctx, sel.Ref, "AXCancel")
		if candJumped && prevFrontBundle != "" {
			d.sleep(200 * time.Millisecond)
			_, _ = d.ax.Activate(ctx, prevFrontBundle, 2)
		}
	}

	if prevFrontBundle != "" {
		_, _ = d.ax.Activate(ctx, prevFrontBundle, 2)
	}
	kept := current
	if n, err := d.ax.Node(ctx, sel.Ref, false); err == nil && n.Desc != "" {
		kept = n.Desc
	}
	return false, kept, fmt.Sprintf("target model locked/unavailable; kept current model (%s)", kept), true, normalizeModelID(kept)
}

// MARK: - Folder Picker Pre-Attach

// AttachFolder attempts to select folderPath from Gemini.app's composer "文件夹 v" popover.
func (d *Driver) AttachFolder(ctx context.Context, folderPath string, debug bool) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	app, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	attached, detail := d.attachFolderOnWindow(ctx, app.Ref, mw.Ref, folderPath, debug)
	return &ax.Result{
		OK:        true,
		Code:      0,
		Submitted: attached,
		Detail:    detail,
	}, nil
}

func (d *Driver) attachFolderOnWindow(ctx context.Context, appRef, mwRef, folderPath string, debug bool) (bool, string) {
	trimmed := strings.TrimSpace(folderPath)
	if trimmed == "" {
		return false, "empty folder path"
	}
	home, _ := os.UserHomeDir()
	if strings.HasPrefix(trimmed, "~/") && home != "" {
		trimmed = filepath.Join(home, trimmed[2:])
	}
	tildePath := trimmed
	if home != "" && strings.HasPrefix(trimmed, home) {
		tildePath = "~" + trimmed[len(home):]
	}
	baseName := filepath.Base(trimmed)
	parentName := filepath.Base(filepath.Dir(trimmed))
	parentPlusBase := baseName
	if parentName != "" && parentName != "." && parentName != "/" {
		parentPlusBase = parentName + "/" + baseName
	}

	toolbar := d.composerToolbarParent(ctx, mwRef)
	if toolbar == nil {
		return false, "composer toolbar not found"
	}

	// Only inspect DIRECT button children of the composer toolbar (never recurse into chat history AXScrollArea).
	directButtons, err := d.ax.Children(ctx, toolbar.Ref, buttonLikeRoles, false)
	if err != nil {
		return false, "failed to list toolbar buttons: " + err.Error()
	}

	baseLow := strings.ToLower(baseName)
	parentBaseLow := strings.ToLower(parentPlusBase)
	for _, btn := range directButtons {
		dLow := strings.ToLower(strings.TrimSpace(btn.Desc))
		hLow := strings.ToLower(strings.TrimSpace(btn.Help))
		if baseLow != "" && (dLow == baseLow || hLow == baseLow || strings.Contains(dLow, parentBaseLow)) {
			return true, fmt.Sprintf("folder already selected on toolbar (%s)", btn.Desc)
		}
	}

	var folderBtn *ax.NodeInfo
	for i := range directButtons {
		if isFolderPickerNode(directButtons[i]) {
			folderBtn = &directButtons[i]
			break
		}
	}
	if folderBtn == nil {
		var parts []string
		for _, b := range directButtons {
			parts = append(parts, fmt.Sprintf("btn(id=%s d=%s h=%s)", b.ID, b.Desc, b.Help))
		}
		return false, fmt.Sprintf("folder picker button not present on toolbar [%s]", strings.Join(parts, ", "))
	}

	// Try AXPress first; SwiftUI dropdown/menu buttons sometimes only support AXShowMenu
	// or return a non-zero AXError (e.g. -25204) even while opening the popover.
	pressAct, pressErr := d.ax.Action(ctx, folderBtn.Ref, "AXPress")
	var showMenuAct ax.ActionResult
	if pressErr != nil || !pressAct.Success {
		showMenuAct, _ = d.ax.Action(ctx, folderBtn.Ref, "AXShowMenu")
	}
	d.sleep(200 * time.Millisecond)

	toolbarHasTargetFolder := func() bool {
		tb := d.composerToolbarParent(ctx, mwRef)
		if tb == nil {
			return false
		}
		btns, err := d.ax.Children(ctx, tb.Ref, buttonLikeRoles, false)
		if err != nil {
			return false
		}
		for _, btn := range btns {
			dLow := strings.ToLower(strings.TrimSpace(btn.Desc))
			hLow := strings.ToLower(strings.TrimSpace(btn.Help))
			if baseLow != "" && (dLow == baseLow || hLow == baseLow || strings.Contains(dLow, parentBaseLow)) {
				return true
			}
		}
		return false
	}

	tildeLow := strings.ToLower(tildePath)
	fullLow := strings.ToLower(trimmed)
	findMatchingRow := func(roots []string) *ax.NodeInfo {
		var fallbackMatch *ax.NodeInfo
		for _, r := range roots {
			candidates, _ := d.ax.Query(ctx, ax.QueryOpts{
				RootRef:            r,
				MaxDepth:           12,
				IncludeStaticTexts: true,
				Match:              ax.QueryMatch{Roles: []string{"AXMenuItem", "AXButton", "AXRow"}},
			})
			for i := range candidates {
				c := candidates[i]
				ownText := strings.ToLower(strings.TrimSpace(strings.Join([]string{c.Title, c.Desc, c.Value}, " ")))
				if strings.Contains(ownText, "添加新文件夹") || strings.Contains(ownText, "add new folder") {
					continue
				}
				// Prefer exact leaf match on the node's own Title/Desc/Value (avoids matching outer
				// AXMenuItem wrappers that contain an AXScrollArea with all folder rows inside!).
				if ownText != "" && (strings.Contains(ownText, tildeLow) ||
					strings.Contains(ownText, fullLow) ||
					strings.Contains(ownText, parentBaseLow)) {
					return &candidates[i]
				}
				// Secondary fallback: only for compact leaf rows (<= 4 static texts), never huge containers.
				if fallbackMatch == nil && len(c.StaticTexts) > 0 && len(c.StaticTexts) <= 4 {
					stText := strings.ToLower(strings.Join(c.StaticTexts, " "))
					if !strings.Contains(stText, "添加新文件夹") && !strings.Contains(stText, "add new folder") &&
						(strings.Contains(stText, tildeLow) || strings.Contains(stText, fullLow) || strings.Contains(stText, parentBaseLow)) {
						cp := candidates[i]
						fallbackMatch = &cp
					}
				}
			}
		}
		return fallbackMatch
	}

	var roots []string
	initialWait := 400 * time.Millisecond
	if showMenuAct.Success {
		initialWait = 1500 * time.Millisecond
	}
	d.waitUntil(ctx, initialWait, 80*time.Millisecond, func() bool {
		roots = d.popoverCandidateRoots(ctx, appRef, mwRef, folderBtn.Ref)
		return len(roots) > 0
	})
	if len(roots) == 0 && !showMenuAct.Success {
		// SwiftUI dropdown buttons frequently return AXPress(ok=true) without opening
		// the menu; always try AXShowMenu if no popover/menu appeared after AXPress.
		showMenuAct, _ = d.ax.Action(ctx, folderBtn.Ref, "AXShowMenu")
		d.sleep(150 * time.Millisecond)
		d.waitUntil(ctx, 1500*time.Millisecond, 80*time.Millisecond, func() bool {
			roots = d.popoverCandidateRoots(ctx, appRef, mwRef, folderBtn.Ref)
			return len(roots) > 0
		})
	}
	if len(roots) == 0 {
		// Also try AXConfirm as a last fallback before giving up.
		confirmAct, _ := d.ax.Action(ctx, folderBtn.Ref, "AXConfirm")
		if confirmAct.Success {
			d.sleep(200 * time.Millisecond)
			roots = d.popoverCandidateRoots(ctx, appRef, mwRef, folderBtn.Ref)
		}
		if len(roots) == 0 {
			_, _ = d.ax.Action(ctx, folderBtn.Ref, "AXCancel")
			if debug {
				kids, _ := d.ax.Children(ctx, folderBtn.Ref, nil, true)
				return false, fmt.Sprintf(
					"folder popover did not appear; btn(id=%s t=%s d=%s h=%s children=%d); AXPress(ok=%v err=%d rpcErr=%v) AXShowMenu(ok=%v err=%d) AXConfirm(ok=%v err=%d)",
					folderBtn.ID, folderBtn.Title, folderBtn.Desc, folderBtn.Help, len(kids),
					pressAct.Success, pressAct.AXError, pressErr,
					showMenuAct.Success, showMenuAct.AXError,
					confirmAct.Success, confirmAct.AXError,
				)
			}
			return false, "folder popover did not appear"
		}
	}

	var debugLines []string
	if debug {
		for _, r := range roots {
			if lines, _ := d.ax.Tree(ctx, r, 8, nil); len(lines) > 0 {
				debugLines = append(debugLines, lines...)
			}
		}
	}

	activateRow := func(row *ax.NodeInfo, via string) (bool, string) {
		pAct, _ := d.ax.Action(ctx, row.Ref, "AXPress")
		if d.waitUntil(ctx, 500*time.Millisecond, 80*time.Millisecond, toolbarHasTargetFolder) {
			return true, fmt.Sprintf("selected folder %s (ref=%s role=%s t=%q v=%q press_ok=%v err=%d)", via, row.Ref, row.Role, row.Title, row.Value, pAct.Success, pAct.AXError)
		}
		// Fallback: try AXConfirm on the row, then AXPress on its first child static text.
		cAct, _ := d.ax.Action(ctx, row.Ref, "AXConfirm")
		if d.waitUntil(ctx, 400*time.Millisecond, 80*time.Millisecond, toolbarHasTargetFolder) {
			return true, fmt.Sprintf("selected folder %s via AXConfirm (ref=%s)", via, row.Ref)
		}
		var childAct ax.ActionResult
		if kids, _ := d.ax.Children(ctx, row.Ref, []string{"AXStaticText", "AXButton"}, false); len(kids) > 0 {
			childAct, _ = d.ax.Action(ctx, kids[0].Ref, "AXPress")
			if d.waitUntil(ctx, 400*time.Millisecond, 80*time.Millisecond, toolbarHasTargetFolder) {
				return true, fmt.Sprintf("selected folder %s via child AXPress (ref=%s)", via, kids[0].Ref)
			}
		}
		return false, fmt.Sprintf(
			"matched row %s (ref=%s role=%s en=%v t=%q d=%q v=%q) did not attach; AXPress(ok=%v err=%d) AXConfirm(ok=%v err=%d) childPress(ok=%v err=%d)",
			via, row.Ref, row.Role, row.Enabled, row.Title, row.Desc, row.Value,
			pAct.Success, pAct.AXError, cAct.Success, cAct.AXError, childAct.Success, childAct.AXError,
		)
	}

	// 1. Check if the folder is already visible in the initial popover list.
	if match := findMatchingRow(roots); match != nil {
		ok, info := activateRow(match, "from popover list")
		if !ok {
			_, _ = d.ax.Action(ctx, folderBtn.Ref, "AXCancel")
		}
		if debug {
			return ok, info + "\n" + strings.Join(debugLines, "\n")
		}
		return ok, info
	}

	// 2. Otherwise type into the popover's search field and select the matching row.
	var searchField *ax.NodeInfo
	for _, r := range roots {
		fields, _ := d.ax.Query(ctx, ax.QueryOpts{
			RootRef:  r,
			MaxDepth: 10,
			Limit:    1,
			Match:    ax.QueryMatch{Roles: []string{"AXTextField", "AXSearchField"}},
		})
		if len(fields) > 0 {
			searchField = &fields[0]
			break
		}
	}
	if searchField != nil {
		query := baseName
		if query == "" {
			query = parentPlusBase
		}
		_, _ = d.ax.SetBoolAttr(ctx, searchField.Ref, "AXFocused", true)
		_, _ = d.ax.SetStringAttr(ctx, searchField.Ref, "AXValue", query)

		var matched *ax.NodeInfo
		d.waitUntil(ctx, 1000*time.Millisecond, 100*time.Millisecond, func() bool {
			curRoots := d.popoverCandidateRoots(ctx, appRef, mwRef, folderBtn.Ref)
			if len(curRoots) == 0 {
				curRoots = roots
			}
			matched = findMatchingRow(curRoots)
			return matched != nil
		})
		if matched != nil {
			ok, info := activateRow(matched, fmt.Sprintf("via popover search (%s)", query))
			if !ok {
				_, _ = d.ax.Action(ctx, folderBtn.Ref, "AXCancel")
			}
			if debug {
				return ok, info + "\n" + strings.Join(debugLines, "\n")
			}
			return ok, info
		}
	}

	// Not found in picker (e.g. first-ever run): cleanly close popover and fall back to confirmation-card flow.
	_, _ = d.ax.Action(ctx, folderBtn.Ref, "AXCancel")
	d.sleep(120 * time.Millisecond)
	if debug {
		return false, strings.Join(debugLines, "\n")
	}
	return false, "folder not found in picker; falling back to confirmation flow"
}

// MARK: - Dispatch & ContinueConv

func (d *Driver) findCopyButtons(ctx context.Context, mwRef string) []ax.NodeInfo {
	btns, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:    mwRef,
		MaxDepth:   24,
		PruneRoles: []string{"AXOutline"},
		Match:      ax.QueryMatch{Roles: []string{"AXButton"}},
	})
	var out []ax.NodeInfo
	for _, b := range btns {
		if isCopyNode(b) {
			out = append(out, b)
		}
	}
	return out
}

func (d *Driver) triggerNewChat(ctx context.Context, appRef, mwRef string) bool {
	// 1. Prefer clicking the explicit "发起新对话" / "New Chat" button directly inside the window.
	btns, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:    mwRef,
		MaxDepth:   12,
		PruneRoles: pruneHeavyContainers,
		Match:      ax.QueryMatch{Roles: []string{"AXButton"}},
	})
	for _, b := range btns {
		if isNewChatNode(b) {
			if act, err := d.ax.Action(ctx, b.Ref, "AXPress"); err == nil && act.Success {
				d.sleep(150 * time.Millisecond)
				d.waitUntil(ctx, 2500*time.Millisecond, 100*time.Millisecond, func() bool {
					nodes, _ := d.ax.Query(ctx, ax.QueryOpts{
						RootRef:    mwRef,
						MaxDepth:   15,
						Limit:      1,
						PruneRoles: pruneChatContent,
						Match:      ax.QueryMatch{IDExact: "chat-input-mode-assign"},
					})
					return len(nodes) > 0
				})
				return true
			}
		}
	}

	// 2. Fallback: AXMenuBar "新建对话" / "New Chat".
	mb, err := d.ax.MenuBar(ctx, appRef)
	if err != nil || mb == nil {
		return false
	}
	items, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:  mb.Ref,
		MaxDepth: 4,
		Match:    ax.QueryMatch{Roles: []string{"AXMenuItem"}},
	})
	for _, it := range items {
		t := strings.ToLower(strings.TrimSpace(it.Title))
		if (t == "new chat" || t == "新建对话" || t == "发起新对话" || t == "新对话") && it.Enabled {
			if act, err := d.ax.Action(ctx, it.Ref, "AXPress"); err == nil && act.Success {
				d.sleep(400 * time.Millisecond)
				return true
			}
		}
	}
	return false
}

func isComposerCleared(val, prompt string) bool {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return true
	}
	if strings.TrimSpace(prompt) == trimmed {
		return false
	}
	switch strings.ToLower(trimmed) {
	case "接下来做什么？", "接下来做什么?", "what's next?", "ask gemini", "问问 gemini":
		return true
	}
	return false
}

func (d *Driver) findSendButton(ctx context.Context, mwRef string, waitTimeout time.Duration) *ax.NodeInfo {
	var sendBtn *ax.NodeInfo
	d.waitUntil(ctx, waitTimeout, 100*time.Millisecond, func() bool {
		nodes, _ := d.ax.Query(ctx, ax.QueryOpts{
			RootRef:    mwRef,
			MaxDepth:   18,
			Limit:      1,
			PruneRoles: pruneChatContent,
			Match:      ax.QueryMatch{IDExact: "send_button"},
		})
		if len(nodes) > 0 && nodes[0].Enabled {
			sendBtn = &nodes[0]
			return true
		}
		return false
	})
	return sendBtn
}

func (d *Driver) isSubmissionConfirmed(ctx context.Context, mwRef, composerRef, prompt string) bool {
	stops, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:    mwRef,
		MaxDepth:   18,
		Limit:      1,
		PruneRoles: pruneChatContent,
		Match:      ax.QueryMatch{IDExact: "stop_button"},
	})
	if len(stops) > 0 {
		return true
	}
	if cur, err := d.ax.Node(ctx, composerRef, false); err == nil && isComposerCleared(cur.Value, prompt) {
		return true
	}
	return false
}

func (d *Driver) submitPrompt(ctx context.Context, appRef, mwRef, prompt string, taskMode bool, mountDir string) (bool, string) {
	if taskMode {
		btns, _ := d.ax.Query(ctx, ax.QueryOpts{
			RootRef:    mwRef,
			MaxDepth:   15,
			Limit:      1,
			PruneRoles: pruneChatContent,
			Match:      ax.QueryMatch{IDExact: "chat-input-mode-assign"},
		})
		if len(btns) > 0 {
			if btns[0].BoolValue == nil || !*btns[0].BoolValue {
				_, _ = d.ax.Action(ctx, btns[0].Ref, "AXPress")
				d.sleep(200 * time.Millisecond)
			}
		}
		if strings.TrimSpace(mountDir) != "" {
			_, _ = d.attachFolderOnWindow(ctx, appRef, mwRef, mountDir, false)
		}
	}

	composers, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:    mwRef,
		MaxDepth:   18,
		Limit:      1,
		PruneRoles: pruneChatContent,
		Match:      ax.QueryMatch{Roles: []string{"AXTextArea"}},
	})
	if len(composers) == 0 {
		return false, "composer AXTextArea not found in Gemini.app"
	}
	composer := composers[0]

	// Focus composer before and after writing AXValue so SwiftUI flushes
	// text state to send_button even when Gemini.app is running in the background.
	_, _ = d.ax.SetBoolAttr(ctx, composer.Ref, "AXFocused", true)
	if setRes, err := d.ax.SetStringAttr(ctx, composer.Ref, "AXValue", prompt); err != nil || !setRes.Success {
		if err != nil {
			return false, "AXValue write to composer failed: " + err.Error()
		}
		return false, fmt.Sprintf("AXValue write to composer failed (AXError %d)", setRes.AXError)
	}
	_, _ = d.ax.SetBoolAttr(ctx, composer.Ref, "AXFocused", true)
	d.sleep(150 * time.Millisecond)

	const maxAttempts = 3
	for attempt := 0; attempt < maxAttempts; attempt++ {
		waitTimeout := 3 * time.Second
		if attempt > 0 {
			waitTimeout = 1 * time.Second
		}
		sendBtn := d.findSendButton(ctx, mwRef, waitTimeout)
		if sendBtn == nil {
			if d.isSubmissionConfirmed(ctx, mwRef, composer.Ref, prompt) {
				return true, ""
			}
			if attempt == 0 {
				return false, "send_button not enabled after writing prompt"
			}
			continue
		}

		act, err := d.ax.Action(ctx, sendBtn.Ref, "AXPress")
		if err != nil || !act.Success {
			_, _ = d.ax.Action(ctx, sendBtn.Ref, "AXConfirm")
		}

		confirmed := d.waitUntil(ctx, 2500*time.Millisecond, 100*time.Millisecond, func() bool {
			return d.isSubmissionConfirmed(ctx, mwRef, composer.Ref, prompt)
		})
		if confirmed {
			return true, ""
		}

		// Re-focus composer before re-querying a fresh send_button ref on the next attempt.
		_, _ = d.ax.SetBoolAttr(ctx, composer.Ref, "AXFocused", true)
		d.sleep(150 * time.Millisecond)
	}

	return false, "send_button press did not submit prompt (composer still non-empty)"
}

func (d *Driver) Dispatch(ctx context.Context, convID string, prompt string, taskMode bool, mountDir string) (*ax.Result, error) {
	return d.dispatchOrContinue(ctx, convID, prompt, taskMode, mountDir, true)
}

func (d *Driver) ContinueConv(ctx context.Context, convID string, prompt string) (*ax.Result, error) {
	return d.dispatchOrContinue(ctx, convID, prompt, false, "", false)
}

func isPinnedSidebarRow(desc string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(desc))
	for _, s := range []string{"，已固定", ", 已固定", ", pinned", "，pinned"} {
		if strings.HasSuffix(trimmed, s) {
			return true
		}
	}
	return false
}

func detectNewConversationID(rows []ax.NodeInfo, beforeSet map[string]bool, beforeSelected string) string {
	// Priority 1: A brand-new conversation ID not present before submission (prefer selected).
	firstNew := ""
	for _, r := range rows {
		if r.ID == "" || beforeSet[r.ID] {
			continue
		}
		if r.Selected {
			return r.ID
		}
		if firstNew == "" {
			firstNew = r.ID
		}
	}
	if firstNew != "" {
		return firstNew
	}
	// Priority 2: Newly selected unpinned conversation.
	for _, r := range rows {
		if r.ID != "" && r.Selected && r.ID != beforeSelected && !isPinnedSidebarRow(r.Desc) {
			return r.ID
		}
	}
	return ""
}

func (d *Driver) dispatchOrContinue(ctx context.Context, convID, prompt string, taskMode bool, mountDir string, isDispatch bool) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	if strings.TrimSpace(prompt) == "" {
		return &ax.Result{OK: false, Code: 2, Error: "empty prompt"}, fmt.Errorf("empty prompt")
	}
	app, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	d.ensureSidebarOpen(ctx, mw.Ref)
	beforeConvSet := map[string]bool{}
	beforeSelected := ""
	for _, r := range d.listSidebarConversations(ctx, mw.Ref) {
		if r.ID != "" {
			beforeConvSet[r.ID] = true
			if r.Selected {
				beforeSelected = r.ID
			}
		}
	}

	if convID != "" {
		found, selected := d.selectConversationStatus(ctx, mw.Ref, convID)
		if !found {
			res := &ax.Result{OK: false, Code: 13, Error: "conversation not found in sidebar", ConvID: convID, ConvFound: false}
			return res, fmt.Errorf("%s", res.Error)
		}
		if !selected {
			res := &ax.Result{OK: false, Code: 14, Error: "failed to switch to target conversation in sidebar", ConvID: convID, ConvFound: true}
			return res, fmt.Errorf("%s", res.Error)
		}
	} else if isDispatch {
		if !d.triggerNewChat(ctx, app.Ref, mw.Ref) {
			res := &ax.Result{OK: false, Code: 14, Error: "failed to open new chat in Gemini.app", ConvID: convID, ConvFound: false}
			return res, fmt.Errorf("%s", res.Error)
		}
	}

	effectiveMount := ""
	if isDispatch && convID == "" {
		effectiveMount = mountDir
	}
	ok, errMsg := d.submitPrompt(ctx, app.Ref, mw.Ref, prompt, taskMode, effectiveMount)
	if !ok {
		res := &ax.Result{OK: false, Code: 14, Error: errMsg, ConvID: convID, Submitted: false}
		return res, fmt.Errorf("%s", errMsg)
	}

	activeConv := normalizeConvID(convID)
	if activeConv == "" {
		d.ensureSidebarOpen(ctx, mw.Ref)
		d.waitUntil(ctx, 3500*time.Millisecond, 150*time.Millisecond, func() bool {
			rows := d.listSidebarConversations(ctx, mw.Ref)
			if detected := detectNewConversationID(rows, beforeConvSet, beforeSelected); detected != "" {
				activeConv = detected
				return true
			}
			return false
		})
		if activeConv == "" {
			rows := d.listSidebarConversations(ctx, mw.Ref)
			// Final fallback: prefer any selected unpinned row, else first unpinned row.
			for _, r := range rows {
				if r.ID != "" && r.Selected && !isPinnedSidebarRow(r.Desc) {
					activeConv = r.ID
					break
				}
			}
			if activeConv == "" {
				for _, r := range rows {
					if r.ID != "" && !isPinnedSidebarRow(r.Desc) {
						activeConv = r.ID
						break
					}
				}
			}
		}
	}

	return &ax.Result{
		OK:        true,
		Code:      0,
		ConvID:    activeConv,
		ConvFound: true,
		Submitted: true,
	}, nil
}

// MARK: - ConvStatus, Progress Steps, StopConv, ReadReply

func isIgnoredProgressLine(raw string) bool {
	s := strings.TrimSpace(raw)
	if len([]rune(s)) < 2 || len([]rune(s)) > 160 {
		return true
	}
	low := strings.ToLower(s)
	switch low {
	case "答得好", "答得不好", "复制回答", "更多操作", "来源", "取消", "允许",
		"打开", "展开", "收起", "已展开", "已收起", "查看备份", "info", "完成",
		"good response", "bad response", "copy response", "more", "sources",
		"cancel", "allow", "open", "expand", "collapse", "done":
		return true
	}
	if strings.Contains(low, "查看备份") || strings.Contains(low, "已为本次任务备份") || strings.Contains(low, "备份最多保留") {
		return true
	}
	return false
}

func (d *Driver) extractLatestProgressSteps(ctx context.Context, mwRef string) []string {
	rows, err := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:     mwRef,
		MaxDepth:    14,
		PruneRoles:  []string{"AXOutline"}, // Skip sidebar outline completely.
		StopOnMatch: true,
		Match:       ax.QueryMatch{Roles: []string{"AXRow"}},
	})
	if err != nil || len(rows) == 0 {
		return nil
	}

	// Locate the last user prompt row (contains AXHeading) and inspect only subsequent assistant rows.
	lastUserIdx := -1
	for idx, row := range rows {
		headings, _ := d.ax.Query(ctx, ax.QueryOpts{
			RootRef:  row.Ref,
			MaxDepth: 6,
			Limit:    1,
			Match:    ax.QueryMatch{Roles: []string{"AXHeading"}},
		})
		if len(headings) > 0 {
			lastUserIdx = idx
		}
	}
	startIdx := lastUserIdx + 1
	if lastUserIdx < 0 {
		startIdx = len(rows) - 2
		if startIdx < 0 {
			startIdx = 0
		}
	}
	if startIdx >= len(rows) {
		return nil
	}

	var steps []string
	seen := map[string]bool{}
	addLine := func(text string) {
		for _, part := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(part)
			if isIgnoredProgressLine(trimmed) {
				continue
			}
			if !seen[trimmed] {
				seen[trimmed] = true
				steps = append(steps, trimmed)
			}
		}
	}

	for _, row := range rows[startIdx:] {
		rowMeta := row.Title + " " + row.Desc
		if strings.Contains(rowMeta, "查看备份") || strings.Contains(rowMeta, "已为本次任务备份") {
			continue
		}
		nodes, _ := d.ax.Query(ctx, ax.QueryOpts{
			RootRef:  row.Ref,
			MaxDepth: 10,
			Match:    ax.QueryMatch{Roles: []string{"AXButton", "AXGroup", "AXStaticText"}},
		})
		for _, n := range nodes {
			if n.Role == "AXButton" {
				label := n.Title
				if label == "" {
					label = n.Desc
				}
				if label != "" {
					addLine(label)
				}
			} else {
				text := n.Value
				if text == "" {
					text = n.Title
				}
				if text == "" {
					text = n.Desc
				}
				if text != "" && len([]rune(text)) <= 320 {
					addLine(text)
				}
			}
		}
	}
	if len(steps) > 20 {
		return steps[len(steps)-20:]
	}
	return steps
}

func (d *Driver) ConvStatus(ctx context.Context, convID string, autoApprove bool, selectIfNeeded bool) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	_, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	target := normalizeConvID(convID)

	sidebarRows := d.listSidebarConversations(ctx, mw.Ref)
	prevActiveConvID := ""
	for _, r := range sidebarRows {
		if r.Selected {
			prevActiveConvID = r.ID
			break
		}
	}
	activeConvID := prevActiveConvID
	isCurrentConv := target == "" || activeConvID == "" || activeConvID == target
	switchedForInspect := false

	if !isCurrentConv && selectIfNeeded && target != "" {
		if d.selectConversation(ctx, mw.Ref, target) {
			sidebarRows = d.listSidebarConversations(ctx, mw.Ref)
			activeConvID = target
			for _, r := range sidebarRows {
				if r.Selected {
					activeConvID = r.ID
					break
				}
			}
			isCurrentConv = true
			switchedForInspect = true
		}
	}

	sidebarBusy := false
	if target != "" {
		for _, r := range sidebarRows {
			if r.ID == target {
				sidebarBusy = isSidebarRowBusy(r.Desc)
				break
			}
		}
	}

	allowClicked := false
	hasAllow := false
	hasStop := false
	var progressSteps []string

	if isCurrentConv {
		btns, _ := d.ax.Query(ctx, ax.QueryOpts{
			RootRef:    mw.Ref,
			MaxDepth:   18,
			PruneRoles: []string{"AXOutline"},
			Match:      ax.QueryMatch{Roles: []string{"AXButton"}},
		})
		for _, b := range btns {
			if !hasAllow && isAllowNode(b) {
				hasAllow = true
				if autoApprove {
					if act, aerr := d.ax.Action(ctx, b.Ref, "AXPress"); aerr == nil && act.Success {
						allowClicked = true
						d.sleep(200 * time.Millisecond)
					}
				}
			}
			if !hasStop && isStopNode(b) {
				hasStop = true
			}
		}
		progressSteps = d.extractLatestProgressSteps(ctx, mw.Ref)
	}

	if switchedForInspect && prevActiveConvID != "" && prevActiveConvID != target {
		d.selectConversation(ctx, mw.Ref, prevActiveConvID)
		activeConvID = prevActiveConvID
	}

	isRunning := sidebarBusy
	if isCurrentConv {
		isRunning = hasStop || hasAllow || allowClicked || sidebarBusy
	}

	return &ax.Result{
		OK:             true,
		Code:           0,
		ConvID:         convID,
		ActiveConvID:   activeConvID,
		IsRunning:      isRunning,
		SidebarBusy:    sidebarBusy,
		HasStopButton:  hasStop,
		HasAllowButton: hasAllow,
		AllowClicked:   allowClicked,
		ProgressSteps:  progressSteps,
	}, nil
}

func (d *Driver) StopConv(ctx context.Context, convID string) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	_, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if convID != "" {
		d.selectConversation(ctx, mw.Ref, convID)
	}
	btns, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:  mw.Ref,
		MaxDepth: 18,
		Match:    ax.QueryMatch{Roles: []string{"AXButton"}},
	})
	for _, b := range btns {
		if isStopNode(b) {
			_, _ = d.ax.Action(ctx, b.Ref, "AXPress")
			return &ax.Result{OK: true, Code: 0, ConvID: convID, Stopped: true}, nil
		}
	}
	return &ax.Result{OK: true, Code: 0, ConvID: convID, Stopped: false}, nil
}

func (d *Driver) ReadReply(ctx context.Context, convID string) (*ax.Result, error) {
	defer d.clearRefs(ctx)

	_, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if convID != "" {
		d.selectConversation(ctx, mw.Ref, convID)
	}
	var copies []ax.NodeInfo
	d.waitUntil(ctx, 3*time.Second, 200*time.Millisecond, func() bool {
		copies = d.findCopyButtons(ctx, mw.Ref)
		return len(copies) > 0
	})
	if len(copies) == 0 {
		// Check if the conversation is actually still generating or waiting on an allow card.
		btns, _ := d.ax.Query(ctx, ax.QueryOpts{
			RootRef:    mw.Ref,
			MaxDepth:   20,
			PruneRoles: []string{"AXOutline"},
			Match:      ax.QueryMatch{Roles: []string{"AXButton"}},
		})
		stillRunning := false
		for _, b := range btns {
			if isStopNode(b) || isAllowNode(b) {
				stillRunning = true
				break
			}
		}
		res := &ax.Result{
			OK:        false,
			Code:      15,
			Error:     "copy-button not found in Gemini.app",
			ConvID:    convID,
			CopyCount: 0,
			IsRunning: stillRunning,
		}
		return res, fmt.Errorf("%s", res.Error)
	}
	last := copies[len(copies)-1]
	cp, err := d.ax.CopyViaAction(ctx, last.Ref, "AXPress", 2000, true)
	if err != nil {
		return nil, err
	}
	return &ax.Result{
		OK:        true,
		Code:      0,
		ConvID:    convID,
		ReplyText: cp.Text,
		CopyCount: len(copies),
	}, nil
}

// FolderPickerProbe captures a complete non-destructive end-to-end diagnostic of
// opening a new Task chat, inspecting its toolbar, running AttachFolder(debug=true),
// inspecting the toolbar afterwards, and restoring the user's previously active conversation.
type FolderPickerProbe struct {
	PrevActiveConvID string        `json:"prev_active_conv_id,omitempty"`
	NewChatTriggered bool          `json:"new_chat_triggered"`
	TaskModeEnabled  bool          `json:"task_mode_enabled"`
	ToolbarBefore    []ax.NodeInfo `json:"toolbar_before,omitempty"`
	Attached         bool          `json:"attached"`
	AttachDetail     string        `json:"attach_detail,omitempty"`
	ToolbarAfter     []ax.NodeInfo `json:"toolbar_after,omitempty"`
	RestoredPrevConv bool          `json:"restored_prev_conv"`
}

func (d *Driver) ProbeFolderPicker(ctx context.Context, folderPath string) (*FolderPickerProbe, error) {
	defer d.clearRefs(ctx)

	app, mw, err := d.ensureGeminiRunning(ctx, 15*time.Second)
	if err != nil {
		return nil, err
	}
	probe := &FolderPickerProbe{}

	// 1. Save currently selected sidebar conversation so we can restore it afterwards.
	d.ensureSidebarOpen(ctx, mw.Ref)
	for _, r := range d.listSidebarConversations(ctx, mw.Ref) {
		if r.Selected {
			probe.PrevActiveConvID = r.ID
			break
		}
	}
	defer func() {
		if probe.PrevActiveConvID != "" {
			probe.RestoredPrevConv = d.selectConversation(ctx, mw.Ref, probe.PrevActiveConvID)
		}
	}()

	// 2. Open a fresh chat and toggle Task mode.
	probe.NewChatTriggered = d.triggerNewChat(ctx, app.Ref, mw.Ref)
	d.sleep(250 * time.Millisecond)

	btns, _ := d.ax.Query(ctx, ax.QueryOpts{
		RootRef:    mw.Ref,
		MaxDepth:   15,
		Limit:      1,
		PruneRoles: pruneChatContent,
		Match:      ax.QueryMatch{IDExact: "chat-input-mode-assign"},
	})
	if len(btns) > 0 {
		if btns[0].BoolValue == nil || !*btns[0].BoolValue {
			_, _ = d.ax.Action(ctx, btns[0].Ref, "AXPress")
			d.sleep(300 * time.Millisecond)
		}
		probe.TaskModeEnabled = true
	}

	// 3. Snapshot toolbar before attach.
	if tb := d.composerToolbarParent(ctx, mw.Ref); tb != nil {
		probe.ToolbarBefore, _ = d.ax.Children(ctx, tb.Ref, buttonLikeRoles, false)
	}

	// 4. Run attach-folder with full popover AX debug dump.
	probe.Attached, probe.AttachDetail = d.attachFolderOnWindow(ctx, app.Ref, mw.Ref, folderPath, true)

	// 5. Snapshot toolbar after attach to verify the folder chip appeared.
	if tb := d.composerToolbarParent(ctx, mw.Ref); tb != nil {
		probe.ToolbarAfter, _ = d.ax.Children(ctx, tb.Ref, buttonLikeRoles, false)
	}

	return probe, nil
}

func nonEmptyTrimmed(ss ...string) []string {
	var out []string
	for _, s := range ss {
		t := strings.TrimSpace(s)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}
