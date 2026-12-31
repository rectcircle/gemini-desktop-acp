package cfgstore

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	axHelperBinName             = "gemini-ax-helper"
	axHelperVersionFile         = "gemini-ax-helper.version"
	helperVersionProbeTimeout   = 1500 * time.Millisecond
	helperVersionProbeWaitDelay = 500 * time.Millisecond
)

// SyncHelperResult describes the outcome of synchronizing the bundled gemini-ax-helper
// into the stable user share directory (~/.local/share/gemini-desktop-acp/gemini-ax-helper).
type SyncHelperResult struct {
	Path    string
	Version int
	Copied  bool
	Updated bool
	Reused  bool
}

var (
	helperSyncMu      sync.Mutex
	helperWasUpgraded bool
	helperSyncOpMu    sync.Mutex
	helperSyncCache   = map[string]SyncHelperResult{}
)

// HelperUpgradedThisRun reports whether an existing stable gemini-ax-helper binary was
// replaced during this process run due to an internal version bump.
func HelperUpgradedThisRun() bool {
	helperSyncMu.Lock()
	defer helperSyncMu.Unlock()
	return helperWasUpgraded
}

func markHelperUpgraded(updated bool) {
	if !updated {
		return
	}
	helperSyncMu.Lock()
	helperWasUpgraded = true
	helperSyncMu.Unlock()
}

// EnsureStableHelper copies bundledPath into <shareDir>/gemini-ax-helper on first launch
// and records its internal integer version in <shareDir>/gemini-ax-helper.version.
// On subsequent app updates, if the bundled helper's internal version matches the installed
// stable copy, the stable copy is reused untouched so its ad-hoc cdhash and macOS TCC
// Accessibility grant remain valid.
// Concurrent callers are serialized and successful syncs are cached per process as long as
// the resolved target remains present on disk.
func EnsureStableHelper(bundledPath, shareDir string) SyncHelperResult {
	normBundled := ExpandHome(strings.TrimSpace(bundledPath))
	normShare := strings.TrimSpace(shareDir)
	if normShare == "" {
		normShare = ShareDir()
	}
	cacheKey := normBundled + "\x00" + normShare

	helperSyncOpMu.Lock()
	defer helperSyncOpMu.Unlock()

	if cached, ok := helperSyncCache[cacheKey]; ok && cached.Path != "" && isRegularFile(cached.Path) {
		return cached
	}
	res := ensureStableHelperWithProbe(normBundled, normShare, probeHelperInternalVersion)
	markHelperUpgraded(res.Updated)
	if res.Path != "" && isRegularFile(res.Path) {
		helperSyncCache[cacheKey] = res
	}
	return res
}

func ensureStableHelperWithProbe(bundledPath, shareDir string, probeFn func(string) (int, bool)) SyncHelperResult {
	bundledPath = ExpandHome(strings.TrimSpace(bundledPath))
	if strings.TrimSpace(shareDir) == "" {
		shareDir = ShareDir()
	}
	stablePath := filepath.Join(shareDir, axHelperBinName)
	verPath := filepath.Join(shareDir, axHelperVersionFile)

	if bundledPath == "" || !isRegularFile(bundledPath) {
		if isRegularFile(stablePath) {
			ver, _ := readHelperVersionFile(verPath)
			return SyncHelperResult{Path: stablePath, Version: ver, Reused: true}
		}
		return SyncHelperResult{}
	}

	if probeFn == nil {
		probeFn = probeHelperInternalVersion
	}
	bundledVer, bundledOK := probeFn(bundledPath)
	stableExists := isRegularFile(stablePath)

	if stableExists {
		installedVer, hasSidecar := readHelperVersionFile(verPath)
		if !hasSidecar {
			if probedVer, ok := probeFn(stablePath); ok && probedVer > 0 {
				installedVer = probedVer
				hasSidecar = true
				_ = writeHelperVersionFile(verPath, installedVer)
			}
		}
		if !bundledOK || bundledVer <= 0 {
			return SyncHelperResult{Path: stablePath, Version: installedVer, Reused: true}
		}
		if hasSidecar && installedVer == bundledVer {
			return SyncHelperResult{Path: stablePath, Version: installedVer, Reused: true}
		}
	}

	if err := copyFileAtomic(bundledPath, stablePath, 0o755); err != nil {
		if stableExists {
			return SyncHelperResult{Path: stablePath, Reused: true}
		}
		return SyncHelperResult{Path: bundledPath}
	}
	if bundledOK && bundledVer > 0 {
		_ = writeHelperVersionFile(verPath, bundledVer)
	}
	return SyncHelperResult{
		Path:    stablePath,
		Version: bundledVer,
		Copied:  true,
		Updated: stableExists,
	}
}

func probeHelperInternalVersion(binPath string) (int, bool) {
	return probeHelperInternalVersionWithTimeout(binPath, helperVersionProbeTimeout)
}

func probeHelperInternalVersionWithTimeout(binPath string, timeout time.Duration) (int, bool) {
	if timeout <= 0 {
		timeout = helperVersionProbeTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "version")
	cmd.Stdin = nil
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	cmd.WaitDelay = helperVersionProbeWaitDelay
	if err := cmd.Run(); err != nil {
		return 0, false
	}
	var parsed struct {
		OK      bool `json:"ok"`
		Version int  `json:"version"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &parsed); err != nil {
		return 0, false
	}
	if !parsed.OK || parsed.Version <= 0 {
		return 0, false
	}
	return parsed.Version, true
}

func readHelperVersionFile(path string) (int, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

func writeHelperVersionFile(path string, ver int) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ax-helper-ver-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.WriteString(strconv.Itoa(ver) + "\n"); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	_ = tmp.Chmod(0o644)
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".ax-helper-bin-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func isRegularFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
