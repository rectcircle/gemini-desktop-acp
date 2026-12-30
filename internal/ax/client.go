package ax

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ModelItem represents one selectable model discovered from Gemini.app's model selector.
type ModelItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Result mirrors the JSON contract returned by native/ax_helper.swift.
type Result struct {
	OK                 bool        `json:"ok"`
	Code               int         `json:"code"`
	Error              string      `json:"error,omitempty"`
	Detail             string      `json:"detail,omitempty"`
	AccessibilityOK    bool        `json:"accessibility_ok,omitempty"`
	GeminiRunning      bool        `json:"gemini_running,omitempty"`
	GeminiPID          int         `json:"gemini_pid,omitempty"`
	ConvID             string      `json:"conv_id,omitempty"`
	ActiveConvID       string      `json:"active_conv_id,omitempty"`
	ConvFound          bool        `json:"conv_found,omitempty"`
	Submitted          bool        `json:"submitted,omitempty"`
	Stopped            bool        `json:"stopped,omitempty"`
	IsRunning          bool        `json:"is_running,omitempty"`
	SidebarBusy        bool        `json:"sidebar_busy,omitempty"`
	HasStopButton      bool        `json:"has_stop_button,omitempty"`
	HasAllowButton     bool        `json:"has_allow_button,omitempty"`
	AllowClicked       bool        `json:"allow_clicked,omitempty"`
	HasContinueButton  bool        `json:"has_continue_button,omitempty"`
	ContinueClicked    bool        `json:"continue_clicked,omitempty"`
	HasTaskModeButton  bool        `json:"has_task_mode_button,omitempty"`
	Model              string      `json:"model,omitempty"`
	ModelFallback      bool        `json:"model_fallback,omitempty"`
	FallbackModelID    string      `json:"fallback_model_id,omitempty"`
	Models             []ModelItem `json:"models,omitempty"`
	ReplyText          string      `json:"reply_text,omitempty"`
	CopyCount          int         `json:"copy_count,omitempty"`
	Conversations      []string    `json:"conversations,omitempty"`
	ConnectedFolders   []string    `json:"connected_folders,omitempty"`
	ProgressSteps      []string    `json:"progress_steps,omitempty"`
}

// Driver abstracts the native macOS Accessibility helper so the runner and
// ACP server can be unit-tested without touching a live Gemini.app window.
type Driver interface {
	Check(ctx context.Context) (*Result, error)
	ListConvs(ctx context.Context) (*Result, error)
	Dispatch(ctx context.Context, convID string, prompt string, taskMode bool, mountDir string) (*Result, error)
	ContinueConv(ctx context.Context, convID string, prompt string) (*Result, error)
	ConvStatus(ctx context.Context, convID string, autoApprove bool, selectIfNeeded bool) (*Result, error)
	StopConv(ctx context.Context, convID string) (*Result, error)
	ReadModel(ctx context.Context) (*Result, error)
	ListModels(ctx context.Context) (*Result, error)
	SwitchModel(ctx context.Context, targetModel string) (*Result, error)
	ReadReply(ctx context.Context, convID string) (*Result, error)
}

// HelperClient invokes the compiled native Swift gemini-ax-helper binary.
type HelperClient struct {
	BinPath string
}

// ResolveHelperPath locates gemini-ax-helper in priority order:
// 1. When running inside a macOS .app bundle, the bundled sibling gemini-ax-helper
//    always takes precedence so stale config.json paths never hijack the .app's helper.
// 2. GEMINI_DESKTOP_AX_HELPER env var (when the path exists on disk)
// 3. sibling gemini-ax-helper or ../bin/gemini-ax-helper next to current executable
// 4. ~/.local/share/gemini-desktop-acp/gemini-ax-helper
// 5. PATH lookup
func ResolveHelperPath() string {
	var exeDir string
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
			exe = resolved
		}
		exeDir = filepath.Dir(exe)
		if strings.Contains(exe, ".app/Contents/") {
			for _, c := range []string{
				filepath.Join(exeDir, "gemini-ax-helper"),
				filepath.Join(exeDir, "..", "Resources", "bin", "gemini-ax-helper"),
			} {
				if st, err := os.Stat(c); err == nil && !st.IsDir() {
					return c
				}
			}
		}
	}
	env := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_AX_HELPER"))
	if env != "" {
		if st, err := os.Stat(env); err == nil && !st.IsDir() {
			return env
		}
	}
	if exeDir != "" {
		candidates := []string{
			filepath.Join(exeDir, "gemini-ax-helper"),
			filepath.Join(exeDir, "..", "bin", "gemini-ax-helper"),
			filepath.Join(exeDir, "..", "Resources", "bin", "gemini-ax-helper"),
		}
		for _, c := range candidates {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return c
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".local", "share", "gemini-desktop-acp", "gemini-ax-helper")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("gemini-ax-helper"); err == nil {
		return p
	}
	if env != "" {
		return env
	}
	return "gemini-ax-helper"
}

// NewHelperClient creates a HelperClient using the resolved binary path.
func NewHelperClient(binPath string) *HelperClient {
	if strings.TrimSpace(binPath) == "" {
		binPath = ResolveHelperPath()
	}
	return &HelperClient{BinPath: binPath}
}

func (c *HelperClient) run(ctx context.Context, stdinData string, args ...string) (*Result, error) {
	cmd := exec.CommandContext(ctx, c.BinPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if stdinData != "" {
		cmd.Stdin = strings.NewReader(stdinData)
	}

	err := cmd.Run()
	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		if err != nil {
			return nil, fmt.Errorf("ax helper %v failed: %w (stderr: %s)", args, err, strings.TrimSpace(stderr.String()))
		}
		return nil, errors.New("ax helper returned empty stdout")
	}

	// Parse the last JSON line in case Swift printed any diagnostic prefix.
	lines := strings.Split(raw, "\n")
	jsonLine := strings.TrimSpace(lines[len(lines)-1])
	var res Result
	if jerr := json.Unmarshal([]byte(jsonLine), &res); jerr != nil {
		return nil, fmt.Errorf("parse ax helper json: %w (stdout: %s, stderr: %s)", jerr, raw, strings.TrimSpace(stderr.String()))
	}
	if !res.OK {
		msg := res.Error
		if msg == "" {
			msg = res.Detail
		}
		if msg == "" && err != nil {
			msg = err.Error()
		}
		return &res, fmt.Errorf("ax helper %s error (code=%d): %s", args[0], res.Code, msg)
	}
	return &res, nil
}

func (c *HelperClient) Check(ctx context.Context) (*Result, error) {
	return c.run(ctx, "", "check")
}

func (c *HelperClient) ListConvs(ctx context.Context) (*Result, error) {
	return c.run(ctx, "", "list-convs")
}

func (c *HelperClient) Dispatch(ctx context.Context, convID string, prompt string, taskMode bool, mountDir string) (*Result, error) {
	args := []string{"dispatch", "--stdin"}
	if convID != "" {
		args = append(args, "--conv-id", convID)
	}
	if taskMode {
		args = append(args, "--task-mode")
	}
	if strings.TrimSpace(mountDir) != "" {
		args = append(args, "--mount-dir", mountDir)
	}
	return c.run(ctx, prompt, args...)
}

func (c *HelperClient) ContinueConv(ctx context.Context, convID string, prompt string) (*Result, error) {
	args := []string{"continue-conv", "--conv-id", convID, "--stdin"}
	return c.run(ctx, prompt, args...)
}

func (c *HelperClient) ConvStatus(ctx context.Context, convID string, autoApprove bool, selectIfNeeded bool) (*Result, error) {
	args := []string{"conv-status"}
	if convID != "" {
		args = append(args, "--conv-id", convID)
	}
	if autoApprove {
		args = append(args, "--auto-approve")
	}
	if selectIfNeeded {
		args = append(args, "--select-if-needed")
	}
	return c.run(ctx, "", args...)
}

func (c *HelperClient) StopConv(ctx context.Context, convID string) (*Result, error) {
	args := []string{"stop-conv"}
	if convID != "" {
		args = append(args, "--conv-id", convID)
	}
	return c.run(ctx, "", args...)
}

func (c *HelperClient) ReadModel(ctx context.Context) (*Result, error) {
	return c.run(ctx, "", "read-model")
}

func (c *HelperClient) ListModels(ctx context.Context) (*Result, error) {
	return c.run(ctx, "", "list-models")
}

func (c *HelperClient) SwitchModel(ctx context.Context, targetModel string) (*Result, error) {
	return c.run(ctx, "", "switch-model", "--model", targetModel)
}

func (c *HelperClient) ReadReply(ctx context.Context, convID string) (*Result, error) {
	args := []string{"read-reply"}
	if convID != "" {
		args = append(args, "--conv-id", convID)
	}
	return c.run(ctx, "", args...)
}
