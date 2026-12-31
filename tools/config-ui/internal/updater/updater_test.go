package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSemVerCompareAndDev(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.2.0", -1},
		{"v0.2.0", "0.2.0", 0},
		{"0.2.0", "0.1.9", 1},
		{"0.2.0-rc.1", "0.2.0", -1},
		{"0.2.0-rc.2", "0.2.0-rc.1", 1},
		{"1.0.0", "0.9.9", 1},
	}
	for _, tc := range cases {
		got, err := CompareSemVer(tc.a, tc.b)
		if err != nil {
			t.Fatalf("CompareSemVer(%q, %q) unexpected err: %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Fatalf("CompareSemVer(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if !IsDevVersion("dev") || !IsDevVersion("0.1.0-dev") || !IsDevVersion("invalid") {
		t.Fatalf("expected dev/invalid versions to be detected as dev")
	}
	if IsDevVersion("0.1.0") || IsDevVersion("0.2.0-rc.1") {
		t.Fatalf("expected release versions not to be detected as dev")
	}
}

func TestCheckUpToDateOnlyFetchesLatest(t *testing.T) {
	var latestHits, releaseHits, proxyHits, indexHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_meta/latest.json":
			latestHits.Add(1)
			_ = json.NewEncoder(w).Encode(LatestPointer{
				SchemaVersion:   1,
				Version:         "0.1.0",
				PublishedAt:     "2026-12-30T00:00:00Z",
				ReleaseMetaPath: "/_meta/releases/0.1.0.json",
			})
		case "/_meta/releases/0.1.0.json":
			releaseHits.Add(1)
			http.Error(w, "should not fetch release when up to date", http.StatusInternalServerError)
		case "/_meta/proxies.json":
			proxyHits.Add(1)
		case "/_meta/index.json":
			indexHits.Add(1)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	td := t.TempDir()
	mgr := NewManager("0.1.0", td, filepath.Join(td, "Downloads"), "/Applications/Gemini ACP.app")
	mgr.CaskroomDirs = []string{filepath.Join(td, "nonexistent-caskroom")}
	mgr.Client.BaseURL = srv.URL

	res, err := mgr.Check(context.Background(), false)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if res.HasUpdate {
		t.Fatalf("expected HasUpdate=false, got true")
	}
	if latestHits.Load() != 1 || releaseHits.Load() != 0 || proxyHits.Load() != 0 || indexHits.Load() != 0 {
		t.Fatalf("unexpected hit counts: latest=%d release=%d proxy=%d index=%d",
			latestHits.Load(), releaseHits.Load(), proxyHits.Load(), indexHits.Load())
	}

	// Second check within 24h must be throttled with zero network calls.
	res2, err := mgr.Check(context.Background(), false)
	if err != nil {
		t.Fatalf("second Check failed: %v", err)
	}
	if !res2.FromCache || latestHits.Load() != 1 {
		t.Fatalf("expected cached hit with 0 extra network calls, got FromCache=%v latestHits=%d", res2.FromCache, latestHits.Load())
	}
}

func TestDownloadProxyFallbackAndSHA256Verification(t *testing.T) {
	dmgPayload := []byte("authentic-gemini-acp-dmg-binary-payload")
	sum := sha256.Sum256(dmgPayload)
	validSHA := hex.EncodeToString(sum[:])

	var proxy1Hits, proxy2Hits, directHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_meta/latest.json":
			_ = json.NewEncoder(w).Encode(LatestPointer{
				SchemaVersion:   1,
				Version:         "0.2.0",
				PublishedAt:     "2026-12-30T10:00:00Z",
				ReleaseMetaPath: "/_meta/releases/0.2.0.json",
			})
		case r.URL.Path == "/_meta/releases/0.2.0.json":
			var rm ReleaseMeta
			rm.SchemaVersion = 1
			rm.Version = "0.2.0"
			rm.ReleaseURL = srv.URL + "/releases/tag/v0.2.0"
			rm.Changelog.Zh = []string{"新增后台检查"}
			rm.Changelog.En = []string{"Add background check"}
			rm.Assets.MacOSArm64Dmg = AssetInfo{
				Filename: "GeminiACP-0.2.0-macos-arm64.dmg",
				URL:      srv.URL + "/direct/GeminiACP-0.2.0-macos-arm64.dmg",
				SHA256:   validSHA,
				Size:     int64(len(dmgPayload)),
			}
			_ = json.NewEncoder(w).Encode(rm)
		case r.URL.Path == "/_meta/proxies.json":
			_ = json.NewEncoder(w).Encode([]ProxyEntry{
				{Name: "BrokenProxy", Prefix: srv.URL + "/proxy1/"},
				{Name: "TamperedProxy", Prefix: srv.URL + "/proxy2/"},
			})
		case strings.HasPrefix(r.URL.Path, "/proxy1/"):
			proxy1Hits.Add(1)
			http.Error(w, "upstream down", http.StatusBadGateway)
		case strings.HasPrefix(r.URL.Path, "/proxy2/"):
			proxy2Hits.Add(1)
			_, _ = w.Write([]byte("tampered-corrupt-bytes"))
		case r.URL.Path == "/direct/GeminiACP-0.2.0-macos-arm64.dmg":
			directHits.Add(1)
			_, _ = w.Write(dmgPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	td := t.TempDir()
	downloadsDir := filepath.Join(td, "Downloads")
	mgr := NewManager("0.1.0", td, downloadsDir, "/Applications/Gemini ACP.app")
	mgr.CaskroomDirs = []string{filepath.Join(td, "no-brew")}
	mgr.Client.BaseURL = srv.URL
	mgr.Client.AssetURLPrefix = srv.URL + "/direct/"
	mgr.Client.AllowHTTPForDev = true

	res, err := mgr.Check(context.Background(), true)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !res.HasUpdate || res.LatestVersion != "0.2.0" {
		t.Fatalf("expected HasUpdate=true v0.2.0, got %+v", res)
	}

	dl, err := mgr.DownloadLatest(context.Background(), nil)
	if err != nil {
		t.Fatalf("DownloadLatest failed: %v", err)
	}
	if !dl.OK || dl.SourceName != "GitHub" {
		t.Fatalf("expected fallback to GitHub direct, got %+v", dl)
	}
	if proxy1Hits.Load() != 1 || proxy2Hits.Load() != 1 || directHits.Load() != 1 {
		t.Fatalf("expected 1 hit each on proxy1, proxy2, direct; got %d, %d, %d",
			proxy1Hits.Load(), proxy2Hits.Load(), directHits.Load())
	}
	if _, err := os.Stat(dl.Path + ".part"); !os.IsNotExist(err) {
		t.Fatalf("expected .part file cleaned up")
	}
	cached := mgr.CachedStatus()
	if !cached.DownloadedReady || cached.DownloadedDMGPath != dl.Path {
		t.Fatalf("expected CachedStatus to reflect DownloadedReady=true, got %+v", cached)
	}
}

func TestFailureBackoffAndBrewDetection(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	st := State{
		LastCheckAt:         now.Add(-5 * time.Hour).Format(time.RFC3339),
		ConsecutiveFailures: 1,
	}
	if !st.ShouldSkipAutoCheck(now) {
		t.Fatalf("expected skip within 6h backoff after 1 failure")
	}
	if st.ShouldSkipAutoCheck(now.Add(2 * time.Hour)) {
		t.Fatalf("expected retry after 7h (> 6h backoff)")
	}
	if FailureBackoff(2) != 12*time.Hour || FailureBackoff(3) != 24*time.Hour || FailureBackoff(10) != 24*time.Hour {
		t.Fatalf("unexpected backoff schedule: %v %v %v", FailureBackoff(2), FailureBackoff(3), FailureBackoff(10))
	}

	td := t.TempDir()
	caskDir := filepath.Join(td, "Caskroom", "gemini-acp")
	if err := os.MkdirAll(caskDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := DetectInstallSource("/Applications/Gemini ACP.app", []string{caskDir}); got != InstallSourceHomebrew {
		t.Fatalf("expected homebrew install source, got %q", got)
	}
	mgr := NewManager("0.1.0", td, filepath.Join(td, "Downloads"), "/Applications/Gemini ACP.app")
	mgr.CaskroomDirs = []string{caskDir}
	if _, err := mgr.DownloadLatest(context.Background(), nil); err == nil {
		t.Fatalf("expected DownloadLatest to reject homebrew installation")
	}
}

func TestCheckLatestMismatchIncludesRollback(t *testing.T) {
	var releaseHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_meta/latest.json":
			_ = json.NewEncoder(w).Encode(LatestPointer{
				SchemaVersion:   1,
				Version:         "0.1.0",
				PublishedAt:     "2026-12-31T00:00:00Z",
				ReleaseMetaPath: "/_meta/releases/0.1.0.json",
			})
		case "/_meta/releases/0.1.0.json":
			releaseHits.Add(1)
			var rm ReleaseMeta
			rm.SchemaVersion = 1
			rm.Version = "0.1.0"
			rm.ReleaseURL = srv.URL + "/releases/tag/v0.1.0"
			rm.Assets.MacOSArm64Dmg = AssetInfo{
				Filename: "GeminiACP-0.1.0-macos-arm64.dmg",
				URL:      srv.URL + "/direct/GeminiACP-0.1.0-macos-arm64.dmg",
				SHA256:   strings.Repeat("a", 64),
				Size:     1024,
			}
			_ = json.NewEncoder(w).Encode(rm)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Local test build 0.1.1-ucux.1 vs online latest 0.1.0 -> must report HasUpdate=true (rollback supported).
	td := t.TempDir()
	mgr := NewManager("0.1.1-ucux.1", td, filepath.Join(td, "Downloads"), "/Applications/Gemini ACP.app")
	mgr.CaskroomDirs = []string{filepath.Join(td, "no-brew")}
	mgr.Client.BaseURL = srv.URL
	mgr.Client.AssetURLPrefix = srv.URL + "/direct/"
	mgr.Client.AllowHTTPForDev = true

	res, err := mgr.Check(context.Background(), true)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !res.HasUpdate || res.LatestVersion != "0.1.0" {
		t.Fatalf("expected HasUpdate=true with LatestVersion=0.1.0 for rollback, got %+v", res)
	}
	if releaseHits.Load() != 1 {
		t.Fatalf("expected release metadata fetched for rollback target, got %d hits", releaseHits.Load())
	}

	// Local v0.1.0 vs online latest 0.1.0 -> equal after normalizing leading v -> HasUpdate=false.
	td2 := t.TempDir()
	mgrSame := NewManager("v0.1.0", td2, filepath.Join(td2, "Downloads"), "/Applications/Gemini ACP.app")
	mgrSame.CaskroomDirs = []string{filepath.Join(td2, "no-brew")}
	mgrSame.Client.BaseURL = srv.URL

	resSame, err := mgrSame.Check(context.Background(), true)
	if err != nil {
		t.Fatalf("Check(same) failed: %v", err)
	}
	if resSame.HasUpdate {
		t.Fatalf("expected HasUpdate=false when local v0.1.0 matches latest 0.1.0, got %+v", resSame)
	}
	if releaseHits.Load() != 1 {
		t.Fatalf("expected no extra release fetch when versions match, got %d hits", releaseHits.Load())
	}
}
