# ADR-0006: 侧边栏老会话切换五级策略 + 自顶向下 `AXOutline` 解析与渐进滚动

- **状态**：Accepted
- **日期**：2026-12-28

## 背景

在 Orca 续聊侧边栏中排位靠后的老会话时，触发 `code 14: failed to switch to target conversation in sidebar`。尽管 `internal/geminiui/driver.go` 的 `selectConversationStatus` 已有 5 级切换策略（`AXPress` → `AXScrollToVisible` → 祖父 `AXRow` 选中 → `AXSelected`/`AXConfirm` → 子按钮兜底），实测对视口外老会话仍全部失效。

对 Veneer Gemini 真实侧边栏 AX 树（81 `AXRow` / 70 会话 / 4 末尾占位行）只读取证发现精确根因：
- 视口内前 13 条会话的 `AXButton.AXParent` 正常指向 `AXCell -> AXRow -> AXOutline`；
- 视口外后 57 条老会话受 SwiftUI `List` / `NSOutlineView` 虚拟化影响，**自顶向下**仍能遍历到 `AXButton`（`found=true`），但**自底向上**对 `AXButton` 调 `AXParent` 返回 `nil`（而外层 `AXCell` 与 `AXRow` 的 `AXParent` 完好）；
- 原实现仅靠自底向上 `collectAncestors` 获取祖先导致 `ancestors` 为空，使策略 2 的 `AXScrollToVisible` 与策略 3 的 `AXRow` 选中全部空转。

## 决策

在 `internal/geminiui/driver.go` 中增强侧边栏切换机制：
1. **自顶向下祖先解析（`findSidebarConversationTopDown`）**：当自底向上 `Parent()` 返回空或未触达 `AXRow` 时，从 `AXOutline` 自顶向下遍历 `AXRow -> AXCell -> AXButton` 精准找回包裹的 `AXCell` 与 `AXRow`，驱动真正的 `AXRow.AXScrollToVisible` 与 `AXRow` 选中。
2. **策略 2b 渐进滚动条翻页**：若 `AXScrollToVisible` 后 `AXButton.AXParent` 仍未挂载（未进视口），通过侧边栏 `AXScrollBar` 的 `AXIncrementPage`（兜底 `AXIncrement`）渐进翻页直至节点物化后重查并点击。
3. **未物化占位行发现（`progressiveScrollSidebarToFind`）**：当初次 `found=false` 时对末尾 `AXRow` 滚入并翻页（最多 5 步，列表无变化即早退）。
4. **结构化失败诊断（`selectConversationDetailed`）**：保留安全闸门（绝不向无关会话错发 prompt），并在 code 13/14 错误中附带 `conv_idx`、`outline_row`、`parent_attached`、`ancestors` 来源、`any_selected` 迁移与 `tried=[...]` 策略轨迹。

## 权衡与后果

- **收益**：修复视口外虚拟化老会话切换失效问题，视口内常规会话仍走策略 1 零额外开销，失败时具备一次定位的可观测诊断信息。
