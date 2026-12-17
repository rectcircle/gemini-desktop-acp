package pool

import (
	"testing"
	"time"
)

func TestPoolLeaseReleaseAndReclaim(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	if err := st.RegisterSlot("sidebar.conversation.aaa", "/tmp/proj-a"); err != nil {
		t.Fatalf("RegisterSlot a: %v", err)
	}
	if err := st.RegisterSlot("sidebar.conversation.bbb", "/tmp/proj-b"); err != nil {
		t.Fatalf("RegisterSlot b: %v", err)
	}

	// Lease prefers matching mountDir.
	slot, err := st.LeaseSlot("/tmp/proj-b", "sess-1")
	if err != nil || slot == nil {
		t.Fatalf("LeaseSlot proj-b: slot=%v err=%v", slot, err)
	}
	if slot.ConvID != "sidebar.conversation.bbb" || !slot.Busy || slot.SessionID != "sess-1" {
		t.Fatalf("unexpected leased slot: %+v", slot)
	}

	// Second lease falls back to remaining idle slot.
	slot2, err := st.LeaseSlot("/tmp/proj-b", "sess-2")
	if err != nil || slot2 == nil || slot2.ConvID != "sidebar.conversation.aaa" {
		t.Fatalf("LeaseSlot fallback: slot=%v err=%v", slot2, err)
	}

	// Third lease returns nil when all slots are busy.
	slot3, err := st.LeaseSlot("/tmp/proj-b", "sess-3")
	if err != nil || slot3 != nil {
		t.Fatalf("expected nil when all busy, got slot=%v err=%v", slot3, err)
	}

	// Release slot and lease again.
	if err := st.ReleaseSlot("sidebar.conversation.bbb"); err != nil {
		t.Fatalf("ReleaseSlot: %v", err)
	}
	slot4, err := st.LeaseSlot("/tmp/proj-b", "sess-4")
	if err != nil || slot4 == nil || slot4.ConvID != "sidebar.conversation.bbb" {
		t.Fatalf("expected re-leased bbb, got slot=%v err=%v", slot4, err)
	}
}

func TestSessionPersistence(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	rec := SessionRecord{
		SessionID: "gd-123",
		ConvID:    "sidebar.conversation.xyz",
		Cwd:       "/tmp/work",
		Model:     "gemini-4-neon",
		Mode:      "task",
		TurnCount: 2,
	}
	if err := st.SaveSession(rec); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	got, err := st.GetSession("gd-123")
	if err != nil || got == nil {
		t.Fatalf("GetSession: got=%v err=%v", got, err)
	}
	if got.ConvID != rec.ConvID || got.Model != rec.Model || got.TurnCount != 2 {
		t.Fatalf("mismatch: got=%+v want=%+v", got, rec)
	}
}

func TestModelsCacheTTL(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	if models, fresh, err := st.LoadModelsCache(time.Hour); err != nil || fresh || len(models) != 0 {
		t.Fatalf("expected empty cache initially, got models=%v fresh=%v err=%v", models, fresh, err)
	}

	want := []CachedModel{
		{ID: "gemini-4-neon", Name: "4 Neon · 更深入的分析", Description: "desc"},
		{ID: "gemini-4-hydrogen", Name: "4 Hydrogen · 日常帮助", Description: "desc"},
	}
	if err := st.SaveModelsCache(want); err != nil {
		t.Fatalf("SaveModelsCache: %v", err)
	}

	got, fresh, err := st.LoadModelsCache(time.Hour)
	if err != nil || !fresh || len(got) != 2 || got[0].ID != "gemini-4-neon" {
		t.Fatalf("expected fresh cache hit, got=%+v fresh=%v err=%v", got, fresh, err)
	}

	time.Sleep(5 * time.Millisecond)
	gotStale, fresh2, err := st.LoadModelsCache(time.Nanosecond)
	if err != nil || fresh2 || len(gotStale) != 2 {
		t.Fatalf("expected stale cache hit with fresh=false, got=%+v fresh=%v err=%v", gotStale, fresh2, err)
	}
}
