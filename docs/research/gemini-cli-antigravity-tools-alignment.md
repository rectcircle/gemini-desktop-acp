# Gemini CLI / Antigravity 工具集调研与内置 6 工具对齐建议

> **调研性质**：纯调研与方案建议，未修改任何代码、未 commit。
> **证据来源等级标注**：
> - **[L1 一手实测]**：从本机已安装的 `@google/gemini-cli` v0.71.1 生产 bundle（`chunk-4UW3VJTT.js`）及本机 Antigravity（`agy` v1.6.4）实时工具声明中直接提取的源码/Schema；
> - **[L2 官方/公开文档]**：`google-gemini/gemini-cli` 官方仓库与文档（`geminicli.com` / GitHub）。

---

## 结论先行

1. **为什么向 Gemini CLI + Antigravity 语义对齐更优**：
   Gemini 系列模型在后训练（Tool-Use RL/SFT）阶段高频见到的正是 **Gemini CLI**（`file_path` / `dir_path` / `start_line` / `end_line` / `old_string` + `new_string` + `allow_multiple` / `grep_search` + `glob` / `run_shell_command`）与 **Antigravity**（1-based `StartLine`/`EndLine`、原子批量编辑、非阻塞命令）的参数命名与调用习惯。对齐后能直接降低参数名猜错（如把 `path` 传成 `file_path`、`cwd` 传成 `dir_path`）导致的无效重试。
2. **核心建议（保持最小集，聚焦 4 处高收益改动）**：
   - **改 1（高优先级）— `read_file` 行范围参数对齐**：从 `offset` + `limit` 改为 **`start_line` + `end_line`（1-based 闭区间）**，同时对齐 Gemini CLI v0.71.1 与 Antigravity 的最新标准（与旧版 0-based `offset`/`limit` 划清界限，彻底消除 0-based vs 1-based 错位）。
   - **改 2（高优先级）— 路径与目录参数名对齐**：文件类工具（`read_file`/`write_file`/`edit_file`）统一用 **`file_path`**，目录/命令类工具（`list_directory`/`grep_search`/`glob`/`run_shell_command`）统一用 **`dir_path`**（替代混用的 `path` 与 `cwd`）。
   - **改 3（中优先级）— 拆开 `search_files` 为 `grep_search` + `glob`（6 工具 → 7 工具，或保持最小集）**：Gemini CLI 将内容搜索与文件匹配拆为两个正交工具（`grep_search` + `glob`），模型不会再把 `search_type: "files"` 和 `file_pattern` 混用；若严格追求 ≤6 工具也可保留合并，但拆分后 schema 更短、误调用率显著更低。
   - **改 4（中优先级）— 工具名与开关向 Gemini CLI 靠拢**：`list_dir` → `list_directory`、`run_command` → `run_shell_command`、`edit_file` 的 `replace_all` → `allow_multiple`（工具名保留 `replace` 或 `edit_file` 均可，见下表权衡）；**砍掉 `write_file.append`**（Gemini CLI 无此参数，减少非必要分叉）。
3. **对已写入安装配置的兼容性影响**：
   - **`~/.gemini/settings.json`、`~/.local/share/gemini-desktop-acp/local-mcp.json`、`config.json`、Orca 槽位配置均只绑定服务名 `gemini-local-mcp`（`@gemini-local-mcp`），不写死单个工具名**。因此修改工具名或参数 schema **零破坏性**，无需用户重装或重新授权；仅当用户手动编写过 `.gemini/policies/*.toml` 规则按具体 MCP 工具名拦截时才需同步规则名。

---

## 一、Gemini CLI 内置工具全集与核心 Schema（[L1 一手实测：`@google/gemini-cli` v0.71.1]）

从本机已安装的 `@google/gemini-cli` v0.71.1（`bundle/chunk-4UW3VJTT.js`）直接提取到全部 28 个内置工具常量：

- **文件系统与搜索（7 个）**：`read_file`、`write_file`、`replace`、`list_directory`、`grep_search`（旧别名 `search_file_content`）、`glob`、`read_many_files`
- **命令执行（1 个）**：`run_shell_command`
- **网络与文档（3 个）**：`web_fetch`、`google_web_search`、`get_internal_docs`
- **计划 / 任务 / 协作 / MCP 资源（17 个）**：`enter_plan_mode`、`exit_plan_mode`、`write_todos`、`ask_user`、`invoke_agent`、`activate_skill`、`complete_task`、`update_topic`、`take_snapshot`、`list_mcp_resources`、`read_mcp_resource`、`tracker_create_task`、`tracker_get_task`、`tracker_list_tasks`、`tracker_update_task`、`tracker_add_dependency`、`tracker_visualize`

### 核心 7 工具逐项 Schema（[L1 一手实测]）

| 工具名（常量） | 参数 Schema（`*` 为 required） | 默认值与关键语义 |
| :--- | :--- | :--- |
| **`read_file`** (`READ_FILE_TOOL_NAME`) | `file_path`* (string)<br>`start_line` (integer, min 1)<br>`end_line` (integer, min 1) | 1-based 闭区间读取（v0.71.1 已从旧版 0-based `offset`/`limit` 迁移至 `start_line`/`end_line`）；同时支持文本、图片、PDF [L1+L2]。 |
| **`write_file`** (`WRITE_FILE_TOOL_NAME`) | `file_path`* (string)<br>`content`* (string) | 完整创建或覆写文件，明确提示禁止省略号占位符；**无 `append` 参数** [L1]。 |
| **`replace`** (`EDIT_TOOL_NAME`, 显示名 `Edit`) | `file_path`* (string)<br>`instruction` (string)<br>`old_string`* (string)<br>`new_string`* (string)<br>`allow_multiple` (boolean) | 精确字面子串替换；默认 `allow_multiple=false` 要求唯一匹配；`instruction` 为可选语义意图说明（供内部纠偏/审计用） [L1]。 |
| **`list_directory`** (`LS_TOOL_NAME`, 显示名 `ReadFolder`) | `dir_path`* (string)<br>`ignore` (string[])<br>`file_filtering_options`: `{ respect_git_ignore, respect_gemini_ignore }` | 单层列出目录内容（无 `depth` 递归参数），目录优先排序，默认遵循 `.gitignore` 与 `.geminiignore` [L1+L2]。 |
| **`grep_search`** (`GREP_TOOL_NAME`, 旧别名 `search_file_content`) | `pattern`* (string, regex)<br>`dir_path` (string)<br>`include_pattern` (string, glob)<br>`exclude_pattern` (string, regex)<br>`names_only` (boolean)<br>`fixed_strings` (boolean)<br>`case_sensitive` (boolean)<br>`context` / `before` / `after` (int)<br>`max_matches_per_file` / `total_max_matches` (int)<br>`no_ignore` (boolean) | 默认上限 100 条匹配，底层调用 ripgrep，支持过滤 glob、纯字面搜索与上下文行 [L1+L2]。 |
| **`glob`** (`GLOB_TOOL_NAME`, 显示名 `FindFiles`) | `pattern`* (string, glob)<br>`dir_path` (string)<br>`case_sensitive` (boolean)<br>`respect_git_ignore` (boolean)<br>`respect_gemini_ignore` (boolean) | `case_sensitive` 默认 `false`，`respect_git_ignore` 默认 `true`，按最近修改时间倒序返回，默认排除 `.git` 与 `node_modules` [L1+L2]。 |
| **`run_shell_command`** (`SHELL_TOOL_NAME`) | `command`* (string)<br>`description` (string)<br>`dir_path` (string)<br>`is_background` (boolean)<br>`delay_ms` (integer) | 省略 `dir_path` 时用项目根目录；UNIX 下走 shell `-c`，Windows 走 PowerShell；超时由 CLI 运行时策略管理，不向模型暴露 `timeout_sec` [L1+L2]。 |

---

## 二、Antigravity 内置 Agent 工具概览（[L1 一手实测：`agy` v1.6.4 运行时声明]）

从当前 Antigravity 运行时工具声明实测可得，其核心本地文件与命令工具高度精简（**仅 4+1 个核心原语**，不单设 `list_dir`/`grep`/`glob`，目录与搜索交由 `run_command` 或插件如 `context-mode` 的 `ctx_search` 完成）：

| 工具名 | 核心参数 | 关键语义 |
| :--- | :--- | :--- |
| **`read_file`** | `Path`*, `StartLine` (1-based inclusive), `EndLine` (1-based inclusive), `ByteOffset`, 及媒体分片选项 | 单次上限 800 行 / 46,080 字节；同样采用 **1-based 闭区间**（与 Gemini CLI v0.71.1 完全一致）。 |
| **`write_file`** | `Path`*, `Content`*, `Overwrite` (bool), `Append` (bool) | 自动建父目录；默认防误覆写（文件已存在时需显式 `Overwrite` 或 `Append`）。 |
| **`edit_file`** | `Path`*, `Target` + `Replacement`, 或 `Edits: [{Target, Replacement}]` | 精确子串替换；支持单次原子批量多点编辑；默认替换全部匹配项（需上下文确保唯一）。 |
| **`run_command`** | `CommandLine`*, `WaitMsBeforeAsync` (500–10000 ms), `IsDaemon`, `NotificationTimeoutSeconds`, `toolSummary` | 每次独立 shell 会话，超时自动转后台任务，配合 `manage_task`（`list`/`status`/`send_input`/`kill`）管理。 |
| 其余编排/辅助工具 | `search_web`、`ask_question`、`update_steps`、`invoke_subagent`、`define_subagent`、`manage_subagents`、`send_message`、`schedule`、`run_workflow`、`swarm`、`call_mcp_tool` / `list_resources` / `read_resource` | 属于 IDE/多 Agent 编排层，不属于本项目本地 MCP 需要实现的范围。 |

> **关键共识**：Gemini CLI v0.71.1 与 Antigravity 在 `read_file` 上**殊途同归**——两者均采用 **1-based 闭区间行号（`start_line` / `end_line`）**，而非 Claude Code 的 `offset` + `limit`。

---

## 三、现有 6 工具逐项对照与对齐建议表

对照基线：`internal/mcpserver/server.go` 现有 6 工具 vs Gemini CLI v0.71.1（为主）+ Antigravity（参考），在**保持最小集、纯 Go 零外部依赖**前提下给出「改 / 不改 / 砍」建议：

| 现有工具 | Gemini CLI 对照工具 | 关键差异点（命名 / 参数 / 默认值 / 语义） | 建议（改 / 不改 / 砍） | 兼容性影响 |
| :--- | :--- | :--- | :--- | :--- |
| **`read_file`** | `read_file` | 1. 路径：`path` vs `file_path`<br>2. 分页：`offset`+`limit`（默认 500/上限 2000）vs `start_line`+`end_line`（1-based 闭区间）<br>3. 媒体：现有仅文本 | **改（高优）**：<br>• `path` → `file_path`<br>• `offset`/`limit` → `start_line`/`end_line`（1-based 闭区间，未传 `end_line` 时默认最多返回 500 行防撑爆上下文，单次硬上限 2000 行）<br>• **不改**：维持纯文本，不引入图片/PDF 解码以保极简 | **无配置破坏**（MCP 动态发现） |
| **`write_file`** | `write_file` | 1. 路径：`path` vs `file_path`<br>2. 追加：现有有 `append`；Gemini CLI 无 `append` | **改 + 砍（中优）**：<br>• `path` → `file_path`<br>• **砍** `append`（减少与 Gemini CLI schema 偏差；追加场景极少且可用 `edit_file`/`run_shell_command` 覆盖）<br>• **不改**：保留自动 `MkdirAll` 父目录创建 | **无配置破坏** |
| **`edit_file`** | `replace`（显示名 `Edit`） | 1. 工具名：`edit_file` vs `replace`（Antigravity 用 `edit_file`）<br>2. 路径：`path` vs `file_path`<br>3. 多处替换：`replace_all` vs `allow_multiple`<br>4. 语义指令：Gemini CLI 有 `instruction` | **改（中优）**：<br>• `path` → `file_path`<br>• `replace_all` → `allow_multiple`<br>• **不加** `instruction`（最小化实现无需二次 LLM 纠偏）<br>• 工具名建议：若纯对标 Gemini CLI 可改为 `replace`，若兼顾 Antigravity 可读性保留 `edit_file`（两家模型对二者均熟悉，推荐改为 **`replace`** 以与 Gemini CLI 100% 一致） | **无配置破坏**（仅自定义 TOML policy 规则受工具名影响） |
| **`list_dir`** | `list_directory` | 1. 工具名：`list_dir` vs `list_directory`<br>2. 路径：`path` vs `dir_path`<br>3. 递归与过滤：现有有 `depth`（默认 1/上限 5）+ `include_hidden`；Gemini CLI 单层 + `ignore` + `respect_git_ignore` | **改（中优）**：<br>• 工具名 `list_dir` → **`list_directory`**<br>• `path` → `dir_path`<br>• **保留** `depth`（默认 1/上限 5）与 `include_hidden`，默认跳过 `.git`/`node_modules`（比纯单层更省调用轮次，且默认行为与 Gemini CLI 单层一致）<br>• **不加** `.gitignore` 完整解析器以保零依赖 | **无配置破坏** |
| **`search_files`** | `grep_search` + `glob`（拆为 2 个工具） | 1. 形态：现有把内容搜索和文件名搜索揉进 1 个工具靠 `search_type` 切换；Gemini CLI 拆成 `grep_search` 与 `glob`<br>2. 参数名：`path`/`file_pattern`/`literal`/`ignore_case`/`max_results` vs `dir_path`/`include_pattern`/`fixed_strings`/`case_sensitive`/`total_max_matches` | **改（建议拆为 `grep_search` + `glob`，工具数 6→7）**：<br>• `grep_search`：`pattern`*, `dir_path`, `include_pattern`, `fixed_strings`, `case_sensitive`（默认 false）, `total_max_matches`（默认 100/上限 500）<br>• `glob`：`pattern`*, `dir_path`, `case_sensitive`（默认 false）<br>• 底层继续用 Go stdlib `WalkDir`，**不打包 `ripgrep`**<br>• *备选*：若 Owner 硬性要求总数严格 ≤6，则保留 `search_files` 仅改 `path`→`dir_path`、`file_pattern`→`include_pattern`、`literal`→`fixed_strings` | **无配置破坏**（需同步更新 `server_test.go` 与文档中「6 项核心能力」表述若改为 7 工具） |
| **`run_command`** | `run_shell_command` | 1. 工具名：`run_command` vs `run_shell_command`（Antigravity 用 `run_command`）<br>2. 工作目录：`cwd` vs `dir_path`<br>3. 超时/后台：现有有 `timeout_sec`（默认 60/上限 600）；Gemini CLI 有 `description`/`is_background`/`delay_ms` 无 `timeout_sec` | **改（中优）**：<br>• 工具名 `run_command` → **`run_shell_command`**（与 Gemini CLI 一致）<br>• `cwd` → `dir_path`<br>• **保留** `timeout_sec`（默认 60s/上限 600s，防止 MCP stdio 调用无限阻塞）<br>• **不加** `is_background`/`delay_ms`（最小集不维护后台任务表）<br>• **保留**已修复的 `$SHELL` 回退 `/bin/sh` 逻辑 | **无配置破坏** |

---

## 四、已写入配置兼容性核查（[L1 代码核实]）

经全仓库检索 `gemini-local-mcp` 与 6 工具名引用：

1. **`~/.gemini/settings.json`**（`tools/config-ui/internal/installer/installer.go`）：仅写入 `mcpServers["gemini-local-mcp"] = { "command": "<abs>/gemini-desktop-acp", "args": ["mcp-serve"], "trust": true }`，**不包含任何工具名**。
2. **`~/.local/share/gemini-desktop-acp/local-mcp.json`**：同上，仅服务级入口。
3. **`~/.local/share/gemini-desktop-acp/config.json` & Orca 槽位 `agentDefaultEnv`**：仅写入 `GEMINI_DESKTOP_PREFERRED_TOOL=@gemini-local-mcp`，**不包含任何工具名**。
4. **`internal/runner/runner.go`**：Prompt 仅指引模型优先使用 `@gemini-local-mcp`，**未硬编码任何单个工具名**。
5. **唯一需注意的边角**：
   - 运行中的 `Gemini.app` 会话会在重连/新会话时重新拉取 `tools/list`，覆盖安装新版 `gemini-desktop-acp` 二进制后下一次会话即生效；
   - 若用户自行在 `.gemini/policies/*.toml` 写过针对具体工具名（如 `run_command`）的策略规则，改名后需同步规则名；
   - 若采纳将 `search_files` 拆为 `grep_search` + `glob`（共 7 工具），免责声明中的「6 项核心能力」措辞应同步更新为「文件读写、搜索与终端执行等核心能力」（不再写死数字，后续更稳）。

---

## 五、待 Owner 拍板的 2 个小决策

1. **工具总数**：接受 `search_files` 拆分为 `grep_search` + `glob`（对齐 Gemini CLI，共 **7 工具**），还是严格保持 **6 工具**仅对齐参数名？
2. **工具命名风格**：全面采用 Gemini CLI 命名（`replace`、`list_directory`、`run_shell_command`），还是保留 `edit_file` / `run_command`（更贴近 Antigravity）仅对齐参数名（`file_path` / `dir_path` / `start_line` / `end_line`）？
