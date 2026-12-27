# 调研报告：Gemini.app 本地 MCP 进程的 Seatbelt 沙盒限制与 `fullFileAccess` 正解

> **调研日期**：2026-12-27  
> **实测环境**：macOS（Apple Silicon） · `/Applications/Gemini.app` v1.159.5.1849（`com.google.GeminiMacOS`） · 本机运行中的 Veneer 克隆 Gemini + `~/.gemini/config/mcp_config.json` 注入的 `@gemini-local-mcp`  
> **调研方式**：只读二进制分析（`codesign` / `strings` / `plutil`）+ 真实运行时只读路径矩阵实测（未修改任何产品代码、未修改用户配置、未提交）。

---

## 一、核心结论（结论先行）

1. **是的，Gemini.app 的所有本地 stdio MCP 子进程全部运行在受限 macOS Seatbelt 沙盒（`/usr/bin/sandbox-exec`）里。**
   - 宿主 `Gemini.app` 自身**不是** App Sandbox（`com.apple.security.app-sandbox = false`），而是其内置的 `SandboxServiceImpl` 主动用 `/usr/bin/sandbox-exec` + 动态生成的 `(version 1) (deny default)` Seatbelt Profile 来拉起每一个本地 MCP 进程。
2. **为什么 `~/.local/share/gemini-desktop-acp/` 能放行，而 `~/.gemini`、`~/Desktop`、业务代码目录、`ps` 全部 `EPERM`？**
   - 不是继承容器权限，而是命中了 Gemini.app **默认 MCP 沙盒（`CUSTOM_MCP_SANDBOX_MODE_DEFAULT`）** 的硬编码白名单：仅放行系统目录、`/tmp`、**7 个包管理器缓存目录**（`~/.cache`、`~/.npm`、`~/.nvm`、`~/.cargo`、**`~/.local`**、`~/.bun`、`~/.deno`），以及当前对话显式关联的 `connectedFolders`。
   - 进程信息仅放行 `(allow process-info* (target self))`，因此 `ps` 查其他进程报 `EPERM`。
   - Gemini 原生文件工具自带的 `~/.gemini/users/user1` 工作区**不会**自动作为 `connectedFolders` 下放给 MCP 子进程。
3. **重大产品影响：当前通过 `~/.gemini/config/mcp_config.json` 注入 `@gemini-local-mcp` 的方式，在默认状态下无法访问任何业务代码目录（实测 `~/orca/...`、`~/Desktop`、`~/.gemini` 全部 `EPERM`）。**
   - `mcp_config.json`（`CUSTOM_LOCAL_MCP_SOURCE_MCP_CONFIG_JSON`）走的是 `Default` 受限沙盒，且不会出现在 Gemini.app「关联的应用」Settings UI 中，用户无法在单 MCP 设置里给它勾选 `Full Access`。
   - **现状文案失实**：配置 UI 第 3 步当前宣称「注入免授权的完全访问的文件读写命令执行工具，绕过 Gemini 关联文件夹权限机制」——在未开启全盘访问前，该宣称在技术上**不成立**。
4. **真正的解法（两条官方通道）**：
   - **正解 A（推荐优先验证）**：引导用户在 Gemini.app 中开启原生 **「允许访问所有文件和文件夹（Allow access to all files and folders）」**（`hasFullComputerAccess` / `allowAllFilesAndFolders`）。二进制签名 `spinUpServerImpl(...connectedFolders:hasFullComputerAccess:...)` 证实：当会话具备 `hasFullComputerAccess=true` 时，沙盒会同步放开 MCP 子进程的全盘读写执行（仅保留安全黑名单）。
   - **正解 B（单 MCP 精细授权）**：通过 Gemini.app「设置 → 关联的应用 → 添加自定义应用」手动导入 MCP 并选择 **「沙盒设置 → 完整访问权限（Full Access）」**（持久化到 SwiftData 的 `McpSandboxConfig`，受 macOS App Data TCC 保护，无法程序化静默写入）。

---

## 二、实证证据

### 2.1 宿主签名与沙盒机制来源

对 `/Applications/Gemini.app/Contents/MacOS/Gemini` 执行 `codesign -d --entitlements -` 与 `strings` 分析：

- **宿主非 App Sandbox**：`com.apple.security.app-sandbox = false`；
- **主动拉起 Seatbelt**：二进制内存在 `/usr/bin/sandbox-exec` 调用以及 `SandboxServiceImpl`（`_TtC92googlemac_Janus_MacApplication_Services_SandboxService_Implementation_Implementation_ImplLib18SandboxServiceImpl`）内置的完整 Seatbelt Profile 模板：

```scheme
(version 1)
(deny default)
(allow sysctl-read)
(allow process-fork)
(allow process-info* (target self))
(allow process-info-pidinfo)
(allow signal (target same-sandbox))
(allow user-preference-read)
(allow file-read-data file-read-metadata (literal "/"))
(allow file-read* file-map-executable process-exec*
       (subpath "/Library") (subpath "/System") (subpath "/bin")
       (subpath "/dev") (subpath "/etc") (subpath "/mnt")
       (subpath "/opt") (subpath "/private/etc") (subpath "/sbin") (subpath "/usr"))
```

- **默认放行范围（官方本地化文案原话）**：
  - 取自 `/Applications/Gemini.app/Contents/Resources/zh_CN.lproj/App.strings` 与 `en.lproj/App.strings`：
  - `CUSTOM_MCP_SANDBOX_MODE_DEFAULT_DESC`：
    > 「允许对关联文件夹、系统临时目录和软件包管理系统缓存（`~/.cache`、`~/.npm`、`~/.nvm`、`~/.cargo`、`~/.local`、`~/.bun` 和 `~/.deno`）进行读取/写入/执行操作。允许出站网络访问。」
  - `CUSTOM_MCP_SANDBOX_MODE_FULL_ACCESS_DESC`：
    > 「允许对所有文件夹进行读取/写入/执行操作。允许出站网络访问。」
- **永久硬拒绝黑名单（即使开启 Full Access 依然拦截）**：
  - 写保护：`(deny file-write* (regex #"^~/.gemini$") (regex #"^~/.gemini/config(/|$)") (regex #"^~/.gemini/plugins(/|$)"))` —— 注释明确写着 `so sandboxed agents cannot inject auto-probed MCP servers`；
  - 读写执行全拒绝：`~/Library/CloudStorage/GoogleDrive.*`、`~/.gemini/tasks/*/backup`、`~/.gemini/.janus_trash`、`~/Library/Application Support/Google/Janus/git-mcp-credentials`、Chrome Shadow Profile / `SingletonSocket` 及 `~/Library` 下敏感个人数据目录。

### 2.2 `fullFileAccess` / `McpSandboxConfig` 机制解析

在 `McpServerRegistry.swift` 与 `FullComputerAccessDisclaimer.swift` 中发现完整的权限控制模型：

| 机制 | 内部标识 / 签名 | 实际授予能力 | 能否程序化静默开启 |
| --- | --- | --- | --- |
| **单 MCP 完整访问** | `McpSandboxConfig`（`allowAllFileReads`、`allowAllFileWrites`、`allowAllFileExecutes`、`ignoresFullComputerAccess`）；UI 控件 `custom_mcp_allow_full_file_access_toggle` | 在 Seatbelt Profile 中注入 `(allow file-read*)`、`(allow file-write*)`、`(allow process-exec* file-map-executable)` 及网络权限（仍保留安全黑名单） | **不能**。持久化在 `~/Library/Application Support/com.google.GeminiMacOS` 的 SwiftData 库（`PersistentCustomLocalMcpServer`），受 macOS App Data TCC 强保护；且 `mcp_config.json` 注册的条目不在 UI 中展示，无勾选入口。 |
| **全局/会话级全盘访问** | `ALLOW_ALL_FILES_AND_FOLDERS_TITLE`（「Allow access to all files and folders」）、`hasFullComputerAccess` 传入 `spinUpServerImpl(chatUUID:entry:connectedFolders:hasFullComputerAccess:...)` | 允许 Gemini 在所有对话中无需逐目录询问即可读写本机文件，且通过 `hasFullComputerAccess` 透传给 MCP 沙盒（除非 MCP 显式标记 `ignoresFullComputerAccess`） | **不能静默改库**（同样受 App Data / Preferences 保护且有免责声明确认流 `FullComputerAccessDisclaimer`），但用户在 Gemini 设置里**只需一次性手动打开开关**。 |
| **对话内工具启动审批** | `[StartMcpServerTool] Waiting for user approval (fullFileAccess=true)` | 模型调用内部 `StartMcpServerTool` 时弹出卡片请求用户批准 `fullFileAccess=true` 并持久化到「关联的应用」 | 需用户在对话内点一次「允许」，不可完全静默。 |

---

## 三、实机路径访问矩阵（Live 实测）

通过真实对话驱动运行在 Gemini.app 内的 `@gemini-local-mcp`（由 `~/.gemini/config/mcp_config.json` 注入、未关联任何业务文件夹），调用 `list_directory` 实测 5 类典型路径：

| # | 测试路径 | 展开路径 | 实测结果 | 精确返回 / 原因 |
| --- | --- | --- | --- | --- |
| 1 | `/private/tmp` | `/private/tmp` | **✅ 允许** | 正常列出顶层目录（命中系统临时目录白名单，亦为 MCP 默认 `cwd`） |
| 2 | `~/.local/share/gemini-desktop-acp` | `/Users/bytedance/.local/share/gemini-desktop-acp` | **✅ 允许** | 正常列出 7 个文件（命中 `~/.local` 包管理器缓存白名单） |
| 3 | `~/.gemini` | `/Users/bytedance/.gemini` | **❌ EPERM** | `stat /Users/bytedance/.gemini: operation not permitted`（未在白名单且受保护） |
| 4 | `~/Desktop` | `/Users/bytedance/Desktop` | **❌ EPERM** | `stat /Users/bytedance/Desktop: operation not permitted`（受 Seatbelt `(deny default)` 拦截） |
| 5 | `~/orca/workspaces/gemini-desktop-acp/gemini-acp-config-ui` | `/Users/bytedance/orca/workspaces/...` | **❌ EPERM** | `stat ...: operation not permitted`（**所有业务代码目录如 `~/Workspace`、`~/orca`、`~/Documents` 均不可访问**） |

补充：Owner 实测 `dir_path` 切目录报 `exit_code -1`、`ps` 报 `EPERM`，均与上述 `(deny default)` + `(allow process-info* (target self))` 完全吻合。

---

## 四、结论与产品建议表

| 维度 | 结论 | 建议行动 |
| --- | --- | --- |
| **沙盒是否无解？** | **非无解，但无法靠改 `mcp_config.json` 绕过。** `sandbox-exec` 是 Gemini.app 强制套在所有本地 stdio MCP 外层的内核级隔离。 | 放弃「仅靠写 `mcp_config.json` 即可获得全盘无沙盒能力」的假设。 |
| **`fullFileAccess` 是否是正解？** | **是，且有两条官方入口**：① Gemini 原生全局「允许访问所有文件和文件夹（`Allow access to all files and folders`）」；② 在「设置 → 关联的应用」手动添加 MCP 并选「沙盒设置 → 完整访问权限（Full Access）」。 | **优先单点实测入口 ①**（开启 Gemini 全局「允许访问所有文件和文件夹」后，重跑上面的 5 路径矩阵，验证 `mcp_config.json` 注入的 `@gemini-local-mcp` 是否立刻放行 `~/orca` / `~/Workspace`）。 |
| **对「免授权完全访问 MCP」卖点的影响** | **核心卖点存在实质缺口**：如果用户不开启 Gemini 的全盘访问或不在 UI 里给 MCP 开 `Full Access`，`@gemini-local-mcp` 根本读不了业务代码仓库；而如果用户已经开启了 Gemini 原生的「允许访问所有文件和文件夹」，Gemini 原生文件/终端工具本身就不再逐目录弹窗了。 | 1. **立刻修正配置 UI 失实文案**：不再宣称仅写 `mcp_config.json` 即可「完全访问/绕过关联文件夹权限机制」；<br>2. 若入口 ① 实测生效：把快速设置第 3 步升级为明确引导用户在 Gemini 设置中开启 **「允许访问所有文件和文件夹」**（一次开启，原生工具 + MCP 全部畅通）；<br>3. 若只用单 MCP 授权（入口 ②）：提供「复制 `local-mcp.json` / 一键打开设置」引导用户在「关联的应用」中手动导入并勾选「完整访问权限」。 |
| **已知硬边界（永远不可绕过）** | 即使开启 Full Access，MCP 子进程仍**永远不能写** `~/.gemini/config`、`~/.gemini/plugins`，也不能访问 GoogleDrive、Gemini 内部备份和 `~/Library` 敏感个人数据。 | 属于 Gemini.app 内核级安全红线，无需也不可尝试绕过，在文档中如实说明即可。 |
