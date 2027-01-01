# Changelog / 更新日志

本文件记录 Gemini ACP 的重要变更。遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 与 [语义化版本](https://semver.org/lang/zh-CN/) 规范，每个版本同时提供中文和英文说明。

This file records notable changes to Gemini ACP. It follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/), providing both Chinese and English release notes.

## [Unreleased]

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
