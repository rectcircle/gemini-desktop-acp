//go:build darwin

package installer

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	appKitOnce  sync.Once
	appKitReady bool
)

func ensureAppKitLoaded() bool {
	appKitOnce.Do(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY); err == nil {
			appKitReady = true
		}
	})
	return appKitReady
}

// activateProcessByPID brings an already-running macOS GUI process to the foreground
// via NSRunningApplication without ever launching a new app bundle.
func activateProcessByPID(pid int) bool {
	if pid <= 0 || !ensureAppKitLoaded() {
		return false
	}
	cls := objc.GetClass("NSRunningApplication")
	if cls == 0 {
		return false
	}
	app := objc.ID(cls).Send(objc.RegisterName("runningApplicationWithProcessIdentifier:"), int32(pid))
	if app == 0 {
		return false
	}
	// NSApplicationActivateAllWindows (1<<0) | NSApplicationActivateIgnoringOtherApps (1<<1) = 3
	app.Send(objc.RegisterName("activateWithOptions:"), uint64(3))
	return true
}
