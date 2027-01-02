# ADR-0021: 全链路 `turn_id` 复用审计单轨透出 `tool_call` 与 AX 实时思考进度修复

- **状态**：Accepted（补充 [ADR-0020](./0020-thought-chunk-unique-message-id-over-tool-call-tailer.md)，替代已撤回的 [ADR-0018](./0018-tool-call-visibility-observer-and-audit-tailer.md) 复杂双轨方案）
- **日期**：2027-01-02
- **关联模块**：`internal/mcpserver/audit.go`、`internal/mcpserver/server.go`、`internal/runner/runner.go`、`internal/acp/server.go`、`internal/geminiui/driver.go`

## 背景

在 [ADR-0020](./0020-thought-chunk-unique-message-id-over-tool-call-tailer.md) 撤回 ADR-0018 后，每条 `agent_thought_chunk` 独立 `messageId` 彻底消除了 Orca 10 分钟 `no-progress` 误报，但人工验证暴露出两项体验问题：

1. **toolcall 不可见**：UI 进度流中只剩一排「推理」行，看不到 MCP 工具调用的名称、入参、状态与结果。
2. **每轮前 24~31 秒不刷新思考过程**：在 Orca 与 Config UI 聊天测试中，Gemini.app 视觉上已展示「正在深入思考」与工具步骤，但客户端前二十多秒始终停在初始 3 步，随后才突然一次性吐出。

## 决策一：全链路 `turn_id` + 复用 `audit` 单轨透出 `tool_call`

相比 ADR-0018 的「进程内 observer + 跨进程日切 tailer + 目录作用域过滤」（~400 行且同仓库并发仍无法区分），采用更简洁的显式关联单轨方案：

1. **全链路统一命名 `turn_id`**：
   - `runner.RunTurn` 每轮生成唯一 `turn_id`（`turn-<12位hex>`），在 PE 模板、任务目录路径（`tasks/<turn_id>/result.md`）与全部 8 个内置 MCP 工具入参中统一使用 `turn_id`（JSON Schema 标为必填），与 `manage_shell_task` 既有的 `task_id`（后台 shell 任务 ID）彻底隔离，避免模型串概念产生幻觉。
   - **宽容降级**：MCP 服务端对 `turn_id` 做单段安全校验（`^[A-Za-z0-9_-]{4,64}$`，防路径穿越）；若收到空值或非法值，不阻断工具执行，自动降级写入每日文件 `audit/YYYY-MM-DD.jsonl`。
2. **复用现有 `AuditLogger` 单轨落盘（只记一遍）**：
   - 合法 `turn_id` 追加写入 `~/.local/share/gemini-desktop-acp/audit/turns/<turn_id>.jsonl`（权限 `0700`/`0600`）：执行前写 `status: "in_progress"`（含精简/截断后的 `raw_input`），执行后用同一 `call_id` 写 `status: "ok"` 或 `"error"`（含多行结果与 `duration_ms`）。
   - 复用 14 天自动清理（每日文件按文件名日期、`turns/*.jsonl` 按 `ModTime`），与 Config UI「打开审计日志目录」天然兼容。
   - **彻底消除双轨与串扰**：无论单进程托管还是多进程复用（`reused`）MCP 端口，均走同一份文件；单轮只盯固定路径，无跨午夜日切状态机、无目录作用域过滤，同仓库并发 100% 精准隔离。
3. **Runner 增量消费与 ACP 标准帧映射**：
   - `runner.executeAttempt` 搭现有 1.5s 轮询 tick（及退出前 `defer drain`）按单文件 `offset` + 残行缓冲增量读取 `audit/turns/<turn_id>.jsonl`，回调 `req.OnToolCall`。
   - `internal/acp/server.go` 转发 `tool_call`（`in_progress` + `rawInput`）与 `tool_call_update`（`completed`/`failed` + ACP 标准 `content` 文本块 `[{"type":"content","content":{"type":"text","text":...}}]`）。
   - **保留 ADR-0020 基线**：`agent_thought_chunk` 每条独立 `messageId` 保持不变。

### 客户端渲染实测修正沉淀

- **标题不重复拼接参数**：Orca 渲染 `tool_call` 卡片时会在同一行并排展示灰色 `title` 与黑色 `rawInput` 主参数（如 `command`/`file_path`）。`FormatToolTitle` 改为纯动作名（`Run shell command`、`Read file` 等），避免命令/路径重复显示两遍。
- **保留多行内容**：`truncateAuditText` 取消「遇到第一个 `\n` 截断为 `...`」的旧逻辑，改为按字符上限（1600 runes）截断，避免 `exit_code: 0\n...` 与多行脚本被一刀切。
- **使用 ACP 标准 `content` 文本块**：`tool_call_update` 不再把输出包装成自定义 `rawOutput: {"duration_ms":...,"summary":...}` JSON 对象，避免客户端 `JSON.stringify` 导致多行文本中的换行符被转义为字面 `\n`。

## 决策二：修复每轮前 24~31 秒思考进度延迟

### 根因实证

核查 Orca `agent-session-domain.db` 毫秒级时间线发现：`tool-call` 严格按 1.5s 节拍触发（排除轮询卡死），复用已选中对话同样延迟 31s（排除 18s `BgInspectInterval`）。进一步通过 `ConvStatus` 实时 AX 采样定位到真实根因：

- `extractLatestProgressSteps()` 原先通过「包含任意 `AXHeading`」定位最后一条用户消息行（`lastUserIdx`），再扫描 `rows[lastUserIdx+1:]`。
- Gemini.app 在助手行思考初期，**助手行自身也会包含 `AXHeading`**，导致 `lastUserIdx` 错位指到助手行自身、`startIdx = lastUserIdx + 1` 直接跳到尾部空行，前 24~31 秒持续返回 0 条，直到该 `AXHeading` 消失才一次性吐出。

### 修复措施

1. **`extractLatestProgressSteps()` 精准定位用户行**（`internal/geminiui/driver.go`）：优先匹配 Gemini.app 用户消息专属标识 `IDPrefix: "userMessage."`（即 `userMessage.expandButton-userMessage.expandButton`），仅在全表无 `userMessage.` 节点时兜底回退到 `AXHeading`。
2. **新建会话补选中**（`internal/geminiui/driver.go`）：`dispatchOrContinue` 拿到新建会话 `activeConv` 后（仍持有 `dispatch.lock`），若侧边栏行尚未标记 `AXSelected`，顺手补一次选中，确保首轮 1.5s 轮询立即命中 `isCurrentConv`。

## 权衡与验证

- **权衡**：
  - 依赖模型按 Schema 必填项传 `turn_id`（实测 Gemini 严格遵守；偶发漏传/非法值由宽容降级兜底，不降低工具成功率）；
  - 搭现有 1.5s 轮询读取 `turns/<turn_id>.jsonl`，延迟 ≤1.5s，零额外 goroutine/ticker 开销。
- **验证状态**：
  - 新增/更新单测：`TestAuditLoggerPerTurnIsolationAndPruning`、`TestRunnerTailsPerTurnAuditEventsIsolated`、`TestACPSessionPromptEmitsToolCallAndUpdate`、`TestExtractLatestProgressStepsIgnoresHeadingInsideAssistantRow`；
  - 根仓与 `tools/config-ui` 的 `go vet ./...`、`go test -race ./...` 全绿；
  - Owner 实机安装 DMG 在 Orca 与 Config UI 聊天测试双端验证通过（1.5s 实时思考进度 + 无重复标题 + 标准多行 `tool_call` 输出）。
