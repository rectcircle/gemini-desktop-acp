# Changelog / 更新日志

本文件记录 Gemini ACP 的重要变更。遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 与 [语义化版本](https://semver.org/lang/zh-CN/) 规范，每个版本同时提供中文和英文说明。

This file records notable changes to Gemini ACP. It follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/), providing both Chinese and English release notes.

## [Unreleased]

### 新增

- 新增极简后台更新检查（`launchd` LaunchAgent，按需唤醒、零常驻内存）与应用内更新提示条，支持通过官网多文件隐藏元数据校验 SHA-256、社区免费 GitHub 代理加速下载以及 Homebrew Cask 安装分流引导。
- 新增标准化 `CHANGELOG.md` 与 GitHub Release 代理下载表格自动生成流程。

### Added

- Add a lightweight background update checker (`launchd` LaunchAgent with on-demand wakeups and zero resident memory) and an in-app update banner, with SHA-256 verification from website metadata, community GitHub proxy downloads, and Homebrew Cask upgrade guidance.
- Add standardized `CHANGELOG.md` tracking and automatic GitHub Release proxy download tables.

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
