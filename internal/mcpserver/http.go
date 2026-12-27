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

	stopFn := func() {
		DefaultTaskManager().CleanupAll()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}
	go func() {
		<-ctx.Done()
		stopFn()
	}()

	return "http://" + actualAddr + DefaultHTTPPath, stopFn, false, nil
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
