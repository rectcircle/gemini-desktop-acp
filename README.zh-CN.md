# Gemini 桌面端接入助手（`gemini-desktop-acp`）

[English](./README.md) | **中文** | [开发者文档](./docs/development.md)

在 **Orca** 等 AI 编程客户端中直接使用你本机的 macOS **Gemini** 桌面端。打开 **Gemini 配置** 应用，按 4 步图形向导完成授权与接入；配置完成后即可完全退出配置工具，不常驻后台。

## 使用条件

- Apple Silicon Mac，macOS 15 或更新版本
- 已安装并登录本机 macOS `Gemini.app`

## 安装方式

### 方式一：下载安装包（推荐）

1. 从 [GitHub Releases](https://github.com/rectcircle/gemini-desktop-acp/releases) 下载 `GeminiACPConfig-<版本>-macos-arm64.dmg`。
2. 双击打开 DMG，将 **GeminiACPConfig.app** 拖入 **Applications（应用程序）**。
3. 当前发布包使用本地签名，未经 Apple 公证。若首次打开被系统拦截，请在确认信任后执行一次：
   ```sh
   /usr/bin/xattr -dr com.apple.quarantine /Applications/GeminiACPConfig.app
   ```

### 方式二：本地源码构建与打包

需要已安装 Go 与 Xcode Command Line Tools（`swiftc`）：

```sh
make install
make package VERSION=0.1.0
open bin/release/GeminiACPConfig-0.1.0-macos-arm64.dmg
```

## 如何使用（4 步完成）

打开 **Gemini 配置**（`GeminiACPConfig.app`，支持简体中文与英文切换），在「快速设置」页自上而下完成 4 步：

1. **授予一次辅助功能权限**：点击「去授权」，在 **系统设置 → 隐私与安全性 → 辅助功能** 中允许助手组件。
2. **确认 Gemini 桌面端已启动**：自动检测本机 Gemini 是否在运行，未启动时点击「打开 Gemini」。
3. **按需启用内置本地工具**：阅读并确认风险提示后一键启用，在业务目录读写文件与执行命令不再反复弹目录授权。
4. **一键接入 Orca 并退出**：点击一键接入，在「聊天测试」发一句确认通路正常，随后**即可完全退出 Gemini 配置**；日常由 Orca 按需拉起，零后台常驻。

## 日常使用说明

- **人工操作自动让权**：任务执行期间，若你主动点击或操作 Gemini 窗口，系统会自动暂停接管以免抢焦点；停止操作数秒后（或点击「恢复接管」）自动继续。
- **随时调整偏好**：需要更换默认模型、最大并发数（默认 `10`）或单轮超时（默认 `7200` 秒）时，重新打开 **Gemini 配置 → 偏好设置** 保存即可。

## 开发者文档

架构分层、环境变量、命令行调试、发版打包流程与架构决策记录（ADR）请见 [docs/development.md](./docs/development.md) 与 [docs/adr/README.md](./docs/adr/README.md)。

## 免责声明

本项目为第三方独立开发工具，与 Google 及其 Gemini 产品无任何隶属、赞助或官方关联关系。Gemini 与 Google 为 Google LLC 的注册商标，此处仅用于指代本工具所交互的产品。
