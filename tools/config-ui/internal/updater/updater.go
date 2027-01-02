package updater

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	InstallSourceDMG      = "dmg"
	InstallSourceHomebrew = "homebrew"
	BrewUpgradeCommand    = "brew upgrade --cask gemini-acp"
)

var DefaultCaskroomDirs = []string{
	"/opt/homebrew/Caskroom/gemini-acp",
	"/usr/local/Caskroom/gemini-acp",
}

// DetectInstallSource classifies whether the current installation is managed by Homebrew Cask.
func DetectInstallSource(appPath string, caskroomDirs []string) string {
	if len(caskroomDirs) == 0 {
		caskroomDirs = DefaultCaskroomDirs
	}
	cleanApp := filepath.Clean(strings.TrimSpace(appPath))
	for _, dir := range caskroomDirs {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			if cleanApp == "" || cleanApp == "/Applications/Gemini ACP.app" || strings.HasPrefix(cleanApp, dir) {
				return InstallSourceHomebrew
			}
		}
	}
	return InstallSourceDMG
}

type CheckResult struct {
	CurrentVersion     string   `json:"current_version"`
	LatestVersion      string   `json:"latest_version"`
	HasUpdate          bool     `json:"has_update"`
	Ignored            bool     `json:"ignored"`
	IsDevBuild         bool     `json:"is_dev_build"`
	InstallSource      string   `json:"install_source"`
	BrewUpgradeCommand string   `json:"brew_upgrade_command,omitempty"`
	ReleaseURL         string   `json:"release_url,omitempty"`
	ChangelogZh        []string `json:"changelog_zh,omitempty"`
	ChangelogEn        []string `json:"changelog_en,omitempty"`
	DownloadedDMGPath  string   `json:"downloaded_dmg_path,omitempty"`
	DownloadedReady    bool     `json:"downloaded_ready"`
	CanAutoInstall     bool     `json:"can_auto_install"`
	FromCache          bool     `json:"from_cache"`
	CheckedAt          string   `json:"checked_at,omitempty"`
}

type DownloadResult struct {
	OK         bool   `json:"ok"`
	Path       string `json:"path,omitempty"`
	SourceName string `json:"source_name,omitempty"`
	Version    string `json:"version,omitempty"`
	Error      string `json:"error,omitempty"`
}

type Manager struct {
	Client        *Client
	StatePath     string
	LockPath      string
	LogPath       string
	DownloadsDir  string
	AppBundlePath    string
	CaskroomDirs     []string
	CanAutoReplaceFn func(appPath, installSource string) (bool, string)
	NowFn            func() time.Time
}

func NewManager(currentVersion, shareDir, downloadsDir, appBundlePath string) *Manager {
	m := &Manager{
		Client:        NewClient(currentVersion),
		StatePath:     filepath.Join(shareDir, "update-state.json"),
		LockPath:      filepath.Join(shareDir, "update.lock"),
		LogPath:       filepath.Join(shareDir, "updater.log"),
		DownloadsDir:  downloadsDir,
		AppBundlePath: appBundlePath,
		CaskroomDirs:  DefaultCaskroomDirs,
		NowFn:         func() time.Time { return time.Now().UTC() },
	}
	m.Client.LogFn = m.logf
	return m
}

func (m *Manager) logf(format string, args ...any) {
	if m == nil {
		return
	}
	Logf(m.LogPath, format, args...)
}

func (m *Manager) now() time.Time {
	if m.NowFn != nil {
		return m.NowFn().UTC()
	}
	return time.Now().UTC()
}

func (m *Manager) InstallSource() string {
	return DetectInstallSource(m.AppBundlePath, m.CaskroomDirs)
}

func normalizeVersionTag(v string) string {
	s := strings.TrimSpace(v)
	if len(s) > 0 && (s[0] == 'v' || s[0] == 'V') {
		s = s[1:]
	}
	return strings.TrimSpace(s)
}

func (m *Manager) buildCheckResult(st State, fromCache bool) CheckResult {
	cur := strings.TrimSpace(m.Client.CurrentVersion)
	isDev := IsDevVersion(cur)
	src := m.InstallSource()
	res := CheckResult{
		CurrentVersion: cur,
		LatestVersion:  st.LatestKnownVersion,
		IsDevBuild:     isDev,
		InstallSource:  src,
		ReleaseURL:     st.LatestReleaseURL,
		ChangelogZh:    st.LatestChangelogZh,
		ChangelogEn:    st.LatestChangelogEn,
		FromCache:      fromCache,
		CheckedAt:      st.LastSuccessAt,
	}
	if src == InstallSourceHomebrew {
		res.BrewUpgradeCommand = BrewUpgradeCommand
	} else if canAuto, _ := m.CanAutoInstall(); canAuto {
		res.CanAutoInstall = true
	}
	// Latest-authoritative policy: any version difference from online _meta/latest.json
	// prompts an update (including rollback when local version is newer than online latest).
	if st.LatestKnownVersion != "" && !isDev {
		if normalizeVersionTag(st.LatestKnownVersion) != normalizeVersionTag(cur) {
			res.HasUpdate = true
		}
	}
	if res.HasUpdate && st.IgnoredVersion != "" && st.IgnoredVersion == st.LatestKnownVersion {
		res.Ignored = true
	}
	if res.HasUpdate && st.DownloadedVersion == st.LatestKnownVersion && st.DownloadedDMGPath != "" {
		if m.isManagedDownloadPath(st.DownloadedDMGPath) {
			if _, err := os.Stat(st.DownloadedDMGPath); err == nil {
				res.DownloadedDMGPath = st.DownloadedDMGPath
				res.DownloadedReady = true
			}
		}
	}
	return res
}

// isManagedDownloadPath verifies p resides inside m.DownloadsDir (e.g. share/updates)
// so legacy ~/Downloads cached paths from older versions do not trigger macOS TCC
// failures in detached hdiutil attach during auto-install.
func (m *Manager) isManagedDownloadPath(p string) bool {
	if strings.TrimSpace(m.DownloadsDir) == "" {
		return true
	}
	base := filepath.Clean(m.DownloadsDir)
	target := filepath.Clean(p)
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// CachedStatus reads local update-state.json without any network call.
func (m *Manager) CachedStatus() CheckResult {
	return m.buildCheckResult(LoadState(m.StatePath), true)
}

// Check performs an update check respecting the 24h throttle and failure backoff unless force is true.
func (m *Manager) Check(ctx context.Context, force bool) (CheckResult, error) {
	lock, err := AcquireLock(m.LockPath)
	if err != nil {
		// Another process is actively checking; return cached state gracefully.
		return m.CachedStatus(), nil
	}
	defer lock.Release()

	now := m.now()
	st := LoadState(m.StatePath)
	if !force && st.ShouldSkipAutoCheck(now) {
		return m.buildCheckResult(st, true), nil
	}

	st.LastCheckAt = now.Format(time.RFC3339)
	lp, err := m.Client.FetchLatest(ctx)
	if err != nil {
		st.ConsecutiveFailures++
		if saveErr := SaveState(m.StatePath, st); saveErr != nil {
			m.logf("check save-state failed: %v", saveErr)
		}
		m.logf("check fetch-latest failed force=%v failures=%d err=%v", force, st.ConsecutiveFailures, err)
		return m.buildCheckResult(st, true), err
	}

	st.LastSuccessAt = now.Format(time.RFC3339)
	st.ConsecutiveFailures = 0

	// Fetch full release metadata whenever online latest differs from local version
	// (including rollback to an older latest) or cached release metadata/changelog is missing.
	needReleaseFetch := st.LatestKnownVersion != lp.Version || st.LatestDMGSHA256 == "" || (len(st.LatestChangelogZh) == 0 && len(st.LatestChangelogEn) == 0)
	if !IsDevVersion(m.Client.CurrentVersion) && normalizeVersionTag(lp.Version) == normalizeVersionTag(m.Client.CurrentVersion) {
		needReleaseFetch = false
	}
	st.LatestKnownVersion = lp.Version
	st.LatestReleasePath = lp.ReleaseMetaPath

	if needReleaseFetch {
		rm, relErr := m.Client.FetchRelease(ctx, lp.ReleaseMetaPath)
		if relErr != nil {
			if saveErr := SaveState(m.StatePath, st); saveErr != nil {
				m.logf("check save-state failed: %v", saveErr)
			}
			m.logf("check fetch-release failed version=%s err=%v", lp.Version, relErr)
			return m.buildCheckResult(st, false), relErr
		}
		st.LatestReleaseURL = rm.ReleaseURL
		st.LatestChangelogZh = rm.Changelog.Zh
		st.LatestChangelogEn = rm.Changelog.En
		st.LatestDMGFilename = rm.Assets.MacOSArm64Dmg.Filename
		st.LatestDMGURL = rm.Assets.MacOSArm64Dmg.URL
		st.LatestDMGSHA256 = rm.Assets.MacOSArm64Dmg.SHA256
		st.LatestDMGSize = rm.Assets.MacOSArm64Dmg.Size
	}

	if saveErr := SaveState(m.StatePath, st); saveErr != nil {
		m.logf("check save-state failed: %v", saveErr)
	}
	res := m.buildCheckResult(st, false)
	m.logf("check ok force=%v current=%s latest=%s has_update=%v source=%s", force, res.CurrentVersion, res.LatestVersion, res.HasUpdate, res.InstallSource)
	return res, nil
}

// DownloadLatest downloads and verifies the latest DMG via community proxies (with GitHub fallback).
func (m *Manager) DownloadLatest(ctx context.Context, onProgress func(DownloadProgress)) (DownloadResult, error) {
	if m.InstallSource() == InstallSourceHomebrew {
		err := errors.New("homebrew installation should upgrade via brew upgrade --cask gemini-acp")
		return DownloadResult{OK: false, Error: err.Error()}, err
	}

	lock, err := AcquireLock(m.LockPath)
	if err != nil {
		return DownloadResult{OK: false, Error: "another update operation is in progress"}, err
	}
	defer lock.Release()

	st := LoadState(m.StatePath)
	if st.LatestKnownVersion == "" || st.LatestDMGURL == "" || st.LatestDMGSHA256 == "" {
		// Refresh metadata on demand.
		lp, err := m.Client.FetchLatest(ctx)
		if err != nil {
			return DownloadResult{OK: false, Error: err.Error()}, err
		}
		rm, err := m.Client.FetchRelease(ctx, lp.ReleaseMetaPath)
		if err != nil {
			return DownloadResult{OK: false, Error: err.Error()}, err
		}
		st.LatestKnownVersion = rm.Version
		st.LatestReleasePath = lp.ReleaseMetaPath
		st.LatestReleaseURL = rm.ReleaseURL
		st.LatestChangelogZh = rm.Changelog.Zh
		st.LatestChangelogEn = rm.Changelog.En
		st.LatestDMGFilename = rm.Assets.MacOSArm64Dmg.Filename
		st.LatestDMGURL = rm.Assets.MacOSArm64Dmg.URL
		st.LatestDMGSHA256 = rm.Assets.MacOSArm64Dmg.SHA256
		st.LatestDMGSize = rm.Assets.MacOSArm64Dmg.Size
	}

	proxies, proxyErr := m.Client.FetchProxies(ctx) // If proxies fetch fails, DownloadAndVerify falls back to direct GitHub.
	if proxyErr != nil {
		m.logf("download fetch-proxies failed (falling back to direct GitHub): %v", proxyErr)
	}
	asset := AssetInfo{
		Filename: st.LatestDMGFilename,
		URL:      st.LatestDMGURL,
		SHA256:   st.LatestDMGSHA256,
		Size:     st.LatestDMGSize,
	}
	path, sourceName, err := m.Client.DownloadAndVerify(ctx, asset, proxies, m.DownloadsDir, onProgress)
	if err != nil {
		m.logf("download failed version=%s err=%v", st.LatestKnownVersion, err)
		return DownloadResult{OK: false, Version: st.LatestKnownVersion, Error: err.Error()}, err
	}
	st.DownloadedVersion = st.LatestKnownVersion
	st.DownloadedDMGPath = path
	if saveErr := SaveState(m.StatePath, st); saveErr != nil {
		m.logf("download save-state failed: %v", saveErr)
	}
	m.logf("download verified version=%s source=%s path=%s", st.LatestKnownVersion, sourceName, path)
	return DownloadResult{
		OK:         true,
		Path:       path,
		SourceName: sourceName,
		Version:    st.LatestKnownVersion,
	}, nil
}

func (m *Manager) IgnoreVersion(version string) error {
	lock, err := AcquireLock(m.LockPath)
	if err != nil {
		return err
	}
	defer lock.Release()
	st := LoadState(m.StatePath)
	st.IgnoredVersion = strings.TrimSpace(version)
	return SaveState(m.StatePath, st)
}

func (m *Manager) MarkNotified(version string) error {
	lock, err := AcquireLock(m.LockPath)
	if err != nil {
		return err
	}
	defer lock.Release()
	st := LoadState(m.StatePath)
	st.NotifiedVersion = strings.TrimSpace(version)
	return SaveState(m.StatePath, st)
}
