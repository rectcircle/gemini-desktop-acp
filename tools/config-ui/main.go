package main

import (
	_ "embed"
	"fmt"
	"log"
	"os"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

//go:embed frontend/index.html
var indexHTML string

var windowFocusedEvent = mygo.NewEvent[bool]("window-focused")

// newLockFreeRevealOnce guarantees show runs at most once without holding a mutex
// across main-thread mygo calls.
// GUARDRAIL: Never wrap win.Show()/win.IsDestroyed() in sync.Once when invoked from both
// the AppKit main thread (OnReadyToShow) and a background timer goroutine (time.AfterFunc):
// sync.Once holds a mutex while the timer goroutine blocks inside mygo.onMain waiting for
// the main thread, causing an AB-BA deadlock if OnReadyToShow arrives on the main thread.
func newLockFreeRevealOnce(show func(source string)) func(source string) {
	var revealed atomic.Bool
	return func(source string) {
		if !revealed.CompareAndSwap(false, true) {
			return
		}
		show(source)
	}
}

func main() {
	for _, arg := range os.Args[1:] {
		if arg == "--update-check" {
			os.Exit(runBackgroundUpdateCheck())
		}
	}

	bootStart := time.Now()
	benchStartup := os.Getenv("GEMINI_CONFIG_UI_STARTUP_BENCH") == "1"

	svc := NewConfigService(func() {
		mygo.App.Quit()
	})
	mygo.Bind(svc)

	mygo.App.WhenReady(func() {
		if benchStartup {
			fmt.Fprintf(os.Stderr, "[startup-bench] when_ready_ms=%d\n", time.Since(bootStart).Milliseconds())
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "Gemini ACP",
			Width:           840,
			Height:          590,
			MinWidth:        840,
			MinHeight:       590,
			TitleBarStyle:   mygo.TitleBarHiddenInset,
			TitleBarHeight:  48,
			BackgroundColor: "light-dark(#f5f5f7, #1c1c1e)",
			Hidden:          true,
		})
		var fallbackTimer atomic.Pointer[time.Timer]
		revealWindow := newLockFreeRevealOnce(func(source string) {
			if t := fallbackTimer.Load(); t != nil {
				t.Stop()
			}
			if benchStartup {
				fmt.Fprintf(os.Stderr, "[startup-bench] reveal(%s)_ms=%d\n", source, time.Since(bootStart).Milliseconds())
			}
			if !win.IsDestroyed() {
				win.Show()
			}
		})
		win.OnReadyToShow(func() {
			revealWindow("ready_to_show")
		})
		// Safety net: ensure window always appears even if dom-ready is delayed.
		fallbackTimer.Store(time.AfterFunc(1500*time.Millisecond, func() {
			revealWindow("fallback_timeout")
		}))

		win.OnFocus(func() {
			_ = windowFocusedEvent.Emit(win, true)
		})
		// Disposable tool: closing the window exits the app completely (no background resident).
		win.OnClosed(func() {
			svc.CloseAccessibilityGuide()
			svc.CloseTakeoverOverlays()
			svc.CloseUpdateDialog()
			svc.CloseChatClient()
			mygo.App.Quit()
		})

		// Kick off HTML loading immediately before attaching background watchers.
		win.Page().LoadHTML(indexHTML, "mygo://localhost/")
		if benchStartup {
			fmt.Fprintf(os.Stderr, "[startup-bench] load_html_ms=%d\n", time.Since(bootStart).Milliseconds())
		}
		svc.attachMainWindow(win)

		// Self-test flag for automated smoke verification without leaving a window open.
		if os.Getenv("GEMINI_CONFIG_UI_SMOKE_EXIT") == "1" {
			time.AfterFunc(500*time.Millisecond, func() {
				win.Close()
				mygo.App.Quit()
			})
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
