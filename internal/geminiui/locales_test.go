package geminiui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rectcircle/gemini-desktop-acp/internal/ax"
)

func TestLoadUIMatcherEmbeddedAndExternalOverride(t *testing.T) {
	dir := t.TempDir()
	// Simulate a user dropping a Japanese locale pack without recompiling.
	jaJSON := `{
		"locale": "ja",
		"new_chat_labels": ["新しいチャット"],
		"copy_response_labels": ["回答をコピー"],
		"stop_responding_labels": ["回答を停止"],
		"allow_keywords": ["許可"],
		"allow_once_keywords": ["1回のみ許可"],
		"deny_keywords": ["許可しない"],
		"sidebar_busy_suffixes": ["、進行中"]
	}`
	if err := os.WriteFile(filepath.Join(dir, "ja.json"), []byte(jaJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	// Malformed JSON should be safely ignored without breaking built-in packs.
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := LoadUIMatcherWithOverrideDir(dir)

	// Embedded zh-Hans + en still work.
	if !m.IsCopyNode(ax.NodeInfo{Role: "AXButton", Desc: "复制回答"}) {
		t.Fatalf("expected embedded zh-Hans copy node match")
	}
	if !m.IsCopyNode(ax.NodeInfo{Role: "AXButton", Desc: "Copy response"}) {
		t.Fatalf("expected embedded en copy node match")
	}
	// External Japanese pack works immediately.
	if !m.IsCopyNode(ax.NodeInfo{Role: "AXButton", Desc: "回答をコピー"}) {
		t.Fatalf("expected external ja copy node match")
	}
	if !m.IsNewChatNode(ax.NodeInfo{Role: "AXButton", Desc: "新しいチャット"}) {
		t.Fatalf("expected external ja new chat match")
	}
	if !m.IsStopNode(ax.NodeInfo{Role: "AXButton", Desc: "回答を停止"}) {
		t.Fatalf("expected external ja stop node match")
	}
	if !m.IsSidebarRowBusy("テスト会話、進行中") {
		t.Fatalf("expected external ja busy suffix match")
	}
	// Deny overrides allow in external pack too.
	if m.IsAllowNode(ax.NodeInfo{Role: "AXButton", Enabled: true, Title: "許可しない"}) {
		t.Fatalf("expected ja deny button to be rejected by IsAllowNode")
	}
	best, ok := m.PickBestAllowButton([]ax.NodeInfo{
		{Role: "AXButton", Enabled: true, Title: "許可しない"},
		{Role: "AXButton", Enabled: true, Title: "常に許可"},
		{Role: "AXButton", Enabled: true, Title: "1回のみ許可"},
	})
	if !ok || best.Title != "1回のみ許可" {
		t.Fatalf("expected ja allow-once button to win, got ok=%v title=%q", ok, best.Title)
	}
}
