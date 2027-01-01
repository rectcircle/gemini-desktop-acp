# ADR-0016: MCP 不可用错误链路恢复原设计行为（结构化错误 + 遮罩真实 PID，不新增 UI 形态）

- **状态**：Accepted
- **日期**：2027-01-02
- **关联提交**：`0b55dc2`（跟进台账 #2）
- **关联模块**：`internal/runner/runner.go`、`internal/acp/server.go`、`tools/config-ui/internal/acpclient/client.go`、`tools/config-ui/frontend/index.html`

## 背景

内置 MCP（`@gemini-local-mcp`）暂时未挂载时（典型场景：刚触发上下文压缩、Gemini 重启后工具目录未重注入），Gemini 会在聊天直回或 `result.md` 中写入 `[MCP_UNAVAILABLE: ...]` 标记。旧行为把这种回复当**成功**返回给调用方：Orca 侧看到一段无意义的标记文本、Config UI 无任何错误提示、人工接管遮罩（`veilWin`/`veilPillWin`）因 `takeover.json` 无真实 PID 而不出现——用户完全无感知。

## 决策

1. **恢复原设计的错误语义**：`runner.RunTurn` 对聊天直回与 `result.md` 两种载体统一检测 MCP 不可用标记（`isMCPUnavailableReply`，含短回复启发式兜底）；同一会话自动重试恰 1 次（重注入工具目录），重试后仍不可用则返回结构化错误 `ErrMCPUnavailable`（`"MCP tool unavailable: <tool> (<marker 原文>)"`），**不再把标记文本当成功透传**。
2. **复用既有错误动作按钮，不新增 UI 形态**：ACP 侧错误经 JSON-RPC error 原样上抛；Config UI `HumanizeError` 新增 `mcp_unavailable` 错误码映射（中文指引「内置本地工具未挂载或连接已断开，请前往『快速设置』检查…」），错误卡片复用既有动作按钮区，新增「前往快速设置检查 MCP」按钮（跳设置页并触发重检）。不引入新的对话框/弹窗形态。
3. **接管遮罩真实 PID 注入**：`ax.Result.GeminiPID`（既有字段）在 Dispatch/ConvStatus/ReadReply 成功路径统一填充；runner 在 dispatch/巡检/读回复后调用 `takeover.Controller.UpdateTarget(pid, nil)`，修复 `BeginTask(0)` 后 `takeover.json` 长期无 `target_pid`、遮罩管理器 `queryFn(snap.TargetPID)` 查不到窗口的问题。`UpdateTarget` 仅接受 `pid > 0`，不清空既有值。

## 权衡与后果

- **为何不做「前端静默自动重连」**：MCP 未挂载的恢复手段（重启用内置 MCP/重启 Gemini）必须用户可见可操作；错误卡片 + 设置页引导是最短恢复路径，且与既有 `accessibility_denied`/`gemini_not_running` 错误形态一致。
- **误报边界**：启发式兜底限定回复长度 ≤800 字符且必须提及工具名，避免把正常长回复误判为不可用；marker 检测为精确前缀匹配。
- **验证状态**：单测 + headless wire E2E（B1-01/02：重试恰 1 次、`-32603` 结构化错误、8s 内结束）全绿；`veilWin` 前台遮罩表现需真实 GUI，纳入人工验收剧本（B1-03 复核项）。