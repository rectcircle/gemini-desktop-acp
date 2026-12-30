package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type fakeSyncEnv struct {
	now time.Time

	mainRect  syncRect
	floatRect syncRect
	sysRect   syncRect
	sysVis    bool

	allowSysSet   bool
	sysClampMinY  int
	sysSetCalls   int
	floatSetCalls int
	syncFloatEcho bool
	coord         *WindowSyncCoordinator
}

func newFakeSyncEnv(mainPos, floatPos, sysPos syncPoint, sysVis bool) *fakeSyncEnv {
	env := &fakeSyncEnv{
		now:           time.Date(2026, 12, 25, 20, 0, 0, 0, time.UTC),
		mainRect:      syncRect{X: mainPos.X, Y: mainPos.Y, Width: 840, Height: 590},
		floatRect:     syncRect{X: floatPos.X, Y: floatPos.Y, Width: dragFloatWidth, Height: dragFloatHeight},
		sysRect:       syncRect{X: sysPos.X, Y: sysPos.Y, Width: 740, Height: 568},
		sysVis:        sysVis,
		allowSysSet:   true,
		syncFloatEcho: true,
	}
	env.coord = newWindowSyncCoordinator(windowSyncAdapter{
		GetMainBounds: func() (syncRect, bool) {
			return env.mainRect, true
		},
		GetFloatBounds: func() (syncRect, bool) {
			return env.floatRect, true
		},
		SetFloatPosition: func(x, y int) {
			env.floatSetCalls++
			env.floatRect.X = x
			env.floatRect.Y = y
			if env.syncFloatEcho && env.coord != nil {
				// Simulate AppKit firing windowDidMove: synchronously on setFrame:display:.
				env.coord.OnFloatMoved()
			}
		},
		GetSettingsBounds: func() (syncRect, bool) {
			if !env.sysVis {
				return syncRect{}, false
			}
			return env.sysRect, true
		},
		SetSettingsPosition: func(x, y int) bool {
			env.sysSetCalls++
			if !env.allowSysSet || !env.sysVis {
				return false
			}
			if env.sysClampMinY > 0 && y < env.sysClampMinY {
				y = env.sysClampMinY
			}
			env.sysRect.X = x
			env.sysRect.Y = y
			return true
		},
		Now: func() time.Time {
			return env.now
		},
	})
	return env
}

func TestWindowSync_MainIndependent_FloatBidirectionalWithSettings(t *testing.T) {
	// Initial layout: M=(100,200), F=(302,114), S=(650,300)
	env := newFakeSyncEnv(syncPoint{100, 200}, syncPoint{302, 114}, syncPoint{650, 300}, true)
	env.coord.Start()

	// 1. User drags Main window by (+40, +25) -> Float follows, System Settings MUST NOT move.
	env.mainRect.X = 140
	env.mainRect.Y = 225
	env.coord.OnMainMoved()

	if env.floatRect.origin() != (syncPoint{342, 139}) {
		t.Fatalf("after main move: float=%v want {342 139}", env.floatRect.origin())
	}
	if env.sysRect.origin() != (syncPoint{650, 300}) || env.sysSetCalls != 0 {
		t.Fatalf("main move must NOT move System Settings: pos=%v calls=%d", env.sysRect.origin(), env.sysSetCalls)
	}
	// Poll during leader hold must not echo back or move System Settings.
	env.now = env.now.Add(30 * time.Millisecond)
	env.coord.Poll()
	if env.sysSetCalls != 0 {
		t.Fatalf("unexpected System Settings write after main move: sysSet=%d", env.sysSetCalls)
	}

	// 2. Wait past leaderHold, then user drags Float window by (-20, +30) -> System Settings follows, Main stays put.
	env.now = env.now.Add(300 * time.Millisecond)
	env.floatRect.X = 322
	env.floatRect.Y = 169
	env.coord.OnFloatMoved()

	if env.mainRect.origin() != (syncPoint{140, 225}) {
		t.Fatalf("float move must NOT move main: main=%v want {140 225}", env.mainRect.origin())
	}
	if env.sysRect.origin() != (syncPoint{630, 330}) {
		t.Fatalf("after float move: settings=%v want {630 330}", env.sysRect.origin())
	}

	// 3. Wait past leaderHold, then user drags System Settings window by (+50, -40) -> Float follows, Main stays put.
	env.now = env.now.Add(300 * time.Millisecond)
	sysSetBefore := env.sysSetCalls
	env.sysRect.X = 680
	env.sysRect.Y = 290
	env.coord.Poll()

	if env.floatRect.origin() != (syncPoint{372, 129}) {
		t.Fatalf("after settings move: float=%v want {372 129}", env.floatRect.origin())
	}
	if env.mainRect.origin() != (syncPoint{140, 225}) {
		t.Fatalf("settings move must NOT move main: main=%v want {140 225}", env.mainRect.origin())
	}
	// Critical anti-fighting invariant: dragging System Settings must NEVER write back to System Settings.
	if env.sysSetCalls != sysSetBefore {
		t.Fatalf("settings drag triggered write-back to settings (window fighting!): before=%d after=%d", sysSetBefore, env.sysSetCalls)
	}

	// 4. Wait past leaderHold, then user drags Main again by (+10, -5) -> Float follows smoothly without jump, Settings stays put.
	env.now = env.now.Add(300 * time.Millisecond)
	env.mainRect.X = 150
	env.mainRect.Y = 220
	env.coord.OnMainMoved()
	if env.floatRect.origin() != (syncPoint{382, 124}) {
		t.Fatalf("after second main move: float=%v want {382 124}", env.floatRect.origin())
	}
	if env.sysRect.origin() != (syncPoint{680, 290}) || env.sysSetCalls != sysSetBefore {
		t.Fatalf("second main move must NOT move settings: pos=%v calls=%d", env.sysRect.origin(), env.sysSetCalls)
	}
}

func TestWindowSync_LazySystemSettingsInitOnce(t *testing.T) {
	// System Settings is still launching when DragHelper opens.
	env := newFakeSyncEnv(syncPoint{100, 200}, syncPoint{300, 110}, syncPoint{0, 0}, false)
	env.coord.Start()

	// Main moves before System Settings appears -> Float still follows.
	env.mainRect.X = 120
	env.mainRect.Y = 210
	env.coord.OnMainMoved()
	if env.floatRect.origin() != (syncPoint{320, 120}) {
		t.Fatalf("float did not follow main before settings appeared: got %v", env.floatRect.origin())
	}

	// System Settings appears at (700, 280, 740x568) -> docks Float once right above System Settings.
	env.now = env.now.Add(300 * time.Millisecond)
	env.sysVis = true
	env.sysRect.X = 700
	env.sysRect.Y = 280
	env.coord.Poll()

	wantDock := syncPoint{700 + (740-dragFloatWidth)/2, 280 - dragFloatHeight - floatAnchorGap}
	if env.floatRect.origin() != wantDock {
		t.Fatalf("lazy settings appearance must dock float above settings: got %v want %v", env.floatRect.origin(), wantDock)
	}
	if env.mainRect.origin() != (syncPoint{120, 210}) {
		t.Fatalf("lazy settings appearance must not move main: got %v", env.mainRect.origin())
	}

	// Moving System Settings by (+15, +25) moves ONLY Float; Main stays put.
	env.now = env.now.Add(30 * time.Millisecond)
	env.sysRect.X = 715
	env.sysRect.Y = 305
	env.coord.Poll()

	if env.floatRect.origin() != (syncPoint{wantDock.X + 15, wantDock.Y + 25}) {
		t.Fatalf("float after lazy settings move=%v want %v", env.floatRect.origin(), syncPoint{wantDock.X + 15, wantDock.Y + 25})
	}
	if env.mainRect.origin() != (syncPoint{120, 210}) {
		t.Fatalf("main must remain independent after settings move=%v want {120 210}", env.mainRect.origin())
	}
}

func TestComputeFloatAnchorForSettings(t *testing.T) {
	wantX := 700 + (740-dragFloatWidth)/2
	// Normal position: centered directly above System Settings with 10px gap.
	top := computeFloatAnchorForSettings(syncRect{X: 700, Y: 300, Width: 740, Height: 568}, dragFloatWidth, dragFloatHeight)
	if top != (syncPoint{wantX, 300 - dragFloatHeight - floatAnchorGap}) {
		t.Fatalf("top anchor=%v want {%d %d}", top, wantX, 300-dragFloatHeight-floatAnchorGap)
	}

	// Near menu bar (Y=60 -> 60-72-10=-22 < 44): falls back to directly below System Settings with 10px gap.
	bottom := computeFloatAnchorForSettings(syncRect{X: 700, Y: 60, Width: 740, Height: 568}, dragFloatWidth, dragFloatHeight)
	if bottom != (syncPoint{wantX, 60 + 568 + floatAnchorGap}) {
		t.Fatalf("bottom fallback anchor=%v want {%d %d}", bottom, wantX, 60+568+floatAnchorGap)
	}
}

func TestWindowSync_NoFightingWhenSettingsClampedAtScreenEdge(t *testing.T) {
	env := newFakeSyncEnv(syncPoint{100, 200}, syncPoint{300, 120}, syncPoint{600, 50}, true)
	env.sysClampMinY = 25 // Simulate macOS menu bar clamp at Y=25
	env.coord.Start()

	// User drags Float up by -40px -> Settings wants Y=10, macOS clamps to Y=25.
	env.floatRect.Y = 80
	env.coord.OnFloatMoved()
	if env.sysRect.Y != 25 {
		t.Fatalf("expected clamped settings Y=25, got %d", env.sysRect.Y)
	}

	// Poll during leader hold absorbs clamped Y=25.
	env.now = env.now.Add(30 * time.Millisecond)
	env.coord.Poll()

	// After leader hold expires, next Poll must NOT snap Float back down.
	env.now = env.now.Add(300 * time.Millisecond)
	env.coord.Poll()
	if env.floatRect.Y != 80 {
		t.Fatalf("clamped settings caused false bounce on float: Y=%d want 80", env.floatRect.Y)
	}
}

func TestWindowSync_GracefulDegradationWhenAXUnavailable(t *testing.T) {
	env := newFakeSyncEnv(syncPoint{100, 200}, syncPoint{300, 120}, syncPoint{600, 300}, true)
	env.allowSysSet = false // Simulate AXIsProcessTrusted() == false
	env.coord.Start()

	// User drags Float by (+50, 0) -> Settings cannot move; Main stays independent.
	env.floatRect.X = 350
	env.coord.OnFloatMoved()
	if env.mainRect.X != 100 {
		t.Fatalf("main must remain at 100: got X=%d", env.mainRect.X)
	}
	if env.sysRect.X != 600 {
		t.Fatalf("settings should stay at 600 when AX disabled: got X=%d", env.sysRect.X)
	}

	// Later, user drags Settings by (+20, +10) -> Float follows by (+20, +10) without snapping back; Main stays put.
	env.now = env.now.Add(300 * time.Millisecond)
	env.sysRect.X = 620
	env.sysRect.Y = 310
	env.coord.Poll()
	if env.floatRect.origin() != (syncPoint{370, 130}) {
		t.Fatalf("float after settings drag with AX disabled=%v want {370 130}", env.floatRect.origin())
	}
	if env.mainRect.origin() != (syncPoint{100, 200}) {
		t.Fatalf("main must stay independent after settings drag=%v want {100 200}", env.mainRect.origin())
	}
}

func TestWindowSync_StopDisablesAllFollowingImmediately(t *testing.T) {
	env := newFakeSyncEnv(syncPoint{100, 200}, syncPoint{300, 120}, syncPoint{600, 300}, true)
	env.coord.Start()
	env.coord.Stop()

	env.mainRect.X = 250
	env.coord.OnMainMoved()
	env.floatRect.X = 450
	env.coord.OnFloatMoved()
	env.sysRect.X = 800
	env.coord.Poll()

	if env.floatSetCalls != 0 || env.sysSetCalls != 0 {
		t.Fatalf("expected zero moves after Stop(): float=%d sys=%d", env.floatSetCalls, env.sysSetCalls)
	}
}

// TestLiveDarwinSettingsWindowRoundTrip empirically verifies the purego CGWindowList + AX
// bridge against a real running macOS System Settings window (opt-in via env var).
func TestLiveDarwinSettingsWindowRoundTrip(t *testing.T) {
	if os.Getenv("RUN_LIVE_SETTINGS_SYNC_TEST") != "1" {
		t.Skip("set RUN_LIVE_SETTINGS_SYNC_TEST=1 to run live macOS System Settings verification")
	}

	sw := newSystemSettingsWindow()
	orig, ok := sw.Bounds()
	if !ok {
		t.Fatal("System Settings window not found on screen")
	}
	t.Logf("initial System Settings bounds: %+v", orig)
	defer func() {
		sw.SetPosition(orig.X, orig.Y)
	}()

	// 1. Verify direct SetPosition + Bounds round-trip (System Settings settles in ~90ms).
	wantX, wantY := orig.X+24, orig.Y+12
	if !sw.SetPosition(wantX, wantY) {
		t.Fatal("SetPosition returned false (is Accessibility trusted?)")
	}
	time.Sleep(120 * time.Millisecond)
	after, ok := sw.Bounds()
	if !ok {
		t.Fatal("Bounds failed after SetPosition")
	}
	if after.X != wantX || after.Y != wantY {
		t.Fatalf("after SetPosition(%d,%d): got (%d,%d)", wantX, wantY, after.X, after.Y)
	}
	t.Logf("after direct SetPosition: %+v", after)

	// 2. Verify Float <-> real System Settings bidirectional sync while Main stays independent.
	sw.SetPosition(orig.X, orig.Y)
	time.Sleep(120 * time.Millisecond)
	mainRect := syncRect{X: 120, Y: 220, Width: 840, Height: 590}
	floatRect := syncRect{X: 322, Y: 134, Width: dragFloatWidth, Height: dragFloatHeight}
	var coord *WindowSyncCoordinator
	coord = newWindowSyncCoordinator(windowSyncAdapter{
		GetMainBounds:  func() (syncRect, bool) { return mainRect, true },
		GetFloatBounds: func() (syncRect, bool) { return floatRect, true },
		SetFloatPosition: func(x, y int) {
			floatRect.X, floatRect.Y = x, y
			coord.OnFloatMoved()
		},
		GetSettingsBounds:   sw.Bounds,
		SetSettingsPosition: sw.SetPosition,
	})
	coord.Start()
	defer coord.Stop()

	// Move float (+30, +15) -> real System Settings must move (+30, +15); Main stays at (120, 220).
	floatRect.X += 30
	floatRect.Y += 15
	coord.OnFloatMoved()
	time.Sleep(120 * time.Millisecond)
	afterFloat, _ := sw.Bounds()
	if afterFloat.X != orig.X+30 || afterFloat.Y != orig.Y+15 {
		t.Fatalf("real settings did not follow float: got (%d,%d) want (%d,%d)", afterFloat.X, afterFloat.Y, orig.X+30, orig.Y+15)
	}
	coord.Poll()
	if floatRect.X != 352 || floatRect.Y != 149 {
		t.Fatalf("unexpected bounce on float during hold: (%d,%d)", floatRect.X, floatRect.Y)
	}

	// Wait past leaderHold, then move real System Settings back to orig (-30, -15) -> only Float follows, Main stays put.
	time.Sleep(280 * time.Millisecond)
	if !sw.SetPosition(orig.X, orig.Y) {
		t.Fatal("restore SetPosition failed")
	}
	time.Sleep(120 * time.Millisecond)
	coord.Poll()
	if floatRect.X != 322 || floatRect.Y != 134 {
		t.Fatalf("float did not follow real settings move: got (%d,%d) want (322,134)", floatRect.X, floatRect.Y)
	}
	if mainRect.X != 120 || mainRect.Y != 220 {
		t.Fatalf("main must stay independent: got (%d,%d) want (120,220)", mainRect.X, mainRect.Y)
	}
	// Confirm real System Settings stayed at orig (zero fighting).
	time.Sleep(120 * time.Millisecond)
	finalSys, _ := sw.Bounds()
	if finalSys.X != orig.X || finalSys.Y != orig.Y {
		t.Fatalf("real settings drifted/fought: got (%d,%d) want (%d,%d)", finalSys.X, finalSys.Y, orig.X, orig.Y)
	}
	t.Logf("live bidirectional round-trip PASS: settings restored to (%d,%d), main independent, zero fighting", finalSys.X, finalSys.Y)
}

func TestRenderDragBar_FileDragNotHijackedByWindowDrag(t *testing.T) {
	const helperPath = "/tmp/test-gemini-ax-helper"
	closed := false
	tt := ui.NewTester(func() {
		renderDragBar(helperPath, func() { closed = true })
	}, dragFloatWidth, dragFloatHeight)
	defer tt.Close()

	// 1. Pressing and dragging on both "AX" badge and "gemini-ax-helper" title must start
	// a real file data drag (transfer.FileList) and NEVER trigger DragWindow().
	for _, label := range []string{"AX", "gemini-ax-helper"} {
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("label %q not found in renderDragBar", label)
		}
		start := ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}
		if tt.DragRegionAt(start) {
			t.Fatalf("label %q at %v must NOT be inside a DragWindow region", label, start)
		}
		tt.Press(start, 0)
		tt.MoveTo(ui.Point{X: start.X + 24, Y: start.Y + 12})

		if got := tt.WindowDrags(); got != 0 {
			t.Fatalf("dragging %q hijacked into window drag (WindowDrags=%d)", label, got)
		}
		dd := tt.DataDrag()
		if dd == nil {
			t.Fatalf("dragging %q did not start a file data drag", label)
		}
		raw, err := dd.Data.Read(transfer.FileList)
		if err != nil {
			t.Fatalf("dragging %q missing transfer.FileList: %v", label, err)
		}
		if !strings.Contains(string(raw), "file:///tmp/test-gemini-ax-helper") {
			t.Fatalf("dragging %q FileList=%q, want file:///tmp/test-gemini-ax-helper", label, string(raw))
		}
		tt.FinishDataDrag(transfer.Result{Operation: transfer.Copy})
		tt.Release(ui.Point{X: start.X + 24, Y: start.Y + 12})
	}

	// 2. Pressing the dedicated left grip handle must still allow dragging the floating window.
	gripPt := ui.Point{X: 20, Y: dragFloatHeight / 2}
	if !tt.DragRegionAt(gripPt) {
		t.Fatalf("left grip handle at %v should be a DragWindow region", gripPt)
	}
	tt.Press(gripPt, 0)
	if got := tt.WindowDrags(); got != 1 {
		t.Fatalf("pressing grip handle should trigger WindowDrag (got %d, want 1)", got)
	}
	tt.Release(gripPt)

	// 3. Close button still works.
	if err := tt.Click("关闭"); err != nil {
		t.Fatalf("click 关闭 failed: %v", err)
	}
	if !closed {
		t.Fatalf("clicking 关闭 did not invoke onClose")
	}
}
