# gemini-desktop-acp

[English](./README.md) | **中文**

将 macOS 原生 `Gemini.app`（`com.google.GeminiMacOS`）封装为标准 **ACP v1 (JSON-RPC over stdio)** 服务的轻量桥接器（纯 Go 标准库 + 通用原生 Swift `AXUIElement` 执行器），可接入 Orca 等任意支持 ACP v1 的客户端，在后台复用 Gemini 桌面端能力。

## 架构设计

- **ACP 协议层 (`internal/acp`)**：纯 Go 标准库实现 ACP v1 NDJSON stdio 服务，支持 `initialize`、`session/new`、`session/load`、`session/prompt`、`session/cancel`、`session/set_model`、`session/set_config_option`、`session/close`，以及图片/音频附件与进度流式推送（`agent_thought_chunk`、`agent_message_chunk`）。
- **任务调度与状态层 (`internal/runner`, `internal/lock`, `internal/pool`)**：
  - **Task 模式（默认）**：使用全局专属交换目录（默认 `~/.local/share/gemini-desktop-acp/workspace`）存放 `result.md`、多模态附件和跨 Agent 交接上下文 `prior_context.md`，不污染业务仓库；支持后台低频巡检自动批准工具确认卡、对话被手动删除时携带本地记录自动重建。
  - **Ask 模式**：纯对话问答，通过 `copy-button` 读回完整 Markdown 并自动恢复系统剪贴板。
  - **瞬时投递锁 + 并发槽位**：通过 `dispatch.lock`（`flock(2)`）仅在 UI 投递瞬间串行加锁，发完立即释放，支持多会话并发运行。
- **Gemini.app UI 驱动层 (`internal/geminiui`)**：所有 Gemini.app 的界面逻辑（新建任务对话、自动挂载 Hub 文件夹、模型切换与锁定模型向上降级、焦点恢复、进度抓取）全部收口在 Go 层，迭代 UI 逻辑无需重编 Swift。
- **内置本地 MCP (`internal/mcpserver`)**：内置 8 个对齐 Gemini CLI / Antigravity 语义的本地工具（`read_file`、`write_file`、`replace`、`list_directory`、`grep_search`、`glob`、`run_shell_command`、`manage_shell_task`），随 `acp`/`ask` 进程自动在 loopback Streamable HTTP（`127.0.0.1:47321/mcp` + `/healthz`）托管以绕开 Gemini.app Seatbelt 沙盒（亦保留 `mcp-serve` stdio 模式）；长耗时命令超过 `wait_ms`（默认 15s）自动转后台落盘日志，支持状态查询、交互输入与进程组终止。
- **桌面配置工具 (`tools/config-ui`)**：macOS 原生 MyGo 配置与诊断客户端（`GeminiACPConfig.app`），提供 4 步快速设置、`~/.gemini/config/mcp_config.json`（`0600`）一键启用内置 MCP、聊天测试、人工接管暂停/恢复浮条及 Orca 槽位接入。
- **通用 macOS AX 执行器 (`native/ax_helper.swift`)**：与业务完全解耦的底层 `AXUIElement` 原语执行器（`serve` NDJSON RPC + CLI `check`/`frontmost`/`tree`），只需编译并授予一次 macOS 辅助功能权限。

## 构建与安装

前提：Apple Silicon Mac、macOS 15+、已安装 Go、Xcode Command Line Tools（`swiftc`）及 `Gemini.app`。

```bash
make test
make install
```

`make install`（即 `./scripts/install.sh`）会编译并安装到：
- `~/.local/bin/gemini-desktop-acp`（原生兼容 `--version` 探测与任意 Orca 槽位参数；同时提供 `~/.local/share/gemini-desktop-acp/gemini-desktop-acp`）
- `~/.local/share/gemini-desktop-acp/gemini-ax-helper`（Swift 源码未变更时自动跳过重编，保留 macOS 辅助功能授权）

## 一次性授权与自检

1. 打开 **系统设置 → 隐私与安全性 → 辅助功能**，点击 `+` 添加：
   `~/.local/share/gemini-desktop-acp/gemini-ax-helper`
2. 启动 `Gemini.app` 并登录账号。
3. 运行自检与冒烟测试：
   ```bash
   gemini-desktop-acp check
   gemini-desktop-acp ask --mode task "总结当前目录结构"
   ```

## 接入 ACP 客户端（以 Orca 为例）

1. 打开 Orca：`Settings → Agents`，选择一个自定义 ACP 槽位（或直接在 **配置工具 → 客户端接入** 一键配置）。
2. 将 `Command` 直接设为 `gemini-desktop-acp`（二进制已原生兼容 `--version` 探测与 ACP stdio 透传）：
   ```text
   /Users/<你的用户名>/.local/bin/gemini-desktop-acp
   ```
3. *(可选)* 通过配置工具一键启用内置 `@gemini-local-mcp`（以 `0600` 权限写入 `~/.gemini/config/mcp_config.json` 指向 `http://127.0.0.1:47321/mcp`），或在 `~/.local/share/gemini-desktop-acp/config.json` / 槽位环境变量中配置 `GEMINI_DESKTOP_PREFERRED_TOOL=@gemini-local-mcp`（或 `@desktop-commander`）：
   ```text
   /usr/bin/env GEMINI_DESKTOP_PREFERRED_TOOL=@gemini-local-mcp /Users/<你的用户名>/.local/bin/gemini-desktop-acp
   ```
4. 点击 `Refresh`，新建 Chat 标签页即可使用。

## 环境变量

| 变量 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `GEMINI_DESKTOP_MODE` | `task` | 默认模式：`task` 或 `ask` |
| `GEMINI_DESKTOP_MODEL` | `gemini-4-neon` | 默认模型 ID |
| `GEMINI_DESKTOP_AUTO_APPROVE` | `1` | `1` 自动点击工具确认卡，`0` 关闭 |
| `GEMINI_DESKTOP_HUB_DIR` | `~/.local/share/gemini-desktop-acp/workspace` | 任务交接文件（`result.md`、附件、`prior_context.md`）专属目录 |
| `GEMINI_DESKTOP_PREFERRED_TOOL` | 空（不注入） | 可选 MCP 工具名（如 `@desktop-commander`），开启后业务目录优先走该 MCP 并在断连时自动重试一次 |
| `GEMINI_DESKTOP_PROMPT_LANG` | `auto` | 提示词语言：`auto`（跟随系统语言，中文系统使用中文，其余使用英文）、`zh` 或 `en` |
| `GEMINI_DESKTOP_STATE_DIR` | `~/.local/share/gemini-desktop-acp/state` | 锁、会话池与本地 transcript 存储目录 |
| `GEMINI_DESKTOP_MAX_CONCURRENCY` | `10` | 跨进程最大并发槽位数（合法范围 `[1, 20]`） |
| `GEMINI_DESKTOP_TURN_TIMEOUT_SEC` | `7200` | 单轮执行超时秒数（合法范围 `[30, 86400]`，默认 2 小时） |
| `GEMINI_DESKTOP_MCP_HTTP_ADDR` | `127.0.0.1:47321` | 内置 Streamable HTTP MCP 服务监听地址（仅允许 loopback） |
| `GEMINI_DESKTOP_AUTO_PAUSE` | `1` | `1` 检测到人工键鼠操作 `Gemini.app` 时自动暂停接管，`0` 关闭 |
| `GEMINI_DESKTOP_AUTO_PAUSE_RESUME_S` | `5` | 人工操作停止后自动恢复接管的等待秒数 |
| `GEMINI_DESKTOP_DISPATCH_COOLDOWN_MS` | `2500` | 两次 UI 投递之间的最小冷却间隔（毫秒） |
| `GEMINI_DESKTOP_BG_INSPECT_SEC` | `18` | 后台非当前对话的低频巡检间隔（秒） |
| `GEMINI_DESKTOP_BUNDLE_MATCH` | `/Veneer/` | 多实例并存时优先匹配的 App 路径片段（未命中时自动回退普通 `Gemini.app`） |
| `GEMINI_DESKTOP_LAUNCH_APP` | 自动探测 | 自定义拉起的 App 路径（默认优先 `/Applications/Gemini-Proxy.app`，不存在则回退 `/Applications/Gemini.app`） |
| `GEMINI_DESKTOP_AX_HELPER` | 自动探测 | 自定义 `gemini-ax-helper` 二进制路径 |

## 调试命令

```bash
# 查看当前 Gemini.app 窗口工具栏按钮
gemini-desktop-acp debug toolbar

# 端到端诊断新建 Task 对话 + 自动挂载 Hub 目录（会自动切回原对话）
gemini-desktop-acp debug probe-folder-picker --dir ~/.local/share/gemini-desktop-acp/workspace

# 直接调用底层通用 AX RPC 原语
gemini-desktop-acp debug rpc --method app.frontmost
```

## 致谢

- [GeminiDock](https://github.com/hejingzhouai/geminidock) — 本项目在 macOS `Gemini.app` 后台辅助功能自动化、Task 模式 `result.md` 交接机制以及瞬时投递锁并发模式上的核心思路均参考自该项目。
