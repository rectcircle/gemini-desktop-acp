# Architecture Decision Records (ADR)

本目录记录 `gemini-desktop-acp`（含 Config UI 与内置 MCP）在演进过程中的核心架构与产品决策，按时间与编号追加。

| 编号 | 标题 | 状态 | 关联模块 |
| :--- | :--- | :--- | :--- |
| [0001](./0001-mcp-readonly-annotations.md) | 全部 7+1 内置 MCP 工具统一标注只读注解（`readOnlyHint=true`） | Accepted | `internal/mcpserver` |
| [0002](./0002-mcp-config-json-path-b.md) | 使用 `~/.gemini/config/mcp_config.json`（Path B）取代 AX UI 自动化安装 MCP | Accepted | `tools/config-ui/internal/installer` |
| [0003](./0003-loopback-http-mcp-sandbox-bypass.md) | 使用 loopback Streamable HTTP MCP 绕开 Gemini.app Seatbelt 沙盒 | Accepted | `internal/mcpserver`, `cmd/gemini-desktop-acp`, `installer` |
| [0004](./0004-shell-background-tasks-agy-pattern.md) | 后台 Shell 任务采用 agy 非阻塞模式（自动转后台 + `manage_shell_task`） | Accepted | `internal/mcpserver/tasks.go` |
| [0005](./0005-config-load-clamp-vs-validate.md) | `config.Load` 路径独立 `clampBounds` 夹取而不调用 `Validate` 拒绝 | Accepted | `internal/config`, `tools/config-ui/internal/cfgstore` |
| [0006](./0006-sidebar-virtualized-conversation-switching.md) | 侧边栏老会话切换五级策略 + 自顶向下 `AXOutline` 解析与渐进滚动 | Accepted | `internal/geminiui/driver.go` |
| [0007](./0007-reset-config-mcp-alignment-scheme-a.md) | 恢复默认配置与已安装 MCP 双向对齐（Scheme A） | Accepted | `tools/config-ui/service.go` |
| [0008](./0008-takeover-auto-pause-and-resume-ux.md) | 产品级人工接管自动暂停与恢复接管入口设计 | Accepted | `internal/takeover`, `tools/config-ui` |
| [0009](./0009-task-done-retry-and-owner-recovery.md) | Task 模式裸 `DONE` 回退防护（延迟重试与 `.task-owner` 安全恢复） | Accepted | `internal/runner/runner.go` |
| [0010](./0010-update-check-ux-and-mygo-runtime-guardrails.md) | 更新检查 UX、并发竞速下载与 MyGo 运行时护栏 | Accepted | `tools/config-ui/internal/updater`, `cfgstore`, `update_dialog.go`, `main.go` |
| [0011](./0011-brew-cask-quarantine-and-source-build-guidance.md) | AD HOC 签名下的 Homebrew Cask 去隔离标记与源码自行编译指引 | Accepted | `Casks/gemini-acp.rb`, `README.md`, `website/` |
| [0012](./0012-auto-install-app-replacement-and-fallback.md) | 无证书前提下的 brew 式自动原地安装（auto-install）与异常回退 | Accepted | `tools/config-ui/internal/updater/self_install.go`, `update_service.go`, `update_dialog.go` |
| [0013](./0013-brew-copied-disk-version-poll-auto-close.md) | Homebrew 安装源复制命令后轮询磁盘版本自动关闭更新弹窗 | Accepted | `tools/config-ui/internal/updater/brew_version.go`, `update_dialog.go` |
| [0014](./0014-dual-track-build-number-and-meta-build-field.md) | CFBundleVersion 单调 Build 号双轨与 `_meta` build 附加字段 | Accepted | `scripts/resolve-version.sh`, `package-release.sh`, `sync-release-metadata.py`, `release.yml`, `updater/client.go` |
| [0015](./0015-macos-multi-task-crosstalk-fix-invariants.md) | macOS 多任务串扰修复不变量（严格当前会话判定、进度发射门控、dispatch 锁保护） | Accepted | `internal/geminiui/driver.go`, `internal/runner/runner.go`, `internal/pool/pool.go`, `internal/mcpserver/tasks.go` |
| [0016](./0016-mcp-unavailable-error-chain-restoration.md) | MCP 不可用错误链路恢复原设计行为（结构化错误 + 遮罩真实 PID，不新增 UI 形态） | Accepted | `internal/runner/runner.go`, `internal/acp/server.go`, `tools/config-ui` |
| [0017](./0017-dispatch-bounded-timeouts-and-lock-release.md) | dispatch/巡检/读回复有界超时与 dispatch.lock 必然释放 | Accepted | `internal/runner/runner.go` |
| [0018](./0018-tool-call-visibility-observer-and-audit-tailer.md) | tool_call 透出——进程内 observer + 跨进程审计 tailer，与 agent_thought_chunk 的边界 | Superseded by 0020 | `internal/mcpserver/audit.go`, `internal/runner/runner.go`, `internal/acp/server.go` |
| [0019](./0019-e2e-gate-exemption-and-release-backfill.md) | E2E 门禁豁免口径——先 commit、发版前补真实 GUI E2E | Accepted | 流程决策 |
| [0020](./0020-thought-chunk-unique-message-id-over-tool-call-tailer.md) | 用每条 `agent_thought_chunk` 独立 `messageId` 取代 `tool_call` observer 与跨进程审计 tailer | Accepted | `internal/acp/server.go` |
| [0021](./0021-turn-id-per-turn-audit-tool-call-visibility-and-ax-progress-fix.md) | 全链路 `turn_id` 复用审计单轨透出 `tool_call` 与 AX 实时思考进度修复 | Accepted | `internal/mcpserver`, `internal/runner`, `internal/acp`, `internal/geminiui` |
