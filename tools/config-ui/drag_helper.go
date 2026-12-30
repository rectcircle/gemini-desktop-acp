package main

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"gemini-desktop-acp-config-ui/internal/cfgstore"
	"gemini-desktop-acp-config-ui/internal/health"
)

const (
	dragFloatWidth   = 452
	dragFloatHeight  = 72
	dragSyncInterval = 30 * time.Millisecond
)

var axGrantedEvent = mygo.NewEvent[bool]("ax-granted")

// DragHelperManager manages the always-on-top floating bar that exposes a native
// file-drag handle for gemini-ax-helper, follows the main window (one-way) and
// bidirectionally follows macOS System Settings while active (keeping main and
// System Settings independent), and auto-returns the main window on grant.
type DragHelperManager struct {
	mu             sync.Mutex
	mainWin        *mygo.Window
	floatWin       *mygo.Window
	unsubMainMove  func()
	unsubFloatMove func()
	syncCoord      *WindowSyncCoordinator
	syncCancel     context.CancelFunc
	pollCancel     context.CancelFunc
	sysWin         systemSettingsWindow
	checker        *health.Checker
}

func NewDragHelperManager(checker *health.Checker) *DragHelperManager {
	return &DragHelperManager{
		checker: checker,
		sysWin:  newSystemSettingsWindow(),
	}
}

func (m *DragHelperManager) AttachMainWindow(w *mygo.Window) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mainWin = w
}

// Open shows (or refreshes) the always-on-top floating drag bar and starts 1.5s
// Accessibility polling so the main window automatically returns to foreground on grant.
func (m *DragHelperManager) Open(helperPath string) {
	absPath, err := filepath.Abs(helperPath)
	if err == nil {
		helperPath = absPath
	}

	m.Close()

	m.mu.Lock()
	mainWin := m.mainWin
	sysWin := m.sysWin
	if sysWin == nil {
		sysWin = newSystemSettingsWindow()
		m.sysWin = sysWin
	}
	m.mu.Unlock()

	x, y := 160, 88
	if sysRect, hasSys := sysWin.Bounds(); hasSys {
		anchor := computeFloatAnchorForSettings(sysRect, dragFloatWidth, dragFloatHeight)
		x, y = anchor.X, anchor.Y
	} else if mainWin != nil {
		mainRect := mainWin.Bounds()
		x = mainRect.X + (mainRect.Width-dragFloatWidth)/2
		y = mainRect.Y - dragFloatHeight - 14
		if y < 44 {
			y = mainRect.Y + mainRect.Height + 14
		}
	}

	var fw *mygo.Window
	fw = mygo.NewWindow(mygo.WindowOptions{
		Title:       "拖入辅助功能授权",
		Width:       dragFloatWidth,
		Height:      dragFloatHeight,
		MinWidth:    dragFloatWidth,
		MaxWidth:    dragFloatWidth,
		MinHeight:   dragFloatHeight,
		MaxHeight:   dragFloatHeight,
		X:           x,
		Y:           y,
		Frameless:   true,
		AlwaysOnTop: true,
		SkipTaskbar: true,
		Content:     ui.View(func() { renderDragBar(helperPath, func() { m.Close() }) }),
	})

	fw.OnClosed(func() {
		m.cleanupAfterClose(fw)
	})

	coord := newWindowSyncCoordinator(windowSyncAdapter{
		GetMainBounds: func() (syncRect, bool) {
			if mainWin == nil || mainWin.IsDestroyed() {
				return syncRect{}, false
			}
			b := mainWin.Bounds()
			return syncRect{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}, true
		},
		GetFloatBounds: func() (syncRect, bool) {
			if fw == nil || fw.IsDestroyed() {
				return syncRect{}, false
			}
			b := fw.Bounds()
			return syncRect{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}, true
		},
		SetFloatPosition: func(px, py int) {
			if fw != nil && !fw.IsDestroyed() {
				fw.SetPosition(px, py)
			}
		},
		GetSettingsBounds: func() (syncRect, bool) {
			if sysWin == nil {
				return syncRect{}, false
			}
			return sysWin.Bounds()
		},
		SetSettingsPosition: func(px, py int) bool {
			if sysWin == nil {
				return false
			}
			return sysWin.SetPosition(px, py)
		},
	})
	coord.Start()

	var unsubMain func()
	if mainWin != nil {
		unsubMain = mainWin.OnMove(func() {
			coord.OnMainMoved()
		})
	}
	unsubFloat := fw.OnMove(func() {
		coord.OnFloatMoved()
	})

	syncCtx, syncCancel := context.WithCancel(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)

	m.mu.Lock()
	m.floatWin = fw
	m.unsubMainMove = unsubMain
	m.unsubFloatMove = unsubFloat
	m.syncCoord = coord
	m.syncCancel = syncCancel
	m.pollCancel = cancel
	m.mu.Unlock()

	go m.runWindowSyncLoop(syncCtx, coord)
	go m.pollUntilGranted(ctx, helperPath)
}

func (m *DragHelperManager) runWindowSyncLoop(ctx context.Context, coord *WindowSyncCoordinator) {
	ticker := time.NewTicker(dragSyncInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			coord.Poll()
		}
	}
}

func (m *DragHelperManager) pollUntilGranted(ctx context.Context, helperPath string) {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if m.checker == nil {
				continue
			}
			cfg, _, _ := cfgstore.Load(m.checker.ConfigPath)
			acpBin := cfgstore.ResolveACPBin(cfg.AcpBin)
			chain := m.checker.CheckAccessibilityChain(ctx, acpBin, helperPath)
			if chain.Trusted {
				m.Close()
				m.bringMainToFront()
				return
			}
		}
	}
}

func (m *DragHelperManager) bringMainToFront() {
	m.mu.Lock()
	mainWin := m.mainWin
	m.mu.Unlock()

	mygo.App.Focus()
	if mainWin != nil {
		mainWin.Show()
		mainWin.Focus()
		_ = axGrantedEvent.Emit(mainWin, true)
	}
}

func (m *DragHelperManager) cleanupAfterClose(closed *mygo.Window) {
	m.mu.Lock()
	if m.floatWin != closed {
		m.mu.Unlock()
		return
	}
	m.floatWin = nil
	unsubMain := m.unsubMainMove
	unsubFloat := m.unsubFloatMove
	coord := m.syncCoord
	syncCancel := m.syncCancel
	pollCancel := m.pollCancel
	m.unsubMainMove = nil
	m.unsubFloatMove = nil
	m.syncCoord = nil
	m.syncCancel = nil
	m.pollCancel = nil
	m.mu.Unlock()

	if coord != nil {
		coord.Stop()
	}
	if syncCancel != nil {
		syncCancel()
	}
	if unsubMain != nil {
		unsubMain()
	}
	if unsubFloat != nil {
		unsubFloat()
	}
	if pollCancel != nil {
		pollCancel()
	}
}

func (m *DragHelperManager) Close() {
	m.mu.Lock()
	fw := m.floatWin
	unsubMain := m.unsubMainMove
	unsubFloat := m.unsubFloatMove
	coord := m.syncCoord
	syncCancel := m.syncCancel
	pollCancel := m.pollCancel
	m.floatWin = nil
	m.unsubMainMove = nil
	m.unsubFloatMove = nil
	m.syncCoord = nil
	m.syncCancel = nil
	m.pollCancel = nil
	m.mu.Unlock()

	if coord != nil {
		coord.Stop()
	}
	if syncCancel != nil {
		syncCancel()
	}
	if unsubMain != nil {
		unsubMain()
	}
	if unsubFloat != nil {
		unsubFloat()
	}
	if pollCancel != nil {
		pollCancel()
	}
	if fw != nil {
		fw.Close()
	}
}

func renderDragBar(helperPath string, onClose func()) {
	barStyle := s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(10, 12),
		s.Gap(10),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(12),
	)
	gripStyle := s.Of(
		s.Width(18),
		s.Height(44),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(3),
		s.Radius(6),
	)
	gripBarStyle := s.Of(
		s.Width(2),
		s.Height(18),
		s.Background(s.Palette.Border),
		s.Radius(1),
	)
	chipStyle := s.Of(
		s.Padding(8, 12),
		s.Gap(10),
		s.Align(s.Center),
		s.Background(s.Palette.SurfaceHover),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Accent),
		s.Radius(8),
	)
	spacerStyle := s.Of(
		s.Grow(1),
		s.Height(s.Fill),
	)
	badgeStyle := s.Of(
		s.Width(28),
		s.Height(28),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.Palette.Accent),
		s.Radius(6),
	)
	titleStyle := s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
	subStyle := s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	iconTextStyle := s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.RGB(255, 255, 255)))

	// Important: do NOT attach DragWindow() to the outer Row wrapping the file-drag chip.
	// In MyGo, DragWindow() on an ancestor hijacks mouseDown before DragDataFrom() starts.
	// Keep DragWindow() strictly on dedicated sibling handle/spacer regions.
	ui.Row().Style(barStyle).Children(func() {
		ui.Row().Style(gripStyle).DragWindow().Children(func() {
			ui.Box().Style(gripBarStyle)
			ui.Box().Style(gripBarStyle)
		})

		ui.Row().
			Style(chipStyle).
			DragDataFrom(func() transfer.Data {
				data, err := transfer.FileData(helperPath)
				if err != nil {
					return transfer.Data{}
				}
				return data
			}, transfer.DragOptions{Operations: transfer.Copy}).
			Children(func() {
				ui.Box().Style(badgeStyle).Children(func() {
					ui.Text("AX").Style(iconTextStyle)
				})
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("gemini-ax-helper").Style(titleStyle)
					ui.Text("按住此处拖入系统设置「辅助功能」列表").Style(subStyle)
				})
			})

		ui.Box().Style(spacerStyle).DragWindow()

		ui.Button("关闭").OnClick(onClose)
	})
}
