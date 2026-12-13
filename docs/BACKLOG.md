# 开发任务清单 / Release Gates

状态定义：`[x]` 仅限已验收动作；`[ ]` 保留至实际验证完成。Phase 0 第二轮代码状态见括号；模拟测试不代替实机验收。估算来自 Plan §17，非交付承诺。

任务已映射为独立 GitHub Issue，详见 [Issue 映射表](ISSUE_MAP.md)；实时执行 Plan、依赖及 PR 由对应 Issue 维护。原有验收勾选不因创建 Issue 或 PR 而变化。

## Phase 0 — 3–5 人日
- [x] P0-00 初始化 Go 模块、原始 Plan、ADR、开发文档、骨架和只读 identity probe。
- [ ] P0-01 在 Mac/Linux 专用环境安装固定 Kiri release，记录 digest、权限、API/SDK，锁定支持中的 Go、Docker/MCP SDK。（待实机与依赖选型；Kiri API 客户端暂使用标准库）
- [ ] P0-02 实现真实探针 create/start/exec/inspect/delete、版本协商、stream/exit code，批准固定镜像。（第一轮代码与模拟测试已交付；实机和镜像审批待办）
- [ ] P0-03 验证 UID、权限、readonly、资源、swap、tmpfs、网络及 host boundary；记录证据 T01/T02/T04/T05。（第二轮加入可选 CPU/PID/tmpfs 行为压力探针；Memory/Swap 原型和模拟测试见 #5，实际压力、宿主边界和全部实机待验证）
- [ ] P0-04 验证安全 helper stdin/stdout、FD 路径、后台检测、cancel/timeout 整容器清理 T03/T06/T07/T10。（第二轮加入固定脱离会话子进程检测、目录权限/文件系统检查及回归测试；Go File Helper 原型见 #2。实机和生产 Helper 审查待办）
- [ ] P0-05 记录 runtime 断线及恢复、POC 报告，G0 门禁签核；失败项禁止降级。（第二轮加入按已知 ID 的 poc-recover、模拟断线/拒绝越权/失败测试、必需探针完整性判断；持久化意图及模拟恢复见 #4。真实断线恢复、G0 签核待办）

Go Sandbox Init 原型及本地验证见 #3。P0-04 的真实 PID1、残留检测及回收证据待 #9。

## Phase 1 — 5–8 人日（依赖 G0）
- [ ] P1-01 完善 domain DTO/error/state/CAS 规则及单测。
- [ ] P1-02 Kiri provider 全接口，固定 profile 及模板镜像。
- [ ] P1-03 fake provider + conformance suite，故障注入。
- [ ] P1-04 SQLite migration、短事务、idempotency、quota reservation、lease。
- [ ] P1-05 service 创建/执行/删除、intent recovery；G1: e2e + 幂等。

## Phase 2 — 5–8 人日（依赖 G1）
- [ ] P2-01 actor、owner 授权、profile 验证、节点配额、审计脱敏。
- [ ] P2-02 有界队列、stdout/stderr multiplex、deadline、清理与后台检测。
- [ ] P2-03 安全文件 helper、artifact TTL、累计限额、互斥及负向测试；G2。

## Phase 3 — 4–6 人日（依赖 G2）
- [ ] P3-01 REST OpenAPI 校验、认证、错误、分页、异步执行。
- [ ] P3-02 MCP stdio 工具/schema、base64 上限、协议一致性测试。
- [ ] P3-03 CLI create/exec/get/put/rm、JSON/退出码、客户端示例；G3。

## Phase 4 — 5–8 人日（依赖 G3）
- [ ] P4-01 TTL/GC、orphan、断线重试、tombstone、崩溃恢复。
- [ ] P4-02 Prometheus 指标、审计、告警、磁盘/日志预算。
- [ ] P4-03 4 并发、1000 次循环、压力/混沌和 warm/cold 基线；G4。

## Phase 5 — 4–6 人日（依赖 G4）
- [ ] P5-01 Mac/Linux T01–T18 分别实测，安全评估，阻断未解决高危问题。
- [ ] P5-02 安装卸载、SBOM/checksum、二进制、部署及运维手册。
- [ ] P5-03 Mall 合成 AIOps 流程：UnifiedModel 计划→外部 Executor→脱敏文件→离线分析→下载结果→finally 清理；不使用真实生产凭据。
- [ ] P5-04 G5 发布审批与版本清单。未验证平台不列为支持。
