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
	if directHits.Load() < 1 {
		t.Fatalf("expected direct GitHub hit >= 1, got proxy1=%d proxy2=%d direct=%d",
			proxy1Hits.Load(), proxy2Hits.Load(), directHits.Load())
	}
	assertNoPartFiles(t, downloadsDir)
	cached := mgr.CachedStatus()
	if !cached.DownloadedReady || cached.DownloadedDMGPath != dl.Path {
		t.Fatalf("expected CachedStatus to reflect DownloadedReady=true, got %+v", cached)
	}
}

func assertNoPartFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Fatalf("leftover .part temp file in %s: %s", dir, e.Name())
		}
	}
}

func TestDownloadAndVerifyConcurrentRaceSelectsFastestAndCancelsOthers(t *testing.T) {
	// 128 KiB payload split into chunks so the race window fires mid-download.
	payload := make([]byte, 128*1024)
	for i := range payload {
		payload[i] = byte(i%251 + 1)
	}
	sum := sha256.Sum256(payload)
	validSHA := hex.EncodeToString(sum[:])

	var slowCancelled, directCancelled atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		switch {
		case strings.HasPrefix(r.URL.Path, "/slow/"):
			w.WriteHeader(http.StatusOK)
			// Drip a tiny chunk, then stall until cancelled by the race coordinator.
			_, _ = w.Write(payload[:1024])
			if flusher != nil {
				flusher.Flush()
			}
			<-r.Context().Done()
			slowCancelled.Store(true)
		case strings.HasPrefix(r.URL.Path, "/fast/"):
			w.WriteHeader(http.StatusOK)
			// Send half quickly (so FastProxy clearly leads at race window), then finish after window.
			_, _ = w.Write(payload[:len(payload)/2])
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-time.After(180 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write(payload[len(payload)/2:])
		case r.URL.Path == "/direct/test.dmg":
			w.WriteHeader(http.StatusOK)
			// Stall without sending bytes until cancelled.
			<-r.Context().Done()
			directCancelled.Store(true)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	td := t.TempDir()
	client := NewClient("0.1.0")
	client.AssetURLPrefix = srv.URL + "/direct/"
	client.AllowHTTPForDev = true
	client.RaceWindow = 80 * time.Millisecond

	asset := AssetInfo{
		Filename: "test.dmg",
		URL:      srv.URL + "/direct/test.dmg",
		SHA256:   validSHA,
		Size:     int64(len(payload)),
	}
	proxies := []ProxyEntry{
		{Name: "SlowProxy", Prefix: srv.URL + "/slow/"},
		{Name: "FastProxy", Prefix: srv.URL + "/fast/"},
	}

	path, source, err := client.DownloadAndVerify(context.Background(), asset, proxies, td, nil)
	if err != nil {
		t.Fatalf("DownloadAndVerify failed: %v", err)
	}
	if source != "FastProxy" {
		t.Fatalf("expected FastProxy to win race, got %q", source)
	}
	if ok, _ := VerifyFileSHA256(path, validSHA); !ok {
		t.Fatalf("final file failed SHA-256 verification")
	}
	// Give server handlers a brief moment to observe context cancellation.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && (!slowCancelled.Load() || !directCancelled.Load()) {
		time.Sleep(10 * time.Millisecond)
	}
	if !slowCancelled.Load() || !directCancelled.Load() {
		t.Fatalf("expected slower streams to be cancelled: slowCancelled=%v directCancelled=%v",
			slowCancelled.Load(), directCancelled.Load())
	}
	assertNoPartFiles(t, td)
}

func TestDownloadAndVerifyCancelCleansUpAllPartFiles(t *testing.T) {
	payload := make([]byte, 64*1024)
	sum := sha256.Sum256(payload)
	validSHA := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:4096])
		if flusher != nil {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	td := t.TempDir()
	client := NewClient("0.1.0")
	client.AssetURLPrefix = srv.URL + "/direct/"
	client.AllowHTTPForDev = true
	client.RaceWindow = 2 * time.Second

	asset := AssetInfo{
		Filename: "cancel.dmg",
		URL:      srv.URL + "/direct/cancel.dmg",
		SHA256:   validSHA,
		Size:     int64(len(payload)),
	}
	proxies := []ProxyEntry{
		{Name: "ProxyA", Prefix: srv.URL + "/a/"},
		{Name: "ProxyB", Prefix: srv.URL + "/b/"},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var cancelled atomic.Bool
	_, _, err := client.DownloadAndVerify(ctx, asset, proxies, td, func(p DownloadProgress) {
		if p.DownloadedBytes > 0 && cancelled.CompareAndSwap(false, true) {
			cancel()
		}
	})
	if err == nil {
		t.Fatalf("expected cancellation error, got nil")
	}
	if _, statErr := os.Stat(filepath.Join(td, "cancel.dmg")); !os.IsNotExist(statErr) {
		t.Fatalf("expected final dmg not to exist after cancel")
	}
	assertNoPartFiles(t, td)
}

func TestDownloadAndVerifyRaceWinnerSHA256MismatchFallsBack(t *testing.T) {
	validPayload := make([]byte, 64*1024)
	for i := range validPayload {
		validPayload[i] = byte(i%199 + 1)
	}
	corruptPayload := make([]byte, 64*1024)
	for i := range corruptPayload {
		corruptPayload[i] = 0xAA
	}
	sum := sha256.Sum256(validPayload)
	validSHA := hex.EncodeToString(sum[:])

	var corruptHits, directHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		switch {
		case strings.HasPrefix(r.URL.Path, "/corrupt/"):
			corruptHits.Add(1)
			w.WriteHeader(http.StatusOK)
			// Fast enough to lead during race window, then finishes with corrupt bytes.
			_, _ = w.Write(corruptPayload[:len(corruptPayload)/2])
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-time.After(140 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write(corruptPayload[len(corruptPayload)/2:])
		case r.URL.Path == "/direct/fallback.dmg":
			hit := directHits.Add(1)
			w.WriteHeader(http.StatusOK)
			if hit == 1 {
				// Slower than corrupt proxy in round 1 so corrupt proxy wins the race window.
				_, _ = w.Write(validPayload[:1024])
				if flusher != nil {
					flusher.Flush()
				}
				<-r.Context().Done()
				return
			}
			// Round 2 fallback: deliver valid payload cleanly.
			_, _ = w.Write(validPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	td := t.TempDir()
	client := NewClient("0.1.0")
	client.AssetURLPrefix = srv.URL + "/direct/"
	client.AllowHTTPForDev = true
	client.RaceWindow = 70 * time.Millisecond

	asset := AssetInfo{
		Filename: "fallback.dmg",
		URL:      srv.URL + "/direct/fallback.dmg",
		SHA256:   validSHA,
		Size:     int64(len(validPayload)),
	}
	proxies := []ProxyEntry{
		{Name: "CorruptFastProxy", Prefix: srv.URL + "/corrupt/"},
	}

	path, source, err := client.DownloadAndVerify(context.Background(), asset, proxies, td, nil)
	if err != nil {
		t.Fatalf("expected fallback to succeed, got err: %v", err)
	}
	if source != "GitHub" {
		t.Fatalf("expected fallback source GitHub, got %q", source)
	}
	if corruptHits.Load() != 1 || directHits.Load() < 2 {
		t.Fatalf("expected corrupt proxy hit once and direct retried in fallback; got corrupt=%d direct=%d",
			corruptHits.Load(), directHits.Load())
	}
	if ok, _ := VerifyFileSHA256(path, validSHA); !ok {
		t.Fatalf("fallback file failed SHA-256 verification")
	}
	assertNoPartFiles(t, td)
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

func TestMetaBuildFieldIsAdditiveAndNotAVersionGate(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_meta/latest.json":
			_, _ = w.Write([]byte(`{"schemaVersion":1,"version":"0.2.0","build":"99","publishedAt":"2027-01-01T00:00:00Z","releaseMetaPath":"/_meta/releases/0.2.0.json"}`))
		case "/_meta/releases/0.2.0.json":
			var rm ReleaseMeta
			rm.SchemaVersion = 1
			rm.Version = "0.2.0"
			rm.Build = "99"
			rm.ReleaseURL = srv.URL + "/releases/tag/v0.2.0"
			rm.Assets.MacOSArm64Dmg = AssetInfo{
				Filename: "GeminiACP-0.2.0-macos-arm64.dmg",
				URL:      srv.URL + "/direct/GeminiACP-0.2.0-macos-arm64.dmg",
				SHA256:   strings.Repeat("b", 64),
				Size:     2048,
			}
			_ = json.NewEncoder(w).Encode(rm)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Same marketing version ("0.2.0") with a build number in metadata must NOT trigger an update.
	td := t.TempDir()
	mgrSame := NewManager("0.2.0", td, filepath.Join(td, "updates"), "/Applications/Gemini ACP.app")
	mgrSame.CaskroomDirs = []string{filepath.Join(td, "no-brew")}
	mgrSame.Client.BaseURL = srv.URL
	mgrSame.Client.AssetURLPrefix = srv.URL + "/direct/"
	mgrSame.Client.AllowHTTPForDev = true

	resSame, err := mgrSame.Check(context.Background(), true)
	if err != nil {
		t.Fatalf("Check(same marketing version with build field) failed: %v", err)
	}
	if resSame.HasUpdate {
		t.Fatalf("expected build field not to gate version comparison when marketing version matches, got %+v", resSame)
	}

	// 2. Older marketing version ("0.1.0") parses latest.json and releases/0.2.0.json including additive build field.
	td2 := t.TempDir()
	mgrOld := NewManager("0.1.0", td2, filepath.Join(td2, "updates"), "/Applications/Gemini ACP.app")
	mgrOld.CaskroomDirs = []string{filepath.Join(td2, "no-brew")}
	mgrOld.Client.BaseURL = srv.URL
	mgrOld.Client.AssetURLPrefix = srv.URL + "/direct/"
	mgrOld.Client.AllowHTTPForDev = true

	resOld, err := mgrOld.Check(context.Background(), true)
	if err != nil {
		t.Fatalf("Check(older marketing version with build field) failed: %v", err)
	}
	if !resOld.HasUpdate || resOld.LatestVersion != "0.2.0" {
		t.Fatalf("expected HasUpdate=true with LatestVersion=0.2.0, got %+v", resOld)
	}
	latestPtr, err := mgrOld.Client.FetchLatest(context.Background())
	if err != nil || latestPtr.Build != "99" {
		t.Fatalf("expected FetchLatest to parse additive build=99, got ptr=%+v err=%v", latestPtr, err)
	}
	relMeta, err := mgrOld.Client.FetchRelease(context.Background(), latestPtr.ReleaseMetaPath)
	if err != nil || relMeta.Build != "99" {
		t.Fatalf("expected FetchRelease to parse additive build=99, got meta=%+v err=%v", relMeta, err)
	}
}

func TestCachedStatusIgnoresLegacyDownloadsOutsideManagedDir(t *testing.T) {
	shareDir := t.TempDir()
	managedDir := filepath.Join(shareDir, "updates")
	legacyDownloads := t.TempDir()
	legacyDMG := filepath.Join(legacyDownloads, "GeminiACP-0.1.1-macos-arm64.dmg")
	if err := os.WriteFile(legacyDMG, []byte("dmg"), 0o600); err != nil {
		t.Fatal(err)
	}
	managedDMG := filepath.Join(managedDir, "GeminiACP-0.1.1-macos-arm64.dmg")
	if err := os.MkdirAll(managedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(managedDMG, []byte("dmg"), 0o600); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager("0.1.0", shareDir, managedDir, "/Applications/Gemini ACP.app")
	mgr.CaskroomDirs = []string{filepath.Join(shareDir, "no-brew")}

	// 1. Legacy ~/Downloads path must NOT be reused as DownloadedReady.
	if err := SaveState(mgr.StatePath, State{
		LatestKnownVersion: "0.1.1",
		DownloadedVersion:  "0.1.1",
		DownloadedDMGPath:  legacyDMG,
	}); err != nil {
		t.Fatal(err)
	}
	resLegacy := mgr.CachedStatus()
	if resLegacy.DownloadedReady || resLegacy.DownloadedDMGPath != "" {
		t.Fatalf("expected legacy external DMG path to be ignored, got ready=%v path=%q", resLegacy.DownloadedReady, resLegacy.DownloadedDMGPath)
	}

	// 2. Managed share/updates path IS reused normally.
	if err := SaveState(mgr.StatePath, State{
		LatestKnownVersion: "0.1.1",
		DownloadedVersion:  "0.1.1",
		DownloadedDMGPath:  managedDMG,
	}); err != nil {
		t.Fatal(err)
	}
	resManaged := mgr.CachedStatus()
	if !resManaged.DownloadedReady || resManaged.DownloadedDMGPath != managedDMG {
		t.Fatalf("expected managed DMG path to be ready, got ready=%v path=%q", resManaged.DownloadedReady, resManaged.DownloadedDMGPath)
	}
}
