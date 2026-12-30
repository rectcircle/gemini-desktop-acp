package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gemini-desktop-acp-config-ui/internal/cfgstore"
)

const (
	takeoverBarWidth         = 348
	takeoverBarHeight        = 56
	veilPillWidth            = 388
	veilPillHeight           = 54
	takeoverRejectCopy       = "用户已暂停接管，请手动恢复"
	defaultAutoResumeSecUI   = 5
	overlayHideMissThreshold = 2
)

// overlaySyncOp describes the exact minimal native window mutation required on a sync tick.
// Using an explicit state machine prevents redundant ShowInactive()/SetBounds()/Hide() calls
// every 150ms (which previously re-ordered veilWin in front of veilPillWin on every tick,
// causing visible banner flickering).
type overlaySyncOp uint8

const (
	overlayOpNoop overlaySyncOp = iota
	overlayOpHide
	overlayOpShowNew
	overlayOpShowExisting
	overlayOpMoveOnly
)

func computeOverlaySyncOp(
	currentlyShowing bool,
	hasWindow bool,
	prevBounds TakeoverBounds,
	wantByState bool,
	queryOK bool,
	nextBounds TakeoverBounds,
	missCount int,
) (op overlaySyncOp, nextShowing bool, nextMissCount int) {
	if !wantByState {
		// Explicit state exit (idle/paused) hides immediately with zero debounce.
		if currentlyShowing {
			return overlayOpHide, false, 0
		}
		return overlayOpNoop, false, 0
	}
	if !queryOK {
		// State still expects overlay, but CGWindowList transiently reported not frontmost/visible.
		// Debounce by overlayHideMissThreshold ticks to absorb single-tick AX/popover glitches.
		if !currentlyShowing {
			return overlayOpNoop, false, 0
		}
		nextMiss := missCount + 1
		if nextMiss < overlayHideMissThreshold {
			return overlayOpNoop, true, nextMiss
		}
		return overlayOpHide, false, 0
	}

	// State wants overlay and Gemini is visible+frontmost.
	if !hasWindow {
		return overlayOpShowNew, true, 0
	}
	if !currentlyShowing {
		return overlayOpShowExisting, true, 0
	}
	if prevBounds != nextBounds {
		// Already visible: update geometry ONLY without calling ShowInactive(), so
		// veilWin NEVER jumps in front of veilPillWin in Z-order.
		return overlayOpMoveOnly, true, 0
	}
	// Already visible at exact same bounds: complete no-op (zero AppKit calls, zero flicker).
	return overlayOpNoop, true, 0
}

// TakeoverBounds matches internal/takeover.WindowBounds.
type TakeoverBounds struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// TakeoverSnapshot matches internal/takeover.Snapshot stored in takeover.json.
type TakeoverSnapshot struct {
	State            string          `json:"state"`
	ActiveTasks      int             `json:"active_tasks"`
	TargetPID        int             `json:"target_pid,omitempty"`
	TargetBounds     *TakeoverBounds `json:"target_bounds,omitempty"`
	AutoPauseEnabled bool            `json:"auto_pause_enabled"`
	AutoResumeSec    int             `json:"auto_resume_sec"`
	AutoResumeAtMs   int64           `json:"auto_resume_at_ms,omitempty"`
	Reason           string          `json:"reason,omitempty"`
	UpdatedAtMs      int64           `json:"updated_at_ms"`
	BarVisible       bool            `json:"bar_visible"`
	VeilActive       bool            `json:"veil_active"`
}

// SpaceProbeReport captures the empirical macOS SkyLight/CGS private Space API probe result.
type SpaceProbeReport struct {
	MacOSVersion       string          `json:"macos_version"`
	FrameworkLoaded    bool            `json:"framework_loaded"`
	Symbols            map[string]bool `json:"symbols,omitempty"`
	ConnectionID       int             `json:"connection_id"`
	ActiveSpaceID      uint64          `json:"active_space_id"`
	CanDetectSameSpace bool            `json:"can_detect_same_space"`
	CanCreateSpace     bool            `json:"can_create_space"`
	CanMoveWindow      bool            `json:"can_move_window"`
	Degraded           bool            `json:"degraded"`
	DegradeReason      string          `json:"degrade_reason,omitempty"`
	GuideSteps         []string        `json:"guide_steps,omitempty"`
}

var takeoverStateEvent = mygo.NewEvent[TakeoverSnapshot]("takeover-state")

// TakeoverOverlayManager manages the click-blocking overlay over the controlled
// Gemini.app window and the always-on-top, cross-Space floating pause bar.
type TakeoverOverlayManager struct {
	mu              sync.Mutex
	syncMu          sync.Mutex
	configPath      string
	mainWin         *mygo.Window
	barWin          *mygo.Window
	barEnabled      bool
	barShowing      bool
	barBounds       TakeoverBounds
	barLastState    string
	barMissCount    int
	veilWin         *mygo.Window
	veilPillWin     *mygo.Window
	veilShowing     bool
	veilBounds      TakeoverBounds
	veilMissCount   int
	snap            TakeoverSnapshot
	watchCancel     context.CancelFunc
	veilTapCount    int
	isChatActiveFn  func() bool
	queryGeminiFn   func(targetPID int) (rect syncRect, visible bool, frontmost bool)

	barStatusSig *ui.Signal[string]
	barSubSig    *ui.Signal[string]
	barBtnSig    *ui.Signal[string]
}

func NewTakeoverOverlayManager(configPath string) *TakeoverOverlayManager {
	cfg, _, _ := cfgstore.Load(configPath)
	m := &TakeoverOverlayManager{
		configPath:    configPath,
		queryGeminiFn: queryVisibleGeminiWindow,
		snap: TakeoverSnapshot{
			State:            "idle",
			AutoPauseEnabled: cfg.AutoPauseEnabled(),
			AutoResumeSec:    cfg.AutoPauseResumeSec,
			// UpdatedAtMs starts at 0 so syncFromDisk() always adopts persisted state
			// from takeover.json (e.g. paused_manual saved before Config UI launched).
			UpdatedAtMs: 0,
		},
	}
	if m.snap.AutoResumeSec <= 0 {
		m.snap.AutoResumeSec = defaultAutoResumeSecUI
	}
	m.syncFromDisk()
	return m
}

// SetChatActiveFn registers a callback reporting whether the built-in Chat Test
// tab is actively running a turn. The controlled veil must never intercept clicks
// while the user is testing or interacting in Chat Test.
func (m *TakeoverOverlayManager) SetChatActiveFn(fn func() bool) {
	m.mu.Lock()
	m.isChatActiveFn = fn
	m.mu.Unlock()
}

func (m *TakeoverOverlayManager) AttachMainWindow(w *mygo.Window) {
	m.mu.Lock()
	m.mainWin = w
	m.mu.Unlock()
	// Start watcher in background instead of synchronously probing CGWindowList on startup.
	m.startWatcher()
}

func (m *TakeoverOverlayManager) stateFilePath() string {
	cfg, _, _ := cfgstore.Load(m.configPath)
	stateDir := cfgstore.ExpandHome(cfg.StateDir)
	if strings.TrimSpace(stateDir) == "" {
		stateDir = filepath.Join(cfgstore.ShareDir(), "state")
	}
	return filepath.Join(stateDir, "takeover.json")
}

func (m *TakeoverOverlayManager) syncFromDisk() bool {
	p := m.stateFilePath()
	data, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	var disk TakeoverSnapshot
	if err := json.Unmarshal(data, &disk); err != nil {
		return false
	}
	if disk.State == "" {
		disk.State = "idle"
	}
	if disk.AutoResumeSec <= 0 {
		disk.AutoResumeSec = defaultAutoResumeSecUI
	}
	m.mu.Lock()
	changed := disk.UpdatedAtMs > m.snap.UpdatedAtMs || disk.State != m.snap.State
	if disk.UpdatedAtMs >= m.snap.UpdatedAtMs {
		barVis := m.barWin != nil
		veilAct := disk.State == "controlled"
		disk.BarVisible = barVis
		disk.VeilActive = veilAct
		m.snap = disk
	}
	m.mu.Unlock()
	return changed
}

func (m *TakeoverOverlayManager) writeDiskLocked() {
	p := m.stateFilePath()
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(m.snap, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".takeover-*.json.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	_ = tmp.Chmod(0o600)
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, p); err != nil {
		_ = os.Remove(tmpPath)
	}
}

func (m *TakeoverOverlayManager) Snapshot() TakeoverSnapshot {
	m.syncFromDisk()
	m.mu.Lock()
	snap := m.snap
	snap.BarVisible = m.barEnabled
	snap.VeilActive = snap.State == "controlled"
	m.mu.Unlock()
	return snap
}

func (m *TakeoverOverlayManager) emitState() {
	m.mu.Lock()
	mainWin := m.mainWin
	snap := m.snap
	snap.BarVisible = m.barEnabled
	snap.VeilActive = snap.State == "controlled"
	m.mu.Unlock()
	if mainWin != nil {
		_ = takeoverStateEvent.Emit(mainWin, snap)
	}
}

func barCopyForState(state string) (statusLabel, subLabel, btnLabel string) {
	switch state {
	case "controlled":
		return "自动接管中", "跟随 Gemini 窗口显隐 · 不抢焦点", "暂停接管"
	case "paused_manual":
		return "已手动暂停", takeoverRejectCopy, "恢复接管"
	case "paused_auto_idle":
		return "活跃临时暂停", takeoverRejectCopy, "恢复接管"
	default:
		return "空闲待命", "跟随 Gemini 窗口显隐 · 不抢焦点", "暂停接管"
	}
}

// computeTakeoverBarAnchor positions the floating pause/resume bar centered above
// the live Gemini window. When Gemini is near the top edge or in fullscreen (no room above),
// it docks safely inside the top area below the titlebar/menubar (Y + 44) so it stays
// visible without colliding with macOS menu bar or window chrome.
func computeTakeoverBarAnchor(gemini syncRect) (x, y int) {
	x = gemini.X + (gemini.Width-takeoverBarWidth)/2
	if x < 12 {
		x = 12
	}
	y = gemini.Y - takeoverBarHeight - 10
	if y < 28 {
		y = gemini.Y + 44
	}
	return x, y
}

func (m *TakeoverOverlayManager) refreshBarSignals() {
	m.mu.Lock()
	bar := m.barWin
	st := m.snap.State
	statusSig := m.barStatusSig
	subSig := m.barSubSig
	btnSig := m.barBtnSig
	m.mu.Unlock()

	if bar == nil || statusSig == nil || subSig == nil || btnSig == nil {
		return
	}
	statusLabel, subLabel, btnLabel := barCopyForState(st)
	bar.Update(func() {
		statusSig.Set(statusLabel)
		subSig.Set(subLabel)
		btnSig.Set(btnLabel)
	})
}

// resolveBarBounds determines whether the pause/resume floating bar should be visible
// right now and where to anchor it. The bar is NEVER globally visible: it ONLY appears
// when Gemini is the active foreground window on the current Space, and hides immediately
// whenever the user switches to another app (e.g. Orca or any fullscreen window).
func (m *TakeoverOverlayManager) resolveBarBounds(snap TakeoverSnapshot) (TakeoverBounds, bool) {
	// Never show the top floating bar while the controlled veil is active — the veil
	// itself already displays the "暂停接管" control in the center (avoid duplicate UI).
	if snap.State == "controlled" && snap.ActiveTasks > 0 {
		return TakeoverBounds{}, false
	}

	m.mu.Lock()
	enabled := m.barEnabled
	queryFn := m.queryGeminiFn
	m.mu.Unlock()

	paused := snap.State == "paused_manual" || snap.State == "paused_auto_idle"
	wantBar := enabled || paused
	if !wantBar || queryFn == nil {
		return TakeoverBounds{}, false
	}
	rect, visible, frontmost := queryFn(snap.TargetPID)
	if !visible || !frontmost || rect.Width < 200 || rect.Height < 150 {
		return TakeoverBounds{}, false
	}
	x, y := computeTakeoverBarAnchor(rect)
	return TakeoverBounds{
		X:      x,
		Y:      y,
		Width:  takeoverBarWidth,
		Height: takeoverBarHeight,
	}, true
}

func (m *TakeoverOverlayManager) syncBarWindow() {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()

	m.mu.Lock()
	snap := m.snap
	bar := m.barWin
	mainWin := m.mainWin
	barShowing := m.barShowing
	barBounds := m.barBounds
	barLastState := m.barLastState
	barMissCount := m.barMissCount
	enabled := m.barEnabled
	m.mu.Unlock()

	if mainWin == nil || mainWin.IsDestroyed() {
		return
	}

	paused := snap.State == "paused_manual" || snap.State == "paused_auto_idle"
	wantByState := (enabled || paused) && !(snap.State == "controlled" && snap.ActiveTasks > 0)
	var b TakeoverBounds
	var queryOK bool
	if wantByState {
		b, queryOK = m.resolveBarBounds(snap)
	}

	op, nextShowing, nextMiss := computeOverlaySyncOp(barShowing, bar != nil, barBounds, wantByState, queryOK, b, barMissCount)
	switch op {
	case overlayOpNoop:
		m.mu.Lock()
		m.barMissCount = nextMiss
		m.mu.Unlock()
		if nextShowing && bar != nil && barLastState != snap.State {
			m.refreshBarSignals()
			m.mu.Lock()
			m.barLastState = snap.State
			m.mu.Unlock()
		}
		return
	case overlayOpHide:
		if bar != nil {
			bar.Hide()
		}
		m.mu.Lock()
		m.barShowing = false
		m.barMissCount = 0
		m.mu.Unlock()
		return
	case overlayOpShowNew:
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:        "接管控制",
			Width:        b.Width,
			Height:       b.Height,
			MinWidth:     takeoverBarWidth,
			MaxWidth:     takeoverBarWidth,
			MinHeight:    takeoverBarHeight,
			MaxHeight:    takeoverBarHeight,
			X:            b.X,
			Y:            b.Y,
			Frameless:    true,
			DisableFocus: true,
			AlwaysOnTop:  true,
			SkipTaskbar:  true,
			Panel:        true,
			Content: ui.View(func() {
				m.mu.Lock()
				st := m.snap.State
				statusSig := m.barStatusSig
				subSig := m.barSubSig
				btnSig := m.barBtnSig
				if statusSig == nil {
					statusLabel, subLabel, btnLabel := barCopyForState(st)
					statusSig = ui.NewSignal(statusLabel)
					subSig = ui.NewSignal(subLabel)
					btnSig = ui.NewSignal(btnLabel)
					m.barStatusSig = statusSig
					m.barSubSig = subSig
					m.barBtnSig = btnSig
				}
				m.mu.Unlock()
				m.renderFloatingBar(statusSig, subSig, btnSig)
			}),
		})
		// Strictly scoped to Gemini's active window/Space (NO SetVisibleOnAllWorkspaces).
		w.OnClosed(func() {
			m.mu.Lock()
			if m.barWin == w {
				m.barWin = nil
				m.barShowing = false
				m.barBounds = TakeoverBounds{}
				m.barLastState = ""
				m.barMissCount = 0
				m.barStatusSig = nil
				m.barSubSig = nil
				m.barBtnSig = nil
			}
			m.mu.Unlock()
			m.emitState()
		})

		m.mu.Lock()
		m.barWin = w
		m.barShowing = true
		m.barBounds = b
		m.barLastState = snap.State
		m.barMissCount = 0
		m.mu.Unlock()
		return
	case overlayOpMoveOnly:
		if barLastState != snap.State {
			m.refreshBarSignals()
		}
		bar.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height})
		m.mu.Lock()
		m.barShowing = true
		m.barBounds = b
		m.barLastState = snap.State
		m.barMissCount = 0
		m.mu.Unlock()
		return
	case overlayOpShowExisting:
		if barLastState != snap.State {
			m.refreshBarSignals()
		}
		if barBounds != b {
			bar.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height})
		}
		bar.ShowInactive()
		m.mu.Lock()
		m.barShowing = true
		m.barBounds = b
		m.barLastState = snap.State
		m.barMissCount = 0
		m.mu.Unlock()
		return
	}
}

// OpenBar enables the Gemini-anchored floating pause/resume bar (shown whenever Gemini is foreground).
func (m *TakeoverOverlayManager) OpenBar() TakeoverSnapshot {
	m.mu.Lock()
	m.barEnabled = true
	m.mu.Unlock()

	m.syncBarWindow()
	m.syncVeilWindow()
	m.emitState()
	return m.Snapshot()
}

// CloseAll closes both the floating pause bar and the click-blocking overlay window.
func (m *TakeoverOverlayManager) CloseAll() {
	m.mu.Lock()
	bar := m.barWin
	veil := m.veilWin
	pill := m.veilPillWin
	cancel := m.watchCancel
	m.barWin = nil
	m.barEnabled = false
	m.barShowing = false
	m.barBounds = TakeoverBounds{}
	m.barLastState = ""
	m.barMissCount = 0
	m.veilWin = nil
	m.veilPillWin = nil
	m.veilShowing = false
	m.veilBounds = TakeoverBounds{}
	m.veilMissCount = 0
	m.watchCancel = nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if pill != nil {
		pill.SetIgnoreMouseEvents(true)
		pill.Close()
	}
	if veil != nil {
		veil.SetIgnoreMouseEvents(true)
		veil.Close()
	}
	if bar != nil {
		bar.Close()
	}
}

// resolveControlledVeilBounds decides whether the controlled overlay should be shown
// and returns the exact on-screen foreground Gemini window bounds.
// Rules:
//  1. Active whenever state == "controlled" && active_tasks > 0 (applies consistently
//     to all automation sources, including Orca and Chat Test).
//  2. Only shown when Gemini is genuinely the frontmost window on the current Space
//     with valid on-screen bounds (never blocks Config UI / Orca / background apps).
func (m *TakeoverOverlayManager) resolveControlledVeilBounds(snap TakeoverSnapshot) (TakeoverBounds, bool) {
	if snap.State != "controlled" || snap.ActiveTasks <= 0 {
		return TakeoverBounds{}, false
	}
	m.mu.Lock()
	queryFn := m.queryGeminiFn
	m.mu.Unlock()

	if queryFn == nil {
		return TakeoverBounds{}, false
	}
	rect, visible, isForeground := queryFn(snap.TargetPID)
	if !visible || !isForeground || rect.Width < 200 || rect.Height < 150 {
		return TakeoverBounds{}, false
	}
	return TakeoverBounds{
		X:      rect.X,
		Y:      rect.Y,
		Width:  rect.Width,
		Height: rect.Height,
	}, true
}

func (m *TakeoverOverlayManager) syncVeilWindow() {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()

	m.mu.Lock()
	snap := m.snap
	veil := m.veilWin
	pill := m.veilPillWin
	veilShowing := m.veilShowing
	veilBounds := m.veilBounds
	veilMissCount := m.veilMissCount
	m.mu.Unlock()

	wantByState := snap.State == "controlled" && snap.ActiveTasks > 0
	var b TakeoverBounds
	var queryOK bool
	if wantByState {
		b, queryOK = m.resolveControlledVeilBounds(snap)
	}

	hasWindows := veil != nil && pill != nil
	op, _, nextMiss := computeOverlaySyncOp(veilShowing, hasWindows, veilBounds, wantByState, queryOK, b, veilMissCount)
	switch op {
	case overlayOpNoop:
		m.mu.Lock()
		m.veilMissCount = nextMiss
		m.mu.Unlock()
		return
	case overlayOpHide:
		if pill != nil {
			pill.SetIgnoreMouseEvents(true)
			pill.Hide()
		}
		if veil != nil {
			veil.SetIgnoreMouseEvents(true)
			veil.Hide()
		}
		m.mu.Lock()
		m.veilShowing = false
		m.veilMissCount = 0
		m.mu.Unlock()
		return
	}

	pillX := b.X + (b.Width-veilPillWidth)/2
	pillY := b.Y + (b.Height-veilPillHeight)/2

	switch op {
	case overlayOpMoveOnly:
		// Already visible at previous bounds: ONLY reposition without calling ShowInactive()
		// or SetOpacity() so veilWin never jumps ahead of veilPillWin in Z-order.
		veil.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height})
		pill.SetBounds(mygo.Rectangle{X: pillX, Y: pillY, Width: veilPillWidth, Height: veilPillHeight})
		m.mu.Lock()
		m.veilShowing = true
		m.veilBounds = b
		m.veilMissCount = 0
		m.mu.Unlock()
		return

	case overlayOpShowExisting:
		// Transitioning hidden -> visible: update bounds if changed, then order veil first
		// and pill second ONCE so pill sits cleanly on top of veil with zero repeated swaps.
		if veilBounds != b {
			veil.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height})
			pill.SetBounds(mygo.Rectangle{X: pillX, Y: pillY, Width: veilPillWidth, Height: veilPillHeight})
		}
		veil.SetIgnoreMouseEvents(false)
		veil.ShowInactive()
		pill.SetIgnoreMouseEvents(false)
		pill.ShowInactive()
		m.mu.Lock()
		m.veilShowing = true
		m.veilBounds = b
		m.veilMissCount = 0
		m.mu.Unlock()
		return

	case overlayOpShowNew:
		if veil == nil {
			v := mygo.NewWindow(mygo.WindowOptions{
				Title:        "受控保护层",
				X:            b.X,
				Y:            b.Y,
				Width:        b.Width,
				Height:       b.Height,
				Frameless:    true,
				DisableFocus: true,
				AlwaysOnTop:  true,
				SkipTaskbar:  true,
				Panel:        true,
				Transparent:  true,
				Vibrancy:     mygo.VibrancyGlass,
				Content:      ui.View(func() { m.renderVeil() }),
			})
			v.SetOpacity(0.45)
			v.SetIgnoreMouseEvents(false)
			v.OnClosed(func() {
				m.mu.Lock()
				if m.veilWin == v {
					m.veilWin = nil
					m.veilShowing = false
					m.veilBounds = TakeoverBounds{}
					m.veilMissCount = 0
				}
				m.mu.Unlock()
			})
			m.mu.Lock()
			m.veilWin = v
			m.mu.Unlock()
		} else {
			if veilBounds != b {
				veil.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height})
			}
			veil.SetIgnoreMouseEvents(false)
			veil.ShowInactive()
		}

		// Separate 100% opaque floating pill centered over the translucent veil so
		// the prompt text and "暂停接管" button stay razor-sharp with zero bleed-through.
		if pill == nil {
			p := mygo.NewWindow(mygo.WindowOptions{
				Title:        "受控提示",
				X:            pillX,
				Y:            pillY,
				Width:        veilPillWidth,
				Height:       veilPillHeight,
				MinWidth:     veilPillWidth,
				MaxWidth:     veilPillWidth,
				MinHeight:    veilPillHeight,
				MaxHeight:    veilPillHeight,
				Frameless:    true,
				DisableFocus: true,
				AlwaysOnTop:  true,
				SkipTaskbar:  true,
				Panel:        true,
				Content:      ui.View(func() { m.renderVeilPill() }),
			})
			p.SetOpacity(1.0)
			p.SetIgnoreMouseEvents(false)
			p.OnClosed(func() {
				m.mu.Lock()
				if m.veilPillWin == p {
					m.veilPillWin = nil
					m.veilShowing = false
					m.veilBounds = TakeoverBounds{}
					m.veilMissCount = 0
				}
				m.mu.Unlock()
			})
			m.mu.Lock()
			m.veilPillWin = p
			m.mu.Unlock()
		} else {
			if veilBounds != b {
				pill.SetBounds(mygo.Rectangle{X: pillX, Y: pillY, Width: veilPillWidth, Height: veilPillHeight})
			}
			pill.SetIgnoreMouseEvents(false)
			pill.ShowInactive()
		}
		m.mu.Lock()
		m.veilShowing = true
		m.veilBounds = b
		m.veilMissCount = 0
		m.mu.Unlock()
	}
}

func (m *TakeoverOverlayManager) PauseManual() TakeoverSnapshot {
	m.mu.Lock()
	m.snap.State = "paused_manual"
	m.snap.AutoResumeAtMs = 0
	m.snap.Reason = "用户手动暂停接管"
	m.snap.UpdatedAtMs = time.Now().UnixMilli()
	m.writeDiskLocked()
	m.mu.Unlock()

	m.syncVeilWindow()
	m.syncBarWindow()
	m.emitState()
	return m.Snapshot()
}

func (m *TakeoverOverlayManager) Resume() TakeoverSnapshot {
	m.mu.Lock()
	if m.snap.ActiveTasks > 0 {
		m.snap.State = "controlled"
	} else {
		m.snap.State = "idle"
	}
	m.snap.AutoResumeAtMs = 0
	m.snap.Reason = ""
	m.snap.UpdatedAtMs = time.Now().UnixMilli()
	m.writeDiskLocked()
	m.mu.Unlock()

	m.syncVeilWindow()
	m.syncBarWindow()
	m.emitState()
	return m.Snapshot()
}

func (m *TakeoverOverlayManager) SetAutoPauseEnabled(enabled bool) TakeoverSnapshot {
	m.mu.Lock()
	m.snap.AutoPauseEnabled = enabled
	if !enabled && m.snap.State == "paused_auto_idle" {
		if m.snap.ActiveTasks > 0 {
			m.snap.State = "controlled"
		} else {
			m.snap.State = "idle"
		}
		m.snap.AutoResumeAtMs = 0
		m.snap.Reason = ""
	}
	m.snap.UpdatedAtMs = time.Now().UnixMilli()
	m.writeDiskLocked()
	m.mu.Unlock()

	m.syncVeilWindow()
	m.syncBarWindow()
	m.emitState()
	return m.Snapshot()
}

func (m *TakeoverOverlayManager) startWatcher() {
	m.mu.Lock()
	if m.watchCancel != nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.watchCancel = cancel
	m.mu.Unlock()

	go func() {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				changed := m.syncFromDisk()
				m.mu.Lock()
				st := m.snap.State
				needSync := changed || m.barEnabled || m.barShowing || st == "controlled" || st == "paused_manual" || st == "paused_auto_idle" || m.veilWin != nil
				m.mu.Unlock()
				if needSync {
					m.syncVeilWindow()
					m.syncBarWindow()
				}
				if changed {
					m.emitState()
				}
			}
		}
	}()
}

// ProbePrivateSpace runs `gemini-ax-helper space-probe` and populates fallback guide on degradation.
func (m *TakeoverOverlayManager) ProbePrivateSpace() SpaceProbeReport {
	cfg, _, _ := cfgstore.Load(m.configPath)
	helperPath := cfgstore.ResolveHelperPath(cfg.AxHelper)

	fallbackSteps := []string{
		"打开调度中心（三指上滑或按 Control + 上方向键），点击右上角「+」新建桌面 2，将 Gemini 窗口拖入桌面 2。",
		"在桌面 2 右键程序坞中的 Gemini 图标，依次选择「选项」→「指定到这个桌面」。之后自动化全程后台执行，不抢夺桌面 1 焦点。",
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, helperPath, "space-probe").Output()
	if err != nil {
		return SpaceProbeReport{
			MacOSVersion:  detectHostMacOSVersion(),
			Degraded:      true,
			DegradeReason: fmt.Sprintf("私有桌面探测失败（%v），已降级为手动指定桌面引导", err),
			GuideSteps:    fallbackSteps,
		}
	}
	var rep SpaceProbeReport
	if err := json.Unmarshal(out, &rep); err != nil {
		return SpaceProbeReport{
			MacOSVersion:  detectHostMacOSVersion(),
			Degraded:      true,
			DegradeReason: "私有桌面探测输出解析失败，已降级为手动指定桌面引导",
			GuideSteps:    fallbackSteps,
		}
	}
	if rep.MacOSVersion == "" {
		rep.MacOSVersion = detectHostMacOSVersion()
	}
	if !rep.FrameworkLoaded || rep.ConnectionID == 0 || !rep.CanCreateSpace || !rep.CanMoveWindow {
		rep.Degraded = true
		if rep.DegradeReason == "" {
			rep.DegradeReason = fmt.Sprintf("macOS %s 限制私有桌面迁移接口，已自动降级为手动指定桌面引导", rep.MacOSVersion)
		}
		rep.GuideSteps = fallbackSteps
	}
	return rep
}

func detectHostMacOSVersion() string {
	out, err := exec.Command("sw_vers", "-productVersion").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func (m *TakeoverOverlayManager) renderFloatingBar(statusSig, subSig, btnSig *ui.Signal[string]) {
	barStyle := s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(8, 12),
		s.Gap(10),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(12),
	)

	titleStyle := s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
	subStyle := s.Of(s.FontSize(10), s.TextColor(s.Palette.TextMuted))

	ui.Row().Style(barStyle).DragWindow().Children(func() {
		ui.Column().Style(s.Of(s.Gap(2))).Children(func() {
			ui.Text(statusSig).Style(titleStyle)
			ui.Text(subSig).Style(subStyle)
		})
		ui.Row().Style(s.Of(s.Gap(6), s.Align(s.Center))).Children(func() {
			ui.Button(btnSig).OnClick(func() {
				snap := m.Snapshot()
				if snap.State == "paused_manual" || snap.State == "paused_auto_idle" {
					m.Resume()
				} else {
					m.PauseManual()
				}
			})
			ui.Button("关闭").OnClick(func() {
				m.mu.Lock()
				bar := m.barWin
				m.barWin = nil
				m.barEnabled = false
				m.barShowing = false
				m.barStatusSig = nil
				m.barSubSig = nil
				m.barBtnSig = nil
				m.mu.Unlock()
				if bar != nil {
					bar.Close()
				}
				m.emitState()
			})
		})
	})
}

func (m *TakeoverOverlayManager) renderVeil() {
	veilStyle := s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.RGB(241, 245, 249)),
		s.BorderWidth(2),
		s.BorderColor(s.Palette.Accent),
		s.Radius(14),
	)
	ui.Box().Style(veilStyle).OnClick(func() {
		m.mu.Lock()
		m.veilTapCount++
		m.mu.Unlock()
	})
}

func (m *TakeoverOverlayManager) renderVeilPill() {
	pillStyle := s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(10, 18),
		s.Gap(12),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.RGB(255, 255, 255)),
		s.BorderWidth(1),
		s.BorderColor(s.RGB(203, 213, 225)),
		s.Radius(12),
	)
	ui.Row().Style(pillStyle).Children(func() {
		ui.Text("自动化执行中 · 如需操作请先点暂停接管").Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.RGB(15, 23, 42))))
		ui.Button("暂停接管").OnClick(func() {
			m.PauseManual()
		})
	})
}
