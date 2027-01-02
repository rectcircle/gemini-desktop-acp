package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const defaultSelfInstallWaitTimeout = 10 * time.Second

// SelfInstallOptions configures the detached POSIX sh swap script that replaces
// the running .app bundle after the app exits gracefully.
type SelfInstallOptions struct {
	AppBundlePath string
	DMGPath       string
	LogPath       string
	WaitPID       int
	WaitTimeout   time.Duration
	SkipRelaunch  bool
	SkipLSReg     bool
	SkipFallback  bool
	// AppSourceDir is an optional test hook: when non-empty, copies
	// "<AppSourceDir>/Gemini ACP.app" instead of mounting DMGPath via hdiutil.
	AppSourceDir string
}

// CanAutoReplaceApp checks whether the currently running app bundle satisfies
// all safety prerequisites for brew-style automatic in-place replacement:
//   - Not managed by Homebrew Cask (Homebrew users keep brew upgrade --cask)
//   - Valid existing .app bundle directory
//   - Not running from /Volumes (mounted DMG), AppTranslocation, or Trash
//   - Both the parent directory (e.g. /Applications) and the .app bundle are writable
func CanAutoReplaceApp(appPath, installSource string) (bool, string) {
	if installSource == InstallSourceHomebrew {
		return false, "homebrew_managed"
	}
	clean := filepath.Clean(strings.TrimSpace(appPath))
	if clean == "" || clean == "." || !strings.HasSuffix(clean, ".app") {
		return false, "not_app_bundle"
	}
	if strings.HasPrefix(clean, "/Volumes/") {
		return false, "running_from_volume"
	}
	if strings.Contains(clean, "/AppTranslocation/") {
		return false, "app_translocation"
	}
	if strings.Contains(clean, "/.Trash/") || strings.Contains(clean, "/.Trashes/") {
		return false, "running_from_trash"
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return false, "app_not_found"
	}
	parentDir := filepath.Dir(clean)
	if !isDirWritable(parentDir) {
		return false, "parent_not_writable"
	}
	if !isDirWritable(clean) {
		return false, "app_not_writable"
	}
	return true, ""
}

func isDirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".gemini-acp-write-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// RenderSelfInstallScript renders the standalone POSIX /bin/sh swap script.
// Flow:
//  1. Wait for the current app PID to exit cleanly (bounded by WaitTimeout).
//  2. Stage the new .app into a hidden sibling directory in the same parent
//     volume (via hdiutil attach + ditto, or AppSourceDir in tests).
//  3. Validate the staged bundle and clear any quarantine xattr.
//  4. Atomically move old .app -> backup, move staged .app -> target; on any
//     failure (including macOS 13+ App Management EPERM), restore backup and
//     fall back to opening the DMG manually.
//  5. Remove backup/staging, re-register with LaunchServices (lsregister -f),
//     and relaunch the updated .app.
func RenderSelfInstallScript(opts SelfInstallOptions) string {
	waitTimeout := opts.WaitTimeout
	if waitTimeout <= 0 {
		waitTimeout = defaultSelfInstallWaitTimeout
	}
	maxTicks := int(waitTimeout / (200 * time.Millisecond))
	if maxTicks < 1 {
		maxTicks = 1
	}

	appPath := filepath.Clean(strings.TrimSpace(opts.AppBundlePath))
	appName := filepath.Base(appPath)
	if appName == "" || appName == "." {
		appName = "Gemini ACP.app"
	}
	parentDir := filepath.Dir(appPath)
	dmgPath := strings.TrimSpace(opts.DMGPath)
	logPath := strings.TrimSpace(opts.LogPath)
	appSourceDir := strings.TrimSpace(opts.AppSourceDir)

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("set -u\n\n")
	fmt.Fprintf(&b, "APP_PATH=%s\n", shQuote(appPath))
	fmt.Fprintf(&b, "APP_NAME=%s\n", shQuote(appName))
	fmt.Fprintf(&b, "PARENT_DIR=%s\n", shQuote(parentDir))
	fmt.Fprintf(&b, "DMG_PATH=%s\n", shQuote(dmgPath))
	fmt.Fprintf(&b, "LOG_PATH=%s\n", shQuote(logPath))
	fmt.Fprintf(&b, "WAIT_PID=%d\n", opts.WaitPID)
	fmt.Fprintf(&b, "MAX_TICKS=%d\n", maxTicks)
	fmt.Fprintf(&b, "APP_SOURCE_DIR=%s\n", shQuote(appSourceDir))
	if opts.SkipRelaunch {
		b.WriteString("SKIP_RELAUNCH=1\n")
	} else {
		b.WriteString("SKIP_RELAUNCH=0\n")
	}
	if opts.SkipLSReg {
		b.WriteString("SKIP_LSREG=1\n")
	} else {
		b.WriteString("SKIP_LSREG=0\n")
	}
	if opts.SkipFallback {
		b.WriteString("SKIP_FALLBACK=1\n")
	} else {
		b.WriteString("SKIP_FALLBACK=0\n")
	}

	b.WriteString(`
SCRIPT_PATH="$0"
STAGING_DIR="$PARENT_DIR/.GeminiACP-staging.$$"
STAGING_APP="$STAGING_DIR/$APP_NAME"
BACKUP_APP="$PARENT_DIR/.GeminiACP-backup.$$.app"
MNT_DIR=""

log() {
  if [ -n "$LOG_PATH" ]; then
    TS="$(date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo 1970-01-01T00:00:00Z)"
    printf '%s %s\n' "$TS" "$*" >> "$LOG_PATH" 2>/dev/null || true
  fi
}

detach_mnt() {
  if [ -n "$MNT_DIR" ]; then
    /usr/bin/hdiutil detach "$MNT_DIR" -quiet >/dev/null 2>&1 || /usr/bin/hdiutil detach "$MNT_DIR" -force -quiet >/dev/null 2>&1 || true
    rmdir "$MNT_DIR" >/dev/null 2>&1 || true
    MNT_DIR=""
  fi
}

cleanup_all() {
  detach_mnt
  rm -rf "$STAGING_DIR" >/dev/null 2>&1 || true
  rm -f "$SCRIPT_PATH" >/dev/null 2>&1 || true
}

fail_and_fallback() {
  log "self-install failed: $*"
  detach_mnt
  rm -rf "$STAGING_DIR" >/dev/null 2>&1 || true
  if [ "$SKIP_FALLBACK" -eq 0 ] && [ -n "$DMG_PATH" ] && [ -f "$DMG_PATH" ]; then
    log "self-install falling back to manual DMG open path=$DMG_PATH"
    /usr/bin/open "$DMG_PATH" >/dev/null 2>&1 || true
  fi
  rm -f "$SCRIPT_PATH" >/dev/null 2>&1 || true
  exit 1
}

trap 'detach_mnt' INT TERM

log "self-install started pid=$$ wait_pid=$WAIT_PID app=$APP_PATH dmg=$DMG_PATH"

# 1. Wait for current app process to exit cleanly
if [ "$WAIT_PID" -gt 0 ]; then
  TICK=0
  while kill -0 "$WAIT_PID" 2>/dev/null; do
    if [ "$TICK" -ge "$MAX_TICKS" ]; then
      fail_and_fallback "timed out waiting for pid=$WAIT_PID to exit"
    fi
    sleep 0.2
    TICK=$((TICK + 1))
  done
  log "self-install wait_pid=$WAIT_PID exited"
fi

# 2. Prepare staging directory on the same volume as APP_PATH
rm -rf "$STAGING_DIR" >/dev/null 2>&1 || true
if ! mkdir -p "$STAGING_DIR"; then
  fail_and_fallback "cannot create staging dir $STAGING_DIR"
fi

if [ -n "$APP_SOURCE_DIR" ]; then
  if [ ! -d "$APP_SOURCE_DIR/$APP_NAME" ]; then
    fail_and_fallback "source app missing at $APP_SOURCE_DIR/$APP_NAME"
  fi
  if ! cp -R "$APP_SOURCE_DIR/$APP_NAME" "$STAGING_APP"; then
    fail_and_fallback "copy from source dir failed"
  fi
else
  if [ -z "$DMG_PATH" ] || [ ! -f "$DMG_PATH" ]; then
    fail_and_fallback "dmg missing at $DMG_PATH"
  fi
  MNT_DIR="$(mktemp -d "${TMPDIR:-/tmp}/gemini-acp-update-mnt.XXXXXX")" || fail_and_fallback "mktemp mount dir failed"
  ATTACH_OK=0
  ATTACH_ERR=""
  for ATTEMPT in 1 2 3; do
    if ATTACH_OUT="$(/usr/bin/hdiutil attach -nobrowse -readonly -noverify -mountpoint "$MNT_DIR" "$DMG_PATH" 2>&1)"; then
      ATTACH_OK=1
      break
    fi
    ATTACH_ERR="$ATTACH_OUT"
    sleep 0.5
  done
  if [ "$ATTACH_OK" -ne 1 ]; then
    fail_and_fallback "hdiutil attach failed for $DMG_PATH: $(printf '%s' "$ATTACH_ERR" | tr '\n' ' ')"
  fi
  if [ ! -d "$MNT_DIR/$APP_NAME" ]; then
    fail_and_fallback "mounted dmg missing $APP_NAME"
  fi
  if ! /usr/bin/ditto --norsrc "$MNT_DIR/$APP_NAME" "$STAGING_APP"; then
    fail_and_fallback "ditto copy from mounted dmg failed"
  fi
  detach_mnt
fi

# 3. Validate staged .app bundle before touching the live installation
if [ ! -f "$STAGING_APP/Contents/Info.plist" ] || [ ! -f "$STAGING_APP/Contents/MacOS/GeminiACP" ]; then
  fail_and_fallback "staged app incomplete (missing Info.plist or GeminiACP)"
fi
/usr/bin/xattr -dr com.apple.quarantine "$STAGING_APP" >/dev/null 2>&1 || true

# 4. Atomic same-volume backup + swap with automatic rollback
rm -rf "$BACKUP_APP" >/dev/null 2>&1 || true
if ! mv "$APP_PATH" "$BACKUP_APP" 2>/dev/null; then
  fail_and_fallback "cannot move existing app to backup (permission denied or App Management blocked)"
fi

if ! mv "$STAGING_APP" "$APP_PATH" 2>/dev/null; then
  log "self-install swap mv failed; rolling back backup=$BACKUP_APP"
  if mv "$BACKUP_APP" "$APP_PATH" 2>/dev/null; then
    log "self-install rollback succeeded"
  else
    log "self-install rollback FAILED backup=$BACKUP_APP"
  fi
  fail_and_fallback "cannot move staged app into place"
fi

# 5. Cleanup backup/staging, re-register LaunchServices, and relaunch
rm -rf "$BACKUP_APP" "$STAGING_DIR" >/dev/null 2>&1 || true

if [ "$SKIP_LSREG" -eq 0 ]; then
  LSREG="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
  if [ -x "$LSREG" ]; then
    "$LSREG" -f "$APP_PATH" >/dev/null 2>&1 || true
  fi
fi

log "self-install succeeded app=$APP_PATH"

if [ "$SKIP_RELAUNCH" -eq 0 ]; then
  /usr/bin/open -n "$APP_PATH" >/dev/null 2>&1 || /usr/bin/open "$APP_PATH" >/dev/null 2>&1 || true
fi

cleanup_all
exit 0
`)
	return b.String()
}

// CanAutoInstall reports whether this Manager's running app bundle supports
// automatic in-place replacement.
func (m *Manager) CanAutoInstall() (bool, string) {
	if m == nil {
		return false, "nil_manager"
	}
	if m.CanAutoReplaceFn != nil {
		return m.CanAutoReplaceFn(m.AppBundlePath, m.InstallSource())
	}
	if runtime.GOOS != "darwin" {
		return false, "unsupported_os"
	}
	return CanAutoReplaceApp(m.AppBundlePath, m.InstallSource())
}

// StartSelfInstall validates prerequisites, writes the swap script into
// DownloadsDir, and launches it detached so the caller can immediately quit.
func (m *Manager) StartSelfInstall(dmgPath string, waitPID int) error {
	if m == nil {
		return fmt.Errorf("nil updater manager")
	}
	ok, reason := m.CanAutoInstall()
	if !ok {
		m.logf("self-install ineligible reason=%s app=%s", reason, m.AppBundlePath)
		return fmt.Errorf("auto-replace unavailable: %s", reason)
	}
	dmgPath = strings.TrimSpace(dmgPath)
	if dmgPath == "" {
		return fmt.Errorf("empty dmg path")
	}
	if _, err := os.Stat(dmgPath); err != nil {
		return err
	}

	scriptDir := m.DownloadsDir
	if strings.TrimSpace(scriptDir) == "" {
		scriptDir = filepath.Dir(m.StatePath)
	}
	if err := os.MkdirAll(scriptDir, 0o755); err != nil {
		return err
	}
	scriptFile, err := os.CreateTemp(scriptDir, ".gemini-acp-swap-*.sh")
	if err != nil {
		return err
	}
	scriptPath := scriptFile.Name()
	script := RenderSelfInstallScript(SelfInstallOptions{
		AppBundlePath: m.AppBundlePath,
		DMGPath:       dmgPath,
		LogPath:       m.LogPath,
		WaitPID:       waitPID,
		WaitTimeout:   defaultSelfInstallWaitTimeout,
	})
	if _, err := scriptFile.WriteString(script); err != nil {
		_ = scriptFile.Close()
		_ = os.Remove(scriptPath)
		return err
	}
	if err := scriptFile.Chmod(0o700); err != nil {
		_ = scriptFile.Close()
		_ = os.Remove(scriptPath)
		return err
	}
	if err := scriptFile.Close(); err != nil {
		_ = os.Remove(scriptPath)
		return err
	}

	if err := launchDetachedSwapScript(scriptPath); err != nil {
		_ = os.Remove(scriptPath)
		m.logf("self-install launch failed script=%s err=%v", scriptPath, err)
		return err
	}
	m.logf("self-install launched script=%s wait_pid=%d app=%s dmg=%s", scriptPath, waitPID, m.AppBundlePath, dmgPath)
	return nil
}
