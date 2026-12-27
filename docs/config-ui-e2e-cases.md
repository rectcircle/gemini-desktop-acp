# Gemini 配置工具（Phase 1）E2E 测试用例清单

本文档覆盖 `gemini-desktop-acp` 配置持久化、内置极简 Go MCP 服务（`mcp-serve`）以及独立配置工具 `GeminiACPConfig.app` 的端到端验证用例。

---

## 1. 主程序配置与内置 MCP（CLI / 协议层）

| 编号 | 场景 | 前置条件 | 操作步骤 | 预期结果 |
| :--- | :--- | :--- | :--- | :--- |
| E2E-01 | `config.json` 持久化与环境变量优先级 | `~/.local/share/gemini-desktop-acp/config.json` 中设置 `model: "gemini-4-carbon"`、`mode: "ask"` | 1. 无环境变量执行 `gemini-desktop-acp check` / `ask`；<br>2. 注入 `GEMINI_DESKTOP_MODEL=gemini-4-neon` 再次执行 | 1. 无环境变量时读取 `config.json` 配置；<br>2. 显式环境变量覆盖 `config.json`；<br>3. 未设置时回退代码默认值（`gemini-4-neon` / `task`） |
| E2E-02 | `gemini-desktop-acp mcp-serve` 7 工具协议校验（Gemini CLI 对齐） | 主二进制已编译 | 通过 stdio 发送 MCP `initialize` + `tools/list`，并依次调用 `read_file`（`file_path`/`start_line`/`end_line`）、`write_file`（`file_path`）、`replace`（`file_path`/`allow_multiple`）、`list_directory`（`dir_path`）、`grep_search`（`dir_path`/`include_pattern`/`fixed_strings`/`case_sensitive`/`total_max_matches`）、`glob`（`dir_path`/`pattern`/`case_sensitive`）、`run_shell_command`（`dir_path`/`timeout_sec` + `$SHELL`） | 1. 返回标准 MCP 工具列表且精确包含 7 个工具；<br>2. 各工具在临时工作目录读写、替换、目录枚举、内容搜索、Glob 匹配与命令执行均返回正确结果；<br>3. `replace` 匹配多处（`allow_multiple=false`）或未命中、`read_file` 行区间非法时返回明确错误 |

---

## 2. 独立配置工具启动与外观规范（`.app` 层）

| 编号 | 场景 | 前置条件 | 操作步骤 | 预期结果 |
| :--- | :--- | :--- | :--- | :--- |
| E2E-03 | `.app` 打包、签名与用完即走生命周期 | 已执行 `mygo build -platform darwin/arm64 -skip-dmg` | 1. 运行 `codesign --verify --deep --strict`；<br>2. 启动 `GeminiACPConfig.app`；<br>3. 点击窗口关闭按钮或左下角「退出」 | 1. 签名校验通过，体积约 9.7 MB；<br>2. 窗口以 840×590 正常渲染 4 导航面板；<br>3. 关闭窗口后进程完全退出，无后台常驻进程、无菜单栏驻留 |
| E2E-04 | 仅两套主题且自动跟随系统外观 | macOS 切换浅色/深色外观 | 1. 系统处于浅色模式时打开应用；<br>2. 切换 macOS 系统至深色模式；<br>3. 点击侧栏顶部外观按钮手动切换 | 1. 自动呈现晴空浅色（`aqua-light`）；<br>2. 自动切换至曜石深色（`obsidian-dark`）；<br>3. 界面无第三/四套主题及预览工具条，无 Emoji 与协议黑话 |

---

## 3. 状态总览与无障碍权限引导（Pane 1 & Pane 2）

| 编号 | 场景 | 前置条件 | 操作步骤 | 预期结果 |
| :--- | :--- | :--- | :--- | :--- |
| E2E-05 | 7 项环境与权限自检总览 | 本机已安装或未安装部分组件 | 打开「状态总览」，点击右上角「重新检查」 | 准确展示 7 项状态（核心程序、辅助控制组件、系统辅助功能权限、Gemini 应用、共享工作目录、偏好设置、Orca 客户端接入），顶部 KPI 与进度条同步更新，点击右侧修复按钮跳转对应面板或直接执行启动/建目录 |
| E2E-06 | 辅助功能引导与 1.5s 自动轮询复查 | `gemini-ax-helper` 尚未授权 | 1. 切到「权限与工具」；<br>2. 点击「在访达中显示」与「打开系统设置」；<br>3. 在系统设置中拖入 `gemini-ax-helper` 并开启开关 | 1. 访达直接穿透 `.local` 高亮 `gemini-ax-helper`；<br>2. 自动启动 1.5s 短进程轮询条；<br>3. 开启开关后无需手动刷新，1.5s 内自动变为「已授权」并刷新全链路状态 |

---

## 4. 内置免授权本地工具一键启用与免责门禁（Pane 2）

| 编号 | 场景 | 前置条件 | 操作步骤 | 预期结果 |
| :--- | :--- | :--- | :--- | :--- |
| E2E-07 | D7 免责声明强阻断门禁 | 免授权工具未启用 | 1. 点击「一键启用」弹出免责弹窗；<br>2. 未勾选复选框时检查主按钮；<br>3. 勾选复选框后检查主按钮 | 1. 弹窗完整展示 D7 定稿文案（含文件与数据、系统与环境、隐私与凭据三类后果）；<br>2. 未勾选时「确认并一键启用」保持 `disabled` 不可点；<br>3. 勾选后解锁主按钮 |
| E2E-08 | Path A（Gemini CLI）备份合并与校验 | `~/.gemini/settings.json` 已有其他配置键 | 勾选免责声明并点击「确认并一键启用」 | 1. 自动备份 `settings.json.bak.<ts>`（最多保留 5 份）；<br>2. 写入 `mcpServers["gemini-local-mcp"]` 且无损保留原有字段；<br>3. `config.json` 自动记录 `mcp_disclaimer_accepted_at` 与 `preferred_tool: "@gemini-local-mcp"` |
| E2E-09 | Path B（`~/.gemini/config/mcp_config.json`）原子合并、`0600` 权限、回滚与停用 | `~/.gemini/config/mcp_config.json` 为 0 字节 `0644` 或含其他 `mcpServers` 条目 | 1. 勾选免责声明并点击「确认并一键启用」；<br>2. 校验文件权限与内容合并；<br>3. 构造损坏 JSON 验证失败回滚；<br>4. 点击「停用工具」 | 1. 自动将新版 7 工具二进制同步到 `~/.local/share/gemini-desktop-acp/gemini-desktop-acp`；<br>2. 备份 `mcp_config.json.bak.<ts>` 并原子合并写入 `gemini-local-mcp`，权限严格收紧为 `0600` 且保留其他条目；<br>3. 损坏 JSON 时写失败并从备份回滚；<br>4. 状态显示「已写入配置」并提示在 Gemini「关联的应用」中查看（不宣称已验证连接）；停用后从 `settings.json` 与 `mcp_config.json` 同步移除并保持 `0600` |

---

## 5. 偏好设置与客户端接入（Pane 3 & Pane 4）

| 编号 | 场景 | 前置条件 | 操作步骤 | 预期结果 |
| :--- | :--- | :--- | :--- | :--- |
| E2E-10 | 14 项偏好设置读写与默认值恢复 | 应用已启动 | 1. 修改 6 项常用设置并展开修改 8 项高级设置；<br>2. 点击「保存更改」后重启应用；<br>3. 点击「恢复默认」 | 1. 原子落盘 `~/.local/share/gemini-desktop-acp/config.json`（权限 `0600`）；<br>2. 重启后 14 项配置完整回显；<br>3. 「恢复默认」重置为全部代码默认值 |
| E2E-11 | Orca 运行中降级保护与未运行时原子写入 | 准备测试 Orca Profile DB | 1. Orca 运行中切到「客户端接入」；<br>2. 退出 Orca 后选择槽位（`gemini`/`grok`/`kiro`）点击「一键配置 Orca」 | 1. Orca 运行中禁用直接写入并提示先退出或「复制命令」；<br>2. Orca 未运行时自动备份 `profile-state.db`，事务更新 `agentCmdOverrides`/`agentDefaultEnv`、递增 `revision` 并重算 SHA-256 `content_hash`，校验失败自动回滚备份 |
| E2E-12 | Zed / 其他客户端配置片段复制 | 切到「客户端接入」 | 点击「复制配置」按钮 | 剪贴板写入包含 `orca-slot-wrapper.sh` 与当前 `GEMINI_DESKTOP_PREFERRED_TOOL` 的标准 JSON 片段 |
