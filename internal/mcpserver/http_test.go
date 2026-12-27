package mcpserver

import (
	"context"
	"net/http"
	"strings"
	"testing"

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
