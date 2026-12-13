# 贡献与提交规范

先读 PLAN、DEVELOPMENT、BACKLOG 及 ADR。每个 PR 绑定任务编号，附变更范围、测试结果及安全影响。不得提交真实 token、生产数据或未审批镜像。未经批准不得引入宿主 socket 透传、特权或安全降级。CI 仅测试骨架，不代表真实 Kiri 安全验证。依赖、Go 和 Kiri 版本正式锁定由 Phase 0 完成。项目许可证尚未由所有者指定；不要把上游 Apache-2.0 自动视为本项目许可证，当前未复制上游代码。

## Issue 驱动开发（DEV-01）

自 v0.0.3-dev 起，新任务执行 Issue → Plan → 独立分支 → PR → CI/Review → Merge → 验收。历史提交保留；功能开发禁止直接推送 main。详见 [Issue 映射表](ISSUE_MAP.md)。

1. **选任务**：先读取 PLAN、BACKLOG、ADR、当前 main、现有 Issue/PR，确认依赖已完成且没有重复开发。G0～G5 不可跨越。
2. **Issue Plan**：在 Issue 中记录现状/基线 SHA、目标、范围与非目标、依赖、拟修改模块、实现步骤、测试计划、风险与回退、验收条件；开工前更新 Plan。大任务拆成独立可审查的 Issue，子任务用链接追踪。
3. **分支**：从最新 main 创建 `issue/<number>-<slug>`，一条分支对应一个主 Issue。依赖未合并不在该分支混入其他任务；如需改变依赖，先更新 Issue。
4. **开发**：小步提交，格式 `feat: ... (#N)` / `fix: ... (#N)` / `docs: ... (#N)`。安全限制不能降级，保持未通过门禁的接口关闭。
5. **验证**：Go 变更执行 make check、make build 及相关单元/集成测试；文档变更验证路径、引用、模板及内容。记录准确命令、结果、未运行原因，不能用模拟结果冒充真实 Kiri 测试。
6. **PR**：目标 main，使用 PR 模板。未完成可开 draft。只有该 PR 合并即满足全部 Issue 验收条件时用 `Closes #N`；部分交付、实机未验收用 `Refs #N`，Issue 保持开放。每个 PR 只覆盖一个主 Issue。
7. **Review/Merge**：检查实际 CI 结果、变更范围、风险和依赖，仓库维护者审查合并。不要自动合并、绕过失败检查或 force-push main；如分支冲突，更新基线后重测。没有真实节点时实机门禁继续阻塞。
8. **验收**：合并后核对 main SHA、Issue 状态、验收证据及 BACKLOG；必要时补充 PR/Issue 评论。只有已验收任务才能打勾。不得关闭 G0 等门禁 Issue 来解除阻塞。

### 状态定义

| 状态 | 证据 |
|---|---|
| Planned | Issue 已建立，包含独立 Plan 和验收 |
| Blocked | 依赖、环境或安全门禁未满足，在 Issue 记录原因 |
| In progress | Issue Plan 已更新、独立分支开发 |
| In review | 关联 PR 已创建，CI 与审查待完成 |
| Delivered | PR 已合并，但实机或其他验收可能仍未完成 |
| Done | 所有验收通过，Issue 关闭且 BACKLOG 对应项可更新 |

当前不修改仓库保护设置；若所有者需要强制执行，可在 GitHub 配置 main ruleset、必需 CI 与 PR 审查。本文为仓库工作约定，不声称已经启用技术强制策略。
