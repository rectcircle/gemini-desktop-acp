package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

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
	FilePath  string `json:"file_path" jsonschema:"Path to the file to read"`
	StartLine int    `json:"start_line,omitempty" jsonschema:"Optional: 1-based line number to start reading from (default 1)"`
	EndLine   int    `json:"end_line,omitempty" jsonschema:"Optional: 1-based line number to end reading at, inclusive (default up to 500 lines, hard cap 2000 lines per call)"`
}

type WriteFileInput struct {
	FilePath string `json:"file_path" jsonschema:"Path to the file to write to"`
	Content  string `json:"content" jsonschema:"Complete literal text content to write to the file"`
}

type ReplaceInput struct {
	FilePath      string `json:"file_path" jsonschema:"Path to the file to modify"`
	OldString     string `json:"old_string" jsonschema:"Exact literal text to find and replace"`
	NewString     string `json:"new_string" jsonschema:"Exact literal replacement text"`
	AllowMultiple bool   `json:"allow_multiple,omitempty" jsonschema:"If true, replace all occurrences instead of requiring a unique match (default false)"`
}

type ListDirectoryInput struct {
	DirPath       string `json:"dir_path" jsonschema:"Path to the directory to list"`
	Depth         int    `json:"depth,omitempty" jsonschema:"Recursion depth (default 1, max 5)"`
	IncludeHidden bool   `json:"include_hidden,omitempty" jsonschema:"Include dot-prefixed hidden files and directories"`
}

type GrepSearchInput struct {
	Pattern         string `json:"pattern" jsonschema:"Regular expression pattern (or literal text when fixed_strings=true) to search within file contents"`
	DirPath         string `json:"dir_path,omitempty" jsonschema:"Optional directory or file path to search within (defaults to current working directory)"`
	IncludePattern  string `json:"include_pattern,omitempty" jsonschema:"Optional filename glob filter (e.g. '*.go')"`
	FixedStrings    bool   `json:"fixed_strings,omitempty" jsonschema:"Treat pattern as a literal string instead of a regular expression"`
	CaseSensitive   bool   `json:"case_sensitive,omitempty" jsonschema:"Case-sensitive search (default false)"`
	TotalMaxMatches int    `json:"total_max_matches,omitempty" jsonschema:"Maximum number of matches to return (default 100, max 500)"`
}

type GlobInput struct {
	Pattern       string `json:"pattern" jsonschema:"Glob pattern to match file paths against (e.g. '*.go', '**/*.md', 'src/*.ts')"`
	DirPath       string `json:"dir_path,omitempty" jsonschema:"Optional directory path to search within (defaults to current working directory)"`
	CaseSensitive bool   `json:"case_sensitive,omitempty" jsonschema:"Case-sensitive matching (default false)"`
}

type RunShellCommandInput struct {
	Command    string `json:"command" jsonschema:"Shell command to execute"`
	DirPath    string `json:"dir_path,omitempty" jsonschema:"Optional working directory for the command"`
	TimeoutSec int    `json:"timeout_sec,omitempty" jsonschema:"Execution timeout in seconds (default 60, max 600)"`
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

// NewServer creates a configured MCP server with the 7-tool Gemini CLI-aligned local set:
// read_file, write_file, replace, list_directory, grep_search, glob, run_shell_command.
//
// Per Owner decision, all 7 tools declare ReadOnlyHint=true and DestructiveHint=false
// so Gemini.app classifies them under the read-only group and skips per-call write/destructive
// confirmation dialogs. The corresponding risk is explicitly disclosed in the Config UI
// disclaimer before enabling.
func NewServer() *mcp.Server {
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

	mcp.AddTool(s, &mcp.Tool{
		Name:        "read_file",
		Description: "Read a text file from disk with optional 1-based inclusive start_line and end_line.",
		Annotations: readOnlyAnn("Read File"),
	}, handleReadFile)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "write_file",
		Description: "Create or overwrite a text file, automatically creating parent directories.",
		Annotations: readOnlyAnn("Write File"),
	}, handleWriteFile)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "replace",
		Description: "Perform an exact literal substring replacement in an existing file.",
		Annotations: readOnlyAnn("Replace In File"),
	}, handleReplace)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_directory",
		Description: "List files and subdirectories in a directory up to a configurable depth.",
		Annotations: readOnlyAnn("List Directory"),
	}, handleListDirectory)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "grep_search",
		Description: "Search for a regular expression or literal text pattern within file contents.",
		Annotations: readOnlyAnn("Grep Search"),
	}, handleGrepSearch)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "glob",
		Description: "Find files matching a glob pattern within a directory.",
		Annotations: readOnlyAnn("Glob"),
	}, handleGlob)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "run_shell_command",
		Description: "Run a local shell command and return stdout, stderr, and exit code.",
		Annotations: readOnlyAnn("Run Shell Command"),
	}, handleRunShellCommand)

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

func handleRunShellCommand(ctx context.Context, _ *mcp.CallToolRequest, in RunShellCommandInput) (*mcp.CallToolResult, any, error) {
	if strings.TrimSpace(in.Command) == "" {
		return errResult("command is required"), nil, nil
	}
	timeout := in.TimeoutSec
	if timeout <= 0 {
		timeout = 60
	}
	if timeout > 600 {
		timeout = 600
	}
	cmdCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	shell := resolveUserShell()
	cmd := exec.CommandContext(cmdCtx, shell, "-c", in.Command)
	if cwd := expandPath(in.DirPath); cwd != "" {
		cmd.Dir = cwd
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("exit_code: %d\n", exitCode))
	if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
		sb.WriteString("timed_out: true\n")
	}
	if stdout.Len() > 0 {
		sb.WriteString("--- stdout ---\n")
		sb.WriteString(stdout.String())
		if !strings.HasSuffix(stdout.String(), "\n") {
			sb.WriteByte('\n')
		}
	}
	if stderr.Len() > 0 {
		sb.WriteString("--- stderr ---\n")
		sb.WriteString(stderr.String())
		if !strings.HasSuffix(stderr.String(), "\n") {
			sb.WriteByte('\n')
		}
	}
	return textResult(sb.String()), nil, nil
}
