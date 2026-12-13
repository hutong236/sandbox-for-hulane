# Issue 任务映射

基线：v0.0.3-dev / 986ad23。原始 R20 PLAN 不变，[BACKLOG](BACKLOG.md) 是总体路线，GitHub Issue 是独立实施与验收的工作项。此表初始建立时全部 Issue 开放；实时状态以 Issue/PR 为准。不要将创建 Issue 当作功能交付。

| Issue | 工作项 |
|---|---|
| [#1](https://github.com/hutong236/sandbox-for-hulane/issues/1) | [DEV-01] 建立 Issue → Plan → PR 开发规范 |
| [#2](https://github.com/hutong236/sandbox-for-hulane/issues/2) | [P0-R3-01] Go File Helper 原型与安全测试 |
| [#3](https://github.com/hutong236/sandbox-for-hulane/issues/3) | [P0-R3-02] Go Sandbox Init 进程监管原型 |
| [#4](https://github.com/hutong236/sandbox-for-hulane/issues/4) | [P0-R3-03] POC 执行意图持久化与崩溃恢复 |
| [#5](https://github.com/hutong236/sandbox-for-hulane/issues/5) | [P0-R3-04] 内存与 Swap 行为验证方案及探针 |
| [#6](https://github.com/hutong236/sandbox-for-hulane/issues/6) | [P0-R3-05] 宿主机网络、文件及 Socket 隔离验收 |
| [#7](https://github.com/hutong236/sandbox-for-hulane/issues/7) | [P0-R3-06] 结构化 POC 验收证据与门禁校验 |
| [#8](https://github.com/hutong236/sandbox-for-hulane/issues/8) | [P0-01] 固定 Kiri 发行版、镜像与 SDK 依赖基线 |
| [#9](https://github.com/hutong236/sandbox-for-hulane/issues/9) | [P0-R3-07] macOS/Linux 实机 POC 与 G0 签核 |
| [#10](https://github.com/hutong236/sandbox-for-hulane/issues/10) | [P1-01] Domain DTO、错误契约与状态机 |
| [#11](https://github.com/hutong236/sandbox-for-hulane/issues/11) | [P1-02] 实现 Kiri Provider 与固定 Profile |
| [#12](https://github.com/hutong236/sandbox-for-hulane/issues/12) | [P1-03] Fake Provider 与 Conformance Suite |
| [#13](https://github.com/hutong236/sandbox-for-hulane/issues/13) | [P1-04] SQLite 持久化、幂等与配额事务 |
| [#14](https://github.com/hutong236/sandbox-for-hulane/issues/14) | [P1-05] Sandbox Service 生命周期与 G1 验收 |
| [#15](https://github.com/hutong236/sandbox-for-hulane/issues/15) | [P2-01] Actor、Owner 授权及资源策略 |
| [#16](https://github.com/hutong236/sandbox-for-hulane/issues/16) | [P2-02] 有界执行队列、输出与取消清理 |
| [#17](https://github.com/hutong236/sandbox-for-hulane/issues/17) | [P2-03] 生产 Workspace Helper、Artifact 与 G2 验收 |
| [#18](https://github.com/hutong236/sandbox-for-hulane/issues/18) | [P3-01] REST API、认证及异步执行 |
| [#19](https://github.com/hutong236/sandbox-for-hulane/issues/19) | [P3-02] MCP stdio Server 与工具协议 |
| [#20](https://github.com/hutong236/sandbox-for-hulane/issues/20) | [P3-03] CLI 业务命令与 G3 验收 |
| [#21](https://github.com/hutong236/sandbox-for-hulane/issues/21) | [P4-01] TTL、GC、孤儿与重启恢复 |
| [#22](https://github.com/hutong236/sandbox-for-hulane/issues/22) | [P4-02] Prometheus、结构化日志与审计 |
| [#23](https://github.com/hutong236/sandbox-for-hulane/issues/23) | [P4-03] 性能、压力、混沌测试与 G4 验收 |
| [#24](https://github.com/hutong236/sandbox-for-hulane/issues/24) | [P5-01] 跨平台 T01–T18 实机安全验收 |
| [#25](https://github.com/hutong236/sandbox-for-hulane/issues/25) | [P5-02] 安装部署、SBOM 与发布构建 |
| [#26](https://github.com/hutong236/sandbox-for-hulane/issues/26) | [P5-03] Mall 合成 AIOps 端到端演示 |
| [#27](https://github.com/hutong236/sandbox-for-hulane/issues/27) | [P5-04] G5 发布审批与 V1.0 清单 |

## Phase 0 依赖关系

- P0-00 已在历史提交完成，不另建重复 Issue。
- P0-01 → #8；P0-02 的剩余真实验证纳入 #8/#9（已有代码及模拟验证）。
- P0-03 → #5/#6/#9；P0-04 → #2/#3/#9；P0-05 → #4/#7/#9。
- #2、#3、#4、#5、#6 可按实际依赖推进代码与测试；#7 汇总证据契约；#8 需专用节点及依赖审批。
- #9 依赖 #2～#8，是真实环境 G0 门禁。#10～#14 依赖 G0；#15～#17 依赖 #14 (G1)；#18～#20 依赖 #17 (G2)；#21～#23 依赖 #20 (G3)；#24～#27 依赖 #23 (G4)；#27 为 G5 发布验收。
- 实际依赖、风险及开发计划由各 Issue 维护；若范围变化，先更新 Issue 和映射表，不自动跳过任何门禁。

## 近期执行顺序

1. #1 通过独立 PR 固化开发流程。
2. #2 首个功能任务（Go File Helper 原型），真实安全审查/集成证据不得省略。
3. #3/#4/#5/#6 按依赖分开实施；#7 汇总；#8/#9 在实际环境完成验收。
