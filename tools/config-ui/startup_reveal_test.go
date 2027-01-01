package main

import (
	"sync/atomic"
	"testing"
	"time"
)

// TestLockFreeRevealOnceNoMainThreadDeadlock reproduces the exact AB-BA deadlock
// that occurred when sync.Once wrapped win.Show() (mygo.onMain) across both the
// AppKit main thread (OnReadyToShow) and a background timer goroutine (time.AfterFunc).
//
// Sequence under test:
// 1. Background timer goroutine wins reveal and posts work to mainQueue, waiting on <-done.
// 2. Main thread invokes reveal("ready_to_show") BEFORE draining mainQueue.
// 3. With lock-free atomic.Bool CAS, main thread returns immediately instead of blocking
//    on a mutex held by the background goroutine, then drains mainQueue so both finish.
func TestLockFreeRevealOnceNoMainThreadDeadlock(t *testing.T) {
	mainQueue := make(chan func(), 1)
	bgEnteredShow := make(chan struct{})
	var showCount atomic.Int32
	var winner atomic.Value

	reveal := newLockFreeRevealOnce(func(source string) {
		winner.Store(source)
		close(bgEnteredShow)
		done := make(chan struct{})
		mainQueue <- func() {
			showCount.Add(1)
			close(done)
		}
		<-done
	})

	bgDone := make(chan struct{})
	go func() {
		defer close(bgDone)
		reveal("fallback_timeout")
	}()

	// Wait until background goroutine is inside show() waiting on the main thread.
	select {
	case <-bgEnteredShow:
	case <-time.After(2 * time.Second):
		t.Fatal("background goroutine did not enter show")
	}

	// Simulate AppKit main thread firing OnReadyToShow while background goroutine is blocked in onMain.
	mainReturned := make(chan struct{})
	go func() {
		reveal("ready_to_show")
		close(mainReturned)
	}()

	select {
	case <-mainReturned:
	case <-time.After(1 * time.Second):
		t.Fatal("deadlock: main thread blocked in reveal while background goroutine waits for main thread")
	}

	// Now drain mainQueue (AppKit runloop resuming).
	select {
	case fn := <-mainQueue:
		fn()
	case <-time.After(1 * time.Second):
		t.Fatal("expected queued main-thread show callback")
	}

	select {
	case <-bgDone:
	case <-time.After(1 * time.Second):
		t.Fatal("background goroutine did not unblock after main thread drained queue")
	}

	if got := showCount.Load(); got != 1 {
		t.Fatalf("showCount = %d, want 1", got)
	}
	if got := winner.Load(); got != "fallback_timeout" {
		t.Fatalf("winner = %v, want fallback_timeout", got)
	}
}
