package main

import (
	_ "embed"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
)

//go:embed frontend/index.html
var indexHTML string

var windowFocusedEvent = mygo.NewEvent[bool]("window-focused")

func main() {
	svc := NewConfigService(func() {
		mygo.App.Quit()
	})
	mygo.Bind(svc)

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:          "Gemini ACP 配置",
			Width:          840,
			Height:         590,
			MinWidth:       840,
			MinHeight:      590,
			TitleBarStyle:  mygo.TitleBarHiddenInset,
			TitleBarHeight: 48,
		})
		svc.attachMainWindow(win)
		win.OnFocus(func() {
			_ = windowFocusedEvent.Emit(win, true)
		})
		// Disposable tool: closing the window exits the app completely (no background resident).
		win.OnClosed(func() {
			svc.CloseAccessibilityGuide()
			svc.CloseTakeoverOverlays()
			svc.CloseChatClient()
			mygo.App.Quit()
		})
		win.Page().LoadHTML(indexHTML, "mygo://localhost/")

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
