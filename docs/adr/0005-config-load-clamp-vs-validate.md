# ADR-0005: `config.Load` 路径独立 `clampBounds` 夹取而不调用 `Validate` 拒绝

- **状态**：Accepted
- **日期**：2026-12-28

## 背景

第三轮 E2E 发现：用户手改 `~/.local/share/gemini-desktop-acp/config.json` 将 `turn_timeout_sec` 设为 `5` 或超大值时，`Save()` 的 `Validate()` 会拦截越界值，但 `Load()` 仅调 `Normalize()`（只兜底 `<= 0`），导致极小值触发秒超时、极大值存在 `time.Duration` 溢出或并发失控风险。

## 决策

在 `internal/config/config.go` 与 `tools/config-ui/internal/cfgstore/cfgstore.go` 两处平行实现中：
1. 新增独立的 `clampBounds()` 方法，将 4 个有界数值字段统一夹取至 `Validate()` 合法边界：
   - `max_concurrency`：`[1, 20]`
   - `dispatch_cooldown_ms`：`[100, 60000]`
   - `bg_inspect_sec`：`[3, 300]`
   - `turn_timeout_sec`：`[30, 86400]`
2. **仅在 `Load()` 中于 `Normalize()` 之后调用 `clampBounds()`**，不放入 `Normalize()`，也不在 `Load()` 中调用 `Validate()` 拒绝整份文件。

## 权衡与后果

- **为什么不让 `Load` 调 `Validate` 拒绝**：全仓有 20+ 处调用点（含 `main.go` 启动、`runner.go` 热重载、`tools/config-ui/service.go` 19 处）对 `Load` 采用容错降级策略；若单字段越界导致 `Load` 报错返回默认配置，会连带丢失整份 `config.json` 中的 `model`、`preferred_tool`、`hub_dir` 等全部合法配置。
- **为什么不放入 `Normalize()`**：`Save()` 先调用 `Normalize()` 再调用 `Validate()`；若在 `Normalize()` 内夹取，UI 提交非法值（如 `10` 或 `90000`）会被静默夹取而非被 `Validate()` 拒绝，破坏保存校验提示。
- **结果**：兼顾手改文件容错安全性与 UI/API 保存严格校验。
