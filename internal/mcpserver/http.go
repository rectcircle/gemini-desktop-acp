package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// DefaultHTTPAddr is the fixed loopback address used by gemini-desktop-acp to host
	// the unsandboxed built-in MCP server during active ACP/ask sessions.
	DefaultHTTPAddr = "127.0.0.1:47321"
	DefaultHTTPPath = "/mcp"
	DefaultHTTPURL  = "http://" + DefaultHTTPAddr + DefaultHTTPPath

	healthzPath = "/healthz"
)

// ResolveHTTPAddr returns the loopback listen address (overrideable via GEMINI_DESKTOP_MCP_HTTP_ADDR).
func ResolveHTTPAddr() string {
	if env := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_MCP_HTTP_ADDR")); env != "" {
		return env
	}
	return DefaultHTTPAddr
}

// ResolveHTTPURL returns the full loopback Streamable HTTP MCP URL.
func ResolveHTTPURL() string {
	return "http://" + ResolveHTTPAddr() + DefaultHTTPPath
}

// NewHTTPHandler constructs the standard MCP Streamable HTTP handler (stateless so
// Gemini.app reconnects seamlessly across ACP process lifecycles) plus /healthz.
func NewHTTPHandler() http.Handler {
	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(_ *http.Request) *mcp.Server {
			return NewServer()
		},
		&mcp.StreamableHTTPOptions{
			Stateless: true,
		},
	)

	mux := http.NewServeMux()
	mux.HandleFunc(healthzPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, ServerName+"\n")
	})
	mux.Handle(DefaultHTTPPath, mcpHandler)
	mux.Handle("/", mcpHandler)
	return mux
}

// probeHealthyLoopback checks whether an existing gemini-local-mcp HTTP server is
// already listening on addr.
func probeHealthyLoopback(addr string) bool {
	client := &http.Client{Timeout: 500 * time.Millisecond}
	resp, err := client.Get("http://" + addr + healthzPath)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
	return strings.Contains(string(body), ServerName)
}

// StartLoopbackHTTP starts an in-process Streamable HTTP MCP server on a loopback address
// (default 127.0.0.1:47321). If another gemini-desktop-acp instance is already hosting
// the healthy server on that address, it reuses it cleanly without error.
func StartLoopbackHTTP(ctx context.Context, addr string) (endpointURL string, stop func(), reused bool, err error) {
	url, rawStop, reused, err := startLoopbackHTTPOnly(ctx, addr)
	if err != nil {
		return "", nil, false, err
	}
	if reused {
		return url, rawStop, true, nil
	}
	var once sync.Once
	stopFn := func() {
		once.Do(func() {
			DefaultTaskManager().CleanupAll()
			rawStop()
		})
	}
	return url, stopFn, false, nil
}

// startLoopbackHTTPOnly starts a loopback HTTP server without tearing down DefaultTaskManager
// when its stop function is called (used by DynamicLoopbackHTTP during graceful port drains).
func startLoopbackHTTPOnly(ctx context.Context, addr string) (endpointURL string, stop func(), reused bool, err error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		addr = ResolveHTTPAddr()
	}
	host, _, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		return "", nil, false, fmt.Errorf("invalid loopback addr %q: %w", addr, splitErr)
	}
	if host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return "", nil, false, fmt.Errorf("refusing to bind MCP HTTP server to non-loopback host %q", host)
	}

	ln, lerr := net.Listen("tcp", addr)
	if lerr != nil {
		if probeHealthyLoopback(addr) {
			return "http://" + addr + DefaultHTTPPath, func() {}, true, nil
		}
		return "", nil, false, fmt.Errorf("listen %s: %w", addr, lerr)
	}

	actualAddr := ln.Addr().String()
	srv := &http.Server{
		Handler:           NewHTTPHandler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = srv.Serve(ln)
	}()

	var once sync.Once
	stopFn := func() {
		once.Do(func() {
			sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(sctx)
		})
	}
	go func() {
		<-ctx.Done()
		stopFn()
	}()

	return "http://" + actualAddr + DefaultHTTPPath, stopFn, false, nil
}

const (
	defaultDrainDelay          = 20 * time.Second
	defaultRetryInitialBackoff = 500 * time.Millisecond
	defaultRetryMaxBackoff     = 10 * time.Second
	defaultRetryMaxAttempts    = 30
)

type drainingListener struct {
	addr   string
	stop   func()
	cancel context.CancelFunc
}

// DynamicLoopbackHTTP manages the in-process loopback Streamable HTTP MCP listener
// with live port hot-rebind, bounded exponential-backoff bind retry on port contention,
// and automatic takeover when a previously reused peer listener exits.
type DynamicLoopbackHTTP struct {
	rebindMu            sync.Mutex
	mu                  sync.Mutex
	baseCtx             context.Context
	currentAddr         string
	actualURL           string
	currentStop         func()
	reused              bool
	pendingAddr         string
	retryCancel         context.CancelFunc
	retryInitialBackoff time.Duration
	retryMaxBackoff     time.Duration
	retryMaxAttempts    int
	drainDelay          time.Duration
	draining            map[string]*drainingListener
	resolveFn           func() string
	closed              bool
}

func newDynamicLoopbackHTTPBase(ctx context.Context) *DynamicLoopbackHTTP {
	return &DynamicLoopbackHTTP{
		baseCtx:             ctx,
		drainDelay:          defaultDrainDelay,
		retryInitialBackoff: defaultRetryInitialBackoff,
		retryMaxBackoff:     defaultRetryMaxBackoff,
		retryMaxAttempts:    defaultRetryMaxAttempts,
		draining:            make(map[string]*drainingListener),
	}
}

// NewDynamicLoopbackHTTP starts an initial loopback HTTP listener on initialAddr
// and returns a manager capable of hot-rebinding to new ports without restarting the process.
func NewDynamicLoopbackHTTP(ctx context.Context, initialAddr string) (*DynamicLoopbackHTTP, error) {
	m := newDynamicLoopbackHTTPBase(ctx)
	if err := m.EnsureAddr(ctx, initialAddr); err != nil {
		m.Close()
		return nil, err
	}
	return m, nil
}

// NewDynamicLoopbackHTTPWithRetry always returns a live manager even if initialAddr is
// temporarily occupied by another process: it attempts an immediate bind and, on failure,
// automatically retries with bounded exponential backoff until the port is released.
func NewDynamicLoopbackHTTPWithRetry(ctx context.Context, initialAddr string) (*DynamicLoopbackHTTP, error) {
	m := newDynamicLoopbackHTTPBase(ctx)
	err := m.EnsureAddr(ctx, initialAddr)
	return m, err
}

// CurrentAddr returns the currently bound loopback host:port (or resolved actual address).
func (m *DynamicLoopbackHTTP) CurrentAddr() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.currentAddr
}

// ActualURL returns the full endpoint URL (http://<host>:<port>/mcp) of the active listener.
func (m *DynamicLoopbackHTTP) ActualURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.actualURL
}

// IsReused reports whether this manager is currently delegating to another healthy
// gemini-local-mcp process on the same port instead of owning the listener itself.
func (m *DynamicLoopbackHTTP) IsReused() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reused
}

// IsBound reports whether a healthy loopback listener (owned or reused) is active.
func (m *DynamicLoopbackHTTP) IsBound() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.currentStop != nil && m.currentAddr != ""
}

func (m *DynamicLoopbackHTTP) stopRetryLocked() {
	if m.retryCancel != nil {
		m.retryCancel()
		m.retryCancel = nil
	}
	m.pendingAddr = ""
}

func (m *DynamicLoopbackHTTP) scheduleRetryLocked(addr string) {
	if m.closed || addr == "" {
		return
	}
	if m.pendingAddr == addr && m.retryCancel != nil {
		return
	}
	m.stopRetryLocked()
	baseCtx := m.baseCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	rctx, cancel := context.WithCancel(baseCtx)
	m.pendingAddr = addr
	m.retryCancel = cancel

	initial := m.retryInitialBackoff
	if initial <= 0 {
		initial = defaultRetryInitialBackoff
	}
	maxBackoff := m.retryMaxBackoff
	if maxBackoff < initial {
		maxBackoff = initial
	}
	maxAttempts := m.retryMaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultRetryMaxAttempts
	}

	go func() {
		defer func() {
			m.mu.Lock()
			if m.pendingAddr == addr {
				m.retryCancel = nil
				m.pendingAddr = ""
			}
			m.mu.Unlock()
			cancel()
		}()

		backoff := initial
		for attempt := 1; attempt <= maxAttempts; attempt++ {
			timer := time.NewTimer(backoff)
			select {
			case <-rctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if err := m.tryBindAddr(rctx, addr, false); err == nil {
				fmt.Fprintf(os.Stderr, "[gemini-local-mcp] recovered loopback bind on %s after %d retry attempt(s)\n", addr, attempt)
				return
			}
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
		fmt.Fprintf(os.Stderr, "[gemini-local-mcp] warning: exhausted %d bind retry attempts for %s\n", maxAttempts, addr)
	}()
}

// EnsureAddr ensures the loopback HTTP server is listening on addr.
// When addr differs from the current address, it binds the new port FIRST so clients
// can connect immediately, then drains and closes the old port after drainDelay.
// If binding fails due to port contention, a bounded exponential-backoff retry loop is started.
func (m *DynamicLoopbackHTTP) EnsureAddr(ctx context.Context, addr string) error {
	return m.tryBindAddr(ctx, addr, true)
}

func (m *DynamicLoopbackHTTP) tryBindAddr(ctx context.Context, addr string, startRetryOnFail bool) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		addr = ResolveHTTPAddr()
	}

	// Serialize concurrent rebind attempts (e.g. StartWatch ticker + pre-turn SyncNow + retry loop)
	// so two callers never race to bind the same new port simultaneously.
	m.rebindMu.Lock()
	defer m.rebindMu.Unlock()

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("dynamic loopback http manager is closed")
	}
	if addr == m.currentAddr && m.currentStop != nil && !m.reused {
		m.stopRetryLocked()
		m.mu.Unlock()
		return nil
	}
	// If the target addr is currently draining from an earlier switch, promote it back immediately!
	if dl, ok := m.draining[addr]; ok {
		delete(m.draining, addr)
		dl.cancel()
		oldAddr := m.currentAddr
		oldStop := m.currentStop
		oldReused := m.reused
		m.currentAddr = addr
		m.actualURL = "http://" + addr + DefaultHTTPPath
		m.currentStop = dl.stop
		m.reused = false
		m.stopRetryLocked()
		if !oldReused {
			m.scheduleDrainLocked(oldAddr, oldStop)
		}
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	bindCtx := m.baseCtx
	if bindCtx == nil {
		bindCtx = ctx
	}
	endpointURL, newStop, newReused, err := startLoopbackHTTPOnly(bindCtx, addr)
	if err != nil {
		m.mu.Lock()
		// If we previously relied on a reused peer on this same address and it is now gone/unhealthy,
		// mark ourselves unbound so watchers/SyncNow will keep retrying.
		if addr == m.currentAddr && m.reused {
			m.currentStop = nil
			m.reused = false
		}
		if startRetryOnFail {
			m.scheduleRetryLocked(addr)
		}
		m.mu.Unlock()
		return err
	}
	boundAddr := strings.TrimPrefix(strings.TrimSuffix(endpointURL, DefaultHTTPPath), "http://")

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		newStop()
		return nil
	}
	oldAddr := m.currentAddr
	oldStop := m.currentStop
	oldReused := m.reused
	m.currentAddr = boundAddr
	m.actualURL = endpointURL
	m.currentStop = newStop
	m.reused = newReused
	m.stopRetryLocked()
	if !oldReused && oldStop != nil && oldAddr != "" && oldAddr != boundAddr {
		m.scheduleDrainLocked(oldAddr, oldStop)
	}
	return nil
}

func (m *DynamicLoopbackHTTP) scheduleDrainLocked(oldAddr string, oldStop func()) {
	if oldStop == nil || oldAddr == "" {
		return
	}
	delay := m.drainDelay
	if delay <= 0 {
		go oldStop()
		return
	}
	dctx, cancel := context.WithCancel(context.Background())
	dl := &drainingListener{addr: oldAddr, stop: oldStop, cancel: cancel}
	m.draining[oldAddr] = dl
	go func() {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-dctx.Done():
			return
		case <-timer.C:
			m.mu.Lock()
			if cur, ok := m.draining[oldAddr]; ok && cur == dl {
				delete(m.draining, oldAddr)
			}
			m.mu.Unlock()
			oldStop()
		}
	}()
}

// StartWatch polls configPath's mtime/size at pollInterval and calls EnsureAddr whenever
// resolveAddr returns a changed loopback address.
func (m *DynamicLoopbackHTTP) StartWatch(ctx context.Context, configPath string, pollInterval time.Duration, resolveAddr func() string) {
	if resolveAddr == nil {
		return
	}
	m.mu.Lock()
	m.resolveFn = resolveAddr
	m.mu.Unlock()

	if pollInterval <= 0 {
		pollInterval = 1500 * time.Millisecond
	}
	var lastMod time.Time
	var lastSize int64 = -1
	if st, err := os.Stat(configPath); err == nil {
		lastMod = st.ModTime()
		lastSize = st.Size()
	}

	go func() {
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				configChanged := false
				if st, err := os.Stat(configPath); err == nil {
					if !st.ModTime().Equal(lastMod) || st.Size() != lastSize {
						lastMod = st.ModTime()
						lastSize = st.Size()
						configChanged = true
					}
				}
				if configChanged {
					if next := strings.TrimSpace(resolveAddr()); next != "" {
						if err := m.EnsureAddr(ctx, next); err != nil {
							fmt.Fprintf(os.Stderr, "[gemini-local-mcp] warning: hot-rebind to %s failed: %v\n", next, err)
						}
					}
					continue
				}
				// Even when config.json did not change, periodically check if a reused peer
				// listener exited so we can immediately take over ownership of the port.
				if m.IsReused() {
					if next := strings.TrimSpace(resolveAddr()); next != "" {
						_ = m.EnsureAddr(ctx, next)
					}
				}
			}
		}
	}()
}

// SyncNow immediately queries the configured resolveFn and rebinds if the port changed.
func (m *DynamicLoopbackHTTP) SyncNow(ctx context.Context) {
	m.mu.Lock()
	fn := m.resolveFn
	m.mu.Unlock()
	if fn == nil {
		return
	}
	if next := strings.TrimSpace(fn()); next != "" {
		if err := m.EnsureAddr(ctx, next); err != nil {
			fmt.Fprintf(os.Stderr, "[gemini-local-mcp] warning: pre-turn hot-rebind to %s failed: %v\n", next, err)
		}
	}
}

// Close shuts down the active listener, all draining listeners, and cleans up background shell tasks.
func (m *DynamicLoopbackHTTP) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	m.stopRetryLocked()
	curStop := m.currentStop
	m.currentStop = nil
	m.reused = false
	draining := make([]*drainingListener, 0, len(m.draining))
	for k, dl := range m.draining {
		draining = append(draining, dl)
		delete(m.draining, k)
	}
	m.mu.Unlock()

	DefaultTaskManager().CleanupAll()
	if curStop != nil {
		curStop()
	}
	for _, dl := range draining {
		dl.cancel()
		dl.stop()
	}
}

// ServeHTTP runs the Streamable HTTP MCP server in the foreground until ctx is cancelled.
func ServeHTTP(ctx context.Context, addr string) error {
	_, stop, reused, err := StartLoopbackHTTP(ctx, addr)
	if err != nil {
		return err
	}
	defer stop()
	if reused {
		return errors.New("another gemini-local-mcp HTTP instance is already running on " + addr)
	}
	<-ctx.Done()
	return nil
}
