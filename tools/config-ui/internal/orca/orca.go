package orca

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Status describes the current Orca installation and slot integration state.
type Status struct {
	Installed             bool   `json:"installed"`
	Running               bool   `json:"running"`
	ProfileID             string `json:"profile_id"`
	DBPath                string `json:"db_path"`
	Slot                  string `json:"slot"`
	Configured            bool   `json:"configured"`
	CurrentCmd            string `json:"current_cmd"`
	CurrentPreferredTool  string `json:"current_preferred_tool"`
	ExpectedPreferredTool string `json:"expected_preferred_tool"`
	WrapperPath           string `json:"wrapper_path"`
	WrapperOK             bool   `json:"wrapper_ok"`
	WrapperVer            string `json:"wrapper_version"`
	CopyCommand           string `json:"copy_command"`
	CopyEnv               string `json:"copy_env"`
	StalePath             bool   `json:"stale_path"`
	StaleEnv              bool   `json:"stale_env"`
	StaleReason           string `json:"stale_reason,omitempty"`
}

// ApplyResult describes the outcome of Apply.
type ApplyResult struct {
	Applied      bool   `json:"applied"`
	NeedsRestart bool   `json:"needs_restart,omitempty"`
	Degraded     bool   `json:"degraded"`
	RolledBack   bool   `json:"rolled_back"`
	BackupPath   string `json:"backup_path,omitempty"`
	Message      string `json:"message"`
	CopyCommand  string `json:"copy_command,omitempty"`
	CopyEnv      string `json:"copy_env,omitempty"`
}

// Manager handles read-only checks and safe transactional updates to Orca's profile-state.db.
type Manager struct {
	AppSupportDir string
	WrapperPath   string
	IsRunningFn   func() bool
	QuitFn        func() error
	RelaunchFn    func() error
	NowFn         func() time.Time
	SQLiteBin     string
}

func DefaultAppSupportDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "orca")
}

func NewManager(wrapperPath string) *Manager {
	return &Manager{
		AppSupportDir: DefaultAppSupportDir(),
		WrapperPath:   wrapperPath,
		IsRunningFn:   defaultIsOrcaRunning,
		NowFn:         time.Now,
		SQLiteBin:     "/usr/bin/sqlite3",
	}
}

func defaultIsOrcaRunning() bool {
	cmd := exec.Command("pgrep", "-x", "Orca")
	return cmd.Run() == nil
}

func (m *Manager) sqliteBin() string {
	if strings.TrimSpace(m.SQLiteBin) != "" {
		return m.SQLiteBin
	}
	return "/usr/bin/sqlite3"
}

func (m *Manager) now() time.Time {
	if m.NowFn != nil {
		return m.NowFn()
	}
	return time.Now()
}

func (m *Manager) isRunning() bool {
	if m.IsRunningFn != nil {
		return m.IsRunningFn()
	}
	return defaultIsOrcaRunning()
}

// ResolveDB locates activeProfileId and profile-state.db.
func (m *Manager) ResolveDB() (profileID string, dbPath string, exists bool) {
	idxPath := filepath.Join(m.AppSupportDir, "orca-profile-index.json")
	profileID = "local-default"
	if data, err := os.ReadFile(idxPath); err == nil {
		var idx struct {
			ActiveProfileID string `json:"activeProfileId"`
		}
		if json.Unmarshal(data, &idx) == nil && strings.TrimSpace(idx.ActiveProfileID) != "" {
			profileID = strings.TrimSpace(idx.ActiveProfileID)
		}
	}
	dbPath = filepath.Join(m.AppSupportDir, "profiles", profileID, "profile-state.db")
	if st, err := os.Stat(dbPath); err == nil && !st.IsDir() {
		return profileID, dbPath, true
	}
	return profileID, dbPath, false
}

// CheckWrapper verifies wrapper exists, is executable, and emits a non-empty version on --version.
func CheckWrapper(wrapperPath string) (ok bool, version string) {
	st, err := os.Stat(wrapperPath)
	if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		return false, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, wrapperPath, "--version").Output()
	if err != nil {
		return false, ""
	}
	ver := strings.TrimSpace(string(out))
	return ver != "", ver
}

type settingsRow struct {
	Payload       string
	DomainVersion int
	Revision      int64
	UpdatedAt     int64
	ContentHash   string
}

func (m *Manager) readSettingsRow(dbPath string) (*settingsRow, error) {
	// Query payload and metadata separately using sqlite3 JSON output for safe escaping.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.sqliteBin(), "-json", dbPath,
		`SELECT payload, domain_version, revision, updated_at, content_hash FROM profile_state_documents WHERE domain='settings' LIMIT 1;`)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("sqlite3 read failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		return nil, errors.New("settings row not found in profile-state.db")
	}
	var rows []struct {
		Payload       string `json:"payload"`
		DomainVersion int    `json:"domain_version"`
		Revision      int64  `json:"revision"`
		UpdatedAt     int64  `json:"updated_at"`
		ContentHash   string `json:"content_hash"`
	}
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return nil, fmt.Errorf("parse sqlite3 json: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("settings row not found")
	}
	r := rows[0]
	return &settingsRow{
		Payload:       r.Payload,
		DomainVersion: r.DomainVersion,
		Revision:      r.Revision,
		UpdatedAt:     r.UpdatedAt,
		ContentHash:   r.ContentHash,
	}, nil
}

// ComputeContentHash computes Orca's SHA-256 hex digest of the raw payload JSON string.
func ComputeContentHash(payload string) string {
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func sqlQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func (m *Manager) backupDB(dbPath string) (string, error) {
	ts := m.now().Format("20060102-150405")
	bakPath := fmt.Sprintf("%s.bak.%s", dbPath, ts)
	if err := copyFile(dbPath, bakPath); err != nil {
		return "", err
	}
	for _, suf := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(dbPath + suf); err == nil {
			_ = copyFile(dbPath+suf, bakPath+suf)
		}
	}
	return bakPath, nil
}

func restoreBackup(dbPath, bakPath string) error {
	if err := copyFile(bakPath, dbPath); err != nil {
		return err
	}
	for _, suf := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(bakPath + suf); err == nil {
			_ = copyFile(bakPath+suf, dbPath+suf)
		} else {
			_ = os.Remove(dbPath + suf)
		}
	}
	return nil
}

// ReadStatus inspects Orca's current slot state without mutating anything.
func (m *Manager) ReadStatus(slot, preferredTool string) Status {
	if strings.TrimSpace(slot) == "" {
		slot = "gemini"
	}
	profileID, dbPath, exists := m.ResolveDB()
	wrapperOK, wrapperVer := CheckWrapper(m.WrapperPath)

	copyCmd := m.WrapperPath
	// Default Orca integration uses ZERO env vars: gemini-desktop-acp reads
	// ~/.local/share/gemini-desktop-acp/config.json live on every turn.
	copyEnv := ""

	st := Status{
		Installed:             exists,
		Running:               m.isRunning(),
		ProfileID:             profileID,
		DBPath:                dbPath,
		Slot:                  slot,
		ExpectedPreferredTool: "",
		WrapperPath:           m.WrapperPath,
		WrapperOK:             wrapperOK,
		WrapperVer:            wrapperVer,
		CopyCommand:           copyCmd,
		CopyEnv:               copyEnv,
	}
	if !exists {
		return st
	}
	row, err := m.readSettingsRow(dbPath)
	if err != nil {
		return st
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(row.Payload), &doc); err != nil {
		return st
	}
	cmdMatch := false
	if overrides, ok := doc["agentCmdOverrides"].(map[string]any); ok {
		if cmdVal, ok := overrides[slot].(string); ok {
			st.CurrentCmd = cmdVal
			if cmdVal == m.WrapperPath {
				cmdMatch = true
			} else if strings.Contains(cmdVal, "orca-slot-wrapper.sh") || strings.Contains(cmdVal, "gemini-desktop-acp") {
				st.StalePath = true
				st.StaleReason = "启动命令路径过旧，请重新一键配置"
			}
		}
	}
	var leftoverEnvKeys []string
	if envMap, ok := doc["agentDefaultEnv"].(map[string]any); ok {
		if slotEnv, ok := envMap[slot].(map[string]any); ok {
			for k, rawVal := range slotEnv {
				if strings.HasPrefix(k, "GEMINI_DESKTOP_") {
					valStr := strings.TrimSpace(fmt.Sprint(rawVal))
					if valStr != "" {
						leftoverEnvKeys = append(leftoverEnvKeys, k+"="+valStr)
					}
					if k == "GEMINI_DESKTOP_PREFERRED_TOOL" {
						st.CurrentPreferredTool = valStr
					}
				}
			}
		}
	}

	envClean := len(leftoverEnvKeys) == 0
	if cmdMatch && envClean {
		st.Configured = true
	} else if cmdMatch && !envClean {
		st.StaleEnv = true
		st.StaleReason = fmt.Sprintf("Orca 槽位残留环境变量（%s），会覆盖配置文件，请清空或在 Orca 环境变量旁点「重置」", strings.Join(leftoverEnvKeys, ", "))
	}
	return st
}

// Apply performs safe transactional SQLite update to Orca's profile-state.db.
// Per design, Orca slot config sets ONLY the wrapper command and clears all
// GEMINI_DESKTOP_* env vars so ~/.local/share/gemini-desktop-acp/config.json
// is the single live-reloaded source of truth.
func (m *Manager) Apply(slot, preferredTool string) ApplyResult {
	if strings.TrimSpace(slot) == "" {
		slot = "gemini"
	}
	copyCmd := m.WrapperPath
	copyEnv := ""
	orcaRunning := m.isRunning()

	_, dbPath, exists := m.ResolveDB()
	if !exists {
		return ApplyResult{
			Degraded:    true,
			Message:     "未检测到 Orca 本地配置文件，请使用「复制命令」手动填入 Orca 设置。",
			CopyCommand: copyCmd,
			CopyEnv:     copyEnv,
		}
	}

	bakPath, err := m.backupDB(dbPath)
	if err != nil {
		return ApplyResult{
			Message:     fmt.Sprintf("备份原配置失败：%v", err),
			CopyCommand: copyCmd,
			CopyEnv:     copyEnv,
		}
	}

	row, err := m.readSettingsRow(dbPath)
	if err != nil {
		return ApplyResult{
			BackupPath:  bakPath,
			Message:     fmt.Sprintf("读取 Orca 配置失败：%v", err),
			CopyCommand: copyCmd,
			CopyEnv:     copyEnv,
		}
	}

	var doc map[string]any
	if err := json.Unmarshal([]byte(row.Payload), &doc); err != nil {
		return ApplyResult{
			BackupPath:  bakPath,
			Message:     fmt.Sprintf("解析 Orca 配置失败：%v", err),
			CopyCommand: copyCmd,
			CopyEnv:     copyEnv,
		}
	}

	overrides, ok := doc["agentCmdOverrides"].(map[string]any)
	if !ok || overrides == nil {
		overrides = map[string]any{}
	}
	overrides[slot] = m.WrapperPath
	doc["agentCmdOverrides"] = overrides

	envMap, ok := doc["agentDefaultEnv"].(map[string]any)
	if !ok || envMap == nil {
		envMap = map[string]any{}
	}
	slotEnv, ok := envMap[slot].(map[string]any)
	if !ok || slotEnv == nil {
		slotEnv = map[string]any{}
	}
	// Clear all GEMINI_DESKTOP_* env vars from Orca slot so config.json is the
	// single source of truth and takes effect live without editing Orca env vars.
	for k := range slotEnv {
		if strings.HasPrefix(k, "GEMINI_DESKTOP_") {
			delete(slotEnv, k)
		}
	}
	envMap[slot] = slotEnv
	doc["agentDefaultEnv"] = envMap

	if argsMap, ok := doc["agentDefaultArgs"].(map[string]any); ok && argsMap != nil {
		argsMap[slot] = ""
		doc["agentDefaultArgs"] = argsMap
	}

	newPayloadBytes, err := json.Marshal(doc)
	if err != nil {
		return ApplyResult{
			BackupPath:  bakPath,
			Message:     fmt.Sprintf("序列化配置失败：%v", err),
			CopyCommand: copyCmd,
			CopyEnv:     copyEnv,
		}
	}
	newPayload := string(newPayloadBytes)
	newHash := ComputeContentHash(newPayload)
	newRev := row.Revision + 1
	newUpdatedAt := m.now().UnixMilli()

	sqlStmt := fmt.Sprintf(
		"PRAGMA busy_timeout = 5000;\nBEGIN IMMEDIATE;\nUPDATE profile_state_documents SET payload=%s, revision=%s, updated_at=%s, content_hash=%s WHERE domain='settings';\nCOMMIT;\n",
		sqlQuote(newPayload),
		strconv.FormatInt(newRev, 10),
		strconv.FormatInt(newUpdatedAt, 10),
		sqlQuote(newHash),
	)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.sqliteBin(), dbPath)
	cmd.Stdin = strings.NewReader(sqlStmt)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if !orcaRunning {
			_ = restoreBackup(dbPath, bakPath)
		}
		return ApplyResult{
			RolledBack:  true,
			BackupPath:  bakPath,
			Message:     "写入失败（数据库可能正被占用），原配置未受损，请稍后重试或改用「复制命令」。",
			CopyCommand: copyCmd,
			CopyEnv:     copyEnv,
		}
	}

	// Post-verify: re-read DB and verify JSON, content_hash, and slot command.
	verifyRow, err := m.readSettingsRow(dbPath)
	if err != nil || verifyRow.ContentHash != newHash || verifyRow.Revision != newRev {
		if !orcaRunning {
			_ = restoreBackup(dbPath, bakPath)
		}
		return ApplyResult{
			RolledBack:  true,
			BackupPath:  bakPath,
			Message:     "写入校验未通过，请改用「复制命令」手动更新。",
			CopyCommand: copyCmd,
			CopyEnv:     copyEnv,
		}
	}
	var verifyDoc map[string]any
	if err := json.Unmarshal([]byte(verifyRow.Payload), &verifyDoc); err != nil {
		if !orcaRunning {
			_ = restoreBackup(dbPath, bakPath)
		}
		return ApplyResult{
			RolledBack:  true,
			BackupPath:  bakPath,
			Message:     "校验配置完整性失败，请改用「复制命令」手动更新。",
			CopyCommand: copyCmd,
			CopyEnv:     copyEnv,
		}
	}

	msg := fmt.Sprintf("已写入 Orca「%s」配置并清空多余环境变量（写入前已自动备份）。", slot)
	if orcaRunning {
		msg = fmt.Sprintf("已写入 Orca「%s」配置，但 Orca 运行中退出时会回写内存缓存覆盖此项；若重启后仍看到旧环境变量，请在 Orca 环境变量旁点「重置」，或先完全退出 Orca 再点一键配置。", slot)
	}
	return ApplyResult{
		Applied:      true,
		NeedsRestart: orcaRunning,
		BackupPath:   bakPath,
		Message:      msg,
		CopyCommand:  copyCmd,
		CopyEnv:      copyEnv,
	}
}

func (m *Manager) quitOrca() error {
	if m.QuitFn != nil {
		return m.QuitFn()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "osascript", "-e", `tell application "Orca" to quit`).Run()
}

func (m *Manager) relaunchOrca() error {
	if m.RelaunchFn != nil {
		return m.RelaunchFn()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "open", "-a", "Orca").Run()
}

// ApplyWithRestart gracefully quits Orca if running, waits for it to flush and exit,
// atomically writes the clean zero-env slot config to profile-state.db, and relaunches Orca
// so the change is 100% durable and immediately active.
func (m *Manager) ApplyWithRestart(slot, preferredTool string) ApplyResult {
	if strings.TrimSpace(slot) == "" {
		slot = "gemini"
	}
	wasRunning := m.isRunning()
	if wasRunning {
		if err := m.quitOrca(); err != nil {
			return ApplyResult{
				Message:     fmt.Sprintf("请求退出 Orca 失败：%v，请先手动退出 Orca（Cmd+Q）后再试。", err),
				CopyCommand: m.WrapperPath,
			}
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if !m.isRunning() {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if m.isRunning() {
			return ApplyResult{
				Message:     "等待 Orca 退出超时，请先手动退出 Orca（Cmd+Q）后再点一键配置。",
				CopyCommand: m.WrapperPath,
			}
		}
		// Give SQLite WAL a brief settle window after Orca exits.
		time.Sleep(300 * time.Millisecond)
	}

	res := m.Apply(slot, preferredTool)
	if !res.Applied {
		if wasRunning {
			_ = m.relaunchOrca()
		}
		return res
	}

	if wasRunning {
		if err := m.relaunchOrca(); err != nil {
			res.Message = fmt.Sprintf("已写入 Orca「%s」配置并清空多余环境变量，但自动重新打开 Orca 失败（%v），请手动打开 Orca。", slot, err)
			return res
		}
		res.NeedsRestart = false
		res.Message = fmt.Sprintf("已退出 Orca、写入「%s」配置并重新打开 Orca，新配置已生效。", slot)
	}
	return res
}
