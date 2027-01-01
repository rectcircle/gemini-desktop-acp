# ADR-0011: AD HOC 签名下的 Homebrew Cask 去隔离标记与源码自行编译指引

- **状态**：Accepted
- **日期**：2026-12-31
- **关联提交**：`ad4ae8d` / `c2ac215`（PR #2）
- **关联模块**：`Casks/gemini-acp.rb`, `README.md`, `website/`

## 背景

项目维护者当前没有 Apple Developer 账号，因此发版产物（`Gemini ACP.app` 及内嵌 `gemini-desktop-acp`、`gemini-ax-helper`）统一采用 **AD HOC 签名**（`codesign --force --deep --sign -`），未经 Apple 公证（Notarization）。

用户通过 Homebrew Cask 安装未公证应用时，macOS Gatekeeper 会为下载落盘的 `.app` 附加 `com.apple.quarantine` 扩展属性，导致首次打开出现“无法验证开发者 / 已损坏”拦截；而若在 Cask `postflight` 中静默执行 `xattr` 清除隔离属性，既违背安全最小惊讶原则，也剥夺了用户对预编译产物显式表态信任的权利。

## 决策

参考社区同类未公证开源 macOS 应用（ACU / FnCPN）惯例，采用「**显式告知 + 用户手动单应用去隔离 + 源码自行编译替代路径**」三件套方案，并同步覆盖 Cask、README 与官网：

1. **Cask 保持 `caveats` 显式提示，不静默 `postflight` 去隔离**：
   - 在 `Casks/gemini-acp.rb` 的 `caveats` 中如实声明本应用为 AD HOC 签名且未经 Apple 公证（无 Apple Developer 账号）；
   - 仅当用户信任本 tap 与预编译产物时，由用户主动执行单应用去隔离命令：
     ```bash
     /usr/bin/xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"
     ```
   - 明确声明该命令**仅作用于 `Gemini ACP.app` 单个应用**，无需也不建议全局关闭 Gatekeeper（`spctl --master-disable`）。
2. **配套「不信任预编译包可自行读源码、编译、安装」指引**：
   - 在 `Casks/gemini-acp.rb` `caveats`、`README.md`（中英双语）与官网（`website/index.html`、`website/app.js`、`website/styles.css`）同步补充安全说明与源码本地编译安装路径；
   - 告知用户：若不信任预编译包，请勿移除隔离属性，可直接审阅 GitHub 仓库源码并在本地自行编译安装。
3. **README 与官网安装命令框三步对齐**：
   - 将 Homebrew 安装命令框统一更新为三步：`brew tap` + `brew install --cask` + `xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"`，同时在升级命令与中英双语 FAQ 中同步说明。

## 权衡与后果

- **收益**：在无开发者证书前提下兼顾可用性与透明度——既让信任仓库的 brew 用户能够一步排除 Gatekeeper 拦截，又为对预编译包持谨慎态度的用户提供完整可审计的源码自编译替代方案，避免静默绕过系统安全机制带来的信任风险。
- **代价**：通过 Homebrew 首次安装或升级时，用户需手动执行一次针对 `Gemini ACP.app` 的 `xattr -dr com.apple.quarantine` 命令。

## Addendum（2027-01-01）：Cask `depends_on macos:` 弃用语法修复

- **变更**：将 `Casks/gemini-acp.rb` 第 11 行由 `depends_on macos: ">= :sequoia"` 修复为 `depends_on macos: :sequoia`（关联提交 `d792c23`），消除新版 Homebrew 对字符串比较格式 `">= :sequoia"` 的弃用警告。
- **Tap 同步机制**：本项目采用 in-repo tap（`brew tap rectcircle/gemini-desktop-acp https://github.com/rectcircle/gemini-desktop-acp`），无独立 `homebrew-*` 仓库；该修复合入 `main` 后用户侧 `brew update` 即自动生效。
