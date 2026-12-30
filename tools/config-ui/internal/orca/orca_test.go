package orca

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupTestOrcaDBWithRevisions(t *testing.T, initialPayload string, settingsRev, metaRev int64) (appSupport string, dbPath string) {
	t.Helper()
	appSupport = t.TempDir()
	profileID := "test-profile"
	idx := `{"activeProfileId":"` + profileID + `"}`
	if err := os.WriteFile(filepath.Join(appSupport, "orca-profile-index.json"), []byte(idx), 0o600); err != nil {
		t.Fatal(err)
	}
	profDir := filepath.Join(appSupport, "profiles", profileID)
	if err := os.MkdirAll(profDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath = filepath.Join(profDir, "profile-state.db")
	h := ComputeContentHash(initialPayload)
	sql := fmt.Sprintf(`CREATE TABLE profile_state_meta (
		key TEXT PRIMARY KEY NOT NULL,
		value TEXT NOT NULL
	);
	INSERT INTO profile_state_meta(key, value) VALUES('revision', '%d');
	CREATE TABLE profile_state_documents (
		domain TEXT PRIMARY KEY NOT NULL,
		payload TEXT NOT NULL,
		domain_version INTEGER NOT NULL,
		revision INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		content_hash TEXT NOT NULL
	);
	INSERT INTO profile_state_documents(domain, payload, domain_version, revision, updated_at, content_hash)
	VALUES('settings', %s, 1, %d, 1700000000000, %s);`,
		metaRev, sqlQuote(initialPayload), settingsRev, sqlQuote(h))
	cmd := exec.Command("/usr/bin/sqlite3", dbPath)
	cmd.Stdin = strings.NewReader(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("init test sqlite db: %v (%s)", err, string(out))
	}
	return appSupport, dbPath
}

func setupTestOrcaDB(t *testing.T, initialPayload string) (appSupport string, dbPath string) {
	t.Helper()
	return setupTestOrcaDBWithRevisions(t, initialPayload, 10, 10)
}

func TestOrcaApplyWhileRunningSucceedsWithNeedsRestart(t *testing.T) {
	wrapper := filepath.Join(t.TempDir(), "orca-slot-wrapper.sh")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho 0.99.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := fmt.Sprintf(`{"otherKey":"keep","agentCmdOverrides":{"gemini":%q},"agentDefaultEnv":{"gemini":{"GEMINI_DESKTOP_PREFERRED_TOOL":"@desktop-commander"}}}`, wrapper)
	appSupport, _ := setupTestOrcaDB(t, initial)
	mgr := &Manager{
		AppSupportDir: appSupport,
		WrapperPath:   wrapper,
		IsRunningFn:   func() bool { return true },
	}
	res := mgr.Apply("gemini", "@gemini-local-mcp")
	if !res.Applied || !res.NeedsRestart || res.Degraded {
		t.Fatalf("expected Applied=true NeedsRestart=true while Orca running, got %+v", res)
	}
	if res.CopyEnv != "" {
		t.Fatalf("expected empty CopyEnv (zero env vars by default), got %q", res.CopyEnv)
	}
	if !strings.Contains(res.Message, "重置") {
		t.Fatalf("expected honest Orca in-memory overwrite hint in message, got %q", res.Message)
	}
	st := mgr.ReadStatus("gemini", "@gemini-local-mcp")
	if !st.Configured || st.StaleEnv || st.CurrentPreferredTool != "" {
		t.Fatalf("expected Configured=true with zero GEMINI_DESKTOP_* env after Apply, got %+v", st)
	}
}

func TestOrcaApplyBackupHashRevisionAndVerify(t *testing.T) {
	initial := `{"otherKey":"keep","agentCmdOverrides":{"grok":"/old"},"agentDefaultEnv":{"grok":{"A":"1"}},"agentDefaultArgs":{"gemini":"--old"}}`
	appSupport, dbPath := setupTestOrcaDB(t, initial)
	wrapper := filepath.Join(t.TempDir(), "orca-slot-wrapper.sh")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho 0.99.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	fixedTime := time.Date(2026, 12, 24, 1, 2, 3, 0, time.UTC)
	mgr := &Manager{
		AppSupportDir: appSupport,
		WrapperPath:   wrapper,
		IsRunningFn:   func() bool { return false },
		NowFn:         func() time.Time { return fixedTime },
	}

	res := mgr.Apply("gemini", "@gemini-local-mcp")
	if !res.Applied || res.Degraded || res.RolledBack {
		t.Fatalf("Apply failed: %+v", res)
	}
	if _, err := os.Stat(res.BackupPath); err != nil {
		t.Fatalf("expected backup file at %s: %v", res.BackupPath, err)
	}

	row, err := mgr.readSettingsRow(dbPath)
	if err != nil {
		t.Fatalf("readSettingsRow: %v", err)
	}
	if row.Revision != 11 {
		t.Fatalf("expected revision 11, got %d", row.Revision)
	}
	metaRev, hasMeta, _, err := mgr.readRevisionState(dbPath)
	if err != nil || !hasMeta || metaRev != 11 {
		t.Fatalf("expected profile_state_meta.revision=11, got metaRev=%d hasMeta=%v err=%v", metaRev, hasMeta, err)
	}
	if row.ContentHash != ComputeContentHash(row.Payload) {
		t.Fatalf("content_hash mismatch: %s != %s", row.ContentHash, ComputeContentHash(row.Payload))
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(row.Payload), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["otherKey"] != "keep" {
		t.Fatalf("otherKey lost: %+v", doc)
	}

	st := mgr.ReadStatus("gemini", "@gemini-local-mcp")
	if !st.Configured || !st.WrapperOK || st.WrapperVer != "0.99.0" {
		t.Fatalf("unexpected status after apply: %+v", st)
	}
}

func TestOrcaRollbackOnCorruptWrite(t *testing.T) {
	initial := `{"agentCmdOverrides":{},"agentDefaultEnv":{}}`
	appSupport, dbPath := setupTestOrcaDB(t, initial)
	// Make DB read-only so sqlite3 UPDATE fails and triggers rollback.
	if err := os.Chmod(dbPath, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dbPath, 0o600) })

	mgr := &Manager{
		AppSupportDir: appSupport,
		WrapperPath:   "/tmp/orca-slot-wrapper.sh",
		IsRunningFn:   func() bool { return false },
	}
	res := mgr.Apply("gemini", "@gemini-local-mcp")
	if res.Applied || !res.RolledBack {
		t.Fatalf("expected RolledBack=true on write failure, got %+v", res)
	}
}

func TestOrcaApplySyncsMetaRevisionWhenEqual(t *testing.T) {
	// P0 incident regression: settings.revision == profile_state_meta.revision.
	appSupport, dbPath := setupTestOrcaDBWithRevisions(t, `{"agentCmdOverrides":{}}`, 126075, 126075)
	wrapper := filepath.Join(t.TempDir(), "gemini-desktop-acp")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho 0.99.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{
		AppSupportDir: appSupport,
		WrapperPath:   wrapper,
		IsRunningFn:   func() bool { return false },
	}
	for _, wantRev := range []int64{126076, 126077} {
		res := mgr.Apply("gemini", "")
		if !res.Applied || res.RolledBack {
			t.Fatalf("Apply failed for rev %d: %+v", wantRev, res)
		}
		row, err := mgr.readSettingsRow(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		metaRev, hasMeta, _, err := mgr.readRevisionState(dbPath)
		if err != nil || !hasMeta {
			t.Fatalf("readRevisionState failed: hasMeta=%v err=%v", hasMeta, err)
		}
		if row.Revision != wantRev || metaRev != wantRev {
			t.Fatalf("revision mismatch: want settings=%d meta=%d, got settings=%d meta=%d", wantRev, wantRev, row.Revision, metaRev)
		}
	}
}

func TestOrcaApplyUsesMaxMetaRevisionWhenSettingsBehind(t *testing.T) {
	// settings.revision < profile_state_meta.revision: newRev must be metaRev + 1 for both tables.
	appSupport, dbPath := setupTestOrcaDBWithRevisions(t, `{"agentCmdOverrides":{}}`, 120921, 126053)
	wrapper := filepath.Join(t.TempDir(), "gemini-desktop-acp")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho 0.99.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{
		AppSupportDir: appSupport,
		WrapperPath:   wrapper,
		IsRunningFn:   func() bool { return false },
	}
	res := mgr.Apply("gemini", "")
	if !res.Applied || res.RolledBack {
		t.Fatalf("Apply failed: %+v", res)
	}
	row, err := mgr.readSettingsRow(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	metaRev, hasMeta, _, err := mgr.readRevisionState(dbPath)
	if err != nil || !hasMeta {
		t.Fatalf("readRevisionState failed: hasMeta=%v err=%v", hasMeta, err)
	}
	if row.Revision != 126054 || metaRev != 126054 {
		t.Fatalf("expected both revisions to advance to 126054, got settings=%d meta=%d", row.Revision, metaRev)
	}
}

func TestOrcaApplyRefusesOnSchemaMismatch(t *testing.T) {
	appSupport, dbPath := setupTestOrcaDB(t, `{"agentCmdOverrides":{}}`)
	// Drop profile_state_meta to simulate an Orca schema change.
	cmd := exec.Command("/usr/bin/sqlite3", dbPath, `DROP TABLE profile_state_meta;`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("drop table: %v (%s)", err, string(out))
	}
	wrapper := filepath.Join(t.TempDir(), "gemini-desktop-acp")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho 0.99.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{
		AppSupportDir: appSupport,
		WrapperPath:   wrapper,
		IsRunningFn:   func() bool { return false },
	}
	res := mgr.Apply("gemini", "")
	if res.Applied || !res.Degraded {
		t.Fatalf("expected Applied=false Degraded=true on schema mismatch, got %+v", res)
	}
	row, err := mgr.readSettingsRow(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if row.Revision != 10 {
		t.Fatalf("expected DB untouched (rev 10), got %d", row.Revision)
	}
}

func TestOrcaApplyRefusesOnHashAlgorithmMismatch(t *testing.T) {
	appSupport, dbPath := setupTestOrcaDB(t, `{"agentCmdOverrides":{}}`)
	// Corrupt stored content_hash to simulate Orca changing its hash algorithm.
	cmd := exec.Command("/usr/bin/sqlite3", dbPath, `UPDATE profile_state_documents SET content_hash='different-algo-hash' WHERE domain='settings';`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("update hash: %v (%s)", err, string(out))
	}
	wrapper := filepath.Join(t.TempDir(), "gemini-desktop-acp")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho 0.99.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{
		AppSupportDir: appSupport,
		WrapperPath:   wrapper,
		IsRunningFn:   func() bool { return false },
	}
	res := mgr.Apply("gemini", "")
	if res.Applied || !res.Degraded {
		t.Fatalf("expected Applied=false Degraded=true on hash mismatch, got %+v", res)
	}
	row, err := mgr.readSettingsRow(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if row.Revision != 10 {
		t.Fatalf("expected DB untouched (rev 10), got %d", row.Revision)
	}
}

func TestOrcaReadStatusDetectsStalePreferredToolEnv(t *testing.T) {
	wrapper := filepath.Join(t.TempDir(), "orca-slot-wrapper.sh")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho 0.99.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Command matches current wrapper, but env still has legacy @desktop-commander.
	initial := fmt.Sprintf(`{"agentCmdOverrides":{"gemini":%q},"agentDefaultEnv":{"gemini":{"GEMINI_DESKTOP_PREFERRED_TOOL":"@desktop-commander"}}}`, wrapper)
	appSupport, _ := setupTestOrcaDB(t, initial)

	mgr := &Manager{
		AppSupportDir: appSupport,
		WrapperPath:   wrapper,
		IsRunningFn:   func() bool { return false },
	}
	st := mgr.ReadStatus("gemini", "@gemini-local-mcp")
	if st.Configured {
		t.Fatalf("stale env @desktop-commander must NOT report Configured=true: %+v", st)
	}
	if !st.StaleEnv || st.CurrentPreferredTool != "@desktop-commander" {
		t.Fatalf("expected StaleEnv=true when leftover GEMINI_DESKTOP_PREFERRED_TOOL exists, got %+v", st)
	}
	if !strings.Contains(st.StaleReason, "@desktop-commander") || !strings.Contains(st.StaleReason, "重置") {
		t.Fatalf("expected clear StaleReason, got %q", st.StaleReason)
	}

	// After Apply updates env to @gemini-local-mcp, ReadStatus reports Configured=true.
	if res := mgr.Apply("gemini", "@gemini-local-mcp"); !res.Applied {
		t.Fatalf("Apply failed: %+v", res)
	}
	stAfter := mgr.ReadStatus("gemini", "@gemini-local-mcp")
	if !stAfter.Configured || stAfter.StaleEnv || stAfter.StalePath {
		t.Fatalf("expected Configured=true after Apply, got %+v", stAfter)
	}
}

func TestOrcaApplyWithRestartQuitsWritesAndRelaunches(t *testing.T) {
	wrapper := filepath.Join(t.TempDir(), "orca-slot-wrapper.sh")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho 0.99.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := fmt.Sprintf(`{"otherKey":"keep","agentCmdOverrides":{"gemini":%q},"agentDefaultEnv":{"gemini":{"GEMINI_DESKTOP_PREFERRED_TOOL":"@desktop-commander"}}}`, wrapper)
	appSupport, _ := setupTestOrcaDB(t, initial)

	running := true
	var steps []string
	mgr := &Manager{
		AppSupportDir: appSupport,
		WrapperPath:   wrapper,
		IsRunningFn:   func() bool { return running },
		QuitFn: func() error {
			steps = append(steps, "quit")
			running = false
			return nil
		},
		RelaunchFn: func() error {
			steps = append(steps, "relaunch")
			running = true
			return nil
		},
	}

	res := mgr.ApplyWithRestart("gemini", "@gemini-local-mcp")
	if !res.Applied || res.NeedsRestart {
		t.Fatalf("expected Applied=true NeedsRestart=false after restart flow, got %+v", res)
	}
	if len(steps) != 2 || steps[0] != "quit" || steps[1] != "relaunch" {
		t.Fatalf("expected [quit relaunch], got %v", steps)
	}
	st := mgr.ReadStatus("gemini", "@gemini-local-mcp")
	if !st.Configured || st.StaleEnv || st.CurrentPreferredTool != "" {
		t.Fatalf("expected clean Configured=true after ApplyWithRestart, got %+v", st)
	}
}
