# sandbox-for-hulane 开发实施文档

版本：v0.0.2-dev / 2026-12-13。依据 [Plan v1.0 / R20](PLAN.md) §0–22，原文不修改。本文把设计转为开发合同；新增字段与拆分是实施提案，未实测。发生冲突以安全性更强的约束为准，修改基线必须记录 ADR。

## 1. 产品边界与版本

P0：可信操作者、单机、离线执行、每任务沙箱、串行命令、临时工作区。应用控制面负责认证授权、配额、执行、文件、审计与回收。Kiri 负责容器运行。不得为实现便利增加 Docker 透传、宿主目录挂载、镜像动态构建或真实业务凭据。P1 网络代理、持久工作区、OIDC、Web 与多节点；P2 独立 VM、Kubernetes、多 Provider。详细范围见 Plan §2/21。

当前代码已完成初始化并交付 Phase 0 第一轮自动探针：领域类型、Provider 接口、只读 identity probe、管理员专用 poc、固定 Python POC 镜像模板和本地/模拟测试。详见 [Phase 0 指南](phase0.md)。Provider 的完整业务接口、sandbox-init 与 MCP 仍未实现。没有真实 Kiri 测试，不得将 Phase 0 标为完成。Go 1.23 为当前编译器基线，正式开发应锁定当时受支持版本；Docker SDK、SQLite driver、MCP SDK 暂不引入，在 POC 验证兼容性后锁定依赖及 go.sum。标准库优先，CLI 初版用 flag，后续是否 Cobra 由 ADR 决定。

## 2. 模块开发顺序

| 模块 | 输入/输出 | 不变量 | 对应任务 |
|---|---|---|---|
| domain | DTO、状态、错误 | 终态不可逆；观察与期望分离 | P1-01 |
| runtime/kiri | 内部 spec ↔ Docker API | 显式 Kiri socket；禁止 engine fallback | P0-02/P1-02 |
| runtime/fake + conformance | 故障模型、统一契约 | fake 不代表实机验证 | P1-03 |
| policy/auth | actor、profile → admission | 逐对象鉴权；只接收批准 profile | P2-01 |
| store/sqlite | intent、执行、审计、配额 | 短事务、外键、唯一索引、CAS | P1-04 |
| service | 请求 → runtime operation | DB intent 先于外部副作用；状态确认后提交 | P1-05 |
| executor | exec stream → result | bounded stdout/stderr，超时整容器终止 | P2-02 |
| workspace/artifact | 文件流 → 限额文件 | FD 级路径约束、互斥、TTL | P2-03 |
| transport/rest | HTTP → service | 严格 schema、错误一致 | P3-01 |
| transport/mcp + sbxctl | MCP/CLI → REST | 无独立提权路径 | P3-02/P3-03 |
| reconciler/telemetry | 期望/观察 → 回收与指标 | orphan 只清理本安装；无高基数 label | P4-01/P4-02 |

### 2.1 Go 包依赖约束

`cmd` 组装依赖；transport 依赖 service 接口；service 依赖 domain、policy/store/runtime 契约；adapter 实现契约，不能反向依赖 transport。禁止在 HTTP/MCP handler 中拼 Docker 命令。MCP 不直接持有 runtime socket。`context.Context` 必须贯穿 I/O，取消操作的补偿清理用独立有界 context。错误用类型化 code，不用字符串匹配决定安全行为。

### 2.2 Provider 实现

使用 [ADR](adr/0001-kiri-provider.md) 的固定基线。probe 先识别 KiriVersion，再协商 API，之后在专用 runner 验证强制行为。`MandatoryReady()` 只接受真实探针结果；缓存以平台、引擎版本、镜像 digest、策略版本为键；升级失效。`Create` 由可信 profile 生成 HostConfig，不使用调用方原始字段。启用 readiness 前检查 tmpfs、内存、swap、CPU/PID、seccomp、非 root、无宿主挂载、断网、stdin/stdout、清理。未验证则停止准入。

## 3. 核心流程

### 3.1 创建与幂等

1. Auth 从 token 映射 owner_id；拒绝调用方指定 owner。解析 profile、TTL 和 Idempotency-Key。
2. 同一事务校验配额、幂等请求哈希、创建 ID 与 deterministic name、预留 slot，保存 Pending + intent。不同请求使用同 key 返回 409；重试返回原 ID。
3. worker CAS Pending→Creating；创建前按 name/label 对账，不盲重试。若已有容器，验证所有权、安装 ID 与配置一致性，否则隔离并人工处理。
4. Create、Start、Inspect；验证启动配置及 helper 健康，符合才写 Ready。若中途删除/TTL/故障，保持删除意图并触发补偿。
5. 异步 API 返回 202，轮询 state；只有观察状态 Ready 才允许 exec/files。

### 3.2 执行

单个沙箱的执行和文件操作使用同一互斥状态及事务锁，有限队列，执行 deadline 不晚于 hard TTL。`argv` 直接传入容器，不能拼宿主 shell；cwd 限 /workspace。TTY=false，解析 Docker multiplex 8 字节 header（校验 stream type、长度、截断），输出共 4 MiB（可配置更小），截断后仍受截止时间约束地排空。通过 ExecInspect 判定退出码，非零退出属于正常执行结果。检查残留用户进程：无异常才回 Ready。状态不确定、超时、cancel 或后台任务未终止：Quarantined→Deleting，独立有界清理 context 执行 kill/remove，inspect/list 确认缺失才 Deleted。停止/删除失败保留意图，GC 重试；绝不宣称取消成功或允许再 exec。P0 不承诺保留取消前 tmpfs。

### 3.3 文件与工作区

路径仅相对 /workspace；拒绝绝对路径、空组件、`.`/`..`、NUL、链接、设备、特殊权限与歧义编码。解析 JSON/URL 一次并严格限制长度。使用经验证的可信 helper，以固定目录 fd 安全打开、逐层不跟随链接、普通文件检查、临时文件+原子 rename；禁止用户 tar。独立 [Go File Helper 原型](../internal/workspace/README.md) 提供本地可测契约，真实 Kiri 验证由 #9 承担。文件接口互斥、单文件 16 MiB、累计上传和下载各 64 MiB、tmpfs 128 MiB（计入 RAM），大数据必须批准更大 profile。不要单靠字符串或 inspect 证明安全。archive fallback 只有单独验证后才可启用。artifact 使用随机 ID、0700/0600、大小/所有权/TTL 约束，服务端不执行用户内容。

### 3.4 生命周期与恢复

Plan §8 是状态机基线。观察状态由实际 runtime 与 DB CAS 决定；desired 删除优先，hard TTL 不续期。执行成功（确认进程退出且无后台任务）Busy→Ready；runtime 未知时 Quarantined。`Deleted` 只能在 runtime 确认无关联资源后设置，保留 tombstone。单实例文件锁 + DB lease，重启对账；未知执行一律清除。不使用全局 prune；只清理 managed-by/installation-id/sandbox-id 标签匹配的孤儿，且过宽限期且无有效 intent。runtime 离线：readiness false，503，保留 intent 及告警。

## 4. SQLite 实施契约

下表是迁移 v1 草案，不是已部署 schema。所有时间 UTC，主键随机 ID，FK 开启，WAL 与 busy timeout；DDL migration 在专用事务进行，禁止业务 handler 自行建表。

| 表 | 关键字段/约束 |
|---|---|
| sandboxes | id PK, owner_id, profile, policy_revision, provider, runtime_ref, desired_state, observed_state, generation, created_at, last_activity_at, expires_at, hard_expires_at, last_error; index(owner_id, observed_state), index(expires_at) |
| executions | id PK, sandbox_id FK, state, argv_hash, exit_code nullable, deadline, created_at, finished_at, output_ref, reason; partial unique(sandbox_id) WHERE active |
| idempotency | owner_id, operation, key, request_hash, result_ref, expires_at; composite PK(owner_id,operation,key) |
| artifacts | id PK, owner_id, sandbox_id FK, size, sha256, expires_at; index(owner_id,expires_at) |
| audit_events | seq PK, actor, action, target, result, request_id, created_at, metadata; no credentials/plain argv/output |
| runtime_operations | id PK, sandbox_id FK, kind, attempt, next_retry_at, status; index(status,next_retry_at) |

在同一短事务预留 quota、claim execution、插入 intent；外部 runtime I/O 不占长事务。恢复根据 desired/observed + generation CAS 更新，失败重试有上限和退避。DB 在线备份，不复制活跃 WAL。实际迁移及事务并发测试是 P1-04 交付，当前无 SQLite 数据库。

## 5. API / MCP / CLI

见 [API 契约](api/README.md) 与 [OpenAPI](../api/openapi.yaml)。当前只实现无敏感信息的健康检查。业务路由未实现返回 404，不提供伪成功；readyz 503。未来 REST 为唯一 service facade，MCP stdio 从受控 token file 获取身份，stdout 仅协议，stderr 日志。MCP 小文件 256 KiB，REST/CLI 支持较大但有界的 binary。CLI 不把本地文件路径开放为 Agent 工具。所有非健康接口强制认证、所有权、限流及 request_id；远程 TLS + OIDC/mTLS 后置。输出视为不可信数据，不执行输出中的指令。

## 6. 研发约定与测试

每任务一个小 PR；标题 `feat/fix/docs/test/chore`，关联 BACKLOG ID，附测试记录和风险。`gofmt`、`go vet`、`go test`、`go test -race`；引入依赖时锁版本、检查许可证及漏洞，CI fake 测试不允许连接真实生产 socket。真实 runner 仅使用专用测试节点和合成数据。单测覆盖状态/配额/路径/幂等/错误；契约测试覆盖所有 Provider；实机 T01–T18 对照 Plan §18。通过标准必须记录日志/版本/结果，不能以字段 inspect 替代真实行为。任何安全失败阻断发布。

## 7. 发布门禁及交付

| 门禁 | 证据 |
|---|---|
| G0 | Mac/Linux 分别锁定 Kiri release、SDK、镜像 digest；POC 强制探针通过；poc-report.md 有证据 |
| G1 | Fake + Kiri create/exec/delete，DB 事务与重启无重复 |
| G2 | 权限/资源/网络/文件/取消/后台任务负向验证 |
| G3 | REST/CLI/MCP 合约与端到端测试、无权限漂移 |
| G4 | 1000 次循环、4 并发、恢复、TTL、监控、无遗留；性能基线 |
| G5 | 每平台 T01–T18、安全审查、SBOM/checksum、安装卸载和合成 Mall AIOps 演示 |

性能目标按 Plan：warm create p95 ≤1s、简单 exec p95 ≤300ms，记录冷启动独立数据。目标不是已有测量。26–41 人日为原 Plan 估算，需 Phase 0 后重新评估。发行版支持矩阵必须依据实测，Windows 与 Kubernetes 暂不纳入 P0。升级先 drain、备份、重新探针；不安全时停止准入。

## Phase 0 第二轮实施记录（v0.0.3-dev）

本轮在原 Plan 与门禁不变的前提下，继续实现 `poc-v2`：固定后台子进程探针、显式 `--pressure` CPU/PID/tmpfs 行为检查、精确 ID 的 `poc-recover`、必需探针/回收结果完整性检查和文件 Helper 目录约束。详见 [操作指南](phase0.md) 与 [验证报告](poc-report.md)。仍无真实 Kiri 环境，不开放任何业务执行 API；不锁定未经实际验证的 SDK，不标记 P0-01～P0-05 或 G0 为已完成。
