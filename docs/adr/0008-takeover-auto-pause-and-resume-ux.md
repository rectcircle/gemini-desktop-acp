# ADR-0008: 产品级人工接管自动暂停与恢复接管入口设计

- **状态**：Accepted
- **日期**：2026-12-26
- **相关设计**：[config-ui-design.md](../config-ui-design.md)

## 背景

由于 `gemini-desktop-acp` 通过 macOS Accessibility 驱动本地 `Gemini.app` 窗口，当后台正在执行多轮自动任务而用户恰好需要手动操作 `Gemini.app`（如处理登录验证、补充提示或检查界面）时，若无自动让权机制，后台轮询/投递会与用户争抢窗口焦点和输入，体验割裂。

## 决策

在 `internal/takeover` 与 `tools/config-ui`（`takeover_overlay.go`、`drag_helper.go`、`frontend/index.html`）建立产品级接管状态机与可见入口：
1. **键鼠活动自动暂停**：配置项 `auto_pause_on_activity`（默认 `true`）与 `auto_pause_resume_sec`（默认 `5` 秒）通过共享状态目录跨进程同步；检测到用户主动操作目标窗口时自动暂停自动化派发。
2. **显式可见的暂停与恢复入口**：
   - 在聊天测试页展示暂停横幅与「恢复接管」操作按钮；
   - 提供桌面悬浮接管提示条（`takeover_overlay.go`），支持用户随时一键暂停/恢复接管，避免用户在后台静默状态下不知情地与自动化冲突。
3. **默认零抢焦点（`ZeroActivate=true`）**：`internal/geminiui.Driver` 默认不主动 `Activate` 抢占前台焦点，最大限度降低对用户日常工作的打扰。

## 权衡与后果

- **收益**：实现人机协作平滑让权与恢复，将原本隐蔽的后台 GUI 自动化冲突转化为可控、可观测的产品级体验。
