# Pre-PR 六维总检报告（`rectcircle/gemini-acp-config-ui`）

- **审查分支**：`rectcircle/gemini-acp-config-ui`（HEAD `e88fd4a`，对比基线 `main`）
- **纳入提交（4 个）**：
  1. `26e23f5` — MyGo 配置检查 UI（快速设置/聊天测试/接管）+ 内置 7 工具 MCP + `mcp_config.json` 免无障碍安装
  2. `840bb7a` — loopback HTTP MCP 绕开 Gemini 沙盒 + 后台任务支持 + 配置项增强
  3. `8ab8d8f` — Load 路径夹取越界配置值 + `send_input` IPC 延迟提示
  4. `e88fd4a` — 侧边栏视口外老会话切换失效（自顶向下祖先解析 + 渐进滚动翻页）
- **总检日期**：2026-12-28

---

## 总结论：**PASS（可提 PR，所有 P1/P2 项均已按 Owner 裁决收尾完成）**

代码主体质量高、架构边界清晰、双 Go module `go vet ./...` 零告警且 `go test -race ./...` 全绿，核心功能（配置 UI、loopback HTTP MCP、后台 shell 任务、Load 边界夹取、侧边栏虚拟化切换）逻辑完备。初审发现的 3 项 P1 与 4 项 P2 已全部处理完毕：

| 维度 | 结论 | 收尾状态与证据 |
| :--- | :--- | :--- |
| 1. 代码洁净度与兼容性 | **PASS** | 无残留 TODO/FIXME/脏 hack；旧 `config.json`/`settings.json`/`mcp_config.json` 兼容良好；`README.md` / `README.zh-CN.md` 已移除过期 `orca-slot-wrapper.sh` 引用并补齐新特性（P1 已修）；`internal/config` 已同步补齐 `MCPAppConnectedAt` 字段（P2 已修）。 |
| 2. 架构与模块边界 | **PASS** | 根 module 与 `tools/config-ui` 模块分层清晰，无循环依赖或逆向越权调用；持久化路径、权限（`0600`）与原子写入规范一致。 |
| 3. 可观测性与日志规范 | **PASS** | 热路径无刷屏，侧边栏切换失败已带完整诊断轨迹；`cmd/gemini-desktop-acp/main.go` 中 `ApplyFileDefaults` 与 `StartLoopbackHTTP` 已补充 stderr 警告日志（P2 已修）。 |
| 4. 文档收敛与过程态清理 | **PASS** | 8 项核心架构决策已沉淀至 `docs/adr/0001..0008`；全部过程态文件（`docs/e2e-screenshots/`、`docs/e2e-report-config-ui.md`、`docs/config-ui-e2e-cases.md`、`docs/ui-hifi/`、`docs/ui-proposals/`、`docs/takeover-ux-proposal.html`）已按 Owner 裁决清理完毕（P1 已修）。 |
| 5. 安全、隐私与依赖卫生 | **PASS** | 无密钥泄露；5 处本机用户名路径已全部脱敏（P1 已修，0 命中）；`sys_settings_darwin.go` 3 处 `go vet` `unsafe.Pointer` 告警已消除（P2 已修）；`tools/config-ui/go.mod` 经实测因上游 `github.com/egoist/mygo@v1.0.0-beta.14` 强制要求 `go >= 1.27.3`，故保留 `go 1.27.3`（Go 自动 toolchain 兼容），根 module 保持 `go 1.25.0`。 |
| 6. 人工端到端验收剧本 | **PASS** | 已产出单程连贯人工验收剧本；已确认 `GeminiACPConfig.app` 正在运行（pid `66459`），附最新 bundle 重启提示。 |

---

## 一、代码洁净度与兼容性审计 — **条件通过**

### 1.1 洁净度扫描证据
- **TODO / FIXME / HACK / DEBUG_ONLY**：全仓扫描仅命中 `internal/runner/runner.go:508`（给模型的 prompt 提示词文本，非代码 TODO），**0 处遗留 TODO/FIXME/临时 hack**。
- **已删除脚本残留引用（P1）**：本分支删除了 `scripts/orca-slot-wrapper.sh`（`D scripts/orca-slot-wrapper.sh`），但 `README.md`（L29/L45/L47/L51）与 `README.zh-CN.md`（L29/L45/L47/L51）仍指引用户配置 `orca-slot-wrapper.sh`；且 `README.zh-CN.md` 尚未补充 Config UI、8 工具 HTTP MCP、后台任务及 `GEMINI_DESKTOP_TURN_TIMEOUT_SEC`。
- **备份/废稿文件**：`docs/ui-hifi/proposal-b-hifi-v1.bak.html` 被纳入版本控制（见第四维清理清单）。
- **测试状态**：根 module 7 个测试包 + `tools/config-ui` 6 个测试包，执行 `go test -race ./...` 全部 PASS，无 race、无 skipped 脏用例。

### 1.2 旧数据 / 旧配置向后兼容性核对

| 旧数据 / 配置 | 新代码行为 | 兼容结论 |
| :--- | :--- | :--- |
| **旧 `config.json`**（缺 `turn_timeout_sec`、缺 `auto_pause_*`、旧 `max_concurrency=3` 或手改越界值） | `Load()` 先以 `DefaultConfig()` 填充基底，再 `json.Unmarshal`，随后 `Normalize()` 补齐空串/非正数默认值，再 `clampBounds()` 将 4 个有界字段夹取至合法范围。旧用户显式设置的 `max_concurrency=3` 保留，缺失字段平滑升级为 `turn_timeout_sec=7200`。 | **PASS** |
| **旧 `~/.gemini/settings.json` 中的 stdio MCP 条目** | `installer.IsRegisteredInSettings` / `VerifySettingsJSON` / `RemoveFromSettingsJSON` 完整保留并正常识别；Config UI `ResetConfig`（Scheme A）同时检查 `mcp_config.json` 与 `settings.json`，不会误清空 `preferred_tool`。 | **PASS** |
| **旧 `~/.gemini/config/mcp_config.json` 中的 stdio 条目**（含 `command` 路径 + `args: ["mcp-serve"]`） | `MergeMCPConfigJSON` 在 HTTP URL 模式下会自动将旧 stdio 条目原地升级替换为 `{"command": "http://127.0.0.1:47321/mcp"}`（移除 `args`），保留其他第三方 `mcpServers` 条目并强制 `0600` 权限、拒绝 symlink；`VerifyMCPConfigJSON` 同时兼容校验 URL 条目与旧 stdio 条目。 | **PASS** |
| **旧 Orca 槽位直接调用 `gemini-desktop-acp`** | `cmd/gemini-desktop-acp/main.go` 已原生兼容 `--version` 探测与任意 Orca 槽位 flag，`cfgstore.ResolveOrcaWrapper()` 直接返回 `gemini-desktop-acp` 二进制路径。 | **PASS** |
| **双 module `FileConfig` vs `Config` Schema 漂移（P2）** | `tools/config-ui/internal/cfgstore/cfgstore.go:49` 定义了 `MCPAppConnectedAt`，但 `internal/config/config.go` 未包含该字段。当前仅 `cfgstore.Save` 写盘，暂无运行时丢失风险；若未来 CLI 侧调用 `config.Save` 会覆盖丢弃该字段，建议后续补齐。 | **需留意（P2）** |

---

## 二、架构与模块边界总览 — **PASS**

### 2.1 分层与依赖关系（经 `go list` 核验）
两个 Go module 均呈严格单向分层，**无循环依赖、无越权直连**：

```
[根 module: gemini-desktop-acp]
  cmd/gemini-desktop-acp (CLI / ACP / mcp-serve 入口)
    ├── internal/acp       -> pool, runner, takeover
    ├── internal/runner    -> ax, config, lock, pool, takeover
    ├── internal/geminiui  -> ax, config
    ├── internal/mcpserver -> (仅标准库 + go-sdk/mcp，零内部依赖)
    └── 基础层：internal/ax, internal/config, internal/lock, internal/pool, internal/takeover（互不依赖）

[子 module: tools/config-ui (gemini-desktop-acp-config-ui)]
  main / service / takeover_overlay / drag_helper / window_sync
    ├── internal/health    -> cfgstore, installer, orca
    ├── internal/acpclient -> (独立进程通信，不直接依赖根 module)
    ├── internal/installer -> (独立 MCP 注册与 Gemini 进程管理)
    ├── internal/orca      -> (独立 Orca 槽位读写)
    └── internal/cfgstore  -> (独立配置存储与模型缓存)
```

### 2.2 模块 Ownership 职责
- **`internal/geminiui` + `internal/ax` + `native/ax_helper.swift`**：独占 macOS Accessibility UI 自动化与 Veneer/Gemini.app 窗口驱动。
- **`internal/runner` + `internal/pool` + `internal/lock` + `internal/takeover`**：独占回合调度、并发槽位、跨进程文件锁、人工接管暂停/恢复状态机。
- **`internal/mcpserver`**：独占本地 8 工具（含 `manage_shell_task` 后台任务管理器）与 loopback Streamable HTTP (`127.0.0.1:47321/mcp` + `/healthz`)。
- **`tools/config-ui`**：纯桌面配置与诊断前端（MyGo + `frontend/index.html`），通过子进程 ACP 与文件协议与主程序解耦，不反向 import 根 module。

### 2.3 数据与持久化存储设计
| 路径 | 职责与权限 | 写入方式 |
| :--- | :--- | :--- |
| `~/.local/share/gemini-desktop-acp/config.json` | 统一配置（基础 6 项 + 接管 + 高级 8 项 + 元数据），`0600` | temp file + `Chmod(0600)` + `os.Rename` 原子替换 |
| `~/.gemini/config/mcp_config.json` | Gemini.app 原生 MCP 注册表，**强制 `0600` 且拒绝 symlink** | 备份 + 合并保留第三方条目 + 原子写 + 回读校验 |
| `~/.gemini/settings.json` | Gemini CLI 兼容路径 | 备份 + 合并 + 原子写 |
| `~/.local/share/gemini-desktop-acp/state/` | `models_cache.json`、会话槽位/锁、`takeover` 状态 | 进程隔离锁 + 原子写 |
| `~/.local/share/gemini-desktop-acp/state/tasks/<task_id>.log` | 后台 shell 任务日志（同步快路径零落盘；超 `wait_ms` 自动升级落盘，保留最近 50 个已完成任务并自动 prune） | `hybridLogWriter` 无缓冲直写 + `Sync()` |
| `~/.gemini/users/user1/gemini-desktop-acp-hub/` | 对话 transcript 与附件中转目录 | 按会话分目录存储 |

---

## 三、可观测性与日志规范审计 — **条件通过**

### 3.1 做得好的地方
- **高频热路径零刷屏**：`internal/runner` 轮询、`internal/geminiui` AX 巡检、`internal/mcpserver/tasks.go` 后台任务输出均未向 stdout/stderr 刷屏；ACP stdout 严格保留给 JSON-RPC 协议帧，诊断信息统一走 stderr 或结构化返回字段。
- **侧边栏切换失败可观测性强**：`e88fd4a` 在 `selectConversationDetailed` 中将 `conv_idx`、`outline_row`、`parent_attached`、`ancestors` 来源、`any_selected` 迁移及完整 `tried=[...]` 策略轨迹带入 code 13/14 错误，排障闭环良好。
- **后台任务日志可控**：`tail()` 限制最多 `64KB` 读取与 `8192B` 内联返回，防止大日志撑爆 MCP 上下文。

### 3.2 发现的问题（P2，建议后续或 PR 前补齐）
1. **`cmd/gemini-desktop-acp/main.go:146, 423`**：`mcpserver.StartLoopbackHTTP` 若因端口被非本程序进程占用而返回错误，当前 `if ..., mcpErr := ...; mcpErr == nil` 完全静默跳过，stderr 无任何提示，用户在 Gemini 内调用 `@gemini-local-mcp` 连接失败时难以定位原因。建议在 `mcpErr != nil` 时打印一行 `fmt.Fprintf(os.Stderr, "[gemini-desktop-acp] warning: loopback MCP HTTP server unavailable: %v\n", mcpErr)`。
2. **`cmd/gemini-desktop-acp/main.go:37`**：`_ = config.ApplyFileDefaults("")` 当 `config.json` 存在但 JSON 语法损坏时静默丢弃错误。建议对非 `os.IsNotExist` 错误输出一行 stderr warning。
3. **`internal/mcpserver/http.go:110`**：`go func() { _ = srv.Serve(ln) }()` 若监听异常退出（非 `http.ErrServerClosed`）无日志记录。
4. **`tools/config-ui/service.go`（19 处 `cfg, _, _ := cfgstore.Load(...)`）**：结合 `8ab8d8f` 的 `clampBounds` 已避免越界导致整份配置丢失，但 JSON 语法损坏时 UI 仍会静默回退默认值；可考虑在 `CheckStatus` 健康报告中增加一条 `config.json` 解析状态检查（非阻塞）。

---

## 四、文档收敛与过程态清理 — **条件通过（交 Owner 裁决，本次未删除任何文件）**

### 4.1 建议长期保留
| 文件/目录 | 大小 | 理由 |
| :--- | :--- | :--- |
| `README.md` / `README.zh-CN.md` | 6.4K / 5.9K | 项目入口文档（**需在提 PR 前修正 `orca-slot-wrapper.sh` 过期引用并补齐新特性**）。 |
| `docs/config-ui-design.md` | 56K | Config UI 权威设计文档（本机路径已脱敏）。 |
| `docs/research/*.md`（4 篇） | 52K | 深度技术调研（MCP 沙盒/存储/只读标注/工具对齐），高参考价值（本机路径已脱敏）。 |
| `docs/pre-pr-review.md`（本报告） | ~12K | 可选：PR 合并前作为评审附件，合并后可移至 PR Description 或归档。 |

### 4.2 建议清理的过程态文件（**需 Owner 确认后执行删除**）
| 文件/目录 | 大小 | 清理理由 |
| :--- | :--- | :--- |
| `docs/e2e-screenshots/`（21 张 PNG） | **4.0 MB** | 多轮过程态 E2E 截图，体积大且属于临时取证，不应长期污染 git 历史。 |
| `docs/e2e-report-config-ui.md` | 44K | 5 轮过程态 E2E 日志，含本机路径/PID/时间戳，建议贴到 PR 评论而非入库。 |
| `docs/config-ui-e2e-cases.md` | 8K | 早期 E2E 用例草稿，已被实际单测与本报告第六维验收剧本覆盖。 |
| `docs/ui-hifi/proposal-b-hifi-v1.bak.html` | ~60K | 明确的历史备份文件（`.bak.html`），应删除。 |
| `docs/ui-hifi/`（其余文件） | ~124K | 高保真静态 HTML 原型，已落地至 `tools/config-ui/frontend/index.html`，建议归档或删除。 |
| `docs/ui-proposals/`（含 `quick-settings-v2/` 及未跟踪 `.DS_Store`） | 212K | 早期 3 套比选 HTML 原型，方案已定型落地，建议删除。 |
| `docs/takeover-ux-proposal.html` | 28K | 接管交互静态原型，已落地实现，建议删除。 |

---

## 五、安全、隐私与依赖卫生 — **条件通过**

### 5.1 密钥与敏感信息扫描
- 全仓扫描 API Key / Token / Bearer / Private Key：**0 命中（PASS）**。
- `mcp_config.json` 强制 `0600` + 拒绝 symlink；HTTP MCP 强制校验仅允许绑定 `127.0.0.1` / `::1` / `localhost`（`internal/mcpserver/http.go:93`），拒绝公网/局域网暴露。

### 5.2 本机绝对路径 / 用户名泄露（**P1 — 已全部脱敏处理**）
初审检出的 5 处含本机用户名的文件已全部脱敏或随过程态清理移除：
1. `tools/config-ui/internal/acpclient/client_test.go:135` → 已脱敏为 `/Users/test/...`
2. `tools/config-ui/internal/installer/installer_test.go:233` → 已脱敏为 `/Users/test/...`
3. `docs/config-ui-design.md` → 已脱敏为 `~/...`
4. `docs/research/gemini-mcp-sandbox-research.md` → 已脱敏为 `/Users/<user>/...`
5. `docs/e2e-report-config-ui.md` → 已按第四维裁决移除

### 5.3 构建产物与大文件
- `.gitignore` 已正确忽略 `bin/`、`tools/config-ui/dist/`、`.debug/`、`*.log`、`.DS_Store`（本地工作区存在未跟踪的 `docs/ui-proposals/.DS_Store`，未被 git 跟踪）。
- 唯一入库大体积二进制群为 `docs/e2e-screenshots/*.png`（21 个文件合计 **4.0 MB**），建议按第四维清理。

### 5.4 依赖与静态检查（`go vet` / `go.mod`）
- **根 module `go.mod`**：仅 1 个直接依赖 `github.com/modelcontextprotocol/go-sdk v1.6.1`，干净精简；`go vet ./...` **0 告警**。
- **`tools/config-ui/go.mod`**：仅 2 个直接依赖 `github.com/ebitengine/purego v0.11.1`、`github.com/egoist/mygo v1.0.0-beta.14`，无多余依赖；但存在两项问题：
  1. **`go vet ./...` 告警（P2 — 已修）**：`tools/config-ui/sys_settings_darwin.go:131-133` 已改用 `readSymUintptr` 封装消除 3 处 `possible misuse of unsafe.Pointer`，双 module `go vet ./...` 现已 0 告警。
  2. **`go 1.27.3` 版本声明（已核验保留）**：实测上游依赖 `github.com/egoist/mygo@v1.0.0-beta.14` 强制要求 `go >= 1.27.3`，因此 `tools/config-ui/go.mod` 必须保持 `go 1.27.3`（Go 自动 toolchain 兼容），根 module 保持 `go 1.25.0`。

---

## 六、人类优化版连贯人工端到端验收剧本 — **PASS**

### 0. 前置状态确认（一次性检查）
- **Config UI 客户端状态**：已确认 `GeminiACPConfig.app` 当前正在运行（`pid 66459`，路径 `tools/config-ui/dist/darwin-arm64/GeminiACPConfig.app`，启动于 `23:33`）。
  - *注*：磁盘上的 `tools/config-ui/dist/darwin-arm64/GeminiACPConfig.app` 已于 `00:17` 重新构建（包含 `8ab8d8f` 的 Clamp 修复）；如需验收最新二进制，可直接关闭当前窗口后执行一次 `open tools/config-ui/dist/darwin-arm64/GeminiACPConfig.app` 交 launchd 托管启动。
- **一次性准备**：保持 Veneer Gemini.app 处于登录可用状态，无需手工改写任何 JSON 文件，全程按以下动线一次串联完成。

---

### 步骤 1：快速设置 4 步（约 2 分钟）
- **操作**：在已打开的 `GeminiACPConfig.app` 中停留在「快速设置」页，自上而下依次查看并完成 4 张卡片：
  1. 检查 `gemini-desktop-acp` / `gemini-ax-helper` / Gemini.app 探测状态；
  2. 核对 macOS 辅助功能（Accessibility）权限为已授权；
  3. 点击「内置本地 MCP（`@gemini-local-mcp`）」展开免责声明，勾选确认后点击「一键启用」；
  4. 在「偏好设置」确认默认模型、最大并发（默认 `10`）、单轮超时（默认 `7200` 秒），顺手把超时改为 `10` 点保存验证报错拦截，再改回 `7200`（或 `5000`）保存。
- **预期**：
  - 前 3 步状态指示依次变绿；
  - 输入 `10` 保存弹出红色错误提示（范围 `[30, 86400]`）且未落盘；改回合法值后保存成功；
  - `~/.gemini/config/mcp_config.json` 中写入 `"command": "http://127.0.0.1:47321/mcp"` 且权限为 `0600`。
- **异常红旗**：
  - 辅助功能明明已开却持续报未授权；
  - 启用 MCP 时触发系统钥匙串/沙盒拦截弹窗，或把 `mcp_config.json` 写成 `0644` / 丢弃了你原有的其他 MCP 配置；
  - 输入 `10` 居然保存成功。

---

### 步骤 2：聊天测试与侧边栏老会话续聊（约 2 分钟）
- **操作**：直接切到 Config UI 左侧「聊天测试」页：
  1. 发送一句短提示（如 `回复 OK 即可`），观察流式输出与完成状态；
  2. 紧接着在同一会话发第二句（如 `上一句我让你回复什么？`）验证续聊上下文；
  3. 若侧边栏已有 20+ 条历史会话，切到一条很靠后的老会话发起一次续聊（或通过 Orca 历史会话触发续聊）。
- **预期**：
  - 第一句新建会话并流式返回 `OK`；
  - 第二句命中同一会话并正确复述上下文；
  - 老会话能自动滚入视口并成功切换，**不会**报 `code 14: failed to switch to target conversation in sidebar`，更不会把消息错发到其他会话。
- **异常红旗**：
  - 聊天页白屏、发送后一直卡在「思考中」无流式更新；
  - 续聊老会话报 code 14，或消息被发到了当前打开的无关会话里。

---

### 步骤 3：人工接管与恢复（约 1 分钟）
- **操作**：在刚才的「聊天测试」页发一个稍长任务（如 `详细列举 20 条 Go 并发最佳实践`），在 Gemini 生成期间**主动移动鼠标并点击 Gemini.app 窗口或滚轮滚动**，等待几秒观察悬浮提示条/聊天页横幅，随后停止操作或点击「恢复接管」。
- **预期**：
  - 键鼠活动后自动触发暂停接管（出现暂停横幅/状态提示），ACP 停止与人争抢焦点/窗口；
  - 停止人工操作超过 `auto_pause_resume_sec`（默认 5 秒）或点击恢复后，流程平滑继续并完成收尾返回结果。
- **异常红旗**：
  - 人工操作时窗口被反复抢焦点、鼠标/输入被打断；
  - 触发暂停后永久卡死无法恢复。

---

### 步骤 4：Orca 接入验证（约 1 分钟）
- **操作**：切到 Config UI「客户端接入」页，检查 Orca 槽位状态（若未接入则点一键配置），然后直接在 Orca 中打开 Gemini 槽位发一条测试消息。
- **预期**：
  - Orca 槽位命令直接指向 `gemini-desktop-acp`（不再出现已删除的 `orca-slot-wrapper.sh`）；
  - Orca 内发送消息能正常建立 ACP 会话并收到回复。
- **异常红旗**：
  - Orca 报 `--version` 探测失败或找不到 `orca-slot-wrapper.sh`；
  - 并发开 2 个 Orca 槽位时第二个进程因端口 `47321` 冲突而报错退出（正常应静默复用已健康的 loopback HTTP MCP）。

---

### 步骤 5：内置 HTTP MCP 读业务目录与后台任务（约 2 分钟）
- **操作**：在刚才已打开的 Orca Gemini 对话（或 Gemini.app 对话）中，让 `@gemini-local-mcp` 顺序执行两件事：
  1. 读取当前工作区目录列表与 `go.mod`（验证绕开 Gemini.app Seatbelt 沙盒无 EPERM）；
  2. 执行一个耗时 20 秒的命令（如 `for i in 1 2 3 4; do echo tick-$i; sleep 5; done`），观察其在 ~15 秒自动转后台返回 `task_id` 与 `log_path`，再用 `manage_shell_task` 查看 `status`/`wait` 并提前 `kill`（或等其跑完）。
- **预期**：
  - 读业务目录直接成功，无 `Operation not permitted (EPERM)`；
  - 长命令在 15 秒时干净转为后台返回 `task_id`（不报 `CLIENT_TIMEOUT`）；
  - `manage_shell_task` 可查到状态与 tail 日志，`kill` 后无残留子进程；
  - 若使用 `send_input` 交互，返回文本附带异步延迟提示，紧接 `wait` 能读到子进程输出。
- **异常红旗**：
  - 读业务目录报 `EPERM` 或 `connection refused`（说明 HTTP MCP 未随 ACP 进程启动或 `mcp_config.json` 仍为旧 stdio 条目）；
  - 长命令在 15 秒处直接超时失败而非转后台；
  - `kill` 后 `pgrep` 仍见残留子进程。
