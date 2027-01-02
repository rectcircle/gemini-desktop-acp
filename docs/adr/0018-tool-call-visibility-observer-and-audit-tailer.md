# ADR-0018: tool_call 透出——进程内 observer + 跨进程审计 tailer，与 agent_thought_chunk 的边界

- **状态**：Superseded by [ADR-0020](./0020-thought-chunk-unique-message-id-over-tool-call-tailer.md)（2027-01-02：经 Orca 源码与运行态 DB 实证，10 分钟 no-progress 误报根因为 `agent_thought_chunk` 未带 `messageId` 导致未触发 `journal_events` 发布；已撤回本 ADR 的 observer/tailer/作用域过滤实现，改由每条 `agent_thought_chunk` 携带独立 `messageId` 解决）
- **日期**：2027-01-02
- **关联提交**：`0b55dc2`（跟进台账 #7）
- **关联模块**：`internal/mcpserver/audit.go`、`internal/runner/runner.go`、`internal/acp/server.go`

## 背景

内置 MCP 工具调用被 ACP 封装折进「思考中」后对外完全不可见：worker 实际一直在执行 toolcall，Orca/Config UI 却长时间无进度，no-progress 告警误报卡死（G1 复测实证）。需要在不破坏既有 `agent_thought_chunk` 状态流的前提下，把结构化工具调用生命周期透出为 ACP `tool_call` / `tool_call_update`。

## 决策

1. **双来源事件**：
   - **进程内 observer**：`mcpserver` 新增进程级订阅总线（`SubscribeToolEvents`/`emitToolEvent`），`auditedTool` 包装器在调用开始发 `in_progress`、结束发 `completed`/`failed`（含 `toolCallId`/`kind`/`title`/`duration_ms`/`summary|error`）。本进程托管 loopback MCP 时走此路径。
   - **跨进程审计 tailer**：本进程处于 `reused` 状态（MCP 由 peer 托管）时，runner 按轮询 tick tail 当日审计 JSONL（`<auditDir>/<date>.jsonl`，offset 增量读、日切重置、文件缩短回绕），把 `AuditRecord` 转成同构 `ToolCallEvent`。审计日志复用既有 14 天保留机制，不新增存储。
2. **作用域过滤**：两条来源的事件统一经 `toolEventMatchesScope`（事件 `Path`/`Cwd` 必须落在本会话 `cwd` 或 `hubDir` 内，空字段放行）过滤，杜绝多仓库并发时的跨会话串扰。
3. **ACP 透出边界**：`tool_call`（新调用，`in_progress`/`pending`）与 `tool_call_update`（后续状态）用标准 `sessionUpdate` 类型；**原生工具/状态文案仍走 `agent_thought_chunk`**——runner 的 `notify()` 进度（锁获取、派发、自动批准、轮询错误计数）不改为 tool_call，避免 UI 把编排状态误当成工具执行。`rawOutput` 仅携带 `summary`/`error` + `duration_ms` 摘要，不透传完整工具输出（防刷屏，完整内容在 `result.md` 与审计日志）。
4. **ID 命名空间**：进程内事件 `mcp-<seq>`、tailer 事件 `mcp-audit-<seq>`，跨来源不冲突；tailer 只 tail 新写入（初始 offset=文件当前大小），不回放历史。

## 权衡与后果

- **为何 not 让 Gemini 回传工具事件**：Gemini.app 侧无此通道；loopback MCP 的服务端是工具执行的唯一权威观测点。
- **tailer 精度**：复用场景下事件粒度 = 审计日志写入粒度（调用完成后可见终态；`in_progress` 帧仅本进程托管时可见），可接受——排障目标是「证明在干活」而非实时流。
- **验证状态**：单测 + headless wire E2E（B1-08：托管路径 `tool_call(in_progress)`+`tool_call_update(completed)` 按序、字段完整、越界路径被作用域过滤；B1-09：复用路径经审计 tailer 单事件透出、零跨仓库串扰）全绿。