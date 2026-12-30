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
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return filepath.Join(cfgstore.ShareDir(), "downloads")
	}
	return filepath.Join(home, "Downloads")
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
		_ = la.Register(execPath)
	}
}

// GetUpdateStatus returns the cached update status without making any network request.
func (s *ConfigService) GetUpdateStatus() UpdateCheckResponse {
	return UpdateCheckResponse{
		CheckResult: s.ensureUpdater().CachedStatus(),
	}
}

// CheckForUpdates checks for a new release using the official website _meta/ endpoints.
// When force is false, respects the 24h throttle and exponential failure backoff.
func (s *ConfigService) CheckForUpdates(force bool) UpdateCheckResponse {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res, err := s.ensureUpdater().Check(ctx, force)
	resp := UpdateCheckResponse{CheckResult: res}
	if err != nil && force {
		resp.Error = err.Error()
	}
	return resp
}

// DownloadLatestUpdate downloads and SHA-256 verifies the latest DMG via community proxies with GitHub fallback.
func (s *ConfigService) DownloadLatestUpdate() updater.DownloadResult {
	ctx, cancel := context.WithTimeout(context.Background(), updater.DefaultDownloadTimeout)
	defer cancel()
	res, _ := s.ensureUpdater().DownloadLatest(ctx, func(p updater.DownloadProgress) {
		if s.mainWin != nil && !s.mainWin.IsDestroyed() {
			_ = updateDownloadProgressEvent.Emit(s.mainWin, p)
		}
	})
	return res
}

// IgnoreUpdateVersion marks a specific remote version as dismissed by the user.
func (s *ConfigService) IgnoreUpdateVersion(version string) error {
	return s.ensureUpdater().IgnoreVersion(version)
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
func (s *ConfigService) SetAutoCheckUpdates(enabled bool) (bool, error) {
	cfg, _, _ := cfgstore.Load(s.configPath)
	cfg.AutoCheckUpdates = cfgstore.BoolPtr(enabled)
	if err := cfgstore.Save(s.configPath, cfg); err != nil {
		return !enabled, err
	}
	la := s.ensureLaunchAgent()
	if enabled {
		execPath := resolveCurrentExecutablePath()
		if execPath != "" {
			if err := la.Register(execPath); err != nil {
				return enabled, err
			}
		}
	} else {
		_ = la.Unregister(s.ensureUpdater().DownloadsDir)
	}
	return enabled, nil
}
