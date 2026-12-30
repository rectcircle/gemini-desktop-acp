//go:build darwin

package main

import (
	"math"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	cfNumberSInt32Type                  = 3
	cfStringEncodingUTF8                = 0x08000100
	cgWindowListOptionOnScreenOnly      = 1
	cgWindowListExcludeDesktopElements  = 16
	cgNullWindowID                      = 0
	axErrorSuccess                      = 0
	axValueTypeCGPoint                  = 1
	axValueTypeCGSize                   = 2
	procPIDPathInfoMaxSize              = 4096
)

type cgPoint struct {
	X float64
	Y float64
}

type cgSize struct {
	Width  float64
	Height float64
}

type cgRect struct {
	Origin cgPoint
	Size   cgSize
}

type darwinWindowAPIs struct {
	ready bool

	procPIDPath func(pid int32, buf *byte, bufSize uint32) int32

	cfArrayGetCount          func(arr uintptr) int
	cfArrayGetValueAtIndex   func(arr uintptr, idx int) uintptr
	cfDictionaryGetValue     func(dict uintptr, key uintptr) uintptr
	cfNumberGetValue         func(num uintptr, typ int, valPtr unsafe.Pointer) bool
	cfGetTypeID              func(cf uintptr) uintptr
	cfArrayGetTypeID         func() uintptr
	cfDictionaryGetTypeID    func() uintptr
	cfRetain                 func(cf uintptr) uintptr
	cfRelease                func(cf uintptr)
	cfStringCreateWithCString func(alloc uintptr, s string, encoding uint32) uintptr

	cgWindowListCopyWindowInfo            func(option uint32, relativeTo uint32) uintptr
	cgRectMakeWithDictionaryRepresentation func(dict uintptr, rect *cgRect) bool

	axIsProcessTrusted           func() bool
	axUIElementCreateApplication func(pid int32) uintptr
	axUIElementCopyAttributeValue func(el uintptr, attr uintptr, val *uintptr) int32
	axUIElementSetAttributeValue  func(el uintptr, attr uintptr, val uintptr) int32
	axValueCreate                func(typ int32, valPtr unsafe.Pointer) uintptr
	axValueGetValue              func(val uintptr, typ int32, valPtr unsafe.Pointer) bool

	kCGWindowLayer    uintptr
	kCGWindowOwnerPID uintptr
	kCGWindowBounds   uintptr

	kAXWindowsAttribute       uintptr
	kAXFocusedWindowAttribute uintptr
	kAXMainWindowAttribute    uintptr
	kAXPositionAttribute      uintptr
	kAXSizeAttribute          uintptr
}

var (
	darwinAPIsOnce sync.Once
	darwinAPIs     darwinWindowAPIs
)

func loadDarwinWindowAPIs() *darwinWindowAPIs {
	darwinAPIsOnce.Do(func() {
		libSys, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		as, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY)
		if err != nil {
			return
		}

		purego.RegisterLibFunc(&darwinAPIs.procPIDPath, libSys, "proc_pidpath")

		purego.RegisterLibFunc(&darwinAPIs.cfArrayGetCount, cf, "CFArrayGetCount")
		purego.RegisterLibFunc(&darwinAPIs.cfArrayGetValueAtIndex, cf, "CFArrayGetValueAtIndex")
		purego.RegisterLibFunc(&darwinAPIs.cfDictionaryGetValue, cf, "CFDictionaryGetValue")
		purego.RegisterLibFunc(&darwinAPIs.cfNumberGetValue, cf, "CFNumberGetValue")
		purego.RegisterLibFunc(&darwinAPIs.cfGetTypeID, cf, "CFGetTypeID")
		purego.RegisterLibFunc(&darwinAPIs.cfArrayGetTypeID, cf, "CFArrayGetTypeID")
		purego.RegisterLibFunc(&darwinAPIs.cfDictionaryGetTypeID, cf, "CFDictionaryGetTypeID")
		purego.RegisterLibFunc(&darwinAPIs.cfRetain, cf, "CFRetain")
		purego.RegisterLibFunc(&darwinAPIs.cfRelease, cf, "CFRelease")
		purego.RegisterLibFunc(&darwinAPIs.cfStringCreateWithCString, cf, "CFStringCreateWithCString")

		purego.RegisterLibFunc(&darwinAPIs.cgWindowListCopyWindowInfo, cg, "CGWindowListCopyWindowInfo")
		purego.RegisterLibFunc(&darwinAPIs.cgRectMakeWithDictionaryRepresentation, cg, "CGRectMakeWithDictionaryRepresentation")

		purego.RegisterLibFunc(&darwinAPIs.axIsProcessTrusted, as, "AXIsProcessTrusted")
		purego.RegisterLibFunc(&darwinAPIs.axUIElementCreateApplication, as, "AXUIElementCreateApplication")
		purego.RegisterLibFunc(&darwinAPIs.axUIElementCopyAttributeValue, as, "AXUIElementCopyAttributeValue")
		purego.RegisterLibFunc(&darwinAPIs.axUIElementSetAttributeValue, as, "AXUIElementSetAttributeValue")
		purego.RegisterLibFunc(&darwinAPIs.axValueCreate, as, "AXValueCreate")
		purego.RegisterLibFunc(&darwinAPIs.axValueGetValue, as, "AXValueGetValue")

		symLayer, err1 := purego.Dlsym(cg, "kCGWindowLayer")
		symPID, err2 := purego.Dlsym(cg, "kCGWindowOwnerPID")
		symBounds, err3 := purego.Dlsym(cg, "kCGWindowBounds")
		if err1 != nil || err2 != nil || err3 != nil {
			return
		}
		darwinAPIs.kCGWindowLayer = readSymUintptr(symLayer)
		darwinAPIs.kCGWindowOwnerPID = readSymUintptr(symPID)
		darwinAPIs.kCGWindowBounds = readSymUintptr(symBounds)

		darwinAPIs.kAXWindowsAttribute = darwinAPIs.cfStringCreateWithCString(0, "AXWindows", cfStringEncodingUTF8)
		darwinAPIs.kAXFocusedWindowAttribute = darwinAPIs.cfStringCreateWithCString(0, "AXFocusedWindow", cfStringEncodingUTF8)
		darwinAPIs.kAXMainWindowAttribute = darwinAPIs.cfStringCreateWithCString(0, "AXMainWindow", cfStringEncodingUTF8)
		darwinAPIs.kAXPositionAttribute = darwinAPIs.cfStringCreateWithCString(0, "AXPosition", cfStringEncodingUTF8)
		darwinAPIs.kAXSizeAttribute = darwinAPIs.cfStringCreateWithCString(0, "AXSize", cfStringEncodingUTF8)

		darwinAPIs.ready = true
	})
	return &darwinAPIs
}

func readSymUintptr(addr uintptr) uintptr {
	return *(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&addr)))
}

func (a *darwinWindowAPIs) isSystemSettingsPID(pid int32) bool {
	if pid <= 0 {
		return false
	}
	var buf [procPIDPathInfoMaxSize]byte
	n := a.procPIDPath(pid, &buf[0], uint32(len(buf)))
	if n <= 0 {
		return false
	}
	p := string(buf[:n])
	return strings.Contains(p, "/System Settings.app/") || strings.Contains(p, "/System Preferences.app/")
}

func (a *darwinWindowAPIs) findSystemSettingsWindow() (pid int32, rect syncRect, ok bool) {
	if !a.ready {
		return 0, syncRect{}, false
	}
	list := a.cgWindowListCopyWindowInfo(cgWindowListOptionOnScreenOnly|cgWindowListExcludeDesktopElements, cgNullWindowID)
	if list == 0 {
		return 0, syncRect{}, false
	}
	defer a.cfRelease(list)

	dictTypeID := a.cfDictionaryGetTypeID()
	count := a.cfArrayGetCount(list)
	for i := 0; i < count; i++ {
		dict := a.cfArrayGetValueAtIndex(list, i)
		if dict == 0 || a.cfGetTypeID(dict) != dictTypeID {
			continue
		}

		layerRef := a.cfDictionaryGetValue(dict, a.kCGWindowLayer)
		var layer int32 = -1
		if layerRef == 0 || !a.cfNumberGetValue(layerRef, cfNumberSInt32Type, unsafe.Pointer(&layer)) || layer != 0 {
			continue
		}

		pidRef := a.cfDictionaryGetValue(dict, a.kCGWindowOwnerPID)
		var winPID int32
		if pidRef == 0 || !a.cfNumberGetValue(pidRef, cfNumberSInt32Type, unsafe.Pointer(&winPID)) {
			continue
		}
		if !a.isSystemSettingsPID(winPID) {
			continue
		}

		boundsDict := a.cfDictionaryGetValue(dict, a.kCGWindowBounds)
		if boundsDict == 0 {
			continue
		}
		var b cgRect
		if !a.cgRectMakeWithDictionaryRepresentation(boundsDict, &b) {
			continue
		}
		if b.Size.Width < 300 || b.Size.Height < 200 {
			continue
		}

		return winPID, syncRect{
			X:      int(math.Round(b.Origin.X)),
			Y:      int(math.Round(b.Origin.Y)),
			Width:  int(math.Round(b.Size.Width)),
			Height: int(math.Round(b.Size.Height)),
		}, true
	}
	return 0, syncRect{}, false
}

func (a *darwinWindowAPIs) setSystemSettingsPosition(pid int32, x, y int) bool {
	if !a.ready || pid <= 0 || !a.axIsProcessTrusted() {
		return false
	}

	app := a.axUIElementCreateApplication(pid)
	if app == 0 {
		return false
	}
	defer a.cfRelease(app)

	var targetWin uintptr
	var winsRef uintptr
	if a.axUIElementCopyAttributeValue(app, a.kAXWindowsAttribute, &winsRef) == axErrorSuccess && winsRef != 0 {
		if a.cfGetTypeID(winsRef) == a.cfArrayGetTypeID() {
			count := a.cfArrayGetCount(winsRef)
			for i := 0; i < count; i++ {
				w := a.cfArrayGetValueAtIndex(winsRef, i)
				if w == 0 {
					continue
				}
				var sizeRef uintptr
				var sz cgSize
				if a.axUIElementCopyAttributeValue(w, a.kAXSizeAttribute, &sizeRef) == axErrorSuccess && sizeRef != 0 {
					a.axValueGetValue(sizeRef, axValueTypeCGSize, unsafe.Pointer(&sz))
					a.cfRelease(sizeRef)
				}
				if sz.Width >= 300 && sz.Height >= 200 {
					targetWin = a.cfRetain(w)
					break
				}
			}
			if targetWin == 0 && count > 0 {
				if w := a.cfArrayGetValueAtIndex(winsRef, 0); w != 0 {
					targetWin = a.cfRetain(w)
				}
			}
		}
		a.cfRelease(winsRef)
	}

	if targetWin == 0 {
		var focusedRef uintptr
		if a.axUIElementCopyAttributeValue(app, a.kAXFocusedWindowAttribute, &focusedRef) == axErrorSuccess && focusedRef != 0 {
			targetWin = focusedRef
		}
	}
	if targetWin == 0 {
		var mainRef uintptr
		if a.axUIElementCopyAttributeValue(app, a.kAXMainWindowAttribute, &mainRef) == axErrorSuccess && mainRef != 0 {
			targetWin = mainRef
		}
	}
	if targetWin == 0 {
		return false
	}
	defer a.cfRelease(targetWin)

	pt := cgPoint{X: float64(x), Y: float64(y)}
	posVal := a.axValueCreate(axValueTypeCGPoint, unsafe.Pointer(&pt))
	if posVal == 0 {
		return false
	}
	defer a.cfRelease(posVal)

	return a.axUIElementSetAttributeValue(targetWin, a.kAXPositionAttribute, posVal) == axErrorSuccess
}

type darwinSettingsWindow struct {
	mu      sync.Mutex
	lastPID int32
}

func newSystemSettingsWindow() systemSettingsWindow {
	return &darwinSettingsWindow{}
}

func (d *darwinSettingsWindow) Bounds() (syncRect, bool) {
	apis := loadDarwinWindowAPIs()
	pid, rect, ok := apis.findSystemSettingsWindow()
	if !ok {
		return syncRect{}, false
	}
	d.mu.Lock()
	d.lastPID = pid
	d.mu.Unlock()
	return rect, true
}

func (d *darwinSettingsWindow) SetPosition(x, y int) bool {
	apis := loadDarwinWindowAPIs()
	d.mu.Lock()
	pid := d.lastPID
	d.mu.Unlock()

	if pid <= 0 {
		var ok bool
		pid, _, ok = apis.findSystemSettingsWindow()
		if !ok {
			return false
		}
		d.mu.Lock()
		d.lastPID = pid
		d.mu.Unlock()
	}

	if apis.setSystemSettingsPosition(pid, x, y) {
		return true
	}

	// Retry once in case System Settings restarted with a new PID.
	newPID, _, ok := apis.findSystemSettingsWindow()
	if !ok || newPID == pid {
		return false
	}
	d.mu.Lock()
	d.lastPID = newPID
	d.mu.Unlock()
	return apis.setSystemSettingsPosition(newPID, x, y)
}

func (a *darwinWindowAPIs) isGeminiPID(pid int32, targetPID int) bool {
	if pid <= 0 {
		return false
	}
	if targetPID > 0 && int(pid) == targetPID {
		return true
	}
	var buf [procPIDPathInfoMaxSize]byte
	n := a.procPIDPath(pid, &buf[0], procPIDPathInfoMaxSize)
	if n <= 0 {
		return false
	}
	low := strings.ToLower(string(buf[:n]))
	if strings.Contains(low, "geminiacpconfig") || strings.Contains(low, "gemini-desktop-acp") || strings.Contains(low, "gemini-ax-helper") {
		return false
	}
	if strings.Contains(low, "/gemini.app/contents/macos/") || strings.Contains(low, "/gemini-proxy.app/contents/macos/") {
		return true
	}
	return strings.Contains(low, "veneer") && strings.Contains(low, "gemini") && strings.Contains(low, "/contents/macos/")
}

// queryVisibleGeminiWindow inspects on-screen normal-layer windows on the current
// macOS Space in front-to-back Z-order.
//   - visible: true whenever a Gemini window (official or Veneer clone) is open and
//     on-screen on the current Space (false if closed, minimized, hidden, or on another Space).
//   - frontmost: true only when Gemini is the top-most non-self window on the current Space.
func queryVisibleGeminiWindow(targetPID int) (rect syncRect, visible bool, frontmost bool) {
	apis := loadDarwinWindowAPIs()
	if !apis.ready {
		return syncRect{}, false, false
	}
	list := apis.cgWindowListCopyWindowInfo(cgWindowListOptionOnScreenOnly|cgWindowListExcludeDesktopElements, cgNullWindowID)
	if list == 0 {
		return syncRect{}, false, false
	}
	defer apis.cfRelease(list)

	dictTypeID := apis.cfDictionaryGetTypeID()
	count := apis.cfArrayGetCount(list)
	seenOther := false
	for i := 0; i < count; i++ {
		dict := apis.cfArrayGetValueAtIndex(list, i)
		if dict == 0 || apis.cfGetTypeID(dict) != dictTypeID {
			continue
		}
		layerRef := apis.cfDictionaryGetValue(dict, apis.kCGWindowLayer)
		var layer int32 = -1
		if layerRef == 0 || !apis.cfNumberGetValue(layerRef, cfNumberSInt32Type, unsafe.Pointer(&layer)) || layer != 0 {
			continue
		}
		pidRef := apis.cfDictionaryGetValue(dict, apis.kCGWindowOwnerPID)
		var winPID int32
		if pidRef == 0 || !apis.cfNumberGetValue(pidRef, cfNumberSInt32Type, unsafe.Pointer(&winPID)) || winPID <= 0 {
			continue
		}
		boundsDict := apis.cfDictionaryGetValue(dict, apis.kCGWindowBounds)
		if boundsDict == 0 {
			continue
		}
		var b cgRect
		if !apis.cgRectMakeWithDictionaryRepresentation(boundsDict, &b) {
			continue
		}
		if b.Size.Width < 200 || b.Size.Height < 150 {
			continue
		}
		if apis.isGeminiPID(winPID, targetPID) {
			return syncRect{
				X:      int(math.Round(b.Origin.X)),
				Y:      int(math.Round(b.Origin.Y)),
				Width:  int(math.Round(b.Size.Width)),
				Height: int(math.Round(b.Size.Height)),
			}, true, !seenOther
		}
		seenOther = true
	}
	return syncRect{}, false, false
}
