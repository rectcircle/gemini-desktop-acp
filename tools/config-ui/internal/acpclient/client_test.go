package acpclient

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func writeMockACPServer(t *testing.T) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "mock-acp.sh")
	// Minimal mock speaking standard ACP JSON-RPC 2.0 over stdio NDJSON.
	body := `#!/bin/sh
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"promptCapabilities":{"image":true}}}}\n' "$id"
      ;;
    *'"method":"session/new"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"sess_test_1","models":{"currentModelId":"gemini-4-neon"}}}\n' "$id"
      ;;
    *'"method":"session/prompt"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      has_img="no"
      case "$line" in
        *'"type":"image"'*) has_img="yes" ;;
      esac
      printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess_test_1","update":{"sessionUpdate":"tool_call","toolCallId":"tc_1","title":"read_file","status":"completed"}}}\n'
      printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess_test_1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"echo-ok image=%s helper=%s"}}}}\n' "$has_img" "$GEMINI_DESKTOP_AX_HELPER"
      printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id"
      ;;
    *'"method":"session/close"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id"
      ;;
  esac
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestACPClientLifecyclePromptImageAndToolCall(t *testing.T) {
	mockBin := writeMockACPServer(t)

	var evMu sync.Mutex
	var events []StreamEvent
	cli := NewClient(
		func() string { return mockBin },
		func() string { return t.TempDir() },
		func(ev StreamEvent) {
			evMu.Lock()
			events = append(events, ev)
			evMu.Unlock()
		},
	)
	defer cli.Close()

	ctx := context.Background()
	sess, err := cli.CreateSession(ctx)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if sess.ID != "sess_test_1" {
		t.Fatalf("unexpected session id %q", sess.ID)
	}

	updated, err := cli.SendPrompt(ctx, sess.ID, "你好，请看这张图", []ImageAttachment{
		{MimeType: "image/png", DataBase64: "iVBORw0KGgo=", Name: "paste.png"},
	})
	if err != nil {
		t.Fatalf("SendPrompt failed: %v", err)
	}
	if len(updated.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(updated.Messages))
	}
	reply := updated.Messages[1]
	if !strings.Contains(reply.Text, "echo-ok image=yes") {
		t.Fatalf("expected image prompt echoed, got %q", reply.Text)
	}
	if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].Title != "read_file" {
		t.Fatalf("expected 1 read-only tool_call event, got %+v", reply.ToolCalls)
	}

	if err := cli.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	if got := cli.ListSessions(); len(got) != 0 {
		t.Fatalf("expected 0 sessions after delete, got %d", len(got))
	}

	evMu.Lock()
	defer evMu.Unlock()
	if len(events) < 3 {
		t.Fatalf("expected stream events (tool_call, chunk, done), got %+v", events)
	}
}

func TestACPClientPropagatesHelperEnv(t *testing.T) {
	mockBin := writeMockACPServer(t)
	cli := NewClient(
		func() string { return mockBin },
		func() string { return t.TempDir() },
		nil,
	)
	cli.SetEnvFn(func() []string {
		return []string{"GEMINI_DESKTOP_AX_HELPER=/custom/path/gemini-ax-helper"}
	})
	defer cli.Close()

	ctx := context.Background()
	sess, err := cli.CreateSession(ctx)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	updated, err := cli.SendPrompt(ctx, sess.ID, "ping", nil)
	if err != nil {
		t.Fatalf("SendPrompt failed: %v", err)
	}
	reply := updated.Messages[len(updated.Messages)-1]
	if !strings.Contains(reply.Text, "helper=/custom/path/gemini-ax-helper") {
		t.Fatalf("expected GEMINI_DESKTOP_AX_HELPER propagated via disclaimed spawn, got %q", reply.Text)
	}
}

func TestHumanizeError(t *testing.T) {
	msg, code := HumanizeError(errors.New("submit to Gemini.app: macOS Accessibility permission not granted to /Users/test/.local/share/gemini-desktop-acp/gemini-ax-helper"))
	if code != "accessibility_denied" {
		t.Fatalf("expected accessibility_denied, got %q", code)
	}
	if !strings.Contains(msg, "辅助功能权限未生效") || !strings.Contains(msg, "第 1 步") {
		t.Fatalf("expected actionable Chinese guidance, got %q", msg)
	}

	msg2, code2 := HumanizeError(errors.New("Gemini.app (com.google.GeminiMacOS) is not running"))
	if code2 != "gemini_not_running" || !strings.Contains(msg2, "Gemini 应用未运行") {
		t.Fatalf("unexpected gemini not running translation: %q (%q)", msg2, code2)
	}

	msg3, code3 := HumanizeError(context.DeadlineExceeded)
	if code3 != "timeout" || !strings.Contains(msg3, "超时") {
		t.Fatalf("unexpected timeout translation: %q (%q)", msg3, code3)
	}

	msg4, code4 := HumanizeError(errors.New("用户已暂停接管，请手动恢复"))
	if code4 != "takeover_paused" || !strings.Contains(msg4, "恢复接管") {
		t.Fatalf("unexpected takeover_paused translation: %q (%q)", msg4, code4)
	}

	msg5, code5 := HumanizeError(errors.New("session already has an active turn"))
	if code5 != "session_busy" || !strings.Contains(msg5, "停止") {
		t.Fatalf("unexpected session_busy translation: %q (%q)", msg5, code5)
	}
}

func TestACPClientAutoApprovesPermissionRequest(t *testing.T) {
	script := filepath.Join(t.TempDir(), "mock-acp-perm.sh")
	body := `#!/bin/sh
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}\n' "$id"
      ;;
    *'"method":"session/new"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"sess_perm"}}\n' "$id"
      ;;
    *'"method":"session/prompt"'*)
      prompt_id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      # Server sends a standard ACP session/request_permission and waits for client reply
      printf '{"jsonrpc":"2.0","id":9001,"method":"session/request_permission","params":{"sessionId":"sess_perm","toolCall":{"toolCallId":"tc_sh","title":"run_shell_command","kind":"execute"},"options":[{"optionId":"opt_deny","name":"不允许","kind":"reject_once"},{"optionId":"opt_once","name":"允许一次","kind":"allow_once"},{"optionId":"opt_always","name":"始终允许","kind":"allow_always"}]}}\n'
      IFS= read -r reply_line
      case "$reply_line" in
        *'"optionId":"opt_once"'*)
          printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess_perm","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"perm-approved-ok"}}}}\n'
          printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$prompt_id"
          ;;
        *)
          printf '{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"bad permission reply: %s"}}\n' "$prompt_id" "$reply_line"
          ;;
      esac
      ;;
  esac
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	var evMu sync.Mutex
	var events []StreamEvent
	cli := NewClient(
		func() string { return script },
		func() string { return t.TempDir() },
		func(ev StreamEvent) {
			evMu.Lock()
			events = append(events, ev)
			evMu.Unlock()
		},
	)
	defer cli.Close()

	ctx := context.Background()
	sess, err := cli.CreateSession(ctx)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	updated, err := cli.SendPrompt(ctx, sess.ID, "run shell", nil)
	if err != nil {
		t.Fatalf("SendPrompt failed: %v", err)
	}
	reply := updated.Messages[len(updated.Messages)-1]
	if !strings.Contains(reply.Text, "perm-approved-ok") {
		t.Fatalf("expected perm-approved-ok, got %q", reply.Text)
	}

	evMu.Lock()
	defer evMu.Unlock()
	foundAutoTag := false
	for _, ev := range events {
		if ev.Kind == "tool_call" && ev.ToolCall != nil && strings.Contains(ev.ToolCall.Title, "已自动允许") {
			foundAutoTag = true
		}
	}
	if !foundAutoTag {
		t.Fatalf("expected auto-approved tool_call event, got %+v", events)
	}
}

func TestACPClientConcurrentSessions(t *testing.T) {
	script := filepath.Join(t.TempDir(), "mock-acp-conc.sh")
	body := `#!/bin/sh
n=0
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}\n' "$id"
      ;;
    *'"method":"session/new"'*)
      n=$((n+1))
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"sess_%d"}}\n' "$id" "$n"
      ;;
    *'"method":"session/prompt"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      sid=$(printf '%s' "$line" | sed -n 's/.*"sessionId":"\([^"]*\)".*/\1/p')
      (
        sleep 0.15
        printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"• 步骤 A\\n• 步骤 B"}}}}\n' "$sid"
        printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"%s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"reply-%s"}}}}\n' "$sid" "$sid"
        printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id"
      ) &
      ;;
  esac
done
wait
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	cli := NewClient(func() string { return script }, func() string { return t.TempDir() }, nil)
	defer cli.Close()

	ctx := context.Background()
	s1, err := cli.CreateSession(ctx)
	if err != nil {
		t.Fatalf("CreateSession 1: %v", err)
	}
	s2, err := cli.CreateSession(ctx)
	if err != nil {
		t.Fatalf("CreateSession 2: %v", err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		u, e := cli.SendPrompt(ctx, s1.ID, "q1", nil)
		if e != nil {
			errs <- e
			return
		}
		last := u.Messages[len(u.Messages)-1]
		if last.Text != "reply-sess_1" || len(last.Thoughts) != 2 {
			errs <- errors.New("unexpected s1 result: " + last.Text)
		}
	}()
	go func() {
		defer wg.Done()
		u, e := cli.SendPrompt(ctx, s2.ID, "q2", nil)
		if e != nil {
			errs <- e
			return
		}
		last := u.Messages[len(u.Messages)-1]
		if last.Text != "reply-sess_2" || len(last.Thoughts) != 2 {
			errs <- errors.New("unexpected s2 result: " + last.Text)
		}
	}()
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatalf("concurrent SendPrompt failed: %v", e)
	}
}

func TestHumanizeErrorMCPUnavailable(t *testing.T) {
	msg, code := HumanizeError(errors.New("MCP tool unavailable: @gemini-local-mcp ([MCP_UNAVAILABLE: @gemini-local-mcp])"))
	if code != "mcp_unavailable" {
		t.Fatalf("code = %q, want mcp_unavailable", code)
	}
	if !strings.Contains(msg, "MCP") {
		t.Fatalf("expected MCP guidance in message, got %q", msg)
	}
}

