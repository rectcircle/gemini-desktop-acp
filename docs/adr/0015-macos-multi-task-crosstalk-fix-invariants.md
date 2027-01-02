# ADR-0015: macOS 多任务串扰修复不变量（严格当前会话判定、进度发射门控、dispatch 锁保护）

- **状态**：Accepted
- **日期**：2027-01-02
- **关联提交**：`3de2b8d`
- **关联模块**：`internal/geminiui/driver.go`、`internal/runner/runner.go`、`internal/pool/pool.go`、`internal/mcpserver/tasks.go`

## 背景

多个 Orca 会话并发驱动同一个 Gemini.app 窗口时出现进度串台与误绑定：会话 A 的轮询把会话 B 的进度帧当作自己的透出；`ConvStatus` 在侧边栏折叠/虚拟化导致 `ActiveConvID` 为空时把「空」误判为「就是当前会话」；并发派发时新会话 ID 检测可能回退绑定到既有会话或置顶行；`StopConv`/`ReadReply` 切窗失败后仍继续按压/复制，误停或串读他人会话；`acp_sessions.json`/`conv_pool.json` 跨进程并发写丢记录（实证 90 条仅存 15 条）。

## 决策（修复不变量）

1. **严格 isCurrentConv**：`isCurrentConv := target == "" || (activeConvID != "" && activeConvID == target)`。`ActiveConvID` 为空（折叠/虚拟化/未读到）一律视为「非当前」，绝不把空值当命中；切窗后必须重新从侧边栏读到 `Selected` 行且等于 target 才认定切换成功。
2. **进度发射门控**：runner 轮询循环中 `emitProgress`/`AllowClicked` 通知仅在 `isCurrentConv` 时发射；后台会话的进度帧一律丢弃（读后二次核验 TOCTOU guard：主窗口读取完成后再核对侧边栏选中行未漂移，漂移则清空 `progressSteps/hasStop/hasAllow/allowClicked`）。后台会话仅按 `BgInspectInterval`（默认 18s）低频巡检，且主轮询 `selectIfNeeded=false` 不抢焦点、只有巡检路径持 `dispatch.lock` 切窗。
3. **dispatch 锁保护**：取消路径的 best-effort `StopConv` 先短暂获取 `dispatch.lock`（2.5s 预算）再按压停止键，避免与其他进程的切窗操作竞态；`StopConv`/`ReadReply` 改用 `selectConversationDetailed`，行不存在报 code 13、切窗失败报 code 14，错误码原样透传给调用方，**零按压**兜底。
4. **新会话 ID 严格检测**：`detectNewConversationID` 只接受不在 `beforeConvSet` 中的全新行（优先 Selected → 未置顶新行 → 任意新行），检测不到时**拒绝绑定**并返回 code 14（`refusing to bind to an existing conversation`），绝不回退绑定首行/置顶行；`acp_sessions.json` 不落错误绑定。
5. **状态文件跨进程锁**：`pool.Store` 所有 `acp_sessions.json`/`conv_pool.json` 读写经 `withFileLock`（flock，10s 超时）串行化，写盘保持原子替换。
6. **MCP 子进程环境净化**：`run_shell_command` 派生子进程前剥离 4 个 Orca 身份变量（`ORCA_AGENT_SESSION_ID`/`ORCA_AGENT_SESSION_SPAWN_TOKEN`/`ORCA_BOT_TOOLS_TOKEN`/`ORCA_PROVIDER_TREE`），防止单例 HTTP MCP 被多会话复用时子进程继承他人身份；其余非身份类 `ORCA_*`（如 `ORCA_APP_VERSION`）保留。

## 权衡与后果

- **设计内权衡**：先派发的会话若在轮询间隔内被后派发会话切到前台，其进度帧可能为零（后台不发射）——这是「杜绝串台」的既定代价，Orca 侧以后台巡检结果与最终回复为准。
- **收益**：双会话并发下零关键词串扰、零误停、零错绑；状态文件 8 进程 × 20 并发写零丢失（headless E2E 对照验证：修复前二进制可复现缺陷）。
- **验证状态**：单测（含 `-race`）+ wire 级 E2E 全绿；6 个真实 GUI 并发 case 经 Owner 豁免发版前补测（见 ADR-0019），已纳入人工验收剧本。