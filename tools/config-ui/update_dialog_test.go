package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gemini-desktop-acp-config-ui/internal/cfgstore"
	"gemini-desktop-acp-config-ui/internal/updater"
)

func TestBuildUpdateDialogCopyAllPhasesBilingual(t *testing.T) {
	base := updater.CheckResult{
		CurrentVersion:     "0.1.1-ucux.2",
		LatestVersion:      "0.1.0",
		HasUpdate:          true,
		InstallSource:      updater.InstallSourceDMG,
		BrewUpgradeCommand: updater.BrewUpgradeCommand,
		ChangelogZh:        []string{"修复启动死锁", "优化更新体验"},
		ChangelogEn:        []string{"Fix startup deadlock", "Improve update dialog"},
	}

	// 1. Idle DMG (zh) — supports rollback (local > latest) clearly showing both versions
	zhIdle := buildUpdateDialogCopy(base, "zh", updatePhaseIdle, 0, 0, "")
	if !strings.Contains(zhIdle.Headline, "v0.1.0") || !strings.Contains(zhIdle.VersionLine, "v0.1.1-ucux.2") || !strings.Contains(zhIdle.VersionLine, "v0.1.0") {
		t.Fatalf("unexpected zh idle header: %+v", zhIdle)
	}
	if zhIdle.PrimaryLabel != "立即下载安装" || zhIdle.SkipLabel != "忽略此版本" || zhIdle.LaterLabel != "稍后" {
		t.Fatalf("unexpected zh idle buttons: %+v", zhIdle)
	}

	// 2. Downloading progress (zh + en)
	zhDL := buildUpdateDialogCopy(base, "zh", updatePhaseDownloading, 5*1024*1024, 10*1024*1024, "")
	if !zhDL.IsDownloading || zhDL.CancelLabel != "取消" || !zhDL.ShowProgress || zhDL.ProgressPct != 50 || !strings.Contains(zhDL.StatusText, "50%") {
		t.Fatalf("unexpected zh download progress: %+v", zhDL)
	}
	enDL := buildUpdateDialogCopy(base, "en", updatePhaseDownloading, 5*1024*1024, 10*1024*1024, "")
	if !enDL.IsDownloading || enDL.CancelLabel != "Cancel" || !enDL.ShowProgress || enDL.ProgressPct != 50 || !strings.Contains(enDL.StatusText, "50%") || enDL.PrimaryLabel != "Downloading..." {
		t.Fatalf("unexpected en download progress: %+v", enDL)
	}

	// 3. Verifying SHA-256
	zhVer := buildUpdateDialogCopy(base, "zh", updatePhaseVerifying, 10, 10, "")
	if !zhVer.IsDownloading || !zhVer.ShowProgress || zhVer.ProgressPct != 100 || !strings.Contains(zhVer.StatusText, "SHA-256") {
		t.Fatalf("unexpected zh verifying copy: %+v", zhVer)
	}

	// 3b. Cancelled (restores normal buttons, bilingual)
	zhCancelled := buildUpdateDialogCopy(base, "zh", updatePhaseCancelled, 0, 0, "")
	if zhCancelled.IsDownloading || zhCancelled.ShowProgress || zhCancelled.PrimaryLabel != "立即下载安装" || !strings.Contains(zhCancelled.StatusText, "取消") {
		t.Fatalf("unexpected zh cancelled copy: %+v", zhCancelled)
	}
	enCancelled := buildUpdateDialogCopy(base, "en", updatePhaseCancelled, 0, 0, "")
	if enCancelled.IsDownloading || enCancelled.ShowProgress || enCancelled.PrimaryLabel != "Download & Install" || !strings.Contains(enCancelled.StatusText, "cancelled") {
		t.Fatalf("unexpected en cancelled copy: %+v", enCancelled)
	}

	// 4. Ready DMG (verified)
	zhReady := buildUpdateDialogCopy(base, "zh", updatePhaseReady, 0, 0, "")
	if zhReady.PrimaryLabel != "打开安装包" || !strings.Contains(zhReady.StatusText, "SHA-256") {
		t.Fatalf("unexpected zh ready copy: %+v", zhReady)
	}
	enReady := buildUpdateDialogCopy(base, "en", updatePhaseReady, 0, 0, "")
	if enReady.PrimaryLabel != "Open Installer" || !strings.Contains(enReady.StatusText, "SHA-256") {
		t.Fatalf("unexpected en ready copy: %+v", enReady)
	}

	// 5. Failed retry
	zhFail := buildUpdateDialogCopy(base, "zh", updatePhaseFailed, 0, 0, "network error")
	if zhFail.PrimaryLabel != "重试下载" || !strings.Contains(zhFail.StatusText, "SHA-256") {
		t.Fatalf("unexpected zh failed copy: %+v", zhFail)
	}

	// 6. Homebrew install source
	brewRes := base
	brewRes.InstallSource = updater.InstallSourceHomebrew
	zhBrew := buildUpdateDialogCopy(brewRes, "zh", updatePhaseIdle, 0, 0, "")
	if zhBrew.PrimaryLabel != "复制升级命令" || !strings.Contains(zhBrew.StatusText, updater.BrewUpgradeCommand) {
		t.Fatalf("unexpected zh brew copy: %+v", zhBrew)
	}
	enBrewCopied := buildUpdateDialogCopy(brewRes, "en", updatePhaseBrewCopied, 0, 0, "")
	if enBrewCopied.PrimaryLabel != "Copied" || !strings.Contains(enBrewCopied.StatusText, updater.BrewUpgradeCommand) {
		t.Fatalf("unexpected en brew copied copy: %+v", enBrewCopied)
	}
}

func TestFormatReleaseNotesBlockBilingualFallback(t *testing.T) {
	res := updater.CheckResult{
		ChangelogZh: []string{"中文更新一", "中文更新二"},
		ChangelogEn: []string{"English note 1", "English note 2"},
	}
	if got := formatReleaseNotesBlock(res, "zh", "fallback"); !strings.Contains(got, "• 中文更新一") || !strings.Contains(got, "• 中文更新二") {
		t.Fatalf("unexpected zh notes: %q", got)
	}
	if got := formatReleaseNotesBlock(res, "en", "fallback"); !strings.Contains(got, "• English note 1") || !strings.Contains(got, "• English note 2") {
		t.Fatalf("unexpected en notes: %q", got)
	}

	onlyEn := updater.CheckResult{ChangelogEn: []string{"Only EN"}}
	if got := formatReleaseNotesBlock(onlyEn, "zh", "fallback"); !strings.Contains(got, "• Only EN") {
		t.Fatalf("expected fallback to EN notes, got %q", got)
	}

	empty := updater.CheckResult{}
	if got := formatReleaseNotesBlock(empty, "zh", "暂无更新说明"); got != "暂无更新说明" {
		t.Fatalf("expected empty fallback, got %q", got)
	}
}

func TestUpdateDialogManagerActionsHeadless(t *testing.T) {
	var skippedVer, openedPath, copiedText string
	var emitted updater.CheckResult

	mgr := NewUpdateDialogManager(
		func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult {
			return updater.DownloadResult{OK: true, Path: "/tmp/test.dmg", Version: "0.2.0"}
		},
		func(version string) error {
			skippedVer = version
			return nil
		},
		func(path string) error {
			openedPath = path
			return nil
		},
		func(text string) error {
			copiedText = text
			return nil
		},
		func(res updater.CheckResult) {
			emitted = res
		},
	)

	// 1. Skip This Version persists ignored version and notifies main window.
	mgr.res = updater.CheckResult{
		CurrentVersion: "0.1.0",
		LatestVersion:  "0.2.0",
		HasUpdate:      true,
	}
	mgr.handleSkipClick()
	if skippedVer != "0.2.0" || !emitted.Ignored {
		t.Fatalf("skip action failed: skippedVer=%q emitted=%+v", skippedVer, emitted)
	}

	// 2. Homebrew primary click copies upgrade command.
	mgr.res = updater.CheckResult{
		CurrentVersion:     "0.1.0",
		LatestVersion:      "0.2.0",
		HasUpdate:          true,
		InstallSource:      updater.InstallSourceHomebrew,
		BrewUpgradeCommand: updater.BrewUpgradeCommand,
	}
	mgr.phase = updatePhaseBrew
	mgr.handlePrimaryClick()
	if copiedText != updater.BrewUpgradeCommand || mgr.phase != updatePhaseBrewCopied {
		t.Fatalf("brew copy action failed: copiedText=%q phase=%q", copiedText, mgr.phase)
	}

	// 3. Verified DMG ready primary click opens installer directly.
	mgr.res = updater.CheckResult{
		CurrentVersion:    "0.1.0",
		LatestVersion:     "0.2.0",
		HasUpdate:         true,
		InstallSource:     updater.InstallSourceDMG,
		DownloadedReady:   true,
		DownloadedDMGPath: "/tmp/GeminiACP-0.2.0.dmg",
	}
	mgr.phase = updatePhaseReady
	mgr.handlePrimaryClick()
	if openedPath != "/tmp/GeminiACP-0.2.0.dmg" {
		t.Fatalf("open dmg action failed: openedPath=%q", openedPath)
	}
}

func TestUpdateDialogLiveLocaleSwitchRerendersAllWidgets(t *testing.T) {
	res := updater.CheckResult{
		CurrentVersion: "0.1.1-ucux.1",
		LatestVersion:  "0.1.0",
		HasUpdate:      true,
		InstallSource:  updater.InstallSourceDMG,
		ChangelogZh:    []string{"中文更新说明第一条", "中文更新说明第二条"},
		ChangelogEn:    []string{"English release note one", "English release note two"},
	}
	mgr := NewUpdateDialogManager(nil, nil, nil, nil, nil)
	mgr.res = res
	mgr.locale = "zh"
	mgr.phase = updatePhaseIdle

	initCopy := buildUpdateDialogCopy(res, "zh", updatePhaseIdle, 0, 0, "")
	initNotes := formatReleaseNotesBlock(res, "zh", initCopy.NoNotesFallback)

	tester := ui.NewTester(func() {
		mgr.headlineSig = ui.NewSignal(initCopy.Headline)
		mgr.versionLineSig = ui.NewSignal(initCopy.VersionLine)
		mgr.notesHeadingSig = ui.NewSignal(initCopy.NotesHeading)
		mgr.notesBodySig = ui.NewSignal(initNotes)
		mgr.statusSig = ui.NewSignal(initCopy.StatusText)
		mgr.primaryLabelSig = ui.NewSignal(initCopy.PrimaryLabel)
		mgr.skipLabelSig = ui.NewSignal(initCopy.SkipLabel)
		mgr.laterLabelSig = ui.NewSignal(initCopy.LaterLabel)
		mgr.cancelLabelSig = ui.NewSignal(initCopy.CancelLabel)
		mgr.downloadingSig = ui.NewSignal(initCopy.IsDownloading)
		mgr.showProgressSig = ui.NewSignal(initCopy.ShowProgress)
		mgr.progressPctSig = ui.NewSignal(initCopy.ProgressPct)
		mgr.renderDialog()
	}, updateDialogWidth, updateDialogHeight)

	// 1. Verify initial Chinese nodes rendered in native UI tree.
	for _, wantZh := range []string{
		"发现新版本 v0.1.0",
		"当前版本 v0.1.1-ucux.1  →  线上最新 v0.1.0",
		"更新说明",
		initNotes,
		"立即下载安装",
		"忽略此版本",
		"稍后",
	} {
		if _, ok := tester.Find(wantZh); !ok {
			t.Fatalf("initial zh render missing %q", wantZh)
		}
	}

	// 2. Switch locale to EN while dialog is open (updating all signals) and render next frame.
	enCopy := buildUpdateDialogCopy(res, "en", updatePhaseIdle, 0, 0, "")
	enNotes := formatReleaseNotesBlock(res, "en", enCopy.NoNotesFallback)
	mgr.headlineSig.Set(enCopy.Headline)
	mgr.versionLineSig.Set(enCopy.VersionLine)
	mgr.notesHeadingSig.Set(enCopy.NotesHeading)
	mgr.notesBodySig.Set(enNotes)
	mgr.statusSig.Set(enCopy.StatusText)
	mgr.primaryLabelSig.Set(enCopy.PrimaryLabel)
	mgr.skipLabelSig.Set(enCopy.SkipLabel)
	mgr.laterLabelSig.Set(enCopy.LaterLabel)
	mgr.cancelLabelSig.Set(enCopy.CancelLabel)
	mgr.downloadingSig.Set(enCopy.IsDownloading)
	mgr.showProgressSig.Set(enCopy.ShowProgress)
	mgr.progressPctSig.Set(enCopy.ProgressPct)
	tester.Frame()

	for _, wantEn := range []string{
		"New Version Available: v0.1.0",
		"Current v0.1.1-ucux.1  ->  Online latest v0.1.0",
		"Release Notes",
		enNotes,
		"Download & Install",
		"Skip This Version",
		"Later",
	} {
		if _, ok := tester.Find(wantEn); !ok {
			t.Fatalf("after live locale switch to EN, missing %q", wantEn)
		}
	}
	for _, staleZh := range []string{"发现新版本 v0.1.0", "立即下载安装", "忽略此版本", "稍后", "取消", "Cancel"} {
		if _, ok := tester.Find(staleZh); ok {
			t.Fatalf("after live locale switch to EN (idle), unexpected text still present: %q", staleZh)
		}
	}

	// 3. Switch to downloading phase in EN -> hides Skip/Later and shows Cancel + progress.
	dlCopy := buildUpdateDialogCopy(res, "en", updatePhaseDownloading, 6*1024*1024, 12*1024*1024, "")
	mgr.statusSig.Set(dlCopy.StatusText)
	mgr.primaryLabelSig.Set(dlCopy.PrimaryLabel)
	mgr.cancelLabelSig.Set(dlCopy.CancelLabel)
	mgr.downloadingSig.Set(dlCopy.IsDownloading)
	mgr.showProgressSig.Set(dlCopy.ShowProgress)
	mgr.progressPctSig.Set(dlCopy.ProgressPct)
	tester.Frame()

	if _, ok := tester.Find("Downloading..."); !ok {
		t.Fatalf("expected live primary button update to Downloading...")
	}
	if _, ok := tester.Find("Cancel"); !ok {
		t.Fatalf("expected Cancel button while downloading in EN")
	}
	if _, ok := tester.Find("Skip This Version"); ok {
		t.Fatalf("Skip This Version must be hidden while downloading")
	}
	if _, ok := tester.Find("Later"); ok {
		t.Fatalf("Later must be hidden while downloading")
	}
	if _, ok := tester.Find("Downloading installer... 50% (6.0 MB / 12.0 MB)"); !ok {
		t.Fatalf("expected live progress status text in EN")
	}

	// 4. Switch to zh while downloading -> Cancel button updates to 取消 and Skip/Later stay hidden.
	dlZh := buildUpdateDialogCopy(res, "zh", updatePhaseDownloading, 6*1024*1024, 12*1024*1024, "")
	mgr.statusSig.Set(dlZh.StatusText)
	mgr.primaryLabelSig.Set(dlZh.PrimaryLabel)
	mgr.cancelLabelSig.Set(dlZh.CancelLabel)
	mgr.downloadingSig.Set(dlZh.IsDownloading)
	tester.Frame()

	if _, ok := tester.Find("取消"); !ok {
		t.Fatalf("expected 取消 button while downloading in zh")
	}
	if _, ok := tester.Find("忽略此版本"); ok {
		t.Fatalf("忽略此版本 must be hidden while downloading")
	}
	if _, ok := tester.Find("稍后"); ok {
		t.Fatalf("稍后 must be hidden while downloading")
	}

	// 5. After cancel (or ready/failed), normal buttons are restored and Cancel is hidden.
	cancelledZh := buildUpdateDialogCopy(res, "zh", updatePhaseCancelled, 0, 0, "")
	mgr.statusSig.Set(cancelledZh.StatusText)
	mgr.primaryLabelSig.Set(cancelledZh.PrimaryLabel)
	mgr.skipLabelSig.Set(cancelledZh.SkipLabel)
	mgr.laterLabelSig.Set(cancelledZh.LaterLabel)
	mgr.downloadingSig.Set(cancelledZh.IsDownloading)
	mgr.showProgressSig.Set(cancelledZh.ShowProgress)
	tester.Frame()

	if _, ok := tester.Find("取消"); ok {
		t.Fatalf("取消 button must be hidden after download cancelled")
	}
	for _, wantRestored := range []string{"忽略此版本", "稍后", "立即下载安装"} {
		if _, ok := tester.Find(wantRestored); !ok {
			t.Fatalf("expected restored button %q after cancel", wantRestored)
		}
	}
}

func TestUpdateDialogCancelDownloadRestoresInteractiveState(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	done := make(chan struct{})

	mgr := NewUpdateDialogManager(
		func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult {
			close(started)
			<-ctx.Done()
			close(cancelled)
			defer close(done)
			return updater.DownloadResult{OK: false, Error: ctx.Err().Error()}
		},
		nil, nil, nil, nil,
	)
	mgr.res = updater.CheckResult{
		CurrentVersion: "0.1.0",
		LatestVersion:  "0.2.0",
		HasUpdate:      true,
		InstallSource:  updater.InstallSourceDMG,
	}

	mgr.handlePrimaryClick()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatalf("download did not start")
	}

	mgr.mu.Lock()
	phaseDuring := mgr.phase
	mgr.mu.Unlock()
	if phaseDuring != updatePhaseDownloading {
		t.Fatalf("expected updatePhaseDownloading, got %q", phaseDuring)
	}

	mgr.handleCancelDownload()
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatalf("download context was not cancelled by handleCancelDownload")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("download goroutine did not exit after cancel")
	}
	// Give goroutine a brief moment to confirm it does not overwrite phase to failed.
	time.Sleep(20 * time.Millisecond)

	mgr.mu.Lock()
	phaseAfter := mgr.phase
	mgr.mu.Unlock()
	if phaseAfter != updatePhaseCancelled {
		t.Fatalf("expected updatePhaseCancelled after cancel (not failed), got %q", phaseAfter)
	}
}

func mountTestDialog(mgr *UpdateDialogManager) *ui.Tester {
	return ui.NewTester(func() {
		mgr.mu.Lock()
		mgr.initSignalsFromStateLocked()
		mgr.mu.Unlock()
		mgr.renderDialog()
	}, updateDialogWidth, updateDialogHeight)
}

func assertDialogContains(t *testing.T, tester *ui.Tester, label string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if _, ok := tester.Find(want); !ok {
			t.Fatalf("[%s] expected rendered UI to contain %q", label, want)
		}
	}
}

func assertDialogExcludes(t *testing.T, tester *ui.Tester, label string, forbids ...string) {
	t.Helper()
	for _, forbid := range forbids {
		if _, ok := tester.Find(forbid); ok {
			t.Fatalf("[%s] expected rendered UI NOT to contain stale text %q", label, forbid)
		}
	}
}

func TestUpdateDialogLocaleSwitchRenderMatrix(t *testing.T) {
	dmgRes := updater.CheckResult{
		CurrentVersion:     "0.0.9",
		LatestVersion:      "0.1.0",
		HasUpdate:          true,
		InstallSource:      updater.InstallSourceDMG,
		BrewUpgradeCommand: updater.BrewUpgradeCommand,
		ChangelogZh:        []string{"中文修复项一", "中文优化项二"},
		ChangelogEn:        []string{"English fix one", "English improvement two"},
	}
	brewRes := dmgRes
	brewRes.InstallSource = updater.InstallSourceHomebrew
	autoDmgRes := dmgRes
	autoDmgRes.CanAutoInstall = true

	cases := []struct {
		name     string
		res      updater.CheckResult
		phase    updateDialogPhase
		dlBytes  int64
		totBytes int64
		occlude  bool
	}{
		{name: "idle", res: dmgRes, phase: updatePhaseIdle},
		{name: "downloading", res: dmgRes, phase: updatePhaseDownloading, dlBytes: 3 * 1024 * 1024, totBytes: 12 * 1024 * 1024},
		{name: "verifying", res: dmgRes, phase: updatePhaseVerifying, dlBytes: 12 * 1024 * 1024, totBytes: 12 * 1024 * 1024},
		{name: "cancelled", res: dmgRes, phase: updatePhaseCancelled},
		{name: "ready_dmg_fallback", res: dmgRes, phase: updatePhaseReady},
		{name: "ready_auto_install", res: autoDmgRes, phase: updatePhaseReady},
		{name: "installing", res: autoDmgRes, phase: updatePhaseInstalling},
		{name: "failed", res: dmgRes, phase: updatePhaseFailed},
		{name: "brew", res: brewRes, phase: updatePhaseBrew},
		{name: "brew_copied", res: brewRes, phase: updatePhaseBrewCopied},
		{name: "occluded_resume_idle", res: dmgRes, phase: updatePhaseIdle, occlude: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mgr := NewUpdateDialogManager(nil, nil, nil, nil, nil)
			mgr.res = tc.res
			mgr.locale = "zh"
			mgr.phase = tc.phase
			mgr.downloadedBytes = tc.dlBytes
			mgr.totalBytes = tc.totBytes

			var tester *ui.Tester
			mgr.onRefreshHook = func() {
				mgr.syncSignalsFromState(nil)
				if tester != nil {
					tester.Frame()
				}
			}
			tester = mountTestDialog(mgr)

			verifyLocale := func(loc string) {
				c := buildUpdateDialogCopy(tc.res, loc, tc.phase, tc.dlBytes, tc.totBytes, "")
				notes := formatReleaseNotesBlock(tc.res, loc, c.NoNotesFallback)
				wants := []string{c.Headline, c.VersionLine, c.NotesHeading, notes, c.StatusText, c.PrimaryLabel}
				var forbids []string
				if c.IsDownloading {
					wants = append(wants, c.CancelLabel)
					forbids = append(forbids, c.SkipLabel, c.LaterLabel)
				} else {
					wants = append(wants, c.SkipLabel, c.LaterLabel)
					forbids = append(forbids, c.CancelLabel)
				}
				otherLoc := "en"
				if loc == "en" {
					otherLoc = "zh"
				}
				other := buildUpdateDialogCopy(tc.res, otherLoc, tc.phase, tc.dlBytes, tc.totBytes, "")
				otherNotes := formatReleaseNotesBlock(tc.res, otherLoc, other.NoNotesFallback)
				forbids = append(forbids, other.Headline, other.VersionLine, other.NotesHeading, otherNotes, other.PrimaryLabel)

				assertDialogContains(t, tester, tc.name+"/"+loc, wants...)
				assertDialogExcludes(t, tester, tc.name+"/"+loc, forbids...)
			}

			verifyLocale("zh")

			if tc.occlude {
				tester.SetWindowHidden(true)
			}
			mgr.SetLocale("en")
			if tc.occlude {
				tester.SetWindowHidden(false)
			}
			verifyLocale("en")

			mgr.SetLocale("zh")
			verifyLocale("zh")
		})
	}
}

func TestUpdateDialogPhaseTransitionRenderMatrix(t *testing.T) {
	baseRes := updater.CheckResult{
		CurrentVersion: "0.0.9",
		LatestVersion:  "0.1.0",
		HasUpdate:      true,
		InstallSource:  updater.InstallSourceDMG,
		ChangelogZh:    []string{"修复弹窗渲染"},
		ChangelogEn:    []string{"Fix dialog rendering"},
	}

	waitSync := func(t *testing.T, ch <-chan struct{}, mgr *UpdateDialogManager, tester *ui.Tester, wantPhase updateDialogPhase) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			mgr.mu.Lock()
			cur := mgr.phase
			mgr.mu.Unlock()
			mgr.syncSignalsFromState(nil)
			tester.Frame()
			if cur == wantPhase {
				return
			}
			select {
			case <-ch:
			case <-deadline:
				mgr.mu.Lock()
				cur = mgr.phase
				mgr.mu.Unlock()
				t.Fatalf("timed out waiting for phase %q (got %q)", wantPhase, cur)
			}
		}
	}

	t.Run("downloading_verifying_ready", func(t *testing.T) {
		refreshed := make(chan struct{}, 32)
		stepVerify := make(chan struct{})
		stepFinish := make(chan struct{})

		mgr := NewUpdateDialogManager(
			func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult {
				onProgress(updater.DownloadProgress{DownloadedBytes: 6 * 1024 * 1024, TotalBytes: 12 * 1024 * 1024})
				<-stepVerify
				onProgress(updater.DownloadProgress{DownloadedBytes: 12 * 1024 * 1024, TotalBytes: 12 * 1024 * 1024})
				<-stepFinish
				return updater.DownloadResult{OK: true, Path: "/tmp/GeminiACP-0.1.0.dmg", Version: "0.1.0"}
			},
			nil, nil, nil, nil,
		)
		mgr.res = baseRes
		mgr.locale = "zh"
		mgr.onRefreshHook = func() {
			select {
			case refreshed <- struct{}{}:
			default:
			}
		}
		tester := mountTestDialog(mgr)

		mgr.handlePrimaryClick()
		// Wait for 50% progress callback to land.
		deadline := time.After(2 * time.Second)
		for {
			mgr.mu.Lock()
			dl := mgr.downloadedBytes
			mgr.mu.Unlock()
			mgr.syncSignalsFromState(nil)
			tester.Frame()
			if dl == 6*1024*1024 {
				break
			}
			select {
			case <-refreshed:
			case <-deadline:
				t.Fatalf("timed out waiting for 50%% download progress")
			}
		}
		assertDialogContains(t, tester, "downloading", "下载中...", "取消", "正在下载安装包... 50%（6.0 MB / 12.0 MB）")
		assertDialogExcludes(t, tester, "downloading", "忽略此版本", "稍后")

		close(stepVerify)
		waitSync(t, refreshed, mgr, tester, updatePhaseVerifying)
		assertDialogContains(t, tester, "verifying", "校验中...", "取消", "正在校验 SHA-256 完整性...")

		close(stepFinish)
		waitSync(t, refreshed, mgr, tester, updatePhaseReady)
		assertDialogContains(t, tester, "ready", "打开安装包", "忽略此版本", "稍后", "下载完成，SHA-256 校验通过。点击打开 DMG 完成安装。")
		assertDialogExcludes(t, tester, "ready", "取消", "下载中...", "校验中...")
	})

	t.Run("failed_and_retry_to_ready", func(t *testing.T) {
		refreshed := make(chan struct{}, 32)
		attempt := 0
		mgr := NewUpdateDialogManager(
			func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult {
				attempt++
				if attempt == 1 {
					return updater.DownloadResult{OK: false, Error: "all download sources failed"}
				}
				return updater.DownloadResult{OK: true, Path: "/tmp/GeminiACP-0.1.0.dmg", Version: "0.1.0"}
			},
			nil, nil, nil, nil,
		)
		mgr.res = baseRes
		mgr.locale = "en"
		mgr.onRefreshHook = func() {
			select {
			case refreshed <- struct{}{}:
			default:
			}
		}
		tester := mountTestDialog(mgr)

		mgr.handlePrimaryClick()
		waitSync(t, refreshed, mgr, tester, updatePhaseFailed)
		assertDialogContains(t, tester, "failed", "Retry Download", "Skip This Version", "Later")
		assertDialogExcludes(t, tester, "failed", "Cancel", "Downloading...")

		mgr.handlePrimaryClick()
		waitSync(t, refreshed, mgr, tester, updatePhaseReady)
		assertDialogContains(t, tester, "retry_ready", "Open Installer", "Download complete — SHA-256 verified. Open the DMG to install.")
		assertDialogExcludes(t, tester, "retry_ready", "Retry Download", "Cancel")
	})

	t.Run("cached_verified_fast_download_on_open_dialog", func(t *testing.T) {
		refreshed := make(chan struct{}, 32)
		mgr := NewUpdateDialogManager(
			func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult {
				// Mirrors cached SHA-256 hit: zero progress callbacks, immediate OK return.
				return updater.DownloadResult{OK: true, Path: "/tmp/GeminiACP-0.1.0-cached.dmg", Version: "0.1.0"}
			},
			nil, nil, nil, nil,
		)
		mgr.res = baseRes
		mgr.locale = "en"
		mgr.onRefreshHook = func() {
			select {
			case refreshed <- struct{}{}:
			default:
			}
		}
		tester := mountTestDialog(mgr)

		mgr.handlePrimaryClick()
		waitSync(t, refreshed, mgr, tester, updatePhaseReady)
		assertDialogContains(t, tester, "cached_fast", "Open Installer", "Download complete — SHA-256 verified. Open the DMG to install.", "Skip This Version", "Later")
		assertDialogExcludes(t, tester, "cached_fast", "Cancel", "Downloading...")
	})

	t.Run("cached_verified_open_path_fresh_and_reopen_while_downloading", func(t *testing.T) {
		cachedRes := baseRes
		cachedRes.DownloadedReady = true
		cachedRes.DownloadedDMGPath = "/tmp/GeminiACP-0.1.0-cached.dmg"

		// 1. Fresh mount with cached-verified CheckResult renders ready directly.
		mgrFresh := NewUpdateDialogManager(nil, nil, nil, nil, nil)
		mgrFresh.res = cachedRes
		mgrFresh.locale = "zh"
		mgrFresh.phase = updatePhaseReady
		testerFresh := mountTestDialog(mgrFresh)
		assertDialogContains(t, testerFresh, "cached_fresh", "打开安装包", "下载完成，SHA-256 校验通过。点击打开 DMG 完成安装。", "忽略此版本", "稍后")
		assertDialogExcludes(t, testerFresh, "cached_fresh", "取消", "立即下载安装")

		// 2. Already-open dialog in downloading state receiving Open(cachedRes) cancels download and renders ready.
		dlStarted := make(chan struct{})
		dlCancelled := make(chan struct{})
		refreshed := make(chan struct{}, 32)
		mgrOpen := NewUpdateDialogManager(
			func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult {
				close(dlStarted)
				<-ctx.Done()
				close(dlCancelled)
				return updater.DownloadResult{OK: false, Error: ctx.Err().Error()}
			},
			nil, nil, nil, nil,
		)
		mgrOpen.res = baseRes
		mgrOpen.locale = "en"
		mgrOpen.onRefreshHook = func() {
			select {
			case refreshed <- struct{}{}:
			default:
			}
		}
		testerOpen := mountTestDialog(mgrOpen)

		mgrOpen.handlePrimaryClick()
		<-dlStarted
		mgrOpen.syncSignalsFromState(nil)
		testerOpen.Frame()
		assertDialogContains(t, testerOpen, "before_cached_open", "Downloading...", "Cancel")

		mgrOpen.Open(cachedRes)
		<-dlCancelled
		mgrOpen.syncSignalsFromState(nil)
		testerOpen.Frame()
		assertDialogContains(t, testerOpen, "after_cached_open", "Open Installer", "Download complete — SHA-256 verified. Open the DMG to install.", "Skip This Version", "Later")
		assertDialogExcludes(t, testerOpen, "after_cached_open", "Downloading...", "Cancel")
	})

	t.Run("cancelled_phase_restores_buttons", func(t *testing.T) {
		dlStarted := make(chan struct{})
		dlDone := make(chan struct{})
		refreshed := make(chan struct{}, 32)
		mgr := NewUpdateDialogManager(
			func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult {
				close(dlStarted)
				<-ctx.Done()
				close(dlDone)
				return updater.DownloadResult{OK: false, Error: ctx.Err().Error()}
			},
			nil, nil, nil, nil,
		)
		mgr.res = baseRes
		mgr.locale = "en"
		mgr.onRefreshHook = func() {
			select {
			case refreshed <- struct{}{}:
			default:
			}
		}
		tester := mountTestDialog(mgr)

		mgr.handlePrimaryClick()
		<-dlStarted
		mgr.syncSignalsFromState(nil)
		tester.Frame()
		assertDialogContains(t, tester, "downloading", "Downloading...", "Cancel")

		mgr.handleCancelDownload()
		<-dlDone
		mgr.syncSignalsFromState(nil)
		tester.Frame()
		assertDialogContains(t, tester, "cancelled", "Download cancelled. You can retry anytime.", "Download & Install", "Skip This Version", "Later")
		assertDialogExcludes(t, tester, "cancelled", "Cancel", "Downloading...")
	})
}

func TestUpdateDialogAutoInstallSingleClickAndFallback(t *testing.T) {
	baseRes := updater.CheckResult{
		CurrentVersion:    "0.1.0",
		LatestVersion:     "0.2.0",
		HasUpdate:         true,
		InstallSource:     updater.InstallSourceDMG,
		DownloadedReady:   true,
		DownloadedDMGPath: "/tmp/GeminiACP-0.2.0.dmg",
		CanAutoInstall:    true,
		ChangelogZh:       []string{"支持自动替换升级"},
		ChangelogEn:       []string{"Support automatic in-place upgrade"},
	}

	t.Run("single_click_restart_and_install_succeeds", func(t *testing.T) {
		var installedPath, openedPath string
		mgr := NewUpdateDialogManager(
			nil, nil,
			func(path string) error {
				openedPath = path
				return nil
			},
			nil, nil,
		)
		mgr.SetInstallFn(func(path string) error {
			installedPath = path
			return nil
		})
		mgr.res = baseRes
		mgr.locale = "zh"
		mgr.phase = updatePhaseReady
		var tester *ui.Tester
		mgr.onRefreshHook = func() {
			mgr.syncSignalsFromState(nil)
			if tester != nil {
				tester.Frame()
			}
		}
		tester = mountTestDialog(mgr)

		assertDialogContains(t, tester, "auto_ready_zh", "重启并安装", "下载完成，SHA-256 校验通过。点击重启并自动安装。")
		assertDialogExcludes(t, tester, "auto_ready_zh", "打开安装包")

		mgr.handlePrimaryClick()
		if installedPath != baseRes.DownloadedDMGPath {
			t.Fatalf("expected installFn called with %q, got %q", baseRes.DownloadedDMGPath, installedPath)
		}
		if openedPath != "" {
			t.Fatalf("expected openDMGFn NOT called on successful auto-install, got %q", openedPath)
		}
		assertDialogContains(t, tester, "installing_zh", "正在重启...", "正在安装更新并重启...")
		assertDialogExcludes(t, tester, "installing_zh", "忽略此版本", "稍后")
	})

	t.Run("auto_install_error_falls_back_to_open_dmg", func(t *testing.T) {
		var openedPath string
		mgr := NewUpdateDialogManager(
			nil, nil,
			func(path string) error {
				openedPath = path
				return nil
			},
			nil, nil,
		)
		mgr.SetInstallFn(func(path string) error {
			return errors.New("app management denied")
		})
		mgr.res = baseRes
		mgr.locale = "en"
		mgr.phase = updatePhaseReady
		var tester *ui.Tester
		mgr.onRefreshHook = func() {
			mgr.syncSignalsFromState(nil)
			if tester != nil {
				tester.Frame()
			}
		}
		tester = mountTestDialog(mgr)

		assertDialogContains(t, tester, "auto_ready_en", "Restart & Install", "Download verified (SHA-256). Click to restart and install.")

		mgr.handlePrimaryClick()
		if openedPath != baseRes.DownloadedDMGPath {
			t.Fatalf("expected fallback to openDMGFn(%q), got %q", baseRes.DownloadedDMGPath, openedPath)
		}
		assertDialogContains(t, tester, "fallback_ready_en", "Open Installer", "Download complete — SHA-256 verified. Open the DMG to install.")
		assertDialogExcludes(t, tester, "fallback_ready_en", "Restart & Install", "Restarting...")
	})

	t.Run("homebrew_install_ignores_auto_install_and_copies_brew_command", func(t *testing.T) {
		var copied, installedPath string
		brewRes := baseRes
		brewRes.InstallSource = updater.InstallSourceHomebrew
		brewRes.BrewUpgradeCommand = updater.BrewUpgradeCommand
		brewRes.CanAutoInstall = true // even if erroneously set, brew must stay on copy-command flow

		mgr := NewUpdateDialogManager(
			nil, nil, nil,
			func(text string) error {
				copied = text
				return nil
			},
			nil,
		)
		mgr.SetInstallFn(func(path string) error {
			installedPath = path
			return nil
		})
		mgr.res = brewRes
		mgr.locale = "zh"
		mgr.phase = updatePhaseBrew
		var tester *ui.Tester
		mgr.onRefreshHook = func() {
			mgr.syncSignalsFromState(nil)
			if tester != nil {
				tester.Frame()
			}
		}
		tester = mountTestDialog(mgr)

		assertDialogContains(t, tester, "brew_zh", "复制升级命令")
		mgr.handlePrimaryClick()
		if copied != updater.BrewUpgradeCommand || installedPath != "" {
			t.Fatalf("homebrew should copy brew command and never run self-install: copied=%q installed=%q", copied, installedPath)
		}
		assertDialogContains(t, tester, "brew_copied_zh", "已复制命令")
	})
}

func TestDefaultDownloadsDirUsesShareUpdates(t *testing.T) {
	got := defaultDownloadsDir()
	want := filepath.Join(cfgstore.ShareDir(), "updates")
	if got != want {
		t.Fatalf("defaultDownloadsDir() = %q, want %q (must not target ~/Downloads)", got, want)
	}
	if strings.HasSuffix(got, string(filepath.Separator)+"Downloads") {
		t.Fatalf("defaultDownloadsDir() must not use ~/Downloads: %q", got)
	}
}

func TestUpdateDialogBrewCopiedAutoClosesOnDiskUpgrade(t *testing.T) {
	brewRes := updater.CheckResult{
		CurrentVersion:     "0.1.0",
		LatestVersion:      "0.2.0",
		HasUpdate:          true,
		InstallSource:      updater.InstallSourceHomebrew,
		BrewUpgradeCommand: updater.BrewUpgradeCommand,
		ChangelogZh:        []string{"修复 Homebrew 升级体验"},
		ChangelogEn:        []string{"Improve Homebrew upgrade flow"},
	}

	t.Run("polls_disk_version_and_auto_closes_when_upgraded", func(t *testing.T) {
		var diskVer atomic.Value
		diskVer.Store("0.1.0")
		var polls atomic.Int32
		closedCh := make(chan struct{}, 2)

		mgr := NewUpdateDialogManager(
			nil, nil, nil,
			func(text string) error { return nil },
			nil,
		)
		mgr.SetInstalledVersionFn(func() string {
			polls.Add(1)
			return diskVer.Load().(string)
		})
		mgr.brewPollInterval = 15 * time.Millisecond
		mgr.brewPollTimeout = 2 * time.Second
		mgr.onCloseHook = func() {
			select {
			case closedCh <- struct{}{}:
			default:
			}
		}
		mgr.res = brewRes
		mgr.locale = "zh"
		mgr.phase = updatePhaseBrew
		var tester *ui.Tester
		mgr.onRefreshHook = func() {
			mgr.syncSignalsFromState(nil)
			if tester != nil {
				tester.Frame()
			}
		}
		tester = mountTestDialog(mgr)

		// Click "复制升级命令" -> transitions to brew_copied and begins polling.
		mgr.handlePrimaryClick()
		assertDialogContains(t, tester, "brew_copied_zh", "已复制命令", "已复制到剪贴板："+updater.BrewUpgradeCommand)

		// Wait for at least 2 polls while still on old version -> must NOT close yet.
		deadline := time.After(time.Second)
		for polls.Load() < 2 {
			select {
			case <-closedCh:
				t.Fatalf("dialog must not auto-close while installed version is still 0.1.0")
			case <-deadline:
				t.Fatalf("timed out waiting for brew version polls")
			default:
				time.Sleep(5 * time.Millisecond)
			}
		}
		select {
		case <-closedCh:
			t.Fatalf("dialog closed prematurely before brew upgrade completed")
		default:
		}

		// Simulate `brew upgrade --cask gemini-acp` updating Info.plist to 0.2.0.
		diskVer.Store("0.2.0")
		select {
		case <-closedCh:
		case <-time.After(time.Second):
			t.Fatalf("expected dialog to auto-close once disk version reached 0.2.0")
		}
	})

	t.Run("manual_close_stops_poll_and_reopen_resumes_monitoring", func(t *testing.T) {
		var diskVer atomic.Value
		diskVer.Store("0.1.0")
		var polls atomic.Int32
		closedCh := make(chan struct{}, 4)

		mgr := NewUpdateDialogManager(
			nil, nil, nil,
			func(text string) error { return nil },
			nil,
		)
		mgr.SetInstalledVersionFn(func() string {
			polls.Add(1)
			return diskVer.Load().(string)
		})
		mgr.brewPollInterval = 15 * time.Millisecond
		mgr.brewPollTimeout = 2 * time.Second
		mgr.onCloseHook = func() {
			select {
			case closedCh <- struct{}{}:
			default:
			}
		}
		mgr.res = brewRes
		mgr.locale = "en"
		mgr.phase = updatePhaseBrew
		var tester *ui.Tester
		mgr.onRefreshHook = func() {
			mgr.syncSignalsFromState(nil)
			if tester != nil {
				tester.Frame()
			}
		}
		tester = mountTestDialog(mgr)

		mgr.handlePrimaryClick()
		assertDialogContains(t, tester, "brew_copied_en", "Copied", "Copied: "+updater.BrewUpgradeCommand)

		// Wait for poll to start, then manually close the dialog.
		for polls.Load() < 1 {
			time.Sleep(5 * time.Millisecond)
		}
		mgr.Close()
		<-closedCh

		// Verify polling stopped cleanly after manual close.
		time.Sleep(40 * time.Millisecond)
		afterClose := polls.Load()
		time.Sleep(60 * time.Millisecond)
		if polls.Load() != afterClose {
			t.Fatalf("expected brew poll to stop after manual close: before=%d after=%d", afterClose, polls.Load())
		}

		// Re-open dialog for the same version -> resumes monitoring and auto-closes when upgraded.
		mgr.Open(brewRes)
		diskVer.Store("v0.2.0")
		select {
		case <-closedCh:
		case <-time.After(time.Second):
			t.Fatalf("expected reopened brew_copied dialog to resume polling and auto-close on v0.2.0")
		}
	})

	t.Run("poll_timeout_stops_cleanly_without_closing", func(t *testing.T) {
		var polls atomic.Int32
		closed := false
		mgr := NewUpdateDialogManager(
			nil, nil, nil,
			func(text string) error { return nil },
			nil,
		)
		mgr.SetInstalledVersionFn(func() string {
			polls.Add(1)
			return "0.1.0"
		})
		mgr.brewPollInterval = 15 * time.Millisecond
		mgr.brewPollTimeout = 60 * time.Millisecond
		mgr.onCloseHook = func() { closed = true }
		mgr.res = brewRes
		mgr.phase = updatePhaseBrew

		mgr.handlePrimaryClick()
		time.Sleep(130 * time.Millisecond)
		afterTimeout := polls.Load()
		time.Sleep(60 * time.Millisecond)
		if polls.Load() != afterTimeout {
			t.Fatalf("expected brew poll to stop after timeout: before=%d after=%d", afterTimeout, polls.Load())
		}
		if closed {
			t.Fatalf("dialog must not auto-close on poll timeout when version did not update")
		}
	})
}
