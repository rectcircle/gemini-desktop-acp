# ADR-0012: 无证书前提下的 brew 式自动原地安装（auto-install）与异常回退

- **状态**：Accepted（取代 [ADR-0010](./0010-update-check-ux-and-mygo-runtime-guardrails.md) §3「不自动替换 `.app`」决策）
- **日期**：2027-01-01
- **关联提交**：`3937b3d`
- **关联模块**：`tools/config-ui/internal/updater/self_install.go`, `tools/config-ui/internal/updater/self_install_darwin.go`, `tools/config-ui/internal/updater/updater.go`, `tools/config-ui/update_service.go`, `tools/config-ui/update_dialog.go`

## 背景

在 [ADR-0010](./0010-update-check-ux-and-mygo-runtime-guardrails.md) 阶段，因应用采用 AD HOC 签名（每版 `cdhash` 变化），暂保守采用「校验通过后手动打开 DMG 拖拽安装」。随后针对主 `.app` 本体与子进程完成了 macOS TCC 授权依赖全链路审计：

1. 辅助功能（Accessibility）权限完全绑定在 `gemini-ax-helper` 独立二进制上，已通过 [ADR-0010](./0010-update-check-ux-and-mygo-runtime-guardrails.md) §4 的固定路径副本 + `AX_HELPER_INTERNAL_VERSION` 复用解耦，主 `.app` 替换不改变 helper `cdhash`；
2. 主 `Gemini ACP.app` 进程自身无强 TCC 依赖，原唯一可能随签名变化重复弹窗的授权项是读写 `~/Downloads` 触发的 Files & Folders 权限；
3. 下载器落地产物不附加 `com.apple.quarantine` 隔离属性，无 Gatekeeper 拦截问题；运行中替换可通过「先退出旧进程、再由独立 detached 进程原子替换并重启」安全完成。

基于上述结论，Owner 于 2027-01-01 拍板落地 brew 式自动原地安装，替代原先「下载校验后仍需手动打开 DMG 拖拽」的体验。

## 决策

1. **下载缓存迁至应用专属数据目录**：
   - 将更新下载产物与 `.part` 临时目录从 `~/Downloads` 迁移至 `~/.local/share/gemini-desktop-acp/updates/`（`cfgstore.ShareDir()/updates`），彻底消除主 `.app` ad-hoc 换签名后反复触发 `Files & Folders` TCC 弹窗的风险。
2. **五重自动替换准入门禁（`CanAutoReplaceApp`）**：
   - 仅当同时满足以下条件时启用自动安装，否则自动降级为原有「打开安装包（DMG）」或 Homebrew 升级路径：
     - 非 Homebrew Cask 管理安装（`InstallSource != homebrew`）；
     - 不在 Gatekeeper 随机化路径（`/AppTranslocation/`）；
     - 不在只读挂载卷（`/Volumes/`）；
     - 不在废纸篓（`/.Trash/`）；
     - 目标 `.app` 及其父目录均具备写权限。
3. **显式单击触发「重启并安装」，禁止静默杀进程**：
   - 下载并 SHA-256 校验通过后，弹窗主按钮展示「重启并安装 / Restart & Install」（零 Emoji）；
   - 用户单击后，主进程先拉起独立 detached swap 脚本（macOS 通过 `responsibility_spawnattrs_setdisclaim` + `Setsid` 脱离主 app 责任链，降低 macOS 13+ `App Management` TCC 拦截概率），随后主进程主动优雅关闭各窗口并退出。
4. **detached swap 原子备份替换、失败回滚与 DMG 回退**：
   - swap 脚本依次执行：等待旧 PID 退出 → 只读挂载 DMG → `ditto` 拷出至同目录临时 staging → 校验 `Contents/Info.plist` 与 `Contents/MacOS/GeminiACP` 完整性 → 原子 `mv` 将旧 `.app` 移至同目录 backup 并迁入新 `.app` → 清理 staging 与 backup → `lsregister -f` 重注册 → `open -n` 重启新版本；
   - 任一步骤失败（含 `App Management` 拒绝返回 `EPERM` 或 DMG 校验不完整）时，自动将 backup 原样回滚恢复为旧 `.app`，并调用 `/usr/bin/open <dmg>` 回退到手动 DMG 安装流程；全链路事件记录至 `updater.log`。

## 权衡与后果

- **收益**：DMG 安装用户从「打开 DMG → 拖拽覆盖 → 手动重启」简化为单次点击「重启并安装」，体验接近原生自动更新；同时保留 `gemini-ax-helper` 辅助功能免重授权与完整的失败回滚/DMG 兜底。
- **代价与边界**：在 macOS 13+ 开启严格 `App Management` 策略且用户拒绝权限、或目标安装目录只读时，仍会自动回退到打开 DMG 手动安装；Homebrew Cask 安装源保持走 `brew upgrade --cask gemini-acp` 流程以避免与 Caskroom 元数据状态漂移。
