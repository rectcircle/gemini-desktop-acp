package runner

import (
	"strings"
	"testing"
)

func TestParseFirstAppleLanguage(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "zh-Hans first",
			raw:  "(\n    \"zh-Hans-CN\",\n    \"en-US\"\n)\n",
			want: "zh-Hans-CN",
		},
		{
			name: "en-US first",
			raw:  "(\n    \"en-US\",\n    \"zh-Hans-CN\"\n)\n",
			want: "en-US",
		},
		{
			name: "unquoted single line",
			raw:  "(ja-JP, en-US)",
			want: "ja-JP",
		},
		{
			name: "empty",
			raw:  "(\n)\n",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseFirstAppleLanguage(tc.raw); got != tc.want {
				t.Fatalf("parseFirstAppleLanguage(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestIsChineseLocaleAndEnvDetection(t *testing.T) {
	if !isChineseLocale("zh-Hans-CN") || !isChineseLocale("zh_TW.UTF-8") || !isChineseLocale("ZH") || !isChineseLocale("chinese") {
		t.Fatalf("expected Chinese locales to return true")
	}
	if isChineseLocale("en-US") || isChineseLocale("ja-JP") || isChineseLocale("") {
		t.Fatalf("expected non-Chinese locales to return false")
	}

	env := map[string]string{"LC_ALL": "C", "LANG": "zh_CN.UTF-8"}
	loc, ok := detectLocaleFromEnv(func(k string) string { return env[k] })
	if !ok || loc != "zh_CN.UTF-8" {
		t.Fatalf("expected fallback from C to LANG=zh_CN.UTF-8, got ok=%v loc=%q", ok, loc)
	}
}

func TestBuildTaskPromptLanguageSelection(t *testing.T) {
	atts := []SavedAttachment{{Kind: "image", Path: "/hub/a.png"}}

	zhPrompt := buildTaskPrompt("/proj", "/hub", "t-1", "/hub/result.md", "/hub/prior.md", "hello", "@desktop-commander", atts, false, true)
	for _, want := range []string{"【工具分流要求】", "【重要：历史对话上下文说明】", "【附带的多模态媒体文件", "--- 当前用户请求 ---", "`DONE`", "@desktop-commander"} {
		if !strings.Contains(zhPrompt, want) {
			t.Fatalf("zh prompt missing %q:\n%s", want, zhPrompt)
		}
	}

	enPrompt := buildTaskPrompt("/proj", "/hub", "t-1", "/hub/result.md", "/hub/prior.md", "hello", "@desktop-commander", atts, false, false)
	for _, want := range []string{"[Tool Routing]", "[Important: Prior Conversation Context]", "[Attached Multimodal Media Files", "--- Current User Request ---", "`DONE`", "@desktop-commander"} {
		if !strings.Contains(enPrompt, want) {
			t.Fatalf("en prompt missing %q:\n%s", want, enPrompt)
		}
	}
	if strings.Contains(enPrompt, "【") {
		t.Fatalf("en prompt should not contain Chinese brackets:\n%s", enPrompt)
	}

	if !strings.Contains(buildMCPRetryPrompt("@dc", "/hub/result.md", false), "context compaction") {
		t.Fatalf("expected English MCP retry prompt")
	}
	if !strings.Contains(buildAskRecoveryPrompt("hist", "q", false), "Prior Conversation Reference") {
		t.Fatalf("expected English ask recovery prompt")
	}
	if !strings.Contains(buildModelFallbackPrompt("m1", "m2", "M2", "body", false), "[System Notice]") {
		t.Fatalf("expected English model fallback prompt")
	}
}
