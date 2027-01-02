package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rectcircle/gemini-desktop-acp/internal/pool"
	"github.com/rectcircle/gemini-desktop-acp/internal/runner"
	"github.com/rectcircle/gemini-desktop-acp/internal/takeover"
)

type fakeTurnRunner struct {
	lastReq runner.Request
	resp    *runner.Response
}

func (f *fakeTurnRunner) RunTurn(ctx context.Context, req runner.Request) (*runner.Response, error) {
	f.lastReq = req
	if req.OnStatus != nil {
		req.OnStatus("working...")
	}
	return f.resp, nil
}

func TestACPStdioLifecycle(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fr := &fakeTurnRunner{
		resp: &runner.Response{
			ConvID: "sidebar.conversation.abc",
			Text:   "Hello from Gemini Desktop!",
			Source: "result.md",
		},
	}

	var out bytes.Buffer
	srv := NewServer(fr, st, &out, "gemini-auto", runner.ModeTask)

	// 1. initialize
	initRes, err := srv.HandleRequest(context.Background(), "initialize", json.RawMessage(`{"protocolVersion":1}`))
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	ir := initRes.(InitializeResult)
	if ir.ProtocolVersion != 1 || !ir.AgentCapabilities.LoadSession || !ir.AgentCapabilities.PromptCapabilities.Image || !ir.AgentCapabilities.PromptCapabilities.Audio {
		t.Fatalf("unexpected initialize result: %+v", ir)
	}

	// 2. session/new
	newRes, err := srv.HandleRequest(context.Background(), "session/new", json.RawMessage(`{"cwd":"/tmp/demo"}`))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	ss := newRes.(SessionState)
	if ss.SessionID == "" {
		t.Fatalf("expected non-empty sessionId")
	}

	// 3. session/set_model
	if _, err := srv.HandleRequest(context.Background(), "session/set_model",
		json.RawMessage(`{"sessionId":"`+ss.SessionID+`","modelId":"gemini-4-neon"}`)); err != nil {
		t.Fatalf("session/set_model: %v", err)
	}

	// 4. session/prompt (including an embedded resource context block)
	promptPayload := `{"sessionId":"` + ss.SessionID + `","prompt":[{"type":"resource","resource":{"uri":"file:///tmp/demo/main.go","text":"package main"}},{"type":"text","text":"Explain ACP"}]}`
	pRes, err := srv.HandleRequest(context.Background(), "session/prompt", json.RawMessage(promptPayload))
	if err != nil {
		t.Fatalf("session/prompt: %v", err)
	}
	pr := pRes.(SessionPromptResult)
	if pr.StopReason != "end_turn" {
		t.Fatalf("expected end_turn, got %s", pr.StopReason)
	}
	if fr.lastReq.Model != "gemini-4-neon" || fr.lastReq.Cwd != "/tmp/demo" {
		t.Fatalf("unexpected runner request: %+v", fr.lastReq)
	}
	if !strings.Contains(fr.lastReq.Prompt, "package main") || !strings.Contains(fr.lastReq.Prompt, "Explain ACP") {
		t.Fatalf("expected embedded resource and text in prompt, got: %s", fr.lastReq.Prompt)
	}
	if !strings.Contains(out.String(), "Hello from Gemini Desktop!") {
		t.Fatalf("expected agent_message_chunk in stdout, got: %s", out.String())
	}

	// 5. Verify session persisted with convID for future session/load.
	saved, err := st.GetSession(ss.SessionID)
	if err != nil || saved == nil || saved.ConvID != "sidebar.conversation.abc" || saved.TurnCount != 1 {
		t.Fatalf("unexpected persisted session: %+v err=%v", saved, err)
	}
}

func TestDynamicResolveModels(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fr := &fakeTurnRunner{resp: &runner.Response{Text: "ok"}}
	var out bytes.Buffer
	srv := NewServer(fr, st, &out, "gemini-4-neon", runner.ModeTask)
	srv.ResolveModels = func(ctx context.Context) []ModelInfo {
		return []ModelInfo{
			{ModelID: "gemini-4-carbon", Name: "4 Carbon · 代码和复杂工作", Description: "dynamic"},
			{ModelID: "gemini-4-hydrogen", Name: "4 Hydrogen · 日常帮助", Description: "dynamic"},
		}
	}

	res, err := srv.HandleRequest(context.Background(), "session/new", json.RawMessage(`{"cwd":"/tmp/demo"}`))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	ss := res.(SessionState)
	if len(ss.Models.AvailableModels) != 2 || ss.Models.AvailableModels[0].ModelID != "gemini-4-carbon" {
		t.Fatalf("expected dynamic models, got: %+v", ss.Models.AvailableModels)
	}
	// Default model "gemini-4-neon" was not in dynamic list, so it should fall back to first dynamic model.
	if ss.Models.CurrentModelID != "gemini-4-carbon" {
		t.Fatalf("expected CurrentModelID to fall back to gemini-4-carbon, got %s", ss.Models.CurrentModelID)
	}
}

func TestSessionPromptRejectedWhileTakeoverPaused(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fr := &fakeTurnRunner{resp: &runner.Response{Text: "ok"}}
	var out bytes.Buffer
	srv := NewServer(fr, st, &out, "gemini-4-neon", runner.ModeTask)
	tk := takeover.NewController("", true, 5)
	srv.Takeover = tk

	res, err := srv.HandleRequest(context.Background(), "session/new", json.RawMessage(`{"cwd":"/tmp/demo"}`))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	ss := res.(SessionState)

	// Pause takeover manually: new session/prompt MUST be rejected with exact Owner message.
	tk.PauseManual("test pause")
	promptParams, _ := json.Marshal(SessionPromptParams{
		SessionID: ss.SessionID,
		Prompt:    []PromptBlock{{Type: "text", Text: "hello"}},
	})
	_, err = srv.HandleRequest(context.Background(), "session/prompt", promptParams)
	if err == nil {
		t.Fatalf("expected session/prompt to be rejected while paused")
	}
	if err.Error() != takeover.PausedRejectMessage {
		t.Fatalf("reject message = %q, want %q", err.Error(), takeover.PausedRejectMessage)
	}

	// Resume takeover: session/prompt succeeds and returns to IDLE afterwards.
	tk.Resume()
	if _, err := srv.HandleRequest(context.Background(), "session/prompt", promptParams); err != nil {
		t.Fatalf("session/prompt after resume failed: %v", err)
	}
	if got := tk.Snapshot().State; got != takeover.StateIdle {
		t.Fatalf("takeover state after turn end = %q, want idle", got)
	}
}

type thoughtEmittingRunner struct {
	resp     *runner.Response
	statuses []string
}

func (f *thoughtEmittingRunner) RunTurn(ctx context.Context, req runner.Request) (*runner.Response, error) {
	if req.OnStatus != nil {
		for _, st := range f.statuses {
			req.OnStatus(st)
		}
	}
	return f.resp, nil
}

func TestACPSessionPromptEmitsUniqueMessageIDPerThoughtChunk(t *testing.T) {
	st, err := pool.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fr := &thoughtEmittingRunner{
		resp: &runner.Response{ConvID: "c1", Text: "done", Source: "result.md"},
		statuses: []string{
			"Waiting for Gemini.app response (conv=c1)...",
			"• 正在深入思考",
			"• Gemini Local MCP：Run shell command",
		},
	}
	var out bytes.Buffer
	srv := NewServer(fr, st, &out, "gemini-4-neon", runner.ModeTask)

	newRes, err := srv.HandleRequest(context.Background(), "session/new", json.RawMessage(`{"cwd":"/tmp/demo"}`))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	ss := newRes.(SessionState)

	promptParams, _ := json.Marshal(SessionPromptParams{
		SessionID: ss.SessionID,
		Prompt:    []PromptBlock{{Type: "text", Text: "run tests"}},
	})
	if _, err := srv.HandleRequest(context.Background(), "session/prompt", promptParams); err != nil {
		t.Fatalf("session/prompt: %v", err)
	}

	seenIDs := map[string]struct{}{}
	var thoughtIDs []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var env struct {
			Method string `json:"method"`
			Params struct {
				Update struct {
					SessionUpdate string `json:"sessionUpdate"`
					MessageID     string `json:"messageId"`
					Content       struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"update"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			t.Fatalf("unmarshal update line: %v", err)
		}
		if env.Method != "session/update" {
			continue
		}
		if env.Params.Update.SessionUpdate == "tool_call" || env.Params.Update.SessionUpdate == "tool_call_update" {
			t.Fatalf("unexpected tool_call update after revert: %s", line)
		}
		if env.Params.Update.SessionUpdate == "agent_thought_chunk" {
			id := env.Params.Update.MessageID
			if id == "" {
				t.Fatalf("expected non-empty messageId on agent_thought_chunk, got: %s", line)
			}
			if _, dup := seenIDs[id]; dup {
				t.Fatalf("expected unique messageId per agent_thought_chunk, duplicate %q in:\n%s", id, out.String())
			}
			seenIDs[id] = struct{}{}
			thoughtIDs = append(thoughtIDs, id)
		}
	}
	if len(thoughtIDs) != len(fr.statuses) {
		t.Fatalf("expected %d agent_thought_chunk updates, got %d (%v)", len(fr.statuses), len(thoughtIDs), thoughtIDs)
	}
}

type fakeToolCallRunner struct {
	events []runner.ToolCallEvent
}

func (f *fakeToolCallRunner) RunTurn(_ context.Context, req runner.Request) (*runner.Response, error) {
	if req.OnToolCall != nil {
		for _, ev := range f.events {
			req.OnToolCall(ev)
		}
	}
	return &runner.Response{ConvID: "c-tool", Text: "ok"}, nil
}

func TestACPSessionPromptEmitsToolCallAndUpdate(t *testing.T) {
	fr := &fakeToolCallRunner{
		events: []runner.ToolCallEvent{
			{
				CallID:   "tc-turn-1-1",
				Tool:     "run_shell_command",
				Kind:     "execute",
				Title:    "Run: ls -al",
				RawInput: map[string]any{"command": "ls -al"},
				Status:   "in_progress",
			},
			{
				CallID:     "tc-turn-1-1",
				Tool:       "run_shell_command",
				Kind:       "execute",
				Title:      "Run: ls -al",
				Status:     "ok",
				DurationMS: 42,
				Summary:    "exit_code: 0",
			},
			{
				CallID:     "tc-turn-1-2",
				Tool:       "read_file",
				Kind:       "read",
				Title:      "Read missing.go",
				Status:     "error",
				DurationMS: 3,
				Error:      "no such file",
			},
		},
	}
	var out bytes.Buffer
	srv := NewServer(fr, nil, &out, "gemini-4-neon", runner.ModeTask)

	newRes, err := srv.HandleRequest(context.Background(), "session/new", json.RawMessage(`{"cwd":"/tmp"}`))
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	sessID := newRes.(SessionState).SessionID
	promptParams, _ := json.Marshal(map[string]any{
		"sessionId": sessID,
		"prompt":    []map[string]any{{"type": "text", "text": "check tools"}},
	})
	if _, err := srv.HandleRequest(context.Background(), "session/prompt", promptParams); err != nil {
		t.Fatalf("session/prompt: %v", err)
	}

	type toolContentBlock struct {
		Type    string `json:"type"`
		Content struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	type updateMsg struct {
		SessionUpdate string          `json:"sessionUpdate"`
		ToolCallID    string          `json:"toolCallId"`
		Title         string          `json:"title"`
		Kind          string          `json:"kind"`
		Status        string          `json:"status"`
		RawInput      map[string]any  `json:"rawInput"`
		Content       json.RawMessage `json:"content"`
	}
	var toolUpdates []updateMsg
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var env struct {
			Method string `json:"method"`
			Params struct {
				Update updateMsg `json:"update"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if env.Method == "session/update" && (env.Params.Update.SessionUpdate == "tool_call" || env.Params.Update.SessionUpdate == "tool_call_update") {
			toolUpdates = append(toolUpdates, env.Params.Update)
		}
	}
	if len(toolUpdates) != 3 {
		t.Fatalf("expected 3 tool updates, got %d: %+v", len(toolUpdates), toolUpdates)
	}
	if toolUpdates[0].SessionUpdate != "tool_call" || toolUpdates[0].ToolCallID != "tc-turn-1-1" || toolUpdates[0].Status != "in_progress" || toolUpdates[0].RawInput["command"] != "ls -al" {
		t.Fatalf("unexpected tool_call frame: %+v", toolUpdates[0])
	}
	var c1, c2 []toolContentBlock
	if err := json.Unmarshal(toolUpdates[1].Content, &c1); err != nil || len(c1) != 1 || c1[0].Content.Text != "exit_code: 0" {
		t.Fatalf("unexpected completed tool_call_update content: err=%v blocks=%+v", err, c1)
	}
	if toolUpdates[1].SessionUpdate != "tool_call_update" || toolUpdates[1].ToolCallID != "tc-turn-1-1" || toolUpdates[1].Status != "completed" {
		t.Fatalf("unexpected completed tool_call_update frame: %+v", toolUpdates[1])
	}
	if err := json.Unmarshal(toolUpdates[2].Content, &c2); err != nil || len(c2) != 1 || c2[0].Content.Text != "no such file" {
		t.Fatalf("unexpected failed tool_call_update content: err=%v blocks=%+v", err, c2)
	}
	if toolUpdates[2].SessionUpdate != "tool_call_update" || toolUpdates[2].ToolCallID != "tc-turn-1-2" || toolUpdates[2].Status != "failed" {
		t.Fatalf("unexpected failed tool_call_update frame: %+v", toolUpdates[2])
	}
}

