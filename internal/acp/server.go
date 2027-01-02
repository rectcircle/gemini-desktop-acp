package acp

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/rectcircle/gemini-desktop-acp/internal/pool"
	"github.com/rectcircle/gemini-desktop-acp/internal/runner"
	"github.com/rectcircle/gemini-desktop-acp/internal/takeover"
)

const Version = "0.1.0"

var AvailableModels = []ModelInfo{
	{ModelID: "gemini-4-helium", Name: "日常帮助 · 氦 (Helium)", Description: "Gemini 4 Helium via macOS Gemini.app"},
	{ModelID: "gemini-4-neon", Name: "更深入的分析 · Neon", Description: "Gemini 4 Neon via macOS Gemini.app"},
	{ModelID: "gemini-4-carbon", Name: "代码和复杂工作 · Carbon", Description: "Gemini 4 Carbon via macOS Gemini.app"},
}

// TurnRunner abstracts runner.Runner so ACP protocol tests can inject mocks.
type TurnRunner interface {
	RunTurn(ctx context.Context, req runner.Request) (*runner.Response, error)
}

type session struct {
	mu        sync.Mutex
	id        string
	convID    string
	cwd       string
	model     string
	mode      string
	turnCount int
	cancel    context.CancelFunc
	active    bool
}

// Server implements an ACP v1 stdio JSON-RPC server backed by Gemini.app.
type Server struct {
	runner       TurnRunner
	store        *pool.Store
	defaultModel string
	defaultMode  string

	// ResolveModels optionally discovers available models dynamically (e.g., from
	// local cache or live Gemini.app UI). Falls back to AvailableModels if nil or empty.
	ResolveModels func(ctx context.Context) []ModelInfo

	// Takeover coordinates the Section 10 takeover state machine (controlled / paused / resume).
	// When paused, new session/prompt requests are immediately rejected with "用户已暂停接管，请手动恢复".
	Takeover *takeover.Controller

	outMu      sync.Mutex
	out        io.Writer
	sessMu     sync.Mutex
	sessions   map[string]*session
	thoughtSeq atomic.Int64
}

// NewServer creates an ACP v1 Server.
func NewServer(r TurnRunner, store *pool.Store, out io.Writer, defaultModel, defaultMode string) *Server {
	if defaultModel == "" {
		defaultModel = "gemini-4-neon"
	}
	if defaultMode == "" {
		defaultMode = runner.ModeTask
	}
	return &Server{
		runner:       r,
		store:        store,
		defaultModel: defaultModel,
		defaultMode:  defaultMode,
		out:          out,
		sessions:     map[string]*session{},
	}
}

func newSessionID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "gd-" + hex.EncodeToString(b)
}

func (s *Server) send(msg RPCMessage) error {
	msg.JSONRPC = "2.0"
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	s.outMu.Lock()
	defer s.outMu.Unlock()
	_, err = s.out.Write(append(data, '\n'))
	return err
}

func (s *Server) sendUpdate(sessionID string, update map[string]any) {
	params, err := json.Marshal(map[string]any{
		"sessionId": sessionID,
		"update":    update,
	})
	if err != nil {
		return
	}
	_ = s.send(RPCMessage{
		Method: "session/update",
		Params: params,
	})
}

func (s *Server) availableModels(ctx context.Context) []ModelInfo {
	if s.ResolveModels != nil {
		if models := s.ResolveModels(ctx); len(models) > 0 {
			return models
		}
	}
	return AvailableModels
}

func pickValidModel(preferred string, models []ModelInfo) string {
	if len(models) == 0 {
		return preferred
	}
	for _, m := range models {
		if m.ModelID == preferred {
			return preferred
		}
	}
	return models[0].ModelID
}

func (s *Server) buildConfigOptions(models []ModelInfo, sess *session) []ConfigOption {
	modelOpts := make([]ConfigOptionValue, 0, len(models))
	for _, m := range models {
		modelOpts = append(modelOpts, ConfigOptionValue{
			Value:       m.ModelID,
			Name:        m.Name,
			Description: m.Description,
		})
	}
	return []ConfigOption{
		{
			ID:           "model",
			Name:         "Model",
			Category:     "model",
			Type:         "select",
			CurrentValue: sess.model,
			Options:      modelOpts,
		},
		{
			ID:           "mode",
			Name:         "Gemini.app Mode",
			Description:  "Task mode uses local folder + result.md handoff; Ask mode uses pure chat + copy-button.",
			Category:     "mode",
			Type:         "select",
			CurrentValue: sess.mode,
			Options: []ConfigOptionValue{
				{Value: runner.ModeTask, Name: "Task Mode", Description: "Background Task mode with local folder access and result.md handoff"},
				{Value: runner.ModeAsk, Name: "Ask Mode (Chat)", Description: "Background Ask mode with copy-button reply extraction"},
			},
		},
	}
}

func (s *Server) sessionState(models []ModelInfo, sess *session, includeID bool) SessionState {
	st := SessionState{
		Models: ModelsState{
			AvailableModels: models,
			CurrentModelID:  sess.model,
		},
		ConfigOptions: s.buildConfigOptions(models, sess),
	}
	if includeID {
		st.SessionID = sess.id
	}
	return st
}

func (s *Server) getSession(id string) (*session, error) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: fmt.Sprintf("unknown sessionId: %s", id)}
	}
	return sess, nil
}

func (s *Server) persistSession(sess *session) {
	if s.store == nil {
		return
	}
	_ = s.store.SaveSession(pool.SessionRecord{
		SessionID: sess.id,
		ConvID:    sess.convID,
		Cwd:       sess.cwd,
		Model:     sess.model,
		Mode:      sess.mode,
		TurnCount: sess.turnCount,
	})
}

func extractPrompt(blocks []PromptBlock) (string, []runner.Attachment) {
	var parts []string
	var attachments []runner.Attachment
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if t := strings.TrimSpace(b.Text); t != "" {
				parts = append(parts, t)
			}
		case "image", "audio":
			if b.Data != "" || b.URI != "" {
				attachments = append(attachments, runner.Attachment{
					Kind:     b.Type,
					MimeType: b.MimeType,
					Data:     b.Data,
					URI:      b.URI,
					Name:     b.Name,
				})
			}
		case "resource":
			if b.Resource != nil {
				txt := strings.TrimSpace(b.Resource.Text)
				if txt != "" {
					if b.Resource.URI != "" {
						parts = append(parts, fmt.Sprintf("[Embedded context: %s]\n%s", b.Resource.URI, txt))
					} else {
						parts = append(parts, txt)
					}
				} else if b.Resource.URI != "" {
					parts = append(parts, fmt.Sprintf("[Embedded resource: %s]", b.Resource.URI))
				}
			}
		case "resource_link":
			if b.URI != "" {
				parts = append(parts, fmt.Sprintf("[Attached resource: %s (%s)]", b.Name, b.URI))
			}
		}
	}
	text := strings.Join(parts, "\n\n")
	if text == "" && len(attachments) > 0 {
		text = "请查看附带的媒体附件并回复。"
	}
	return text, attachments
}

// HandleRequest dispatches one JSON-RPC request and returns a result or *RPCError.
func (s *Server) HandleRequest(ctx context.Context, method string, rawParams json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		return InitializeResult{
			ProtocolVersion: 1,
			AgentCapabilities: AgentCapabilities{
				LoadSession: true,
				PromptCapabilities: PromptCapabilities{
					Image:           true,
					Audio:           true,
					EmbeddedContext: true,
				},
				MCPCapabilities: MCPCapabilities{
					HTTP: false,
					SSE:  false,
				},
			},
			AgentInfo: AgentInfo{
				Name:    "gemini-desktop-acp",
				Title:   "Gemini Desktop (macOS)",
				Version: Version,
			},
			AuthMethods: []any{},
		}, nil

	case "session/new":
		var p SessionNewParams
		if len(rawParams) > 0 {
			_ = json.Unmarshal(rawParams, &p)
		}
		cwd := p.Cwd
		if cwd == "" {
			cwd, _ = os.Getwd()
		}
		models := s.availableModels(ctx)
		sess := &session{
			id:    newSessionID(),
			cwd:   cwd,
			model: pickValidModel(s.defaultModel, models),
			mode:  s.defaultMode,
		}
		s.sessMu.Lock()
		s.sessions[sess.id] = sess
		s.sessMu.Unlock()
		s.persistSession(sess)
		return s.sessionState(models, sess, true), nil

	case "session/load":
		var p SessionLoadParams
		if err := json.Unmarshal(rawParams, &p); err != nil || p.SessionID == "" {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "sessionId is required"}
		}
		cwd := p.Cwd
		model := s.defaultModel
		mode := s.defaultMode
		var convID string
		var turnCount int
		if s.store != nil {
			if saved, err := s.store.GetSession(p.SessionID); err == nil && saved != nil {
				if cwd == "" {
					cwd = saved.Cwd
				}
				if saved.Model != "" {
					model = saved.Model
				}
				if saved.Mode != "" {
					mode = saved.Mode
				}
				convID = saved.ConvID
				turnCount = saved.TurnCount
			}
		}
		if cwd == "" {
			cwd, _ = os.Getwd()
		}
		models := s.availableModels(ctx)
		sess := &session{
			id:        p.SessionID,
			convID:    convID,
			cwd:       cwd,
			model:     pickValidModel(model, models),
			mode:      mode,
			turnCount: turnCount,
		}
		s.sessMu.Lock()
		s.sessions[sess.id] = sess
		s.sessMu.Unlock()
		s.persistSession(sess)
		return s.sessionState(models, sess, false), nil

	case "session/close":
		var p SessionCloseParams
		_ = json.Unmarshal(rawParams, &p)
		s.sessMu.Lock()
		sess, ok := s.sessions[p.SessionID]
		if ok {
			delete(s.sessions, p.SessionID)
		}
		s.sessMu.Unlock()
		if ok {
			sess.mu.Lock()
			if sess.cancel != nil {
				sess.cancel()
			}
			sess.mu.Unlock()
		}
		return map[string]any{}, nil

	case "session/set_model":
		var p SessionSetModelParams
		if err := json.Unmarshal(rawParams, &p); err != nil {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid params"}
		}
		sess, err := s.getSession(p.SessionID)
		if err != nil {
			return nil, err
		}
		sess.mu.Lock()
		if p.ModelID != "" {
			sess.model = p.ModelID
		}
		sess.mu.Unlock()
		s.persistSession(sess)
		return map[string]any{}, nil

	case "session/set_config_option":
		var p SessionSetConfigOptionParams
		if err := json.Unmarshal(rawParams, &p); err != nil {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid params"}
		}
		sess, err := s.getSession(p.SessionID)
		if err != nil {
			return nil, err
		}
		models := s.availableModels(ctx)
		sess.mu.Lock()
		switch p.ConfigID {
		case "model":
			if p.Value != "" {
				sess.model = p.Value
			}
		case "mode":
			if p.Value == runner.ModeTask || p.Value == runner.ModeAsk {
				sess.mode = p.Value
			}
		}
		opts := s.buildConfigOptions(models, sess)
		sess.mu.Unlock()
		s.persistSession(sess)
		return map[string]any{"configOptions": opts}, nil

	case "session/prompt":
		var p SessionPromptParams
		if err := json.Unmarshal(rawParams, &p); err != nil {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid session/prompt params"}
		}
		sess, err := s.getSession(p.SessionID)
		if err != nil {
			return nil, err
		}
		promptText, attachments := extractPrompt(p.Prompt)
		if promptText == "" && len(attachments) == 0 {
			return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "empty prompt"}
		}

		if s.Takeover != nil {
			if err := s.Takeover.BeginTask(0); err != nil {
				return nil, &RPCError{Code: ErrCodeInvalidRequest, Message: err.Error()}
			}
			defer s.Takeover.EndTask()
		}

		sess.mu.Lock()
		if sess.active {
			sess.mu.Unlock()
			return nil, &RPCError{Code: ErrCodeInvalidRequest, Message: "session already has an active turn"}
		}
		turnCtx, cancel := context.WithCancel(ctx)
		sess.active = true
		sess.cancel = cancel
		req := runner.Request{
			SessionID:   sess.id,
			ConvID:      sess.convID,
			Cwd:         sess.cwd,
			Model:       sess.model,
			Mode:        sess.mode,
			Prompt:      promptText,
			Attachments: attachments,
			OnStatus: func(status string) {
				s.sendUpdate(sess.id, map[string]any{
					"sessionUpdate": "agent_thought_chunk",
					"messageId":     fmt.Sprintf("thought-%s-%d", sess.id, s.thoughtSeq.Add(1)),
					"content": map[string]any{
						"type": "text",
						"text": status + "\n",
					},
				})
			},
			OnToolCall: func(ev runner.ToolCallEvent) {
				if ev.CallID == "" {
					return
				}
				if ev.Status == "in_progress" {
					update := map[string]any{
						"sessionUpdate": "tool_call",
						"toolCallId":    ev.CallID,
						"title":         ev.Title,
						"kind":          ev.Kind,
						"status":        "in_progress",
					}
					if len(ev.RawInput) > 0 {
						update["rawInput"] = ev.RawInput
					}
					s.sendUpdate(sess.id, update)
					return
				}
				acpStatus := "completed"
				outText := ev.Summary
				if ev.Status == "error" || ev.Status == "failed" {
					acpStatus = "failed"
					if ev.Error != "" {
						outText = ev.Error
					}
				}
				update := map[string]any{
					"sessionUpdate": "tool_call_update",
					"toolCallId":    ev.CallID,
					"title":         ev.Title,
					"kind":          ev.Kind,
					"status":        acpStatus,
				}
				if outText != "" {
					update["content"] = []map[string]any{
						{
							"type": "content",
							"content": map[string]any{
								"type": "text",
								"text": outText,
							},
						},
					}
				}
				s.sendUpdate(sess.id, update)
			},
		}
		sess.mu.Unlock()

		resp, runErr := s.runner.RunTurn(turnCtx, req)

		sess.mu.Lock()
		sess.active = false
		sess.cancel = nil
		if runErr == nil && resp != nil {
			if resp.ConvID != "" {
				sess.convID = resp.ConvID
			}
			if resp.FallbackModelID != "" {
				sess.model = resp.FallbackModelID
			}
			sess.turnCount++
		}
		sess.mu.Unlock()
		cancel()

		if runErr != nil {
			if errors.Is(runErr, context.Canceled) {
				return SessionPromptResult{StopReason: "cancelled"}, nil
			}
			return nil, &RPCError{Code: ErrCodeInternal, Message: runErr.Error()}
		}

		s.persistSession(sess)
		s.sendUpdate(sess.id, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content": map[string]any{
				"type": "text",
				"text": resp.Text,
			},
		})
		return SessionPromptResult{StopReason: "end_turn"}, nil

	default:
		return nil, &RPCError{Code: ErrCodeMethodNotFound, Message: fmt.Sprintf("method not found: %s", method)}
	}
}

// Serve runs the NDJSON JSON-RPC 2.0 loop over in/out until EOF or ctx cancellation.
func (s *Server) Serve(ctx context.Context, in io.Reader) error {
	scanner := bufio.NewScanner(in)
	// Support large prompts/context blocks up to 16 MiB per line.
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

	var wg sync.WaitGroup
	defer wg.Wait()

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg RPCMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}

		// Handle notifications (no ID), e.g., session/cancel.
		if msg.Method == "session/cancel" {
			var p SessionCancelParams
			_ = json.Unmarshal(msg.Params, &p)
			if sess, err := s.getSession(p.SessionID); err == nil {
				sess.mu.Lock()
				if sess.cancel != nil {
					sess.cancel()
				}
				sess.mu.Unlock()
			}
			continue
		}
		if len(msg.ID) == 0 || msg.Method == "" {
			continue
		}

		wg.Add(1)
		go func(m RPCMessage) {
			defer wg.Done()
			res, err := s.HandleRequest(ctx, m.Method, m.Params)
			if err != nil {
				var rpcErr *RPCError
				if !errors.As(err, &rpcErr) {
					rpcErr = &RPCError{Code: ErrCodeInternal, Message: err.Error()}
				}
				_ = s.send(RPCMessage{ID: m.ID, Error: rpcErr})
				return
			}
			_ = s.send(RPCMessage{ID: m.ID, Result: res})
		}(msg)
	}
	return scanner.Err()
}
