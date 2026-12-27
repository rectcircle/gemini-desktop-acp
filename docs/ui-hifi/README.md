# 方案 B 高保真生产参照稿（Gemini 桌面配置工具）

本目录交付基于 **方案 B（macOS 系统设置侧边栏分栏，840×590）** 深化后的单文件高保真交互稿 `proposal-b-hifi.html`，内置完整 Design Tokens、4 套可一键切换的视觉主题、模拟 macOS 桌面窗口与全部 7 项核心交互，可直接作为 Phase 1 前端/WKWebView 实现的 1:1 参照基准。

## v2 重做变更说明（按 Owner UI 偏好清单）

原 v1 稿已备份至 `docs/ui-hifi/proposal-b-hifi-v1.bak.html`，当前 `proposal-b-hifi.html` 按 Owner UI 偏好全面精简重做：

1. **极简文案红线**：砍掉所有长解释、多余副标题与重复标签（可见 HTML 文本节点 `160 → 108`，减少 52 处 / -32.5%；可见字符数 `2,649 → 832`，净削减 1,817 字符 / -68.6%）。辅助功能 3 步引导压缩为每步一行字；免责声明保留文件/系统/隐私 3 项必要风险提示并压缩至最短可懂。
2. **零术语**：全面清除界面可见文案中的协议与内部黑话（`ACP`、`AX`、`TCC`、`MCP`、`profile-state.db`、`SQLite WAL`、`SQLITE_BUSY`、`Wrapper`、`Hub Dir`、`State Dir`、`PID`、`GEMINI_DESKTOP_*`、`AXIsProcessTrusted`、`D6/D7/D8`、`Phase 0.5` 等），统一改用用户自然语言（14 项设置的环境变量名仅保留在 `title` 悬停提示中，不污染界面）。
3. **零 Emoji**：全部 25 处图标均为内联 SVG，经校验 0 Emoji。
4. **视觉严格对齐**：统一控件高度（`28px` 按钮/输入框/下拉/分段控件）、统一行高（`min-height: 44px`）、统一偏好设置右侧控件列宽（文本 `224px`、下拉 `176px`、数字 `84px`）与 SVG 基线对齐。
5. **视觉层级分明**：建立 3 级按钮权重——主操作实心强调色（`一键启用`、`一键配置 Orca`、`打开系统设置`、`保存更改`、`确认启用`）、次要操作浅描边（`在访达中显示`、`复制命令`、`重新检查`）、低权重弱化纯文字（`恢复默认`、`复制路径`、`高级设置折叠`、`取消`、`模拟切换/失败`、`退出`），避免同权重堆叠。
6. **功能零删减**：完整保留 4 套主题切换、7 项核心交互功能、模拟 macOS 桌面窗口与全部 URL 快捷跳转参数。

## 预览与截图说明

- **查看方式**：Owner 直接用浏览器双击打开 `docs/ui-hifi/proposal-b-hifi.html` 查看并交互体验（纯离线单文件 HTML，零外部依赖、零 Emoji、25 处图标全部采用内联 SVG）。
- **静态截图说明**：本地无头 Chrome 启动受当前 macOS 执行沙盒限制（`sandbox_extension_issue_file_to_process: Operation not permitted`），本次跳过静态截图，`screenshots/` 目录留空；**请 Owner 直接打开 HTML 查看**。
- **快捷状态跳转参数**（在浏览器地址栏追加即可直达指定主题与交互态）：
  - 切换主题：`?theme=aqua-light` / `obsidian-dark` / `vibrancy-glass` / `nordic-slate`
  - 切换页面：`&pane=overview` / `ax` / `config` / `clients`
  - 预设状态：`&preset=init`（待授权初始态） / `&preset=ready`（全部就绪态）
  - 特殊交互态：`&adv=1`（展开 8 项高级参数）、`&modal=mcp`（打开免责声明模态框）、`&mcpflow=fallback`（AX 超时降级手动导入卡片）、`&orca=running`（Orca 运行中降级态）、`&orca=fail`（写入失败回滚态）

## 4 套主题清单与差异

页面顶部工具栏提供 4 套主题一键切换（均完整适配卡片、表单、徽标、代码区、模态框与状态点）：

| 主题 ID | 中文名 | 视觉与材质定位 | 主色与导航激活态 | 适用场景 |
| :--- | :--- | :--- | :--- | :--- |
| `aqua-light` | **晴空浅色**（默认） | macOS Sequoia/Tahoe 原生浅色材质（`#f5f5f7` 窗体 + `#ffffff` 卡片 + `24px` 侧栏毛玻璃） | 苹果系统蓝 `#007aff`，实心胶囊激活态 | 贴合 macOS 默认浅色模式，稳妥首选 |
| `obsidian-dark` | **曜石深色** | macOS 原生暗黑模式（`#1c1c1e` 窗体 + `#262629` 卡片 + 高对比度语义色） | 亮蓝 `#0a84ff`，实心胶囊激活态 | 夜间/深色桌面环境，建议与浅色构成自动跟随双态 |
| `vibrancy-glass` | **液态毛玻璃** | 极光景深 + 高透毛玻璃（`32px` 模糊、`16px` 大圆角、高光描边） | 靛蓝渐变 `#4f46e5 → #2563eb`，渐变胶囊激活态 | 追求更现代、通透的 macOS Tahoe 液态玻璃质感 |
| `nordic-slate` | **暖瓷翠影** | 暖白陶土哑光（`#f6f4ef` 窗体 + `#edeae2` 侧栏，无模糊、`8px` 利落圆角） | 翡翠青 `#0f766e`，浅底 + 左侧色条激活态 | 偏好低刺激暖色调、克制建筑感的专业工具风 |

## 7 项核心交互全覆盖自查

| # | 核心需求 | `proposal-b-hifi.html` 对应实现 | 状态 |
| :--- | :--- | :--- | :--- |
| 1 | **14 项环境变量配置（6 基础 + 8 折叠高级项）** | 「运行参数配置」页（`#pane-config`），完整覆盖全部 14 个 `GEMINI_DESKTOP_*` 变量，含高级项折叠区与未保存状态提示 | 已覆盖 |
| 2 | **无障碍权限申请辅助（定位/打开/Finder/拖拽/三态轮询）** | 「辅助功能与 MCP」页（`#pane-ax`），含路径展示、双栏拖拽示意 SVG、打开系统设置/Finder/复查三态轮询条 | 已覆盖 |
| 3 | **一键配置 Orca（备份/运行中降级/失败回滚）** | 「Orca / ACP 接入」页（`#pane-clients`），含自动备份提示、Orca 运行中切换降级复制模式、模拟写入失败自动回滚演示 | 已覆盖 |
| 4 | **免授权 MCP 强制免责声明（勾选解锁）** | `#mcpModal` 模态框，默认禁用确认按钮、勾选解锁；**已采用方案文档第 5.6 节正式定稿文案，无待定标注** | 已覆盖（D7 已定稿） |
| 5 | **内置 Go MCP 一键启用（路径 A CLI + 路径 B AX 进度/超时降级）** | `#pane-ax` 内置 Go MCP 卡片与 `#mcpFlow`，支持逐步进度演示、「模拟 AX 超时降级」开关切换手动导入卡片、启用后自动回填 `GEMINI_DESKTOP_PREFERRED_TOOL=@gemini-local-mcp` | 已覆盖（D8 已定稿） |
| 6 | **权限与配置状态检查（7 项体检矩阵）** | 「状态总览」页（`#pane-overview`），顶部 KPI 卡片 + 7 项诊断清单 + 侧边栏实时红/黄/绿状态点 + 「待授权 / 已就绪」预设切换 | 已覆盖 |
| 7 | **用完即走定位（完成/退出 + 非常驻提示）** | 模拟 macOS 桌面窗口交通灯与侧边栏底部「用完即走」退出入口，提示关闭窗口即完全退出、不驻留菜单栏或后台 | 已覆盖 |

## 待 Owner 定稿项

### 已定稿项（本次已同步落盘）
- **D1（布局方向）**：已锁定方案 B（macOS 系统设置侧边栏型）。
- **D7（免责声明文案）**：已按 `docs/config-ui-design.md` 第 5.6 节建议稿定稿，高保真稿、三版 Demo 及方案文档均已移除待定标注。
- **D8（免授权 MCP 选型）**：已裁决采用内置自研极简 Go MCP（`gemini-desktop-acp mcp-serve`，6 工具集合）。

### 待 Owner 拍板项（进入 Phase 1 编码前确认）
1. **高保真视觉主题定版**：从上述 4 套主题中拍板默认主题，以及是否支持跟随系统自动切换浅/深色（推荐：`aqua-light` + `obsidian-dark` 跟随系统，或选用 `vibrancy-glass` / `nordic-slate` 作为主风格）。
2. **D2（配置落盘方式）**：推荐统一 `config.json`（CLI 与各 ACP 客户端共享，环境变量可覆盖）。
3. **D3（一键配置 Orca 策略）**：推荐「Orca 退出时备份写入 `profile-state.db`，运行中自动降级为一键复制 + 引导」。
4. **D4（MyGo 渲染模式）**：推荐 WKWebView 直接复用本高保真 HTML/CSS/JS。
5. **D5（模块组织方式）**：推荐独立子模块 `tools/config-ui/go.mod`，保持主程序纯 Go stdlib 零依赖。
6. **D6（`GEMINI_DESKTOP_MODEL` 默认值）**：确认统一为 `gemini-4-neon` 还是 `gemini-auto`。
