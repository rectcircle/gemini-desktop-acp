# ADR-0020: 用每条 `agent_thought_chunk` 独立 `messageId` 取代 `tool_call` observer 与跨进程审计 tailer

- **状态**：Accepted（取代 [ADR-0018](./0018-tool-call-visibility-observer-and-audit-tailer.md)；`messageId` 基线由 [ADR-0021](./0021-turn-id-per-turn-audit-tool-call-visibility-and-ax-progress-fix.md) 保留延续，但其「撤回后 tool_call 不可见」的过渡状态已被修订二推翻——`54dadaa` 起以全链路 `turn_id` 审计单轨恢复 tool_call 透出）
- **日期**：2027-01-02
- **关联模块**：`internal/acp/server.go`、`internal/acp/server_test.go`（并撤回 `0b55dc2` 中 `internal/mcpserver/audit.go`、`internal/runner/runner.go`、`cmd/gemini-desktop-acp/main.go` 的 #7 observer/tailer 代码）

## 背景

在 `0b55dc2`（ADR-0018）中，为解决 Orca 10 分钟 `Worker has made no progress` 误报，引入了三层新机制：进程内 MCP observer、跨进程 JSONL 审计 tailer（`auditLogTailer`）以及目录作用域过滤（`toolEventMatchesScope`），净增 ~400 行代码与测试。

Owner 复审时提出质疑：核心诉求只是避免 Orca 10 分钟误判无进展，为什么不回到问题本质寻找最小化方案？由此触发对 Orca 源码与历史运行数据库的实证排查。

## 排查实证（根因定位）

### 1. 运行态 DB 时间线（`orchestration.db` + `agent-session-domain.db`）

回查 2027-01-01 的 4 次 10 分钟 `Worker has made no progress` 告警：

| 任务 | 启动时间 (UTC) | 触发告警时间 (UTC) | 间隔 | 期间 `agent_thought_chunk` 实际行数 |
| :--- | :--- | :--- | :--- | :--- |
| 阶段 4 重试 (`ctx_8a48df12326c`) | `13:38:54` | `13:48:54` | **10m00s** | 正常推进 |
| G1 复测 (`ctx_f6a5f43bacaf`) | `14:06:02` | `14:16:02` | **10m00s** | 正常推进 |
| G1 复测新进程 (`ctx_ce38987ce389`) | `14:20:56` | `14:30:57` | **10m01s** | **74 行**（含 `Gemini Local MCP：Read file / Run shell command`） |
| Bugfix 批次 1 (`ctx_13ac8aafa398`) | `14:45:01` | `14:55:01` | **10m00s** | **65 行**（含 `Gemini Local MCP：List directory / Run shell command / Read file`） |

进一步检查 `agent-session-domain.db` 的 `journal_events` 发现异常模式（以 `Bugfix 批次 1` 为例）：
- `14:45:01`（`seq=6`）：首条 `agent_thought_chunk` 到达，Orca 创建单个流式 `reasoning` item（`s1`，`revision=1`），发布 1 次 `journal_events`。
- `14:45:01` ~ `14:58:28`（13 分 27 秒）：`gemini-desktop-acp` 持续发出 65 条 `agent_thought_chunk`，但 **`journal_events` 全程 0 次新发布**（`s1` 的 `revision` 始终停留在 `1`）。
- `14:55:01`（启动后精确 10m00s）：触发 `Worker has made no progress`。
- `14:58:28`（`seq=7`）：直到 turn 结束发 `agent_message_chunk` 关闭 `s1` 时，才发布 `revision=2`。

### 2. Orca 源码机制验证

核对 Orca 后端实现（`app.asar` 中 `packed-backend-CqstrrjO.js` 与 `packed-backend-lazy-agents-CNamHHFb.js`）：
1. **监控器判定口径（`ITa`）**：订阅 `observeConversationPublications`（只感知 `journal_events` 发布）。当前 turn 内收到任意主 agent item 发布（除 `providerRetrying` 外，包含 `reasoning`、`message`、`tool-call`），即调用 `recordActivity(t)` 重置计时器；无 running `tool-call` 时超时阈值为 `vS = 600,000ms`（10 分钟），有 running `tool-call` 时为 `Err = 900,000ms`（15 分钟）。监控器对普通工具不检查入参。
2. **为何无 `messageId` 的 `agent_thought_chunk` 不触发发布**：
   - `agent_thought_chunk` 映射为 `{ type: 'text.delta', channel: 'reasoning', item: r.messageKey ? { id: r.messageKey } : i.messageId ? { id: mY(i.messageId, 'reasoning') } : { stream: pY } }`。
   - 不传 `messageId` 时，全部思考行落入同一个匿名流式 item（`{ stream: pY }`）的 `text.delta` 尾缓冲，后续追写不产生新的 `journal_events` 发布，`ITa` 计时器从首条消息后永不重置。
3. **传独立 `messageId` 的确定性行为**：
   - `mOe.key()` 首行优先检查 `t.messageId`：只要带新 `messageId`，即生成独立 item key `mY(t.messageId, 'reasoning')`。
   - `pDe()` 发现该 key 尚无活跃流，走 `n.start(...)` 创建新 `reasoning` item 并立即提交 `e.sink`，**必然触发一次新的 `journal_events` 发布**，从而即时重置 `ITa` 的 10 分钟计时器。

## 决策

1. **撤回 ADR-0018 的 #7 实现**：删除 `internal/mcpserver/audit.go` 的进程内事件总线（`ToolCallEvent`/`SubscribeToolEvents`/`emitToolEvent`/`ToolKind`/`FormatToolTitle`）、`internal/runner/runner.go` 的 `auditLogTailer`/`toolEventMatchesScope`/`OnToolCall`/`AuditDir`/`IsMCPReused`、`cmd/gemini-desktop-acp/main.go` 的 `cfg.IsMCPReused` 接线、`internal/acp/server.go` 的 `OnToolCall` 发射以及对应单测（保留 MCP 审计日志落盘、`#2`/`#5`/`#6` 修复不变）。
2. **每条 `agent_thought_chunk` 分配递增唯一 `messageId`**：在 `internal/acp/server.go` 的 `Server` 增加 `thoughtSeq atomic.Int64`，`OnStatus` 每次发出 `agent_thought_chunk` 时附带 `"messageId": fmt.Sprintf("thought-%s-%d", sess.id, s.thoughtSeq.Add(1))`。

## 权衡与后果

- **收益**：
  - 核心改动从 ~400 行降至 **< 10 行**，彻底消除跨进程文件轮询、offset/日切/截断回绕状态机以及 Pre-PR 报告中的 N4 重放隐患。
  - **覆盖面更广**：单进程托管、多进程 `reused` 副进程、纯深度思考与 MCP 调用阶段全覆盖——只要 Gemini.app 产生新进度行即重置 10 分钟计时器。
  - **无假保活风险**：完全由真实新进度行驱动，无人工定时心跳；若 Gemini.app 真卡死不再输出新行，10 分钟后仍会正常触发 Orca 告警。
  - **协议与客户端兼容**：`messageId` 为 ACP `agent_thought_chunk` 标准可选字段，本仓 `tools/config-ui` 与 Orca 均原生兼容。
- **代价**：
  - 长任务中每条进度行会成为一个独立的 `reasoning` item（若未来希望 UI 更紧凑，可在 `server.go` 按时间窗节流切换 `messageId`，仅需增加数行代码）。
  - Orca 聊天流中不再展示结构化 MCP `tool_call` 卡片（完整工具调用记录仍保留在每日 JSONL 审计日志中）。

## 排查经验沉淀

1. **先查消费端源码与运行态 DB，禁止基于黑盒现象臆测协议语义**：此前先后出现两次误判——先误以为 Orca 忽略 `agent_thought_chunk`，后又误以为追加一条 `agent_thought_chunk` 文本心跳即可重置计时器。真正定位根因靠的是直接核查 `orchestration.db`（4 次告警均精确卡在 `+10m00s`）、`agent-session-domain.db`（65~74 行思考文本期间 0 次 `journal_events` 发布）与 Orca 源码（`ITa` + `mOe.key()` + `pDe()`）。
2. **区分「问题本质」与「临时手段」**：`tool_call` 透出只是最初为绕开无进展告警提出的手段，并非产品硬需求；当手段演变为跨进程审计文件 tailer 时，应先退回本质重新验证最简解。
3. **验证状态**：已补充 `TestACPSessionPromptEmitsUniqueMessageIDPerThoughtChunk` 单测，全仓（含 `tools/config-ui`）`go test -race ./...` 与 `go vet ./...` 全绿。
