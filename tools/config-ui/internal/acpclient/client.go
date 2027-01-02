package acpclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ImageAttachment carries a base64-encoded image pasted into the chat composer.
type ImageAttachment struct {
	MimeType   string `json:"mime_type"`
	DataBase64 string `json:"data_base64"`
	Name       string `json:"name,omitempty"`
}

// ToolCallEvent represents a read-only tool_call / tool_call_update notification from ACP.
type ToolCallEvent struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status,omitempty"`
}

// Message is a single user or assistant turn in a chat session.
type Message struct {
	Role      string            `json:"role"` // "user" | "assistant"
	Text      string            `json:"text"`
	Images    []ImageAttachment `json:"images,omitempty"`
	Thoughts  []string          `json:"thoughts,omitempty"`
	ToolCalls []ToolCallEvent   `json:"tool_calls,omitempty"`
	Error     string            `json:"error,omitempty"`
	ErrorCode string            `json:"error_code,omitempty"`
	CreatedAt int64             `json:"created_at"`
}

// ModelOption describes one selectable model advertised by ACP `session/new`.
type ModelOption struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Session represents one ACP chat session managed by the Chat Test tab.
type Session struct {
	ID              string        `json:"id"`
	Title           string        `json:"title"`
	Cwd             string        `json:"cwd"`
	Model           string        `json:"model,omitempty"`
	AvailableModels []ModelOption `json:"available_models,omitempty"`
	Messages        []Message     `json:"messages"`
	UpdatedAt       int64         `json:"updated_at"`
}

// StreamEvent is emitted to the UI during an active session/prompt turn.
type StreamEvent struct {
	SessionID string         `json:"session_id"`
	Kind      string         `json:"kind"` // "chunk", "thought", "tool_call", "done", "error"
	Text      string         `json:"text,omitempty"`
	ToolCall  *ToolCallEvent `json:"tool_call,omitempty"`
	Error     string         `json:"error,omitempty"`
	ErrorCode string         `json:"error_code,omitempty"`
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type pendingCall struct {
	ch chan rpcEnvelope
}

// Client is a minimal standard ACP JSON-RPC 2.0 client over stdio NDJSON.
// It speaks strictly standard ACP methods (initialize, session/new, session/load,
// session/prompt, session/cancel, session/close) and consumes session/update notifications.
type Client struct {
	binFn    func() string
	cwdFn    func() string
	envFn    func() []string
	onEvent  func(StreamEvent)

	mu            sync.Mutex
	proc          acpProcess
	stdin         io.WriteCloser
	writeMu       sync.Mutex
	connected     bool
	loadedOnConn  map[string]bool
	pending       map[int64]*pendingCall
	nextID        atomic.Int64

	sessMu         sync.Mutex
	sessions       []*Session
	activeSessions map[string]bool

	notifyHandlers map[string]func(method string, params json.RawMessage)
}

func NewClient(binFn, cwdFn func() string, onEvent func(StreamEvent)) *Client {
	return &Client{
		binFn:          binFn,
		cwdFn:          cwdFn,
		onEvent:        onEvent,
		loadedOnConn:   map[string]bool{},
		pending:        map[int64]*pendingCall{},
		activeSessions: map[string]bool{},
		notifyHandlers: map[string]func(method string, params json.RawMessage){},
	}
}

// SetEnvFn configures extra environment variables (e.g. GEMINI_DESKTOP_AX_HELPER)
// passed to the spawned ACP server so runtime uses the exact same helper binary as Step 1.
func (c *Client) SetEnvFn(fn func() []string) {
	c.mu.Lock()
	c.envFn = fn
	c.mu.Unlock()
}

// IsActiveTurn reports whether any Chat Test prompt turn is currently in flight.
func (c *Client) IsActiveTurn() bool {
	c.sessMu.Lock()
	active := len(c.activeSessions) > 0
	c.sessMu.Unlock()
	return active
}

// IsConnected reports whether the client currently holds an active ACP subprocess connection.
func (c *Client) IsConnected() bool {
	c.mu.Lock()
	conn := c.connected
	c.mu.Unlock()
	return conn
}

// SetTestStateForTesting sets connection and active-turn flags for unit tests.
func (c *Client) SetTestStateForTesting(connected, activeTurn bool) {
	c.mu.Lock()
	c.connected = connected
	c.mu.Unlock()
	c.sessMu.Lock()
	if activeTurn {
		c.activeSessions["test-session"] = true
	} else {
		delete(c.activeSessions, "test-session")
	}
	c.sessMu.Unlock()
}

// HumanizeError translates raw ACP / Accessibility errors into actionable Chinese guidance.
func HumanizeError(err error) (msg string, code string) {
	if err == nil {
		return "", ""
	}
	raw := strings.TrimSpace(err.Error())
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(raw, "用户已暂停接管") || strings.Contains(low, "paused_manual") || strings.Contains(low, "takeover paused"):
		return "当前处于暂停接管状态，请点击下方「恢复接管」后重试。", "takeover_paused"
	case strings.Contains(low, "session already has an active turn"):
		return "当前对话仍在处理上一条消息，请等待完成或先停止后再发送。", "session_busy"
	case strings.Contains(low, "accessibility permission not granted") ||
		strings.Contains(low, "ax_helper") && strings.Contains(low, "permission"):
		return "辅助功能权限未生效，请前往「快速设置」第 1 步重新授权后再试。", "accessibility_denied"
	case strings.Contains(low, "mcp_unavailable") || strings.Contains(low, "mcp tool unavailable") || strings.Contains(low, "missing tool connection"):
		return "内置本地工具未挂载或连接已断开，请前往「快速设置」检查并重新启用内置 MCP（必要时重启 Gemini 应用）后重试。", "mcp_unavailable"
	case strings.Contains(low, "is not running") && strings.Contains(low, "gemini"):
		return "Gemini 应用未运行，请先打开 Gemini 应用后再发送消息。", "gemini_not_running"
	case strings.Contains(low, "context deadline exceeded") || strings.Contains(low, "timed out") || strings.Contains(low, "timeout"):
		return "等待 Gemini 回复超时，请确认 Gemini 窗口正常后重试。", "timeout"
	case strings.Contains(low, "context canceled") || strings.Contains(low, "cancelled"):
		return "已取消本次回复。", "canceled"
	case strings.Contains(low, "对话服务连接已断开") || strings.Contains(low, "broken pipe") || strings.Contains(low, "eof"):
		return "本地对话服务连接已断开，请重试发送。", "disconnected"
	default:
		cleaned := strings.TrimPrefix(raw, "submit to Gemini.app: ")
		return "发送失败：" + cleaned, ""
	}
}

func (c *Client) emit(ev StreamEvent) {
	if c.onEvent != nil {
		c.onEvent(ev)
	}
}

func (c *Client) ensureConnected(ctx context.Context) error {
	c.mu.Lock()
	if c.connected && c.stdin != nil {
		c.mu.Unlock()
		return nil
	}
	bin := ""
	if c.binFn != nil {
		bin = strings.TrimSpace(c.binFn())
	}
	if bin == "" {
		c.mu.Unlock()
		return errors.New("未配置本地对话服务程序路径")
	}
	if st, err := os.Stat(bin); err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		c.mu.Unlock()
		return fmt.Errorf("本地对话服务程序不可执行：%s", bin)
	}

	var extraEnv []string
	if c.envFn != nil {
		extraEnv = c.envFn()
	}

	proc, err := startACPProcess(bin, extraEnv)
	if err != nil {
		c.mu.Unlock()
		return fmt.Errorf("启动本地对话服务失败：%w", err)
	}

	c.proc = proc
	c.stdin = proc.Stdin()
	c.connected = true
	c.loadedOnConn = map[string]bool{}
	c.pending = map[int64]*pendingCall{}
	c.mu.Unlock()

	go c.readLoop(proc.Stdout(), proc)

	// Standard ACP initialize handshake
	initCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err = c.call(initCtx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo": map[string]any{
			"name":    "gemini-config-ui",
			"version": "0.1.0",
		},
	})
	if err != nil {
		c.Close()
		return fmt.Errorf("对话服务握手失败：%w", err)
	}
	return nil
}

func (c *Client) readLoop(stdout io.ReadCloser, proc acpProcess) {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var env rpcEnvelope
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			continue
		}
		if env.ID != nil && env.Method != "" {
			// Server-initiated JSON-RPC request (e.g. standard ACP session/request_permission).
			go c.handleServerRequest(*env.ID, env.Method, env.Params)
		} else if env.ID != nil {
			c.mu.Lock()
			p := c.pending[*env.ID]
			delete(c.pending, *env.ID)
			c.mu.Unlock()
			if p != nil {
				p.ch <- env
			}
		} else if env.Method != "" {
			c.mu.Lock()
			handlers := make([]func(string, json.RawMessage), 0, len(c.notifyHandlers))
			for _, h := range c.notifyHandlers {
				handlers = append(handlers, h)
			}
			c.mu.Unlock()
			for _, h := range handlers {
				h(env.Method, env.Params)
			}
		}
	}
	_ = stdout.Close()
	_ = proc.Wait()

	// Process exited: wake any pending RPC callers and mark disconnected.
	c.mu.Lock()
	if c.proc == proc {
		c.connected = false
		c.stdin = nil
		c.proc = nil
		c.loadedOnConn = map[string]bool{}
		for id, p := range c.pending {
			p.ch <- rpcEnvelope{Error: &rpcError{Code: -32000, Message: "对话服务连接已断开"}}
			delete(c.pending, id)
		}
	}
	c.mu.Unlock()
}

func (c *Client) sendJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	w := c.stdin
	c.mu.Unlock()
	if w == nil {
		return errors.New("对话服务未连接")
	}
	_, err = w.Write(b)
	return err
}

func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	p := &pendingCall{ch: make(chan rpcEnvelope, 1)}
	c.mu.Lock()
	c.pending[id] = p
	c.mu.Unlock()

	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	if err := c.sendJSON(req); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}

	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	case env := <-p.ch:
		if env.Error != nil {
			return nil, fmt.Errorf("%s", env.Error.Message)
		}
		return env.Result, nil
	}
}

func (c *Client) notify(method string, params any) error {
	return c.sendJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

// handleServerRequest responds to server-initiated ACP requests so Chat Test never
// hangs waiting on manual permission approval. In test mode, session/request_permission
// is auto-approved with allow_once (fallback allow_always / first option) and annotated
// as a read-only tool call badge in the chat bubble.
func (c *Client) handleServerRequest(id int64, method string, params json.RawMessage) {
	if method != "session/request_permission" {
		_ = c.sendJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"error":   map[string]any{"code": -32601, "message": "method not supported in chat test"},
		})
		return
	}

	var req struct {
		SessionID string `json:"sessionId"`
		ToolCall  struct {
			ToolCallID string `json:"toolCallId"`
			Title      string `json:"title"`
			Kind       string `json:"kind"`
		} `json:"toolCall"`
		Options []struct {
			OptionID string `json:"optionId"`
			Name     string `json:"name"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(params, &req)

	chosenID := ""
	for _, opt := range req.Options {
		if opt.Kind == "allow_once" {
			chosenID = opt.OptionID
			break
		}
	}
	if chosenID == "" {
		for _, opt := range req.Options {
			if opt.Kind == "allow_always" || strings.HasPrefix(opt.Kind, "allow") {
				chosenID = opt.OptionID
				break
			}
		}
	}
	if chosenID == "" && len(req.Options) > 0 {
		chosenID = req.Options[0].OptionID
	}

	_ = c.sendJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"outcome": map[string]any{
				"outcome":  "selected",
				"optionId": chosenID,
			},
		},
	})

	title := strings.TrimSpace(req.ToolCall.Title)
	if title == "" {
		title = strings.TrimSpace(req.ToolCall.Kind)
	}
	if title == "" {
		title = "工具调用"
	}
	tc := ToolCallEvent{
		ID:     req.ToolCall.ToolCallID,
		Title:  title + "（已自动允许·测试模式）",
		Status: "approved",
	}
	c.emit(StreamEvent{
		SessionID: req.SessionID,
		Kind:      "tool_call",
		ToolCall:  &tc,
	})
}

func (c *Client) defaultCwd() string {
	if c.cwdFn != nil {
		if d := strings.TrimSpace(c.cwdFn()); d != "" {
			if abs, err := filepath.Abs(d); err == nil {
				return abs
			}
			return d
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "/"
}

// ListSessions returns snapshots of all chat sessions (newest first).
func (c *Client) ListSessions() []Session {
	c.sessMu.Lock()
	defer c.sessMu.Unlock()
	out := make([]Session, len(c.sessions))
	for i, s := range c.sessions {
		cp := *s
		cp.Messages = append([]Message(nil), s.Messages...)
		out[i] = cp
	}
	return out
}

// CreateSession calls standard ACP `session/new` and adds a new session to the list.
func (c *Client) CreateSession(ctx context.Context) (Session, error) {
	if err := c.ensureConnected(ctx); err != nil {
		return Session{}, err
	}
	cwd := c.defaultCwd()
	raw, err := c.call(ctx, "session/new", map[string]any{"cwd": cwd})
	if err != nil {
		return Session{}, err
	}
	var res struct {
		SessionID string `json:"sessionId"`
		Models    *struct {
			CurrentModelID  string `json:"currentModelId"`
			AvailableModels []struct {
				ModelID     string `json:"modelId"`
				Name        string `json:"name"`
				Description string `json:"description,omitempty"`
			} `json:"availableModels,omitempty"`
		} `json:"models,omitempty"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.SessionID == "" {
		return Session{}, errors.New("创建会话失败：服务端未返回有效会话标识")
	}
	model := ""
	var availModels []ModelOption
	if res.Models != nil {
		model = res.Models.CurrentModelID
		for _, m := range res.Models.AvailableModels {
			if strings.TrimSpace(m.ModelID) == "" {
				continue
			}
			name := strings.TrimSpace(m.Name)
			if name == "" {
				name = m.ModelID
			}
			availModels = append(availModels, ModelOption{
				ID:          m.ModelID,
				Name:        name,
				Description: m.Description,
			})
		}
	}
	sess := &Session{
		ID:              res.SessionID,
		Title:           "新对话",
		Cwd:             cwd,
		Model:           model,
		AvailableModels: availModels,
		Messages:        []Message{},
		UpdatedAt:       time.Now().UnixMilli(),
	}
	c.mu.Lock()
	c.loadedOnConn[sess.ID] = true
	c.mu.Unlock()

	c.sessMu.Lock()
	c.sessions = append([]*Session{sess}, c.sessions...)
	c.sessMu.Unlock()
	return *sess, nil
}

// DeleteSession closes the session via standard ACP `session/close` and removes it locally.
func (c *Client) DeleteSession(ctx context.Context, sessionID string) error {
	c.sessMu.Lock()
	if c.activeSessions[sessionID] {
		c.sessMu.Unlock()
		return errors.New("当前对话正在回复中，请先停止再删除")
	}
	idx := -1
	for i, s := range c.sessions {
		if s.ID == sessionID {
			idx = i
			break
		}
	}
	if idx >= 0 {
		c.sessions = append(c.sessions[:idx], c.sessions[idx+1:]...)
	}
	c.sessMu.Unlock()

	c.mu.Lock()
	conn := c.connected
	delete(c.loadedOnConn, sessionID)
	c.mu.Unlock()
	if conn {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		_, _ = c.call(cctx, "session/close", map[string]any{"sessionId": sessionID})
	}
	return nil
}

// CancelTurn sends standard ACP `session/cancel` notification for the active turn.
// SetModel switches the model for a session via standard ACP `session/set_model`.
func (c *Client) SetModel(ctx context.Context, sessionID, modelID string) (Session, error) {
	modelID = strings.TrimSpace(modelID)
	if sessionID == "" || modelID == "" {
		return Session{}, errors.New("会话或模型标识不能为空")
	}
	if err := c.ensureConnected(ctx); err != nil {
		return Session{}, err
	}
	if _, err := c.call(ctx, "session/set_model", map[string]any{
		"sessionId": sessionID,
		"modelId":   modelID,
	}); err != nil {
		return Session{}, fmt.Errorf("切换模型失败：%w", err)
	}
	c.sessMu.Lock()
	defer c.sessMu.Unlock()
	for _, s := range c.sessions {
		if s.ID == sessionID {
			s.Model = modelID
			cp := *s
			cp.Messages = append([]Message(nil), s.Messages...)
			return cp, nil
		}
	}
	return Session{}, errors.New("未找到指定会话")
}

func (c *Client) CancelTurn(sessionID string) error {
	c.sessMu.Lock()
	active := false
	if sessionID != "" {
		active = c.activeSessions[sessionID]
	} else {
		for sid := range c.activeSessions {
			sessionID = sid
			active = true
			break
		}
	}
	c.sessMu.Unlock()
	if !active || sessionID == "" {
		return nil
	}
	return c.notify("session/cancel", map[string]any{"sessionId": sessionID})
}

// SendPrompt sends a standard ACP `session/prompt` (text + optional pasted image blocks)
// and streams `session/update` notifications to onEvent. Multiple sessions may run concurrently.
func (c *Client) SendPrompt(ctx context.Context, sessionID, text string, images []ImageAttachment) (Session, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(images) == 0 {
		return Session{}, errors.New("请输入消息内容或粘贴图片")
	}

	c.sessMu.Lock()
	if c.activeSessions[sessionID] {
		c.sessMu.Unlock()
		return Session{}, errors.New("当前对话正在回复中，请等待完成或先停止")
	}
	var target *Session
	for _, s := range c.sessions {
		if s.ID == sessionID {
			target = s
			break
		}
	}
	if target == nil {
		c.sessMu.Unlock()
		return Session{}, errors.New("未找到指定会话，请先新建对话")
	}
	c.activeSessions[sessionID] = true
	c.sessMu.Unlock()

	defer func() {
		c.sessMu.Lock()
		delete(c.activeSessions, sessionID)
		c.sessMu.Unlock()
	}()

	if err := c.ensureConnected(ctx); err != nil {
		return Session{}, err
	}

	// If the ACP server was restarted since this session was created, call standard `session/load`.
	c.mu.Lock()
	loaded := c.loadedOnConn[sessionID]
	c.mu.Unlock()
	if !loaded {
		if _, err := c.call(ctx, "session/load", map[string]any{
			"sessionId": sessionID,
			"cwd":       target.Cwd,
		}); err != nil {
			return Session{}, fmt.Errorf("恢复会话失败：%w", err)
		}
		c.mu.Lock()
		c.loadedOnConn[sessionID] = true
		c.mu.Unlock()
	}

	// Build standard ACP prompt content blocks.
	blocks := make([]map[string]any, 0, 1+len(images))
	if text != "" {
		blocks = append(blocks, map[string]any{
			"type": "text",
			"text": text,
		})
	}
	for _, img := range images {
		mime := strings.TrimSpace(img.MimeType)
		if mime == "" {
			mime = "image/png"
		}
		if strings.TrimSpace(img.DataBase64) == "" {
			continue
		}
		blocks = append(blocks, map[string]any{
			"type":     "image",
			"mimeType": mime,
			"data":     img.DataBase64,
		})
	}

	nowMs := time.Now().UnixMilli()
	userMsg := Message{
		Role:      "user",
		Text:      text,
		Images:    images,
		CreatedAt: nowMs,
	}
	c.sessMu.Lock()
	if target.Title == "新对话" {
		if text != "" {
			runes := []rune(text)
			if len(runes) > 18 {
				target.Title = string(runes[:18]) + "…"
			} else {
				target.Title = text
			}
		} else {
			target.Title = "图片消息"
		}
	}
	target.Messages = append(target.Messages, userMsg)
	target.UpdatedAt = nowMs
	c.sessMu.Unlock()

	var (
		replyMu    sync.Mutex
		replyBuf   strings.Builder
		thoughts   []string
		toolCalls  []ToolCallEvent
	)

	c.mu.Lock()
	c.notifyHandlers[sessionID] = func(method string, params json.RawMessage) {
		if method != "session/update" {
			return
		}
		var payload struct {
			SessionID string         `json:"sessionId"`
			Update    map[string]any `json:"update"`
		}
		if err := json.Unmarshal(params, &payload); err != nil || payload.SessionID != sessionID || payload.Update == nil {
			return
		}
		kind, _ := payload.Update["sessionUpdate"].(string)
		switch kind {
		case "agent_message_chunk":
			if content, ok := payload.Update["content"].(map[string]any); ok {
				if chunk, _ := content["text"].(string); chunk != "" {
					replyMu.Lock()
					replyBuf.WriteString(chunk)
					replyMu.Unlock()
					c.emit(StreamEvent{SessionID: sessionID, Kind: "chunk", Text: chunk})
				}
			}
		case "agent_thought_chunk":
			if content, ok := payload.Update["content"].(map[string]any); ok {
				if chunk, _ := content["text"].(string); strings.TrimSpace(chunk) != "" {
					for _, rawLine := range strings.Split(chunk, "\n") {
						tStr := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rawLine), "•"))
						if tStr == "" {
							continue
						}
						replyMu.Lock()
						dup := len(thoughts) > 0 && thoughts[len(thoughts)-1] == tStr
						if !dup {
							thoughts = append(thoughts, tStr)
						}
						replyMu.Unlock()
						if !dup {
							c.emit(StreamEvent{SessionID: sessionID, Kind: "thought", Text: tStr})
						}
					}
				}
			}
		case "tool_call", "tool_call_update":
			tc := ToolCallEvent{
				ID:     fmt.Sprint(payload.Update["toolCallId"]),
				Title:  stringOrFallback(payload.Update["title"], payload.Update["kind"]),
				Status: stringOrFallback(payload.Update["status"], kind),
			}
			replyMu.Lock()
			updated := false
			for i := range toolCalls {
				if tc.ID != "" && toolCalls[i].ID == tc.ID {
					if tc.Title != "" {
						toolCalls[i].Title = tc.Title
					}
					if tc.Status != "" {
						toolCalls[i].Status = tc.Status
					}
					updated = true
					break
				}
			}
			if !updated {
				toolCalls = append(toolCalls, tc)
			}
			replyMu.Unlock()
			c.emit(StreamEvent{SessionID: sessionID, Kind: "tool_call", ToolCall: &tc})
		}
	}
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.notifyHandlers, sessionID)
		c.mu.Unlock()
	}()

	_, err := c.call(ctx, "session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    blocks,
	})

	replyMu.Lock()
	assistantMsg := Message{
		Role:      "assistant",
		Text:      strings.TrimSpace(replyBuf.String()),
		Thoughts:  thoughts,
		ToolCalls: toolCalls,
		CreatedAt: time.Now().UnixMilli(),
	}
	replyMu.Unlock()

	if err != nil {
		humanMsg, errCode := HumanizeError(err)
		assistantMsg.Error = humanMsg
		assistantMsg.ErrorCode = errCode
		c.emit(StreamEvent{SessionID: sessionID, Kind: "error", Error: humanMsg, ErrorCode: errCode})
		err = errors.New(humanMsg)
	} else {
		c.emit(StreamEvent{SessionID: sessionID, Kind: "done"})
	}

	c.sessMu.Lock()
	target.Messages = append(target.Messages, assistantMsg)
	target.UpdatedAt = assistantMsg.CreatedAt
	cp := *target
	cp.Messages = append([]Message(nil), target.Messages...)
	c.sessMu.Unlock()

	return cp, err
}

func stringOrFallback(primary, fallback any) string {
	if s, ok := primary.(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	if s, ok := fallback.(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	return ""
}

// Close terminates the child ACP server process cleanly (Kill performs graceful
// SIGTERM with SIGKILL fallback so background MCP shell tasks are cleaned up).
func (c *Client) Close() {
	c.mu.Lock()
	stdin := c.stdin
	proc := c.proc
	c.stdin = nil
	c.proc = nil
	c.connected = false
	c.loadedOnConn = map[string]bool{}
	c.mu.Unlock()

	if stdin != nil {
		_ = stdin.Close()
	}
	if proc != nil {
		_ = proc.Kill()
	}
}
