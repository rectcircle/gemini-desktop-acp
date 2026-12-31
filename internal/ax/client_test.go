package ax

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEnsureStableBundledHelperReuseAndUpgrade(t *testing.T) {
	dir := t.TempDir()
	shareDir := filepath.Join(dir, "share")
	v1a := filepath.Join(dir, "v1a", "gemini-ax-helper")
	v1b := filepath.Join(dir, "v1b", "gemini-ax-helper")
	v2 := filepath.Join(dir, "v2", "gemini-ax-helper")

	for p, body := range map[string]string{
		v1a: "v1-initial",
		v1b: "v1-rebuilt",
		v2:  "v2-upgraded",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	probe := func(p string) (int, bool) {
		switch p {
		case v1a, v1b:
			return 1, true
		case v2:
			return 2, true
		default:
			return 0, false
		}
	}

	stablePath := filepath.Join(shareDir, "gemini-ax-helper")
	if got := ensureStableBundledHelper(v1a, shareDir, probe); got != stablePath {
		t.Fatalf("first sync path = %q, want %q", got, stablePath)
	}
	if b, err := os.ReadFile(stablePath); err != nil || string(b) != "v1-initial" {
		t.Fatalf("expected v1-initial, got %q err=%v", string(b), err)
	}

	// Same internal version -> must NOT overwrite.
	if got := ensureStableBundledHelper(v1b, shareDir, probe); got != stablePath {
		t.Fatalf("reuse sync path = %q, want %q", got, stablePath)
	}
	if b, err := os.ReadFile(stablePath); err != nil || string(b) != "v1-initial" {
		t.Fatalf("expected v1-initial preserved, got %q err=%v", string(b), err)
	}

	// Bumped internal version -> must overwrite.
	if got := ensureStableBundledHelper(v2, shareDir, probe); got != stablePath {
		t.Fatalf("upgrade sync path = %q, want %q", got, stablePath)
	}
	if b, err := os.ReadFile(stablePath); err != nil || string(b) != "v2-upgraded" {
		t.Fatalf("expected v2-upgraded, got %q err=%v", string(b), err)
	}
}

func TestEnsureStableBundledHelperOldHelperAndTimeoutGuard(t *testing.T) {
	dir := t.TempDir()
	shareDir := filepath.Join(dir, "share")
	if err := os.MkdirAll(shareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stablePath := filepath.Join(shareDir, "gemini-ax-helper")
	bundledPath := filepath.Join(dir, "bundle", "gemini-ax-helper")
	if err := os.MkdirAll(filepath.Dir(bundledPath), 0o755); err != nil {
		t.Fatal(err)
	}

	oldScript := "#!/bin/sh\necho '{\"ok\":false,\"code\":2,\"error\":\"unknown command: version\"}'\nexit 1\n"
	if err := os.WriteFile(stablePath, []byte(oldScript), 0o755); err != nil {
		t.Fatal(err)
	}
	newScript := "#!/bin/sh\nif [ \"$1\" = \"version\" ]; then echo '{\"ok\":true,\"version\":1,\"code\":0}'; exit 0; fi\nexit 0\n"
	if err := os.WriteFile(bundledPath, []byte(newScript), 0o755); err != nil {
		t.Fatal(err)
	}

	got := ensureStableBundledHelper(bundledPath, shareDir, probeHelperVersion)
	if got != stablePath {
		t.Fatalf("got %q, want %q", got, stablePath)
	}
	ver, ok := readVersionInt(filepath.Join(shareDir, "gemini-ax-helper.version"))
	if !ok || ver != 1 {
		t.Fatalf("expected version 1 after legacy upgrade, got ver=%d ok=%v", ver, ok)
	}

	hangBin := filepath.Join(dir, "hang-helper")
	if err := os.WriteFile(hangBin, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if v, ok := probeHelperVersionWithTimeout(hangBin, 150*time.Millisecond); ok || v != 0 {
		t.Fatalf("expected hanging helper probe to fail safely, got v=%d ok=%v", v, ok)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("hanging helper probe took too long: %v", time.Since(start))
	}
}

func TestEnsureStableBundledHelperCachedConcurrency(t *testing.T) {
	dir := t.TempDir()
	shareDir := filepath.Join(dir, "share")
	bundledPath := filepath.Join(dir, "bundle", "gemini-ax-helper")
	if err := os.MkdirAll(filepath.Dir(bundledPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundledPath, []byte("v1-bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	var probeCalls atomic.Int32
	probe := func(string) (int, bool) {
		probeCalls.Add(1)
		return 1, true
	}

	stablePath := filepath.Join(shareDir, "gemini-ax-helper")
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := ensureStableBundledHelperCached(bundledPath, shareDir, probe); got != stablePath {
				t.Errorf("got %q, want %q", got, stablePath)
			}
		}()
	}
	wg.Wait()
	if calls := probeCalls.Load(); calls != 1 {
		t.Fatalf("expected cached sync to probe bundled helper once, got %d calls", calls)
	}
}
