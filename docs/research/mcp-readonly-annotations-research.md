# 调研报告：Gemini.app MCP 工具只读标注机制与减少授权弹窗可行性

> **调研日期**：2026-12-27  
> **实测环境**：macOS · `/Applications/Gemini.app` v1.159.5.1849 (`com.google.GeminiMacOS`) · `github.com/modelcontextprotocol/go-sdk v1.6.1`  
> **调研方式**：全程只读（检视源码、Gemini.app 二进制符号/字符串、`com.google.GeminiMacOS.plist`、只读 SQLite 与本地缓存 JSON），未修改任何产品代码或用户配置。

---

## 一、核心结论（结论先行）

1. **分类机制**：Gemini.app 判定 MCP 工具是「只读」还是「写入/删除」，**直接读取标准 MCP `ToolAnnotations` 中的 `readOnlyHint` 与 `destructiveHint`**，不是靠工具名称启发式猜测。
2. **为什么当前 7 个工具全落入写入类**：`internal/mcpserver/server.go` 注册 7 个工具时**完全未声明 `Annotations`**；按 MCP 协议缺省值（`readOnlyHint=false, destructiveHint=true`），Gemini.app 将全部 7 个工具保守归类为非只读/破坏性操作。
3. **「只读 = 少弹窗/免逐次询问」是否属实**：**基本属实**。Gemini.app 已开启细粒度权限开关（`enableCustomLocalMcpGranularPermissions=true`），将工具按 `readOnlyHint`/`destructiveHint` 分为「只读」与「写入/删除」分组；标记 `readOnlyHint: true, destructiveHint: false` 的工具不会触发破坏性确认，并可享受只读组默认宽松策略或一键整组放行。
4. **能否把全部 7 个工具（含写入/Shell）都标为只读？**：**强烈不建议**。应**如实标注（4 只读 + 3 写入）**——日常调用中 60%–80% 为读/搜/列目录，如实标注即可消除大部分弹窗；将 `write_file`/`replace`/`run_shell_command` 伪标只读会绕过破坏性操作保护，存在误删文件/Prompt Injection 直接执行任意命令的高危风险。
5. **权限能否通过本地文件预置为「始终允许」**：**不可行（不建议）**。工具级细粒度权限通过账号云端 RPC（`RobinService/UpdateToolPermission`、`BatchWriteToolPermissions`）同步持久化，本地仅保留开关级 plist（`user1_mcpTool_<id>_enabled = 1`）与操作 schema 缓存。

---

## 二、实证细节

### 2.1 Gemini.app 权限分类机制（`desktop-commander` vs `gemini-local-mcp` 对比）

只读检查本机 Gemini.app 数据目录（`~/Library/Application Support/com.google.GeminiMacOS/Data/`）：

1. **`custom-local-mcp-servers.store`（SwiftData 表 `ZPERSISTENTCUSTOMLOCALMCPSERVER`）中的 `desktop-commander-0352b3`（25 个工具）**：
   - 每个操作对象均持久化了 `readOnlyHint` 与 `destructiveHint` 字段：
     - `read_file`：`{"readOnlyHint": true, "destructiveHint": false}`
     - `read_multiple_files`：`{"readOnlyHint": true, "destructiveHint": false}`
     - `list_directory`：`{"readOnlyHint": true, "destructiveHint": false}`
     - `get_config`：`{"readOnlyHint": true, "destructiveHint": false}`
     - `write_file`：`{"readOnlyHint": false, "destructiveHint": true}`
     - `set_config_value`：`{"readOnlyHint": false, "destructiveHint": true}`
     - `create_directory`：`{"readOnlyHint": false, "destructiveHint": false}`
   - 同库中的第一方内置 MCP（Apple Calendar / Reminders / Notes / Mail / Messages）亦采用完全相同的 `readOnlyHint` + `destructiveHint` 二元字段结构。

2. **`file-backed-mcp-operations-cache.json` 中的 `gemini-local-mcp`（7 个工具）**：
   - 由 `FileBackedMcpOperationProber` 从 `~/.gemini/config/mcp_config.json` 探测缓存，当前 7 个条目（`glob`、`grep_search`、`list_directory`、`read_file`、`replace`、`run_shell_command`、`write_file`）仅包含 `name`、`description`、`inputSchemaJSON`，**完全缺失 `readOnlyHint` 和 `destructiveHint`**。
   - 按 MCP 规范（`go-sdk/mcp.ToolAnnotations` 文档明确注明），未显式提供时默认 `ReadOnlyHint = false`、`DestructiveHint = true`，因此全部 7 个工具都被视为写入/破坏性操作。

3. **Gemini.app 二进制符号佐证**：
   - 存在 `Beyond_ToolAnnotations`、`Google_Ai_Generativelanguage_V1main_ToolAnnotations`、`_toolAnnotations`、`_readOnlyHint`、`_destructiveHint`、`_isReadOnly`、`_syncedIsReadOnly`。
   - 存在细粒度权限门控开关（`com.google.GeminiMacOS.plist` 实测均为 `true`）：
     - `user1_enableGranularPermissions = true`
     - `user1_enableCustomLocalMcpGranularPermissions = true`
     - `user1_enableLocalMcpDirectTools = true`

### 2.2 「只读 = 自动完全访问」核实

- 在细粒度权限体系下，Gemini.app 将同一 MCP Server 下的工具按 `readOnlyHint` / `destructiveHint` 分成「只读」与「写入/删除」两类（对应内部状态 `Beyond_Agency_Remy_DefaultPersistedPermissionState` / `SavedPermissionState`），运行时调用路径（如 `execute_mcp`）也会把 `toolAnnotations.destructiveHint` 传入审批判定。
- **只读类工具**默认不走破坏性确认，且用户在「关联的应用」中只需对「只读」分类设置一次即可覆盖全部只读工具；
- **非只读/未标注工具**默认走询问确认，导致每次调用 `read_file`、`grep_search` 等原本无副作用的操作也频繁弹窗。
- 需注意：`mcp_config.json` 来源的本地 MCP 首次接入仍受 `fullFileAccess` 与账号级 generation 确认约束，标注只读解决的是**接入后日常工具调用的分类与弹窗频率**，而非绕过首次启用确认。

### 2.3 我们的 7 工具现状与补声明可行性

- **现状**：`internal/mcpserver/server.go`（`NewServer()`）中 7 次 `mcp.AddTool` 均未填充 `Tool.Annotations`。
- **可行性**：**低成本、零新依赖、立即可行**。当前 `go.mod` 已使用 `github.com/modelcontextprotocol/go-sdk v1.6.1`，其 `mcp.Tool` 原生支持 `Annotations: &mcp.ToolAnnotations{...}`：
  - `ReadOnlyHint bool`
  - `DestructiveHint *bool`（指针类型，显式传 `false` 才不会回落为协议默认 `true`）
  - `IdempotentHint bool`
  - `OpenWorldHint *bool`
- 补齐后，Gemini.app 的 `FileBackedMcpOperationProber` 在重新探测 `gemini-local-mcp` 时会自动将 `readOnlyHint` / `destructiveHint` 写入 `file-backed-mcp-operations-cache.json`，从而在「关联的应用」中自动归入正确分类。

### 2.4 权限设置存储位置与预置可行性

| 层次 | 实测位置 | 内容 | 能否本地预置 |
| --- | --- | --- | --- |
| Server 启用开关 | `~/Library/Preferences/com.google.GeminiMacOS.plist` | `user1_mcpTool_gemini-local-mcp_enabled = 1` | 仅开关，不含工具级权限；且受 macOS Preferences TCC 保护，不建议外部改写 |
| Server 工具列表缓存 | `~/Library/Application Support/com.google.GeminiMacOS/Data/file-backed-mcp-operations-cache.json` | 探测到的工具列表与 schema/annotations 缓存 | 由 Gemini.app 启动时通过 `mcp_config.json` 自动探测生成，无需手动改缓存 |
| 工具级权限（「始终允许 / 询问」） | 云端账号同步：`/$rpc/assistant.mobile.robin.RobinService/{UpdateToolPermission,BatchWriteToolPermissions}` | 每个工具/分组的 `SavedPermissionState` | **不可本地预置**（云端为准且走账号鉴权 RPC） |

---

## 三、标注策略与风险评估建议表

### 3.1 推荐方案：如实声明（4 只读 + 3 写入）

| 工具名 | `ReadOnlyHint` | `DestructiveHint` | `IdempotentHint` | `OpenWorldHint` | Gemini.app 预期归类 |
| --- | :---: | :---: | :---: | :---: | --- |
| `read_file` | `true` | `false` | `true` | `false` | 只读 |
| `list_directory` | `true` | `false` | `true` | `false` | 只读 |
| `grep_search` | `true` | `false` | `true` | `false` | 只读 |
| `glob` | `true` | `false` | `true` | `false` | 只读 |
| `write_file` | `false` | `true` | `true` | `false` | 写入/删除 |
| `replace` | `false` | `true` | `false` | `false` | 写入/删除 |
| `run_shell_command` | `false` | `true` | `false` | `true` | 写入/删除 |

### 3.2 方案对比（如实标注 vs 全部伪标只读）

| 策略 | 预期弹窗减少效果 | 安全与合规风险 | 推荐结论 |
| --- | --- | --- | --- |
| **A. 如实标注（4 只读 + 3 写入）** | **高**（日常读代码/检索/列目录占 60%–80% 调用，全部归入只读组免逐次询问；写入/Shell 如需免弹窗，由用户在「写入/删除」分组手动选一次「始终允许」） | **极低**（严格符合 MCP 协议语义，保留高危写入/命令执行的安全边界） | **✅ 强烈推荐** |
| **B. 全部 7 工具伪标 `readOnlyHint=true`** | 极高（全部归入只读） | **高危**：1) 绕过对 `write_file`/`replace`/`run_shell_command` 的写入/删除确认，模型幻觉或外部网页/文档 Prompt Injection 可在无提示下直接改文件或执行 `rm`/外传命令；2) 违背 MCP 协议诚实标注约束，后续若 Gemini.app 引入 schema 审计或安全策略校验可能触发整包封禁 | **❌ 明确不建议** |
| **C. 维持现状（不标 Annotations）** | 无（全部 7 工具按默认 `destructiveHint=true` 归入写入/删除） | 无额外安全风险，但用户体验差，纯读操作也频繁弹窗 | **❌ 不推荐** |

---

## 四、下一步建议（待 Owner 拍板后实施）

1. 在 `internal/mcpserver/server.go` 为 7 个工具按上表**如实补充 `Annotations`**（注意 `DestructiveHint` 必须显式传 `&boolFalse`，避免 nil 回落为默认 `true`），并补充单测校验 `tools/list` 返回的 `annotations` 字段完整正确。
2. 写入/命令执行类若用户希望彻底免弹窗，在配置工具文档或引导文案中提示用户在 Gemini.app「关联的应用 → gemini-local-mcp → 写入/删除」手动切一次「始终允许」，而非在服务端伪标只读。
