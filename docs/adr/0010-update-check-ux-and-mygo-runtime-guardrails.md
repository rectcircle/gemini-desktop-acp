# ADR-0010: 更新检查 UX、并发竞速下载与 MyGo 运行时护栏

- **状态**：Accepted
- **日期**：2026-12-31
- **关联分支**：`rectcircle/update-check-ux`
- **关联模块**：`tools/config-ui/internal/updater`, `tools/config-ui/internal/cfgstore/ax_helper_sync.go`, `tools/config-ui/update_dialog.go`, `tools/config-ui/update_dialog_flush_darwin.go`, `tools/config-ui/main.go`, `tools/config-ui/frontend/index.html`

## 背景

在 `update-check-ux` 阶段演进桌面端更新体验过程中，围绕版本判定、社区代理下载、原生更新弹窗、ad-hoc 签名下的 TCC 授权与 MyGo 运行时稳定性集中暴露出多类架构与真机工程问题：
1. 仅按 SemVer `latest > current` 判定更新时，若线上紧急回滚版本，已升级用户无法通过更新入口回退；
2. 国内网络环境下社区代理质量波动大，顺序轮询在慢源上长期阻塞且无法中途取消；
3. ad-hoc 签名每次构建 `cdhash` 变化，既影响 `.app` 原地替换边界，也导致内嵌 `gemini-ax-helper` 升级后反复触发 macOS 辅助功能重新授权；
4. 真机实测先后踩中两类底层 MyGo 并发/渲染陷阱：启动窗口 reveal 的 AB-BA 死锁，以及原生 UI 窗口在遮挡态下 `windowHost.holds()` 跳过帧导致切语与状态跃迁停格；此外前端 i18n 的 `||` 回退链会误把有意配置的空字符串当作缺失键。

## 决策

### 1. 更新检查以官网 `_meta/latest.json` 为准、不做 SemVer 门槛
- `internal/updater` 以官网 `_meta/latest.json` 返回的 `latest` 版本为唯一权威真相源：只要非 dev 构建且规范化后的 `current != latest` 即视为有可用更新（支持线上回滚降级），不再做 `latest > current` 的 SemVer 大小门槛拦截。

### 2. 下载策略：全候选并发竞速（3s 窗口）+ SHA-256 失败回退 + 下载中可取消
- 放弃顺序轮询代理，改为对去重后的全部候选源（社区代理 + GitHub 直连）并发发起下载，每流写入独立临时 `.part` 文件；
- 3 秒竞速窗口结束后保留已接收字节最多的胜出流并立即取消其余候选流（同时清理落选 `.part`）；
- 胜出流完成后做本地 SHA-256 校验，仅校验通过才原子 `os.Rename` 落盘为最终 DMG；若胜出流中途失败或 SHA-256 校验不匹配，自动回退尝试剩余候选源；
- `downloading` / `verifying` 阶段支持随时取消：弹窗底部「忽略此版本 / 稍后」切换为单枚「取消」按钮，触发 `context.CancelFunc` 中止在途请求、清理全部 `.part` 临时文件并恢复可交互态（不关闭弹窗）。

### 3. 原生 MyGo UI 更新弹窗 + 无证书前提不自动替换 `.app`
> **修订注记（2027-01-01）**：本节「不自动替换 `.app`」决策已被 [ADR-0012](./0012-auto-install-app-replacement-and-fallback.md) 取代（Owner 2027-01-01 拍板落地 brew 式自动原地安装与异常回退）；原生 MyGo UI 更新弹窗架构决策继续有效。

- 更新详情弹窗采用独立的 MyGo 原生 `ui.View` 窗口（零 WebView），以 `Parent: mainWin` 非模态子窗形式承载版本对比、双语更新说明、下载进度条与操作按钮；
- 在无 Apple Developer ID 证书（ad-hoc 签名）前提下，本阶段坚持**不自动替换 `.app`**，下载并 SHA-256 校验通过后由用户手动点击「打开安装包」挂载 DMG 拖拽安装；Homebrew Cask 安装源则展示并一键复制 `brew upgrade --cask gemini-acp` 命令。

### 4. `gemini-ax-helper` 辅助功能 TCC 解耦（固定路径副本 + 内部版本号复用）
- 在 `tools/config-ui/internal/cfgstore/ax_helper_sync.go` 与 `native/ax_helper.swift` 引入单调递增的 `AX_HELPER_INTERNAL_VERSION`；
- 首次启动将 bundle 内 `gemini-ax-helper` 原子拷贝到固定用户目录 `~/.local/share/gemini-desktop-acp/gemini-ax-helper`，并写入 `.version` sidecar；
- 后续 app 升级时，若新 bundle 内 helper 的 `AX_HELPER_INTERNAL_VERSION` 与已安装副本一致，则**原样复用旧副本不覆盖**，保持二进制 `cdhash` 不变，避免用户每次更新重复授予 macOS Accessibility 权限；仅在 helper 协议/行为变更并显式递增内部版本号时才替换副本并触发重授权提示。

### 5. 启动卡死死线：禁止用 `sync.Once` 包裹 `win.Show()`
- **根因**：`OnReadyToShow` 在 AppKit 主线程回调，而兜底定时器在 `time.AfterFunc` 后台 goroutine 执行；若两者共用 `sync.Once` 包裹 `win.Show()` / `win.IsDestroyed()`，定时器抢到 `sync.Once` 内部互斥锁后进入 `mygo.onMain` 等待主线程，而主线程恰好在 `OnReadyToShow` 中等待同一把 `sync.Once` 锁，形成经典 **AB-BA 死锁**导致启动永久卡死。
- **决策**：在 `tools/config-ui/main.go` 落地 `newLockFreeRevealOnce`，用 `atomic.Bool.CompareAndSwap(false, true)` + `atomic.Pointer[time.Timer]` 实现完全无锁的一次性 reveal，严禁在跨主线程调用的 MyGo API 外层持有 `sync.Mutex` / `sync.Once`。

### 6. MyGo 原生 UI 渲染与前端 i18n 护栏
- **MyGo 遮挡态停格修复**：`mygo` 的 `windowHost.holds()` 在 `!inputDue && !inFrame && occluded()` 时会跳过 `e.frame()`，导致弹窗被遮挡或后台自动化操作期间，非直接点击触发的信号更新（如主窗切语 `SetLocale`、下载完成/失败/cached-verified 回调）仅更新了 AppKit 窗口标题，正文像素与 macOS Accessibility 树均停格且 `e.asked` 滞留。
  - 决策：`update_dialog.go` 改为在 `w.Update` 主线程回调内实时读取最新状态并原子写入全部信号（消除乱序快照覆盖，同时补齐 pre-mount 与 cached-verified 重开跃迁）；在 `update_dialog_flush_darwin.go` 通过零 CGO `purego/objc` 在遮挡态向 `MyGoSurfaceView` 发送无害 `mouseExited:`（置 `inputDue=true` 放行单帧、不抢焦点）并触发 `updateLayer`，可见态调用 `setNeedsDisplay:YES` 兜底恢复休眠/遮挡滞留；配合 `ui.NewTester` 切语与状态跃迁渲染矩阵单测护栏。
- **前端 i18n `t()` 判空**：`tools/config-ui/frontend/index.html` 中 `t(key, fallback)` 必须使用 `Object.prototype.hasOwnProperty.call(dict, key) && typeof dict[key] === 'string'` 判断键存在性，禁止使用 `dict[key] || I18N.zh[key] || fallback`，防止有意配置为空字符串 `""` 的文案被 `||` 链路错误穿透到中文或 fallback 文本。

## 权衡与后果

- **收益**：支持版本回滚、显著缩短慢代理环境下的下载耗时并可随时取消、跨版本免去 `ax-helper` 重复授辅助功能权限、根治启动死锁与弹窗遮挡停格两类高隐蔽性真机缺陷。
- **边界与后续**：无证书前提下的自动原地安装与缓存目录迁移已落地并记录于 [ADR-0012](./0012-auto-install-app-replacement-and-fallback.md)；Homebrew 复制命令后自动关闭与 Build number 双轨决策见 [ADR-0013](./0013-brew-copied-disk-version-poll-auto-close.md) 与 [ADR-0014](./0014-dual-track-build-number-and-meta-build-field.md)。
