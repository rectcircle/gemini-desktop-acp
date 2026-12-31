package cfgstore

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestEnsureStableHelperReuseAndUpgrade(t *testing.T) {
	dir := t.TempDir()
	shareDir := filepath.Join(dir, "share")
	bundledV1 := filepath.Join(dir, "bundle-v1", "gemini-ax-helper")
	bundledV1Rebuild := filepath.Join(dir, "bundle-v1-rebuild", "gemini-ax-helper")
	bundledV2 := filepath.Join(dir, "bundle-v2", "gemini-ax-helper")

	for p, content := range map[string]string{
		bundledV1:        "binary-v1-original",
		bundledV1Rebuild: "binary-v1-rebuilt-different-cdhash",
		bundledV2:        "binary-v2-upgraded",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	probe := func(p string) (int, bool) {
		switch p {
		case bundledV1, bundledV1Rebuild:
			return 1, true
		case bundledV2:
			return 2, true
		default:
			return 0, false
		}
	}

	// 1. First launch: copies bundled helper into shareDir and records version 1.
	res1 := ensureStableHelperWithProbe(bundledV1, shareDir, probe)
	stablePath := filepath.Join(shareDir, axHelperBinName)
	if res1.Path != stablePath || !res1.Copied || res1.Updated || res1.Reused || res1.Version != 1 {
		t.Fatalf("unexpected first-launch sync result: %+v", res1)
	}
	gotBytes, err := os.ReadFile(stablePath)
	if err != nil || string(gotBytes) != "binary-v1-original" {
		t.Fatalf("expected original v1 binary copied, got %q err=%v", string(gotBytes), err)
	}

	// 2. App update with rebuilt helper of SAME internal version 1 -> MUST reuse untouched.
	res2 := ensureStableHelperWithProbe(bundledV1Rebuild, shareDir, probe)
	if res2.Path != stablePath || res2.Copied || res2.Updated || !res2.Reused || res2.Version != 1 {
		t.Fatalf("expected same-version helper to be reused without copy, got %+v", res2)
	}
	gotBytes2, err := os.ReadFile(stablePath)
	if err != nil || string(gotBytes2) != "binary-v1-original" {
		t.Fatalf("stable helper must NOT be overwritten when internal version is unchanged; got %q", string(gotBytes2))
	}

	// 3. App update with bumped internal version 2 -> MUST overwrite and report Updated=true.
	res3 := ensureStableHelperWithProbe(bundledV2, shareDir, probe)
	if res3.Path != stablePath || !res3.Copied || !res3.Updated || res3.Reused || res3.Version != 2 {
		t.Fatalf("expected bumped-version helper to overwrite and set Updated=true, got %+v", res3)
	}
	gotBytes3, err := os.ReadFile(stablePath)
	if err != nil || string(gotBytes3) != "binary-v2-upgraded" {
		t.Fatalf("expected v2 binary after upgrade, got %q err=%v", string(gotBytes3), err)
	}
	ver, ok := readHelperVersionFile(filepath.Join(shareDir, axHelperVersionFile))
	if !ok || ver != 2 {
		t.Fatalf("expected recorded version 2, got ver=%d ok=%v", ver, ok)
	}
}

func TestEnsureStableHelperOldHelperWithoutVersionCommand(t *testing.T) {
	dir := t.TempDir()
	shareDir := filepath.Join(dir, "share")
	if err := os.MkdirAll(shareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stablePath := filepath.Join(shareDir, axHelperBinName)
	bundledPath := filepath.Join(dir, "bundle", axHelperBinName)
	if err := os.MkdirAll(filepath.Dir(bundledPath), 0o755); err != nil {
		t.Fatal(err)
	}

	// Simulate Dec 27 legacy helper that has no `version` subcommand and exits non-zero.
	oldScript := "#!/bin/sh\necho '{\"ok\":false,\"code\":2,\"error\":\"unknown command: version\"}'\nexit 1\n"
	if err := os.WriteFile(stablePath, []byte(oldScript), 0o755); err != nil {
		t.Fatal(err)
	}
	newScript := "#!/bin/sh\nif [ \"$1\" = \"version\" ]; then echo '{\"ok\":true,\"version\":1,\"code\":0}'; exit 0; fi\nexit 0\n"
	if err := os.WriteFile(bundledPath, []byte(newScript), 0o755); err != nil {
		t.Fatal(err)
	}

	res := EnsureStableHelper(bundledPath, shareDir)
	if res.Path != stablePath || !res.Copied || !res.Updated || res.Reused || res.Version != 1 {
		t.Fatalf("expected legacy helper upgrade, got %+v", res)
	}
	ver, ok := readHelperVersionFile(filepath.Join(shareDir, axHelperVersionFile))
	if !ok || ver != 1 {
		t.Fatalf("expected version sidecar 1, got ver=%d ok=%v", ver, ok)
	}
}

func TestProbeHelperInternalVersionBoundedTimeoutOnHang(t *testing.T) {
	dir := t.TempDir()
	hangBin := filepath.Join(dir, "hang-helper")
	if err := os.WriteFile(hangBin, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	ver, ok := probeHelperInternalVersionWithTimeout(hangBin, 150*time.Millisecond)
	elapsed := time.Since(start)
	if ok || ver != 0 {
		t.Fatalf("expected hanging helper probe to fail safely, got ver=%d ok=%v", ver, ok)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("hanging helper probe took too long: %v", elapsed)
	}
}

func TestEnsureStableHelperConcurrentCallsRaceSafe(t *testing.T) {
	dir := t.TempDir()
	shareDir := filepath.Join(dir, "share")
	bundledPath := filepath.Join(dir, "bundle", axHelperBinName)
	if err := os.MkdirAll(filepath.Dir(bundledPath), 0o755); err != nil {
		t.Fatal(err)
	}
	newScript := "#!/bin/sh\nif [ \"$1\" = \"version\" ]; then echo '{\"ok\":true,\"version\":1,\"code\":0}'; exit 0; fi\nexit 0\n"
	if err := os.WriteFile(bundledPath, []byte(newScript), 0o755); err != nil {
		t.Fatal(err)
	}

	stablePath := filepath.Join(shareDir, axHelperBinName)
	var wg sync.WaitGroup
	errs := make(chan string, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := EnsureStableHelper(bundledPath, shareDir)
			if res.Path != stablePath {
				errs <- "unexpected path: " + res.Path
			}
		}()
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatal(msg)
	}
}
