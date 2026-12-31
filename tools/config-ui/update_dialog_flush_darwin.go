//go:build darwin

package main

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

const nsWindowOcclusionStateVisible = 1 << 1

var (
	updateFlushOnce    sync.Once
	updateFlushReady   bool
	selContentView     objc.SEL
	selSubviews        objc.SEL
	selCount           objc.SEL
	selObjectAtIndex   objc.SEL
	selIsKindOfClass   objc.SEL
	selOcclusionState  objc.SEL
	selMouseExited     objc.SEL
	selUpdateLayer     objc.SEL
	selSetNeedsDisplay objc.SEL
)

func initUpdateFlushObjC() bool {
	updateFlushOnce.Do(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY); err != nil {
			return
		}
		selContentView = objc.RegisterName("contentView")
		selSubviews = objc.RegisterName("subviews")
		selCount = objc.RegisterName("count")
		selObjectAtIndex = objc.RegisterName("objectAtIndex:")
		selIsKindOfClass = objc.RegisterName("isKindOfClass:")
		selOcclusionState = objc.RegisterName("occlusionState")
		selMouseExited = objc.RegisterName("mouseExited:")
		selUpdateLayer = objc.RegisterName("updateLayer")
		selSetNeedsDisplay = objc.RegisterName("setNeedsDisplay:")
		updateFlushReady = true
	})
	return updateFlushReady
}

func findMyGoSurfaceView(contentView objc.ID) objc.ID {
	if contentView == 0 {
		return 0
	}
	surfaceCls := objc.GetClass("MyGoSurfaceView")
	if surfaceCls == 0 {
		return 0
	}
	if objc.Send[bool](contentView, selIsKindOfClass, uintptr(surfaceCls)) {
		return contentView
	}
	subviews := contentView.Send(selSubviews)
	if subviews == 0 {
		return 0
	}
	n := int(objc.Send[uintptr](subviews, selCount))
	for i := 0; i < n; i++ {
		sub := subviews.Send(selObjectAtIndex, uintptr(i))
		if sub != 0 && objc.Send[bool](sub, selIsKindOfClass, uintptr(surfaceCls)) {
			return sub
		}
	}
	return 0
}

// flushUpdateDialogSurface ensures the native MyGo UI surface lays out, paints,
// presents, and updates its macOS Accessibility tree even when the dialog window
// is occluded (covered by another app window, on another Space, or under
// background automation), where MyGo's windowHost.holds() otherwise defers
// programmatic w.Update/w.Invalidate frames indefinitely.
// Must be called on the main thread outside reactive.Handle.
func flushUpdateDialogSurface(w *mygo.Window) {
	if w == nil || w.IsDestroyed() || !initUpdateFlushObjC() {
		return
	}
	nsWin := objc.ID(w.NativeHandle())
	if nsWin == 0 {
		return
	}
	cv := nsWin.Send(selContentView)
	sv := findMyGoSurfaceView(cv)
	if sv == 0 {
		return
	}
	occ := objc.Send[uintptr](nsWin, selOcclusionState)
	if occ&nsWindowOcclusionStateVisible == 0 {
		// Window is occluded: send a harmless PointerLeave so windowHost.inputDue
		// allows this single frame past holds(), then invoke updateLayer so
		// Metal/CG pixels and the AX tree refresh immediately without raising
		// the window or stealing focus.
		sv.Send(selMouseExited, objc.ID(0))
		sv.Send(selUpdateLayer)
		return
	}
	// Window is visible: mark display needed to recover from any paused display
	// link or held frame after display sleep / occlusion transitions.
	sv.Send(selSetNeedsDisplay, true)
}
