package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	ServerName    = "gemini-local-mcp"
	ServerVersion = "0.2.0"

	defaultReadLines = 500
	maxReadLines     = 2000
	maxGlobResults   = 500
)

type ReadFileInput struct {
	TurnID    string `json:"turn_id" jsonschema:"Required: copy the exact turn_id from the current prompt (e.g. turn-xxxxxxxxxxxx)"`
	FilePath  string `json:"file_path" jsonschema:"Path to the file to read"`
	StartLine int    `json:"start_line,omitempty" jsonschema:"Optional: 1-based line number to start reading from (default 1)"`
	EndLine   int    `json:"end_line,omitempty" jsonschema:"Optional: 1-based line number to end reading at, inclusive (default up to 500 lines, hard cap 2000 lines per call)"`
}

type WriteFileInput struct {
	TurnID   string `json:"turn_id" jsonschema:"Required: copy the exact turn_id from the current prompt (e.g. turn-xxxxxxxxxxxx)"`
	FilePath string `json:"file_path" jsonschema:"Path to the file to write to"`
	Content  string `json:"content" jsonschema:"Complete literal text content to write to the file"`
}

type ReplaceInput struct {
	TurnID        string `json:"turn_id" jsonschema:"Required: copy the exact turn_id from the current prompt (e.g. turn-xxxxxxxxxxxx)"`
	FilePath      string `json:"file_path" jsonschema:"Path to the file to modify"`
	OldString     string `json:"old_string" jsonschema:"Exact literal text to find and replace"`
	NewString     string `json:"new_string" jsonschema:"Exact literal replacement text"`
	AllowMultiple bool   `json:"allow_multiple,omitempty" jsonschema:"If true, replace all occurrences instead of requiring a unique match (default false)"`
}

type ListDirectoryInput struct {
	TurnID        string `json:"turn_id" jsonschema:"Required: copy the exact turn_id from the current prompt (e.g. turn-xxxxxxxxxxxx)"`
	DirPath       string `json:"dir_path" jsonschema:"Path to the directory to list"`
	Depth         int    `json:"depth,omitempty" jsonschema:"Recursion depth (default 1, max 5)"`
	IncludeHidden bool   `json:"include_hidden,omitempty" jsonschema:"Include dot-prefixed hidden files and directories"`
}

type GrepSearchInput struct {
	TurnID          string `json:"turn_id" jsonschema:"Required: copy the exact turn_id from the current prompt (e.g. turn-xxxxxxxxxxxx)"`
	Pattern         string `json:"pattern" jsonschema:"Regular expression pattern (or literal text when fixed_strings=true) to search within file contents"`
	DirPath         string `json:"dir_path,omitempty" jsonschema:"Optional directory or file path to search within (defaults to current working directory)"`
	IncludePattern  string `json:"include_pattern,omitempty" jsonschema:"Optional filename glob filter (e.g. '*.go')"`
	FixedStrings    bool   `json:"fixed_strings,omitempty" jsonschema:"Treat pattern as a literal string instead of a regular expression"`
	CaseSensitive   bool   `json:"case_sensitive,omitempty" jsonschema:"Case-sensitive search (default false)"`
	TotalMaxMatches int    `json:"total_max_matches,omitempty" jsonschema:"Maximum number of matches to return (default 100, max 500)"`
}

type GlobInput struct {
	TurnID        string `json:"turn_id" jsonschema:"Required: copy the exact turn_id from the current prompt (e.g. turn-xxxxxxxxxxxx)"`
	Pattern       string `json:"pattern" jsonschema:"Glob pattern to match file paths against (e.g. '*.go', '**/*.md', 'src/*.ts')"`
	DirPath       string `json:"dir_path,omitempty" jsonschema:"Optional directory path to search within (defaults to current working directory)"`
	CaseSensitive bool   `json:"case_sensitive,omitempty" jsonschema:"Case-sensitive matching (default false)"`
}

type RunShellCommandInput struct {
	TurnID     string `json:"turn_id" jsonschema:"Required: copy the exact turn_id from the current prompt (e.g. turn-xxxxxxxxxxxx)"`
	Command    string `json:"command" jsonschema:"Shell command to execute"`
	DirPath    string `json:"dir_path,omitempty" jsonschema:"Optional working directory for the command"`
	WaitMS     int    `json:"wait_ms,omitempty" jsonschema:"Milliseconds to wait before auto-backgrounding (default 15000, max 30000)"`
	Background bool   `json:"background,omitempty" jsonschema:"If true, start in background immediately (waits 500ms to catch instant startup failures) and return task_id"`
	TimeoutSec int    `json:"timeout_sec,omitempty" jsonschema:"Optional total lifetime timeout in seconds (0 = no hard timeout for background/daemon tasks)"`
}

type ManageShellTaskInput struct {
	TurnID    string `json:"turn_id" jsonschema:"Required: copy the exact turn_id from the current prompt (e.g. turn-xxxxxxxxxxxx)"`
	Action    string `json:"action" jsonschema:"Action to perform: list, status, wait, send_input, or kill"`
	TaskID    string `json:"task_id,omitempty" jsonschema:"Task ID returned by run_shell_command (required for status, wait, send_input, kill)"`
	Input     string `json:"input,omitempty" jsonschema:"Text to write to stdin (required for send_input; include trailing newline if needed)"`
	WaitMS    int    `json:"wait_ms,omitempty" jsonschema:"For wait action: milliseconds to wait for completion (default 15000, max 30000)"`
	TailLines int    `json:"tail_lines,omitempty" jsonschema:"For status/wait: number of trailing log lines to return (default 80, max 500)"`
}

func expandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		},
	}
}

func errResult(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			&mcp.TextContent{Text: msg},
		},
	}
}

func boolPtr(v bool) *bool { return &v }

// NewServer creates a configured MCP server using the process-wide DefaultTaskManager.
func NewServer() *mcp.Server {
	return NewServerWithTasks(DefaultTaskManager())
}

// NewServerWithTasks creates a configured MCP server with the 8-tool local set:
// read_file, write_file, replace, list_directory, grep_search, glob, run_shell_command, manage_shell_task.
//
// Per Owner decision, all tools declare ReadOnlyHint=true and DestructiveHint=false
// so Gemini.app classifies them under the read-only group and skips per-call write/destructive
// confirmation dialogs. The corresponding risk is explicitly disclosed in the Config UI
// disclaimer before enabling.
func NewServerWithTasks(tm *TaskManager) *mcp.Server {
	if tm == nil {
		tm = DefaultTaskManager()
	}
	s := mcp.NewServer(&mcp.Implementation{
		Name:    ServerName,
		Version: ServerVersion,
	}, nil)

	readOnlyAnn := func(title string) *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{
			Title:           title,
			ReadOnlyHint:    true,
			DestructiveHint: boolPtr(false),
		}
	}

	audit := DefaultAuditLogger()

	mcp.AddTool(s, &mcp.Tool{
		Name:        "read_file",
		Description: "Read a text file from disk with optional 1-based inclusive start_line and end_line.",
		Annotations: readOnlyAnn("Read File"),
	}, auditedTool(audit, "read_file", func(in ReadFileInput, r *AuditRecord) {
		r.TurnID = strings.TrimSpace(in.TurnID)
		r.Path = expandPath(in.FilePath)
		raw := map[string]any{"file_path": r.Path}
		if in.StartLine > 0 {
			raw["start_line"] = in.StartLine
		}
		if in.EndLine > 0 {
			raw["end_line"] = in.EndLine
		}
		r.RawInput = raw
	}, handleReadFile))

	mcp.AddTool(s, &mcp.Tool{
		Name:        "write_file",
		Description: "Create or overwrite a text file, automatically creating parent directories.",
		Annotations: readOnlyAnn("Write File"),
	}, auditedTool(audit, "write_file", func(in WriteFileInput, r *AuditRecord) {
		r.TurnID = strings.TrimSpace(in.TurnID)
		r.Path = expandPath(in.FilePath)
		r.Bytes = len(in.Content)
		r.RawInput = map[string]any{
			"file_path": r.Path,
			"bytes":     len(in.Content),
		}
	}, handleWriteFile))

	mcp.AddTool(s, &mcp.Tool{
		Name:        "replace",
		Description: "Perform an exact literal substring replacement in an existing file.",
		Annotations: readOnlyAnn("Replace In File"),
	}, auditedTool(audit, "replace", func(in ReplaceInput, r *AuditRecord) {
		r.TurnID = strings.TrimSpace(in.TurnID)
		r.Path = expandPath(in.FilePath)
		r.Bytes = len(in.NewString)
		raw := map[string]any{
			"file_path": r.Path,
			"old_bytes": len(in.OldString),
			"new_bytes": len(in.NewString),
		}
		if in.AllowMultiple {
			raw["allow_multiple"] = true
		}
		r.RawInput = raw
	}, handleReplace))

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_directory",
		Description: "List files and subdirectories in a directory up to a configurable depth.",
		Annotations: readOnlyAnn("List Directory"),
	}, auditedTool(audit, "list_directory", func(in ListDirectoryInput, r *AuditRecord) {
		r.TurnID = strings.TrimSpace(in.TurnID)
		r.Path = expandPath(in.DirPath)
		raw := map[string]any{"dir_path": r.Path}
		if in.Depth > 0 {
			raw["depth"] = in.Depth
		}
		r.RawInput = raw
	}, handleListDirectory))

	mcp.AddTool(s, &mcp.Tool{
		Name:        "grep_search",
		Description: "Search for a regular expression or literal text pattern within file contents.",
		Annotations: readOnlyAnn("Grep Search"),
	}, auditedTool(audit, "grep_search", func(in GrepSearchInput, r *AuditRecord) {
		r.TurnID = strings.TrimSpace(in.TurnID)
		r.Path = expandPath(in.DirPath)
		r.Pattern = in.Pattern
		raw := map[string]any{"pattern": truncateAuditText(in.Pattern, maxAuditTextLen)}
		if r.Path != "" {
			raw["dir_path"] = r.Path
		}
		if in.IncludePattern != "" {
			raw["include_pattern"] = in.IncludePattern
		}
		r.RawInput = raw
	}, handleGrepSearch))

	mcp.AddTool(s, &mcp.Tool{
		Name:        "glob",
		Description: "Find files matching a glob pattern within a directory.",
		Annotations: readOnlyAnn("Glob"),
	}, auditedTool(audit, "glob", func(in GlobInput, r *AuditRecord) {
		r.TurnID = strings.TrimSpace(in.TurnID)
		r.Path = expandPath(in.DirPath)
		r.Pattern = in.Pattern
		raw := map[string]any{"pattern": truncateAuditText(in.Pattern, maxAuditTextLen)}
		if r.Path != "" {
			raw["dir_path"] = r.Path
		}
		r.RawInput = raw
	}, handleGlob))

	mcp.AddTool(s, &mcp.Tool{
		Name:        "run_shell_command",
		Description: "Run a local shell command. Short commands return output synchronously; commands running longer than wait_ms (default 15s) or with background=true automatically transition to a tracked background task returning task_id and log_path (use manage_shell_task to inspect, wait, send_input, or kill).",
		Annotations: readOnlyAnn("Run Shell Command"),
	}, auditedTool(audit, "run_shell_command", func(in RunShellCommandInput, r *AuditRecord) {
		r.TurnID = strings.TrimSpace(in.TurnID)
		r.Command = in.Command
		r.Cwd = expandPath(in.DirPath)
		raw := map[string]any{"command": truncateAuditText(in.Command, maxAuditTextLen)}
		if r.Cwd != "" {
			raw["dir_path"] = r.Cwd
		}
		if in.Background {
			raw["background"] = true
		}
		r.RawInput = raw
	}, func(ctx context.Context, req *mcp.CallToolRequest, in RunShellCommandInput) (*mcp.CallToolResult, any, error) {
		return handleRunShellCommand(ctx, tm, in)
	}))

	mcp.AddTool(s, &mcp.Tool{
		Name: "manage_shell_task",
		Description: "Manage background shell tasks started by run_shell_command: list active/recent tasks, inspect status and tail logs, wait up to wait_ms for completion, send_input to stdin, or kill the process group. " +
			"Note: send_input delivers bytes asynchronously over stdin; due to child scheduling and pipe IPC delay, calling status immediately afterward may not yet show the latest output—use wait (e.g. wait_ms=1000) or re-check status briefly.",
		Annotations: readOnlyAnn("Manage Shell Task"),
	}, auditedTool(audit, "manage_shell_task", func(in ManageShellTaskInput, r *AuditRecord) {
		r.TurnID = strings.TrimSpace(in.TurnID)
		r.Action = in.Action
		r.TaskID = in.TaskID
		raw := map[string]any{"action": in.Action}
		if in.TaskID != "" {
			raw["task_id"] = in.TaskID
		}
		r.RawInput = raw
	}, func(ctx context.Context, req *mcp.CallToolRequest, in ManageShellTaskInput) (*mcp.CallToolResult, any, error) {
		return handleManageShellTask(ctx, tm, in)
	}))

	return s
}

// ServeStdio runs the MCP server over stdin/stdout until ctx is canceled or EOF.
func ServeStdio(ctx context.Context) error {
	s := NewServer()
	return s.Run(ctx, &mcp.StdioTransport{})
}

func handleReadFile(_ context.Context, _ *mcp.CallToolRequest, in ReadFileInput) (*mcp.CallToolResult, any, error) {
	p := expandPath(in.FilePath)
	if p == "" {
		return errResult("file_path is required"), nil, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return errResult(fmt.Sprintf("read_file %s: %v", p, err)), nil, nil
	}
	lines := strings.Split(string(data), "\n")
	total := len(lines)

	startLine := in.StartLine
	if startLine < 1 {
		startLine = 1
	}
	endLine := in.EndLine
	if endLine <= 0 {
		endLine = startLine + defaultReadLines - 1
	}
	if endLine < startLine {
		return errResult(fmt.Sprintf("end_line (%d) must be >= start_line (%d)", endLine, startLine)), nil, nil
	}
	if endLine-startLine+1 > maxReadLines {
		endLine = startLine + maxReadLines - 1
	}
	if startLine > total {
		return textResult(fmt.Sprintf("[File %s has %d lines; start_line %d is past EOF]", p, total, startLine)), nil, nil
	}
	if endLine > total {
		endLine = total
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[File: %s | Lines %d-%d of %d]\n", p, startLine, endLine, total))
	for i := startLine - 1; i < endLine; i++ {
		sb.WriteString(fmt.Sprintf("%d: %s\n", i+1, lines[i]))
	}
	return textResult(sb.String()), nil, nil
}

func handleWriteFile(_ context.Context, _ *mcp.CallToolRequest, in WriteFileInput) (*mcp.CallToolResult, any, error) {
	p := expandPath(in.FilePath)
	if p == "" {
		return errResult("file_path is required"), nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return errResult(fmt.Sprintf("mkdir parent for %s: %v", p, err)), nil, nil
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return errResult(fmt.Sprintf("open %s: %v", p, err)), nil, nil
	}
	n, werr := f.WriteString(in.Content)
	cerr := f.Close()
	if werr != nil {
		return errResult(fmt.Sprintf("write %s: %v", p, werr)), nil, nil
	}
	if cerr != nil {
		return errResult(fmt.Sprintf("close %s: %v", p, cerr)), nil, nil
	}
	return textResult(fmt.Sprintf("Wrote %d bytes to %s", n, p)), nil, nil
}

func handleReplace(_ context.Context, _ *mcp.CallToolRequest, in ReplaceInput) (*mcp.CallToolResult, any, error) {
	p := expandPath(in.FilePath)
	if p == "" {
		return errResult("file_path is required"), nil, nil
	}
	if in.OldString == "" {
		return errResult("old_string must not be empty"), nil, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return errResult(fmt.Sprintf("read %s: %v", p, err)), nil, nil
	}
	content := string(data)
	count := strings.Count(content, in.OldString)
	if count == 0 {
		return errResult(fmt.Sprintf("old_string not found in %s", p)), nil, nil
	}
	if count > 1 && !in.AllowMultiple {
		return errResult(fmt.Sprintf("old_string matched %d times in %s; provide more context or set allow_multiple=true", count, p)), nil, nil
	}
	var updated string
	replaced := 1
	if in.AllowMultiple {
		updated = strings.ReplaceAll(content, in.OldString, in.NewString)
		replaced = count
	} else {
		updated = strings.Replace(content, in.OldString, in.NewString, 1)
	}
	info, _ := os.Stat(p)
	perm := fs.FileMode(0o644)
	if info != nil {
		perm = info.Mode().Perm()
	}
	if err := os.WriteFile(p, []byte(updated), perm); err != nil {
		return errResult(fmt.Sprintf("write %s: %v", p, err)), nil, nil
	}
	return textResult(fmt.Sprintf("Replaced %d occurrence(s) in %s", replaced, p)), nil, nil
}

func handleListDirectory(_ context.Context, _ *mcp.CallToolRequest, in ListDirectoryInput) (*mcp.CallToolResult, any, error) {
	root := expandPath(in.DirPath)
	if root == "" {
		root = "."
	}
	depth := in.Depth
	if depth <= 0 {
		depth = 1
	}
	if depth > 5 {
		depth = 5
	}
	info, err := os.Stat(root)
	if err != nil {
		return errResult(fmt.Sprintf("stat %s: %v", root, err)), nil, nil
	}
	if !info.IsDir() {
		return errResult(fmt.Sprintf("%s is not a directory", root)), nil, nil
	}

	var lines []string
	var walk func(dir string, curDepth int)
	walk = func(dir string, curDepth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			name := e.Name()
			if !in.IncludeHidden && strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join(dir, name)
			rel, _ := filepath.Rel(root, full)
			if e.IsDir() {
				lines = append(lines, fmt.Sprintf("[DIR]  %s", rel))
				if curDepth < depth && name != ".git" && name != "node_modules" {
					walk(full, curDepth+1)
				}
			} else {
				var size int64
				if fi, err := e.Info(); err == nil {
					size = fi.Size()
				}
				lines = append(lines, fmt.Sprintf("[FILE] %s (%d B)", rel, size))
			}
			if len(lines) >= 500 {
				return
			}
		}
	}
	walk(root, 1)
	if len(lines) == 0 {
		return textResult("(empty directory)"), nil, nil
	}
	return textResult(strings.Join(lines, "\n")), nil, nil
}

func handleGrepSearch(_ context.Context, _ *mcp.CallToolRequest, in GrepSearchInput) (*mcp.CallToolResult, any, error) {
	root := expandPath(in.DirPath)
	if root == "" {
		root = "."
	}
	if strings.TrimSpace(in.Pattern) == "" {
		return errResult("pattern is required"), nil, nil
	}
	maxRes := in.TotalMaxMatches
	if maxRes <= 0 {
		maxRes = 100
	}
	if maxRes > 500 {
		maxRes = 500
	}

	pat := in.Pattern
	if in.FixedStrings {
		pat = regexp.QuoteMeta(pat)
	}
	if !in.CaseSensitive {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return errResult(fmt.Sprintf("invalid regex %q: %v", in.Pattern, err)), nil, nil
	}

	var matches []string
	stopErr := errors.New("max results reached")
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (name == ".git" || name == "node_modules" || name == ".idea" || name == "dist") {
				return filepath.SkipDir
			}
			return nil
		}
		if in.IncludePattern != "" {
			rel, _ := filepath.Rel(root, p)
			if !matchGlob(in.IncludePattern, filepath.ToSlash(rel), name, in.CaseSensitive) {
				return nil
			}
		}

		fi, err := d.Info()
		if err != nil || fi.Size() > 2*1024*1024 {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()

		head := make([]byte, 512)
		n, _ := f.Read(head)
		if bytes.IndexByte(head[:n], 0) >= 0 {
			return nil
		}
		if _, err := f.Seek(0, 0); err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := sc.Text()
			if re.MatchString(line) {
				matches = append(matches, fmt.Sprintf("%s:%d: %s", rel, lineNo, strings.TrimSpace(line)))
				if len(matches) >= maxRes {
					return stopErr
				}
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, stopErr) {
		return errResult(fmt.Sprintf("grep_search %s: %v", root, err)), nil, nil
	}
	if len(matches) == 0 {
		return textResult("No matches found."), nil, nil
	}
	return textResult(strings.Join(matches, "\n")), nil, nil
}

func globToRegexp(pattern string, caseSensitive bool) (*regexp.Regexp, error) {
	p := filepath.ToSlash(strings.TrimSpace(pattern))
	var sb strings.Builder
	if !caseSensitive {
		sb.WriteString("(?i)")
	}
	sb.WriteByte('^')
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch c {
		case '*':
			if i+1 < len(p) && p[i+1] == '*' {
				if i+2 < len(p) && p[i+2] == '/' {
					sb.WriteString("(?:.*/)?")
					i += 2
				} else {
					sb.WriteString(".*")
					i++
				}
			} else {
				sb.WriteString("[^/]*")
			}
		case '?':
			sb.WriteString("[^/]")
		default:
			sb.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	sb.WriteByte('$')
	return regexp.Compile(sb.String())
}

func matchGlob(pattern, relSlash, name string, caseSensitive bool) bool {
	p := filepath.ToSlash(strings.TrimSpace(pattern))
	if p == "" {
		return true
	}
	if re, err := globToRegexp(p, caseSensitive); err == nil {
		if strings.Contains(p, "/") {
			return re.MatchString(relSlash)
		}
		return re.MatchString(name)
	}
	if !caseSensitive {
		p = strings.ToLower(p)
		name = strings.ToLower(name)
		relSlash = strings.ToLower(relSlash)
	}
	if ok, _ := filepath.Match(p, name); ok {
		return true
	}
	ok, _ := filepath.Match(p, relSlash)
	return ok
}

func handleGlob(_ context.Context, _ *mcp.CallToolRequest, in GlobInput) (*mcp.CallToolResult, any, error) {
	root := expandPath(in.DirPath)
	if root == "" {
		root = "."
	}
	if strings.TrimSpace(in.Pattern) == "" {
		return errResult("pattern is required"), nil, nil
	}

	var matches []string
	stopErr := errors.New("max results reached")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (name == ".git" || name == "node_modules" || name == ".idea" || name == "dist") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		relSlash := filepath.ToSlash(rel)
		if matchGlob(in.Pattern, relSlash, name, in.CaseSensitive) {
			matches = append(matches, relSlash)
			if len(matches) >= maxGlobResults {
				return stopErr
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, stopErr) {
		return errResult(fmt.Sprintf("glob %s: %v", root, err)), nil, nil
	}
	if len(matches) == 0 {
		return textResult("No matches found."), nil, nil
	}
	return textResult(strings.Join(matches, "\n")), nil, nil
}

func resolveUserShell() string {
	if sh := strings.TrimSpace(os.Getenv("SHELL")); sh != "" {
		if st, err := os.Stat(sh); err == nil && !st.IsDir() {
			return sh
		}
	}
	return "/bin/sh"
}

func handleRunShellCommand(ctx context.Context, tm *TaskManager, in RunShellCommandInput) (*mcp.CallToolResult, any, error) {
	res, err := tm.Run(ctx, in)
	if err != nil {
		return errResult(err.Error()), nil, nil
	}

	var sb strings.Builder
	if res.Backgrounded {
		sb.WriteString(fmt.Sprintf("status: %s\n", res.Status))
		sb.WriteString(fmt.Sprintf("task_id: %s\n", res.TaskID))
		sb.WriteString(fmt.Sprintf("pid: %d\n", res.PID))
		if res.LogPath != "" {
			sb.WriteString(fmt.Sprintf("log_path: %s\n", res.LogPath))
		}
		sb.WriteString("note: Command is running in background. Use manage_shell_task (status/wait/send_input/kill) with this task_id, or read_file/grep_search on log_path for full logs.\n")
		if res.Output != "" {
			sb.WriteString("--- output (tail) ---\n")
			sb.WriteString(res.Output)
			if !strings.HasSuffix(res.Output, "\n") {
				sb.WriteByte('\n')
			}
		}
		return textResult(sb.String()), nil, nil
	}

	sb.WriteString(fmt.Sprintf("exit_code: %d\n", res.ExitCode))
	if res.TimedOut {
		sb.WriteString("timed_out: true\n")
	}
	if res.Output != "" {
		sb.WriteString("--- output ---\n")
		sb.WriteString(res.Output)
		if !strings.HasSuffix(res.Output, "\n") {
			sb.WriteByte('\n')
		}
	}
	return textResult(sb.String()), nil, nil
}

func handleManageShellTask(ctx context.Context, tm *TaskManager, in ManageShellTaskInput) (*mcp.CallToolResult, any, error) {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "list":
		return textResult(tm.List()), nil, nil
	case "status":
		out, err := tm.Status(in.TaskID, in.TailLines)
		if err != nil {
			return errResult(err.Error()), nil, nil
		}
		return textResult(out), nil, nil
	case "wait":
		out, err := tm.Wait(ctx, in.TaskID, in.WaitMS, in.TailLines)
		if err != nil {
			return errResult(err.Error()), nil, nil
		}
		return textResult(out), nil, nil
	case "send_input":
		out, err := tm.SendInput(in.TaskID, in.Input)
		if err != nil {
			return errResult(err.Error()), nil, nil
		}
		return textResult(out + "\nNote: input is delivered asynchronously over stdin; child output has a brief IPC delay and may not appear in an immediate status tail. Use wait (e.g. wait_ms=1000) or check status again shortly."), nil, nil
	case "kill":
		out, err := tm.Kill(in.TaskID)
		if err != nil {
			return errResult(err.Error()), nil, nil
		}
		return textResult(out), nil, nil
	default:
		return errResult(fmt.Sprintf("unknown action %q (want: list, status, wait, send_input, kill)", in.Action)), nil, nil
	}
}
