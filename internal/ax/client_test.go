package ax

import (
	"os"
	"path/filepath"
	"testing"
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
