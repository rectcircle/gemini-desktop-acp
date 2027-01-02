# Changelog / 更新日志

本文件记录 Gemini ACP 的重要变更。遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 与 [语义化版本](https://semver.org/lang/zh-CN/) 规范，每个版本同时提供中文和英文说明。

This file records notable changes to Gemini ACP. It follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/), providing both Chinese and English release notes.

## [Unreleased]

## [0.1.2] - 2027-01-02

### 新增

- 新增全链路 `turn_id` 审计单轨的 `tool_call` / `tool_call_update` 进度透出：MCP 工具调用以结构化卡片实时展示（约 1.5s 内可见，含主参数与多行结果），审计按轮次落盘 `audit/turns/<turn_id>.jsonl`（0600/0700 权限、14 天自动清理），同仓库并发精准隔离，`turn_id` 缺失或非法时宽容降级写入每日审计文件。
- 新增每条 `agent_thought_chunk` 独立 `messageId`，思考进度在 Orca 会话中持续刷新，消除 10 分钟 no-progress 误报。

### 修复

- 修复 macOS 多任务串扰：严格当前会话判定（空 `convID` 不再误判为当前会话）、进度发射门控、读后双检丢弃脏读、`StopConv` 以 `dispatch.lock` 保护，杜绝跨会话进度/回复串读。
- 修复 MCP 不可用时的错误提示链路、dispatch 超时未释放锁、端口 bind 无重试等问题。
- 修复每轮开始前 24~31 秒思考进度不刷新：`extractLatestProgressSteps` 优先按 `userMessage.` 前缀定位用户消息行（助手行自身的 `AXHeading` 不再错位），新建会话派发后补选中确保首轮轮询立即命中。
- 修复 config-ui 自动安装信任旧版缓存的 `~/Downloads` DMG 路径触发 macOS TCC 授权失败：下载路径校验必须位于受管目录内，`hdiutil attach` 增加 `-noverify` 与可诊断失败信息。

### Added

- Add `tool_call` / `tool_call_update` progress visibility via a per-turn audit single track: MCP tool calls appear as structured cards within ~1.5s (main parameters and multi-line results), audits land per turn at `audit/turns/<turn_id>.jsonl` (0600/0700 permissions, 14-day pruning) with exact isolation under same-repo concurrency, and missing/invalid `turn_id` degrades gracefully to the daily audit file.
- Add a unique `messageId` per `agent_thought_chunk` so thinking progress keeps streaming in Orca sessions, eliminating false 10-minute no-progress alerts.

### Fixed

- Fix macOS multi-task crosstalk: strict current-conversation detection (empty `convID` is no longer treated as current), progress emission gating, post-read double-check discarding dirty reads, and `dispatch.lock` protection for `StopConv`.
- Fix the MCP-unavailable error path, dispatch timeouts that failed to release the lock, and port bind without retry.
- Fix 24–31s stale thinking progress at each turn start: `extractLatestProgressSteps` now locates the user message row via the `userMessage.` identifier prefix (assistant rows carrying their own `AXHeading` no longer misalign it), and newly created conversations get selected right after dispatch so the first poll hits immediately.
- Fix config-ui auto-install trusting legacy cached `~/Downloads` DMG paths that triggered macOS TCC failures: download paths must reside in the managed directory, and `hdiutil attach` gains `-noverify` with diagnosable failure messages.

## [0.1.1] - 2027-01-01

### 新增

- 新增极简后台更新检查（`launchd` LaunchAgent，按需唤醒、零常驻内存）与应用内更新提示条，支持通过官网多文件隐藏元数据校验 SHA-256、社区免费 GitHub 代理加速下载以及 Homebrew Cask 安装分流引导。
- 新增 MyGo 原生更新弹窗（零 WebView、中英双语实时重渲染），支持全候选源并发竞速下载（3 秒窗口保留最快流、SHA-256 失败自动回退下一候选）与下载中随时取消并清理临时文件。
- 新增无证书前提下的 brew 式自动原地安装（auto-install）：更新缓存迁至 `share/updates` 规避 `~/Downloads` TCC 弹窗，SHA-256 校验通过后单击「重启并安装」自动完成优雅退出、原子备份替换、`lsregister` 重注册与重启，不满足条件或异常时自动回滚并回退至打开 DMG 安装。
- 新增 Homebrew 安装源复制升级命令后的磁盘版本后台轮询（3 秒间隔、30 分钟上限），检测到已升级至最新版本时自动静默关闭更新弹窗。
- 新增 Build number 双轨（`CFBundleVersion` 默认取 `git rev-list --count HEAD` 并支持 `BUILD_NUMBER` / `CF_BUNDLE_VERSION` 覆盖）与 `_meta` 向后兼容附加 `build` 字段。
- 新增标准化 `CHANGELOG.md` 与 GitHub Release 代理下载表格自动生成流程。

### 修复

- 修复 `Casks/gemini-acp.rb` 中已弃用的 `depends_on macos: ">= :sequoia"` 语法为 `depends_on macos: :sequoia`。

### Added

- Add a lightweight background update checker (`launchd` LaunchAgent with on-demand wakeups and zero resident memory) and an in-app update banner, with SHA-256 verification from website metadata, community GitHub proxy downloads, and Homebrew Cask upgrade guidance.
- Add a native MyGo update dialog (zero WebView, live bilingual re-rendering) with concurrent multi-source download racing (3-second window keeping the fastest stream, automatic fallback on SHA-256 mismatch) and mid-download cancellation with temporary file cleanup.
- Add brew-style in-place auto-install: move update downloads to `share/updates` to avoid `~/Downloads` TCC prompts, let users click "Restart & Install" after SHA-256 verification to gracefully quit, atomically backup and swap `.app`, re-register via `lsregister`, and relaunch, with automatic rollback and DMG fallback on gate or swap failure.
- Add background on-disk version polling (3s interval, 30-minute cap) after copying the Homebrew upgrade command so the update dialog silently auto-closes once the disk bundle reaches the latest version.
- Add dual-track build numbers (`CFBundleVersion` defaults to `git rev-list --count HEAD` with `BUILD_NUMBER` / `CF_BUNDLE_VERSION` overrides) and an additive `build` field in `_meta` release metadata.
- Add standardized `CHANGELOG.md` tracking and automatic GitHub Release proxy download tables.

### Fixed

- Fix deprecated `depends_on macos: ">= :sequoia"` syntax in `Casks/gemini-acp.rb` to `depends_on macos: :sequoia`.

## [0.1.0] - 2026-12-30

### 新增

- 发布首个公开版本 Gemini ACP，支持从 Orca 及 ACP 兼容工作区驱动 macOS Gemini Desktop。
- 提供原生 macOS 配置工具（Gemini ACP.app），支持一键诊断、辅助功能引导、内置 MCP 配置、模型与偏好设置及中英双语界面。
- 支持桥接进程端口热切、高级 loopback MCP 端口配置、接管遮罩与启动性能优化。
- 提供 GitHub Releases 独立安装包（`.dmg` / `.tar.gz`）与 Homebrew Cask 分发支持。

### Added

- Initial public release of Gemini ACP for driving macOS Gemini Desktop from Orca and ACP-compatible workspaces.
- Provide the native macOS configuration app (`Gemini ACP.app`) with one-click diagnostics, Accessibility guidance, built-in MCP setup, model and preference controls, and Chinese/English localization.
- Support hot-switching bridge ports, configurable loopback MCP ports, takeover overlays, and startup responsiveness improvements.
- Distribute macOS `.dmg` / `.tar.gz` packages via GitHub Releases and Homebrew Cask.
