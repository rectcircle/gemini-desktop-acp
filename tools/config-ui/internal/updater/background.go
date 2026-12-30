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
		_ = la.Unregister(mgr.DownloadsDir)
		return OutcomeSelfCleaned
	}

	checkCtx, cancelCheck := context.WithTimeout(ctx, 15*time.Second)
	res, err := mgr.Check(checkCtx, false)
	cancelCheck()
	if err != nil {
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
		_ = notify(title, body)
		_ = mgr.MarkNotified(res.LatestVersion)
		return OutcomeNotifiedBrew
	}

	// Non-Homebrew DMG installation: pre-download & verify SHA-256 into Downloads without touching .app.
	dlReady := res.DownloadedReady
	if !dlReady {
		dlCtx, cancelDL := context.WithTimeout(ctx, DefaultDownloadTimeout)
		dlRes, dlErr := mgr.DownloadLatest(dlCtx, nil)
		cancelDL()
		if dlErr == nil && dlRes.OK {
			dlReady = true
		}
	}

	if dlReady {
		title := fmt.Sprintf("Gemini ACP v%s 已就绪", res.LatestVersion)
		body := "安装包已下载并校验完成，请打开“下载”目录安装。"
		_ = notify(title, body)
		_ = mgr.MarkNotified(res.LatestVersion)
		return OutcomeNotifiedDMG
	}

	title := fmt.Sprintf("发现新版本 Gemini ACP v%s", res.LatestVersion)
	body := "请打开 Gemini ACP 查看更新。"
	_ = notify(title, body)
	_ = mgr.MarkNotified(res.LatestVersion)
	return OutcomeNotifiedDMGFall
}
