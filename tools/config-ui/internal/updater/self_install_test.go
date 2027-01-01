package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func createFakeAppBundle(t *testing.T, dir, marker string) string {
	t.Helper()
	appDir := filepath.Join(dir, "Gemini ACP.app")
	macosDir := filepath.Join(appDir, "Contents", "MacOS")
	if err := os.MkdirAll(macosDir, 0o755); err != nil {
		t.Fatalf("mkdir fake app: %v", err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Info.plist"), []byte(marker), 0o644); err != nil {
		t.Fatalf("write Info.plist: %v", err)
	}
	if err := os.WriteFile(filepath.Join(macosDir, "GeminiACP"), []byte("#!/bin/sh\necho "+marker+"\n"), 0o755); err != nil {
		t.Fatalf("write GeminiACP: %v", err)
	}
	return appDir
}

func TestCanAutoReplaceAppGates(t *testing.T) {
	td := t.TempDir()
	validApp := createFakeAppBundle(t, td, "v0.1.0")

	if ok, reason := CanAutoReplaceApp(validApp, InstallSourceHomebrew); ok || reason != "homebrew_managed" {
		t.Fatalf("homebrew should be rejected: ok=%v reason=%q", ok, reason)
	}
	if ok, reason := CanAutoReplaceApp("", InstallSourceDMG); ok || reason != "not_app_bundle" {
		t.Fatalf("empty path should be rejected: ok=%v reason=%q", ok, reason)
	}
	if ok, reason := CanAutoReplaceApp("/usr/local/bin/gemini", InstallSourceDMG); ok || reason != "not_app_bundle" {
		t.Fatalf("non-.app path should be rejected: ok=%v reason=%q", ok, reason)
	}
	if ok, reason := CanAutoReplaceApp("/Volumes/Gemini ACP/Gemini ACP.app", InstallSourceDMG); ok || reason != "running_from_volume" {
		t.Fatalf("/Volumes path should be rejected: ok=%v reason=%q", ok, reason)
	}
	if ok, reason := CanAutoReplaceApp("/private/var/folders/xx/AppTranslocation/1234/d/Gemini ACP.app", InstallSourceDMG); ok || reason != "app_translocation" {
		t.Fatalf("AppTranslocation path should be rejected: ok=%v reason=%q", ok, reason)
	}
	if ok, reason := CanAutoReplaceApp("/Users/demo/.Trash/Gemini ACP.app", InstallSourceDMG); ok || reason != "running_from_trash" {
		t.Fatalf("Trash path should be rejected: ok=%v reason=%q", ok, reason)
	}
	if ok, reason := CanAutoReplaceApp(filepath.Join(td, "Missing.app"), InstallSourceDMG); ok || reason != "app_not_found" {
		t.Fatalf("missing app should be rejected: ok=%v reason=%q", ok, reason)
	}
	if ok, reason := CanAutoReplaceApp(validApp, InstallSourceDMG); !ok || reason != "" {
		t.Fatalf("valid writable app should be eligible: ok=%v reason=%q", ok, reason)
	}

	// Unwritable parent directory gate (skip if running as root).
	if os.Geteuid() != 0 {
		roDir := filepath.Join(td, "readonly-apps")
		roApp := createFakeAppBundle(t, roDir, "v0.1.0")
		if err := os.Chmod(roDir, 0o555); err != nil {
			t.Fatalf("chmod roDir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })
		if ok, reason := CanAutoReplaceApp(roApp, InstallSourceDMG); ok || reason != "parent_not_writable" {
			t.Fatalf("readonly parent should be rejected: ok=%v reason=%q", ok, reason)
		}
	}
}

func TestRenderSelfInstallScriptContainsSafetyInvariants(t *testing.T) {
	script := RenderSelfInstallScript(SelfInstallOptions{
		AppBundlePath: "/Applications/Gemini ACP.app",
		DMGPath:       "/Users/demo/.local/share/gemini-desktop-acp/updates/GeminiACP-0.2.0-macos-arm64.dmg",
		LogPath:       "/Users/demo/.local/share/gemini-desktop-acp/updater.log",
		WaitPID:       12345,
		WaitTimeout:   10 * time.Second,
	})
	for _, needle := range []string{
		"hdiutil attach -nobrowse -readonly",
		"ditto --norsrc",
		"hdiutil detach",
		"xattr -dr com.apple.quarantine",
		`mv "$APP_PATH" "$BACKUP_APP"`,
		`mv "$STAGING_APP" "$APP_PATH"`,
		`mv "$BACKUP_APP" "$APP_PATH"`,
		"lsregister",
		`/usr/bin/open -n "$APP_PATH"`,
		`/usr/bin/open "$DMG_PATH"`,
		"self-install succeeded",
	} {
		if !strings.Contains(script, needle) {
			t.Fatalf("expected swap script to contain %q", needle)
		}
	}
}

func TestSelfInstallSwapScriptSuccessAndLogs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sh test")
	}
	td := t.TempDir()
	appsDir := filepath.Join(td, "Applications")
	srcDir := filepath.Join(td, "source")
	logPath := filepath.Join(td, "updater.log")

	oldApp := createFakeAppBundle(t, appsDir, "OLD_VERSION_0.1.0")
	createFakeAppBundle(t, srcDir, "NEW_VERSION_0.2.0")

	scriptPath := filepath.Join(td, "swap.sh")
	script := RenderSelfInstallScript(SelfInstallOptions{
		AppBundlePath: oldApp,
		LogPath:       logPath,
		WaitPID:       0,
		AppSourceDir:  srcDir,
		SkipRelaunch:  true,
		SkipLSReg:     true,
		SkipFallback:  true,
	})
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		t.Fatalf("write swap script: %v", err)
	}

	out, err := exec.Command("/bin/sh", scriptPath).CombinedOutput()
	if err != nil {
		t.Fatalf("swap script failed: %v\noutput: %s", err, string(out))
	}

	plist, err := os.ReadFile(filepath.Join(oldApp, "Contents", "Info.plist"))
	if err != nil {
		t.Fatalf("read replaced Info.plist: %v", err)
	}
	if strings.TrimSpace(string(plist)) != "NEW_VERSION_0.2.0" {
		t.Fatalf("expected NEW_VERSION_0.2.0, got %q", string(plist))
	}

	// Verify no backup/staging leftovers remain in appsDir.
	entries, err := os.ReadDir(appsDir)
	if err != nil {
		t.Fatalf("readdir appsDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "Gemini ACP.app" {
		t.Fatalf("unexpected leftovers in appsDir: %v", entries)
	}

	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read logPath: %v", err)
	}
	logText := string(logBytes)
	if !strings.Contains(logText, "self-install started") || !strings.Contains(logText, "self-install succeeded") {
		t.Fatalf("expected start/success entries in updater.log, got:\n%s", logText)
	}
}

func TestSelfInstallSwapScriptRollbackAndValidationFailures(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sh test")
	}

	t.Run("incomplete_staged_app_preserves_original", func(t *testing.T) {
		td := t.TempDir()
		appsDir := filepath.Join(td, "Applications")
		srcDir := filepath.Join(td, "source")
		logPath := filepath.Join(td, "updater.log")

		oldApp := createFakeAppBundle(t, appsDir, "ORIGINAL_0.1.0")
		// Create incomplete source bundle (missing Contents/MacOS/GeminiACP).
		if err := os.MkdirAll(filepath.Join(srcDir, "Gemini ACP.app", "Contents"), 0o755); err != nil {
			t.Fatalf("mkdir incomplete src: %v", err)
		}
		if err := os.WriteFile(filepath.Join(srcDir, "Gemini ACP.app", "Contents", "Info.plist"), []byte("BROKEN"), 0o644); err != nil {
			t.Fatalf("write broken plist: %v", err)
		}

		scriptPath := filepath.Join(td, "swap-incomplete.sh")
		script := RenderSelfInstallScript(SelfInstallOptions{
			AppBundlePath: oldApp,
			LogPath:       logPath,
			AppSourceDir:  srcDir,
			SkipRelaunch:  true,
			SkipLSReg:     true,
			SkipFallback:  true,
		})
		if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
			t.Fatalf("write script: %v", err)
		}
		if err := exec.Command("/bin/sh", scriptPath).Run(); err == nil {
			t.Fatalf("expected incomplete staged app to fail")
		}

		plist, err := os.ReadFile(filepath.Join(oldApp, "Contents", "Info.plist"))
		if err != nil || strings.TrimSpace(string(plist)) != "ORIGINAL_0.1.0" {
			t.Fatalf("original app should remain intact, got %q err=%v", string(plist), err)
		}
		logBytes, _ := os.ReadFile(logPath)
		if !strings.Contains(string(logBytes), "staged app incomplete") {
			t.Fatalf("expected incomplete failure log, got:\n%s", string(logBytes))
		}
	})

	t.Run("wait_pid_timeout_aborts_without_modifying_app", func(t *testing.T) {
		td := t.TempDir()
		appsDir := filepath.Join(td, "Applications")
		srcDir := filepath.Join(td, "source")
		logPath := filepath.Join(td, "updater.log")

		oldApp := createFakeAppBundle(t, appsDir, "ORIGINAL_0.1.0")
		createFakeAppBundle(t, srcDir, "NEW_0.2.0")

		scriptPath := filepath.Join(td, "swap-timeout.sh")
		script := RenderSelfInstallScript(SelfInstallOptions{
			AppBundlePath: oldApp,
			LogPath:       logPath,
			WaitPID:       os.Getpid(), // still alive!
			WaitTimeout:   200 * time.Millisecond,
			AppSourceDir:  srcDir,
			SkipRelaunch:  true,
			SkipLSReg:     true,
			SkipFallback:  true,
		})
		if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
			t.Fatalf("write script: %v", err)
		}
		if err := exec.Command("/bin/sh", scriptPath).Run(); err == nil {
			t.Fatalf("expected wait_pid timeout to fail")
		}

		plist, err := os.ReadFile(filepath.Join(oldApp, "Contents", "Info.plist"))
		if err != nil || strings.TrimSpace(string(plist)) != "ORIGINAL_0.1.0" {
			t.Fatalf("original app should remain intact after timeout, got %q err=%v", string(plist), err)
		}
		logBytes, _ := os.ReadFile(logPath)
		if !strings.Contains(string(logBytes), "timed out waiting for pid") {
			t.Fatalf("expected timeout log, got:\n%s", string(logBytes))
		}
	})

	t.Run("atomic_swap_failure_restores_backup", func(t *testing.T) {
		td := t.TempDir()
		appsDir := filepath.Join(td, "Applications")
		srcDir := filepath.Join(td, "source")
		logPath := filepath.Join(td, "updater.log")

		oldApp := createFakeAppBundle(t, appsDir, "ORIGINAL_0.1.0")
		createFakeAppBundle(t, srcDir, "NEW_0.2.0")

		// Inject a deterministic failure right after backup mv succeeds (before staged mv)
		// to exercise the real rollback branch in RenderSelfInstallScript.
		script := RenderSelfInstallScript(SelfInstallOptions{
			AppBundlePath: oldApp,
			LogPath:       logPath,
			AppSourceDir:  srcDir,
			SkipRelaunch:  true,
			SkipLSReg:     true,
			SkipFallback:  true,
		})
		needle := `if ! mv "$STAGING_APP" "$APP_PATH" 2>/dev/null; then`
		if !strings.Contains(script, needle) {
			t.Fatalf("swap needle missing from script")
		}
		script = strings.Replace(script, needle, `rm -rf "$STAGING_APP"`+"\n"+needle, 1)

		scriptPath := filepath.Join(td, "swap-rollback.sh")
		if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
			t.Fatalf("write script: %v", err)
		}
		if err := exec.Command("/bin/sh", scriptPath).Run(); err == nil {
			t.Fatalf("expected swap failure to exit non-zero")
		}

		plist, err := os.ReadFile(filepath.Join(oldApp, "Contents", "Info.plist"))
		if err != nil || strings.TrimSpace(string(plist)) != "ORIGINAL_0.1.0" {
			t.Fatalf("rollback failed to restore ORIGINAL_0.1.0, got %q err=%v", string(plist), err)
		}
		logBytes, _ := os.ReadFile(logPath)
		if !strings.Contains(string(logBytes), "self-install rollback succeeded") {
			t.Fatalf("expected rollback log entry, got:\n%s", string(logBytes))
		}
	})
}

func TestManagerCheckResultCanAutoInstallReflectsGates(t *testing.T) {
	td := t.TempDir()
	appsDir := filepath.Join(td, "Applications")
	appPath := createFakeAppBundle(t, appsDir, "v0.1.0")
	brewDir := filepath.Join(td, "Caskroom")
	if err := os.MkdirAll(brewDir, 0o755); err != nil {
		t.Fatalf("mkdir brewDir: %v", err)
	}

	// 1. Eligible DMG install -> CanAutoInstall == true (on darwin)
	mgrDMG := NewManager("0.1.0", td, filepath.Join(td, "updates"), appPath)
	mgrDMG.CaskroomDirs = []string{filepath.Join(td, "nonexistent-caskroom")}
	resDMG := mgrDMG.buildCheckResult(State{LatestKnownVersion: "0.2.0"}, true)
	if runtime.GOOS == "darwin" && !resDMG.CanAutoInstall {
		t.Fatalf("expected CanAutoInstall=true for writable darwin DMG bundle")
	}

	// 2. Homebrew-managed install -> CanAutoInstall == false, BrewUpgradeCommand populated
	mgrBrew := NewManager("0.1.0", td, filepath.Join(td, "updates"), filepath.Join(brewDir, "Gemini ACP.app"))
	mgrBrew.CaskroomDirs = []string{brewDir}
	resBrew := mgrBrew.buildCheckResult(State{LatestKnownVersion: "0.2.0"}, true)
	if resBrew.InstallSource != InstallSourceHomebrew || resBrew.CanAutoInstall {
		t.Fatalf("expected homebrew install to disable CanAutoInstall, got %+v", resBrew)
	}
}
