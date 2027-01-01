# ADR-0017: dispatch/巡检/读回复有界超时与 dispatch.lock 必然释放

- **状态**：Accepted
- **日期**：2027-01-02
- **关联提交**：`0b55dc2`（跟进台账 #5）
- **关联模块**：`internal/runner/runner.go`

## 背景

`dispatch.lock` 是跨进程 UI 派发的互斥锁。旧实现中 AX helper 挂起（Gemini.app 卡死/无响应）时，持有 `dispatch.lock` 的调用无任何超时，锁一持有时长可达无限——其他进程的全部派发、巡检、读回复路径被整体堵死（实证：worker 连续挂起，后续进程 30 分钟级堵塞）。

## 决策

1. **三段有界超时**（均可经 `Config` 覆盖，dispatch 段支持 `GEMINI_DESKTOP_DISPATCH_TIMEOUT_SEC` 环境变量，默认 45s）：
   - `DispatchTimeout`（45s）：持 `dispatch.lock` 期间 SwitchModel + Dispatch/ContinueConv 的上限；
   - `InspectTimeout`（15s）：后台巡检 `ConvStatus` 的上限；
   - `ReadReplyTimeout`（20s）：持锁 `ReadReply` 的上限。
   锁获取本身另有独立预算（dispatch 60s / inspect 10s / read 15s），与操作超时分层。
2. **锁必然释放**：三条持锁路径统一重构为 `dispatchUnderLock` / `inspectConvUnderLock` / `readReplyUnderLock`，`lock.Acquire` 成功后立即 `defer fl.Release()`——成功、出错、超时、取消任何出口都释放锁；超时错误显式区分 `turnCtx`（用户取消）与操作 `DeadlineExceeded`（挂起），后者带 `timed out after <N>s` 文案上抛。
3. **超时后的降级**：读回复超时先尝试回落 `result.md`（Task 模式产物仍有效则正常返回）；派发超时直接报错，不进入等待轮询。

## 权衡与后果

- **为何超时取 45s 而非更短**：覆盖「模型切换 + 侧边栏新行检测（含 2s 重试窗口）+ 提交按压」的正常慢路径；正常派发实测秒级，45s 只拦真挂起。可用环境变量按机器调低做验收演练。
- **取消路径**：用户取消时的 best-effort `StopConv` 仍短暂持锁（2.5s 预算，见 ADR-0015 不变量 3），不受本超时影响。
- **验证状态**：单测 + headless wire E2E（B1-04/05：注入挂起后 5s/20s 超时文案正确、`dispatch.lock` 0.00s 可被第二进程 flock 获取并正常完成请求）全绿。