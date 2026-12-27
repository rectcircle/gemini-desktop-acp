package main

import (
	"sync"
	"time"
)

type syncPoint struct {
	X int
	Y int
}

type syncRect struct {
	X      int
	Y      int
	Width  int
	Height int
}

func (r syncRect) origin() syncPoint {
	return syncPoint{X: r.X, Y: r.Y}
}

type systemSettingsWindow interface {
	Bounds() (syncRect, bool)
	SetPosition(x, y int) bool
}

// windowSyncAdapter abstracts the synchronized windows for deterministic testing.
// Note: the config main window is strictly read-only (never moved programmatically).
type windowSyncAdapter struct {
	GetMainBounds       func() (syncRect, bool)
	GetFloatBounds      func() (syncRect, bool)
	SetFloatPosition    func(x, y int)
	GetSettingsBounds   func() (syncRect, bool)
	SetSettingsPosition func(x, y int) bool
	Now                 func() time.Time
}

type syncLeader uint8

const (
	leaderNone syncLeader = iota
	leaderMain
	leaderFloat
	leaderSettings
)

const (
	defaultLeaderHold = 250 * time.Millisecond
	floatAnchorGap    = 10
	floatMinTopY      = 44
)

// computeFloatAnchorForSettings places the floating drag bar centered directly above
// System Settings' top edge with a small gap, falling back to directly below its bottom
// edge when there is not enough room below the macOS menu bar.
func computeFloatAnchorForSettings(sysRect syncRect, floatW, floatH int) syncPoint {
	if floatW <= 0 {
		floatW = dragFloatWidth
	}
	if floatH <= 0 {
		floatH = dragFloatHeight
	}
	x := sysRect.X + (sysRect.Width-floatW)/2
	y := sysRect.Y - floatH - floatAnchorGap
	if y < floatMinTopY {
		y = sysRect.Y + sysRect.Height + floatAnchorGap
	}
	return syncPoint{X: x, Y: y}
}

// WindowSyncCoordinator manages floating drag-bar following while the Accessibility
// drag helper is active:
//   - Main -> Float (one-way: moving main moves float; main is never moved programmatically,
//     and moving main never moves System Settings).
//   - Float <-> System Settings (bidirectional: moving System Settings moves float, and
//     moving float moves System Settings via AX kAXPositionAttribute, with leader-hold
//     echo suppression to prevent feedback loops or window fighting).
type WindowSyncCoordinator struct {
	mu sync.Mutex

	adapter       windowSyncAdapter
	bidirectional bool
	leaderHold    time.Duration

	active    bool
	mainInit  bool
	floatInit bool
	sysInit   bool
	sysWasVis bool

	lastMain  syncPoint
	lastFloat syncPoint
	lastSys   syncPoint
	floatSize syncPoint

	// Relative offsets:
	//   offFM = float - main
	//   offSF = settings - float
	offFM syncPoint
	offSF syncPoint

	leader      syncLeader
	leaderUntil time.Time
}

func newWindowSyncCoordinator(adapter windowSyncAdapter) *WindowSyncCoordinator {
	if adapter.Now == nil {
		adapter.Now = time.Now
	}
	return &WindowSyncCoordinator{
		adapter:       adapter,
		bidirectional: true,
		leaderHold:    defaultLeaderHold,
	}
}

func (c *WindowSyncCoordinator) now() time.Time {
	return c.adapter.Now()
}

// Start initializes the baseline positions and relative offsets once.
func (c *WindowSyncCoordinator) Start() {
	var mainRect, floatRect, sysRect syncRect
	var hasMain, hasFloat, hasSys bool

	if c.adapter.GetMainBounds != nil {
		mainRect, hasMain = c.adapter.GetMainBounds()
	}
	if c.adapter.GetFloatBounds != nil {
		floatRect, hasFloat = c.adapter.GetFloatBounds()
	}
	if c.adapter.GetSettingsBounds != nil {
		sysRect, hasSys = c.adapter.GetSettingsBounds()
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.active = true
	c.leader = leaderNone
	c.leaderUntil = time.Time{}

	if hasMain {
		c.mainInit = true
		c.lastMain = mainRect.origin()
	}
	if hasFloat {
		c.floatInit = true
		c.lastFloat = floatRect.origin()
		c.floatSize = syncPoint{X: floatRect.Width, Y: floatRect.Height}
	}
	if hasMain && hasFloat {
		c.offFM = syncPoint{
			X: floatRect.X - mainRect.X,
			Y: floatRect.Y - mainRect.Y,
		}
	}
	if hasSys && hasFloat {
		c.sysInit = true
		c.sysWasVis = true
		c.lastSys = sysRect.origin()
		c.offSF = syncPoint{
			X: sysRect.X - floatRect.X,
			Y: sysRect.Y - floatRect.Y,
		}
	}
}

// Stop immediately disables all synchronization.
func (c *WindowSyncCoordinator) Stop() {
	c.mu.Lock()
	c.active = false
	c.leader = leaderNone
	c.leaderUntil = time.Time{}
	c.mu.Unlock()
}

// OnMainMoved handles movement of the config tool main window.
// Only the floating bar follows the main window; System Settings is never moved.
func (c *WindowSyncCoordinator) OnMainMoved() {
	if c.adapter.GetMainBounds == nil {
		return
	}
	curRect, ok := c.adapter.GetMainBounds()
	if !ok {
		return
	}
	cur := curRect.origin()
	now := c.now()

	var (
		moveFloat bool
		targetF   syncPoint
	)

	c.mu.Lock()
	if !c.active {
		c.mu.Unlock()
		return
	}
	if !c.mainInit {
		c.mainInit = true
		c.lastMain = cur
		if c.floatInit {
			c.offFM = syncPoint{X: c.lastFloat.X - cur.X, Y: c.lastFloat.Y - cur.Y}
		}
		c.mu.Unlock()
		return
	}

	if cur == c.lastMain {
		c.mu.Unlock()
		return
	}

	c.leader = leaderMain
	c.leaderUntil = now.Add(c.leaderHold)
	c.lastMain = cur

	if c.floatInit {
		targetF = syncPoint{X: cur.X + c.offFM.X, Y: cur.Y + c.offFM.Y}
		if targetF != c.lastFloat {
			c.lastFloat = targetF
			moveFloat = true
			// Main window and System Settings are independent: re-anchor offSF so
			// moving Main does not move System Settings or cause a later jump.
			if c.sysInit {
				c.offSF = syncPoint{X: c.lastSys.X - targetF.X, Y: c.lastSys.Y - targetF.Y}
			}
		}
	}
	c.mu.Unlock()

	if moveFloat && c.adapter.SetFloatPosition != nil {
		c.adapter.SetFloatPosition(targetF.X, targetF.Y)
	}
}

// OnFloatMoved handles movement of the floating drag bar window.
// System Settings follows the floating bar; the config main window is never moved.
func (c *WindowSyncCoordinator) OnFloatMoved() {
	if c.adapter.GetFloatBounds == nil {
		return
	}
	curRect, ok := c.adapter.GetFloatBounds()
	if !ok {
		return
	}
	cur := curRect.origin()
	now := c.now()

	var (
		moveSys bool
		targetS syncPoint
		prevSys syncPoint
	)

	c.mu.Lock()
	if !c.active {
		c.mu.Unlock()
		return
	}
	if !c.floatInit {
		c.floatInit = true
		c.lastFloat = cur
		if c.mainInit {
			c.offFM = syncPoint{X: cur.X - c.lastMain.X, Y: cur.Y - c.lastMain.Y}
		}
		c.mu.Unlock()
		return
	}

	// If Main or System Settings is currently driving Float, absorb our own programmatic echo.
	if c.leader != leaderNone && c.leader != leaderFloat && now.Before(c.leaderUntil) {
		c.lastFloat = cur
		c.mu.Unlock()
		return
	}

	if cur == c.lastFloat {
		c.mu.Unlock()
		return
	}

	c.leader = leaderFloat
	c.leaderUntil = now.Add(c.leaderHold)
	c.lastFloat = cur

	// Re-anchor offFM since Main stays independent when Float is dragged.
	if c.mainInit {
		c.offFM = syncPoint{X: cur.X - c.lastMain.X, Y: cur.Y - c.lastMain.Y}
	}
	if c.sysInit && c.bidirectional {
		targetS = syncPoint{X: cur.X + c.offSF.X, Y: cur.Y + c.offSF.Y}
		if targetS != c.lastSys {
			prevSys = c.lastSys
			c.lastSys = targetS
			moveSys = true
		}
	}
	c.mu.Unlock()

	if moveSys && c.adapter.SetSettingsPosition != nil {
		if !c.adapter.SetSettingsPosition(targetS.X, targetS.Y) {
			c.mu.Lock()
			if c.lastSys == targetS {
				c.lastSys = prevSys
				c.offSF = syncPoint{X: prevSys.X - cur.X, Y: prevSys.Y - cur.Y}
			}
			c.mu.Unlock()
		}
	}
}

// Poll checks System Settings window position (and serves as a fallback for Main/Float
// in case platform OnMove callbacks are delayed or coalesced during native drag).
// When System Settings moves, only the floating bar follows; Main stays independent.
func (c *WindowSyncCoordinator) Poll() {
	c.mu.Lock()
	active := c.active
	c.mu.Unlock()
	if !active {
		return
	}

	// Check Main and Float first in case platform OnMove was coalesced.
	c.OnMainMoved()
	c.OnFloatMoved()

	if c.adapter.GetSettingsBounds == nil {
		return
	}
	curRect, ok := c.adapter.GetSettingsBounds()
	now := c.now()

	if !ok {
		c.mu.Lock()
		c.sysWasVis = false
		c.mu.Unlock()
		return
	}
	cur := curRect.origin()

	var (
		moveFloat bool
		targetF   syncPoint
	)

	c.mu.Lock()
	if !c.active {
		c.mu.Unlock()
		return
	}

	// Lazy one-time initialization when System Settings first appears after Open():
	// dock the floating bar right next to System Settings and capture the offset once.
	if !c.sysInit {
		if c.floatInit {
			c.sysInit = true
			c.sysWasVis = true
			c.lastSys = cur
			dockPos := computeFloatAnchorForSettings(curRect, c.floatSize.X, c.floatSize.Y)
			if dockPos != c.lastFloat {
				c.leader = leaderSettings
				c.leaderUntil = now.Add(c.leaderHold)
				c.lastFloat = dockPos
				targetF = dockPos
				moveFloat = true
			}
			c.offSF = syncPoint{
				X: cur.X - c.lastFloat.X,
				Y: cur.Y - c.lastFloat.Y,
			}
			if c.mainInit {
				c.offFM = syncPoint{
					X: c.lastFloat.X - c.lastMain.X,
					Y: c.lastFloat.Y - c.lastMain.Y,
				}
			}
		}
		c.mu.Unlock()
		if moveFloat && c.adapter.SetFloatPosition != nil {
			c.adapter.SetFloatPosition(targetF.X, targetF.Y)
		}
		return
	}

	// If System Settings temporarily disappeared (e.g. minimized/reopened),
	// re-anchor lastSys without jumping the floating bar.
	if !c.sysWasVis {
		c.sysWasVis = true
		c.lastSys = cur
		c.mu.Unlock()
		return
	}

	// If Float is actively driving System Settings, absorb the programmatic
	// update (including any macOS screen-edge clamping) so we never fight back.
	if c.leader == leaderFloat && now.Before(c.leaderUntil) {
		c.lastSys = cur
		c.mu.Unlock()
		return
	}

	if cur == c.lastSys {
		c.mu.Unlock()
		return
	}

	c.leader = leaderSettings
	c.leaderUntil = now.Add(c.leaderHold)
	c.lastSys = cur

	if c.floatInit {
		targetF = syncPoint{X: cur.X - c.offSF.X, Y: cur.Y - c.offSF.Y}
		if targetF != c.lastFloat {
			c.lastFloat = targetF
			moveFloat = true
			// Re-anchor offFM since Main stays independent when System Settings moves Float.
			if c.mainInit {
				c.offFM = syncPoint{X: targetF.X - c.lastMain.X, Y: targetF.Y - c.lastMain.Y}
			}
		}
	}
	c.mu.Unlock()

	if moveFloat && c.adapter.SetFloatPosition != nil {
		c.adapter.SetFloatPosition(targetF.X, targetF.Y)
	}
}
