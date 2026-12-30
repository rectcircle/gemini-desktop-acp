package updater

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	SuccessThrottleWindow = 24 * time.Hour
	InitialFailureBackoff = 6 * time.Hour
	MaxFailureBackoff     = 24 * time.Hour
)

type State struct {
	LastCheckAt         string   `json:"last_check_at,omitempty"`
	LastSuccessAt       string   `json:"last_success_at,omitempty"`
	ConsecutiveFailures int      `json:"consecutive_failures,omitempty"`
	LatestKnownVersion  string   `json:"latest_known_version,omitempty"`
	LatestReleaseURL    string   `json:"latest_release_url,omitempty"`
	LatestReleasePath   string   `json:"latest_release_path,omitempty"`
	LatestChangelogZh   []string `json:"latest_changelog_zh,omitempty"`
	LatestChangelogEn   []string `json:"latest_changelog_en,omitempty"`
	LatestDMGFilename   string   `json:"latest_dmg_filename,omitempty"`
	LatestDMGURL        string   `json:"latest_dmg_url,omitempty"`
	LatestDMGSHA256     string   `json:"latest_dmg_sha256,omitempty"`
	LatestDMGSize       int64    `json:"latest_dmg_size,omitempty"`
	NotifiedVersion     string   `json:"notified_version,omitempty"`
	IgnoredVersion      string   `json:"ignored_version,omitempty"`
	DownloadedVersion   string   `json:"downloaded_version,omitempty"`
	DownloadedDMGPath   string   `json:"downloaded_dmg_path,omitempty"`
}

func LoadState(path string) State {
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}
	}
	return st
}

func SaveState(path string, st State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func parseTimestamp(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// FailureBackoff returns exponential backoff: 6h -> 12h -> 24h (capped at 24h).
func FailureBackoff(consecutiveFailures int) time.Duration {
	if consecutiveFailures <= 0 {
		return 0
	}
	d := InitialFailureBackoff
	for i := 1; i < consecutiveFailures; i++ {
		d *= 2
		if d >= MaxFailureBackoff {
			return MaxFailureBackoff
		}
	}
	return d
}

// ShouldSkipAutoCheck reports whether a non-forced check should exit immediately
// without hitting the network (either within 24h of last success, or within failure backoff).
func (st State) ShouldSkipAutoCheck(now time.Time) bool {
	if lastSuccess, ok := parseTimestamp(st.LastSuccessAt); ok {
		if now.Sub(lastSuccess) >= 0 && now.Sub(lastSuccess) < SuccessThrottleWindow {
			return true
		}
	}
	if st.ConsecutiveFailures > 0 {
		if lastCheck, ok := parseTimestamp(st.LastCheckAt); ok {
			backoff := FailureBackoff(st.ConsecutiveFailures)
			if now.Sub(lastCheck) >= 0 && now.Sub(lastCheck) < backoff {
				return true
			}
		}
	}
	return false
}
