# Agent 开发约定

先读 docs/PLAN.md、docs/DEVELOPMENT.md、docs/BACKLOG.md、docs/CONTRIBUTING.md 与 docs/ISSUE_MAP.md；以 GitHub Issue 的当前 Plan 与验收条件为每次工作范围。

- 开工前检查最新 main、依赖 Issue 与现有 PR；没有 Issue 先建 Issue。
- 每次只实现一个主 Issue，在 Issue 中写可复核 Plan，再从 main 建 issue/<number>-<slug> 分支。
- 不直接推送 main、不绕过 CI、不自行合并。通过 PR 交付，说明命令、真实结果、风险及未完成项。
- 全部验收满足才能用 Closes #N；部分实现用 Refs #N。实际验收状态须与 BACKLOG 一致。
- G0～G5 不得绕过。真实 Kiri 未验证时不开放任意代码执行，不将模拟测试视为实机测试，不降低隔离策略。
- 保留 R20 PLAN 基线；改变技术决策需 ADR。禁止提交敏感数据或未经授权的生产访问。
