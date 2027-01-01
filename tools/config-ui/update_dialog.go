package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gemini-desktop-acp-config-ui/internal/updater"
)

const (
	updateDialogWidth       = 480
	updateDialogHeight      = 420
	defaultBrewPollInterval = 3 * time.Second
	defaultBrewPollTimeout  = 30 * time.Minute
)

var updateStateChangedEvent = mygo.NewEvent[UpdateCheckResponse]("update-state-changed")

type updateDialogPhase string

const (
	updatePhaseIdle        updateDialogPhase = "idle"
	updatePhaseDownloading updateDialogPhase = "downloading"
	updatePhaseVerifying   updateDialogPhase = "verifying"
	updatePhaseCancelled   updateDialogPhase = "cancelled"
	updatePhaseReady       updateDialogPhase = "ready"
	updatePhaseInstalling  updateDialogPhase = "installing"
	updatePhaseFailed      updateDialogPhase = "failed"
	updatePhaseBrew        updateDialogPhase = "brew"
	updatePhaseBrewCopied  updateDialogPhase = "brew_copied"
)

type updateDialogCopy struct {
	WindowTitle     string
	Headline        string
	VersionLine     string
	NotesHeading    string
	NoNotesFallback string
	PrimaryLabel    string
	SkipLabel       string
	LaterLabel      string
	CancelLabel     string
	IsDownloading   bool
	StatusText      string
	ShowProgress    bool
	ProgressPct     float32
}

// buildUpdateDialogCopy computes localized, concise, zero-jargon copy for the native MyGo update dialog.
// Pure function so all states (idle, downloading, verifying, ready, failed, brew, zh/en, rollback) are unit-tested.
func buildUpdateDialogCopy(res updater.CheckResult, locale string, phase updateDialogPhase, downloadedBytes, totalBytes int64, errMsg string) updateDialogCopy {
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	curVer := formatVerTag(res.CurrentVersion)
	latVer := formatVerTag(res.LatestVersion)
	isBrew := res.InstallSource == updater.InstallSourceHomebrew
	if isBrew && phase == updatePhaseIdle {
		phase = updatePhaseBrew
	}
	if !isBrew && phase == updatePhaseIdle && res.DownloadedReady && strings.TrimSpace(res.DownloadedDMGPath) != "" {
		phase = updatePhaseReady
	}

	var c updateDialogCopy
	if en {
		c.WindowTitle = "Software Update"
		c.Headline = "New Version Available: " + latVer
		c.VersionLine = fmt.Sprintf("Current %s  ->  Online latest %s", curVer, latVer)
		c.NotesHeading = "Release Notes"
		c.NoNotesFallback = "No release notes available for this version."
		c.SkipLabel = "Skip This Version"
		c.LaterLabel = "Later"
		c.CancelLabel = "Cancel"
	} else {
		c.WindowTitle = "软件更新"
		c.Headline = "发现新版本 " + latVer
		c.VersionLine = fmt.Sprintf("当前版本 %s  →  线上最新 %s", curVer, latVer)
		c.NotesHeading = "更新说明"
		c.NoNotesFallback = "暂无该版本的更新说明。"
		c.SkipLabel = "忽略此版本"
		c.LaterLabel = "稍后"
		c.CancelLabel = "取消"
	}

	switch phase {
	case updatePhaseBrew:
		if en {
			c.PrimaryLabel = "Copy Upgrade Command"
			c.StatusText = "Installed via Homebrew: " + brewCmdOrDefault(res.BrewUpgradeCommand)
		} else {
			c.PrimaryLabel = "复制升级命令"
			c.StatusText = "当前为 Homebrew 安装，终端执行：" + brewCmdOrDefault(res.BrewUpgradeCommand)
		}
	case updatePhaseBrewCopied:
		if en {
			c.PrimaryLabel = "Copied"
			c.StatusText = "Copied: " + brewCmdOrDefault(res.BrewUpgradeCommand)
		} else {
			c.PrimaryLabel = "已复制命令"
			c.StatusText = "已复制到剪贴板：" + brewCmdOrDefault(res.BrewUpgradeCommand)
		}
	case updatePhaseDownloading:
		c.IsDownloading = true
		c.ShowProgress = true
		var pct float32
		if totalBytes > 0 && downloadedBytes > 0 {
			p := float32(downloadedBytes*100) / float32(totalBytes)
			if p > 99 {
				p = 99
			}
			pct = p
		}
		c.ProgressPct = pct
		if en {
			c.PrimaryLabel = "Downloading..."
			if totalBytes > 0 {
				c.StatusText = fmt.Sprintf("Downloading installer... %d%% (%s / %s)", int(pct), formatBytesShort(downloadedBytes), formatBytesShort(totalBytes))
			} else {
				c.StatusText = "Downloading installer..."
			}
		} else {
			c.PrimaryLabel = "下载中..."
			if totalBytes > 0 {
				c.StatusText = fmt.Sprintf("正在下载安装包... %d%%（%s / %s）", int(pct), formatBytesShort(downloadedBytes), formatBytesShort(totalBytes))
			} else {
				c.StatusText = "正在下载安装包..."
			}
		}
	case updatePhaseVerifying:
		c.IsDownloading = true
		c.ShowProgress = true
		c.ProgressPct = 100
		if en {
			c.PrimaryLabel = "Verifying..."
			c.StatusText = "Verifying SHA-256 checksum..."
		} else {
			c.PrimaryLabel = "校验中..."
			c.StatusText = "正在校验 SHA-256 完整性..."
		}
	case updatePhaseCancelled:
		if en {
			c.PrimaryLabel = "Download & Install"
			c.StatusText = "Download cancelled. You can retry anytime."
		} else {
			c.PrimaryLabel = "立即下载安装"
			c.StatusText = "已取消下载，可随时重新下载。"
		}
	case updatePhaseReady:
		c.ShowProgress = true
		c.ProgressPct = 100
		if res.CanAutoInstall && !isBrew {
			if en {
				c.PrimaryLabel = "Restart & Install"
				c.StatusText = "Download verified (SHA-256). Click to restart and install."
			} else {
				c.PrimaryLabel = "重启并安装"
				c.StatusText = "下载完成，SHA-256 校验通过。点击重启并自动安装。"
			}
		} else {
			if en {
				c.PrimaryLabel = "Open Installer"
				c.StatusText = "Download complete — SHA-256 verified. Open the DMG to install."
			} else {
				c.PrimaryLabel = "打开安装包"
				c.StatusText = "下载完成，SHA-256 校验通过。点击打开 DMG 完成安装。"
			}
		}
	case updatePhaseInstalling:
		c.IsDownloading = true
		c.ShowProgress = true
		c.ProgressPct = 100
		if en {
			c.PrimaryLabel = "Restarting..."
			c.StatusText = "Installing update and restarting..."
		} else {
			c.PrimaryLabel = "正在重启..."
			c.StatusText = "正在安装更新并重启..."
		}
	case updatePhaseFailed:
		if en {
			c.PrimaryLabel = "Retry Download"
			c.StatusText = "Download or SHA-256 verification failed. Retry or check your network."
		} else {
			c.PrimaryLabel = "重试下载"
			c.StatusText = "下载或 SHA-256 校验失败，请重试或检查网络。"
		}
		_ = errMsg
	default:
		if en {
			c.PrimaryLabel = "Download & Install"
			c.StatusText = "Will download DMG and verify SHA-256 before opening."
		} else {
			c.PrimaryLabel = "立即下载安装"
			c.StatusText = "将下载安装包并自动完成 SHA-256 校验。"
		}
	}

	return c
}

func selectChangelogItems(res updater.CheckResult, locale string) []string {
	if strings.EqualFold(strings.TrimSpace(locale), "en") {
		if len(res.ChangelogEn) > 0 {
			return res.ChangelogEn
		}
		return res.ChangelogZh
	}
	if len(res.ChangelogZh) > 0 {
		return res.ChangelogZh
	}
	return res.ChangelogEn
}

func formatVerTag(v string) string {
	s := strings.TrimSpace(v)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "v") || strings.HasPrefix(s, "V") {
		return "v" + s[1:]
	}
	return "v" + s
}

func brewCmdOrDefault(cmd string) string {
	if strings.TrimSpace(cmd) != "" {
		return strings.TrimSpace(cmd)
	}
	return updater.BrewUpgradeCommand
}

func formatBytesShort(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	const mb = 1024 * 1024
	const kb = 1024
	if n >= mb {
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	}
	if n >= kb {
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	}
	return fmt.Sprintf("%d B", n)
}

// UpdateDialogManager owns the standalone native MyGo UI update dialog window (zero WebView).
type UpdateDialogManager struct {
	mu      sync.Mutex
	mainWin *mygo.Window
	win     *mygo.Window
	locale  string

	res             updater.CheckResult
	phase           updateDialogPhase
	downloadedBytes int64
	totalBytes      int64
	lastErr         string
	cancelDL         context.CancelFunc
	dlGen            uint64
	cancelBrewPoll   context.CancelFunc
	brewPollGen      uint64
	brewPollInterval time.Duration
	brewPollTimeout  time.Duration
	flushQueued      atomic.Bool
	onRefreshHook    func()
	onCloseHook      func()

	// Callbacks wired to ConfigService
	downloadFn     func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult
	ignoreFn       func(version string) error
	installFn      func(dmgPath string) error
	installedVerFn func() string
	openDMGFn      func(path string) error
	copyFn         func(text string) error
	onStateFn      func(res updater.CheckResult)

	// Reactive signals bound to the native MyGo UI window
	headlineSig     *ui.Signal[string]
	versionLineSig  *ui.Signal[string]
	notesHeadingSig *ui.Signal[string]
	notesBodySig    *ui.Signal[string]
	statusSig       *ui.Signal[string]
	primaryLabelSig *ui.Signal[string]
	skipLabelSig    *ui.Signal[string]
	laterLabelSig   *ui.Signal[string]
	cancelLabelSig  *ui.Signal[string]
	downloadingSig  *ui.Signal[bool]
	showProgressSig *ui.Signal[bool]
	progressPctSig  *ui.Signal[float32]
}

func NewUpdateDialogManager(
	downloadFn func(ctx context.Context, onProgress func(updater.DownloadProgress)) updater.DownloadResult,
	ignoreFn func(version string) error,
	openDMGFn func(path string) error,
	copyFn func(text string) error,
	onStateFn func(res updater.CheckResult),
) *UpdateDialogManager {
	return &UpdateDialogManager{
		locale:     "zh",
		phase:      updatePhaseIdle,
		downloadFn: downloadFn,
		ignoreFn:   ignoreFn,
		openDMGFn:  openDMGFn,
		copyFn:     copyFn,
		onStateFn:  onStateFn,
	}
}

func (m *UpdateDialogManager) AttachMainWindow(w *mygo.Window) {
	m.mu.Lock()
	m.mainWin = w
	m.mu.Unlock()
}

func (m *UpdateDialogManager) SetInstallFn(fn func(dmgPath string) error) {
	m.mu.Lock()
	m.installFn = fn
	m.mu.Unlock()
}

func (m *UpdateDialogManager) SetInstalledVersionFn(fn func() string) {
	m.mu.Lock()
	m.installedVerFn = fn
	m.mu.Unlock()
}

func (m *UpdateDialogManager) SetLocale(locale string) {
	loc := strings.ToLower(strings.TrimSpace(locale))
	if loc != "en" {
		loc = "zh"
	}
	m.mu.Lock()
	m.locale = loc
	hasTarget := (m.win != nil && !m.win.IsDestroyed()) || m.onRefreshHook != nil
	m.mu.Unlock()
	if hasTarget {
		m.refreshSignals()
	}
}

// Open displays (or updates and focuses) the native MyGo UI update dialog for res.
func (m *UpdateDialogManager) Open(res updater.CheckResult) {
	if !res.HasUpdate || res.IsDevBuild || strings.TrimSpace(res.LatestVersion) == "" {
		return
	}

	m.mu.Lock()
	mainWin := m.mainWin
	existing := m.win
	hasHookView := m.onRefreshHook != nil && m.headlineSig != nil
	sameVersion := m.res.LatestVersion == res.LatestVersion
	m.res = res
	var cancelStale context.CancelFunc
	var cancelStaleBrew context.CancelFunc
	cachedReady := res.InstallSource != updater.InstallSourceHomebrew &&
		res.DownloadedReady && strings.TrimSpace(res.DownloadedDMGPath) != ""
	if cachedReady {
		if m.cancelDL != nil {
			cancelStale = m.cancelDL
			m.cancelDL = nil
		}
		cancelStaleBrew = m.stopBrewPollLocked()
		m.dlGen++
		m.phase = updatePhaseReady
		m.downloadedBytes = 0
		m.totalBytes = 0
		m.lastErr = ""
	} else if !sameVersion || (m.phase != updatePhaseDownloading && m.phase != updatePhaseVerifying && m.phase != updatePhaseBrewCopied) {
		cancelStaleBrew = m.stopBrewPollLocked()
		if res.InstallSource == updater.InstallSourceHomebrew {
			m.phase = updatePhaseBrew
		} else {
			m.phase = updatePhaseIdle
		}
		m.downloadedBytes = 0
		m.totalBytes = 0
		m.lastErr = ""
	}
	locale := m.locale
	phase := m.phase
	dlBytes := m.downloadedBytes
	totBytes := m.totalBytes
	errMsg := m.lastErr
	m.mu.Unlock()

	if cancelStale != nil {
		cancelStale()
	}
	if cancelStaleBrew != nil {
		cancelStaleBrew()
	}

	if existing != nil && !existing.IsDestroyed() {
		m.refreshSignals()
		if phase == updatePhaseBrewCopied {
			m.startBrewPoll()
		}
		existing.Show()
		existing.Focus()
		return
	}
	if hasHookView {
		m.refreshSignals()
		if phase == updatePhaseBrewCopied {
			m.startBrewPoll()
		}
		return
	}

	initCopy := buildUpdateDialogCopy(res, locale, phase, dlBytes, totBytes, errMsg)

	x, y := 220, 140
	var parentWin *mygo.Window
	if mainWin != nil && !mainWin.IsDestroyed() {
		parentWin = mainWin
		mb := mainWin.Bounds()
		x = mb.X + (mb.Width-updateDialogWidth)/2
		y = mb.Y + (mb.Height-updateDialogHeight)/2
		if x < 40 {
			x = 40
		}
		if y < 44 {
			y = 44
		}
	}

	var w *mygo.Window
	w = mygo.NewWindow(mygo.WindowOptions{
		Title:     initCopy.WindowTitle,
		Width:     updateDialogWidth,
		Height:    updateDialogHeight,
		MinWidth:  updateDialogWidth,
		MaxWidth:  updateDialogWidth,
		MinHeight: updateDialogHeight,
		MaxHeight: updateDialogHeight,
		X:         x,
		Y:         y,
		// Keep update dialog ordered above the main window (Sparkle-style child window, non-modal)
		// so clicking controls in the main window (e.g. switching language) never occludes the dialog
		// and pauses MyGo's off-screen frame presentation.
		Parent: parentWin,
		Content: ui.View(func() {
			m.mu.Lock()
			mountCopy := m.initSignalsFromStateLocked()
			m.mu.Unlock()
			if w != nil && !w.IsDestroyed() && mountCopy.WindowTitle != initCopy.WindowTitle {
				w.SetTitle(mountCopy.WindowTitle)
			}
			m.renderDialog()
		}),
	})

	w.OnClosed(func() {
		m.mu.Lock()
		var cancelBrew context.CancelFunc
		if m.win == w {
			if m.cancelDL != nil {
				m.cancelDL()
				m.cancelDL = nil
			}
			cancelBrew = m.stopBrewPollLocked()
			m.dlGen++
			m.win = nil
			m.headlineSig = nil
			m.versionLineSig = nil
			m.notesHeadingSig = nil
			m.notesBodySig = nil
			m.statusSig = nil
			m.primaryLabelSig = nil
			m.skipLabelSig = nil
			m.laterLabelSig = nil
			m.cancelLabelSig = nil
			m.downloadingSig = nil
			m.showProgressSig = nil
			m.progressPctSig = nil
		}
		m.mu.Unlock()
		if cancelBrew != nil {
			cancelBrew()
		}
	})

	m.mu.Lock()
	m.win = w
	shouldResumeBrewPoll := m.phase == updatePhaseBrewCopied
	m.mu.Unlock()
	if shouldResumeBrewPoll {
		m.startBrewPoll()
	}
}

func (m *UpdateDialogManager) Close() {
	m.mu.Lock()
	w := m.win
	cancel := m.cancelDL
	cancelBrew := m.stopBrewPollLocked()
	onClose := m.onCloseHook
	m.win = nil
	m.cancelDL = nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if cancelBrew != nil {
		cancelBrew()
	}
	if w != nil && !w.IsDestroyed() {
		w.Close()
	}
	if onClose != nil {
		onClose()
	}
}

// stopBrewPollLocked cancels and invalidates any active brew upgrade poll.
// Caller must hold m.mu and invoke the returned CancelFunc after unlocking.
func (m *UpdateDialogManager) stopBrewPollLocked() context.CancelFunc {
	m.brewPollGen++
	cancel := m.cancelBrewPoll
	m.cancelBrewPoll = nil
	return cancel
}

// startBrewPoll monitors the installed bundle version on disk after the user copies
// the Homebrew upgrade command, and automatically closes the update dialog once the
// installed version matches the target online latest version.
func (m *UpdateDialogManager) startBrewPoll() {
	m.mu.Lock()
	if m.res.InstallSource != updater.InstallSourceHomebrew || m.phase != updatePhaseBrewCopied {
		m.mu.Unlock()
		return
	}
	latestVer := strings.TrimSpace(m.res.LatestVersion)
	verFn := m.installedVerFn
	if latestVer == "" || verFn == nil {
		m.mu.Unlock()
		return
	}
	interval := m.brewPollInterval
	if interval <= 0 {
		interval = defaultBrewPollInterval
	}
	timeout := m.brewPollTimeout
	if timeout <= 0 {
		timeout = defaultBrewPollTimeout
	}
	prevCancel := m.stopBrewPollLocked()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	m.cancelBrewPoll = cancel
	gen := m.brewPollGen
	m.mu.Unlock()

	if prevCancel != nil {
		prevCancel()
	}

	go func() {
		defer cancel()
		checkOnce := func() bool {
			installed := verFn()
			if !updater.ShouldAutoCloseAfterBrewUpgrade(installed, latestVer) {
				return false
			}
			m.mu.Lock()
			stillCurrent := m.brewPollGen == gen && m.phase == updatePhaseBrewCopied
			m.mu.Unlock()
			if !stillCurrent {
				return true
			}
			m.Close()
			return true
		}

		if checkOnce() {
			return
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				m.mu.Lock()
				if m.brewPollGen == gen {
					m.cancelBrewPoll = nil
				}
				m.mu.Unlock()
				return
			case <-ticker.C:
				if checkOnce() {
					return
				}
			}
		}
	}()
}

func formatReleaseNotesBlock(res updater.CheckResult, locale, fallback string) string {
	items := selectChangelogItems(res, locale)
	if len(items) == 0 {
		return fallback
	}
	var b strings.Builder
	for i, item := range items {
		line := strings.TrimSpace(item)
		if line == "" {
			continue
		}
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("• ")
		b.WriteString(line)
	}
	if b.Len() == 0 {
		return fallback
	}
	return b.String()
}

// initSignalsFromStateLocked initializes all reactive signals from the latest
// manager state at mount time (preventing stale pre-mount snapshots if locale or
// phase changed between NewWindow and async mount). Caller must hold m.mu.
func (m *UpdateDialogManager) initSignalsFromStateLocked() updateDialogCopy {
	c := buildUpdateDialogCopy(m.res, m.locale, m.phase, m.downloadedBytes, m.totalBytes, m.lastErr)
	notesText := formatReleaseNotesBlock(m.res, m.locale, c.NoNotesFallback)
	m.headlineSig = ui.NewSignal(c.Headline)
	m.versionLineSig = ui.NewSignal(c.VersionLine)
	m.notesHeadingSig = ui.NewSignal(c.NotesHeading)
	m.notesBodySig = ui.NewSignal(notesText)
	m.statusSig = ui.NewSignal(c.StatusText)
	m.primaryLabelSig = ui.NewSignal(c.PrimaryLabel)
	m.skipLabelSig = ui.NewSignal(c.SkipLabel)
	m.laterLabelSig = ui.NewSignal(c.LaterLabel)
	m.cancelLabelSig = ui.NewSignal(c.CancelLabel)
	m.downloadingSig = ui.NewSignal(c.IsDownloading)
	m.showProgressSig = ui.NewSignal(c.ShowProgress)
	m.progressPctSig = ui.NewSignal(c.ProgressPct)
	return c
}

// syncSignalsFromState reads the latest manager state and pushes every signal
// atomically. When targetWin is non-nil, verifies m.win == targetWin and not
// destroyed before mutating signals so stale updates from closed windows are ignored.
func (m *UpdateDialogManager) syncSignalsFromState(targetWin *mygo.Window) (string, bool) {
	m.mu.Lock()
	if targetWin != nil && (m.win != targetWin || targetWin.IsDestroyed()) {
		m.mu.Unlock()
		return "", false
	}
	res := m.res
	locale := m.locale
	phase := m.phase
	dlBytes := m.downloadedBytes
	totBytes := m.totalBytes
	errMsg := m.lastErr
	headlineSig := m.headlineSig
	versionLineSig := m.versionLineSig
	notesHeadingSig := m.notesHeadingSig
	notesBodySig := m.notesBodySig
	statusSig := m.statusSig
	primaryLabelSig := m.primaryLabelSig
	skipLabelSig := m.skipLabelSig
	laterLabelSig := m.laterLabelSig
	cancelLabelSig := m.cancelLabelSig
	downloadingSig := m.downloadingSig
	showProgressSig := m.showProgressSig
	progressPctSig := m.progressPctSig
	m.mu.Unlock()

	if headlineSig == nil {
		return "", false
	}
	c := buildUpdateDialogCopy(res, locale, phase, dlBytes, totBytes, errMsg)
	notesText := formatReleaseNotesBlock(res, locale, c.NoNotesFallback)

	headlineSig.Set(c.Headline)
	versionLineSig.Set(c.VersionLine)
	notesHeadingSig.Set(c.NotesHeading)
	notesBodySig.Set(notesText)
	statusSig.Set(c.StatusText)
	primaryLabelSig.Set(c.PrimaryLabel)
	skipLabelSig.Set(c.SkipLabel)
	laterLabelSig.Set(c.LaterLabel)
	if cancelLabelSig != nil {
		cancelLabelSig.Set(c.CancelLabel)
	}
	if downloadingSig != nil {
		downloadingSig.Set(c.IsDownloading)
	}
	showProgressSig.Set(c.ShowProgress)
	progressPctSig.Set(c.ProgressPct)
	return c.WindowTitle, true
}

func (m *UpdateDialogManager) scheduleSurfaceFlush(w *mygo.Window) {
	if w == nil || w.IsDestroyed() {
		return
	}
	if !m.flushQueued.CompareAndSwap(false, true) {
		return
	}
	go func() {
		mygo.RunOnMain(func() {
			m.flushQueued.Store(false)
			if w.IsDestroyed() {
				return
			}
			flushUpdateDialogSurface(w)
		})
	}()
}

func (m *UpdateDialogManager) refreshSignals() {
	m.mu.Lock()
	w := m.win
	onRefresh := m.onRefreshHook
	m.mu.Unlock()

	if onRefresh != nil {
		onRefresh()
	}

	if w == nil || w.IsDestroyed() {
		return
	}
	// Always read the latest state INSIDE w.Update on the main thread so
	// concurrent state transitions (e.g. downloading -> cached ready, or
	// SetLocale racing with download callbacks) can never apply stale snapshots
	// out of order.
	w.Update(func() {
		title, ok := m.syncSignalsFromState(w)
		if !ok {
			return
		}
		if title != "" {
			w.SetTitle(title)
		}
		m.scheduleSurfaceFlush(w)
	})
	w.Invalidate()
}

func (m *UpdateDialogManager) handlePrimaryClick() {
	m.mu.Lock()
	phase := m.phase
	res := m.res
	copyFn := m.copyFn
	installFn := m.installFn
	openDMGFn := m.openDMGFn
	downloadFn := m.downloadFn
	m.mu.Unlock()

	if phase == updatePhaseDownloading || phase == updatePhaseVerifying || phase == updatePhaseInstalling {
		return
	}

	if res.InstallSource == updater.InstallSourceHomebrew {
		cmd := brewCmdOrDefault(res.BrewUpgradeCommand)
		if copyFn != nil {
			_ = copyFn(cmd)
		}
		m.mu.Lock()
		m.phase = updatePhaseBrewCopied
		m.mu.Unlock()
		m.refreshSignals()
		m.startBrewPoll()
		return
	}

	if phase == updatePhaseReady && strings.TrimSpace(res.DownloadedDMGPath) != "" {
		if res.CanAutoInstall && installFn != nil {
			m.mu.Lock()
			m.phase = updatePhaseInstalling
			m.mu.Unlock()
			m.refreshSignals()
			if err := installFn(res.DownloadedDMGPath); err == nil {
				return
			}
			// Auto-replace failed or became ineligible: gracefully fall back to manual DMG open.
			m.mu.Lock()
			m.res.CanAutoInstall = false
			m.phase = updatePhaseReady
			m.mu.Unlock()
			m.refreshSignals()
		}
		if openDMGFn != nil {
			_ = openDMGFn(res.DownloadedDMGPath)
		}
		return
	}

	if downloadFn == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), updater.DefaultDownloadTimeout)
	m.mu.Lock()
	if m.cancelDL != nil {
		m.cancelDL()
	}
	m.dlGen++
	gen := m.dlGen
	m.cancelDL = cancel
	m.phase = updatePhaseDownloading
	m.downloadedBytes = 0
	m.totalBytes = 0
	m.lastErr = ""
	m.mu.Unlock()
	m.refreshSignals()

	go func() {
		defer cancel()
		dl := downloadFn(ctx, func(p updater.DownloadProgress) {
			m.mu.Lock()
			if m.dlGen != gen {
				m.mu.Unlock()
				return
			}
			m.downloadedBytes = p.DownloadedBytes
			m.totalBytes = p.TotalBytes
			if p.TotalBytes > 0 && p.DownloadedBytes >= p.TotalBytes {
				m.phase = updatePhaseVerifying
			} else {
				m.phase = updatePhaseDownloading
			}
			m.mu.Unlock()
			m.refreshSignals()
		})

		m.mu.Lock()
		if m.dlGen != gen {
			m.mu.Unlock()
			return
		}
		m.cancelDL = nil
		if dl.OK && strings.TrimSpace(dl.Path) != "" {
			m.res.DownloadedReady = true
			m.res.DownloadedDMGPath = dl.Path
			m.phase = updatePhaseReady
			m.lastErr = ""
		} else {
			m.phase = updatePhaseFailed
			m.lastErr = dl.Error
		}
		updatedRes := m.res
		onState := m.onStateFn
		m.mu.Unlock()

		m.refreshSignals()
		if onState != nil {
			onState(updatedRes)
		}
	}()
}

// handleCancelDownload cancels the in-flight download (cleaning up temp .part files via ctx cancellation)
// and returns the dialog to an interactive state without closing it.
func (m *UpdateDialogManager) handleCancelDownload() {
	m.mu.Lock()
	if m.phase != updatePhaseDownloading && m.phase != updatePhaseVerifying {
		m.mu.Unlock()
		return
	}
	cancel := m.cancelDL
	m.cancelDL = nil
	m.dlGen++
	m.phase = updatePhaseCancelled
	m.downloadedBytes = 0
	m.totalBytes = 0
	m.lastErr = ""
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.refreshSignals()
}

func (m *UpdateDialogManager) handleSkipClick() {
	m.mu.Lock()
	ver := strings.TrimSpace(m.res.LatestVersion)
	ignoreFn := m.ignoreFn
	onState := m.onStateFn
	res := m.res
	m.mu.Unlock()

	if ver != "" && ignoreFn != nil {
		_ = ignoreFn(ver)
		res.Ignored = true
	}
	if onState != nil {
		onState(res)
	}
	m.Close()
}

func (m *UpdateDialogManager) renderDialog() {
	rootStyle := s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(20, 22),
		s.Gap(12),
		s.Background(s.Palette.Background),
	)
	headerStyle := s.Of(
		s.Width(s.Fill),
		s.Gap(4),
	)
	headlineStyle := s.Of(
		s.FontSize(17),
		s.FontWeight(s.Bold),
		s.TextColor(s.Palette.Text),
	)
	versionLineStyle := s.Of(
		s.FontSize(12),
		s.TextColor(s.Palette.TextMuted),
	)
	notesHeadingStyle := s.Of(
		s.FontSize(12),
		s.FontWeight(s.Bold),
		s.TextColor(s.Palette.TextMuted),
	)
	notesBoxStyle := s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.MinHeight(140),
		s.Padding(12, 14),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(10),
	)
	notesBodyStyle := s.Of(
		s.Width(s.Fill),
		s.FontSize(12.5),
		s.TextColor(s.Palette.Text),
	)
	statusStyle := s.Of(
		s.Width(s.Fill),
		s.FontSize(11.5),
		s.TextColor(s.Palette.TextMuted),
	)
	progressTrackStyle := s.Of(
		s.Width(s.Fill),
		s.Height(6),
		s.Background(s.Palette.Border),
		s.Radius(3),
	)
	footerStyle := s.Of(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
	)
	spacerStyle := s.Of(s.Grow(1))

	ui.Column().Style(rootStyle).Children(func() {
		ui.Column().Style(headerStyle).Children(func() {
			ui.Text(m.headlineSig.Get).Style(headlineStyle)
			ui.Text(m.versionLineSig.Get).Style(versionLineStyle)
		})

		ui.Column().Style(s.Of(s.Width(s.Fill), s.Grow(1), s.Gap(6))).Children(func() {
			ui.Text(m.notesHeadingSig.Get).Style(notesHeadingStyle)
			ui.ScrollView().Style(notesBoxStyle).Children(func() {
				ui.Text(m.notesBodySig.Get).Style(notesBodyStyle)
			})
		})

		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
			ui.Show(m.showProgressSig.Get, func() {
				ui.Box().Style(progressTrackStyle).Children(func() {
					ui.Box().Style(s.Of(
						s.Height(s.Fill),
						s.Width(func() s.Length { return s.Percent(m.progressPctSig.Get()) }),
						s.Background(s.Palette.Accent),
						s.Radius(3),
					))
				})
			})
			ui.Text(m.statusSig.Get).Style(statusStyle)
		})

		ui.Row().Style(footerStyle).Children(func() {
			ui.Show(m.downloadingSig.Get, func() {
				ui.Box().Style(spacerStyle)
				ui.Button(m.cancelLabelSig.Get).OnClick(func() { m.handleCancelDownload() })
				ui.PrimaryButton(m.primaryLabelSig.Get).OnClick(func() { m.handlePrimaryClick() })
			}, func() {
				ui.Button(m.skipLabelSig.Get).OnClick(func() { m.handleSkipClick() })
				ui.Box().Style(spacerStyle)
				ui.Button(m.laterLabelSig.Get).OnClick(func() { m.Close() })
				ui.PrimaryButton(m.primaryLabelSig.Get).OnClick(func() { m.handlePrimaryClick() })
			})
		})
	})
}

func openDMGInstallerFile(path string) error {
	p := strings.TrimSpace(path)
	if p == "" {
		return fmt.Errorf("empty download path")
	}
	if _, err := os.Stat(p); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		return exec.Command("/usr/bin/open", p).Start()
	}
	return nil
}
