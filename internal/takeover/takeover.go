package takeover

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// State represents the Section 10 Takeover UX state machine.
type State string

const (
	StateIdle           State = "idle"
	StateControlled     State = "controlled"
	StatePausedManual   State = "paused_manual"
	StatePausedAutoIdle State = "paused_auto_idle"

	// PausedRejectMessage is the exact Owner-approved rejection copy returned to ACP clients
	// when a new prompt arrives while takeover is paused.
	PausedRejectMessage = "用户已暂停接管，请手动恢复"

	DefaultAutoResumeSec = 5
	DefaultPollInterval  = 250 * time.Millisecond
)

// ErrPaused is returned when a new ACP request arrives while takeover is paused.
var ErrPaused = errors.New(PausedRejectMessage)

// WindowBounds describes the target Gemini.app window rectangle in screen coordinates.
type WindowBounds struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Snapshot is the cross-process persisted takeover state stored in takeover.json.
type Snapshot struct {
	State            State         `json:"state"`
	ActiveTasks      int           `json:"active_tasks"`
	TargetPID        int           `json:"target_pid,omitempty"`
	TargetBounds     *WindowBounds `json:"target_bounds,omitempty"`
	AutoPauseEnabled bool          `json:"auto_pause_enabled"`
	AutoResumeSec    int           `json:"auto_resume_sec"`
	AutoResumeAtMs   int64         `json:"auto_resume_at_ms,omitempty"`
	Reason           string        `json:"reason,omitempty"`
	UpdatedAtMs      int64         `json:"updated_at_ms"`
}

// IsPaused returns true when automation is paused (either manually or by user activity).
func (s Snapshot) IsPaused() bool {
	return s.State == StatePausedManual || s.State == StatePausedAutoIdle
}

// RemainingResumeSeconds returns the remaining auto-resume countdown in whole seconds.
func (s Snapshot) RemainingResumeSeconds(now time.Time) int {
	if s.State != StatePausedAutoIdle || s.AutoResumeAtMs <= 0 {
		return 0
	}
	rem := time.Until(time.UnixMilli(s.AutoResumeAtMs))
	if !now.IsZero() {
		rem = time.UnixMilli(s.AutoResumeAtMs).Sub(now)
	}
	if rem <= 0 {
		return 0
	}
	return int((rem + 999*time.Millisecond) / time.Second)
}

// DefaultStatePath returns ~/.local/share/gemini-desktop-acp/state/takeover.json.
func DefaultStatePath(stateDir string) string {
	dir := strings.TrimSpace(stateDir)
	if dir == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			dir = filepath.Join(home, ".local", "share", "gemini-desktop-acp", "state")
		} else {
			dir = filepath.Join(os.TempDir(), "gemini-desktop-acp-state")
		}
	}
	return filepath.Join(dir, "takeover.json")
}

// Controller manages the takeover state machine and syncs it to takeover.json
// so gemini-desktop-acp and GeminiACPConfig.app share a single source of truth.
type Controller struct {
	mu       sync.Mutex
	path     string
	snap     Snapshot
	nowFn    func() time.Time
	onChange func(Snapshot)
	wakeCh   chan struct{}
}

// NewController creates a Controller backed by statePath (empty disables disk sync).
func NewController(statePath string, autoPauseEnabled bool, autoResumeSec int) *Controller {
	if autoResumeSec <= 0 {
		autoResumeSec = DefaultAutoResumeSec
	}
	c := &Controller{
		path: statePath,
		snap: Snapshot{
			State:            StateIdle,
			AutoPauseEnabled: autoPauseEnabled,
			AutoResumeSec:    autoResumeSec,
			UpdatedAtMs:      time.Now().UnixMilli(),
		},
		nowFn:  time.Now,
		wakeCh: make(chan struct{}),
	}
	if statePath != "" {
		if disk, ok := c.readDisk(); ok {
			if disk.State == StatePausedManual {
				c.snap.State = StatePausedManual
				c.snap.Reason = disk.Reason
			}
			c.snap.UpdatedAtMs = disk.UpdatedAtMs
		}
		c.writeDiskLocked()
	}
	return c
}

// SetOnChange registers an optional callback fired whenever the state changes.
func (c *Controller) SetOnChange(fn func(Snapshot)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onChange = fn
}

func (c *Controller) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func (c *Controller) readDisk() (Snapshot, bool) {
	if c.path == "" {
		return Snapshot{}, false
	}
	data, err := os.ReadFile(c.path)
	if err != nil {
		return Snapshot{}, false
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, false
	}
	if snap.State == "" {
		snap.State = StateIdle
	}
	if snap.AutoResumeSec <= 0 {
		snap.AutoResumeSec = DefaultAutoResumeSec
	}
	return snap, true
}

func (c *Controller) syncFromDiskLocked() bool {
	if c.path == "" {
		return false
	}
	disk, ok := c.readDisk()
	if !ok {
		return false
	}
	if disk.UpdatedAtMs > c.snap.UpdatedAtMs {
		prev := c.snap.State
		c.snap = disk
		if prev != c.snap.State {
			c.broadcastLocked()
			return true
		}
	}
	return false
}

func (c *Controller) writeDiskLocked() {
	if c.path == "" {
		return
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(c.snap, "", "  ")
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
	if err := os.Rename(tmpPath, c.path); err != nil {
		_ = os.Remove(tmpPath)
	}
}

func (c *Controller) broadcastLocked() {
	close(c.wakeCh)
	c.wakeCh = make(chan struct{})
}

func (c *Controller) notify(cb func(Snapshot), snap Snapshot) {
	if cb != nil {
		cb(snap)
	}
}

// Snapshot returns the latest state (syncing from disk if newer).
func (c *Controller) Snapshot() Snapshot {
	c.mu.Lock()
	c.syncFromDiskLocked()
	snap := c.snap
	c.mu.Unlock()
	return snap
}

// CheckAcceptable returns ErrPaused if takeover is currently paused.
func (c *Controller) CheckAcceptable() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.syncFromDiskLocked()
	c.tickLocked(c.now())
	if c.snap.IsPaused() {
		return ErrPaused
	}
	return nil
}

// BeginTask attempts to enter CONTROLLED state for a new ACP turn.
// If currently paused, it rejects immediately with ErrPaused ("用户已暂停接管，请手动恢复").
func (c *Controller) BeginTask(targetPID int) error {
	c.mu.Lock()
	c.syncFromDiskLocked()
	c.tickLocked(c.now())
	if c.snap.IsPaused() {
		c.mu.Unlock()
		return ErrPaused
	}
	c.snap.ActiveTasks++
	if targetPID > 0 {
		c.snap.TargetPID = targetPID
	}
	c.snap.State = StateControlled
	c.snap.AutoResumeAtMs = 0
	c.snap.Reason = ""
	c.snap.UpdatedAtMs = c.now().UnixMilli()
	c.writeDiskLocked()
	c.broadcastLocked()
	cb, snap := c.onChange, c.snap
	c.mu.Unlock()
	c.notify(cb, snap)
	return nil
}

// EndTask decrements active tasks and returns to IDLE when the queue drains (unless manually paused).
func (c *Controller) EndTask() {
	c.mu.Lock()
	c.syncFromDiskLocked()
	if c.snap.ActiveTasks > 0 {
		c.snap.ActiveTasks--
	}
	if c.snap.ActiveTasks == 0 && c.snap.State == StateControlled {
		c.snap.State = StateIdle
		c.snap.Reason = ""
	}
	c.snap.UpdatedAtMs = c.now().UnixMilli()
	c.writeDiskLocked()
	c.broadcastLocked()
	cb, snap := c.onChange, c.snap
	c.mu.Unlock()
	c.notify(cb, snap)
}

// UpdateTarget updates the controlled Gemini.app PID and window bounds.
func (c *Controller) UpdateTarget(pid int, bounds *WindowBounds) {
	c.mu.Lock()
	if pid > 0 {
		c.snap.TargetPID = pid
	}
	if bounds != nil {
		cp := *bounds
		c.snap.TargetBounds = &cp
	}
	c.snap.UpdatedAtMs = c.now().UnixMilli()
	c.writeDiskLocked()
	cb, snap := c.onChange, c.snap
	c.mu.Unlock()
	c.notify(cb, snap)
}

// PauseManual transitions to PAUSED_MANUAL (cancelling any auto-resume timer; never auto-resumes).
func (c *Controller) PauseManual(reason string) Snapshot {
	c.mu.Lock()
	c.syncFromDiskLocked()
	c.snap.State = StatePausedManual
	c.snap.AutoResumeAtMs = 0
	if strings.TrimSpace(reason) == "" {
		reason = "用户手动暂停接管"
	}
	c.snap.Reason = reason
	c.snap.UpdatedAtMs = c.now().UnixMilli()
	c.writeDiskLocked()
	c.broadcastLocked()
	cb, snap := c.onChange, c.snap
	c.mu.Unlock()
	c.notify(cb, snap)
	return snap
}

// Resume exits PAUSED_MANUAL or PAUSED_AUTO_IDLE back to CONTROLLED (if active tasks > 0) or IDLE.
func (c *Controller) Resume() Snapshot {
	c.mu.Lock()
	c.syncFromDiskLocked()
	if c.snap.ActiveTasks > 0 {
		c.snap.State = StateControlled
	} else {
		c.snap.State = StateIdle
	}
	c.snap.AutoResumeAtMs = 0
	c.snap.Reason = ""
	c.snap.UpdatedAtMs = c.now().UnixMilli()
	c.writeDiskLocked()
	c.broadcastLocked()
	cb, snap := c.onChange, c.snap
	c.mu.Unlock()
	c.notify(cb, snap)
	return snap
}

// SetAutoPauseEnabled updates the user-configurable active auto-pause toggle (default true).
func (c *Controller) SetAutoPauseEnabled(enabled bool) Snapshot {
	c.mu.Lock()
	c.syncFromDiskLocked()
	c.snap.AutoPauseEnabled = enabled
	if !enabled && c.snap.State == StatePausedAutoIdle {
		if c.snap.ActiveTasks > 0 {
			c.snap.State = StateControlled
		} else {
			c.snap.State = StateIdle
		}
		c.snap.AutoResumeAtMs = 0
		c.snap.Reason = ""
		c.broadcastLocked()
	}
	c.snap.UpdatedAtMs = c.now().UnixMilli()
	c.writeDiskLocked()
	cb, snap := c.onChange, c.snap
	c.mu.Unlock()
	c.notify(cb, snap)
	return snap
}

// TriggerAutoPause enters (or refreshes) PAUSED_AUTO_IDLE when user input is detected
// on the same Space as the controlled window. Never overrides PAUSED_MANUAL.
func (c *Controller) TriggerAutoPause(sameSpace bool) (Snapshot, bool) {
	c.mu.Lock()
	c.syncFromDiskLocked()
	if !c.snap.AutoPauseEnabled || !sameSpace {
		snap := c.snap
		c.mu.Unlock()
		return snap, false
	}
	if c.snap.State == StatePausedManual || c.snap.State == StateIdle {
		snap := c.snap
		c.mu.Unlock()
		return snap, false
	}
	now := c.now()
	resumeSec := c.snap.AutoResumeSec
	if resumeSec <= 0 {
		resumeSec = DefaultAutoResumeSec
	}
	c.snap.State = StatePausedAutoIdle
	c.snap.AutoResumeAtMs = now.Add(time.Duration(resumeSec) * time.Second).UnixMilli()
	c.snap.Reason = "检测到同桌面键鼠活跃，已临时暂停"
	c.snap.UpdatedAtMs = now.UnixMilli()
	c.writeDiskLocked()
	c.broadcastLocked()
	cb, snap := c.onChange, c.snap
	c.mu.Unlock()
	c.notify(cb, snap)
	return snap, true
}

func (c *Controller) tickLocked(now time.Time) bool {
	if c.snap.State != StatePausedAutoIdle {
		return false
	}
	if c.snap.AutoResumeAtMs > 0 && now.UnixMilli() >= c.snap.AutoResumeAtMs {
		if c.snap.ActiveTasks > 0 {
			c.snap.State = StateControlled
		} else {
			c.snap.State = StateIdle
		}
		c.snap.AutoResumeAtMs = 0
		c.snap.Reason = ""
		c.snap.UpdatedAtMs = now.UnixMilli()
		c.writeDiskLocked()
		c.broadcastLocked()
		return true
	}
	return false
}

// Tick reloads disk state and advances auto-resume countdown if expired.
func (c *Controller) Tick() Snapshot {
	c.mu.Lock()
	diskChanged := c.syncFromDiskLocked()
	timerChanged := c.tickLocked(c.now())
	cb, snap := c.onChange, c.snap
	c.mu.Unlock()
	if diskChanged || timerChanged {
		c.notify(cb, snap)
	}
	return snap
}

// WaitIfPaused suspends the caller while takeover is paused, waking as soon as
// takeover resumes (either locally or via takeover.json) or ctx is cancelled.
func (c *Controller) WaitIfPaused(ctx context.Context) error {
	for {
		c.mu.Lock()
		c.syncFromDiskLocked()
		c.tickLocked(c.now())
		if !c.snap.IsPaused() {
			c.mu.Unlock()
			return nil
		}
		ch := c.wakeCh
		c.mu.Unlock()

		timer := time.NewTimer(DefaultPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-ch:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// IdleReader returns seconds elapsed since the last hardware keyboard/mouse event.
type IdleReader interface {
	IdleSeconds(ctx context.Context) (float64, error)
}

// SameSpaceChecker reports whether the user's active macOS Space contains targetPID's window.
type SameSpaceChecker interface {
	IsSameSpace(ctx context.Context, targetPID int) (sameSpace bool, supported bool, err error)
}

// ActivityMonitor polls user input activity and triggers PAUSED_AUTO_IDLE ONLY when
// AutoPauseEnabled is true and the user is on the same Space as the controlled window.
type ActivityMonitor struct {
	ctrl            *Controller
	idleReader      IdleReader
	spaceChecker    SameSpaceChecker
	activeThreshold time.Duration
}

// NewActivityMonitor constructs an ActivityMonitor.
func NewActivityMonitor(ctrl *Controller, idle IdleReader, space SameSpaceChecker) *ActivityMonitor {
	return &ActivityMonitor{
		ctrl:            ctrl,
		idleReader:      idle,
		spaceChecker:    space,
		activeThreshold: 400 * time.Millisecond,
	}
}

// PollOnce runs one sampling cycle. Safe for deterministic unit tests.
func (m *ActivityMonitor) PollOnce(ctx context.Context) Snapshot {
	snap := m.ctrl.Tick()
	if !snap.AutoPauseEnabled {
		return snap
	}
	if snap.State != StateControlled && snap.State != StatePausedAutoIdle {
		return snap
	}
	if m.idleReader == nil {
		return snap
	}
	idleSec, err := m.idleReader.IdleSeconds(ctx)
	if err != nil {
		return snap
	}
	if idleSec >= m.activeThreshold.Seconds() {
		return snap
	}
	sameSpace := true
	if m.spaceChecker != nil && snap.TargetPID > 0 {
		if same, supported, err := m.spaceChecker.IsSameSpace(ctx, snap.TargetPID); err == nil && supported {
			sameSpace = same
		}
	}
	if !sameSpace {
		return snap
	}
	updated, _ := m.ctrl.TriggerAutoPause(true)
	return updated
}
