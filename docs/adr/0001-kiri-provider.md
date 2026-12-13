# ADR 0001: Kiri 作为首个 Provider

状态：接受为开发设计，实机验收待完成。日期：2026-12-13。

## 决策
独立 Go 项目；不 fork Kiri，不直接依赖未合并 PR #1314，也不依赖无法核实的 Kiri Box 网页能力。用 Docker Engine API adapter，通过管理员指定 Unix socket。Phase 0 通过真实行为探针后再锁定发行版及 Docker SDK 版本。Mac 容器共享 Kiri VM 内核，Linux 共享宿主内核，不能承诺敌对多租户安全。其他 Provider 在 P1/P2 另行评估，禁止隔离级别静默降级。

## 上游证据
Plan §1 锁定源码 `ffd5882f0a7c9eb0e76d5567b96db58cb4526e76`：
- [features](https://github.com/libracoder/kiri/blob/ffd5882f0a7c9eb0e76d5567b96db58cb4526e76/docs/features.md)
- [development](https://github.com/libracoder/kiri/blob/ffd5882f0a7c9eb0e76d5567b96db58cb4526e76/docs/development.md)
- [daemon/api.rs](https://github.com/libracoder/kiri/blob/ffd5882f0a7c9eb0e76d5567b96db58cb4526e76/crates/kiri/src/daemon/api.rs)
- [Issue #1186](https://github.com/libracoder/kiri/issues/1186)、[PR #1314](https://github.com/libracoder/kiri/pull/1314)（Plan 核对时未合并）

## 权衡
复用已有 API 减少耦合与 Rust 维护成本；代价是 Kiri 与 Docker SDK 行为可能不同，文件 helper、超时、资源限制必须验证。当前 identity probe 仅识别版本字段，不证明安全。SDK 与正式 release 尚未确定。若强制能力失败，不开放执行；修复或另立 ADR 后改用合适 Provider。
