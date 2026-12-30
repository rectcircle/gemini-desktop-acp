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
	"testing"
)

func TestLaunchAgentRegisterUnregisterAndSelfHeal(t *testing.T) {
	td := t.TempDir()
	downloads := filepath.Join(td, "Downloads")
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	partFile := filepath.Join(downloads, "GeminiACP-0.2.0-macos-arm64.dmg.part")
	if err := os.WriteFile(partFile, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	var calls []string
	la := &LaunchAgentManager{
		HomeDir: td,
		UID:     "501",
		GOOS:    "darwin",
		RunCmd: func(name string, args ...string) error {
			calls = append(calls, name+" "+strings.Join(args, " "))
			return nil
		},
	}

	execPath := "/Applications/Gemini ACP.app/Contents/MacOS/GeminiACP"
	if err := la.Register(execPath); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if !la.IsRegistered() {
		t.Fatalf("expected IsRegistered=true")
	}
	if la.NeedsRepair(execPath) {
		t.Fatalf("expected NeedsRepair=false for matching path")
	}
	if !la.NeedsRepair("/Users/test/Applications/Gemini ACP.app/Contents/MacOS/GeminiACP") {
		t.Fatalf("expected NeedsRepair=true after app move")
	}
	raw, err := os.ReadFile(la.PlistPath())
	if err != nil {
		t.Fatal(err)
	}
	plist := string(raw)
	for _, mustContain := range []string{
		LaunchAgentLabel,
		"<integer>21600</integer>",
		"<string>Background</string>",
		"<key>LowPriorityIO</key>",
		"<string>--update-check</string>",
		"updater.log",
	} {
		if !strings.Contains(plist, mustContain) {
			t.Fatalf("plist missing %q", mustContain)
		}
	}
	if strings.Contains(plist, "<string>/dev/null</string>") {
		t.Fatalf("plist must redirect stdout/stderr to updater.log instead of /dev/null")
	}

	if err := la.Unregister(downloads); err != nil {
		t.Fatalf("Unregister failed: %v", err)
	}
	if la.IsRegistered() {
		t.Fatalf("expected plist removed after Unregister")
	}
	if _, err := os.Stat(partFile); !os.IsNotExist(err) {
		t.Fatalf("expected .part file cleaned up on Unregister")
	}
	if len(calls) < 3 {
		t.Fatalf("expected bootout+bootstrap+bootout calls, got %v", calls)
	}
}

func TestBackgroundCheckSelfCleansWhenTrashed(t *testing.T) {
	td := t.TempDir()
	la := &LaunchAgentManager{
		HomeDir: td,
		UID:     "501",
		GOOS:    "darwin",
		RunCmd:  func(string, ...string) error { return nil },
	}
	_ = la.Register("/Users/test/.Trash/Gemini ACP.app/Contents/MacOS/GeminiACP")
	mgr := NewManager("0.1.0", td, filepath.Join(td, "Downloads"), "")

	outcome := RunBackgroundCheck(context.Background(), mgr, la, "/Users/test/.Trash/Gemini ACP.app/Contents/MacOS/GeminiACP", nil)
	if outcome != OutcomeSelfCleaned {
		t.Fatalf("expected OutcomeSelfCleaned, got %q", outcome)
	}
	if la.IsRegistered() {
		t.Fatalf("expected plist removed on trash self-cleanup")
	}
}

func TestBackgroundCheckBrewAndDMGDeduplication(t *testing.T) {
	dmgBytes := []byte("real-dmg-bytes-for-bg")
	sum := sha256.Sum256(dmgBytes)
	validSHA := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_meta/latest.json":
			_ = json.NewEncoder(w).Encode(LatestPointer{
				SchemaVersion:   1,
				Version:         "0.2.0",
				PublishedAt:     "2026-12-30T10:00:00Z",
				ReleaseMetaPath: "/_meta/releases/0.2.0.json",
			})
		case "/_meta/releases/0.2.0.json":
			var rm ReleaseMeta
			rm.SchemaVersion = 1
			rm.Version = "0.2.0"
			rm.ReleaseURL = srv.URL + "/releases/tag/v0.2.0"
			rm.Assets.MacOSArm64Dmg = AssetInfo{
				Filename: "GeminiACP-0.2.0-macos-arm64.dmg",
				URL:      srv.URL + "/dl/GeminiACP-0.2.0-macos-arm64.dmg",
				SHA256:   validSHA,
				Size:     int64(len(dmgBytes)),
			}
			_ = json.NewEncoder(w).Encode(rm)
		case "/_meta/proxies.json":
			_ = json.NewEncoder(w).Encode([]ProxyEntry{})
		case "/dl/GeminiACP-0.2.0-macos-arm64.dmg":
			_, _ = w.Write(dmgBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	td := t.TempDir()
	fakeExec := filepath.Join(td, "GeminiACP")
	if err := os.WriteFile(fakeExec, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	la := &LaunchAgentManager{HomeDir: td, UID: "501", GOOS: "darwin", RunCmd: func(string, ...string) error { return nil }}

	// 1. DMG path: downloads, verifies, notifies once, then deduplicates.
	mgr := NewManager("0.1.0", filepath.Join(td, "dmg-share"), filepath.Join(td, "dmg-dl"), "/Applications/Gemini ACP.app")
	mgr.CaskroomDirs = []string{filepath.Join(td, "no-brew")}
	mgr.Client.BaseURL = srv.URL
	mgr.Client.AssetURLPrefix = srv.URL + "/dl/"
	mgr.Client.AllowHTTPForDev = true

	notified := 0
	notifyFn := func(title, body string) error {
		notified++
		return nil
	}
	out := RunBackgroundCheck(context.Background(), mgr, la, fakeExec, notifyFn)
	if out != OutcomeNotifiedDMG || notified != 1 {
		t.Fatalf("expected OutcomeNotifiedDMG with 1 notification, got %q notified=%d", out, notified)
	}
	// Second run must deduplicate notification.
	out2 := RunBackgroundCheck(context.Background(), mgr, la, fakeExec, notifyFn)
	if out2 != OutcomeAlreadyNotified || notified != 1 {
		t.Fatalf("expected OutcomeAlreadyNotified with still 1 notification, got %q notified=%d", out2, notified)
	}

	// 2. Brew path: notifies without downloading DMG.
	caskDir := filepath.Join(td, "Caskroom", "gemini-acp")
	if err := os.MkdirAll(caskDir, 0o755); err != nil {
		t.Fatal(err)
	}
	brewDL := filepath.Join(td, "brew-dl")
	brewMgr := NewManager("0.1.0", filepath.Join(td, "brew-share"), brewDL, "/Applications/Gemini ACP.app")
	brewMgr.CaskroomDirs = []string{caskDir}
	brewMgr.Client.BaseURL = srv.URL
	brewMgr.Client.AssetURLPrefix = srv.URL + "/dl/"
	brewMgr.Client.AllowHTTPForDev = true

	brewNotified := 0
	outBrew := RunBackgroundCheck(context.Background(), brewMgr, la, fakeExec, func(title, body string) error {
		brewNotified++
		return nil
	})
	if outBrew != OutcomeNotifiedBrew || brewNotified != 1 {
		t.Fatalf("expected OutcomeNotifiedBrew, got %q notified=%d", outBrew, brewNotified)
	}
	if _, err := os.Stat(filepath.Join(brewDL, "GeminiACP-0.2.0-macos-arm64.dmg")); !os.IsNotExist(err) {
		t.Fatalf("brew install must not pre-download DMG")
	}

	// 3. Verify state file permission (0600) and diagnostic updater.log output.
	stInfo, err := os.Stat(mgr.StatePath)
	if err != nil {
		t.Fatalf("stat update-state.json: %v", err)
	}
	if perm := stInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("update-state.json perm = %o, want 0600", perm)
	}
	logBytes, err := os.ReadFile(mgr.LogPath)
	if err != nil {
		t.Fatalf("expected updater.log written: %v", err)
	}
	logText := string(logBytes)
	for _, want := range []string{"check ok", "download verified", "bg outcome=notified_dmg"} {
		if !strings.Contains(logText, want) {
			t.Fatalf("updater.log missing %q:\n%s", want, logText)
		}
	}
}
