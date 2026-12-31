package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"gemini-desktop-acp-config-ui/internal/cfgstore"
	"gemini-desktop-acp-config-ui/internal/updater"
)

var updateDownloadProgressEvent = mygo.NewEvent[updater.DownloadProgress]("update-download-progress")

// UpdateCheckResponse wraps CheckResult with an optional human-safe error flag for manual checks.
type UpdateCheckResponse struct {
	updater.CheckResult
	Error string `json:"error,omitempty"`
}

func resolveCurrentExecutablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		return resolved
	}
	return exe
}

// resolveAppBundlePath derives the enclosing .app bundle path when running from inside a macOS .app.
func resolveAppBundlePath(execPath string) string {
	p := filepath.Clean(strings.TrimSpace(execPath))
	if p == "" {
		return ""
	}
	// .../Gemini ACP.app/Contents/MacOS/GeminiACP -> .../Gemini ACP.app
	macosDir := filepath.Dir(p)
	contentsDir := filepath.Dir(macosDir)
	appDir := filepath.Dir(contentsDir)
	if strings.HasSuffix(appDir, ".app") && filepath.Base(contentsDir) == "Contents" && filepath.Base(macosDir) == "MacOS" {
		return appDir
	}
	return ""
}

func defaultDownloadsDir() string {
	// Store update artifacts under the user share directory (~/.local/share/gemini-desktop-acp/updates)
	// rather than ~/Downloads so ad-hoc cdhash changes across app updates never re-trigger macOS
	// Files & Folders (Downloads) TCC prompts or block background LaunchAgent pre-downloads.
	return filepath.Join(cfgstore.ShareDir(), "updates")
}

func newDefaultUpdateManager() *updater.Manager {
	execPath := resolveCurrentExecutablePath()
	appPath := resolveAppBundlePath(execPath)
	return updater.NewManager(AppVersion, cfgstore.ShareDir(), defaultDownloadsDir(), appPath)
}

// runBackgroundUpdateCheck executes the headless LaunchAgent --update-check cycle
// without initializing mygo or WKWebView, exiting immediately once done.
func runBackgroundUpdateCheck() int {
	execPath := resolveCurrentExecutablePath()
	mgr := newDefaultUpdateManager()
	la := updater.NewLaunchAgentManager()
	_ = updater.RunBackgroundCheck(context.Background(), mgr, la, execPath, updater.SendNativeNotification)
	return 0
}

func (s *ConfigService) ensureUpdater() *updater.Manager {
	if s.updaterMgr == nil {
		s.updaterMgr = newDefaultUpdateManager()
	}
	return s.updaterMgr
}

func (s *ConfigService) ensureLaunchAgent() *updater.LaunchAgentManager {
	if s.launchAgentMgr == nil {
		s.launchAgentMgr = updater.NewLaunchAgentManager()
	}
	return s.launchAgentMgr
}

// healLaunchAgentIfMoved updates the LaunchAgent plist if auto-updates are enabled and the .app moved.
func (s *ConfigService) healLaunchAgentIfMoved() {
	cfg, _, err := cfgstore.Load(s.configPath)
	if err != nil || !cfg.AutoCheckUpdatesEnabled() {
		return
	}
	execPath := resolveCurrentExecutablePath()
	if execPath == "" || resolveAppBundlePath(execPath) == "" {
		return
	}
	la := s.ensureLaunchAgent()
	if la.NeedsRepair(execPath) {
		if regErr := la.Register(execPath); regErr != nil {
			updater.Logf(s.ensureUpdater().LogPath, "heal launchagent failed exec=%s err=%v", execPath, regErr)
		} else {
			updater.Logf(s.ensureUpdater().LogPath, "heal launchagent repaired exec=%s", execPath)
		}
	}
}

// GetUpdateStatus returns the cached update status without making any network request.
func (s *ConfigService) GetUpdateStatus() UpdateCheckResponse {
	return UpdateCheckResponse{
		CheckResult: s.ensureUpdater().CachedStatus(),
	}
}

// SetUILocale syncs the current UI language ("zh" or "en") to native MyGo dialog windows.
func (s *ConfigService) SetUILocale(locale string) {
	if s.updateDialogMgr != nil {
		s.updateDialogMgr.SetLocale(locale)
	}
}

// OpenUpdateDialog opens the standalone native MyGo UI update dialog for the latest update.
func (s *ConfigService) OpenUpdateDialog() {
	if s.updateDialogMgr == nil {
		return
	}
	res := s.ensureUpdater().CachedStatus()
	if res.HasUpdate && !res.IsDevBuild && strings.TrimSpace(res.LatestVersion) != "" {
		s.updateDialogMgr.Open(res)
	}
}

// CloseUpdateDialog closes the standalone native MyGo UI update dialog if open.
func (s *ConfigService) CloseUpdateDialog() {
	if s.updateDialogMgr != nil {
		s.updateDialogMgr.Close()
	}
}

// CheckForUpdates checks for a new release using the official website _meta/ endpoints.
// When force is false, respects the 24h throttle and exponential failure backoff.
// When an update is available (and not ignored on automatic checks), opens the native MyGo UI update dialog.
func (s *ConfigService) CheckForUpdates(force bool) UpdateCheckResponse {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res, err := s.ensureUpdater().Check(ctx, force)
	resp := UpdateCheckResponse{CheckResult: res}
	if err != nil && force {
		resp.Error = err.Error()
		return resp
	}
	if err == nil && res.HasUpdate && !res.IsDevBuild && strings.TrimSpace(res.LatestVersion) != "" {
		if (force || !res.Ignored) && s.updateDialogMgr != nil && s.mainWin != nil && !s.mainWin.IsDestroyed() {
			s.updateDialogMgr.Open(res)
		}
	}
	return resp
}

// DownloadLatestUpdate downloads and SHA-256 verifies the latest DMG via community proxies with GitHub fallback.
func (s *ConfigService) DownloadLatestUpdate() updater.DownloadResult {
	ctx, cancel := context.WithTimeout(context.Background(), updater.DefaultDownloadTimeout)
	defer cancel()
	var lastEmit time.Time
	lastPct := -1
	res, _ := s.ensureUpdater().DownloadLatest(ctx, func(p updater.DownloadProgress) {
		if s.mainWin == nil || s.mainWin.IsDestroyed() {
			return
		}
		now := time.Now()
		pct := -1
		if p.TotalBytes > 0 {
			pct = int(p.DownloadedBytes * 100 / p.TotalBytes)
			if pct > 100 {
				pct = 100
			}
		}
		isFinal := p.TotalBytes > 0 && p.DownloadedBytes >= p.TotalBytes
		if !isFinal && !lastEmit.IsZero() && now.Sub(lastEmit) < 200*time.Millisecond && (pct < 0 || pct == lastPct) {
			return
		}
		lastEmit = now
		lastPct = pct
		_ = updateDownloadProgressEvent.Emit(s.mainWin, p)
	})
	return res
}

// IgnoreUpdateVersion marks a specific remote version as dismissed by the user.
func (s *ConfigService) IgnoreUpdateVersion(version string) error {
	return s.ensureUpdater().IgnoreVersion(version)
}

// InstallDownloadedUpdate launches the detached swap script to replace the running
// .app bundle after a graceful quit, then exits the app so the swap proceeds cleanly.
// Returns an error without quitting if prerequisites fail so the caller can fall back
// to OpenDownloadedUpdate (manual DMG mount).
func (s *ConfigService) InstallDownloadedUpdate(path string) error {
	if err := s.ensureUpdater().StartSelfInstall(path, os.Getpid()); err != nil {
		return err
	}
	// Gracefully close auxiliary windows and quit the main app loop on a short goroutine
	// so the UI click handler returns cleanly before AppKit tears down the process.
	go func() {
		time.Sleep(80 * time.Millisecond)
		s.CloseAccessibilityGuide()
		s.CloseTakeoverOverlays()
		s.CloseUpdateDialog()
		s.Quit()
	}()
	return nil
}

// OpenDownloadedUpdate mounts/opens the downloaded verified DMG installer directly.
func (s *ConfigService) OpenDownloadedUpdate(path string) error {
	return openDMGInstallerFile(path)
}

// RevealDownloadedUpdate highlights the downloaded verified DMG in Finder.
func (s *ConfigService) RevealDownloadedUpdate(path string) error {
	p := strings.TrimSpace(path)
	if p == "" {
		return fmt.Errorf("empty download path")
	}
	if _, err := os.Stat(p); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		return exec.Command("/usr/bin/open", "-R", p).Start()
	}
	return nil
}

// SetAutoCheckUpdates persists the auto_check_updates toggle and registers or unregisters the macOS LaunchAgent.
// When enabling, LaunchAgent registration succeeds before persisting true so disk/UI/launchd never diverge.
func (s *ConfigService) SetAutoCheckUpdates(enabled bool) (bool, error) {
	cfg, _, _ := cfgstore.Load(s.configPath)
	prev := cfg.AutoCheckUpdatesEnabled()
	la := s.ensureLaunchAgent()
	logPath := s.ensureUpdater().LogPath
	if enabled {
		execPath := resolveCurrentExecutablePath()
		if execPath != "" {
			if err := la.Register(execPath); err != nil {
				updater.Logf(logPath, "set-auto-check-updates(true) register failed: %v", err)
				return prev, err
			}
		}
		cfg.AutoCheckUpdates = cfgstore.BoolPtr(true)
		if err := cfgstore.Save(s.configPath, cfg); err != nil {
			_ = la.Unregister(s.ensureUpdater().DownloadsDir)
			updater.Logf(logPath, "set-auto-check-updates(true) save failed (rolled back launchagent): %v", err)
			return prev, err
		}
		return true, nil
	}

	cfg.AutoCheckUpdates = cfgstore.BoolPtr(false)
	if err := cfgstore.Save(s.configPath, cfg); err != nil {
		updater.Logf(logPath, "set-auto-check-updates(false) save failed: %v", err)
		return prev, err
	}
	if err := la.Unregister(s.ensureUpdater().DownloadsDir); err != nil {
		updater.Logf(logPath, "set-auto-check-updates(false) unregister failed: %v", err)
	}
	return false, nil
}
