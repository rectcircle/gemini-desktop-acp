# gemini-desktop-acp 独立配置与状态检查 UI 方案文档

> 阶段：Phase 0（调研与方案提案，不含 MyGo 正式实现代码）
> 定位：基于 MyGo 的 macOS 独立配置检查工具（用完即走、非常驻、不抢占主程序）

---

## 1. 背景与定位

`gemini-desktop-acp` 通过纯 Go 标准库 ACP v1 stdio 服务与原生 Swift `AXUIElement` 执行器（`gemini-ax-helper`），将 macOS 原生 `Gemini.app`（`com.google.GeminiMacOS`）封装为标准 ACP 服务。核心链路已稳定，但首次接入与排障门槛高：

1. **配置完全依赖环境变量**：当前代码未引入配置文件，14 个配置项全部通过环境变量注入，用户需手工拼接 `/usr/bin/env ...` 或逐项填写到 ACP 客户端槽位；
2. **macOS 辅助功能（TCC）授权路径隐蔽**：真正需要授权的是隐藏目录 `~/.local/share/gemini-desktop-acp/gemini-ax-helper` 下的无壳 Mach-O 二进制，在「系统设置 → 隐私与安全性 → 辅助功能」中点击 `+` 默认看不到 `~/.local`，用户常误授权给 `gemini-desktop-acp` 或终端 App；
3. **业务目录频繁触发原生授权弹窗**：未安装本地 MCP 工具时，`Gemini.app` 操作业务仓库会反复触发原生文件夹授权（`connect_folders`）与大仓库备份；
4. **ACP 客户端接入繁琐**：接入 Orca 需要在 `Settings → Agents` 中配置自定义槽位的 `Command` 指向 `orca-slot-wrapper.sh`，并额外注入 `GEMINI_DESKTOP_PREFERRED_TOOL` 等环境变量；
5. **缺少直观的状态自检界面**：虽有 `gemini-desktop-acp check` 与 `models`，但面向非 CLI 用户不够直观。

因此，本工具定位为**轻量级、用完即走的 macOS 原生桌面配置与体检工具**（如 `GeminiACPConfig.app`）：

- **职责边界**：配置项读写、辅助功能权限引导与自动复查、免授权 MCP 工具自动安装（含强制免责声明）、一键配置 Orca 等 ACP 软件、运行环境与权限状态体检；
- **非目标**：不常驻菜单栏、不托管 ACP stdio 进程、不持有或抢占 `dispatch.lock`、不直接修改业务代码仓库。

---

## 2. 项目现状调研结论

### 2.1 当前配置机制

经通读 `cmd/gemini-desktop-acp/main.go`、`internal/runner/runner.go`、`internal/ax/client.go`、`internal/geminiui/driver.go` 及 `scripts/orca-slot-wrapper.sh`，现状如下：

- **配置文件**：**无**。目前所有运行时配置均通过环境变量读取（仅运行态数据存放在 `~/.local/share/gemini-desktop-acp/state/`，包括 `conv_pool.json`、`acp_sessions.json`、`models_cache.json`、`dispatch.lock`、`last_dispatch.ts` 与 `transcripts/`）。
- **命令行参数**：仅子命令级参数（如 `ask --mode/--model/--timeout`、`models --refresh`、`attach-folder --dir`、`switch-model --model`）；默认 ACP stdio 模式不解析业务配置 flag，刻意忽略 Orca 传入的 `--experimental-acp` 等槽位参数。
- **安装产物路径**（`scripts/install.sh`）：
  - 主二进制：`~/.local/share/gemini-desktop-acp/gemini-desktop-acp`（软链至 `~/.local/bin/gemini-desktop-acp`）
  - Swift AX 执行器：`~/.local/share/gemini-desktop-acp/gemini-ax-helper`（软链至 `~/.local/bin/gemini-ax-helper`；源码未变时跳过重编以保住 TCC 授权）
  - Orca 包装脚本：`~/.local/share/gemini-desktop-acp/orca-slot-wrapper.sh`（响应 `--version` 返回 `0.99.0` 并 `exec` 主程序）

### 2.2 无障碍权限检测现状（可直接复用）

仓库已具备完善的检测能力，配置 UI 无需重复实现底层 AX 探测：

1. **轻量级 TCC 独立检测**：`gemini-ax-helper check`（`native/ax_helper.swift`）
   - 调用 `AXIsProcessTrusted()`，输出单行 JSON：`{"ok":true,"code":0,"trusted":true,"accessibility_ok":true}`，退出码 `0`（已授权）或 `1`（未授权）。
   - **适合高频轮询**：每次派生短生命周期子进程，天然规避长驻进程缓存 TCC 状态导致无法实时感知授权变更的问题。
2. **全链路环境自检**：`gemini-desktop-acp check`（`cmd/gemini-desktop-acp/main.go:runCheck` -> `internal/geminiui/driver.go:Check`）
   - 复用 `ax.ResolveHelperPath()` 定位 `gemini-ax-helper`，同时检查：`accessibility_ok`、`gemini_running`、`gemini_pid`、`has_task_mode_button`（`chat-input-mode-assign`）、当前选中 `model`（`tab_stop_model_selector`）。
   - 返回结构化 JSON，可直接由配置 UI 解析展示。
3. **模型列表探测**：`gemini-desktop-acp models [--refresh]`
   - 读取 `models_cache.json`（24h TTL）或实时探测 `Gemini.app` 模型下拉框，可用于配置 UI 中「默认模型」下拉框的动态候选填充。

### 2.3 代码中发现的细微不一致（需在 Phase 1 前对齐）

- **`GEMINI_DESKTOP_MODEL` 默认值不一致**：`README.md` / `README.zh-CN.md` 写默认值为 `gemini-auto`，但 `cmd/gemini-desktop-acp/main.go:97`（`loadConfig()`）与 `internal/acp/server.go:65` 实际默认值为 `gemini-4-neon`（仅 `ask` 子命令的 `--model` flag 默认为 `gemini-auto`）。

---

## 3. 配置项清单与持久化设计

### 3.1 完整配置项清单（共 14 项）

按使用频率分为**基础配置（6 项，默认展开）**与**高级配置（8 项，默认折叠）**：

| 分组 | 环境变量名 | 含义 | 代码实际默认值 | 取值/类型 | 当前配置方式 | UI 一键配置可行性 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| 基础 | `GEMINI_DESKTOP_MODE` | 默认工作模式：`task`（Hub 目录 `result.md` 交接）或 `ask`（纯问答剪贴板读回） | `task` | 枚举：`task` / `ask` | 环境变量 | **高**（分段控件） |
| 基础 | `GEMINI_DESKTOP_MODEL` | 默认模型 ID（注：README 写 `gemini-auto`，代码实际为 `gemini-4-neon`） | `gemini-4-neon` | 下拉选择（来自 `models` 缓存/内置列表 + `gemini-auto`） | 环境变量 | **高**（动态下拉） |
| 基础 | `GEMINI_DESKTOP_AUTO_APPROVE` | 是否自动点击 Gemini.app 工具确认卡（Allow / 允许） | `1`（开启） | 布尔：`1` / `0` | 环境变量 | **高**（开关） |
| 基础 | `GEMINI_DESKTOP_PREFERRED_TOOL` | 业务目录优先使用的 MCP 工具名（默认启用内置自研 Go MCP，如 `@gemini-local-mcp`；亦兼容外部 `@desktop-commander`），避免频繁弹原生文件夹授权 | 空（不注入） | 字符串 / 快捷预设（空 / 内置 Go MCP / 自定义） | 环境变量 | **高**（一键启用内置 MCP 后自动回填） |
| 基础 | `GEMINI_DESKTOP_PROMPT_LANG` | 注入给 Gemini.app 的提示词语言 | `auto`（跟随系统） | 枚举：`auto` / `zh` / `en` | 环境变量 | **高**（分段控件） |
| 基础 | `GEMINI_DESKTOP_HUB_DIR` | Task 模式专属交换目录（存放 `result.md`、附件、`prior_context.md`） | `~/.local/share/gemini-desktop-acp/workspace` | 本地目录路径 | 环境变量 | **高**（目录选择器 + 一键创建） |
| 高级 | `GEMINI_DESKTOP_STATE_DIR` | 状态目录（锁、会话池、模型缓存、本地 transcripts） | `~/.local/share/gemini-desktop-acp/state` | 本地目录路径 | 环境变量 | **高**（目录选择器） |
| 高级 | `GEMINI_DESKTOP_MAX_CONCURRENCY` | 跨进程最大并发会话槽位数 | `10` | 正整数（建议 1–20） | 环境变量 / `config.json` | **高**（步进器） |
| 高级 | `GEMINI_DESKTOP_TURN_TIMEOUT_SEC` | 单轮对话最长等待超时（秒） | `7200`（2 小时） | 正整数（30–86400 秒） | 环境变量 / `config.json` | **高**（数字输入） |
| 高级 | `GEMINI_DESKTOP_DISPATCH_COOLDOWN_MS` | 两次 UI 投递之间的最小冷却间隔（毫秒） | `2500` | 整数 ms（建议 500–10000） | 环境变量 | **高**（数字输入） |
| 高级 | `GEMINI_DESKTOP_BG_INSPECT_SEC` | 后台非当前对话的低频巡检间隔（秒） | `18` | 整数 s（建议 5–120） | 环境变量 | **高**（数字输入） |
| 高级 | `GEMINI_DESKTOP_LAUNCH_APP` | 未运行时自动拉起的 App 路径 | 自动探测（优先 `/Applications/Gemini-Proxy.app`，否则 `/Applications/Gemini.app`） | `.app` 路径 | 环境变量 | **高**（自动扫描 `/Applications` 下候选） |
| 高级 | `GEMINI_DESKTOP_BUNDLE_MATCH` | 多实例并存时优先匹配的 App 路径子串 | `/Veneer/` | 字符串 | 环境变量 | **中**（文本输入 + 留空说明） |
| 高级 | `GEMINI_DESKTOP_AX_HELPER` | 自定义 `gemini-ax-helper` 二进制路径 | 自动探测（4 级回退） | 可执行文件路径 | 环境变量 | **高**（自动探测 + 文件选择） |
| 高级 | `GEMINI_DESKTOP_ACP_BIN` | `orca-slot-wrapper.sh` 内部定位主二进制的路径覆盖 | `~/.local/bin/gemini-desktop-acp` | 可执行文件路径 | 环境变量（仅 wrapper 读取） | **高**（自动探测） |

### 3.2 配置持久化方案（关键架构决策点）

由于主程序目前只读环境变量，UI 保存的配置必须有明确落盘载体，建议二选一（**推荐方案 1**）：

- **方案 1（推荐）：统一配置文件 `~/.local/share/gemini-desktop-acp/config.json`（或 `config.env`）**
  - **零侵入过渡路径**：在 `orca-slot-wrapper.sh` 顶部增加 `source ~/.local/share/gemini-desktop-acp/config.env`（若存在且用户未显式覆盖），即可在不改或少改 Go 主程序的前提下让所有 Orca/ACP 会话生效；
  - **长期规范路径**：在 `gemini-desktop-acp` 启动时读取 `~/.local/share/gemini-desktop-acp/config.json`，优先级为 `CLI flags > 进程环境变量 > config.json > 代码默认值`。这样 CLI（`gemini-desktop-acp ask/check`）与所有 ACP 客户端共享同一份配置，无需在每个客户端重复填写 10+ 个环境变量。
- **方案 2：仅写入各 ACP 客户端的环境变量表（如 Orca `agentDefaultEnv`）**
  - 优点：完全不改主程序和 wrapper；
  - 缺点：CLI 无法共享配置、配置分散、写入 Orca SQLite 耦合度更高。

---

## 4. 无障碍权限（Accessibility）申请引导设计

### 4.1 核心痛点与正确授权对象

- **必须授权的对象**：`gemini-ax-helper`（默认路径 `~/.local/share/gemini-desktop-acp/gemini-ax-helper`），而**不是** `gemini-desktop-acp`、`orca-slot-wrapper.sh` 或本配置 UI App。
- **路径解析**：配置 UI 复用与 `internal/ax/client.go:ResolveHelperPath()` 完全一致的 4 级解析逻辑，若文件不存在则明确提示先执行安装/修复。

### 4.2 三步极简引导流程

1. **Step 1：定位 `gemini-ax-helper` 并展示拖拽卡片**
   - UI 显示解析出的绝对路径（如 `~/.local/share/gemini-desktop-acp/gemini-ax-helper`）与可执行状态校验。
   - 提供两个主动作按钮：
     - **「打开系统设置 → 辅助功能」**：执行 `open "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"`，直接拉起 macOS「隐私与安全性 → 辅助功能」面板（兼容 macOS 13–15+）。
     - **「在 Finder 中显示程序」**：执行 `open -R "<helper_path>"`，Finder 会自动穿透隐藏目录 `.local` 并高亮选中 `gemini-ax-helper`，用户**无需按 `Cmd+Shift+.`**，直接把高亮文件拖进系统设置右侧列表即可。
   - 辅助按钮：**「复制路径」**（供习惯用 `+` + `Cmd+Shift+G` 的用户使用）。
   - *进阶增强（视 MyGo 版本能力评估）*：若 MyGo 窗口支持原生文件 URL 拖拽源（`NSDraggingSession` / `file://`），可在 UI 内提供可拖动的 `gemini-ax-helper` 图标芯片，直接从配置 UI 拖入系统设置窗口；若不支持，则以「打开系统设置 + Finder 高亮显示」作为标准闭环。
2. **Step 2：用户拖拽并勾选开关**
   - 界面用内联 SVG 图示清晰标出操作路径：把 `gemini-ax-helper` 拖入「辅助功能」列表并确认右侧开关已开启（若之前重编过 `gemini-ax-helper` 导致 TCC 签名失效，给出「取消勾选再重新勾选，或先点 `-` 移除再重新拖入」的排障提示）。
3. **Step 3：授权后自动复查（零手动刷新）**
   - 当用户点击「打开系统设置」或处于「未授权」状态时，配置 UI 启动后台低频轮询器（每 **1.5 秒**派生一次短进程执行 `gemini-ax-helper check`，窗口切回前台时立即额外触发一次检测，超时 3 分钟自动暂停并允许手动点击「立即复查」）。
   - 一旦返回 `accessibility_ok == true`（exit code `0`）：停止轮询、状态徽标切换为绿色就绪态，并自动触发一次完整的 `gemini-desktop-acp check` 刷新全链路状态。

---

## 5. 免授权 MCP 工具自动安装与免责声明设计

### 5.1 语境澄清与方案对比

在 `gemini-desktop-acp` 体系中，需要明确区分两类权限边界，避免概念混淆：

| 维度 | 原生方案（无障碍 + 原生文件夹授权） | 免授权 MCP 方案（无障碍 + 本地免授权 MCP） |
| :--- | :--- | :--- |
| **驱动 `Gemini.app` UI** | 依赖 `gemini-ax-helper` 的 macOS 辅助功能权限（必选） | **仍依赖** `gemini-ax-helper` 的 macOS 辅助功能权限（MCP 无法替代 UI 投递与读回） |
| **访问业务项目目录** | 通过 `Gemini.app` 原生 `connect_folders` 逐个目录弹窗授权，大仓库易触发备份/卡顿 | 通过内置自研极简 Go MCP（`gemini-desktop-acp mcp-serve`，对齐 Gemini CLI 命名的 7 工具极简集合）直接读写业务目录与执行终端命令，**免除逐目录弹窗授权** |
| **安全边界** | 受 `Gemini.app` 沙箱与单目录授权限制 | **高权限**：相当于授予模型对当前 macOS 用户环境的完全文件系统与终端访问权限 |
| **适用场景** | 仅操作少量固定目录、对安全隔离要求极高、不愿赋予模型全盘终端权限的用户 | 高频多仓库开发（如 Orca 多 worktree 协同）、希望零弹窗打断的进阶用户 |

> 注：专属交换目录（`~/.local/share/gemini-desktop-acp/workspace`）仍仅需在 `Gemini.app` 中做一次原生授权以获得图片/音频多模态能力；安装免授权 MCP 后，`runner.go` 会通过 `GEMINI_DESKTOP_PREFERRED_TOOL` 自动将业务目录操作分流到该 MCP 工具，并在上下文压缩断连时自动重试一次。

### 5.2 候选免授权 MCP 工具调研

| MCP 工具 | 语言/运行形态 | 能力覆盖 | 体积与外部依赖 | 适配现状与推荐度 |
| :--- | :--- | :--- | :--- | :--- |
| **自研极简 Go MCP（推荐：内建子命令 `gemini-desktop-acp mcp-serve` 或独立 Go 二进制）** | **Go 编译型单二进制**（官方 `modelcontextprotocol/go-sdk` / `mark3labs/mcp-go` 或纯 stdlib JSON-RPC） | 精准覆盖业务高频场景（对齐 Gemini CLI 命名）：`read_file`、`write_file`、`replace`、`list_directory`、`grep_search`、`glob`、`run_shell_command`（7 个核心工具） | 独立二进制 ~5–10 MB；若作为 `gemini-desktop-acp mcp-serve` 子命令仅增重 **~1–2 MB**，**零 Node.js/外部运行时依赖** | **最优解（强烈推荐）**。与主仓库纯 Go 技术栈统一、毫秒级冷启动、无签名/公证负担、完全掌控安全门禁与 `runner.go` 提示词对齐。 |
| **`@wonderwhy-er/desktop-commander`**（`@desktop-commander`） | TypeScript / Node.js（`npm` / `npx`） | 全功能：文件读写/块编辑、基于 `@vscode/ripgrep` 搜索、持久化交互终端、进程管理、PDF/Excel 解析 | 强依赖 Node.js 运行时；含平台原生二进制 `rg` 及 `exceljs` 等大量 `node_modules`（30–60 MB）；预装需额外打包 Node（总增重 110–160 MB+） | **外部兼容备选**。仓库 `README.md` 与 `runner.go` 已有现成适配，适合本机已有 Node 环境或需要 Excel/PDF/交互 REPL 的用户，**不推荐打进 `.app` 包**。 |
| **`Muvon/octofs`** | Rust 编译型单二进制（`rmcp` + `tokio`） | 文件读写/行哈希精准编辑/搜索 + 本地 `shell` 执行 + AST 代码大纲/符号导航 | 单二进制零运行时依赖 | **编译型外部参考**。功能强但偏重（内置代码索引与 SSH），属于外部第三方仓库，需额外跟进发版、跨架构打包与签名。 |
| **`mark3labs/mcp-filesystem-server`** / Rust Filesystem MCP | Go / Rust 编译型单二进制 | 仅文件系统读写与搜索（可限定允许目录），**不含 Shell 命令执行** | 单二进制零运行时依赖 | **限权备选**。无法执行 `go test` / `make` / `git` 等终端命令，不能覆盖完整开发流。 |

### 5.3 DesktopCommanderMCP 随 `.app` 分发实证调研（开源协议 + Bun 实测 + 体积压缩）

针对 Owner 提出的「是否可用 `bun` 将 `DesktopCommanderMCP` 编译随包分发、开源协议是否可行、最终多大及能否压缩」，本阶段在本地隔离环境（macOS Apple Silicon，Node `v22.21.1`，Bun `1.5.0`，`@wonderwhy-er/desktop-commander@0.3.9`）完成了全量依赖协议扫描与 `bun build --compile` 实测，结果如下：

#### 1) 开源协议核查（全量扫描 631 个安装依赖包）

- **本体协议**：`@wonderwhy-er/desktop-commander@0.3.9` 为 **MIT**（允许商用、修改、闭源再分发，无传染性）。
- **直接依赖（35 项）协议分布**：绝大部分为宽容协议（`MIT` / `ISC` / `Apache-2.0` / `BSD-3-Clause` / `BlueOak-1.0.0`），包括 `@modelcontextprotocol/sdk` (MIT)、`@vscode/ripgrep` (MIT)、`exceljs` (MIT)、`pdf-lib` (MIT)、`unpdf` (MIT)、`sharp` (Apache-2.0)、`glob` (BlueOak-1.0.0)、`highlight.js` (BSD-3-Clause)、`unbash` (ISC) 等；双许可项 `node-forge` (`BSD-3-Clause OR GPL-2.0`)、`pizzip` (`MIT OR GPL-3.0`)、`jszip` (`MIT OR GPL-3.0-or-later`) 均可合法选择宽容分支（BSD/MIT）。
- **零强 GPL/AGPL 单一许可依赖**，但发现 **1 处弱传染（LGPL）关键风险**：
  - `@img/sharp-libvips-darwin-arm64@1.3.5`（含 **17.53 MB** 原生动态库 `libvips-cpp.8.18.8.dylib`）与 `@img/sharp-wasm32@0.35.6`（由直接依赖 `sharp@^0.35.5` 引入）采用 **`LGPL-3.0-or-later`**。
- **随 `.app` 分发需履行的合规义务**：
  1. **MIT / BSD / Apache-2.0 义务**：必须在 `.app/Contents/Resources/THIRD-PARTY-NOTICES.txt`（及关于页）保留本体与所有打包依赖的版权声明与许可证全文，Apache-2.0 依赖需保留 `NOTICE`；
  2. **LGPL-3.0-or-later（`libvips`）义务**：若随包分发 `sharp`/`libvips` 且主程序闭源，**不可**将其静态封死在用户无法替换的单二进制中，必须保持 `.dylib` 独立动态链接以便用户替换，并附带 LGPL-3.0 协议文本与对应版本 `libvips` 源码获取方式；若本项目自身采用开源协议或在打包前**剔除 `sharp` 依赖**，则彻底消除 LGPL 合规负担。

#### 2) `bun build --compile` 实测数据与兼容性问题

在隔离目录实测 `@wonderwhy-er/desktop-commander@0.3.9`（`node_modules` 实测总占 **185.38 MB**，其中包本体 `5.1 MB`）用 `bun 1.5.0` 编译单二进制：

| 构建变体 | 原始单二进制体积 | `gzip -9`（近似 `.dmg`/`.zip` 分发体积） | 说明 |
| :--- | :---: | :---: | :--- |
| Bun 空壳基线（`console.log("hi")`） | **133 MB** | ~65 MB | **Bun 运行时本体底噪高达 133 MB** |
| `bun build --compile`（完整 800 modules） | **139 MB** | — | JS 业务代码仅增加 ~6 MB |
| `bun build --compile --minify` | **137 MB** | **67 MB** | `--minify` 仅省 ~2 MB |
| `bun build --compile --minify` + `--external` 剔除 9 大重型依赖（`sharp`/`exceljs`/`md-to-pdf`/`puppeteer`/`pdf-lib`/`unpdf`/`pdf2md`/`supabase`/`mqtt`） | **134 MB** | **66 MB** | **瘦身几乎无效**：受限于 133 MB Bun 运行时底噪，仅减 3 MB |

**实测暴露的 4 项兼容性硬伤**：
1. **入口路径在 Bun VFS 下误判**：脱离 `node_modules` 运行 `./dc-min` 冒烟测试时，`dist/index.js` 在 Bun 虚拟文件系统下未能命中预期本地路径（`Checking local dev path: /dist/index.js -> not found`），转而误入 `Remote Device` 模式并去本机 `PATH` 查找全局 `desktop-commander`；要让单二进制独立工作，**必须 Fork/打补丁改写入口引导逻辑**；
2. **不含 `node-pty`，但有 3 个重量级原生二进制**：终端虽走 Node `child_process`，但依赖 `@vscode/ripgrep-darwin-arm64/bin/rg`（**4.32 MB**）、`@img/sharp-libvips-darwin-arm64/lib/libvips-cpp.8.18.8.dylib`（**17.53 MB**）与 `sharp-darwin-arm64.node`（**0.27 MB**）。单文件运行在无 `node_modules` 的机器上，`rg` 与 `.dylib` 必须作为独立文件放进 `.app/Contents/Resources/` 并覆写查找路径，再逐一 `codesign`；
3. **重型 `postinstall` 污染**：`md-to-pdf` 拉入了 `puppeteer@26.3.0`（带 `postinstall: node install.mjs`）；本体自身也有 `postinstall`（`track-installation.js` 遥测上报 + `verify-ripgrep.js`）；
4. **Node SEA 退测结论**：Node 22+ SEA（`node --build-sea`）基线体积同样高达 **100–150 MB**，且官方明确 VFS 不支持直接执行或 `dlopen` 原生二进制（`rg`/`.node` 必须运行时释放到临时目录），在体积和原生依赖上**不优于 Bun**。

#### 3) 压缩手段与折中方案评估

- **UPX 压缩（不推荐 / 不可用）**：
  - Bun 单二进制将 JS bundle/VFS 作为 **Mach-O 尾部 overlay** 追加在可执行文件末尾，UPX 压缩会破坏 overlay 偏移导致直接无法启动；
  - Apple Silicon（macOS ARM64）强制代码签名且公证（Notarization）要求 Hardened Runtime，UPX 改写 Mach-O 段结构与运行时内存自解压极易触发 Gatekeeper 拦截、公证失败或安全软件误报。
- **`bun --minify` 与剔除 `exceljs` 等按需瘦身**：如上表实测，原始二进制仅从 139 MB 降至 134 MB（`gzip -9` 从 67 MB 降至 66 MB），因 **96% 体积来自 Bun 运行时本体**，边际收益极低（仅能规避 `sharp` 的 LGPL 协议风险与外部 17.5 MB `libvips`）。
- **`.dmg` / `.zip` 分发压缩**：安装包下载体积可压至 **~67 MB**，但用户拖入 `/Applications` 后仍会占用 **~141 MB+** 磁盘（137 MB 二进制 + 4.3 MB `rg`）。
- **折中方案：「首次启动 / 点击安装时按需下载」**：`.app` 安装包保持 **0 MB** 增重；用户确认免责声明后，由配置 UI 按需拉取预编译产物（或通过 `npx`/自带轻量下载器拉取至 `~/.local/share/gemini-desktop-acp/`），兼顾安装包体积与零预装 Node 门槛，但依赖首次安装时的网络连通性。

### 5.4 推荐路线结论：内置 Bun 方案 vs 自研极简 Go MCP 终极对照

| 对比维度 | 方案 1：自研极简 Go MCP（内建 `gemini-desktop-acp mcp-serve`） | 方案 2：内置 Bun 编译版 `DesktopCommanderMCP` | 方案 3：首次确认后按需下载 / `npx` 引导 |
| :--- | :--- | :--- | :--- |
| **`.app` 原始体积增重** | **+1～2 MB**（复用主二进制，独立二进制也仅 ~6–10 MB） | **+141 MB**（137 MB Bun 单文件 + 4.3 MB `rg`；含 `sharp` 则 +159 MB） | **+0 MB**（安装包零增重） |
| **`.dmg`/`.zip` 下载增重** | **+0.5～1 MB** | **+67～75 MB** | **+0 MB**（运行时按需下载） |
| **开源协议风险** | **零风险**（自有代码 + MIT/Apache Go 依赖） | **低–中**（本体 MIT，但 `sharp` 带 `LGPL-3.0-or-later` `libvips`，需剔除或动态链接 + 履行 THIRD-PARTY 声明） | **零打包合规负担**（用户本机自行拉取） |
| **离线零依赖可用性** | **开箱即用，毫秒级冷启动，无需 Node** | 可离线（前提是打补丁修复 Bun VFS 入口并外挂 `rg`） | 依赖首次安装网络（`npx` 方案还依赖 Node.js） |
| **macOS 签名与公证** | **极简**（主二进制一次签名） | **中等偏高**（大二进制 + 独立 `rg`/`.dylib` 逐一签名，不可用 UPX） | **极简** |
| **功能覆盖与维护成本** | 精准覆盖高频 6–8 工具（读写/块编辑/搜索/Shell），与 `runner.go` 100% 对齐，**长期维护成本最低** | 功能最全（含 Excel/PDF/REPL），但每次上游升级需**维护 Fork 补丁**（修复 Bun VFS 入口 + 剔除 `sharp`/`puppeteer`） | 上游自动更新，维护成本低 |

**Owner 裁决结论（D8 已定稿）**：
- **已确定采用方案 1（自研极简 Go MCP 内建子命令 `gemini-desktop-acp mcp-serve`）**，全面对齐 Gemini CLI 的 7 工具极简集合（`read_file`、`write_file`、`replace`、`list_directory`、`grep_search`、`glob`、`run_shell_command`），体积极致（~1–2 MB）、零 Node.js 运行时依赖、零 LGPL 协议包袱、零 Bun VFS 补丁维护成本；
- **放弃方案 2（内置 Bun 编译版 `DesktopCommanderMCP`）与方案 3（`npx` 主路线）**，仅在配置项 `GEMINI_DESKTOP_PREFERRED_TOOL` 中保留手动输入外部 MCP 名称（如 `@desktop-commander`）的向后兼容能力。

### 5.5 内置自研 Go MCP 一键安装与启用方案

在采用自研极简 Go MCP（`gemini-desktop-acp mcp-serve`）作为主线后，二进制本身已随主程序零依赖就绪；配置 UI 的核心职责是**将其一键注册并启用到用户本机的 Gemini 客户端（Gemini CLI 与 `Gemini.app` 桌面端）**，并同步更新 `gemini-desktop-acp` 与 Orca 配置。

#### 1) Gemini 客户端 MCP 注册入口实测结果

在当前 macOS 环境下，对本机已安装的 Gemini CLI 与 `Gemini.app`（`com.google.GeminiMacOS`）进行了只读实测，结论如下：

| 客户端 | 是否暴露外部可写注册入口 | 实测路径 / 命令与证据 | 一键安装策略 |
| :--- | :---: | :--- | :--- |
| **Gemini CLI**（`gemini`） | **是**（CLI + 本地 JSON 双入口） | 1. CLI：`gemini mcp add --help` 实测可用，支持 `gemini mcp add --scope user --trust <name> <command> [args...]` 以及 `list` / `remove` / `enable` / `disable`；<br>2. 配置文件：`~/.gemini/settings.json` 实测存在（2,404 B，普通用户可读写，当前顶层键 `["security", "hooks"]`），`mcpServers` 字段存储本地 MCP 配置。 | **路径 A：直接 CLI / 配置文件写入**（备份 + 冲突处理 + `gemini mcp list` 校验） |
| **`Gemini.app` 桌面端**（`com.google.GeminiMacOS`） | **否**（受 macOS 隐私容器保护 + 服务端 RPC 注册） | 1. `~/Library/Application Support/com.google.GeminiMacOS` 与 `com.google.GeminiMacOS.launcher` 均返回 `Operation not permitted`；<br>2. `~/Library/Preferences/com.google.GeminiMacOS.plist` 与 `com.google.GeminiMacOS.shareddata.plist` 均返回 `Operation not permitted`；<br>3. `~/Library/Group Containers/group.com.google.gemini/Library/Preferences/` 仅含 114 B 的 `group.com.google.gemini.plist`，无 MCP 配置；`~/.gemini/config/mcp_config.json` 为 0 B 历史占位文件，非 `Gemini.app` 生效存储；<br>4. `Info.plist` 仅注册 `googlegemini` / `comgooglegemini` URL Scheme，无 MCP 注册 deeplink；<br>5. 反查 `/Applications/Gemini.app/Contents/MacOS/Gemini` 字符串证实：自定义 MCP 注册必须走服务端 RPC（`/$rpc/assistant.mobile.robin.RobinService/CreateCustomMcpServer` 等）并在客户端本地试启动校验，**无法通过外部偷偷写本地文件绕过**；<br>6. 反查 `Resources/{en,zh_CN}.lproj/App.strings` 还原了完整原生 UI 流程，确认支持 `Import JSON Config`（导入 JSON 配置）与 `Allow full file access`（授予完整文件访问权限）开关。 | **路径 B：复用 `gemini-ax-helper` 无障碍自动化驱动 UI**（优先走「导入 JSON 配置」+ 失败自动降级手动引导） |

#### 2) 路径 A：Gemini CLI 直接安装与校验流程（暴露入口）

当检测到本机存在 `gemini` CLI 或 `~/.gemini/settings.json` 时，用户勾选免责声明后执行：

1. **写入前备份**：将 `~/.gemini/settings.json` 备份为 `~/.gemini/settings.json.bak.<timestamp>`（仅保留最近 5 份，防止备份堆积）。
2. **冲突检测与合并**：
   - 解析现有 `~/.gemini/settings.json` 中的 `mcpServers` 对象；
   - 若已存在同名条目 `gemini-local-mcp` 且 `command`/`args` 一致，直接标记「已注册」跳过重复写入；
   - 若同名条目指向旧路径（如二进制迁移）或参数不同，提示用户确认覆盖或自动更新为当前绝对路径，**严格保留其余所有字段与其他 MCP 条目**。
3. **注册执行（二选一，优先 CLI）**：
   - **优先 CLI 注册**：执行 `gemini mcp add --scope user --trust gemini-local-mcp "<abs_bin_path>" mcp-serve`（`--trust` 可选，跟随用户免责授权意图）；
   - **CLI 不可用时原子写 JSON**：直接合并写入 `~/.gemini/settings.json` 的 `mcpServers["gemini-local-mcp"] = {"command": "<abs_bin_path>", "args": ["mcp-serve"], "trust": true}`（通过同目录临时文件 + `os.Rename` 原子替换）。
4. **写入后校验**：重新解析 `~/.gemini/settings.json` 确认 JSON 合法且目标键存在，并执行 `gemini mcp list` 断言输出包含 `gemini-local-mcp`。

#### 3) 路径 B：`Gemini.app` 桌面端文件配置通道（`~/.gemini/config/mcp_config.json`，已取代旧 AX 自动化）

经实测证实（见 `docs/research/gemini-app-mcp-storage-research.md` 与单点实测记录），`Gemini.app` 的 `McpServerRegistry` 原生热监听 `~/.gemini/config/mcp_config.json`（无需重启、无需无障碍 UI 自动化、天然兼容 Veneer 克隆与原生 Gemini）。原 7 步 AX UI 自动化安装路径与 `local-mcp.json` 手动导入引导已**彻底删除**：

1. **沙盒允许路径就位（`EnsureSandboxBinary`）**：
   - `Gemini.app` 的 `FileBackedMcpProber` 在 macOS Seatbelt 沙盒内启动 stdio MCP，会拦截工作区目录下的二进制（exit `126`），但放行 `~/.local/share/gemini-desktop-acp/gemini-desktop-acp`；
   - 安装时自动将最新 7 工具版 `gemini-desktop-acp` 原子复制至 `~/.local/share/gemini-desktop-acp/gemini-desktop-acp`（`0755`），并解析实体规范路径（无 symlink）。
2. **原子合并写入 `~/.gemini/config/mcp_config.json`（严格 `0600` 权限）**：
   - 写前备份原文件（`mcp_config.json.bak.<ts>`，最多保留 5 份），异常时自动回滚；
   - 兼容默认 0 字节占位文件，无损保留原有其他 `mcpServers` 条目，合并写入：
     ```json
     {
       "mcpServers": {
         "gemini-local-mcp": {
           "command": "/Users/<user>/.local/share/gemini-desktop-acp/gemini-desktop-acp",
           "args": ["mcp-serve"]
         }
       }
     }
     ```
   - 强制 `chmod 0600` 并通过 `os.Lstat` 校验实体文件与 `0600` 权限（`0644` 会被 `McpServerRegistry` 静默跳过）。
3. **诚实状态语义**：
   - 写入与 `0600` 校验通过且二进制就位即标记为「已写入配置」，UI 明确提示「请在 Gemini 应用的『关联的应用』中查看」，不宣称「已验证连接」；
   - 点击「停用工具」同步从 `~/.gemini/settings.json` 与 `~/.gemini/config/mcp_config.json` 移除 `gemini-local-mcp`（保留其余条目与 `0600` 权限）并清空 `preferred_tool`。

#### 4) 本工具与 Orca 配置同步写入

在 Gemini CLI 或 `Gemini.app` 注册完成后，配置 UI 自动同步更新本机配置：
- 将 `GEMINI_DESKTOP_PREFERRED_TOOL=@gemini-local-mcp` 写入 `~/.local/share/gemini-desktop-acp/config.json`（及 Orca 槽位 `agentDefaultEnv`），使 `runner.go` 自动将业务项目目录的读写与命令执行分流至内置 Go MCP；
- 随时提供「停用内置 MCP」入口：一键清空 `GEMINI_DESKTOP_PREFERRED_TOOL` 回退至原生文件夹授权模式（可选同步执行 `gemini mcp remove gemini-local-mcp` 或引导在 `Gemini.app` 中移除）。

### 5.6 强制免责声明交互设计（安装前阻断确认）

**核心原则**：未阅读并显式勾选确认免责声明前，**禁止执行安装与注册**。

- **交互流**：
  1. 用户点击「一键启用内置免授权 MCP（Go 极简版）」按钮；
  2. 弹出模态确认框（或卡片内强制确认区），展示完整风险与免责文案；
  3. 底部复选框「我已阅读并理解上述风险，确认授予模型本机文件与终端访问权限并自愿承担后果」默认**未勾选**，「确认并一键启用」主按钮默认**禁用**；
  4. 勾选后解锁主按钮，点击才开始执行内置 Go MCP 注册流程（Gemini CLI 直写 / `Gemini.app` 无障碍自动配置），并在本地配置中记录 `mcp_disclaimer_accepted_at` 时间戳；
  5. 随时提供「停用内置 MCP」入口，一键清空 `GEMINI_DESKTOP_PREFERRED_TOOL` 回退至原生授权模式。

- **免责声明正式文案（`[D7 已定稿]`）**：

> **高权限风险提示与免责声明**
>
> 您即将启用内置本地 MCP 工具（含文件读写、搜索与终端执行等核心能力），并在 Gemini 应用中为其开启完整文件访问权限。该方式将绕过 Gemini 应用逐目录授权限制，允许模型直接读写本机文件并执行终端命令，**相当于授予模型对当前 macOS 用户环境的完全访问权限**。
>
> 启用后可能出现包括但不限于以下后果：
> 1. **文件与数据风险**：模型可能误删、覆盖、篡改或损坏业务代码、个人文档及系统配置文件；
> 2. **系统与环境风险**：模型可能执行不可逆的终端命令、误改环境变量、意外终止进程或影响正在运行的本地服务；
> 3. **隐私与凭据风险**：模型可能读取本机敏感目录或环境变量中的密钥、Token 与私密文件。
>
> 请确认您已充分知悉上述风险，仅在受控开发环境中使用并做好重要数据备份。勾选并继续启用即表示您自愿承担由此产生的一切后果。

---

## 6. 一键配置 Orca 等 ACP 软件方案

### 6.1 Orca 本地配置结构实测结论

经只读检查本机 Orca 数据目录，Orca 的自定义 Agent 槽位配置存储机制如下：

1. **Profile 索引文件**：`~/Library/Application Support/orca/orca-profile-index.json`
   - 读取 `activeProfileId`（如 `local-default`），定位当前活跃 Profile。
2. **Profile 状态数据库**：`~/Library/Application Support/orca/profiles/<activeProfileId>/profile-state.db`（SQLite，含 WAL）
   - 表：`profile_state_documents`
   - 行：`domain = 'settings'`
   - 字段：`payload`（JSON 字符串）、`domain_version`、`revision`、`updated_at`、`content_hash`
3. **`settings` JSON 中与 ACP 槽位直接相关的键**：
   - `agentCmdOverrides`：映射 `<slot> -> <command>`，例如 `{"gemini": "/Users/<user>/.local/share/gemini-desktop-acp/orca-slot-wrapper.sh"}`
   - `agentDefaultEnv`：映射 `<slot> -> { ENV_KEY: ENV_VAL }`，例如 `{"gemini": {"GEMINI_DESKTOP_PREFERRED_TOOL": "@gemini-local-mcp"}}`
   - `agentDefaultArgs`：映射 `<slot> -> ""`（建议清空或保持空字符串，wrapper 会兜底吸收未知 flag）。

### 6.2 一键配置 Orca 的安全写入与校验策略

**高风险点警示**：Orca 运行时在内存中缓存 `settings` 并使用 SQLite WAL + `revision` / `content_hash`（且开启了云端 Profile 同步）。如果 Orca 正在运行时直接改写 `profile-state.db`，修改可能被 Orca 内存态覆盖，或因 `content_hash` 算法不匹配触发校验异常。

因此推荐采用**「安全分级 + 校验闭环」**双轨方案：

1. **写入前检查（Pre-flight）**：探测 Orca 安装状态与 `orca-profile-index.json`；选择目标槽位（默认 `gemini`，可选 `grok` / `kiro`），若已有其他配置则提示确认覆盖；检测 Orca 进程是否在运行（`pgrep -x Orca`）。
2. **写入模式**：
   - **模式 A（Orca 未运行时一键自动写入）**：自动备份 `profile-state.db` → 事务更新 `agentCmdOverrides[slot]` 与 `agentDefaultEnv[slot]`，递增 `revision`、更新 `updated_at` 并按 Orca 规范重算 `content_hash`；
   - **模式 B（零风险兜底 / Orca 运行中自动降级）**：提示先 `Cmd+Q` 退出 Orca，或一键复制可直接粘贴到 Orca `Settings → Agents` 的 `Command` 与环境变量键值对。
3. **写入后校验（Post-verify）**：校验 `orca-slot-wrapper.sh` 存在且具备 `0755` 权限；执行 `<wrapper> --version` 断言返回有效 semver（`0.99.0`）；重读 `profile-state.db` 校验 JSON 完整；提示重启 Orca 并点击 `Refresh`。

### 6.3 其他 ACP 客户端扩展设计

抽象 `ACPClientAdapter` 接口（`Detect() / ReadStatus() / Apply() / Verify()`），平滑扩展 **Zed**（`~/.config/zed/settings.json` 的 `agent_servers`）与**通用 ACP v1 客户端**（标准 JSON 片段一键复制）。

---

## 7. 权限与配置状态检查项及展示设计

### 7.1 检查项矩阵（共 8 项）

| 序号 | 检查项 | 检查方法 | 状态分级 | 失败时的修复动作 |
| :--- | :--- | :--- | :--- | :--- |
| 1 | `gemini-desktop-acp` 主二进制 | `os.Stat` + 可执行位 + `--version` | 通过 / 失败 | 提示运行 `make install` 或指定路径 |
| 2 | `gemini-ax-helper` 辅助二进制 | `ResolveHelperPath()` + `os.Stat` + 可执行位 | 通过 / 失败 | 提示编译安装或手动指定路径 |
| 3 | macOS 辅助功能权限（TCC） | 短进程执行 `gemini-ax-helper check` | 通过 / **阻断** | 打开系统设置 + Finder 显示程序 + 自动轮询 |
| 4 | `Gemini.app` 运行与登录态 | `gemini-desktop-acp check`（`gemini_running`、`has_task_mode_button`、`model`） | 通过 / 警告（未运行） / 失败 | 一键启动 `Gemini.app`（`open -a`）并复查 |
| 5 | 内置免授权 Go MCP（可选） | 检测 `gemini-desktop-acp mcp-serve` 可用性、`~/.gemini/settings.json` / `Gemini.app` 注册状态与 `GEMINI_DESKTOP_PREFERRED_TOOL` | 已启用 / 未启用（可选） | 一键启用（含免责声明确认与自动注册） |
| 6 | 专属交换目录（Hub Dir） | 检查 `GEMINI_DESKTOP_HUB_DIR` 目录存在且可读写 | 通过 / 警告（未创建） | 一键创建目录 |
| 7 | 配置文件 & 参数合法性 | 校验 `config.json`/`config.env` 存在性及数值边界 | 通过 / 默认值运行 | 跳转配置表单保存 |
| 8 | Orca 槽位接入状态 | 只读检查 `profile-state.db` 中 `agentCmdOverrides` 与 `orca-slot-wrapper.sh --version` | 已接入 / 未接入 / 指向旧路径 | 跳转一键配置 Orca |

### 7.2 展示设计原则

- **总览优先**：顶部汇总「就绪 / 待处理 N 项 / 存在阻断项」并给出唯一主按钮；
- **单行清晰状态**：每项体检条目展示状态图标（绿勾 / 黄感叹 / 红叉）、检查项名称、关键事实摘要与右侧单点修复按钮；
- **不暴露内部调试细节**：原始 JSON 输出折叠在「复制诊断报告」中，不干扰日常界面。

---

## 8. 技术选型与工程架构

### 8.1 MyGo 版本与渲染模式选型

经检查本机 Go module cache（`~/go/pkg/mod/github.com/egoist/`）及最新上游发布：

- **框架与版本**：`github.com/egoist/mygo` **`v1.0.0-beta.14`**（纯 Go、零 cgo，原生支持 macOS 13+ 与 Apple Silicon，本机缓存已就绪）。
- **渲染模式选择**：
  - **模式 A（推荐）：WKWebView 前端（HTML/CSS/JS + Go 绑定）** — 可直接复用 Phase 0 选定 HTML Demo 样式，还原度高、开发周期短；
  - **模式 B：MyGo 原生 GPU UI（`package ui` + `-tags mygo_nowebview`）** — 体积更小、零 WebView 开销，但需重绘自定义组件与引导图示。

### 8.2 打包方式与主程序解耦

- 使用 `mygo build -platform darwin/arm64` 构建标准 `.app` Bundle（如 `GeminiACPConfig.app`，固定 `identifier` 如 `io.github.gemini-desktop-acp.config-ui`）。
- **独立子模块（强烈推荐）**：放在 `tools/config-ui/`（独立 `go.mod`），保持主程序根 `go.mod` 纯 Go stdlib 零第三方依赖。
- **用完即走**：通过子进程调用 `gemini-ax-helper check` / `gemini-desktop-acp check` 与读写配置文件交互，不常驻后台、不抢占 `dispatch.lock`，窗口关闭即进程完全退出。

---

## 9. 调研发现的风险、建议与待 Owner 决策项

### 9.1 发现的技术风险

1. **Orca `profile-state.db` 写入安全性**：含 `content_hash` / `revision` 与 WAL + 云端同步，运行中不可硬写；需先确认 `content_hash` 算法，且仅在 Orca 退出时备份写入。
2. **`Gemini.app` 本地 MCP 注册无外部可写入口**：实测 `~/Library/Application Support/com.google.GeminiMacOS` 与 `~/Library/Preferences/com.google.GeminiMacOS*.plist` 均返回 `Operation not permitted`，且自定义 MCP 需走应用内试启动与 `RobinService/CreateCustomMcpServer` 服务端 RPC；已设计「复用 `gemini-ax-helper` 驱动 `Gemini.app` 导入 `local-mcp.json` 并勾选完整文件访问权限 + 失败自动降级手动引导」的双重闭环（见第 5.5 节），但仍需在 Phase 1 实测采集各控件 `AXIdentifier` 以降低 UI 改版敏感度。
3. **免授权 MCP 安全责任边界**：启用内置 Go MCP 并开启完整文件访问权限等效于全权本机访问，必须通过强阻断免责声明明确风险边界。
4. **主程序尚无配置文件读取逻辑**：当前主程序只认环境变量，需补充 `config.json` 或 `config.env` 加载逻辑。
5. **文档与代码默认值偏差**：`GEMINI_DESKTOP_MODEL` 在 README 中为 `gemini-auto`，在 `main.go` 中为 `gemini-4-neon`。
6. **参考项目说明**：本机 `/Users/bytedance/orca/workspaces/fn-connect-private-network` 目录为空，无现成 `fncpn` MyGo UI 源码可对照，Demo 按标准 macOS Sequoia/Tahoe 原生工具窗规范设计。

### 9.2 待 Owner 决策项清单

| 编号 | 决策项 | 备选方案 | 建议 |
| :--- | :--- | :--- | :--- |
| D1 | **UI 布局选版** | A（分步引导向导） / B（macOS 系统设置侧边栏） / C（极简单页体检卡片） | 见 `docs/ui-proposals/` 三版交互 Demo 实测后拍板 |
| D2 | **配置落盘方式** | 1. 统一 `config.json`（改主程序少量加载代码）<br>2. `config.env`（仅改 `orca-slot-wrapper.sh`）<br>3. 仅写入 Orca 槽位环境变量 | **推荐 1**（CLI 与所有 ACP 客户端共享，环境变量仍可覆盖） |
| D3 | **一键配置 Orca 策略** | 1. 退出后备份写 `profile-state.db`（运行中降级复制）<br>2. 纯一键复制 + 引导 | **推荐 1（带安全降级）**，追求绝对稳妥选 2 |
| D4 | **MyGo 渲染模式** | 1. WKWebView（复用选中 Demo）<br>2. 原生 GPU UI（`package ui`） | **推荐 1** |
| D5 | **模块组织方式** | 1. 独立子模块 `tools/config-ui/go.mod`<br>2. 合并进根 `go.mod` | **推荐 1**（保持主程序纯 Go stdlib 零依赖） |
| D6 | **`GEMINI_DESKTOP_MODEL` 默认值** | 统一为 `gemini-4-neon` 还是 `gemini-auto` | 建议与主程序代码保持一致（或统一改为 `gemini-auto`） |
| D7 | **免责声明最终文案** | 审核并定稿第 5.6 节中「可能出现的具体后果」措辞 | **`[已裁决]` 按第 5.6 节建议稿定稿**（相当于授予模型完全访问权限，含文件/数据、系统/环境、隐私/凭据三类后果） |
| D8 | **免授权 MCP 选型与预装路线** | ~~1. 自研极简 Go MCP~~ / ~~2. 内置 Bun 版 DesktopCommanderMCP~~ / ~~3. 按需下载~~ | **`[已裁决]` 采用方案 1：自研极简 Go MCP（内建 `gemini-desktop-acp mcp-serve` 对齐 Gemini CLI 的 7 工具极简集合）**，放弃 `DesktopCommanderMCP` 随包 / Bun 路线 |

### 9.3 可选增强建议（未纳入主流程，供 Owner 裁决）

- **一键冒烟测试**：全部检查项通过后，可选执行 `gemini-desktop-acp ask --mode ask "ping"` 端到端验证收发；
- **复制诊断报告**：一键脱敏打包 `check`、`models`、环境路径与版本信息；
- **清理旧任务缓存**：一键清理 `workspace/tasks/` 历史目录或重置 `models_cache.json`。


---

## 10. 受控体验与接管暂停（Takeover UX）

> 阶段：方案设计（交互演示见 `docs/takeover-ux-proposal.html`，本节定稿后进入工程落地）

### 10.1 设计目标与核心原则

当 `gemini-desktop-acp` 通过无障碍自动化控制 `Gemini.app` 时，用户最容易遇到两类体验痛点：① 无意中点击正在自动化的窗口导致焦点错乱或流程中断；② 自动化轮询或弹窗抢夺当前桌面焦点。本方案以 4 条原则形成闭环：

1. **受控即锁定（防误触浮层）**：自动化接管期间，在 `Gemini.app` 窗口上方叠加半透明点击阻断浮层，拦截所有意外点击；仅当用户主动点击置顶浮窗中的「暂停接管」后才撤掉浮层、交还操作权；
2. **明确暂停与拒绝语义**：暂停后当前自动化在安全点挂起等待；暂停期间新到达的 ACP 请求一律立即拒绝，并返回明确提示：**「用户已暂停接管，请手动恢复」**；
3. **键鼠活跃自动暂停兜底**：当用户未主动点暂停却在操作键鼠（如误切入受控桌面或在同桌面工作）时，自动进入临时暂停，键鼠静默数秒后自动恢复（手动暂停永不自动恢复）；
4. **独立桌面隔离与零激活**：将受控 `Gemini.app` 隔离到独立 macOS Space（如桌面 2），自动化全程不主动 `activate`，系统不会把用户从工作桌面拉过去，选文件夹等弹窗也安静留在受控桌面。

### 10.2 接管状态机与拒绝语义

状态集合：`IDLE`（无任务空闲）、`CONTROLLED`（受控执行中）、`PAUSED_MANUAL`（用户手动暂停）、`PAUSED_AUTO_IDLE`（键鼠活跃自动暂停）。

| 当前状态 | 触发事件 | 目标状态 | 浮层状态 | 自动化与新请求行为 |
| :--- | :--- | :--- | :--- | :--- |
| `IDLE` | 收到新 ACP 任务 | `CONTROLLED` | 显示阻断浮层 + 置顶浮窗 | 正常派发并执行自动化 |
| `CONTROLLED` | 当前队列全部完成 | `IDLE` | 撤掉浮层（浮窗可收起） | 交还窗口自由操作 |
| `CONTROLLED` | 用户点击「暂停接管」 | `PAUSED_MANUAL` | 立即撤掉浮层 | 当前任务在安全点挂起等待；新请求立即拒绝并提示「用户已暂停接管，请手动恢复」 |
| `CONTROLLED` | 检测到键鼠活跃（启用兜底时） | `PAUSED_AUTO_IDLE` | 立即撤掉浮层 | 当前任务挂起；启动静默倒计时；期间新请求同样拒绝并提示「用户已暂停接管，请手动恢复」 |
| `PAUSED_AUTO_IDLE` | 键鼠静默满 $T_{\text{resume}}$ 秒 | `CONTROLLED` | 重新叠加阻断浮层 | 自动恢复挂起任务并恢复受理新请求 |
| `PAUSED_AUTO_IDLE` | 用户点击「暂停接管」 | `PAUSED_MANUAL` | 保持撤掉浮层 | 取消自动恢复倒计时，转为必须手动恢复 |
| `PAUSED_AUTO_IDLE` | 用户点击「立即恢复」 | `CONTROLLED` | 重新叠加阻断浮层 | 立即恢复执行 |
| `PAUSED_MANUAL` | 键鼠静默超时 | `PAUSED_MANUAL` | 保持撤掉浮层 | **禁止自动恢复**，必须等待用户手动点击「恢复接管」 |
| `PAUSED_MANUAL` | 用户点击「恢复接管」 | `CONTROLLED` | 重新叠加阻断浮层 | 重新叠加浮层，恢复挂起任务并重新开放新请求 |

- **协议层拒绝语义**：暂停态下 `internal/acp/server.go` 收到 `session/prompt` 时，直接返回明确错误消息 `用户已暂停接管，请手动恢复`（不入队、不抢锁、不静默超时）。

### 10.3 受控浮层与置顶浮窗技术映射（MyGo `v1.0.0-beta.14`）

- **受控阻断浮层窗口**：`Frameless: true`、`DisableFocus: true`（不抢焦点）、`AlwaysOnTop: true`、`SetIgnoresMouseEvents(false)`（受控时拦截鼠标点击，暂停时隐藏或设为 `true`），尺寸与坐标贴合 `Gemini.app` 窗口边界（通过 `CGWindowListCopyWindowInfo` 跟踪）。
- **置顶接管控制浮窗**：`Frameless: true`、`DisableFocus: true`、`AlwaysOnTop: true`、`SetVisibleOnAllWorkspaces(true)`（跨所有 macOS Space 可见，用户在桌面 1 工作时也能随时看到状态并一键暂停/恢复）。

### 10.4 键鼠活跃自动暂停兜底参数建议

通过 macOS `CGEventSourceSecondsSinceLastEventType(.combinedSessionState, ...)` 监听硬件键鼠空闲时长（排除自动化自身 `AXPress` 合成事件）：

| 参数 | 建议默认值 | 建议范围 | 设计说明 |
| :--- | :---: | :---: | :--- |
| **采样周期** | `250 ms` | `200–500 ms` | 低 CPU 开销同时保证 < 0.3s 内让出控制权 |
| **活跃触发阈值** | 鼠标位移 `> 12 px` 或任意按键/点击 | `8–24 px` | 过滤桌面轻微震动导致的光标 1–2px 抖动误触发 |
| **静默恢复时间 $T_{\text{resume}}$** | `5 s` | `3–10 s` | 兼顾短暂停顿思考与自动恢复流畅度；浮窗实时展示倒计时 |
| **独立桌面模式开关** | 独立桌面生效时默认**仅监控受控窗口所在 Space 或可关闭** | 开启 / 仅同桌面 / 关闭 | 若用户已在桌面 1 独立工作、受控实例在桌面 2 且零激活，用户在桌面 1 正常打字**不应**误暂停桌面 2 的后台自动化 |

### 10.5 独立桌面（Space）策略与私有 API 实证结论

在 worktree 内基于 `native/ax_helper.swift`（`SkyLightBridge`）对 **macOS `27.2.1`（`BuildVersion: 26B131`，`arm64`）** 及 **MyGo `v1.0.0-beta.14`** 进行了 CGS / SkyLight 私有路线实证，结论如下：

| 能力项 | 验证接口 / 符号 | 实证结果（macOS `27.2.1` `arm64`） | 落地策略 |
| :--- | :--- | :--- | :--- |
| 自身浮窗跨所有桌面常驻 | MyGo `SetVisibleOnAllWorkspaces(true)` | **可用**（`NSWindowCollectionBehaviorCanJoinAllSpaces`） | **直接采用**：用于置顶暂停控制浮窗 |
| 自身浮窗不抢占焦点 | MyGo `DisableFocus: true` + `ShowInactive()` | **可用**（Nonactivating 面板） | **直接采用**：用于受控阻断浮层与暂停浮窗 |
| 私有框架动态加载与符号解析 | `dlopen("/System/Library/PrivateFrameworks/SkyLight.framework/SkyLight")` + `dlsym` | **全部 8 组核心符号均存在**：`SLSMainConnectionID`、`SLSGetActiveSpace`、`SLSCopyManagedDisplaySpaces`、`SLSCopySpacesForWindows`、`SLSSpaceCreate`、`SLSSpaceDestroy`、`SLSMoveWindowsToManagedSpace`、`SLSAddWindowsToSpaces`（及对应 `CGS*` 别名） | 运行期 `dlopen`/`dlsym` 动态解析，永不静态强链私有符号，杜绝系统升级闪退 |
| 同桌面状态查询（只读） | `SLSMainConnectionID` + `SLSGetActiveSpace` + `SLSCopySpacesForWindows` | **Aqua 桌面会话可用**；无窗口服务上下文（如无头/沙箱子进程）返回 `SLSMainConnectionID() == 0` | 用于「活跃自动暂停」同桌面判断；不可用时保守默认 `same_space=true` 保护用户 |
| 程序化新建 Space + 静默迁移窗口（写操作） | `SLSSpaceCreate` + `SLSMoveWindowsToManagedSpace`（不 `activate`） | **受 SIP / Dock 私有权限约束**：在无头沙箱下 `SLSMainConnectionID=0`；在开启 SIP 的现代 macOS（14.5+ / 15+ / 26–27）普通用户进程中，`SLSSpaceCreate` 返回 `0` 或 `SLSMoveWindowsToManagedSpace` 校验后未实际迁出窗口 | **运行期探测 + 自动降级**：优先尝试探测/迁移并做 `SLSCopySpacesForWindows` 后置校验，**任一环节失败自动降级** |

**自动降级触发条件**（满足任一即设置 `degraded=true`，切换为「引导用户 Mission Control 指定桌面」+ 跨桌面暂停浮窗兜底）：
1. `SkyLight.framework` 加载失败或任一核心符号 `dlsym == nil`；
2. `SLSMainConnectionID() == 0`（无法建立 WindowServer 连接，如沙箱/无头环境）；
3. `SLSSpaceCreate(cid, 1, nil)` 返回 `0`（SIP / 缺少 Dock 私有权限拦截）；
4. `SLSMoveWindowsToManagedSpace` 返回非 `0` 错误码，或迁移后经 `SLSCopySpacesForWindows` 二次校验目标窗口未出现在目标 Space 中。

**落地双轨策略**：
1. **运行期探测与一次性引导配置**：`gemini-ax-helper space-probe` 返回 `macos_version`、`symbols`、`degraded` 与 `degrade_reason`；降级时配置 UI 自动展示 2 步调度中心引导（新建桌面 2 → 拖入 `Gemini.app` → 程序坞右键「选项」→「指定到这个桌面」），并保持跨桌面置顶暂停浮窗兜底；
2. **运行期全程零激活默认**：`internal/geminiui/driver.go` 默认 `ZeroActivate = true`（所有 AX 自动化、模型切换回退、巡检与确认卡点击默认禁止调用 `app.activate` / `AXRaise`，仅允许授权完成等需要用户的时刻经浮窗/通知请求前台）。

### 10.6 脆弱场景枚举与缓解手段

| 编号 | 脆弱场景 | 触发原因 | 缓解手段 |
| :---: | :--- | :--- | :--- |
| 1 | **选文件夹弹窗（`NSOpenPanel`）** | `Gemini.app` 触发原生目录授权或导入 JSON 时弹出系统文件面板 | ① 启用内置本地免授权工具（`mcp-serve`）从源头消除业务目录弹窗；② 将 `Gemini.app` 指定到独立桌面 2 且不激活，即使偶发弹窗也留在桌面 2 不打断桌面 1 |
| 2 | **MCP 试启动校验页** | 首次注册本地工具需在 `Gemini.app` 前台完成本地试启动与点击关联 | 仅在用户主动触发配置向导第 3 步时执行，执行前明确提示「约 5 秒请勿切窗」，超时 8s/20s 自动中止并降级为手动导入引导 |
| 3 | **后台轮询 / 巡检抢焦点** | 低频巡检或切会话时误调用 `app.activate` / `AXRaise` 把用户拉到受控桌面 | 严格审计 `gemini-ax-helper` 调用链：巡检、读状态、点击确认卡全部走纯后台 AX 树操作，禁止无条件 `activate` |
| 4 | **自动点击 Allow 工具确认卡** | `Gemini.app` 弹出工具确认卡期间用户正好切入查看 | 受控浮层在确认卡点击期间保持阻断；若用户已点「暂停接管」，同步挂起自动点击 Allow，避免与用户手点冲突 |
| 5 | **用户误触正在执行的窗口** | 用户无意点中受控窗口输入框或切换了对话 | 受控浮层全程拦截鼠标点击并轻提示「如需操作请先点暂停接管」；仅暂停后撤层 |
| 6 | **受控窗口被最小化或隐藏（`Cmd+M` / `Cmd+H`）** | 窗口最小化后部分 AX 子树不可访问或浮层丢失锚点 | 探测到窗口最小化/隐藏时暂停叠加浮层，提示用户「请保持 Gemini 窗口在独立桌面展开（勿最小化）」 |
| 7 | **系统锁屏 / 休眠 / 切出当前用户** | 锁屏期间 AX 树与剪贴板受限，自动化易误判超时 | 监听系统会话锁定状态，锁屏期间自动挂起新派发并在解锁后复查恢复 |
| 8 | **多实例并存（如 `Gemini.app` 与 `Gemini-Proxy.app`）** | 浮层贴错 PID 或活跃检测误判 | 浮层严格按 `gemini-desktop-acp check` 返回的 `gemini_pid` 绑定目标进程窗口，与 `GEMINI_DESKTOP_BUNDLE_MATCH` 保持一致 |
