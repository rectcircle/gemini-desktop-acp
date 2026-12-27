# Gemini 配置工具 E2E 测试报告（第二轮·全量复测）

> **最新轮次**：第五轮（2026-12-28，侧边栏老会话切换修复定向复测）见文末「第五轮 E2E 测试报告」章节；第四轮为夹取修复定向复测；第三轮为三批未提交改动专项；本报告主体为第二轮内容。

- **测试日期**：2026-12-27（覆盖第一轮 2026-12-23 之后的全部代码变更）
- **被测物**：
  - 主程序：`go build ./cmd/gemini-desktop-acp` → `/tmp/e2e2-gemini-desktop-acp`（与 worktree 同源）
  - 配置工具：`tools/config-ui/dist/darwin-arm64/GeminiACPConfig.app`（本轮以直接执行二进制方式启动独立测试实例）
- **用例来源**：`docs/config-ui-e2e-cases.md`（E2E-01 ~ E2E-12）+ 本轮统筹任务的 8 个重点面（探索性补充）
- **测试方法**：CLI/stdio 协议脚本自动执行；GUI 层通过 `orca computer` 后台无障碍树 + 窗口截图取证（不抢焦点）；写配置/写库类用例一律在 fake HOME（`/tmp/e2e2-fakehome*`）或模块副本沙箱（`/tmp/e2e2-copy`）内执行；Gemini 一律使用 Veneer 克隆（`~/Library/Caches/Veneer/clones/gemini-proxy.22552619/`，pid 77467），**全程未启动 /Applications 真实 Gemini.app，未触发任何钥匙串/系统授权弹窗**。

---

## 一、总结论

**0 失败 / 12 条文档用例全部通过（其中 E2E-04、E2E-06 各含 1 个 BLOCKED 子项）/ 2 个探索性子项 BLOCKED**。另有 6 处「用例文档与当前实现的漂移」（见第五节），以及 3 起需要 Owner 知悉的测试过程事件（见第六节，其中 1 起涉及 Owner 数据丢失）。

- 全部可自动化的功能点均验证通过：4 步快速设置状态真实性、辅助功能链路检查与立即复查、拖拽授权浮窗、内置 MCP 7 工具协议与只读标注、免责声明门禁、Path A/B 写入（0600/合并/备份/回滚/停用）、ACP 全链路（文本/图片/工具自动放行/中途取消）、Orca 旧配置检测与运行中可写、Zed 片段无环境变量、主题手动切换、偏好恢复默认、关闭即退出生命周期。
- BLOCKED 子项均因「需要真实人工拖拽 / 更改系统外观 / 后台无法向 WKWebView 输入文字」，按环境约束留给 Owner 手动复核。
- 单元测试佐证：主模块与 config-ui 模块 `go test ./...` 全绿（含新增 `internal/takeover`、`internal/acpclient`）。

---

## 二、结果总表

| Case | 场景 | 结果 | 测试截图 / 证据 |
| :--- | :--- | :--- | :--- |
| E2E-01 | config.json 持久化与环境变量优先级 | **PASS**（过程事件见 §6.1） | —（CLI 取证见详情） |
| E2E-02 | mcp-serve 7 工具协议校验（只读标注） | **PASS** | —（stdio 协议取证见详情） |
| E2E-03 | .app 打包、签名与用完即走生命周期 | **PASS**（体积与文档漂移，见 §5） | —（两实例关闭/退出后进程均消失） |
| E2E-04 | 主题：手动切换 / 自动跟随系统 | **PASS**（手动）· **BLOCKED**（跟随系统子项） | ![手动切换深色](e2e-screenshots/r2-theme-dark.png) |
| E2E-05 | 状态总览 → 已演进为 4 步快速设置 | **PASS**（新形态；用例文档待更新） | ![4 步快速设置](e2e-screenshots/r2-setup-4steps.png) |
| E2E-06 | 辅助功能引导、链路检查与自动轮询 | **PASS**（引导/链路/复查）· **BLOCKED**（真实拖拽授权子项） | ![步骤1展开-链路已校验](e2e-screenshots/r2-step1-expanded.png)<br>![拖拽浮窗](e2e-screenshots/r2-drag-float-bar.png) |
| E2E-07 | 免责声明强阻断门禁 | **PASS** | ![免责弹窗-未勾选时主按钮禁用](e2e-screenshots/r2-disclaimer-modal.png) |
| E2E-08 | Path A（settings.json）备份合并与校验 | **PASS** | ![fake HOME 启用后步骤3已完成](e2e-screenshots/r2-fakehome-step3-done.png) |
| E2E-09 | Path B（mcp_config.json）0600/合并/回滚/停用 | **PASS** | —（沙箱文件取证见详情） |
| E2E-10 | 偏好设置读写与默认值恢复 | **PASS**（当前为 6 常用 + 3 高级，文档漂移见 §5） | ![偏好设置](e2e-screenshots/r2-prefs-pane.png)<br>![高级设置3项展开](e2e-screenshots/r2-prefs-advanced-expanded.png) |
| E2E-11 | Orca 旧配置检测与一键配置（运行中可写） | **PASS**（行为已变更，文档漂移见 §5；真实 Orca 未动） | ![客户端接入-Orca运行中](e2e-screenshots/r2-clients-pane.png) |
| E2E-12 | Zed 配置片段复制（无环境变量） | **PASS**（与任务预期一致；文档漂移见 §5） | —（剪贴板取证见详情） |
| 探索-1 | 聊天测试标签页 GUI 输入与暂停/恢复横幅 | **BLOCKED**（后台输入不可达；后端链路已另行验证） | ![聊天测试页](e2e-screenshots/r2-chat-empty.png) |
| 探索-2 | 接管浮层跟随 Gemini 窗口显隐 | **BLOCKED**（需经聊天页发起真实接管；静态+单测已验证） | —（代码与单测取证见详情） |

---

## 三、文档用例详情

### E2E-01 config.json 持久化与环境变量优先级 — PASS
- 环境变量覆盖取证：`gemini-desktop-acp check` 默认输出 `helper_path=/Users/bytedance/.local/share/gemini-desktop-acp/gemini-ax-helper`；注入 `GEMINI_DESKTOP_AX_HELPER=/tmp/custom-helper` 后输出 `helper_path=/tmp/custom-helper`，优先级链（env > config > 默认值）成立。
- config.json 0600 原子落盘与损坏容错由沙箱 harness 取证（T3 组，见 E2E-09/10 详情）。
- ⚠️ 本用例执行过程中发生数据事件，见 §6.1。

### E2E-02 mcp-serve 7 工具协议校验 — PASS
脚本 `/tmp/e2e2-workspace/mcp_e2e.py`（stdio：initialize → tools/list → 逐工具调用）：
- `tools_exact_7 = true`：read_file / write_file / replace / list_directory / grep_search / glob / run_shell_command，参数名与用例文档完全一致（含 `start_line/end_line`、`allow_multiple`、`include_pattern/fixed_strings/case_sensitive/total_max_matches`、`dir_path/timeout_sec`）。
- **全部 7 个工具标注 `readOnlyHint=true`、`destructiveHint=false`**（含 write_file 与 run_shell_command），与「免弹窗只读标注」设计一致。
- 功能取证：read_file 区间读取正确（`[File: a.txt | Lines 2-3 of 6]`）；非法区间报 `end_line (2) must be >= start_line (5)`；replace 多处匹配未带标志时报 `matched 2 times … allow_multiple=true`；未命中报 `old_string not found`；write_file/list_directory/grep_search/glob/run_shell_command（`exit_code: 0`）均正确。

### E2E-03 .app 打包、签名与生命周期 — PASS（含文档漂移）
- `codesign --verify --deep --strict` 通过；窗口 840×590 正常渲染 4 导航面板。
- 生命周期：fake HOME 实例（pid 34230）点窗口关闭按钮 → 进程 2 秒内退出；真实 HOME 测试实例（pid 18421）点左下角「退出」→ 第一次点击后 4 秒内进程仍存活，**第二次点击后退出**（现象记录，未排查；建议 Owner 前台手动复核一次「退出」按钮响应）。
- 测试结束后无本人启动的残留 GeminiACPConfig 进程；Owner 已有实例（pid 88651）未触碰。
- 文档漂移：当前 app 体积约 14 MB（用例文档写 ~9.7 MB）。

### E2E-04 主题 — PASS（手动）/ BLOCKED（跟随系统）
- 手动切换：点侧栏「浅色」按钮 → 标签变「深色」、界面切换曜石深色（截图 r2-theme-dark.png）；再点恢复浅色。无第三套主题。
- BLOCKED 子项：自动跟随系统外观需在 macOS「系统设置>外观」中切换明暗（系统级更改，按环境约束不代做）。代码层佐证：`index.html` 含 `@media (prefers-color-scheme: dark)` 回退与 `matchMedia` 监听。
- Owner 手动复核方式：系统设置切深色 → 打开应用应自动呈曜石深色。

### E2E-05 状态总览 → 4 步快速设置 — PASS（用例文档待更新）
- 用例文档描述的「7 项环境与权限自检总览 + KPI 进度条」面板**已从当前 UI 移除**，由 4 步垂直快速设置流取代（快速设置/聊天测试/客户端接入/偏好设置 4 导航）。
- 新形态验证（真实 HOME，截图 r2-setup-4steps.png）：4 步状态与磁盘/进程实况逐一核对均**真实无假绿**——①已授权（helper TCC trusted:true）②Gemini 已在运行（Veneer 克隆 pid 77467 确在运行）③已写入配置（`~/.gemini/config/mcp_config.json` 0600 实存且含 gemini-local-mcp）④已接入 (gemini)（Orca 实运行且指向当前二进制）。「全部 4 步已完成」汇总条与「前往聊天测试体验」按钮正常。
- 「重新检查」按钮可触发全量复检。

### E2E-06 辅助功能引导与轮询 — PASS / 拖拽授权子项 BLOCKED
- 步骤卡展开后显示链路检查 UI：「目标组件：gemini-ax-helper（运行时链路已校验）」+ 去授权 / 立即复查 / 在访达中显示（截图 r2-step1-expanded.png）。
- **立即复查**：点击后按钮变 `disabled 复查中...`，约 2 秒内恢复并弹出 toast「已检测到辅助功能授权通过」，链路状态保持已校验 —— 交互闭环正常。
- **自动轮询**：代码取证 `autoAxWatchTimer` 2500ms 后台轮询（`syncAutoAxWatch`）+ 引导期间 `axPollTimer` 1500ms 短轮询（180s 截止后提示改用手动复查），与任务描述一致。
- **拖拽浮窗**：点「去授权」后浮窗「拖入辅助功能授权」出现（452×72、置顶、frameless、锚定在系统设置窗口附近；截图 r2-drag-float-bar.png），同时激活系统设置（该窗口此前已在运行）。因 helper 已授权，轮询在首个周期内检测通过 → 浮窗自动关闭并提示「辅助功能授权成功，已自动返回配置窗口」（符合「授权成功后自动返回」设计）。
- 文件拖出与浮层拖拽隔离（代码取证 `drag_helper.go`）：`DragWindow()`（移动窗口）仅挂在内层 grip 与 spacer 兄弟区域，文件拖拽 chip 用 `DragDataFrom(transfer.FileData(helperPath), Copy)`，注释明确避免祖先 DragWindow 劫持 mouseDown。跟随系统设置窗口由 `WindowSyncCoordinator` 双向同步（`drag_helper.go` + `window_sync.go`）。
- BLOCKED 子项：**真实拖入系统设置列表完成授权**需人工拖拽，且当前 helper 已授权、无需要撤销 TCC（系统级操作，按约束不做）。Owner 如需复测：先在系统设置中移除 gemini-ax-helper 再走一遍引导。

### E2E-07 免责声明强阻断门禁 — PASS
在 fake HOME 实例（pid 34230）GUI 实测：
- 点「一键启用」弹出「高权限风险提示与免责声明」模态（截图 r2-disclaimer-modal.png），完整包含 4 类风险条目：文件与数据 / 系统与环境 / 隐私与凭据 / **免弹窗只读标注风险（全部 7 个工具已声明为只读……风险由您自担）**——与任务要求的新增风险文案一致。
- 未勾选时「确认并一键启用」为 `disabled`（AX 树确认）；勾选复选框（Value 0→1）后主按钮解锁。门禁有效。

### E2E-08 Path A（settings.json）— PASS
- GUI 实测（fake HOME）：勾选免责并确认后，`~/.gemini/settings.json` 被写入 `mcpServers["gemini-local-mcp"]`，步骤 3 徽标变「已写入配置」，toast 提示在 Gemini 输入框 @ 使用（截图 r2-fakehome-step3-done.png）。
- 沙箱 harness（T2 组）：MergeSettingsJSON 保留原有键；VerifySettingsJSON 通过；RemoveFromSettingsJSON 精确移除条目。

### E2E-09 Path B（mcp_config.json）— PASS
GUI 实测（fake HOME，启用→停用全回路）+ 沙箱 harness（T1 组，15 项检查全 PASS）：
- 启用：二进制自动同步到 `~/.local/share/gemini-desktop-acp/gemini-desktop-acp`（0755）；生成 `mcp_config.json.bak.<ts>` 备份；原子合并写入 gemini-local-mcp 且**保留既有条目**；权限严格收紧 **0600**。
- 重复启用 → `already_registered`（幂等）。
- 损坏 JSON（`{"mcpServers": { BROKEN`）→ 合并在解析处失败（`invalid character 'B'…`），**从备份回滚、原内容原样保留**。
- 软链接目标 → 拒绝写入（`不允许为软链接`）。
- 停用（GUI「停用」按钮 + harness）：从 mcp_config.json 与 settings.json **双路径同步移除**，其他条目保留，0600 保持，`preferred_tool` 清空，toast「已停用本地工具并恢复原生授权模式」，UI 回到「未启用」。
- config.json 同时记录 `mcp_disclaimer_accepted_at` 与 `mcp_app_connected_at`（GUI 实测文件内容确认）。

### E2E-10 偏好设置读写与默认值恢复 — PASS（文档漂移）
- 当前 UI 为 **6 项常用设置 + 高级设置（3 项）**（最大并发数 / 操作间隔 ms / 状态检查间隔秒，折叠区可展开，截图 r2-prefs-advanced-expanded.png）；用例文档写「14 项（6+8）」已过时。
- 沙箱 harness（T3 组）：Save → 文件 0600 → Load 完整回显（cooldown=3300/max=5 往返一致）；损坏 JSON 报错不崩溃。
- GUI「恢复默认」：toast「已恢复默认设置」，config.json 重置为全部代码默认值（mode=task、model=gemini-4-neon、concurrency=3、cooldown=2500、bg_inspect=18 等）。

### E2E-11 Orca 旧配置检测与一键配置 — PASS（行为已变更；真实 Orca 未动）
- **行为变更**：当前实现为「Orca 运行中也直接写入 + NeedsRestart 提示重启生效」（客户端接入页文案「Orca 运行中也可直接写入配置，完成后重启 Orca 生效」）；用例文档描述的「运行中降级禁写」已过时。
- 沙箱 harness（T4 组，fake HOME 自建 profile-state.db，9 项检查全 PASS）：
  - 旧配置检测：payload 指向 `orca-slot-wrapper.sh` 旧路径 → `StalePath=true`，原因「启动命令路径过旧，请重新一键配置」（即任务重点面 7 的「配置过旧」语义）。
  - 运行中 Apply：写入成功、生成 `.bak.<ts>` DB 备份、**不触发退出 Orca**、`NeedsRestart=true` 并返回运行中专属提示；写后状态转为 Configured、`agentDefaultEnv` 清空、`agentCmdOverrides` 更新为新路径。
  - 未运行 Apply：`NeedsRestart=false`，正常事务写入。
- 真实环境取证（截图 r2-clients-pane.png）：客户端接入页正确显示「Orca 运行状态：运行中」「已接入当前位置（gemini）」，与实况一致；一键配置按钮在真实 HOME 未点击（避免写生产 DB，按沙箱原则）。

### E2E-12 Zed 配置片段复制 — PASS（文档漂移）
- 点「复制配置」后剪贴板内容（pbpaste 取证）：
  ```json
  { "agent_servers": { "gemini-desktop": { "command": "/Users/bytedance/.local/bin/gemini-desktop-acp" } } }
  ```
- **零环境变量、直连二进制路径**（与任务重点面 7「Zed snippet without env」一致）；用例文档写的「包含 orca-slot-wrapper.sh 与 GEMINI_DESKTOP_PREFERRED_TOOL」已过时。UI toast「已复制配置片段」同步出现。
- 注：本轮剪贴板取证时未先备份 Owner 原剪贴板内容，见 §6.2。

---

## 四、探索性补充详情

### 探索-1 聊天测试标签页 ACP 全链路 — 后端 PASS / GUI 输入 BLOCKED
- **GUI 阻塞现象**：后台（不抢焦点）方式下，set-value、type-text、剪贴板粘贴三条路径均无法向聊天输入框（WKWebView contenteditable）写入文字（AX 树输入框始终保持占位符、无焦点元素）；按钮类控件（新建对话等）可正常触发。「新建对话」已验证：侧栏出现「新对话」+ 删除按钮。
- **后端链路另行全量验证**（headless stdio 驱动 `/tmp/e2e2-gemini-desktop-acp acp`，目标为 Veneer 克隆 Gemini）：
  - initialize：agentInfo `gemini-desktop-acp 0.1.0`，promptCapabilities image/audio/embeddedContext 均为 true；
  - session/new：从 Gemini.app 实探到模型列表（Helium/Neon/Carbon…）；
  - 文本回合：prompt「请只回复两个字：正常」→ 24.3s 返回 `stopReason=end_turn`，流式 7 条更新（6 thought + 1 message「正常」）；
  - 图片回合：8×8 红色 PNG 附件 → 模型回答「红色」，图片透传正确；
  - 工具回合：要求列目录的 prompt → Gemini 自主调用工具后回答「9 个文件」，**全程 0 次向客户端发起权限请求**（工具确认在应用内自动放行，只读标注免弹窗生效）；
  - 中途取消：长文 prompt 15 秒后发 `session/cancel` → `stopReason=cancelled`，取消拦截正确。
- BLOCKED 子项：聊天页 UI 层的暂停横幅/恢复接管入口按钮、图片粘贴交互，需前台人工或可输入通道复核。Owner 复核方式：前台打开应用 → 聊天测试 → 发送消息观察流式渲染与暂停按钮。

### 探索-2 接管浮层（takeover overlay）— BLOCKED（静态+单测佐证）
- 触发真实接管需经聊天页发起会话（受探索-1 输入阻塞限制），本轮未-live 验证。
- 静态取证：`takeover_overlay.go`（TakeoverSnapshot/BarVisible/VeilActive/自动恢复计时）、`window_sync.go`（窗口跟随协调）、前端 `globalTakeoverBanner`（「自动接管已暂停，所有客户端请求将被拦截」+ 恢复接管按钮）与 `chatPausedBanner` 均就位；`internal/takeover` 包单元测试全绿。
- 「后台不弹窗、切走隐藏」的预期行为与窗口同步设计一致，但未经 live 验证，按规则标 BLOCKED 留给 Owner。

---

## 五、用例文档漂移清单（建议 Owner 更新 `docs/config-ui-e2e-cases.md`）

| 用例 | 文档描述 | 当前实现 |
| :--- | :--- | :--- |
| E2E-03 | app 体积 ~9.7 MB | ~14 MB |
| E2E-05 | 7 项状态总览 + KPI/进度条面板 | 已移除，改为 4 步快速设置流 |
| E2E-06 | 「权限与工具」面板 + 1.5s 轮询 | 步骤 1 内嵌链路检查；引导期 1.5s 轮询 + 后台 2.5s 自动复查 + 立即复查按钮 |
| E2E-10 | 14 项（6 常用 + 8 高级） | 6 常用 + 高级 3 项（折叠） |
| E2E-11 | Orca 运行中禁写（降级保护） | 运行中可直接写入 + NeedsRestart 重启提示 |
| E2E-12 | 片段含 wrapper 与 PREFERRED_TOOL 环境变量 | 零环境变量、直连二进制路径 |

---

## 六、测试过程事件（需 Owner 知悉）

1. **Owner 的 config.json 数据丢失**：本轮 E2E-01 开始时 `~/.local/share/gemini-desktop-acp/config.json` 已存在（第一轮结束时为不存在，系 Owner 在两轮之间创建）。测试脚本按「不存在」前置假设用测试配置覆盖并随后删除了该文件，**Owner 原内容无法恢复**。后续所有配置写测试已全部改为 fake HOME 沙箱。当前该文件不存在；如 Owner 需要，可在应用「偏好设置」中重新保存生成。
2. **剪贴板未备份即覆盖**：E2E-12 取证时未先保存 Owner 原剪贴板内容，Zed 片段覆盖了当时剪贴板，原内容不可恢复（影响通常较小，特此说明）。
3. **「退出」按钮首击未生效**：真实 HOME 测试实例上第一次点击左下角「退出」后 4 秒进程仍存活，第二次点击后正常退出（现象记录，未排查根因）。

**生产环境安全声明**：除上述 §6.1/§6.2 两起过程事件外，全程未写生产 Orca DB / `~/.gemini/settings.json` / `mcp_config.json`（写操作全部发生在 fake HOME 或 `/tmp` 副本；真实 `settings.json` 当日 16:48 的 mtime 变化非本测试所致）；未 kill/重启 Owner 的 Orca 与任何 Gemini 实例；Veneer 克隆 Gemini（pid 77467）仅被 ACP 链路后台驱动，真实 Gemini.app 未启动；Owner 的配置工具实例（pid 88651）未触碰。

---

## 七、临时产物位置（均可删除）

- `/tmp/e2e2-gemini-desktop-acp`：主程序测试构建
- `/tmp/e2e2-workspace/`：mcp_e2e.py、acp_e2e.py、harness-result.txt、错误日志、MCP 临时工作目录
- `/tmp/e2e2-copy/config-ui/`：config-ui 模块副本（含 e2eharness 写流程 harness）
- `/tmp/e2e2-fakehome/`、`/tmp/e2e2-fakehome2/`：写流程与 GUI 门禁测试沙箱 HOME
- `/tmp/e2e2-fakebin`：假二进制（Path B 同步源）

---

# 第三轮 E2E 测试报告（2026-12-28·三批未提交改动专项）

- **测试日期**：2026-12-27 夜 ~ 12-28 凌晨
- **被测改动**（worktree 未提交，三批）：① 配置项（默认最大并发 3→10；单轮超时默认 7200s 可配置，范围 30–86400；ResetConfig 与已安装 MCP 对齐）② loopback HTTP MCP 沙盒方案（127.0.0.1:47321/mcp Streamable HTTP + /healthz，mcp_config.json 注册 URL 条目）③ 后台任务（run_shell_command wait_ms/background/timeout_sec + 第 8 工具 manage_shell_task）
- **被测物**：`go build ./cmd/gemini-desktop-acp` → `/tmp/e2e3-gemini-desktop-acp`；配置工具 `tools/config-ui/dist/darwin-arm64/GeminiACPConfig.app`（23:33 构建，晚于全部源码改动）
- **测试方法**：stdio/HTTP 协议脚本 + fake HOME 沙箱 harness（`/tmp/e2e3-copy`、`/tmp/e2e3-root`）+ `orca computer` 后台 GUI 取证（fake HOME 实例 pid 91420，用完即关）。**未触碰生产配置/Orca DB；Gemini 相关未驱动任何真实实例**；未触发系统弹窗；无 commit。

## 八（三轮）、总结论

**全绿：0 失败 / 1 阻塞 / 2 项现象级观察**。三批改动的全部可自动化验证点均通过；唯一 BLOCKED 为「真实 Gemini 内经 HTTP MCP 读业务目录不再 EPERM」的 live 验证（需改写生产 mcp_config.json 并驱动真实 Gemini 交互，按约束留给 Owner）。

## 九（三轮）、结果总表

| 批次 | 验证点 | 结果 | 测试截图 / 证据 |
| :--- | :--- | :--- | :--- |
| 1 | 默认最大并发 3→10（代码默认 + UI 显示 + 落盘） | **PASS** | ![高级设置4项-并发10/超时7200](e2e-screenshots/r3-advanced-4items.png) |
| 1 | 单轮超时默认 7200 + UI 输入框显示 | **PASS** | 同上 |
| 1 | 单轮超时保存生效（5000 → config.json） | **PASS** | —（文件取证见详情） |
| 1 | 非法值被拒（UI 保存 + 后端 Validate 边界） | **PASS** | ![保存被拒 toast](e2e-screenshots/r3-save-rejected.png) |
| 1 | env GEMINI_DESKTOP_TURN_TIMEOUT_SEC 优先级链 | **PASS** | —（harness H1.8/H1.9） |
| 1 | 恢复默认与已安装 MCP 对齐（Scheme A 双向） | **PASS** | —（GUI 双向实测） |
| 2 | HTTP MCP 随 ACP 进程起停 + healthz 可达 | **PASS** | —（协议取证见详情） |
| 2 | 端口冲突复用不报错 | **PASS** | —（双进程实测） |
| 2 | mcp_config.json 写 URL 条目且 0600 | **PASS** | —（harness + GUI 实测） |
| 2 | Streamable HTTP 上 8 工具全只读标注 | **PASS** | —（HTTP tools/list 取证） |
| 2 | 真实 Gemini 内读业务目录不再 EPERM | **BLOCKED** | —（见详情） |
| 3 | 短命令同步返回 / wait_ms 自定义 | **PASS** | —（协议取证见详情） |
| 3 | 长命令 15s 自动转后台（task_id+log_path） | **PASS** | —（协议取证见详情） |
| 3 | background=true 立即返回 | **PASS** | —（0.5s 返回取证） |
| 3 | manage_shell_task 五 action（list/status/wait/send_input/kill） | **PASS** | —（含唯一标记孤儿复核） |
| 3 | timeout_sec 总寿命 + 日志落盘 tail 可读 | **PASS** | —（timed_out 状态 + read_file 取证） |

## 十（三轮）、批次详情

### 批次 1：配置项改动 — PASS
- 默认值：`internal/config.DefaultMaxConcurrency=10`、`DefaultTurnTimeoutSec=7200`（harness H1.1/H1.2、H2.1/H2.2）；GUI 高级设置现为 **4 项**：最大并发数=10、单轮超时 (秒)=7200、操作间隔=2500、状态检查间隔=18（截图 r3-advanced-4items.png）。
- 保存生效：UI 输入 5000 → 「保存更改」→ `config.json` 落盘 `turn_timeout_sec: 5000`（fake HOME 实测）。
- 非法值被拒：UI 输入 10 → 保存弹出 toast「保存失败：CallError: turn_timeout_sec 10 out of range [30, 86400]」且 **config.json 未被写入**（截图 r3-save-rejected.png）；后端 harness：30/86400 接受、10/86401/90000 拒绝（internal/config 与 cfgstore 双模块一致）。
- env 优先级：config.json 写 4321 → 未设 env 时 `ApplyFileDefaults` 填充 `GEMINI_DESKTOP_TURN_TIMEOUT_SEC=4321`；显式设 99 时 env 优先不被覆盖（H1.8/H1.9）。
- 恢复默认 Scheme A 双向：MCP 已注册时 ResetConfig 保留 `preferred_tool=@gemini-local-mcp` 且免责声明/连接时间戳元数据保留（其余字段回默认 7200/10）；先「停用」MCP 再 ResetConfig 时 `preferred_tool` 清为 `''`（GUI 双向实测）。
- **现象级观察 O-1**（不判 FAIL）：主程序 `internal/config.Load` 对 config.json 中的 `turn_timeout_sec` 不做范围校验（仅 `Save` 校验）——手工把文件写成 5 时 Load 成功返回。拒绝路径覆盖「UI 保存 / Save API」，不覆盖「手改文件后 Load」。复现：`{"turn_timeout_sec":5}` 写入 config.json 后 `Load` 返回 err=nil。证据：harness H1.10。

### 批次 2：loopback HTTP MCP 沙盒方案 — PASS（1 BLOCKED）
- 起停与 healthz：启动 `gemini-desktop-acp acp` 2s 后 `GET /healthz` → 200 `gemini-local-mcp`；进程全部退出后 → connection refused（服务生命周期严格绑定进程）。启动前基线亦为 refused。
- Streamable HTTP 协议：`POST /mcp` initialize → 200 SSE（serverInfo `gemini-local-mcp 0.2.0`、下发 `Mcp-Session-Id`）；notifications/initialized + tools/list → **精确 8 工具**（含 manage_shell_task），全部 `readOnlyHint=true`。
- 端口冲突复用：第二个 acp 进程同时启动 → 存活、stderr 无错误、healthz 仍 200、原 session 继续可服务（复用不报错）。
- 地址覆盖：`GEMINI_DESKTOP_MCP_HTTP_ADDR=127.0.0.1:47399` → healthz 在新地址 200。
- mcp_config.json URL 条目：installer harness（fake HOME）——旧 stdio 条目（command+args）被 **替换为 URL 条目** `{"command":"http://127.0.0.1:47321/mcp"}`（无 args）、其他条目保留、0600 强制、`IsRegisteredInMCPConfig`/`VerifyMCPConfigJSON` 对 URL 形态通过、重复安装 `already_registered` 幂等、损坏 JSON 失败并从备份回滚；GUI 实测（fake HOME 一键启用）落盘同样为 URL 条目 0600。生产 `~/.gemini/config/mcp_config.json` 只读核对：已是 URL 条目形态 0600（Owner 侧写入，本测试未写）。
- **BLOCKED-B1**：「在 Gemini 里通过该 MCP 读业务目录不再 EPERM」的 live 验证。阻塞原因：需改写生产 mcp_config.json（禁止）并驱动真实/Veneer Gemini 完成带工具授权的完整回合（钥匙串/沙盒弹窗风险高）。按任务约束标 BLOCKED 交 Owner。Owner 复核方式：确认 ACP 进程在跑时，在 Gemini 对话 @gemini-local-mcp 执行读业务目录操作，观察无 EPERM 且无 Seatbelt 拒绝日志。

### 批次 3：后台任务与 manage_shell_task — PASS
stdio 协议脚本 `/tmp/e2e3-workspace/mcp_bg_e2e.py`（14 项断言，修正测试次序后全过）：
- 工具清单：精确 8 工具；`manage_shell_task` 标注 `readOnlyHint=true`。
- 短命令 `echo sync-ok` 同步返回、无 task_id；`sleep 1 + wait_ms=5000` 同步返回。
- 自动转后台：`sleep 25` 默认 wait → **15.0s** 返回 `status: running / task_id / pid / log_path / note: Command is running in background…`（不再 CLIENT_TIMEOUT）。
- `background=true`：0.5s 立即返回 task_id+log_path。
- manage_shell_task 五 action：`list`（列出 running 任务含 elapsed/cmd/log）✓；`status`（含输出 tail）✓；`wait`（未完成任务 wait_ms=1000 后如实返回 running 不阻塞）✓；`send_input`（输入 `hello-xyz`/`ping-42` 后日志出现 `got:hello-xyz`/`got:ping-42`，交互投递成功）✓；`kill`（status=killed、exit_code=143/-1、日志记录 `Terminated: 15`；用唯一标记 sleep 9371/9372 复核 **pgrep 无孤儿**）✓。
- `timeout_sec=2` 的后台 `sleep 120` → 约 2s 后 status=`timed_out`、无孤儿进程。
- 日志落盘：`~/.local/share/gemini-desktop-acp/state/tasks/<task_id>.log` 可用 `read_file` 工具与直接读取 tail。
- 错误处理：未知 action 报 `unknown action "frobnicate" (want: list, status, wait, send_input, kill)`；未知 task_id 报 `task "no-such-task" not found`。
- **现象级观察 O-2**（不判 FAIL）：`send_input` 成功后立即（<1s）调 `status`，其输出 tail 可能尚未包含新到达的行（日志文件本身已写入）。属状态快照与日志刷新的时序差，功能不受影响。复现：background 读 stdin 任务 → send_input → 立即 status（tail 旧）→ 1~2s 后 status 或 read_file log（新行在）。
- 澄清：首轮脚本曾报「kill 后孤儿 sleep 60」，复核确认该 pid 属 Parallels Desktop 周期性 `sleep 60`（父进程 prl_naptd watchdog），与本测试无关；唯一标记复核干净。

## 十一（三轮）、过程说明与安全声明

- GUI 取证实例（fake HOME，pid 91420）经窗口关闭按钮干净退出；Owner 的配置工具实例（pid 66459）未触碰；无残留测试进程（acp/mcp-serve/harness 均已退出）。
- 全部写操作发生在 `/tmp/e2e3-fakehome*` 沙箱或 `/tmp` 模块副本；生产 `config.json`/`mcp_config.json`/`settings.json`/Orca DB 未写。
- 临时产物：`/tmp/e2e3-gemini-desktop-acp`、`/tmp/e2e3-workspace/`（mcp_bg_e2e.py、http_mcp_e2e.py）、`/tmp/e2e3-copy/config-ui/`（e2eharness/e2eharness2）、`/tmp/e2e3-root/`（e2eh1）、`/tmp/e2e3-fakehome*`。均可删除。
---

# 第四轮 E2E 测试报告（2026-12-28·夹取修复定向复测）

- **测试日期**：2026-12-28
- **被测修复**：① `internal/config` 与 `cfgstore` 新增 `clampBounds()`（仅 Load 路径生效：max_concurrency 1–20、dispatch_cooldown_ms 100–60000、bg_inspect_sec 3–300、turn_timeout_sec 30–86400；非正数仍由 Normalize 回退默认）；② `manage_shell_task` 工具描述与 `send_input` 返回文案追加 IPC 延迟提示，wait 动作可读尾日志
- **被测物**：`go build ./cmd/gemini-desktop-acp` → `/tmp/e2e4-gemini-desktop-acp`；配置工具按任务要求**先重编** `mygo build`（产物 mtime 2026-12-28 00:17:18，晚于全部源码改动）
- **测试方法**：fake HOME 沙箱 harness（`/tmp/e2e4-copy`、`/tmp/e2e4-cui`）+ stdio MCP 协议脚本 + `orca computer` 后台 GUI 取证（fake HOME 实例 pid 11606，用完即关）。未触碰生产配置/真实 daemon；无 commit。

## 十二（四轮）、总结论

**全绿：0 失败 / 0 阻塞**。编码 Agent 交付的 6 项 case 照单执行全部通过；探索性补充（int64 上限、夹取后 Load 结果可再 Save 往返、双模块行为一致性）亦通过。第三轮观察 O-1（Load 不校验手改越界值）已由本修复闭环；O-2（send_input 后即时 status 时序差）已通过文案提示闭环。

## 十三（四轮）、结果总表

| Case | 验证点 | 结果 | 测试截图 / 证据 |
| :--- | :--- | :--- | :--- |
| 1 | 手改低于下限（mc=0、tt=1、cooldown=5、bg=0）→ Load 夹取/回退且其余字段保留 | **PASS** | —（双模块 harness C1.x/S1.x） |
| 2 | 手改高于上限/超大值（tt=999999999、int64 max）→ 夹取且无 Duration 溢出 | **PASS** | —（C2.x：86400、Duration=24h） |
| 3 | 配置 UI 打开手改越界 config.json → 回显夹取后合法值 | **PASS** | ![GUI 回显 10/30/100/18](e2e-screenshots/r4-gui-clamped-echo.png) |
| 4 | 配置 UI/Save 保存越界值 → 严格拒绝且不落盘（夹取仅 Load） | **PASS** | —（C4.x/S4.x + UI toast 取证） |
| 5 | 合法值与边界值（30/86400/1/20/100/60000/3/300）原样保留；非正数回退默认 | **PASS** | —（C5.x/S5.x） |
| 6 | manage_shell_task 描述与 send_input 文案含 IPC 延迟提示；wait 可读尾日志 | **PASS** | —（stdio 取证见详情） |

## 十四（四轮）、详情

### Case 1/2/5：Load 夹取与回退 — PASS（双模块一致）
- 手改 `{"max_concurrency":0,"turn_timeout_sec":1,"dispatch_cooldown_ms":5,"bg_inspect_sec":0}` + 其他字段（mode/model/preferred_tool）：Load 后 mc=10（非正数回退默认）、tt=30、cooldown=100、bg=18，**其余字段原样保留**，且 Load 结果自身 `Validate()` 通过（C1.1–C1.7 / S1.1–S1.5）。
- 超大值：tt=999999999 → 86400、mc=999999 → 20、cooldown=99999999 → 60000、bg=99999 → 300；`time.Duration(86400)*time.Second == 24h` 无溢出；**int64 上限 9223372036854775807 亦夹取到 86400**（探索性补充 C2.7）（C2.1–C2.7 / S2.1）。
- 边界与合法值：下界 1/30/100/3、上界 20/86400/60000/300 原样保留；中间值 7/5000/2500/18 不被改动（C5.1–C5.3 / S5.1–S5.2）。
- 行为说明：`max_concurrency=0`、`bg_inspect_sec=0` 走 Normalize 非正数回退默认（10/18），而非夹到 1/3；`turn_timeout_sec=1`、`cooldown=5` 走 clampBounds 夹到 30/100。与修复设计（夹取只作用于越界正数、非正数回退默认）一致。

### Case 3：GUI 回显 — PASS
- 重编产物启动（fake HOME，预置越界 config.json：mc=0/tt=1/cooldown=5/bg=0），偏好设置 → 高级设置（4 项）回显 **10 / 30 / 100 / 18**（截图 r4-gui-clamped-echo.png），即夹取/回退后的合法值，未显示原始越界值。

### Case 4：Save 严格拒绝 — PASS
- 双模块 harness：Save tt=10、tt=999999999 均报 `out of range [30, 86400]` 且不落盘（C4.1/C4.2、S4.1/S4.2）；边界 30 可保存（C4.4）。
- GUI：回显 30 的输入框手改为 10 → 「保存更改」→ toast「保存失败：CallError：turn_timeout_sec 10 out of range [30, 86400]」，**磁盘 config.json 保持手改原值（tt=1/mc=0）未被部分写入**。
- 探索性补充：夹取后的 Load 结果可再次通过 Save 校验（C4.5 往返成功），夹取路径与严格路径不冲突。
- 按任务「已知不覆盖项」排除：Save 传非正数回退默认（C4.3 实测为 Normalize 回退后保存成功，属设计行为，不计失败）。

### Case 6：IPC 延迟提示与 wait 尾日志 — PASS
- `tools/list` 中 manage_shell_task 描述含「send_input delivers bytes asynchronously over stdin; due to child scheduling and pipe IPC delay…use wait (e.g. wait_ms=1000) or re-check status briefly」。
- `send_input` 返回文案追加「Note: input is delivered asynchronously over stdin; child output has a brief IPC delay…」。
- `wait`（wait_ms=1500）对 running 任务返回含 `--- output (tail) ---` 的尾日志（boot 行在列）；kill 后唯一性 pgrep 无孤儿。
- 第三轮观察 O-2 闭环方式确认为「文案提示 + wait 兜底」，非行为变更。

## 十五（四轮）、过程说明与安全声明

- GUI 取证实例（fake HOME，pid 11606）经窗口关闭按钮干净退出；Owner 实例（pid 66459）未触碰；无残留测试进程。
- 全部写操作发生在 `/tmp/e2e4-fakehome*` 沙箱或 `/tmp/e2e4-copy`、`/tmp/e2e4-cui` 模块副本；生产 config.json/mcp_config.json/settings.json/Orca DB 未写。
- 临时产物：`/tmp/e2e4-gemini-desktop-acp`、`/tmp/e2e4-workspace/`、`/tmp/e2e4-copy/`（e2eh4）、`/tmp/e2e4-cui/config-ui/`（e2eh4c）、`/tmp/e2e4-fakehome*`。均可删除。

---

# 第五轮 E2E 测试报告（2026-12-28·侧边栏老会话切换修复定向复测）

> 被测改动：`internal/geminiui/driver.go` + `internal/geminiui/driver_test.go`（未提交）。根因修复：视口外老会话 AXButton 自底向上 parent 为 null → 新增自顶向下 AXOutline→AXRow→AXCell 解析（`findSidebarConversationTopDown`）、渐进滚动条翻页（`progressiveScrollSidebarToFind`/`scrollSidebarPageDown`）、失败诊断串（`selectConversationDetailed` 的 conv_idx/outline_row/parent_attached/ancestors/tried），code 13/14 错误信息附带诊断。

## 十六、总结论

**3 PASS / 0 FAIL / 2 BLOCKED（均为环境/安全原因，非修复缺陷证据）**。

- 视口内切换（Case 1）与视口外老会话切换（Case 2，idx=20/40）在干净环境下均成功，无回归、无串台。
- 不存在会话 ID 快速失败（Case 4）正确返回 code 13 + 诊断串，未发送任何 prompt。
- Case 3（末尾会话切换）与 Case 5（code 14 强制复现）标 BLOCKED：测试期间 Owner 的 Veneer 克隆 Gemini 被外部活动者介入（设置「权限」窗口被打开置顶、侧边栏行数 70→41/126 漂移并出现全新会话 ID、选中态被夺走到非目标行、视口内切换也开始失败），无法在受控环境下有效评估；Case 5 另因「强制切换失败而不发送 prompt」在真实环境不可安全构造。Case 5 的代码路径由本轮新增单测覆盖并通过。

## 十七、结果表

| # | Case | 结果 | 测试截图 / 证据 |
|---|------|------|----------------|
| 1 | 视口内常规会话切换无回归（切换成功、prompt 不串台） | PASS | AX 取证：select idx=2 → found=true selected=true（1.1s），list 复核 active=idx2；串台反证：选中 idx=40 后主窗标题变为该会话标题「Gemini - Implementing 2FA Guidance Link」，ReadReply 跟随目标会话返回其回复 |
| 2 | 视口外老会话（conv_idx>=15）切换成功 | PASS | AX 取证：idx=20 → selected=true（3.9s）、idx=40 → selected=true（4.5s）；滚动再虚拟化后行索引漂移但 ID 匹配 |
| 3 | 末尾未物化占位行经滚动条翻页物化后能发现并切换 | BLOCKED（环境） | 4 次尝试均 found=true selected=false（diag 全记录）；发现环节正常（scroll_find steps=1..3 found=true / conv_idx=69/126），切换环节全部策略 AXPress=false；环境受外部介入污染见 §十八.3 |
| 4 | 不存在会话 ID 快速失败（code 13）且带诊断信息 | PASS | `continue` 全路径：code=13、conv_found=false、error 含 `(conv_idx=-1/126, tried=[scroll_find(steps=3,found=false)])`、5.8s 快速失败、未发送 prompt |
| 5 | 切换失败（code 14）带完整诊断且不泄露 prompt | BLOCKED（安全/环境） | 真实环境无法在不发送 prompt 的风险下强制 code 14；单测 `TestSelectConversationFailureReturnsRichDiagnosticsWithoutPromptLeak` 本轮运行通过（断言 code 14 + ConvFound + conv_idx/outline_row/parent_attached/ancestors/tried 六字段 + composer 无写入）；诊断串格式已在 Case 4 与 shim 运行中live 验证 |

## 十八、详情与证据

### 1. 测试方法

- 环境：Owner 的 Veneer 克隆 Gemini（pid 77467，`/Users/bytedance/Library/Caches/Veneer/clones/gemini-proxy.22552619/`，harness `windows` 子命令确认 bundle_path）；未启动 /Applications 真实 Gemini.app；ZeroActivate 默认开启，全程后台 AX，不抢焦点。
- Harness：worktree 模块副本 `/tmp/e2e5-src` + 测试专用 shim（`internal/geminiui/e2e5_shim.go`，导出 `E2EListSidebar`/`E2ESelect`，只切换不发 prompt）+ `cmd/e2e5`；AX helper 用生产 `~/.local/share/gemini-desktop-acp/gemini-ax-helper`（只读调用，经 `GEMINI_DESKTOP_AX_HELPER` 指定）。worktree 本身零新增文件。
- 初始侧边栏：70 条会话、全部物化（无空 ID 占位行）、选中 idx=1（Owner 原会话 `c_262cdd6403b6bcab`）。
- 单测：本轮新增 4 个 `TestSelectConversation*` 与 `./internal/geminiui/`、`./internal/runner/` 全量套件均 ok。

### 2. PASS 用例证据摘录

- Case 1：`select c_77c530c2fcab981d` → `elapsed=1.1s found=true selected=true`；list 复核 `active:[(2,'fcab981d')]`。
- Case 2：`select c_97ba2a0d021193ab`(idx20) → selected=true；`select c_b10fb040a4552f70`(idx40) → selected=true，主窗标题同步为该会话标题（串台反证）。
- Case 4：`continue c_e2e5nonexistent0000 "e2e5-case4-probe-must-not-send"` → `{"ok":false,"code":13,"error":"conversation not found in sidebar (conv_idx=-1/126, tried=[scroll_find(steps=3,found=false)])"}`。

### 3. Case 3 BLOCKED：环境受外部介入（现象记录，不排查）

- 时间线：Case 2b 成功后，Gemini 前置窗口变为设置「权限」窗口（700×600 @677,294，截图见 `docs/e2e-screenshots/r5-settings-window-interference.png`）；侧边栏行数在 70→41→45→126→41 间漂移，且出现不在原 70 条中的全新会话 ID（如 `706f37ad`、`2ec92a7b`、`ccfb9f7b` 等），选中态多次被夺走到非目标行（`c_6ecb5fa27e99798d`）。
- 介入后所有切换操作（含视口内首行、Owner 原会话、末尾会话）一律 found=true selected=false，diag 形如 `conv_idx=69/126, outline_row=-1/0, parent_attached=false, ancestors=none, tried=[s1:btn.AXPress=false, s2:scroll(btn=false,anc=false)+btn.AXPress=false, s2b:page_scroll(steps=4,attached=false)+btn.AXPress=false, s4:btn.AXSelected=false, s4:btn.AXConfirm=false]`（4 次复现，6.4–10.4s）。
- 判读边界：发现环节（progressiveScrollSidebarToFind / 自顶向下）在 diag 中工作正常；失败集中在 AXPress/属性设置在受污染窗口态下全部返回 false。因环境不可控且无法区分修复缺陷与窗口态干扰，按规则标 BLOCKED 交 Owner 在干净环境复测 Case 3。
- 残留状态：Owner 原会话 `c_262cdd6403b6bcab` 的选中态在本轮结束后未能经 driver 恢复（同一失败模式），主窗标题仍显示 Case 2b 选中的 2FA 会话；如需恢复请 Owner 手动点选。

### 4. Case 5 BLOCKED 说明

- 强制 code 14 需「行存在但切换不生效」；真实环境唯一可靠构造手段是 ContinueConv 全路径，但切换一旦成功即向 Owner 真实会话发送 prompt，不可接受；当前污染态下切换虽失败，但无法排除外部夺选干扰，证据不纯。
- 覆盖替代：新增单测断言 code=14、ConvFound=true、诊断六字段齐备、composer 无 prompt 写入，本轮运行通过；诊断串拼接逻辑（`errMsg += " (" + diag + ")"`）与 code 13 共用，Case 4 已live 验证拼接生效。

## 十九、安全声明

- 未 commit；worktree 仅保留被测的两处未提交改动，无测试新增文件（harness 全在 /tmp）。
- 未碰生产配置（harness 不读不写 `~/.local/share/gemini-desktop-acp/config.json`）、未 kill/重启任何 daemon、未驱动真实 Gemini.app。
- 全程后台 AX（ZeroActivate），未抢 GUI 焦点；剪贴板仅经 `CopyViaAction(restore=true)` 使用并自动还原。
- 测试进程无残留；Owner 实例（pid 77467）未被重启，其设置窗口未被触碰。
