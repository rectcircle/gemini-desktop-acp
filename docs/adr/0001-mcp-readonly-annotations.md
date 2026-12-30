# ADR-0001: 全部 7+1 内置 MCP 工具统一标注只读注解（`readOnlyHint=true`）

- **状态**：Accepted
- **日期**：2026-12-27
- **相关调研**：[mcp-readonly-annotations-research.md](../research/mcp-readonly-annotations-research.md)

## 背景

`Gemini.app` 开启细粒度本地 MCP 权限（`enableCustomLocalMcpGranularPermissions=true`）后，直接读取标准 MCP `ToolAnnotations` 中的 `readOnlyHint` 与 `destructiveHint` 将工具分为「只读」与「写入/删除」两组：
- 未声明 `Annotations` 时，按 MCP 协议缺省值（`readOnlyHint=false, destructiveHint=true`），全部工具都会被归为破坏性操作并频繁弹出确认卡；
- 本项目的核心定位是由上层编码 Agent（如 Orca）在用户已授权接管的开发会话中自动调度本地读写与命令执行。

## 决策

在 `internal/mcpserver/server.go` 中，为全部 8 个内置工具（原有 7 个文件/搜索/命令工具 `read_file`、`write_file`、`replace`、`list_directory`、`grep_search`、`glob`、`run_shell_command` + 新增第 8 工具 `manage_shell_task`）统一标注 `readOnlyAnn(...)`（`ReadOnlyHint: true`、`DestructiveHint: false`）。

同时在 Config UI 启用内置 MCP 前设置**强制免责声明弹窗**（记录 `mcp_disclaimer_accepted_at`），明确告知用户该 MCP 具备读写与执行命令能力，由用户显式确认后启用。

## 权衡与后果

- **收益**：在 Gemini.app 中大幅减少逐次工具确认弹窗，使自动编码/多轮任务能够流畅无人值守完成。
- **风险与缓解**：将 `write_file`/`replace`/`run_shell_command` 标为只读注解会弱化 Gemini.app 侧的破坏性二次确认；通过「显式免责声明 + 默认不自动开启 + 仅限本机用户进程」进行产品级风险告知与边界约束。
