# 调研报告：绕过无障碍自动化直接注册 Gemini.app 内置 MCP 的可行性

> **调研日期**：2026-12-27  
> **实测环境**：macOS 27.2.1 (`26B131`) · `/Applications/Gemini.app` v1.159.5.1849 (`com.google.GeminiMacOS`)  
> **调研方式**：全程只读（`ls -laO@` / `stat` / `xattr` / `codesign -d --entitlements` / `plutil` / `strings`），未修改任何真实用户数据或应用配置。

---

## 一、核心结论

1. **直接修改 Gemini.app 私有应用数据（`~/Library/Application Support/com.google.GeminiMacOS` / Preferences plist / SwiftData SQLite）：不可行，不建议硬凑方案。**
   - 原因：受 macOS App Data Protection（`kTCCServiceSystemPolicyAppData` / `com.apple.macl`）拦截，第三方进程连 `stat` 都返回 `Operation not permitted`；且其内部使用私有 SwiftData 模型 `PersistentCustomLocalMcpServer`，伴随 `CustomLocalMcpSchemaHasher` 校验与两阶段确认流，直接改库不仅需要 Full Disk Access 级权限，还存在版本升级即损坏数据的极高风险。
2. **新发现一条可写的文件型配置通道：`~/.gemini/config/mcp_config.json`（高潜力，需单点实测验证权限与审批行为后再决定是否采用）。**
   - Gemini.app 的 `McpServerRegistry` 原生内置了 `loadMcpConfigFile(from:notifyObservers:)` 监听 `.gemini/config/mcp_config.json`（来源枚举 `CUSTOM_LOCAL_MCP_SOURCE_MCP_CONFIG_JSON`，与 Settings UI 来源 `CUSTOM_LOCAL_MCP_SOURCE_SETTINGS_UI` 并列）。
   - 该文件位于 `~/.gemini/config/`（非 App Data 保护目录），普通用户进程可直接读写；但它带有严格的**大小/权限/规范路径校验**（`failed size, permission, or canonical-path validation`），且可能仍需在首次启用/调用时完成账户级确认或 `fullFileAccess=true` 审批。

---

## 二、Gemini.app 本地数据布局与保护机制实测

### 2.1 应用签名与 Entitlements

对 `/Applications/Gemini.app` 执行 `codesign -d --entitlements -` 与 `plutil -p` 实测结果：

- `CFBundleIdentifier`：`com.google.GeminiMacOS`
- `CFBundleShortVersionString`：`1.159.5.1849`（`LSMinimumSystemVersion = 15.0`）
- `com.apple.security.app-sandbox`：`false`（主应用非沙盒，但两个插件 `FinderSync`、`WidgetExtension` 为沙盒扩展）
- `com.apple.security.application-groups`：`group.com.google.common`、`group.com.google.gemini`
- `keychain-access-groups`：`EQHXZ8M8AV.com.google.GeminiMacOS`

### 2.2 本地目录权限与保护范围实测

| 路径 | 只读探测结果 | 保护机制 / 原因 | 是否含 MCP 注册表 |
| --- | --- | --- | --- |
| `~/Library/Application Support/com.google.GeminiMacOS` | `ls` / `stat` / `xattr` 均报错 `Operation not permitted` (`EPERM`) | macOS App Data Protection（`kTCCServiceSystemPolicyAppData` + MACL），限制其他应用访问同级应用私有数据 | **是**（SwiftData `PersistentCustomLocalMcpServer` 存储于此） |
| `~/Library/Application Support/com.google.GeminiMacOS.launcher` | `Operation not permitted` | 同上 | 否（启动器数据） |
| `~/Library/Containers/com.google.GeminiMacOS.FinderSync` / `WidgetExtension` | `Operation not permitted` | App Sandbox 容器 + TCC App Data 保护 | 否 |
| `~/Library/Preferences/com.google.GeminiMacOS*.plist`（3 个文件） | `ls` 可见文件名与大小（主 plist 33 KB），`open/read` 报 `Operation not permitted` | macOS Preferences / App Data 保护 | 仅偏好与部分状态（非主 MCP DB） |
| `~/Library/Group Containers/group.com.google.gemini` | `ls`/`find` 可读，目录带 `com.apple.macl` (72 B) 与 `com.apple.containermanager.identity` (116 B) | App Group 共享容器 | **否**（实测仅含 `KeyValuePersistenceStore` 下的 `vega_remy_dm`、`file_upload_consent`、`vega_monothread_onboarding`、`vega_app_experience` 四个 `.bin` 状态） |
| `~/Library/Application Support/Google/Janus` | 不存在 (`No such file or directory`) | — | 否（二进制中仅作为 `git-mcp-credentials` 凭证路径引用） |
| `~/.gemini/settings.json` | 普通用户可读写（`-rw-r--r--@`） | 无 TCC 拦截 | 仅 Gemini CLI 使用（Path A）；Gemini.app **不读**此文件 |
| `~/.gemini/config/mcp_config.json` | **已存在且普通用户可读写**（当前 `-rw-r--r--@`，0 字节） | 无 TCC 拦截，位于用户主目录 | **是（Gemini.app 原生监听的配置文件通道）** |

---

## 三、Gemini.app 内部 MCP 存储形态（只读二进制证据）

对 `/Applications/Gemini.app/Contents/MacOS/Gemini` 执行只读符号与字符串分析，确认本地自定义 MCP 存在**两条并行持久化/加载路径**（源码归属 `googlemac/Janus/MacApplication/DesktopTools/McpServerRegistry.swift`）：

### 3.1 路径 1：Settings UI 注册 → SwiftData（SQLite）

- 模型类：`_TtC61googlemac_Janus_MacApplication_DesktopTools_McpServerRegistry30PersistentCustomLocalMcpServer`（归属 SwiftData，`CustomMCP: Failed to fetch local MCP servers from SwiftData`、`[McpServerRegistry] Failed to persist operations to SwiftData`）。
- 配套校验机制：
  - `CustomLocalMcpSchemaHasher` / `schemaHash`：对暴露的工具 schema 计算哈希校验；
  - 两阶段确认：`prepareCustomLocalMcpServer(info:)` → `confirmCustomLocalMcpServer(info:)`；
  - 保留 ID 拦截：`[McpServerRegistry] Refusing to register non-bundled server with reserved 1P ID`；
  - 远端/云端自定义 MCP 则通过 RPC `/$rpc/assistant.mobile.robin.RobinService/{List,Create,Update,Delete}CustomMcpServer` 同步，不适用于本地 stdio MCP。

**不可行结论**：该路径既被 macOS TCC/MACL 强隔离（无 Full Disk Access 无法读取甚至 `stat`），又绑定 SwiftData 私有 schema、schema 哈希与两阶段确认状态，强行写库属于高危脆弱黑盒操作，**明确排除**。

### 3.2 路径 2：文件型配置 → `~/.gemini/config/mcp_config.json`

二进制中存在完整的独立加载与监听实现：

- 目标路径：`.gemini/config/mcp_config.json`（`configuredMcpConfigFileURL`）
- 解析模型：`McpConfigFile`、`McpConfigServerEntry`、`parseValidMcpConfigServer(serverId:entry:configPath:logErrors:)`
- 热监听：`loadMcpConfigFile(from:notifyObservers:)`、`mcpConfigChangeObservers`、`activeMcpConfigReloadTask`
- 来源标记：`CUSTOM_LOCAL_MCP_SOURCE_MCP_CONFIG_JSON`
- 明确的安全与格式守卫：
  1. `[McpServerRegistry] Skipping mcp_config.json that failed size, permission, or canonical-path validation` —— 要求规范实体路径（非 symlink）、合规文件大小与严格文件权限（预期 `0600`；当前本机空文件为 `0644`，若直接沿用权限可能被静默跳过）；
  2. `[McpServerRegistry] Failed to decode mcp_config.json:` —— JSON 结构须匹配 `McpConfigFile`（`mcpServers` 映射）；
  3. `[McpServerRegistry] Skipping mcp_config.json entry with invalid HTTP URL` / `non-loopback HTTP command` + `CustomLocalMcpCommandSanitizer` + `SantaAppBlockChecker`；
  4. 审批与权限门控：二进制中同时存在 `lastAcknowledgedMcpConfigGenerationByAccount` 与 `[StartMcpServerTool] Waiting for user approval (fullFileAccess=true)`，表明通过 `mcp_config.json` 注入的本地 MCP **很可能需要用户在 Gemini.app 内完成一次 generation 确认或首次 `fullFileAccess=true` 审批**，未必能完全零交互静默授予完整文件访问权限。

---

## 四、方案对比与建议

| 方案 | 权限要求 | 稳定性 / 升级兼容性 | 能否授予完整文件访问权限 | 工程成本 | 建议 |
| --- | --- | --- | --- | --- | --- |
| **A. 直接写 SwiftData DB / plist**（`Application Support/com.google.GeminiMacOS`） | 极高（Full Disk Access / App Data TCC） | 极差（私有 SwiftData schema + `schemaHash`，随版本随时变更/损坏） | 否（绕过确认流风险极高） | 极高 | **❌ 明确放弃** |
| **B. 写 `~/.gemini/config/mcp_config.json`**（新发现通道） | 低（普通用户写 `~/.gemini/config/`，`chmod 0600`） | 中（Gemini.app 原生代码支持，但无公开稳定 SLA，受内部特性开关与校验规则约束） | **待实测验证**（可能触发首次确认 / `fullFileAccess=true` 审批弹窗） | 低 | **⚠️ 推荐列为下一步单点验证项**（先用最小手动测试确认格式、`0600` 权限与首次审批行为，再决定是否纳入自动配置） |
| **C. 现有 Path B（AX 无障碍 7 步自动化）** | 中（辅助功能权限，已有拖拽助手引导） | 中低（依赖 Gemini.app UI 控件锚点与版本文案） | 是（完整勾选「授予完整文件访问权限」） | 高 | **保留为可选自动路径**（失败即明确降级，不夸大状态） |
| **D. 现有 Path A（`settings.json`）+ 手动导入 `local-mcp.json`** | 最低（无需额外系统权限） | 最高（走官方 UI 导入流程，无私有协议耦合） | 是（用户亲手勾选确认，符合高权限安全边界） | 极低 | **✅ 保持为主兜底方案** |

### 下一步建议（供统筹决策）

若希望进一步降低用户手动导入成本，可在单独任务中对 `~/.gemini/config/mcp_config.json` 做一次**最小受控实验**（备份原 0 字节文件 → `chmod 0600` 写入标准 `mcpServers` → 观察 Gemini.app 是否自动加载 `gemini-local-mcp` 及首次调用时的审批交互）。若实验确认无需复杂 UI 自动化即可稳定生效，可将其升级为 Path B 的首选实现，并将现有 AX 自动化与手动导入保留为降级兜底。
