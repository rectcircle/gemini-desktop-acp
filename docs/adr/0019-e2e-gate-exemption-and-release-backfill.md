# ADR-0019: E2E 门禁豁免口径——先 commit、发版前补真实 GUI E2E

- **状态**：Accepted（Owner 拍板 2027-01-01 23:40 / 2027-01-02 00:5x）
- **关联提交**：`3de2b8d`（串扰修复）、`0b55dc2`（批次 1）
- **关联模块**：流程决策（不涉代码）

## 背景

SOUL 门禁要求「E2E 未全绿的代码不允许提交」。本批修复中，依赖**真实 Orca 多会话 + 真实 Gemini.app GUI 并发**的 7 项 case（E2E-01~06 串扰真实 GUI 重跑、B1-03 前台遮罩 `veilWin`/`veilPillWin`）在 headless 后台执行环境下无法安全构造：本机唯一 Gemini 实例是用户正在使用的 Veneer 克隆版，生产 daemon 与其绑定；任何并发构造都会争抢同一窗口/AX 树、抢焦点、消耗真实配额。

## 决策（豁免口径）

1. **代码路径覆盖先行**：7 项 BLOCKED 的全部逻辑路径以 wire 级等价场景覆盖并全绿（真实 `gemini-desktop-acp` 二进制 + 真实 runner/driver/ACP/MCP 代码路径，仅 Swift AX helper 层按真实 NDJSON RPC 协议以 `axstub` 模拟；E2E-07/08 另有真实多进程 headless E2E 与修复前对照敏感性验证）。单测（含 `-race`）+ `go vet` + build 全绿作为提交基线。
2. **先 commit、发版前补测**：Owner 豁免上述 7 项先行提交；**发版（PR 合并后的版本发布）前必须完成真实 GUI 复核**，未复核不得发版。复核条件与步骤固化在人工验收剧本（`requirements/gemini-acp-0.2.0/acceptance-playbook.md`）：一次性 Veneer 克隆 + 生产 daemon 暂停窗口，或专用空闲机器/独立测试账号 + 可牺牲 daemon 实例。
3. **不造假、不变通**：执行环境不满足的 case 一律如实标 BLOCKED 并记录缺失条件与移交清单，禁止用等价场景冒充真实 GUI 结果；等价证据只作为代码路径覆盖的次级证据。
4. **红线不变**：豁免仅针对「真实 GUI 并发 case 的执行时机」，不放松「不抢 GUI 焦点、不 kill/重启生产 daemon、测试用 Veneer 克隆」的执行约束；复核时由 Owner（或获授权者）在独占环境执行。

## 权衡与后果

- **风险**：真实 AX 树结构差异、窗口焦点时序、渲染延迟、Swift overlay 层在 wire 级等价中不覆盖——此风险由发版前补测闭环，且补测项已全部列入验收剧本与 Pre-PR 总检报告的发版阻塞清单。
- **收益**：修复不被独占环境条件无限期阻塞；缺陷敏感性与修复有效性已由对照实验（修复前二进制可复现、修复版消失）背书。