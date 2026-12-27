# ADR-0003: 使用 loopback Streamable HTTP MCP 绕开 Gemini.app Seatbelt 沙盒

- **状态**：Accepted
- **日期**：2026-12-27
- **相关调研**：[gemini-mcp-sandbox-research.md](../research/gemini-mcp-sandbox-research.md)

## 背景

通过 `~/.gemini/config/mcp_config.json` 以 **stdio 子进程**方式启动本地 MCP 时，Gemini.app 的 `McpServerProcess` 会对子进程套用严格的 macOS Seatbelt `(deny default)` 沙盒（仅放行 `~/.local`、`/tmp`、已挂载目录等极少路径），导致 MCP 读写用户业务代码目录（如 `~/orca`、`~/Workspace`、`~/Documents`）全部报 `EPERM: operation not permitted`。

## 决策

将内置 MCP 从 Gemini.app 托管的 stdio 子进程升级为由 `gemini-desktop-acp` 进程自身托管的 **loopback Streamable HTTP MCP 服务**：
- 在 `internal/mcpserver/http.go` 实现无状态 Streamable HTTP MCP（默认绑定 `127.0.0.1:47321/mcp`，提供 `/healthz`，支持 `GEMINI_DESKTOP_MCP_HTTP_ADDR` 覆盖，强制拒绝非 loopback 地址）；
- `cmd/gemini-desktop-acp` 在 `acp` 与 `ask` 生命周期内自动拉起 HTTP MCP；多并发实例通过 `/healthz` 探测自动复用已有健康实例，不报端口冲突；
- `installer.MergeMCPConfigJSON` 向 `~/.gemini/config/mcp_config.json` 写入 URL 条目 `{"command": "http://127.0.0.1:47321/mcp"}`（自动原地升级旧 stdio 条目）。

## 权衡与后果

- **收益**：MCP 进程运行在用户自身未沙盒化的 `gemini-desktop-acp` 进程内，读写任意业务目录不再触发 Seatbelt `EPERM`；同时继续保留 `gemini-desktop-acp mcp-serve` 的 stdio 模式以兼容命令行客户端。
- **安全边界**：硬编码校验仅允许 `127.0.0.1` / `::1` / `localhost`，拒绝绑定 `0.0.0.0` 或局域网地址；服务随 ACP 进程退出自动停止并清理后台任务。
