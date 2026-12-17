package ax

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
)

// NodeInfo is the generic AXUIElement snapshot returned by the Swift AX executor.
type NodeInfo struct {
	Ref         string   `json:"ref"`
	Role        string   `json:"role"`
	Subrole     string   `json:"subrole,omitempty"`
	ID          string   `json:"id,omitempty"`
	Title       string   `json:"title,omitempty"`
	Desc        string   `json:"desc,omitempty"`
	Value       string   `json:"value,omitempty"`
	Help        string   `json:"help,omitempty"`
	Enabled     bool     `json:"enabled"`
	Selected    bool     `json:"selected,omitempty"`
	BoolValue   *bool    `json:"bool_value,omitempty"`
	StaticTexts []string `json:"static_texts,omitempty"`
}

// AppInfo describes a running macOS application returned by app.find.
type AppInfo struct {
	PID        int    `json:"pid"`
	BundleID   string `json:"bundle_id"`
	BundlePath string `json:"bundle_path"`
	Name       string `json:"name"`
	Ref        string `json:"ref"`
}

// FrontmostInfo describes the live frontmost macOS application from WindowServer.
type FrontmostInfo struct {
	PID      int    `json:"pid"`
	BundleID string `json:"bundle_id"`
	Name     string `json:"name"`
}

// QueryMatch specifies attribute filters for ui.query.
type QueryMatch struct {
	Roles         []string `json:"roles,omitempty"`
	Subroles      []string `json:"subroles,omitempty"`
	IDExact       string   `json:"id_exact,omitempty"`
	IDPrefix      string   `json:"id_prefix,omitempty"`
	IDContains    string   `json:"id_contains,omitempty"`
	DescExact     string   `json:"desc_exact,omitempty"`
	DescContains  string   `json:"desc_contains,omitempty"`
	TitleExact    string   `json:"title_exact,omitempty"`
	TitleContains string   `json:"title_contains,omitempty"`
	HelpContains  string   `json:"help_contains,omitempty"`
	TextContains  string   `json:"text_contains,omitempty"`
	Enabled       *bool    `json:"enabled,omitempty"`
	CaseSensitive bool     `json:"case_sensitive,omitempty"`
}

// QueryOpts configures a ui.query traversal.
type QueryOpts struct {
	RootRef            string     `json:"root_ref"`
	MaxDepth           int        `json:"max_depth,omitempty"`
	Limit              int        `json:"limit,omitempty"`
	PruneRoles         []string   `json:"prune_roles,omitempty"`
	StopOnMatch        bool       `json:"stop_on_match,omitempty"`
	IncludeStaticTexts bool       `json:"include_static_texts,omitempty"`
	Match              QueryMatch `json:"match"`
}

// ActionResult is returned by ui.action and ui.set_attr.
type ActionResult struct {
	Success bool `json:"success"`
	AXError int  `json:"ax_error"`
}

// CopyResult is returned by clipboard.copy_via_action.
type CopyResult struct {
	Success bool   `json:"success"`
	AXError int    `json:"ax_error"`
	Changed bool   `json:"changed"`
	Text    string `json:"text"`
}

// Transport abstracts the generic macOS AX executor so upper-layer app drivers
// (like internal/geminiui) can be unit-tested without a live macOS GUI.
type Transport interface {
	BinPath() string
	Check(ctx context.Context) (bool, error)
	ClearRefs(ctx context.Context, keep ...string) error
	Frontmost(ctx context.Context) (FrontmostInfo, error)
	Activate(ctx context.Context, bundleID string, retries int) (string, error)
	Launch(ctx context.Context, appPath string, background bool) error
	FindApps(ctx context.Context, bundleID string, pathContains string) ([]AppInfo, error)
	Windows(ctx context.Context, appRef string) ([]NodeInfo, error)
	MenuBar(ctx context.Context, appRef string) (*NodeInfo, error)
	Node(ctx context.Context, ref string, includeStaticTexts bool) (NodeInfo, error)
	Parent(ctx context.Context, ref string) (*NodeInfo, error)
	Children(ctx context.Context, ref string, roles []string, includeStaticTexts bool) ([]NodeInfo, error)
	Query(ctx context.Context, opts QueryOpts) ([]NodeInfo, error)
	Tree(ctx context.Context, rootRef string, maxDepth int, pruneRoles []string) ([]string, error)
	Action(ctx context.Context, ref string, action string) (ActionResult, error)
	SetStringAttr(ctx context.Context, ref string, attr string, val string) (ActionResult, error)
	SetBoolAttr(ctx context.Context, ref string, attr string, val bool) (ActionResult, error)
	CopyViaAction(ctx context.Context, ref string, action string, timeoutMs int, restore bool) (CopyResult, error)
	Close() error
}

// RPCClient talks to `gemini-ax-helper serve` over a persistent NDJSON stdio pipe.
// It lazily spawns the helper on first call and transparently restarts if the child exits.
type RPCClient struct {
	binPath string

	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
	nextID atomic.Int64
}

// NewRPCClient creates a generic AX RPCClient using the resolved binary path.
func NewRPCClient(binPath string) *RPCClient {
	if binPath == "" {
		binPath = ResolveHelperPath()
	}
	return &RPCClient{binPath: binPath}
}

func (c *RPCClient) BinPath() string {
	return c.binPath
}

func (c *RPCClient) ensureStartedLocked() error {
	if c.cmd != nil && c.stdin != nil && c.reader != nil {
		return nil
	}
	cmd := exec.Command(c.binPath, "serve")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("ax helper stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("ax helper stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("start ax helper (%s): %w", c.binPath, err)
	}
	c.cmd = cmd
	c.stdin = stdin
	c.reader = bufio.NewReaderSize(stdout, 256*1024)
	return nil
}

func (c *RPCClient) resetLocked() {
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
	if c.cmd != nil {
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		_ = c.cmd.Wait()
	}
	c.cmd = nil
	c.stdin = nil
	c.reader = nil
}

// Close terminates the underlying helper process if running.
func (c *RPCClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resetLocked()
	return nil
}

type rpcRequest struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type rpcResponse struct {
	ID     int64           `json:"id"`
	OK     bool            `json:"ok"`
	Code   int             `json:"code"`
	Error  string          `json:"error,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

// Call invokes any generic AX RPC method on the underlying helper process.
func (c *RPCClient) Call(ctx context.Context, method string, params any, out any) error {
	return c.call(ctx, method, params, out)
}

func (c *RPCClient) call(ctx context.Context, method string, params any, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.ensureStartedLocked(); err != nil {
		return err
	}

	reqID := c.nextID.Add(1)
	payload, err := json.Marshal(rpcRequest{
		ID:     reqID,
		Method: method,
		Params: params,
	})
	if err != nil {
		return fmt.Errorf("marshal ax rpc %s: %w", method, err)
	}
	payload = append(payload, '\n')

	if _, err := c.stdin.Write(payload); err != nil {
		// Retry once on broken pipe (e.g. helper exited unexpectedly).
		c.resetLocked()
		if err2 := c.ensureStartedLocked(); err2 != nil {
			return err2
		}
		if _, err2 := c.stdin.Write(payload); err2 != nil {
			c.resetLocked()
			return fmt.Errorf("write ax rpc %s: %w", method, err2)
		}
	}

	type readRes struct {
		line []byte
		err  error
	}
	ch := make(chan readRes, 1)
	go func() {
		line, rerr := c.reader.ReadBytes('\n')
		ch <- readRes{line: line, err: rerr}
	}()

	var line []byte
	select {
	case <-ctx.Done():
		c.resetLocked()
		return ctx.Err()
	case rr := <-ch:
		if rr.err != nil {
			c.resetLocked()
			return fmt.Errorf("read ax rpc %s: %w", method, rr.err)
		}
		line = rr.line
	}

	var resp rpcResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return fmt.Errorf("parse ax rpc %s response: %w", method, err)
	}
	if !resp.OK {
		msg := resp.Error
		if msg == "" {
			msg = "unknown ax rpc error"
		}
		return fmt.Errorf("ax rpc %s error (code=%d): %s", method, resp.Code, msg)
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("decode ax rpc %s result: %w", method, err)
		}
	}
	return nil
}

func (c *RPCClient) Check(ctx context.Context) (bool, error) {
	var res struct {
		Trusted bool `json:"trusted"`
	}
	if err := c.call(ctx, "system.check", nil, &res); err != nil {
		return false, err
	}
	return res.Trusted, nil
}

func (c *RPCClient) ClearRefs(ctx context.Context, keep ...string) error {
	params := map[string]any{}
	if len(keep) > 0 {
		params["keep"] = keep
	}
	return c.call(ctx, "session.clear_refs", params, nil)
}

func (c *RPCClient) Frontmost(ctx context.Context) (FrontmostInfo, error) {
	var res FrontmostInfo
	err := c.call(ctx, "app.frontmost", nil, &res)
	return res, err
}

func (c *RPCClient) Activate(ctx context.Context, bundleID string, retries int) (string, error) {
	var res struct {
		FrontmostBundleID string `json:"frontmost_bundle_id"`
	}
	err := c.call(ctx, "app.activate", map[string]any{
		"bundle_id": bundleID,
		"retries":   retries,
	}, &res)
	return res.FrontmostBundleID, err
}

func (c *RPCClient) Launch(ctx context.Context, appPath string, background bool) error {
	return c.call(ctx, "app.launch", map[string]any{
		"app_path":   appPath,
		"background": background,
	}, nil)
}

func (c *RPCClient) FindApps(ctx context.Context, bundleID string, pathContains string) ([]AppInfo, error) {
	var res struct {
		Apps []AppInfo `json:"apps"`
	}
	err := c.call(ctx, "app.find", map[string]any{
		"bundle_id":     bundleID,
		"path_contains": pathContains,
	}, &res)
	return res.Apps, err
}

func (c *RPCClient) Windows(ctx context.Context, appRef string) ([]NodeInfo, error) {
	var res struct {
		Windows []NodeInfo `json:"windows"`
	}
	err := c.call(ctx, "app.windows", map[string]any{"app_ref": appRef}, &res)
	return res.Windows, err
}

func (c *RPCClient) MenuBar(ctx context.Context, appRef string) (*NodeInfo, error) {
	var res struct {
		Node *NodeInfo `json:"node"`
	}
	err := c.call(ctx, "app.menu_bar", map[string]any{"app_ref": appRef}, &res)
	return res.Node, err
}

func (c *RPCClient) Node(ctx context.Context, ref string, includeStaticTexts bool) (NodeInfo, error) {
	var res struct {
		Node NodeInfo `json:"node"`
	}
	err := c.call(ctx, "ui.node", map[string]any{
		"ref":                  ref,
		"include_static_texts": includeStaticTexts,
	}, &res)
	return res.Node, err
}

func (c *RPCClient) Parent(ctx context.Context, ref string) (*NodeInfo, error) {
	var res struct {
		Node *NodeInfo `json:"node"`
	}
	err := c.call(ctx, "ui.parent", map[string]any{"ref": ref}, &res)
	return res.Node, err
}

func (c *RPCClient) Children(ctx context.Context, ref string, roles []string, includeStaticTexts bool) ([]NodeInfo, error) {
	params := map[string]any{
		"ref":                  ref,
		"include_static_texts": includeStaticTexts,
	}
	if len(roles) > 0 {
		params["roles"] = roles
	}
	var res struct {
		Nodes []NodeInfo `json:"nodes"`
	}
	err := c.call(ctx, "ui.children", params, &res)
	return res.Nodes, err
}

func (c *RPCClient) Query(ctx context.Context, opts QueryOpts) ([]NodeInfo, error) {
	if opts.RootRef == "" {
		return nil, errors.New("ax query: root_ref is required")
	}
	var res struct {
		Nodes []NodeInfo `json:"nodes"`
	}
	err := c.call(ctx, "ui.query", opts, &res)
	return res.Nodes, err
}

func (c *RPCClient) Tree(ctx context.Context, rootRef string, maxDepth int, pruneRoles []string) ([]string, error) {
	params := map[string]any{
		"root_ref":  rootRef,
		"max_depth": maxDepth,
	}
	if len(pruneRoles) > 0 {
		params["prune_roles"] = pruneRoles
	}
	var res struct {
		Lines []string `json:"lines"`
	}
	err := c.call(ctx, "ui.tree", params, &res)
	return res.Lines, err
}

func (c *RPCClient) Action(ctx context.Context, ref string, action string) (ActionResult, error) {
	if action == "" {
		action = "AXPress"
	}
	var res ActionResult
	err := c.call(ctx, "ui.action", map[string]any{
		"ref":    ref,
		"action": action,
	}, &res)
	return res, err
}

func (c *RPCClient) SetStringAttr(ctx context.Context, ref string, attr string, val string) (ActionResult, error) {
	if attr == "" {
		attr = "AXValue"
	}
	var res ActionResult
	err := c.call(ctx, "ui.set_attr", map[string]any{
		"ref":          ref,
		"attr":         attr,
		"value_string": val,
	}, &res)
	return res, err
}

func (c *RPCClient) SetBoolAttr(ctx context.Context, ref string, attr string, val bool) (ActionResult, error) {
	var res ActionResult
	err := c.call(ctx, "ui.set_attr", map[string]any{
		"ref":        ref,
		"attr":       attr,
		"value_bool": val,
	}, &res)
	return res, err
}

func (c *RPCClient) CopyViaAction(ctx context.Context, ref string, action string, timeoutMs int, restore bool) (CopyResult, error) {
	if action == "" {
		action = "AXPress"
	}
	if timeoutMs <= 0 {
		timeoutMs = 2000
	}
	var res CopyResult
	err := c.call(ctx, "clipboard.copy_via_action", map[string]any{
		"ref":        ref,
		"action":     action,
		"timeout_ms": timeoutMs,
		"restore":    restore,
	}, &res)
	return res, err
}
