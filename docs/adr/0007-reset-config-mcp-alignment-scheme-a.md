# ADR-0007: 恢复默认配置与已安装 MCP 双向对齐（Scheme A）

- **状态**：Accepted
- **日期**：2026-12-27

## 背景

用户在 Config UI 中点击「恢复默认」时，若无脑将 `preferred_tool` 清空为空字符串，会导致已经一键启用 `@gemini-local-mcp` 的用户无意中断开默认 MCP 注入，后续对话重新落回原生文件夹授权弹窗；反之，若用户已停用 MCP，则不应保留失效的 `@gemini-local-mcp` 注入。

## 决策

在 `tools/config-ui/service.go` 的 `ResetConfig()` 中采用 **Scheme A（与本地已注册 MCP 状态双向对齐）**：
- 重置时先检测 `installer.IsRegisteredInMCPConfig(...) || installer.IsRegisteredInSettings(...)`；
- **若内置 MCP 已注册**：恢复其余字段为默认值（`max_concurrency=10`、`turn_timeout_sec=7200` 等），同时**保留** `preferred_tool="@gemini-local-mcp"` 及已记录的免责声明/连接时间戳元数据（`mcp_disclaimer_accepted_at`、`mcp_app_connected_at`）；
- **若内置 MCP 未注册/已停用**：将 `preferred_tool` 正常清为空字符串 `""`。

## 权衡与后果

- **收益**：用户心理预期一致——「恢复默认」重置偏好参数，不会静默破坏已安装的内置 MCP 能力；停用 MCP 后再恢复默认也能干净归零。
