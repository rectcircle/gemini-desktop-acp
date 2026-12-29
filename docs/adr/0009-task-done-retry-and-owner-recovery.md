# ADR-0009: Task 模式裸 `DONE` 回退防护（延迟重试与 `.task-owner` 安全恢复）

- **状态**：Accepted
- **日期**：2026-12-29
- **关联提交**：`d2209c9`
- **关联模块**：`internal/runner/runner.go`

## 背景

Task 模式要求 Gemini 将完整 Markdown 最终回复写入专属交换目录 `~/.gemini/users/user1/gemini-desktop-acp-hub/tasks/<task_id>/result.md`，随后在聊天界面极简回复 `DONE` 以避免正文重复输出。

实测长上下文多轮对话中出现概率性问题：调用方收到了字面裸字符串 `"DONE"` 而非 `result.md` 正文。通过秒级时间戳（`birth`/`mtime`）与目录取证确证了双重根因：
1. **路径拼接幻觉（主因）**：模型在多轮长上下文中将本回合任务 ID 前缀与上一回合任务 ID 后缀拼接，自动新建了一个未由 `runner` 创建的同级目录并将完整 `result.md` 写入其中，随后回复 `DONE`；
2. **单次读取即回退（次因）**：`internal/runner/runner.go` 收到 `ReadReply` 返回 `"DONE"` 后，仅立即再读一次期望路径 `result.md`，扑空后既无延迟落盘重试，也无同级恢复，直接把裸 `"DONE"` 返回给调用方并写入本地 transcript。

## 决策

在 `internal/runner/runner.go` 建立三层防护机制，彻底消除静默返回裸 `DONE`：
1. **Prompt 逐字核对强化**：在 `buildTaskPrompt`（中英文双版本）显式强调逐字核对本回合任务 ID 路径，切勿沿用或拼接历史回合的任务路径。
2. **裸 `DONE` 延迟落盘重试**：新增 `isBareDoneReply`（兼容 `DONE` / `` `DONE` `` / `DONE.` 等）；收到裸 `DONE` 且期望 `result.md` 未就绪时，默认执行 **`3 次 × 2s`** 延迟重试（遵循 `turnCtx.Done()`），防御模型先输出 `DONE` 后落盘的时序竞态。
3. **`.task-owner` 会话标记 + 窗口内安全恢复**：
   - `RunTurn` 创建合法 `taskDir` 时写入 `.task-owner`（记录 `req.SessionID`，`0600`）；
   - 重试仍未读到时，调用 `recoverMismatchedResultFile` 扫描 `tasks/` 下本回合时间窗口内（`mtime >= attemptStartedAt - 2s`）写入的非空 `t-*/result.md`：
     - 无 `.task-owner` 标记的目录（证明系模型幻觉新建，非任何并发 `runner` 创建）允许恢复，优先按与期望 `taskID` 的公共前缀长度与最新 mtime 择优；
     - 有 `.task-owner` 标记的目录仅当其值严格等于当前 `req.SessionID` 时允许恢复，**其他并发会话目录一律严格跳过**，杜绝跨会话串读。
4. **最终缺失诊断告警**：若重试与安全恢复后仍无 `result.md`，不再返回无意义的裸 `"DONE"`，而是返回包含期望 `resultFile` 路径与重试次数的明确告警文本。

## 权衡与后果

- **为何暂不改为短单调序号 `taskID`**：当前 12 位随机 hex 形态已与既有目录清理、正则解析和单测稳定配合；上述三层防护在不改变 ID 形态、零破坏性的前提下即可彻底兜底。短序号+短随机码方案留作未来若仍高频出现字符拼接幻觉时的低成本后手。
- **边界**：出于安全与性能考量，同级恢复严格限定在 `hubDir/tasks/t-*` 内，不扫描业务仓库或全盘。
