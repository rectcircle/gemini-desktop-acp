//go:build !darwin

package main

type noopSettingsWindow struct{}

func newSystemSettingsWindow() systemSettingsWindow {
	return noopSettingsWindow{}
}

func (noopSettingsWindow) Bounds() (syncRect, bool)  { return syncRect{}, false }
func (noopSettingsWindow) SetPosition(x, y int) bool { return false }

func queryVisibleGeminiWindow(targetPID int) (syncRect, bool, bool) {
	return syncRect{}, false, false
}
