# ADR-0013: Homebrew 安装源复制命令后轮询磁盘版本自动关闭更新弹窗

- **状态**：Accepted
- **日期**：2027-01-01
- **关联提交**：`4ba27d8`
- **关联模块**：`tools/config-ui/internal/updater/brew_version.go`, `tools/config-ui/update_dialog.go`

## 背景

对于通过 Homebrew Cask 安装的用户，应用内更新弹窗不会直接替换 `.app`（避免破坏 Caskroom 状态，见 [ADR-0012](./0012-auto-install-app-replacement-and-fallback.md)），而是引导用户点击「复制升级命令」后前往终端执行 `brew upgrade --cask gemini-acp`。

当用户在终端完成 `brew upgrade` 后，旧版 `Gemini ACP.app` 进程内存中记录的仍是启动时的旧版本号，若更新弹窗继续停留在「已复制命令」态，会造成“明明已经升级完成、弹窗仍挂在桌面”的割裂体验。Owner 明确提出：点击复制命令后若检测到磁盘上已是最新版本，应直接自动关闭更新弹窗。

## 决策

1. **`brew_copied` 态启动有界后台轮询**：
   - Homebrew 场景下用户点击「复制升级命令」进入 `brew_copied` 态后，弹窗启动独立后台轮询协程：轮询间隔 **3 秒**，最长持续 **30 分钟**自动停止（避免用户复制后未执行升级导致无限耗电）。
   - 轮询通过 `updater.ReadInstalledVersionOnDisk` 读取磁盘上当前已安装版本（`Contents/Info.plist` 的 `CFBundleShortVersionString`；Homebrew 场景按 Caskroom / `/Applications/Gemini ACP.app` 规则定位实际已安装的 bundle）。
2. **版本一致即静默自动关闭（含点击瞬间即时关闭）**：
   - 每次轮询将磁盘版本号与线上 `latest` 做规范化比对（复用 `ShouldAutoCloseBrewDialog` 纯函数），一旦相等立即静默关闭更新弹窗，不额外弹出冗余通知；
   - 点击「复制升级命令」时同步立即检查一次：若用户此前已在终端提前跑完 `brew upgrade`，则在复制完成后即时自动关闭弹窗，无需等待下一轮询周期。
3. **生命周期清理与重开恢复**：
   - 用户在轮询期间手动点击「稍后」或关闭窗口时，立即取消 context 停止轮询并释放定时器；
   - 若用户之后重新打开同一目标版本的更新弹窗，保持 `brew_copied` 态并恢复磁盘版本轮询监测；
   - 非 Homebrew 安装源（DMG / auto-install）路径完全不触发此轮询逻辑。

## 权衡与后果

- **收益**：在主进程不重启的前提下，自动感知终端 `brew upgrade` 完成并静默收起更新弹窗，补齐了“先复制后终端升级”和“先终端升级再误点复制”两类边缘分支体验（经 Owner 确认保留）。
- **代价**：弹窗在 `brew_copied` 态停留在桌面时每 3 秒执行一次极轻量的本地 `Info.plist` 读取（上限 30 分钟且关窗即停），I/O 与电量开销可忽略。
