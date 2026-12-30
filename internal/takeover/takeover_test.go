package takeover

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

type fakeIdleReader struct {
	secs float64
}

func (f *fakeIdleReader) IdleSeconds(context.Context) (float64, error) {
	return f.secs, nil
}

type fakeSpaceChecker struct {
	same      bool
	supported bool
}

func (f *fakeSpaceChecker) IsSameSpace(context.Context, int) (bool, bool, error) {
	return f.same, f.supported, nil
}

func TestStateMachine_ManualPauseAndReject(t *testing.T) {
	now := time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
	ctrl := NewController("", true, 5)
	ctrl.nowFn = func() time.Time { return now }

	if got := ctrl.Snapshot().State; got != StateIdle {
		t.Fatalf("initial state = %q, want idle", got)
	}

	if err := ctrl.BeginTask(1234); err != nil {
		t.Fatalf("BeginTask unexpected err: %v", err)
	}
	if got := ctrl.Snapshot().State; got != StateControlled {
		t.Fatalf("after BeginTask state = %q, want controlled", got)
	}

	// Manual pause immediately lifts veil and rejects new tasks with exact copy.
	ctrl.PauseManual("")
	if got := ctrl.Snapshot().State; got != StatePausedManual {
		t.Fatalf("after PauseManual state = %q, want paused_manual", got)
	}
	err := ctrl.BeginTask(1234)
	if !errors.Is(err, ErrPaused) || err.Error() != PausedRejectMessage {
		t.Fatalf("BeginTask while paused err = %v, want %q", err, PausedRejectMessage)
	}

	// Manual pause MUST NEVER auto-resume even after long idle.
	now = now.Add(10 * time.Minute)
	if got := ctrl.Tick().State; got != StatePausedManual {
		t.Fatalf("manual pause auto-resumed to %q; must stay paused_manual", got)
	}

	// Manual resume returns to CONTROLLED because active_tasks == 1.
	ctrl.Resume()
	if got := ctrl.Snapshot().State; got != StateControlled {
		t.Fatalf("after Resume state = %q, want controlled", got)
	}

	ctrl.EndTask()
	if got := ctrl.Snapshot().State; got != StateIdle {
		t.Fatalf("after EndTask state = %q, want idle", got)
	}
}

func TestActivityMonitor_SameSpaceOnlyAndToggleable(t *testing.T) {
	now := time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
	ctrl := NewController("", true, 5)
	ctrl.nowFn = func() time.Time { return now }

	_ = ctrl.BeginTask(4242)

	idle := &fakeIdleReader{secs: 0.05} // Active input!
	space := &fakeSpaceChecker{same: false, supported: true}
	mon := NewActivityMonitor(ctrl, idle, space)

	// User on Space 1 while controlled window is on Space 2: MUST NOT auto-pause.
	snap := mon.PollOnce(context.Background())
	if snap.State != StateControlled {
		t.Fatalf("different Space triggered auto-pause: state=%q, want controlled", snap.State)
	}

	// User switches to same Space as controlled window: MUST auto-pause.
	space.same = true
	snap = mon.PollOnce(context.Background())
	if snap.State != StatePausedAutoIdle {
		t.Fatalf("same Space active input state=%q, want paused_auto_idle", snap.State)
	}
	if err := ctrl.CheckAcceptable(); !errors.Is(err, ErrPaused) {
		t.Fatalf("CheckAcceptable while auto-paused err=%v, want ErrPaused", err)
	}

	// After 4 seconds idle: still paused.
	now = now.Add(4 * time.Second)
	idle.secs = 4.0
	if got := mon.PollOnce(context.Background()).State; got != StatePausedAutoIdle {
		t.Fatalf("after 4s state=%q, want paused_auto_idle", got)
	}

	// After 5 seconds idle: auto-resumes to CONTROLLED.
	now = now.Add(1 * time.Second)
	idle.secs = 5.0
	if got := mon.PollOnce(context.Background()).State; got != StateControlled {
		t.Fatalf("after 5s idle state=%q, want controlled", got)
	}

	// Toggle auto-pause OFF: active input on same Space MUST NOT pause.
	ctrl.SetAutoPauseEnabled(false)
	idle.secs = 0.05
	if got := mon.PollOnce(context.Background()).State; got != StateControlled {
		t.Fatalf("with auto-pause disabled state=%q, want controlled", got)
	}
}

func TestCrossProcessSyncViaFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "takeover.json")

	acpCtrl := NewController(path, true, 5)
	uiCtrl := NewController(path, true, 5)

	if err := acpCtrl.BeginTask(999); err != nil {
		t.Fatalf("BeginTask: %v", err)
	}
	// Ensure UI timestamp is strictly newer when clicking Pause.
	time.Sleep(2 * time.Millisecond)
	uiCtrl.PauseManual("浮窗手动暂停")

	if err := acpCtrl.CheckAcceptable(); !errors.Is(err, ErrPaused) {
		t.Fatalf("acpCtrl did not observe UI manual pause via takeover.json: err=%v", err)
	}

	// WaitIfPaused unblocks when UI resumes.
	done := make(chan error, 1)
	go func() {
		done <- acpCtrl.WaitIfPaused(context.Background())
	}()

	time.Sleep(10 * time.Millisecond)
	uiCtrl.Resume()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("WaitIfPaused returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("WaitIfPaused did not wake up after UI resume")
	}
}

func TestEvaluateDegradation_TriggersFallbackGuide(t *testing.T) {
	// Case 1: SIP / entitlement blocks SLSSpaceCreate on macOS 27.2.1
	res := EvaluateDegradation(SpaceProbeResult{
		MacOSVersion:       "27.2.1",
		FrameworkLoaded:    true,
		ConnectionID:       1001,
		CanDetectSameSpace: true,
		CanCreateSpace:     false,
		CanMoveWindow:      false,
	})
	if !res.Degraded {
		t.Fatalf("expected Degraded=true when CanCreateSpace=false")
	}
	if len(res.GuideSteps) != 2 {
		t.Fatalf("expected 2 Mission Control fallback steps, got %d", len(res.GuideSteps))
	}

	// Case 2: All capabilities working -> not degraded
	okRes := EvaluateDegradation(SpaceProbeResult{
		MacOSVersion:       "14.4.1",
		FrameworkLoaded:    true,
		ConnectionID:       1001,
		CanDetectSameSpace: true,
		CanCreateSpace:     true,
		CanMoveWindow:      true,
	})
	if okRes.Degraded {
		t.Fatalf("expected Degraded=false when all capabilities work")
	}
}
