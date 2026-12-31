package cfgstore

import (
	"os"
	"path/filepath"
	"testing"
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
