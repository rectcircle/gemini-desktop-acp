package mcpserver

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStartLoopbackHTTPAndReuse(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	url1, stop1, reused1, err := StartLoopbackHTTP(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("StartLoopbackHTTP: %v", err)
	}
	defer stop1()
	if reused1 {
		t.Fatalf("expected reused=false on first start")
	}

	// Second start on the same bound host:port should reuse cleanly.
	addr := strings.TrimSuffix(strings.TrimPrefix(url1, "http://"), DefaultHTTPPath)
	url2, stop2, reused2, err := StartLoopbackHTTP(ctx, addr)
	if err != nil {
		t.Fatalf("StartLoopbackHTTP reuse: %v", err)
	}
	defer stop2()
	if !reused2 || url2 != url1 {
		t.Fatalf("expected reused=true url=%q, got reused=%v url=%q", url1, reused2, url2)
	}

	// Verify real MCP Streamable HTTP client can initialize and list all 7 tools.
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   url1,
		HTTPClient: http.DefaultClient,
	}, nil)
	if err != nil {
		t.Fatalf("MCP HTTP connect: %v", err)
	}
	defer session.Close()

	res, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) != 8 {
		t.Fatalf("expected 8 tools over Streamable HTTP, got %d", len(res.Tools))
	}
}

func TestStartLoopbackHTTPRejectsNonLoopback(t *testing.T) {
	ctx := context.Background()
	if _, _, _, err := StartLoopbackHTTP(ctx, "0.0.0.0:47321"); err == nil {
		t.Fatalf("expected error for non-loopback bind address 0.0.0.0")
	}
}

func TestDynamicLoopbackHTTPHotRebindAndDrain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr, err := NewDynamicLoopbackHTTP(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("NewDynamicLoopbackHTTP: %v", err)
	}
	defer mgr.Close()
	mgr.drainDelay = 150 * time.Millisecond

	oldAddr := mgr.CurrentAddr()
	if !probeHealthyLoopback(oldAddr) {
		t.Fatalf("expected initial addr %s to be healthy", oldAddr)
	}

	// Hot-rebind to a new ephemeral port.
	if err := mgr.EnsureAddr(ctx, "127.0.0.1:0"); err != nil {
		t.Fatalf("EnsureAddr hot-rebind: %v", err)
	}
	newAddr := mgr.CurrentAddr()
	if newAddr == oldAddr {
		t.Fatalf("expected new bound address distinct from %s", oldAddr)
	}

	// During the drain window, BOTH new and old ports must respond to /healthz.
	if !probeHealthyLoopback(newAddr) {
		t.Fatalf("expected new addr %s to be healthy immediately after rebind", newAddr)
	}
	if !probeHealthyLoopback(oldAddr) {
		t.Fatalf("expected old addr %s to stay healthy during drain window", oldAddr)
	}

	// After drainDelay elapses, old port must be shut down while new port stays healthy.
	time.Sleep(350 * time.Millisecond)
	if probeHealthyLoopback(oldAddr) {
		t.Fatalf("expected old addr %s to be closed after drain delay", oldAddr)
	}
	if !probeHealthyLoopback(newAddr) {
		t.Fatalf("expected new addr %s to remain healthy after old port drains", newAddr)
	}
}

func TestDynamicLoopbackHTTPWatchConfig(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr, err := NewDynamicLoopbackHTTP(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("NewDynamicLoopbackHTTP: %v", err)
	}
	defer mgr.Close()
	mgr.drainDelay = 50 * time.Millisecond

	oldAddr := mgr.CurrentAddr()
	cfgFile := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgFile, []byte(`{"mcp_http_addr":"`+oldAddr+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	nextAddr := oldAddr
	mgr.StartWatch(ctx, cfgFile, 30*time.Millisecond, func() string { return nextAddr })

	// Mutate config file and target address; watcher should hot-rebind automatically.
	nextAddr = "127.0.0.1:0"
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(cfgFile, []byte(`{"mcp_http_addr":"127.0.0.1:0","v":2}`), 0o600); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mgr.CurrentAddr() != oldAddr && probeHealthyLoopback(mgr.CurrentAddr()) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("expected StartWatch to hot-rebind from %s, still on %s", oldAddr, mgr.CurrentAddr())
}
