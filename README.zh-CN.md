# Gemini ACP（`gemini-desktop-acp`）

[English](./README.md) | **中文** | [官方网站](https://gemini-acp.rectcircle.cn/) | [开发者文档](./docs/development.md)

**Antigravity 用完，Gemini 继续。** 通过 **Orca** 等支持 ACP 协议的多 Agent 平台直接驱动 macOS 桌面端 **Gemini**，在一个工作台无缝续用你的 Gemini 额度。打开 **Gemini ACP**，按 4 步图形向导完成授权与接入；配置完成后即可完全退出，零后台常驻。

## 使用条件

- Apple Silicon Mac，macOS 15 或更新版本
- 已安装并登录本机 macOS `Gemini.app`

## 安装方式

### 方式一：Homebrew 安装（推荐）

```sh
brew tap rectcircle/gemini-desktop-acp https://github.com/rectcircle/gemini-desktop-acp
brew install --cask rectcircle/gemini-desktop-acp/gemini-acp
/usr/bin/xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"
```

升级到最新版本：

```sh
brew upgrade --cask rectcircle/gemini-desktop-acp/gemini-acp
/usr/bin/xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"
```

> **签名与安全说明**：维护者没有 Apple 开发者账号，当前发布包使用 ad-hoc 本地签名，未经 Apple 公证。最后一条命令显式调用 macOS 系统自带的 `/usr/bin/xattr`，仅移除 `Gemini ACP.app` 自身的下载隔离标记（quarantine）以绕过该应用的 Gatekeeper 首次拦截；**不会全局关闭 Gatekeeper，也不会自动授予辅助功能等任何系统权限**。Cask 固定版本与 SHA-256，但仍应仅在确认信任本仓库及发布产物后执行。

### 方式二：直接下载安装包（DMG）

1. 从 [GitHub Releases](https://github.com/rectcircle/gemini-desktop-acp/releases) 或 [官网下载页](https://gemini-acp.rectcircle.cn/#download) 下载 `GeminiACP-<版本>-macos-arm64.dmg`（同版本也提供 `.tar.gz` 归档）。
2. 双击打开 DMG，将 **Gemini ACP.app** 拖入 **Applications（应用程序）**。
3. 应用使用 ad-hoc 签名、DMG 未经 Apple 公证。确认信任发布产物后，按系统提示允许打开，或执行以下命令移除应用 quarantine：
   ```sh
   /usr/bin/xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"
   ```

### 方式三：自行审查源码并本地编译安装

如果不信任预编译包，**请勿移除 quarantine**。你可以自行阅读或让代码 Agent 审查 [源码仓库](https://github.com/rectcircle/gemini-desktop-acp)（重点检查 `Casks/gemini-acp.rb`、`native/ax_helper.swift`、`internal/ax` 与 `scripts/package-release.sh`），然后从选定的发布 tag 在本地编译并安装（需要 macOS 15+、Go 与 Xcode Command Line Tools）：

```sh
git clone https://github.com/rectcircle/gemini-desktop-acp.git
cd gemini-desktop-acp
git checkout "<选定的发布tag，例如 v0.1.0>"
go test ./...
(cd tools/config-ui && go test ./...)
make package VERSION=0.1.0
open bin/release/GeminiACP-0.1.0-macos-arm64.dmg
```

本地编译会重新生成可执行文件并进行本地 ad-hoc 签名，通常不会带有下载文件的 quarantine 隔离标记。

## 如何使用（4 步完成）

打开 **Gemini ACP**（`Gemini ACP.app`，支持简体中文与英文切换），在「快速设置」页自上而下完成 4 步：

1. **授予一次辅助功能权限**：点击「去授权」，将浮窗中的 `gemini-ax-helper` 拖入 **系统设置 → 隐私与安全性 → 辅助功能** 并打开开关。
2. **确认 Gemini 桌面端已启动**：自动检测本机 Gemini 是否在运行，未启动时点击「打开 Gemini」。
3. **按需启用内置本地工具**：阅读并确认风险提示后一键启用，在业务目录读写文件与执行命令不再反复弹目录授权。
4. **配置 Orca 接入并退出**：点击「复制命令」在 Orca 的 `Settings → Agents → Gemini → Command` 粘贴（零风险、无需重启），或使用带表结构安全预检与自动备份的「一键配置 Orca」；在「聊天测试」验证通路后，**即可完全退出 Gemini ACP**，日常由 Orca 按需拉起，零后台常驻。

## 日常使用说明

- **受控遮罩与一键暂停接管**：自动化执行时覆盖防误触保护层，随时可点「暂停接管」安全切回人工操作。
- **随时调整偏好**：需要更换默认模型、最大并发数（默认 `10`）或单轮超时（默认 `7200` 秒）时，重新打开 **Gemini ACP → 偏好设置** 保存即可。

## 支持与开源协议

自愿赞助用于开发、测试与基础设施，项目基于 [MIT License](./LICENSE) 保持免费开源：

- [爱发电](https://afdian.com/a/rectcircle)
- [Ko-fi](https://ko-fi.com/rectcircle)

## 开发者文档

架构分层、环境变量、命令行调试、发版打包流程与架构决策记录（ADR）请见 [docs/development.md](./docs/development.md) 与 [docs/adr/README.md](./docs/adr/README.md)。

## 免责声明

本项目为第三方独立开发工具，与 Google 及其 Gemini 产品无任何隶属、赞助或官方关联关系。Gemini 与 Google 为 Google LLC 的注册商标，此处仅用于指代本工具所交互的产品。
