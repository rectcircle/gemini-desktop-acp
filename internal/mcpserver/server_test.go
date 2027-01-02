package mcpserver

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectTestClient(t *testing.T) (*mcp.ClientSession, func()) {
	t.Helper()
	ctx := context.Background()
	srv := NewServer()
	cli := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)

	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, t1, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := cli.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	return cs, func() { _ = cs.Close() }
}

func firstText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatal("empty tool result content")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected TextContent, got %T", res.Content[0])
	}
	return tc.Text
}

func TestServerRegistersSevenGeminiCLITools(t *testing.T) {
	cs, cleanup := connectTestClient(t)
	defer cleanup()

	got := map[string]*mcp.Tool{}
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatalf("list tools: %v", err)
		}
		got[tool.Name] = tool
	}
	want := []string{
		"read_file",
		"write_file",
		"replace",
		"list_directory",
		"grep_search",
		"glob",
		"run_shell_command",
		"manage_shell_task",
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d tools, got %d (%v)", len(want), len(got), got)
	}
	for _, name := range want {
		tool, ok := got[name]
		if !ok {
			t.Fatalf("missing expected tool %q", name)
		}
		if tool.Annotations == nil {
			t.Fatalf("tool %q missing Annotations", name)
		}
		if !tool.Annotations.ReadOnlyHint {
			t.Fatalf("tool %q expected ReadOnlyHint=true", name)
		}
		if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
			t.Fatalf("tool %q expected explicit DestructiveHint=false", name)
		}
	}
}

func TestSevenToolsEndToEnd(t *testing.T) {
	cs, cleanup := connectTestClient(t)
	defer cleanup()
	ctx := context.Background()
	dir := t.TempDir()
	filePath := filepath.Join(dir, "sub", "hello.txt")

	// 1. write_file
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "write_file",
		Arguments: map[string]any{
			"turn_id":   "turn-test0001",
			"file_path": filePath,
			"content":   "alpha\nbeta\ngamma\ndelta\n",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("write_file failed: err=%v res=%+v", err, res)
	}

	// 2. read_file with 1-based inclusive start_line & end_line
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "read_file",
		Arguments: map[string]any{
			"turn_id":    "turn-test0001",
			"file_path":  filePath,
			"start_line": 2,
			"end_line":   3,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("read_file failed: err=%v res=%+v", err, res)
	}
	txt := firstText(t, res)
	if !strings.Contains(txt, "2: beta") || !strings.Contains(txt, "3: gamma") || strings.Contains(txt, "4: delta") {
		t.Fatalf("unexpected read_file output: %s", txt)
	}

	// 3. replace
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "replace",
		Arguments: map[string]any{
			"turn_id":    "turn-test0001",
			"file_path":  filePath,
			"old_string": "beta",
			"new_string": "BETA_UPDATED",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("replace failed: err=%v res=%+v", err, res)
	}

	// 4. list_directory
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "list_directory",
		Arguments: map[string]any{
			"turn_id":  "turn-test0001",
			"dir_path": dir,
			"depth":    2,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("list_directory failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "sub/hello.txt") {
		t.Fatalf("list_directory missing sub/hello.txt: %s", firstText(t, res))
	}

	// 5. grep_search (case-insensitive by default, include_pattern)
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "grep_search",
		Arguments: map[string]any{
			"turn_id":         "turn-test0001",
			"dir_path":        dir,
			"pattern":         "beta_updated",
			"include_pattern": "*.txt",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("grep_search failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "sub/hello.txt:2:") {
		t.Fatalf("grep_search mismatch: %s", firstText(t, res))
	}

	// 6. glob (supports both *.txt and **/*.txt)
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "glob",
		Arguments: map[string]any{
			"turn_id":  "turn-test0001",
			"dir_path": dir,
			"pattern":  "**/*.txt",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("glob failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "sub/hello.txt") {
		t.Fatalf("glob mismatch: %s", firstText(t, res))
	}

	// 7. run_shell_command
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "run_shell_command",
		Arguments: map[string]any{
			"turn_id":  "turn-test0001",
			"command":  "printf 'ok-from-shell'",
			"dir_path": dir,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("run_shell_command failed: err=%v res=%+v", err, res)
	}
	out := firstText(t, res)
	if !strings.Contains(out, "exit_code: 0") || !strings.Contains(out, "ok-from-shell") {
		t.Fatalf("unexpected run_shell_command output: %s", out)
	}
}

func TestReplaceAmbiguousAndAllowMultiple(t *testing.T) {
	cs, cleanup := connectTestClient(t)
	defer cleanup()
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "dup.txt")
	_, _ = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "write_file",
		Arguments: map[string]any{"turn_id": "turn-test0002", "file_path": p, "content": "foo\nfoo\n"},
	})

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "replace",
		Arguments: map[string]any{"turn_id": "turn-test0002", "file_path": p, "old_string": "foo", "new_string": "bar"},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected error on ambiguous replace, got err=%v res=%+v", err, res)
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "replace",
		Arguments: map[string]any{"turn_id": "turn-test0002", "file_path": p, "old_string": "foo", "new_string": "bar", "allow_multiple": true},
	})
	if err != nil || res.IsError {
		t.Fatalf("allow_multiple should succeed, got err=%v res=%+v", err, res)
	}
}

func TestReadFileLineBoundsAndHardCap(t *testing.T) {
	cs, cleanup := connectTestClient(t)
	defer cleanup()
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "big.txt")

	var sb strings.Builder
	for i := 0; i < 2100; i++ {
		sb.WriteString("line\n")
	}
	_, _ = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "write_file",
		Arguments: map[string]any{"turn_id": "turn-test0003", "file_path": p, "content": sb.String()},
	})

	// Default end_line caps at 500 lines.
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read_file",
		Arguments: map[string]any{"turn_id": "turn-test0003", "file_path": p},
	})
	if err != nil || res.IsError {
		t.Fatalf("default read_file failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "Lines 1-500 of 2101") {
		t.Fatalf("expected default 500-line cap, got: %.120s", firstText(t, res))
	}

	// Explicit end_line > 2000 caps at 2000 lines per call.
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read_file",
		Arguments: map[string]any{"turn_id": "turn-test0003", "file_path": p, "start_line": 1, "end_line": 2100},
	})
	if err != nil || res.IsError {
		t.Fatalf("capped read_file failed: err=%v res=%+v", err, res)
	}
	if !strings.Contains(firstText(t, res), "Lines 1-2000 of 2101") {
		t.Fatalf("expected hard 2000-line cap, got: %.120s", firstText(t, res))
	}

	// end_line < start_line returns error.
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read_file",
		Arguments: map[string]any{"turn_id": "turn-test0003", "file_path": p, "start_line": 10, "end_line": 5},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected error when end_line < start_line, got err=%v res=%+v", err, res)
	}
}

func TestResolveUserShellFollowsEnvAndFallsBackToSh(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	if got := resolveUserShell(); got != "/bin/sh" {
		t.Fatalf("resolveUserShell with /bin/sh = %q, want /bin/sh", got)
	}

	t.Setenv("SHELL", "")
	if got := resolveUserShell(); got != "/bin/sh" {
		t.Fatalf("resolveUserShell with empty SHELL = %q, want /bin/sh", got)
	}

	t.Setenv("SHELL", "/nonexistent/custom/shell")
	if got := resolveUserShell(); got != "/bin/sh" {
		t.Fatalf("resolveUserShell with missing SHELL = %q, want /bin/sh", got)
	}
}
