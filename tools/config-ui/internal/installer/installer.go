package installer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	DefaultServerName              = "gemini-local-mcp"
	DefaultLoopbackMCPURL          = "http://127.0.0.1:47321/mcp"
	MaxBackupRetention             = 5
	GeminiAppBundleID              = "com.google.GeminiMacOS"
	MCPConfigFilePerm  os.FileMode = 0o600
)

// PathAResult captures the outcome of Gemini CLI / ~/.gemini/settings.json installation.
type PathAResult struct {
	OK           bool   `json:"ok"`
	Method       string `json:"method"` // "cli", "json", "already_registered"
	SettingsPath string `json:"settings_path"`
	BackupPath   string `json:"backup_path,omitempty"`
	Verified     bool   `json:"verified"`
	Message      string `json:"message"`
}

// PathBResult captures the outcome of Gemini.app ~/.gemini/config/mcp_config.json installation.
type PathBResult struct {
	OK            bool   `json:"ok"`
	Method        string `json:"method"` // "mcp_config_json", "already_registered"
	MCPConfigPath string `json:"mcp_config_path"`
	BackupPath    string `json:"backup_path,omitempty"`
	BinaryPath    string `json:"binary_path"`
	Verified      bool   `json:"verified"`
	Message       string `json:"message"`
}

// DefaultGeminiSettingsPath returns ~/.gemini/settings.json.
func DefaultGeminiSettingsPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "settings.json")
}

// DefaultGeminiMCPConfigPath returns ~/.gemini/config/mcp_config.json.
func DefaultGeminiMCPConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "config", "mcp_config.json")
}

// DefaultSandboxMCPBinPath returns ~/.local/share/gemini-desktop-acp/gemini-desktop-acp,
// which is empirically permitted by Gemini.app's Seatbelt sandbox for stdio MCP servers.
func DefaultSandboxMCPBinPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "gemini-desktop-acp", "gemini-desktop-acp")
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Chmod(path, perm)
}

func copyFileAtomic(srcPath, destPath string, perm os.FileMode) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".bin-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Chmod(destPath, perm)
}

// EnsureSandboxBinary ensures an executable gemini-desktop-acp binary exists at destBinPath
// (default ~/.local/share/gemini-desktop-acp/gemini-desktop-acp) so Gemini.app's Seatbelt
// sandbox allows spawning it. If srcBinPath is a valid executable different from destBinPath
// and newer or different in size, it is atomically installed into destBinPath.
func EnsureSandboxBinary(srcBinPath, destBinPath string) (string, error) {
	if strings.TrimSpace(destBinPath) == "" {
		destBinPath = DefaultSandboxMCPBinPath()
	}
	if abs, err := filepath.Abs(destBinPath); err == nil {
		destBinPath = abs
	}

	srcClean := strings.TrimSpace(srcBinPath)
	if srcClean != "" {
		if resolved, err := filepath.EvalSymlinks(srcClean); err == nil {
			srcClean = resolved
		} else if abs, err := filepath.Abs(srcClean); err == nil {
			srcClean = abs
		}
	}

	needCopy := false
	srcInfo, srcErr := os.Stat(srcClean)
	srcValid := srcClean != "" && srcErr == nil && !srcInfo.IsDir() && srcInfo.Mode()&0o111 != 0

	destInfo, destErr := os.Stat(destBinPath)
	destValid := destErr == nil && !destInfo.IsDir() && destInfo.Mode()&0o111 != 0

	if srcValid {
		sameFile := destErr == nil && os.SameFile(srcInfo, destInfo)
		if !sameFile && (!destValid || srcInfo.Size() != destInfo.Size() || srcInfo.ModTime().After(destInfo.ModTime())) {
			needCopy = true
		}
	}

	if needCopy {
		if err := copyFileAtomic(srcClean, destBinPath, 0o755); err != nil {
			return "", fmt.Errorf("安装主程序到沙盒允许目录失败：%w", err)
		}
	} else if !destValid {
		return "", fmt.Errorf("未找到可执行的 gemini-desktop-acp 主程序（%s）", destBinPath)
	}

	if canonical, err := filepath.EvalSymlinks(destBinPath); err == nil {
		return canonical, nil
	}
	return destBinPath, nil
}

// BackupSettings creates a timestamped backup of path and keeps at most MaxBackupRetention backups.
func BackupSettings(settingsPath string, now time.Time) (string, error) {
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	dir := filepath.Dir(settingsPath)
	base := filepath.Base(settingsPath)
	bakName := fmt.Sprintf("%s.bak.%s", base, now.UTC().Format("20060102-150405.000000000"))
	bakPath := filepath.Join(dir, bakName)
	if err := atomicWriteFile(bakPath, data, MCPConfigFilePerm); err != nil {
		return "", err
	}
	pruneBackups(dir, base+".bak.", MaxBackupRetention)
	return bakPath, nil
}

func pruneBackups(dir, prefix string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var baks []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			baks = append(baks, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(baks)
	if len(baks) <= keep {
		return
	}
	for _, old := range baks[:len(baks)-keep] {
		_ = os.Remove(old)
	}
}

// MergeSettingsJSON merges serverName into ~/.gemini/settings.json without touching other keys
// or other mcpServers entries. Returns alreadyRegistered=true if identical entry already existed.
func MergeSettingsJSON(settingsPath, serverName, absBinPath string, trust bool) (alreadyRegistered bool, err error) {
	if strings.TrimSpace(serverName) == "" {
		serverName = DefaultServerName
	}
	doc := map[string]any{}
	if data, rerr := os.ReadFile(settingsPath); rerr == nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &doc); err != nil {
			return false, fmt.Errorf("parse %s: %w", settingsPath, err)
		}
	} else if rerr != nil && !os.IsNotExist(rerr) {
		return false, rerr
	}

	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}

	if existing, exists := servers[serverName].(map[string]any); exists {
		cmdStr, _ := existing["command"].(string)
		argsSlice, _ := existing["args"].([]any)
		if cmdStr == absBinPath && len(argsSlice) == 1 && argsSlice[0] == "mcp-serve" {
			return true, nil
		}
	}

	entry := map[string]any{
		"command": absBinPath,
		"args":    []string{"mcp-serve"},
	}
	if trust {
		entry["trust"] = true
	}
	servers[serverName] = entry
	doc["mcpServers"] = servers

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return false, err
	}
	out = append(out, '\n')
	if err := atomicWriteFile(settingsPath, out, MCPConfigFilePerm); err != nil {
		return false, err
	}
	return false, VerifySettingsJSON(settingsPath, serverName, absBinPath)
}

// VerifySettingsJSON parses settingsPath and asserts serverName points to absBinPath + ["mcp-serve"].
func VerifySettingsJSON(settingsPath, serverName, absBinPath string) error {
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("invalid settings json: %w", err)
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok {
		return errors.New("mcpServers missing after write")
	}
	entry, ok := servers[serverName].(map[string]any)
	if !ok {
		return fmt.Errorf("mcpServers.%s missing after write", serverName)
	}
	if cmd, _ := entry["command"].(string); absBinPath != "" && cmd != absBinPath {
		return fmt.Errorf("command mismatch: got %q, want %q", cmd, absBinPath)
	}
	if absBinPath != "" {
		argsSlice, _ := entry["args"].([]any)
		if len(argsSlice) != 1 || argsSlice[0] != "mcp-serve" {
			return fmt.Errorf("args mismatch: got %v, want [mcp-serve]", argsSlice)
		}
	}
	return nil
}

// IsRegisteredInSettings checks whether serverName is present in ~/.gemini/settings.json.
func IsRegisteredInSettings(settingsPath, serverName string) bool {
	if strings.TrimSpace(settingsPath) == "" {
		settingsPath = DefaultGeminiSettingsPath()
	}
	if strings.TrimSpace(serverName) == "" {
		serverName = DefaultServerName
	}
	return VerifySettingsJSON(settingsPath, serverName, "") == nil
}

// RemoveFromSettingsJSON removes serverName from ~/.gemini/settings.json while preserving all other entries.
func RemoveFromSettingsJSON(settingsPath, serverName string) error {
	if strings.TrimSpace(settingsPath) == "" {
		settingsPath = DefaultGeminiSettingsPath()
	}
	if strings.TrimSpace(serverName) == "" {
		serverName = DefaultServerName
	}
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		return nil
	}
	if _, exists := servers[serverName]; !exists {
		return nil
	}
	delete(servers, serverName)
	doc["mcpServers"] = servers
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(settingsPath, append(out, '\n'), MCPConfigFilePerm)
}

func isLoopbackHTTPURL(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(low, "http://127.0.0.1:") ||
		strings.HasPrefix(low, "http://localhost:") ||
		strings.HasPrefix(low, "http://[::1]:")
}

// MergeMCPConfigJSON merges serverName into ~/.gemini/config/mcp_config.json while preserving
// all other entries, and enforces strict 0600 permissions required by Gemini.app's McpServerRegistry.
// When target is a loopback HTTP URL (e.g. http://127.0.0.1:47321/mcp), it registers a
// Streamable HTTP MCP entry running outside Gemini.app's Seatbelt sandbox.
func MergeMCPConfigJSON(mcpConfigPath, serverName, target string) (alreadyRegistered bool, err error) {
	if strings.TrimSpace(mcpConfigPath) == "" {
		mcpConfigPath = DefaultGeminiMCPConfigPath()
	}
	if strings.TrimSpace(serverName) == "" {
		serverName = DefaultServerName
	}
	if strings.TrimSpace(target) == "" {
		target = DefaultLoopbackMCPURL
	}

	if fi, lerr := os.Lstat(mcpConfigPath); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("mcp_config.json 不允许为软链接（%s）", mcpConfigPath)
	}

	doc := map[string]any{}
	if data, rerr := os.ReadFile(mcpConfigPath); rerr == nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &doc); err != nil {
			return false, fmt.Errorf("parse %s: %w", mcpConfigPath, err)
		}
	} else if rerr != nil && !os.IsNotExist(rerr) {
		return false, rerr
	}

	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}

	httpMode := isLoopbackHTTPURL(target)
	if existing, exists := servers[serverName].(map[string]any); exists {
		cmdStr, _ := existing["command"].(string)
		argsSlice, _ := existing["args"].([]any)
		if (httpMode && cmdStr == target && len(argsSlice) == 0) ||
			(!httpMode && cmdStr == target && len(argsSlice) == 1 && argsSlice[0] == "mcp-serve") {
			// Still enforce 0600 in case file permissions drifted (e.g. default 0644).
			if err := os.Chmod(mcpConfigPath, MCPConfigFilePerm); err != nil {
				return false, err
			}
			return true, VerifyMCPConfigJSON(mcpConfigPath, serverName, target)
		}
	}

	if httpMode {
		servers[serverName] = map[string]any{
			"command": target,
		}
	} else {
		servers[serverName] = map[string]any{
			"command": target,
			"args":    []string{"mcp-serve"},
		}
	}
	doc["mcpServers"] = servers

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return false, err
	}
	out = append(out, '\n')
	if err := atomicWriteFile(mcpConfigPath, out, MCPConfigFilePerm); err != nil {
		return false, err
	}
	return false, VerifyMCPConfigJSON(mcpConfigPath, serverName, target)
}

// VerifyMCPConfigJSON validates that mcpConfigPath is a regular file with strict 0600 permissions
// and contains a valid serverName entry matching expectedTarget (loopback HTTP URL or binary path).
func VerifyMCPConfigJSON(mcpConfigPath, serverName, expectedTarget string) error {
	if strings.TrimSpace(mcpConfigPath) == "" {
		mcpConfigPath = DefaultGeminiMCPConfigPath()
	}
	if strings.TrimSpace(serverName) == "" {
		serverName = DefaultServerName
	}
	fi, err := os.Lstat(mcpConfigPath)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return fmt.Errorf("mcp_config.json must be a regular file: %s", mcpConfigPath)
	}
	if fi.Mode().Perm() != MCPConfigFilePerm {
		return fmt.Errorf("mcp_config.json permission is %04o, want %04o", fi.Mode().Perm(), MCPConfigFilePerm)
	}
	data, err := os.ReadFile(mcpConfigPath)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok {
		return fmt.Errorf("mcpServers missing in %s", mcpConfigPath)
	}
	entry, ok := servers[serverName].(map[string]any)
	if !ok {
		return fmt.Errorf("server %q missing in %s", serverName, mcpConfigPath)
	}
	cmdStr, _ := entry["command"].(string)
	if strings.TrimSpace(cmdStr) == "" {
		return fmt.Errorf("server %q command is empty in %s", serverName, mcpConfigPath)
	}
	if expectedTarget != "" && cmdStr != expectedTarget {
		return fmt.Errorf("server %q command=%q, want %q", serverName, cmdStr, expectedTarget)
	}
	if isLoopbackHTTPURL(cmdStr) {
		return nil
	}
	return VerifySettingsJSON(mcpConfigPath, serverName, expectedTarget)
}

// IsRegisteredInMCPConfig checks whether serverName is validly registered in ~/.gemini/config/mcp_config.json with 0600 mode.
func IsRegisteredInMCPConfig(mcpConfigPath, serverName string) bool {
	return VerifyMCPConfigJSON(mcpConfigPath, serverName, "") == nil
}

// RemoveFromMCPConfigJSON removes serverName from ~/.gemini/config/mcp_config.json while preserving
// all other entries and maintaining 0600 permissions.
func RemoveFromMCPConfigJSON(mcpConfigPath, serverName string) error {
	if strings.TrimSpace(mcpConfigPath) == "" {
		mcpConfigPath = DefaultGeminiMCPConfigPath()
	}
	if strings.TrimSpace(serverName) == "" {
		serverName = DefaultServerName
	}
	return RemoveFromSettingsJSON(mcpConfigPath, serverName)
}

// PathAOptions controls Path A installation (~/.gemini/settings.json / Gemini CLI).
type PathAOptions struct {
	SettingsPath string
	ServerName   string
	AbsBinPath   string
	Trust        bool
	GeminiCLI    string
	SkipCLI      bool
	NowFn        func() time.Time
}

// InstallPathA registers the built-in Go MCP into Gemini CLI / ~/.gemini/settings.json.
func InstallPathA(ctx context.Context, opts PathAOptions) PathAResult {
	if strings.TrimSpace(opts.SettingsPath) == "" {
		opts.SettingsPath = DefaultGeminiSettingsPath()
	}
	if strings.TrimSpace(opts.ServerName) == "" {
		opts.ServerName = DefaultServerName
	}
	now := time.Now()
	if opts.NowFn != nil {
		now = opts.NowFn()
	}

	res := PathAResult{SettingsPath: opts.SettingsPath}
	bakPath, err := BackupSettings(opts.SettingsPath, now)
	if err != nil {
		res.Message = fmt.Sprintf("备份配置失败：%v", err)
		return res
	}
	res.BackupPath = bakPath

	if err := VerifySettingsJSON(opts.SettingsPath, opts.ServerName, opts.AbsBinPath); err == nil {
		res.OK = true
		res.Method = "already_registered"
		res.Verified = true
		res.Message = "命令行配置文件已包含本地工具条目"
		return res
	}

	cliBin := opts.GeminiCLI
	if !opts.SkipCLI && cliBin == "" {
		if p, err := exec.LookPath("gemini"); err == nil {
			cliBin = p
		}
	}
	if !opts.SkipCLI && cliBin != "" {
		args := []string{"mcp", "add", "--scope", "user"}
		if opts.Trust {
			args = append(args, "--trust")
		}
		args = append(args, opts.ServerName, opts.AbsBinPath, "mcp-serve")
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		cmd := exec.CommandContext(cctx, cliBin, args...)
		err := cmd.Run()
		cancel()
		if err == nil && VerifySettingsJSON(opts.SettingsPath, opts.ServerName, opts.AbsBinPath) == nil {
			res.OK = true
			res.Method = "cli"
			res.Verified = true
			res.Message = "已通过命令行写入配置并校验"
			return res
		}
	}

	already, err := MergeSettingsJSON(opts.SettingsPath, opts.ServerName, opts.AbsBinPath, opts.Trust)
	if err != nil {
		res.Message = fmt.Sprintf("写入命令行配置文件失败：%v", err)
		return res
	}
	res.OK = true
	res.Verified = true
	if already {
		res.Method = "already_registered"
		res.Message = "命令行配置文件已包含本地工具条目"
	} else {
		res.Method = "json"
		res.Message = "已写入命令行配置文件并校验"
	}
	return res
}

// PathBOptions controls Path B installation (~/.gemini/config/mcp_config.json + loopback HTTP MCP).
type PathBOptions struct {
	MCPConfigPath  string
	ServerName     string
	SourceBinPath  string
	SandboxBinPath string
	EndpointURL    string // Loopback Streamable HTTP MCP URL (default: http://127.0.0.1:47321/mcp)
	NowFn          func() time.Time
}

// InstallPathB installs the MCP binary into the Seatbelt-permitted directory and atomically
// writes ~/.gemini/config/mcp_config.json with strict 0600 permissions (hot-reloaded by Gemini.app).
func InstallPathB(opts PathBOptions) PathBResult {
	if strings.TrimSpace(opts.MCPConfigPath) == "" {
		opts.MCPConfigPath = DefaultGeminiMCPConfigPath()
	}
	if strings.TrimSpace(opts.ServerName) == "" {
		opts.ServerName = DefaultServerName
	}
	now := time.Now()
	if opts.NowFn != nil {
		now = opts.NowFn()
	}

	res := PathBResult{MCPConfigPath: opts.MCPConfigPath}

	binPath, err := EnsureSandboxBinary(opts.SourceBinPath, opts.SandboxBinPath)
	if err != nil {
		res.Message = err.Error()
		return res
	}
	res.BinaryPath = binPath

	bakPath, err := BackupSettings(opts.MCPConfigPath, now)
	if err != nil {
		res.Message = fmt.Sprintf("备份 Gemini 配置文件失败：%v", err)
		return res
	}
	res.BackupPath = bakPath

	endpointURL := strings.TrimSpace(opts.EndpointURL)
	if endpointURL == "" {
		endpointURL = DefaultLoopbackMCPURL
	}

	already, err := MergeMCPConfigJSON(opts.MCPConfigPath, opts.ServerName, endpointURL)
	if err != nil {
		// Roll back from backup if available.
		if bakPath != "" {
			if orig, rerr := os.ReadFile(bakPath); rerr == nil {
				_ = atomicWriteFile(opts.MCPConfigPath, orig, MCPConfigFilePerm)
			}
		}
		res.Message = fmt.Sprintf("写入 Gemini 配置文件失败：%v", err)
		return res
	}

	res.OK = true
	res.Verified = true
	if already {
		res.Method = "already_registered"
		res.Message = "Gemini 配置文件已包含本地工具条目（0600 权限已校验）"
	} else {
		res.Method = "mcp_config_json"
		res.Message = "已写入 Gemini 配置文件（0600 权限），请在 Gemini 对话输入框中输入 @ 查看并使用 @gemini-local-mcp"
	}
	return res
}
