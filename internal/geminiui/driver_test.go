package geminiui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rectcircle/gemini-desktop-acp/internal/ax"
)

type fakeNode struct {
	info     ax.NodeInfo
	parent   string
	children []string
}

type mockTransport struct {
	trusted         bool
	frontmost       ax.FrontmostInfo
	activated       []string
	launched        []string
	pressed         []string
	setValues       map[string]string
	nodes           map[string]*fakeNode
	windows         []string
	popoverVisible  bool
	searchFilter    string
	onPress         func(ref string)
	onAction        func(ref, action string)
	onSetBool       func(ref, attr string, val bool)
}

func newMockTransport() *mockTransport {
	return &mockTransport{
		trusted:   true,
		frontmost: ax.FrontmostInfo{PID: 100, BundleID: "com.stablyai.orca", Name: "Orca"},
		setValues: map[string]string{},
		nodes:     map[string]*fakeNode{},
	}
}

func (m *mockTransport) addNode(parent string, info ax.NodeInfo) {
	m.nodes[info.Ref] = &fakeNode{info: info, parent: parent}
	if parent != "" {
		if p, ok := m.nodes[parent]; ok {
			p.children = append(p.children, info.Ref)
		}
	}
}

func (m *mockTransport) BinPath() string { return "/mock/gemini-ax-helper" }
func (m *mockTransport) Check(ctx context.Context) (bool, error) { return m.trusted, nil }
func (m *mockTransport) ClearRefs(ctx context.Context, keep ...string) error { return nil }
func (m *mockTransport) Frontmost(ctx context.Context) (ax.FrontmostInfo, error) { return m.frontmost, nil }
func (m *mockTransport) Activate(ctx context.Context, bundleID string, retries int) (string, error) {
	m.activated = append(m.activated, bundleID)
	m.frontmost.BundleID = bundleID
	return bundleID, nil
}
func (m *mockTransport) Launch(ctx context.Context, appPath string, background bool) error {
	m.launched = append(m.launched, appPath)
	return nil
}
func (m *mockTransport) FindApps(ctx context.Context, bundleID string, pathContains string) ([]ax.AppInfo, error) {
	return []ax.AppInfo{{PID: 79996, BundleID: bundleID, BundlePath: "/Veneer/Gemini.app", Ref: "app1"}}, nil
}
func (m *mockTransport) Windows(ctx context.Context, appRef string) ([]ax.NodeInfo, error) {
	var out []ax.NodeInfo
	for _, ref := range m.windows {
		if n, ok := m.nodes[ref]; ok {
			out = append(out, n.info)
		}
	}
	return out, nil
}
func (m *mockTransport) MenuBar(ctx context.Context, appRef string) (*ax.NodeInfo, error) { return nil, nil }
func (m *mockTransport) Node(ctx context.Context, ref string, includeStaticTexts bool) (ax.NodeInfo, error) {
	n := m.nodes[ref]
	if n == nil {
		return ax.NodeInfo{}, nil
	}
	return n.info, nil
}
func (m *mockTransport) Parent(ctx context.Context, ref string) (*ax.NodeInfo, error) {
	n := m.nodes[ref]
	if n == nil || n.parent == "" {
		return nil, nil
	}
	p := m.nodes[n.parent]
	if p == nil {
		return nil, nil
	}
	cp := p.info
	return &cp, nil
}
func (m *mockTransport) Children(ctx context.Context, ref string, roles []string, includeStaticTexts bool) ([]ax.NodeInfo, error) {
	n := m.nodes[ref]
	if n == nil {
		return nil, nil
	}
	roleSet := map[string]bool{}
	for _, r := range roles {
		roleSet[r] = true
	}
	var out []ax.NodeInfo
	for _, cid := range n.children {
		c := m.nodes[cid]
		if c == nil {
			continue
		}
		if len(roleSet) > 0 && !roleSet[c.info.Role] {
			continue
		}
		out = append(out, c.info)
	}
	return out, nil
}
func (m *mockTransport) Query(ctx context.Context, opts ax.QueryOpts) ([]ax.NodeInfo, error) {
	roleSet := map[string]bool{}
	for _, r := range opts.Match.Roles {
		roleSet[r] = true
	}
	pruneSet := map[string]bool{}
	for _, r := range opts.PruneRoles {
		pruneSet[r] = true
	}
	var out []ax.NodeInfo
	var walk func(ref string, depth int)
	walk = func(ref string, depth int) {
		if opts.Limit > 0 && len(out) >= opts.Limit {
			return
		}
		n := m.nodes[ref]
		if n == nil {
			return
		}
		if depth > 0 && pruneSet[n.info.Role] {
			return
		}
		matched := true
		if len(roleSet) > 0 && !roleSet[n.info.Role] {
			matched = false
		}
		if opts.Match.IDExact != "" && !strings.EqualFold(n.info.ID, opts.Match.IDExact) {
			matched = false
		}
		if opts.Match.IDPrefix != "" && !strings.HasPrefix(strings.ToLower(n.info.ID), strings.ToLower(opts.Match.IDPrefix)) {
			matched = false
		}
		if matched {
			out = append(out, n.info)
			if opts.Limit > 0 && len(out) >= opts.Limit {
				return
			}
			if opts.StopOnMatch {
				return
			}
		}
		if opts.MaxDepth > 0 && depth >= opts.MaxDepth {
			return
		}
		for _, cid := range n.children {
			walk(cid, depth+1)
		}
	}
	walk(opts.RootRef, 0)
	return out, nil
}
func (m *mockTransport) Tree(ctx context.Context, rootRef string, maxDepth int, pruneRoles []string) ([]string, error) {
	return []string{"AXPopover | en=true"}, nil
}
func (m *mockTransport) Action(ctx context.Context, ref string, action string) (ax.ActionResult, error) {
	if m.onAction != nil {
		m.onAction(ref, action)
	}
	if action == "AXPress" {
		m.pressed = append(m.pressed, ref)
		if m.onPress != nil {
			m.onPress(ref)
		}
	}
	return ax.ActionResult{Success: true}, nil
}
func (m *mockTransport) SetStringAttr(ctx context.Context, ref string, attr string, val string) (ax.ActionResult, error) {
	m.setValues[ref] = val
	if n, ok := m.nodes[ref]; ok && attr == "AXValue" {
		n.info.Value = val
	}
	return ax.ActionResult{Success: true}, nil
}
func (m *mockTransport) SetBoolAttr(ctx context.Context, ref string, attr string, val bool) (ax.ActionResult, error) {
	if m.onSetBool != nil {
		m.onSetBool(ref, attr, val)
	}
	return ax.ActionResult{Success: true}, nil
}
func (m *mockTransport) CopyViaAction(ctx context.Context, ref string, action string, timeoutMs int, restore bool) (ax.CopyResult, error) {
	return ax.CopyResult{Success: true, Changed: true, Text: "copied reply"}, nil
}
func (m *mockTransport) Close() error { return nil }

func newFastDriver(m *mockTransport) *Driver {
	d := NewDriver(m)
	d.sleepFn = func(time.Duration) {}
	return d
}

func TestAttachFolderViaPopoverSearch(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "toolbar", Role: "AXGroup", Enabled: true})
	m.addNode("toolbar", ax.NodeInfo{Ref: "attach", Role: "AXButton", Desc: "附加", Enabled: true})
	m.addNode("toolbar", ax.NodeInfo{Ref: "folder_btn", Role: "AXButton", Desc: "文件夹", Enabled: true})
	m.addNode("toolbar", ax.NodeInfo{Ref: "model_sel", Role: "AXButton", ID: "tab_stop_model_selector", Desc: "Neon，选择模型", Enabled: true})
	// Chat history button containing "folder" must be completely ignored!
	m.addNode("mw", ax.NodeInfo{Ref: "history", Role: "AXScrollArea", Enabled: false})
	m.addNode("history", ax.NodeInfo{Ref: "thought_btn", Role: "AXButton", Desc: "Confirmed folder attachment status", Enabled: true})

	m.onPress = func(ref string) {
		if ref == "folder_btn" {
			m.addNode("toolbar", ax.NodeInfo{Ref: "pop", Role: "AXPopover", Enabled: true})
			m.addNode("pop", ax.NodeInfo{Ref: "search", Role: "AXTextField", Desc: "搜索文件夹", Enabled: true})
			m.addNode("pop", ax.NodeInfo{Ref: "row_desktop", Role: "AXButton", Desc: "Desktop ~/Desktop", Enabled: true})
		}
	}

	// Simulate search field revealing the target folder row when AXValue is set.
	origSet := m.setValues
	_ = origSet
	d := newFastDriver(m)

	// Simulate real AXMenu structure with outer wrapper AXMenuItem containing all static texts
	// and inner leaf AXMenuItem for workspace; pressing row_ws updates toolbar chip to "workspace".
	m.onPress = func(ref string) {
		switch ref {
		case "folder_btn":
			m.addNode("toolbar", ax.NodeInfo{Ref: "pop", Role: "AXMenu", Enabled: true})
			m.addNode("pop", ax.NodeInfo{Ref: "search", Role: "AXTextField", Desc: "搜索文件夹", Enabled: true})
			m.addNode("pop", ax.NodeInfo{Ref: "outer_wrap", Role: "AXMenuItem", Enabled: true, StaticTexts: []string{"Desktop", "Documents", "Downloads", ".ssh", "workspace", "/tmp/gemini-desktop-acp-test/workspace"}})
			m.addNode("outer_wrap", ax.NodeInfo{
				Ref:         "row_ws",
				Role:        "AXMenuItem",
				Title:       "workspace",
				Desc:        "workspace",
				Value:       "/tmp/gemini-desktop-acp-test/workspace",
				StaticTexts: []string{"workspace", "/tmp/gemini-desktop-acp-test/workspace"},
				Enabled:     false,
			})
		case "row_ws":
			m.nodes["folder_btn"].info.Desc = "workspace"
			m.nodes["folder_btn"].info.Help = "workspace"
		}
	}

	res, err := d.AttachFolder(context.Background(), "/tmp/gemini-desktop-acp-test/workspace", false)
	if err != nil {
		t.Fatalf("AttachFolder error: %v", err)
	}
	if !res.Submitted {
		t.Fatalf("expected Submitted=true, got detail=%q", res.Detail)
	}
	// Verify we pressed folder_btn and row_ws, NEVER thought_btn.
	for _, p := range m.pressed {
		if p == "thought_btn" {
			t.Fatalf("should never press chat history button")
		}
	}
	if len(m.pressed) != 2 || m.pressed[0] != "folder_btn" || m.pressed[1] != "row_ws" {
		t.Fatalf("unexpected pressed sequence: %v", m.pressed)
	}
}

func TestSwitchModelLockedFallbackUpwardAndRestoreFocus(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "toolbar", Role: "AXGroup", Enabled: true})
	m.addNode("toolbar", ax.NodeInfo{Ref: "model_sel", Role: "AXButton", ID: "tab_stop_model_selector", Desc: "Hydrogen，选择模型", Enabled: true})

	m.onPress = func(ref string) {
		switch ref {
		case "model_sel":
			if _, exists := m.nodes["pop"]; !exists {
				m.addNode("toolbar", ax.NodeInfo{Ref: "pop", Role: "AXPopover", Enabled: true})
				m.addNode("pop", ax.NodeInfo{Ref: "m0", Role: "AXButton", Desc: "日常帮助、4 Hydrogen", Enabled: true})
				m.addNode("pop", ax.NodeInfo{Ref: "m1", Role: "AXButton", Desc: "更深入的分析、4 Neon", Enabled: true})
				m.addNode("pop", ax.NodeInfo{Ref: "m2", Role: "AXButton", Desc: "代码和复杂工作、4 Carbon", Enabled: true})
			}
		case "m2":
			// Locked Carbon opens Chrome and does not switch selector!
			m.frontmost.BundleID = "com.google.Chrome"
		case "m1":
			// Unlocked Neon switches selector cleanly.
			m.nodes["model_sel"].info.Desc = "Neon，选择模型"
		}
	}

	d := newFastDriver(m)
	res, err := d.SwitchModel(context.Background(), "gemini-4-carbon")
	if err != nil {
		t.Fatalf("SwitchModel error: %v", err)
	}
	if !res.ModelFallback || res.FallbackModelID != "gemini-4-neon" {
		t.Fatalf("expected fallback to gemini-4-neon, got fallback=%v id=%q detail=%q", res.ModelFallback, res.FallbackModelID, res.Detail)
	}
	// Under default ZeroActivate=true, AX automation must never call Activate.
	if len(m.activated) != 0 {
		t.Fatalf("expected zero Activate calls under default ZeroActivate=true, got %v", m.activated)
	}
}

func TestConvStatusBackgroundApprovalAndRestore(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_cur", Role: "AXButton", ID: "sidebar.conversation.user_chat", Desc: "用户当前对话", Selected: true, Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_bg", Role: "AXButton", ID: "sidebar.conversation.bg_task", Desc: "后台任务，正在等待输入", Selected: false, Enabled: true})

	m.onPress = func(ref string) {
		switch ref {
		case "sb_bg":
			m.nodes["sb_cur"].info.Selected = false
			m.nodes["sb_bg"].info.Selected = true
			m.addNode("mw", ax.NodeInfo{Ref: "allow_btn", Role: "AXButton", Desc: "允许", Enabled: true})
		case "sb_cur":
			m.nodes["sb_cur"].info.Selected = true
			m.nodes["sb_bg"].info.Selected = false
		}
	}

	d := newFastDriver(m)
	res, err := d.ConvStatus(context.Background(), "bg_task", true, true)
	if err != nil {
		t.Fatalf("ConvStatus error: %v", err)
	}
	if !res.SidebarBusy || !res.HasAllowButton || !res.AllowClicked || !res.IsRunning {
		t.Fatalf("expected bg approval detected & clicked, got %+v", res)
	}
	if res.ActiveConvID != "sidebar.conversation.user_chat" {
		t.Fatalf("expected previous active conv restored, got %q", res.ActiveConvID)
	}
}

func TestHeliumChineseModelDiscoveryAndSwitch(t *testing.T) {
	if !looksLikeModelLabel("日常帮助 新 氦") {
		t.Fatalf("expected Chinese Helium label to be recognized as a model")
	}
	if got := normalizeModelID("日常帮助 新 氦"); got != "gemini-4-helium" {
		t.Fatalf("normalizeModelID = %q, want gemini-4-helium", got)
	}
	if !textMatchesKeywords("氦，选择模型", modelKeywords("gemini-4-helium")) {
		t.Fatalf("expected gemini-4-helium keywords to match Chinese '氦，选择模型'")
	}
	if !textMatchesKeywords("Helium, select model", modelKeywords("gemini-4-helium")) {
		t.Fatalf("expected gemini-4-helium keywords to match English 'Helium, select model'")
	}

	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "toolbar", Role: "AXGroup", Enabled: true})
	m.addNode("toolbar", ax.NodeInfo{Ref: "model_sel", Role: "AXButton", ID: "tab_stop_model_selector", Desc: "Neon，选择模型", Enabled: true})
	m.onPress = func(ref string) {
		switch ref {
		case "model_sel":
			if _, exists := m.nodes["pop"]; !exists {
				m.addNode("toolbar", ax.NodeInfo{Ref: "pop", Role: "AXPopover", Enabled: true})
				m.addNode("pop", ax.NodeInfo{Ref: "m_helium", Role: "AXButton", Enabled: true, StaticTexts: []string{"日常帮助", "新", "氦"}})
				m.addNode("pop", ax.NodeInfo{Ref: "m_neon", Role: "AXButton", Enabled: true, StaticTexts: []string{"更深入的分析", "Neon"}})
			}
		case "m_helium":
			m.nodes["model_sel"].info.Desc = "氦，选择模型"
		}
	}

	d := newFastDriver(m)
	listRes, err := d.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels error: %v", err)
	}
	foundHelium := false
	for _, item := range listRes.Models {
		if item.ID == "gemini-4-helium" {
			foundHelium = true
		}
	}
	if !foundHelium {
		t.Fatalf("expected gemini-4-helium in ListModels, got %+v", listRes.Models)
	}

	swRes, err := d.SwitchModel(context.Background(), "gemini-4-helium")
	if err != nil {
		t.Fatalf("SwitchModel error: %v", err)
	}
	if swRes.ModelFallback || swRes.Model != "氦，选择模型" {
		t.Fatalf("expected direct switch to 氦，选择模型, got %+v", swRes)
	}
}

func TestSubmitPromptRetriesFreshSendButtonAndFailsWhenUnconfirmed(t *testing.T) {
	newClockDriver := func(m *mockTransport) *Driver {
		d := NewDriver(m)
		cur := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
		d.now = func() time.Time { return cur }
		d.sleepFn = func(dur time.Duration) { cur = cur.Add(dur) }
		return d
	}

	t.Run("retries with fresh send_button ref and succeeds when placeholder restored", func(t *testing.T) {
		m := newMockTransport()
		m.windows = []string{"mw"}
		m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
		m.addNode("mw", ax.NodeInfo{Ref: "composer", Role: "AXTextArea", Value: "接下来做什么？", Enabled: true})
		m.addNode("mw", ax.NodeInfo{Ref: "send_v1", Role: "AXButton", ID: "send_button", Enabled: true})

		m.onPress = func(ref string) {
			switch ref {
			case "send_v1":
				// Simulate SwiftUI recreating send_button on first click without submitting.
				m.nodes["mw"].children = []string{"composer", "send_v2"}
				delete(m.nodes, "send_v1")
				m.nodes["send_v2"] = &fakeNode{
					parent: "mw",
					info:   ax.NodeInfo{Ref: "send_v2", Role: "AXButton", ID: "send_button", Enabled: true},
				}
			case "send_v2":
				// Second press on the freshly queried ref submits and restores placeholder.
				m.nodes["composer"].info.Value = "接下来做什么？"
			}
		}

		d := newClockDriver(m)
		ok, errMsg := d.submitPrompt(context.Background(), "app1", "mw", "hello follow-up", false, "")
		if !ok || errMsg != "" {
			t.Fatalf("expected submitPrompt to succeed on retry, got ok=%v err=%q", ok, errMsg)
		}
		if len(m.pressed) != 2 || m.pressed[0] != "send_v1" || m.pressed[1] != "send_v2" {
			t.Fatalf("expected fresh send_button ref on retry, got pressed=%v", m.pressed)
		}
	})

	t.Run("returns false when composer stays non-empty and stop_button never appears", func(t *testing.T) {
		m := newMockTransport()
		m.windows = []string{"mw"}
		m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
		m.addNode("mw", ax.NodeInfo{Ref: "composer", Role: "AXTextArea", Value: "", Enabled: true})
		m.addNode("mw", ax.NodeInfo{Ref: "send_v1", Role: "AXButton", ID: "send_button", Enabled: true})

		d := newClockDriver(m)
		ok, errMsg := d.submitPrompt(context.Background(), "app1", "mw", "stuck prompt", false, "")
		if ok {
			t.Fatalf("expected submitPrompt to fail when submission is never confirmed")
		}
		if !strings.Contains(errMsg, "did not submit") {
			t.Fatalf("unexpected error message: %q", errMsg)
		}
		if len(m.pressed) != 3 {
			t.Fatalf("expected 3 send_button attempts, got %d (%v)", len(m.pressed), m.pressed)
		}
	})
}

func TestContinueConvRefusesToSendWhenSidebarSelectionDoesNotSwitch(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_cur", Role: "AXButton", ID: "sidebar.conversation.c_current", Desc: "当前对话", Selected: true, Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_target", Role: "AXButton", ID: "sidebar.conversation.c_target", Desc: "目标对话", Selected: false, Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "composer", Role: "AXTextArea", Value: "", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "send_v1", Role: "AXButton", ID: "send_button", Enabled: true})

	// Simulate AXPress/AXSelected failing to change selection away from c_current.
	d := NewDriver(m)
	cur := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	d.now = func() time.Time { return cur }
	d.sleepFn = func(dur time.Duration) { cur = cur.Add(dur) }

	res, err := d.ContinueConv(context.Background(), "sidebar.conversation.c_target", "1+1=?")
	if err == nil {
		t.Fatalf("expected ContinueConv to fail when sidebar selection never switched, got res=%+v", res)
	}
	if res == nil || res.Code != 14 || !res.ConvFound {
		t.Fatalf("expected Code=14 ConvFound=true, got %+v", res)
	}
	if _, wrote := m.setValues["composer"]; wrote {
		t.Fatalf("must NOT write prompt into composer when target conversation failed to select")
	}
}

func TestDispatchDetectsNewConversationBelowPinnedTopConversation(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "new_chat_btn", Role: "AXButton", Desc: "发起新对话", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_pinned", Role: "AXButton", ID: "sidebar.conversation.c_pinned", Desc: "【完成】Gemini 桌面端 Orca 接入，已固定", Selected: true, Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_old", Role: "AXButton", ID: "sidebar.conversation.c_old", Desc: "旧对话", Selected: false, Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "composer", Role: "AXTextArea", Value: "接下来做什么？", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "send_btn", Role: "AXButton", ID: "send_button", Enabled: true})

	m.onPress = func(ref string) {
		switch ref {
		case "new_chat_btn":
			m.nodes["sb_pinned"].info.Selected = false
		case "send_btn":
			m.nodes["composer"].info.Value = "接下来做什么？"
			// New conversation is inserted BELOW the pinned conversation at index 1!
			m.nodes["sb_new"] = &fakeNode{
				parent: "mw",
				info: ax.NodeInfo{
					Ref:      "sb_new",
					Role:     "AXButton",
					ID:       "sidebar.conversation.c_brand_new",
					Desc:     "新测试对话",
					Selected: true,
					Enabled:  true,
				},
			}
			m.nodes["mw"].children = []string{"new_chat_btn", "sb_pinned", "sb_new", "sb_old", "composer", "send_btn"}
		}
	}

	d := NewDriver(m)
	cur := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	d.now = func() time.Time { return cur }
	d.sleepFn = func(dur time.Duration) { cur = cur.Add(dur) }

	res, err := d.Dispatch(context.Background(), "", "hello pinned test", false, "")
	if err != nil {
		t.Fatalf("Dispatch error: %v", err)
	}
	if res.ConvID != "sidebar.conversation.c_brand_new" {
		t.Fatalf("expected newly created conv below pinned row, got %q", res.ConvID)
	}
}

func TestSelectConversationScrollsAndFallsBackToGrandparentAXRow(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "outline", Role: "AXOutline", Enabled: true})
	m.addNode("outline", ax.NodeInfo{Ref: "row_cur", Role: "AXRow", Enabled: false})
	m.addNode("row_cur", ax.NodeInfo{Ref: "cell_cur", Role: "AXCell", Enabled: true})
	m.addNode("cell_cur", ax.NodeInfo{Ref: "sb_cur", Role: "AXButton", ID: "sidebar.conversation.c_cur", Selected: true, Enabled: true})

	m.addNode("outline", ax.NodeInfo{Ref: "row_tgt", Role: "AXRow", Enabled: false})
	m.addNode("row_tgt", ax.NodeInfo{Ref: "cell_tgt", Role: "AXCell", Enabled: true})
	m.addNode("cell_tgt", ax.NodeInfo{Ref: "sb_tgt", Role: "AXButton", ID: "sidebar.conversation.c_tgt", Selected: false, Enabled: true})

	// Simulate off-screen AXButton ignoring AXPress, while AXPress on grandparent AXRow selects it.
	m.onPress = func(ref string) {
		if ref == "row_tgt" {
			m.nodes["sb_cur"].info.Selected = false
			m.nodes["sb_tgt"].info.Selected = true
		}
	}

	d := NewDriver(m)
	cur := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	d.now = func() time.Time { return cur }
	d.sleepFn = func(dur time.Duration) { cur = cur.Add(dur) }

	found, selected := d.selectConversationStatus(context.Background(), "mw", "sidebar.conversation.c_tgt")
	if !found || !selected {
		t.Fatalf("expected grandparent AXRow selection to succeed, got found=%v selected=%v", found, selected)
	}
}

func TestDriverZeroActivateDefault(t *testing.T) {
	m := newMockTransport()
	d := NewDriver(m)
	if !d.ZeroActivate {
		t.Fatalf("expected ZeroActivate to default to true")
	}
	d.maybeActivate(context.Background(), "com.apple.Safari", 2)
	if len(m.activated) != 0 {
		t.Fatalf("expected zero Activate calls when ZeroActivate=true, got %v", m.activated)
	}

	// Explicitly opting out allows Activate (e.g., for legacy diagnostics).
	d.ZeroActivate = false
	d.maybeActivate(context.Background(), "com.apple.Safari", 2)
	if len(m.activated) != 1 || m.activated[0] != "com.apple.Safari" {
		t.Fatalf("expected Activate call when ZeroActivate=false, got %v", m.activated)
	}
}

func TestPickBestAllowButtonExcludesDenyAndPrefersAllowOnce(t *testing.T) {
	btns := []ax.NodeInfo{
		{Ref: "b_deny", Role: "AXButton", Title: "不允许", Enabled: true},
		{Ref: "b_always", Role: "AXButton", Title: "始终允许", Enabled: true},
		{Ref: "b_once", Role: "AXButton", Title: "允许一次", Enabled: true},
	}
	if isAllowNode(btns[0]) {
		t.Fatal("isAllowNode MUST NOT match 不允许")
	}
	if isAllowNode(ax.NodeInfo{Ref: "b_en_deny", Role: "AXButton", Title: "Don't Allow", Enabled: true}) {
		t.Fatal("isAllowNode MUST NOT match Don't Allow")
	}
	got, ok := pickBestAllowButton(btns)
	if !ok || got.Ref != "b_once" {
		t.Fatalf("expected 允许一次 (b_once) to be picked, got ok=%v ref=%q", ok, got.Ref)
	}
}

func TestEnsureGeminiRunningNeverLaunchesDuplicateWhenAlreadyRunning(t *testing.T) {
	m := newMockTransport()
	m.windows = nil // running Gemini process currently has no window
	d := newFastDriver(m)

	_, _, err := d.ensureGeminiRunning(context.Background(), 500*time.Millisecond)
	if err == nil {
		t.Fatal("expected error when running Gemini has no open window")
	}
	if len(m.launched) != 0 {
		t.Fatalf("ensureGeminiRunning MUST NOT call Launch when Gemini is already running, got %v", m.launched)
	}
}

func TestSelectConversationDetachedOffscreenParentResolvedTopDown(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_pane", Role: "AXGroup", Enabled: false})
	m.addNode("sb_pane", ax.NodeInfo{Ref: "sb_toggle", Role: "AXButton", ID: "sidebar_toggle", Enabled: true})
	m.addNode("sb_pane", ax.NodeInfo{Ref: "scroll_area", Role: "AXScrollArea", Enabled: false})
	m.addNode("scroll_area", ax.NodeInfo{Ref: "outline", Role: "AXOutline", Enabled: true})

	m.addNode("outline", ax.NodeInfo{Ref: "row_cur", Role: "AXRow", Subrole: "AXOutlineRow", Enabled: false})
	m.addNode("row_cur", ax.NodeInfo{Ref: "cell_cur", Role: "AXCell", Enabled: true})
	m.addNode("cell_cur", ax.NodeInfo{Ref: "sb_cur", Role: "AXButton", ID: "sidebar.conversation.c_cur", Selected: true, Enabled: true})

	m.addNode("outline", ax.NodeInfo{Ref: "row_old", Role: "AXRow", Subrole: "AXOutlineRow", Enabled: false})
	m.addNode("row_old", ax.NodeInfo{Ref: "cell_old", Role: "AXCell", Enabled: true})
	m.addNode("cell_old", ax.NodeInfo{Ref: "sb_old", Role: "AXButton", ID: "sidebar.conversation.c_old", Selected: false, Enabled: true})
	// Simulate Gemini.app's off-screen NSOutlineView virtualization: AXButton.AXParent == nil,
	// while top-down AXOutline -> AXRow -> AXCell -> AXButton still contains sb_old.
	m.nodes["sb_old"].parent = ""

	inViewport := false
	scrolledRow := false
	m.onAction = func(ref, action string) {
		if ref == "row_old" && action == "AXScrollToVisible" {
			scrolledRow = true
			inViewport = true
			m.nodes["sb_old"].parent = "cell_old"
		}
		if ref == "sb_old" && action == "AXPress" && inViewport {
			m.nodes["sb_cur"].info.Selected = false
			m.nodes["sb_old"].info.Selected = true
		}
	}

	d := NewDriver(m)
	cur := time.Date(2026, 12, 28, 0, 30, 0, 0, time.UTC)
	d.now = func() time.Time { return cur }
	d.sleepFn = func(dur time.Duration) { cur = cur.Add(dur) }

	found, selected, diag := d.selectConversationDetailed(context.Background(), "mw", "sidebar.conversation.c_old")
	if !found || !selected {
		t.Fatalf("expected top-down AXRow scroll to select detached off-screen conv, got found=%v selected=%v diag=%q", found, selected, diag)
	}
	if !scrolledRow {
		t.Fatalf("expected AXScrollToVisible to be called on top-down resolved row_old")
	}
}

func TestSelectConversationProgressiveScrollbarPagingMaterializesOffscreenRow(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_pane", Role: "AXGroup", Enabled: false})
	m.addNode("sb_pane", ax.NodeInfo{Ref: "sb_toggle", Role: "AXButton", ID: "sidebar_toggle", Enabled: true})
	m.addNode("sb_pane", ax.NodeInfo{Ref: "scroll_area", Role: "AXScrollArea", Enabled: false})
	m.addNode("scroll_area", ax.NodeInfo{Ref: "outline", Role: "AXOutline", Enabled: true})
	m.addNode("scroll_area", ax.NodeInfo{Ref: "scrollbar", Role: "AXScrollBar", Enabled: true})
	m.addNode("scrollbar", ax.NodeInfo{Ref: "page_down", Role: "AXButton", Subrole: "AXIncrementPage", Enabled: true})

	m.addNode("outline", ax.NodeInfo{Ref: "row_cur", Role: "AXRow", Subrole: "AXOutlineRow", Enabled: false})
	m.addNode("row_cur", ax.NodeInfo{Ref: "cell_cur", Role: "AXCell", Enabled: true})
	m.addNode("cell_cur", ax.NodeInfo{Ref: "sb_cur", Role: "AXButton", ID: "sidebar.conversation.c_cur", Selected: true, Enabled: true})

	m.addNode("outline", ax.NodeInfo{Ref: "row_old", Role: "AXRow", Subrole: "AXOutlineRow", Enabled: false})
	m.addNode("row_old", ax.NodeInfo{Ref: "cell_old", Role: "AXCell", Enabled: true})
	m.addNode("cell_old", ax.NodeInfo{Ref: "sb_old", Role: "AXButton", ID: "sidebar.conversation.c_old", Selected: false, Enabled: true})
	m.nodes["sb_old"].parent = ""

	pagePresses := 0
	m.onAction = func(ref, action string) {
		if ref == "page_down" && action == "AXPress" {
			pagePresses++
			if pagePresses >= 2 {
				m.nodes["sb_old"].parent = "cell_old"
			}
		}
		if ref == "sb_old" && action == "AXPress" && m.nodes["sb_old"].parent == "cell_old" {
			m.nodes["sb_cur"].info.Selected = false
			m.nodes["sb_old"].info.Selected = true
		}
	}

	d := NewDriver(m)
	cur := time.Date(2026, 12, 28, 0, 30, 0, 0, time.UTC)
	d.now = func() time.Time { return cur }
	d.sleepFn = func(dur time.Duration) { cur = cur.Add(dur) }

	found, selected, diag := d.selectConversationDetailed(context.Background(), "mw", "sidebar.conversation.c_old")
	if !found || !selected {
		t.Fatalf("expected scrollbar paging to materialize and select row, got found=%v selected=%v diag=%q", found, selected, diag)
	}
	if pagePresses < 2 {
		t.Fatalf("expected at least 2 AXIncrementPage presses, got %d", pagePresses)
	}
}

func TestSelectConversationProgressiveScrollFindsInitiallyVirtualizedConversation(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_pane", Role: "AXGroup", Enabled: false})
	m.addNode("sb_pane", ax.NodeInfo{Ref: "sb_toggle", Role: "AXButton", ID: "sidebar_toggle", Enabled: true})
	m.addNode("sb_pane", ax.NodeInfo{Ref: "scroll_area", Role: "AXScrollArea", Enabled: false})
	m.addNode("scroll_area", ax.NodeInfo{Ref: "outline", Role: "AXOutline", Enabled: true})
	m.addNode("scroll_area", ax.NodeInfo{Ref: "scrollbar", Role: "AXScrollBar", Enabled: true})
	m.addNode("scrollbar", ax.NodeInfo{Ref: "page_down", Role: "AXButton", Subrole: "AXIncrementPage", Enabled: true})

	m.addNode("outline", ax.NodeInfo{Ref: "row_cur", Role: "AXRow", Subrole: "AXOutlineRow", Enabled: false})
	m.addNode("row_cur", ax.NodeInfo{Ref: "cell_cur", Role: "AXCell", Enabled: true})
	m.addNode("cell_cur", ax.NodeInfo{Ref: "sb_cur", Role: "AXButton", ID: "sidebar.conversation.c_cur", Selected: true, Enabled: true})

	// Trailing unmaterialized placeholder row (no AXButton child yet).
	m.addNode("outline", ax.NodeInfo{Ref: "row_deep", Role: "AXRow", Subrole: "AXOutlineRow", Enabled: false})
	m.addNode("row_deep", ax.NodeInfo{Ref: "cell_deep", Role: "AXCell", Enabled: true})

	scrolled := 0
	m.onAction = func(ref, action string) {
		if (ref == "page_down" && action == "AXPress") || (ref == "row_deep" && action == "AXScrollToVisible") {
			scrolled++
			if _, exists := m.nodes["sb_deep"]; !exists {
				m.addNode("cell_deep", ax.NodeInfo{Ref: "sb_deep", Role: "AXButton", ID: "sidebar.conversation.c_deep", Selected: false, Enabled: true})
			}
		}
		if ref == "sb_deep" && action == "AXPress" {
			m.nodes["sb_cur"].info.Selected = false
			m.nodes["sb_deep"].info.Selected = true
		}
	}

	d := NewDriver(m)
	cur := time.Date(2026, 12, 28, 0, 30, 0, 0, time.UTC)
	d.now = func() time.Time { return cur }
	d.sleepFn = func(dur time.Duration) { cur = cur.Add(dur) }

	found, selected, diag := d.selectConversationDetailed(context.Background(), "mw", "sidebar.conversation.c_deep")
	if !found || !selected {
		t.Fatalf("expected progressive scroll to discover and select virtualized conv, got found=%v selected=%v diag=%q", found, selected, diag)
	}
	if scrolled == 0 {
		t.Fatalf("expected progressive scroll action to be invoked")
	}
}

func TestSelectConversationFailureReturnsRichDiagnosticsWithoutPromptLeak(t *testing.T) {
	m := newMockTransport()
	m.windows = []string{"mw"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "sb_pane", Role: "AXGroup", Enabled: false})
	m.addNode("sb_pane", ax.NodeInfo{Ref: "sb_toggle", Role: "AXButton", ID: "sidebar_toggle", Enabled: true})
	m.addNode("sb_pane", ax.NodeInfo{Ref: "scroll_area", Role: "AXScrollArea", Enabled: false})
	m.addNode("scroll_area", ax.NodeInfo{Ref: "outline", Role: "AXOutline", Enabled: true})

	m.addNode("outline", ax.NodeInfo{Ref: "row_cur", Role: "AXRow", Subrole: "AXOutlineRow", Enabled: false})
	m.addNode("row_cur", ax.NodeInfo{Ref: "cell_cur", Role: "AXCell", Enabled: true})
	m.addNode("cell_cur", ax.NodeInfo{Ref: "sb_cur", Role: "AXButton", ID: "sidebar.conversation.c_cur", Selected: true, Enabled: true})

	m.addNode("outline", ax.NodeInfo{Ref: "row_stuck", Role: "AXRow", Subrole: "AXOutlineRow", Enabled: false})
	m.addNode("row_stuck", ax.NodeInfo{Ref: "cell_stuck", Role: "AXCell", Enabled: true})
	m.addNode("cell_stuck", ax.NodeInfo{Ref: "sb_stuck", Role: "AXButton", ID: "sidebar.conversation.c_stuck", Selected: false, Enabled: true})
	m.nodes["sb_stuck"].parent = ""

	// Composer exists, so we can verify no prompt is leaked when switching fails.
	m.addNode("mw", ax.NodeInfo{Ref: "composer", Role: "AXTextArea", ID: "prompt_composer", Enabled: true})

	d := NewDriver(m)
	cur := time.Date(2026, 12, 28, 0, 30, 0, 0, time.UTC)
	d.now = func() time.Time { return cur }
	d.sleepFn = func(dur time.Duration) { cur = cur.Add(dur) }

	res, err := d.ContinueConv(context.Background(), "sidebar.conversation.c_stuck", "must not leak")
	if err == nil || res == nil || res.Code != 14 || !res.ConvFound {
		t.Fatalf("expected code 14 failure with ConvFound=true, got res=%+v err=%v", res, err)
	}
	for _, want := range []string{
		"failed to switch to target conversation in sidebar",
		"conv_idx=1/2",
		"outline_row=1/2",
		"parent_attached=false",
		"ancestors=top_down",
		"tried=[",
	} {
		if !strings.Contains(res.Error, want) {
			t.Fatalf("expected diagnostic %q in error, got: %q", want, res.Error)
		}
	}
	if _, leaked := m.setValues["composer"]; leaked {
		t.Fatalf("prompt must NOT be written into composer when sidebar switch fails")
	}
}

func TestListModelsExcludesSidebarConversationsAndNewChatButton(t *testing.T) {
	m := newMockTransport()
	// Two windows: primary window + a secondary Gemini window containing a sidebar AXOutline
	// with conversation titles that include "Gemini" / "Pro", plus the real model popover.
	m.windows = []string{"mw", "win2"}
	m.addNode("", ax.NodeInfo{Ref: "mw", Role: "AXWindow", Enabled: true})
	m.addNode("mw", ax.NodeInfo{Ref: "toolbar", Role: "AXGroup", Enabled: true})
	m.addNode("toolbar", ax.NodeInfo{Ref: "model_sel", Role: "AXButton", ID: "tab_stop_model_selector", Desc: "Neon，选择模型", Enabled: true})

	m.addNode("", ax.NodeInfo{Ref: "win2", Role: "AXWindow", Enabled: true})
	m.addNode("win2", ax.NodeInfo{Ref: "new_chat_btn", Role: "AXButton", Desc: "Gemini", Help: "发起新对话", Enabled: true})
	m.addNode("win2", ax.NodeInfo{Ref: "sb_outline", Role: "AXOutline", Enabled: true})
	m.addNode("sb_outline", ax.NodeInfo{Ref: "sb_row1", Role: "AXRow", Enabled: false})
	m.addNode("sb_row1", ax.NodeInfo{Ref: "sb_c1", Role: "AXButton", ID: "sidebar.conversation.c_1", Desc: "【完成】Gemini 桌面端 Orca 接入，已固定", Enabled: true})
	m.addNode("sb_outline", ax.NodeInfo{Ref: "sb_row2", Role: "AXRow", Enabled: false})
	m.addNode("sb_row2", ax.NodeInfo{Ref: "sb_c2", Role: "AXButton", ID: "sidebar.conversation.c_2", Desc: "AI Pro家庭组共享额度", Enabled: true})

	m.onPress = func(ref string) {
		if ref == "model_sel" {
			m.addNode("toolbar", ax.NodeInfo{Ref: "pop", Role: "AXPopover", Enabled: true})
			m.addNode("pop", ax.NodeInfo{Ref: "m_helium", Role: "AXButton", Desc: "日常帮助、Helium", Enabled: true})
			m.addNode("pop", ax.NodeInfo{Ref: "m_neon", Role: "AXButton", Desc: "更深入的分析、Neon", Enabled: true})
			m.addNode("pop", ax.NodeInfo{Ref: "m_carbon", Role: "AXButton", Desc: "代码和复杂工作、Carbon", Enabled: true})
		}
	}

	d := newFastDriver(m)
	res, err := d.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(res.Models) != 3 {
		t.Fatalf("expected exactly 3 real models (no sidebar conversations or Gemini button), got %d: %+v", len(res.Models), res.Models)
	}
	for _, mod := range res.Models {
		if strings.Contains(mod.Name, "Orca") || strings.Contains(mod.Name, "家庭组") || mod.Name == "Gemini" {
			t.Fatalf("polluted non-model item leaked into ListModels: %+v", mod)
		}
	}
}
