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

## Addendum（2027-01-02，批次 1 #6）：bind 有界退避重试与 peer 退出自动接管

**背景**：旧进程占着 47321 时新进程 bind 失败即彻底放弃（仅一行 warning），端口释放后也不回头——本机曾因此整体 MCP 不可用（跟进台账 #6 实证）。同时 `StartWatch` 只在 `config.json` 变化时重试，复用中的 peer 进程退出后无人接管端口。

**追加决策**：
1. **有界指数退避重试**：`NewDynamicLoopbackHTTPWithRetry` 初始 bind 失败不再致命，启动后台重试循环（500ms 起步、×2 封顶 10s、最多 30 次，约 4~5 分钟窗口）；成功时打一条 `recovered loopback bind on <addr> after N retry attempt(s)`，耗尽时打一条 warning 后停止。重试与 `StartWatch`/`SyncNow` 经 `rebindMu` 串行化，同地址重复调度去重（`pendingAddr` + `retryCancel`），`Close` 时必然取消。
2. **peer 退出自动接管**：`StartWatch` tick 中即使 `config.json` 未变，只要当前处于 `reused` 状态也周期性 `EnsureAddr` 复检；peer 健康则继续复用（不抢占），peer 退出则本进程 `net.Listen` 接管属主（`lsof` 属主切换在 1.5s tick 内完成），`/healthz` 与工具调用无中断。
3. **状态机不变量**：`reused` 状态下不做旧端口 drain（对端端口不归自己关）；复用的 peer 失联时先清 `currentStop/reused` 再进入重试，避免「假在线」。

**权衡与后果**：重试窗口有界（30 次）防止无限空转；耗尽后每次 pre-turn `SyncNow` 与 config 变化仍会重新拉起重试循环，长时间占用场景最终自愈。验证：headless E2E B1-06/07 全绿（nc 占用→释放恢复、双进程复用/接管）。
