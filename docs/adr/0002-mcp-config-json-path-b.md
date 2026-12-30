# ADR-0002: 使用 `~/.gemini/config/mcp_config.json`（Path B）取代 AX UI 自动化安装 MCP

- **状态**：Accepted
- **日期**：2026-12-27
- **相关调研**：[gemini-app-mcp-storage-research.md](../research/gemini-app-mcp-storage-research.md)

## 背景

早期设想通过修改 Gemini.app 私有数据目录或通过 Accessibility（AX）UI 自动化点击 Gemini.app 设置页来注册内置 MCP：
- 私有目录 `~/Library/Application Support/com.google.GeminiMacOS/` 受 macOS App Data Protection（`kTCCServiceSystemPolicyAppData`）保护，第三方进程无法读写；
- AX 自动化驱动设置页脆弱、易受窗口焦点/多语言文案/升级改版干扰，且强依赖无障碍权限。

通过只读分析 Gemini.app `McpServerRegistry`，发现其原生监听 `~/.gemini/config/mcp_config.json`（来源 `CUSTOM_LOCAL_MCP_SOURCE_MCP_CONFIG_JSON`），热重载生效且带有严格安全校验（普通文件、拒绝 symlink、权限必须为 `0600`）。

## 决策

采用 **Path B（`~/.gemini/config/mcp_config.json` 文件通道）** 作为 Gemini.app 内置 MCP 的主安装路径，取代 AX UI 自动化：
- `tools/config-ui/internal/installer` 提供 `MergeMCPConfigJSON`、`VerifyMCPConfigJSON`、`IsRegisteredInMCPConfig`、`RemoveFromMCPConfigJSON`；
- 写入前自动备份并保留用户原有第三方 `mcpServers` 条目，强制原子写 + `0600` 权限 + 拒绝软链接；
- 保留 Path A（`~/.gemini/settings.json`）作为 Gemini CLI 兼容通道，卸载/检测双路径兼容。

## 权衡与后果

- **收益**：免无障碍权限即可一键安装/停用内置 MCP，支持热重载、幂等、可回滚，彻底摆脱易碎的设置页 UI 自动化。
- **约束**：必须严格维持 `0600` 权限与普通文件属性，否则 Gemini.app 会拒绝加载该配置文件。
