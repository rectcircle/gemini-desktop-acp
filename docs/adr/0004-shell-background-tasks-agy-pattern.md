# ADR-0004: 后台 Shell 任务采用 agy 非阻塞模式（自动转后台 + `manage_shell_task`）

- **状态**：Accepted
- **日期**：2026-12-27
- **相关调研**：[gemini-cli-antigravity-tools-alignment.md](../research/gemini-cli-antigravity-tools-alignment.md)

## 背景

`run_shell_command` 此前为纯同步阻塞执行。当编译、单测、依赖安装或 dev server 等命令超过 MCP 客户端工具超时（常见 15s–30s）时，调用直接触发 `CLIENT_TIMEOUT`，日志丢失且无法交互或终止残留子进程树。

## 决策

参照 Antigravity（agy）非阻塞命令执行范式，在 `internal/mcpserver/tasks.go` 与 `server.go` 实现：
1. **`run_shell_command` 增强**：新增 `wait_ms`（默认 `15000`，上限 `30000`）、`background`（`true` 时仅探测 500ms 捕获秒挂后立即转后台）、`timeout_sec`（总寿命上限）。
   - 短命令在 `wait_ms` 内完成走纯内存快路径（零磁盘文件）；
   - 超时未结束自动升级为后台任务，通过 `hybridLogWriter` 将内存缓冲无缝刷入 `~/.local/share/gemini-desktop-acp/state/tasks/<task_id>.log`，立即返回 `task_id`、`pid`、`log_path` 与 tail 输出。
2. **新增第 8 工具 `manage_shell_task`**：提供 `list` / `status` / `wait` / `send_input` / `kill` 五个动作：
   - 每个任务运行在独立进程组（`Setpgid: true`），`kill` 按 `SIGTERM -> 1.5s -> SIGKILL` 终止整棵进程树防止孤儿进程；
   - `send_input` 异步写入 stdin 管道（并在工具描述与返回文案中提示存在短暂 IPC 延迟，建议使用 `wait` 动作读取响应）；
   - 服务关闭时 `CleanupAll()` 统一清理活跃后台任务，已完成任务保留最近 50 条并自动 prune 日志。

## 权衡与后果

- **收益**：彻底消除长命令 `CLIENT_TIMEOUT`，支持全量日志按需 `read_file`/`grep_search` 查看、交互输入与干净终止。
- **边界**：匿名管道下不模拟 PTY，若未来存在强交互 TUI/REPL 需求再另行评估 PTY 扩展。
