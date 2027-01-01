# ADR-0014: CFBundleVersion 单调 Build 号双轨与 `_meta` build 附加字段

- **状态**：Accepted
- **日期**：2027-01-01
- **关联提交**：`d792c23`
- **关联模块**：`scripts/resolve-version.sh`, `scripts/package-release.sh`, `scripts/sync-release-metadata.py`, `.github/workflows/release.yml`, `tools/config-ui/internal/updater/client.go`

## 背景

此前 `scripts/package-release.sh` 在未传入 `BUILD_NUMBER` 时将 `CFBundleVersion` 直接回退为营销版本号（如 `0.1.1-ucux.5`），与 macOS `CFBundleVersion`（内部构建号应为单调递增数字串）的惯例不符，也不利于在多轮同营销版测试包或历史发布之间区分具体构建提交。同时，官网 `_meta` 元数据缺少对应的 build 号记录。

参考 FnCPN 的 macOS 打包惯例，Owner 于 2027-01-01 拍板落地「营销版本（`CFBundleShortVersionString`）与内部构建号（`CFBundleVersion`）双轨」方案。

## 决策

1. **`CFBundleVersion` 独立自增双轨解析**：
   - 在 `scripts/resolve-version.sh` 统一实现 build 号解析，优先级为：`CF_BUNDLE_VERSION` > `BUILD_NUMBER` > `git -C <repo> rev-list --count HEAD` > 非 git 环境兜底 `"1"`；
   - 显式传入 `"0"` 或空字符串时视为未指定，自动回退到 `git rev-list --count HEAD`；显式传入非法非数字格式时立即 fail-fast 报错退出；
   - `scripts/package-release.sh` 与 `.github/workflows/release.yml`（`resolve` 阶段与 `publish` 阶段）统一复用该规则，保证本地打包与 CI 发布的 `CFBundleVersion` 口径完全一致。
2. **`_meta` 元数据新增纯附加（additive）`build` 字段**：
   - `scripts/sync-release-metadata.py sync` 新增 `--build` 参数与格式校验，在传入非空有效 build 号时将其透传写入 `website/_meta/releases/<ver>.json`、`website/_meta/latest.json`（稳定版）与 `website/_meta/index.json`，并纳入不可变发布指纹校验（防止篡改已发布版本的 build 号）；
   - 不传 `--build` 时省略该字段，保持对历史无 `build` 字段元数据（如 `0.1.0`）的完全兼容。
3. **更新判定维持营销版最新权威，不用 `build` 做版本门槛**：
   - Go 端 `updater.LatestPointer` 与 `updater.ReleaseMeta` 新增 `Build string \`json:"build,omitempty"\``，旧版客户端自动忽略未知 JSON 字段、新版客户端兼容读取无 `build` 的历史 JSON；
   - 更新检查继续严格遵循 [ADR-0010](./0010-update-check-ux-and-mygo-runtime-guardrails.md) §1 的 `current != latest` 营销版本比对，**不将 `build` 作为版本升级门槛**，`build` 仅用于构建标识、排障与元数据记录。

## 权衡与后果

- **收益**：`Info.plist` 符合 macOS 对 `CFBundleVersion` 单调数字构建号的要求，本地与 CI 产物构建号可复现、可按需通过环境变量注入覆盖，官网 `_meta` 完整记录 build 号且对旧版客户端零破坏。
- **代价**：`git rev-list --count HEAD` 要求 CI checkout 使用 `fetch-depth: 0`（`.github/workflows/release.yml` 已满足）；浅克隆或脱离 git 目录的源码包构建会兜底为 `"1"`（可通过 `BUILD_NUMBER` / `CF_BUNDLE_VERSION` 显式覆盖）。
