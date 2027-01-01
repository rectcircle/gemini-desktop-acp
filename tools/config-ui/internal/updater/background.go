package updater

import (
	"context"
	"fmt"
	"time"
)

type BackgroundOutcome string

const (
	OutcomeSelfCleaned     BackgroundOutcome = "self_cleaned"
	OutcomeSilentError     BackgroundOutcome = "silent_error"
	OutcomeNoAction        BackgroundOutcome = "no_action"
	OutcomeAlreadyNotified BackgroundOutcome = "already_notified"
	OutcomeNotifiedBrew    BackgroundOutcome = "notified_brew"
	OutcomeNotifiedDMG     BackgroundOutcome = "notified_dmg"
	OutcomeNotifiedDMGFall BackgroundOutcome = "notified_dmg_download_fallback"
)

// RunBackgroundCheck executes a single headless update check cycle for the launchd LaunchAgent.
// It never replaces the .app bundle and stays completely silent on network errors.
func RunBackgroundCheck(
	ctx context.Context,
	mgr *Manager,
	la *LaunchAgentManager,
	execPath string,
	notify func(title, body string) error,
) BackgroundOutcome {
	if la != nil && IsAppRemovedOrTrashed(execPath) {
		if err := la.Unregister(mgr.DownloadsDir); err != nil {
			mgr.logf("bg self-clean unregister failed: %v", err)
		}
		mgr.logf("bg outcome=%s exec=%s", OutcomeSelfCleaned, execPath)
		return OutcomeSelfCleaned
	}

	checkCtx, cancelCheck := context.WithTimeout(ctx, 15*time.Second)
	res, err := mgr.Check(checkCtx, false)
	cancelCheck()
	if err != nil {
		mgr.logf("bg outcome=%s err=%v", OutcomeSilentError, err)
		return OutcomeSilentError
	}
	if !res.HasUpdate || res.Ignored {
		return OutcomeNoAction
	}

	st := LoadState(mgr.StatePath)
	if st.NotifiedVersion == res.LatestVersion {
		return OutcomeAlreadyNotified
	}

	if notify == nil {
		notify = SendNativeNotification
	}

	if res.InstallSource == InstallSourceHomebrew {
		title := fmt.Sprintf("Gemini ACP v%s 可用", res.LatestVersion)
		body := "请打开 Gemini ACP 复制 Homebrew 升级命令。"
		if nErr := notify(title, body); nErr != nil {
			mgr.logf("bg notify(brew) failed version=%s err=%v", res.LatestVersion, nErr)
		}
		if mErr := mgr.MarkNotified(res.LatestVersion); mErr != nil {
			mgr.logf("bg mark-notified failed version=%s err=%v", res.LatestVersion, mErr)
		}
		mgr.logf("bg outcome=%s version=%s", OutcomeNotifiedBrew, res.LatestVersion)
		return OutcomeNotifiedBrew
	}

	// Non-Homebrew DMG installation: pre-download & verify SHA-256 into share/updates without touching .app.
	dlReady := res.DownloadedReady
	if !dlReady {
		dlCtx, cancelDL := context.WithTimeout(ctx, DefaultDownloadTimeout)
		dlRes, dlErr := mgr.DownloadLatest(dlCtx, nil)
		cancelDL()
		if dlErr == nil && dlRes.OK {
			dlReady = true
		} else if dlErr != nil {
			mgr.logf("bg pre-download failed version=%s err=%v", res.LatestVersion, dlErr)
		}
	}

	if dlReady {
		title := fmt.Sprintf("Gemini ACP v%s 已就绪", res.LatestVersion)
		body := "安装包已下载并校验完成，请打开 Gemini ACP 完成更新。"
		if nErr := notify(title, body); nErr != nil {
			mgr.logf("bg notify(dmg) failed version=%s err=%v", res.LatestVersion, nErr)
		}
		if mErr := mgr.MarkNotified(res.LatestVersion); mErr != nil {
			mgr.logf("bg mark-notified failed version=%s err=%v", res.LatestVersion, mErr)
		}
		mgr.logf("bg outcome=%s version=%s", OutcomeNotifiedDMG, res.LatestVersion)
		return OutcomeNotifiedDMG
	}

	title := fmt.Sprintf("发现新版本 Gemini ACP v%s", res.LatestVersion)
	body := "请打开 Gemini ACP 查看更新。"
	if nErr := notify(title, body); nErr != nil {
		mgr.logf("bg notify(dmg-fallback) failed version=%s err=%v", res.LatestVersion, nErr)
	}
	if mErr := mgr.MarkNotified(res.LatestVersion); mErr != nil {
		mgr.logf("bg mark-notified failed version=%s err=%v", res.LatestVersion, mErr)
	}
	mgr.logf("bg outcome=%s version=%s", OutcomeNotifiedDMGFall, res.LatestVersion)
	return OutcomeNotifiedDMGFall
}
