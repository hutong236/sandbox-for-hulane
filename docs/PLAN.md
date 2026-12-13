# Kiri Agent Sandbox — 最终开发计划

版本：Plan v1.0 / R20（20 轮专项设计优化后的基线）  
日期：2026-12-13  
状态：待实施、待实机验收；不是已开发软件或安全认证报告。  
建议项目名：`agent-sandbox`（独立项目，非 Kiri 官方产品）

## 0. 执行摘要

建设一个可供 AI Agent 编程调用的、独立运行的沙箱工具。使用 Go 实现控制面，通过 Kiri 已有 Docker Engine API 管理临时容器，提供命令执行、代码执行、文件读写、资源配额、网络隔离、超时回收、审计及 MCP 接入。初期重点为本地单机、可信租户下的不可信代码执行；企业私有化为后续目标。Kiri 普通容器不等于每任务独立 VM，不能直接承诺敌对多租户安全。

**核心决定：不 fork Kiri；不依赖未合并的上游 PR；REST 与 MCP 共用服务层；默认离线；沙箱内不持有真实业务凭据；每任务一个沙箱、每沙箱同一时刻一个命令。** 先完成可测的本地闭环，再扩展网络代理、独立 VM、Kubernetes 和多 Provider。

## 1. 上游事实及依赖边界

核对基线：Kiri main commit `ffd5882f0a7c9eb0e76d5567b96db58cb4526e76`。以下使用固定提交链接，实际开发应锁定通过验收的发行版本与镜像 digest，而不是直接跟随 main。

| 来源 | 已核实事实 | 对本项目影响 |
|---|---|---|
| [features.md](https://github.com/libracoder/kiri/blob/ffd5882f0a7c9eb0e76d5567b96db58cb4526e76/docs/features.md) | exec、cp、CPU/内存/PID、只读根、tmpfs、seccomp、capabilities、网络 none；Linux kiri 组 root-equivalent | 可作为第一版运行时；Socket 必须保护 |
| [development.md](https://github.com/libracoder/kiri/blob/ffd5882f0a7c9eb0e76d5567b96db58cb4526e76/docs/development.md) | macOS Unix Socket，VM 内 clone3/namespace/cgroup，Linux 直接使用宿主内核 | macOS 与 Linux 分别验收；共享内核不是每租户 VM |
| [api.rs](https://github.com/libracoder/kiri/blob/ffd5882f0a7c9eb0e76d5567b96db58cb4526e76/crates/kiri/src/daemon/api.rs) | Docker API create/start/inspect/exec/archive/kill/delete；exec 有 start、resize、inspect，未见单独取消 exec 路由；版本报告兼容 API 1.47 | 通过 SDK 版本协商；超时不能只取消客户端连接 |
| [Issue #1186](https://github.com/libracoder/kiri/issues/1186) | 规划多 Provider 统一服务与 REST/MCP | 借鉴抽象，不当成已发布接口 |
| [PR #1314](https://github.com/libracoder/kiri/pull/1314) | 六种 Provider 适配、daemon UI、凭据及一致性测试；查询时 open、merged=false；治理后续补充 | 首版不依赖；未来仅作为可选 Provider |
| [Kiri Box](https://developer.runkiri.com/box) | 本次仍无法直接读取正文 | 不对其原生接口、商业授权或部署能力作假设 |

以上是源码/文档核对，并非本机运行测试。以下所有 API、配置、性能数值和功能均为**本项目设计建议或验收目标**。上游未验证的功能必须经过 Phase 0 探针；失败时禁止静默降级。

## 2. 产品范围与用户故事

- 自研 Agent：创建独立工作区，写入脚本和数据，多轮执行，下载结果，销毁环境。
- Coding Agent：在批准的镜像与离线依赖下执行测试、编译；不允许直接操作宿主工作区。
- AIOps Agent：接收外部 Executor 提供的脱敏指标/日志/Trace，运行分析脚本，生成 JSON/CSV/PNG/Markdown 报告。
- 管理员：查询活跃任务、资源用量、执行记录、失败回收，停止任务。

| 优先级 | 功能 |
|---|---|
| P0 | Kiri provider、CLI、REST、MCP stdio、受限 exec/code、文件传输、TTL、持久化元数据、策略、审计、回收、基础指标 |
| P1 | 受控 HTTP egress、持久化项目工作区、远程 MCP、Web 管理、异步任务队列、OIDC、多节点调度、镜像审批 |
| P2 | 独立 VM/MicroVM Provider、Kubernetes Provider、多租户隔离验证、分布式配额、快照/恢复、浏览器环境 |
| 不在范围 | 自研容器内核、通用 CI/CD 构建服务、镜像仓库、完整 Agent/LLM 框架、自动生产修复、任意 Docker API 代理 |

## 3. 总体架构

```mermaid
flowchart TD
    A[AI Agent / Coding Agent / AIOps] --> B[REST / MCP stdio / CLI]
    B --> C[AuthN / AuthZ / Quota / Policy]
    C --> D[Sandbox Service]
    D --> E[(SQLite: state, jobs, audit index)]
    D --> F[Execution Supervisor]
    D --> G[Reconciler / TTL GC]
    D --> H[Runtime Provider interface]
    F --> H
    G --> H
    H --> I[Kiri Docker API adapter]
    I --> J[Private Unix socket]
    J --> K[Kiri runtime]
    K --> L[Sandbox A]
    K --> M[Sandbox B]
    D --> N[Bounded Artifact Store]
    D --> O[Prometheus metrics / Audit]
```

控制面运行在宿主独立服务账户下，不在业务容器内；只有 provider adapter 能访问 Socket。业务 API 不转发原始 Docker payload，不接受 host path、容器 ID、任意命令运行参数或自定义 HostConfig。Linux 上控制面账户具有高权限，必须置于专用测试机或专用 VM，不能在生产业务节点随意部署。默认控制面仅监听 loopback 或受权限控制的 Unix Socket。MCP stdio 不直接连接 Kiri，复用 REST client 或 service 接口。

## 4. 技术栈及代码结构

Go（锁定支持中的版本，实施时确认）、`net/http`、Docker Go SDK（锁定实际兼容版本）、SQLite WAL（单机、迁移、busy timeout）、OpenAPI 3.1、JSON Schema、结构化 slog、Prometheus metrics、OTel 可选、CLI 使用 Cobra 或标准库（P0 二选一，建议 Cobra）。MCP SDK 版本在 Phase 0 锁定并运行协议兼容测试。SQLite 备份须用在线备份机制，不直接复制活跃 WAL 数据库。

```text
agent-sandbox/
├── cmd/sandboxd/               # daemon / REST / reconciliation
├── cmd/sbxctl/                 # CLI（避免和 Docker sbx 冲突）
├── cmd/sandbox-mcp/            # stdio MCP server
├── cmd/sandbox-init/           # 镜像中可信 PID1 / reaper（静态编译）
├── api/openapi.yaml
├── internal/
│   ├── domain/                 # sandbox, execution, policy, errors
│   ├── service/                # create/exec/files/delete orchestration
│   ├── auth/                    # identity, ownership
│   ├── policy/                  # immutable profile / quotas
│   ├── runtime/kiri/            # Docker Engine API adapter
│   ├── runtime/fake/            # unit tests / fault injection
│   ├── runtime/conformance/     # shared provider test suite
│   ├── executor/               # stream / deadline / cancellation
│   ├── workspace/              # upload/download validation
│   ├── store/sqlite/            # migrations / transactions
│   ├── reconciler/             # recovery / orphan / TTL
│   ├── artifact/               # bounded local artifacts
│   ├── transport/rest/
│   ├── transport/mcp/
│   └── telemetry/
├── images/{python,go,shell}/
├── configs/
├── deploy/{launchd,systemd}/
├── tests/{integration,e2e,security,chaos,bench}/
├── docs/{architecture,threat-model,api,runbook}/
├── Makefile
└── go.mod
```

## 5. Provider 契约

```go
// 伪代码：具体 DTO 与错误定义见 Phase 1 实施任务。
type Provider interface {
    Probe(ctx context.Context) (Capabilities, error)
    Create(ctx context.Context, spec SandboxSpec) (RuntimeRef, error)
    Start(ctx context.Context, ref RuntimeRef) error
    Inspect(ctx context.Context, ref RuntimeRef) (RuntimeState, error)
    Exec(ctx context.Context, ref RuntimeRef, spec ExecSpec, sink OutputSink) (ExecResult, error)
    PutFile(ctx context.Context, ref RuntimeRef, path string, src io.Reader, size int64) error
    GetFile(ctx context.Context, ref RuntimeRef, path string, dst io.Writer) (FileInfo, error)
    Destroy(ctx context.Context, ref RuntimeRef) error
    ListManaged(ctx context.Context, scope OwnerScope) ([]RuntimeRef, error)
}
```

Provider 不负责用户授权、TTL、任务审计或真实业务凭据。`Capabilities` 必须来自实机探针及版本清单，包含 readonly、nonroot、no-new-privileges、network-none、resource limits、bounded tmpfs、copy、exec-stream 等。缺少 P0 强制项时 readiness 为 false，不启动沙箱。能力可选项如 GPU、pause、snapshot、独立 VM 默认不声明。不得将 Kiri 标注为 microVM-per-sandbox。

## 6. Docker API 映射与兼容性

| 逻辑 | Docker API |
|---|---|
| Probe | `GET /_ping`, `GET /version`, 实际行为探针 |
| Create | `POST /containers/create?name=...` |
| Start / Inspect | `POST /containers/{id}/start`, `GET /containers/{id}/json` |
| Exec | `POST /containers/{id}/exec`, `POST /exec/{id}/start`, `GET /exec/{id}/json` |
| Upload / Download | `PUT/GET /containers/{id}/archive?path=...`（通过受限文件策略） |
| Terminate / Delete | `POST /containers/{id}/kill`, `DELETE /containers/{id}?force=true&v=true` |
| Reconcile | `GET /containers/json?all=true` + 自己的 label 过滤 + inspect |

macOS `docker context inspect kiri` 确定 socket，文档示例为 `~/.kiri/run/docker.sock`；Linux 从实际服务配置发现 socket，禁止硬编码 macOS 路径。禁止自动回退到默认 Docker context。启动检查 engine identity/KiriVersion，并校验连接目标；SDK API 版本不得高于协商值。Windows named pipe P1 后单独验证。

## 7. 沙箱模板与运行策略

P0 使用管理员预构建的三个 OCI 镜像，绑定 digest、架构、UID、工具版本与 SBOM。默认 Python 预装批准的分析库；Go 预置模块缓存（可选且离线）；Shell 包含基础工具。镜像中 `/workspace`、`/tmp`、`/home/sandbox` 已创建，init 为固定可信程序，非 root UID/GID 1000:1000。禁止 Agent 自行指定 image、entrypoint、device、privileged、security-opt、cap-add、host namespace、bind mount、SSH socket、端口暴露、Docker socket 或动态联网安装依赖。

| 默认策略 | 初始设计值（可由管理员调小/审批调整） |
|---|---|
| CPU / RAM / PID | 1 vCPU / 512 MiB / 128（包含 PID1 与执行 helper） |
| Swap | 目标禁用额外 swap；实际 Kiri memory+swap 语义须探针验证 |
| 文件系统 | readonly rootfs；workspace tmpfs 128 MiB；tmp 32 MiB；home 16 MiB；合计 176 MiB，计入容器内存预算，实际开销实测 |
| 网络 | none；不暴露端口；不挂载宿主文件 |
| 权限 | 非 root、cap-drop ALL、no-new-privileges、默认 seccomp、Linux 可用时 AppArmor/SELinux 依实际平台验证 |
| 执行时间 | 默认 30s / 上限 120s；每 sandbox 仅 1 个活动执行 |
| 生命周期 | idle 10 分钟，hard TTL 30 分钟；不得续期超过 hard TTL |
| 输出 | stdout/stderr 合计 4 MiB；截断标记；保留退出状态；持续读取但受截止时间约束 |
| 文件 | 单文件 16 MiB；单任务上传下载累计各 64 MiB；并发传输和文件数限制 |
| 并发 | 初始全局 4 个沙箱，每主体 2 个；基于节点实际 RAM/CPU 做准入 |

不使用可写 rootfs 或未验证的 named-volume 磁盘配额。模板中若存在隐式 volume 或额外可写挂载，启动时拒绝，`/dev/shm`、`/dev`、日志、临时 tar、镜像缓存等另计入节点整体预算。workspace 为 tmpfs，重启或销毁会丢失，明确告知调用方；需要的结果必须先下载/显式保存。Go 编译/大数据分析需要独立更大 profile，而非绕过默认配额。

参考创建参数（测试示意，不是已验证命令；镜像必须先构建）：

```bash
docker --context kiri run -d --name asbx-demo \
  --memory 512m --memory-swap 512m --cpus 1 --pids-limit 128 \
  --network none --cap-drop ALL --security-opt no-new-privileges=true \
  --user 1000:1000 --read-only --shm-size 16m \
  --tmpfs /workspace:rw,nosuid,nodev,exec,size=128m,uid=1000,gid=1000,mode=0700 \
  --tmpfs /tmp:rw,nosuid,nodev,noexec,size=32m,mode=1777 \
  --tmpfs /home/sandbox:rw,nosuid,nodev,noexec,size=16m,uid=1000,gid=1000,mode=0700 \
  --restart no --entrypoint /usr/local/bin/sandbox-init \
  agent-sandbox-python@sha256:<approved-digest>
```

`<approved-digest>` 是待替换占位符。若 Kiri 不接受某 tmpfs 参数或未真实施加限制，必须修复 profile/adapter 或停止该平台发布，不得放宽隔离以通过测试。

## 8. 生命周期和一致性

```mermaid
stateDiagram-v2
    [*] --> Pending
    Pending --> Creating
    Creating --> Ready
    Creating --> Failed
    Ready --> Busy
    Busy --> Ready: confirmed exit
    Busy --> Quarantined: timeout / lost stream / uncertain exit
    Ready --> Quarantined: runtime unknown
    Pending --> Deleting: cancel / expiry
    Creating --> Deleting: cancel / expiry
    Ready --> Deleting: delete / expiry
    Busy --> Deleting: cancel / expiry
    Failed --> Deleting
    Quarantined --> Deleting
    Deleting --> Deleted: runtime absence verified
    Deleted --> [*]
```

状态持久化为 desired/observed 双字段，`generation` 乐观并发控制，另记录 last_error 与 reason。所有异步操作先提交 DB intent、再调用 runtime、最后提交结果；外部操作不能置于长 SQLite 事务中。创建前生成确定性 sandbox ID 和容器名；label 带 managed-by、installation-id、sandbox-id，不放敏感信息。Create API 要求 Idempotency-Key 与请求哈希，超时重试先按名称/标签找回，禁止盲建第二个。删除幂等，只有容器及本项目关联资源确认不存在才标记 Deleted。终态保留 tombstone 便于重试与审计。

hard TTL 在执行中也有效。daemon 重启通过 DB 及 label 对账；活跃 exec 状态不确定时隔离并销毁，不恢复未知执行。孤儿仅在确认属于本 installation、无对应有效 intent、超过宽限期后清理；不得全局 prune。runtime 不可达时保留删除意图并告警，恢复后继续；绝不报告清理成功。单节点只允许一个控制面实例（文件锁 + DB lease 防重），生产 HA 留待 P1/P2。

## 9. 命令执行设计

REST exec 返回 execution ID，执行由有限队列和 worker 驱动。MCP 可提交任务后限时等待，超时返回 execution ID 供轮询。默认 argv（`["python","/workspace/analyze.py"]`），显式 shell 用 `["/bin/sh","-c", "..."]`，仅在沙箱执行，不调用宿主 shell。`cwd` 限定 `/workspace`，环境变量只允许白名单、限制大小，禁止 API 传入真实生产密钥。TTY=false，严格解析 Docker stdout/stderr multiplex frame，限制 frame size 与累计输出；记录退出码/信号/超时/截断和持续时间。禁止把 HTTP 200 当成进程成功。

**取消语义：P0 使用整沙箱终止。** 核对的 Kiri exec 路由无单独取消接口。客户端断线或取消 context 不能保证目标进程结束。超时、主动 cancel、输出协议失步、不能确认退出时，标记 Quarantined，kill + force remove 容器并验证不存在；杀不掉时保持隔离与重试。禁止继续在该沙箱执行，调用方重新创建并重新上传。P0 不承诺保留取消前的 tmpfs 文件；P1 可设计可信 supervisor + process group/cgroup 级终止并测试逃逸子进程。

PID1 负责回收孤儿；每次命令结束需确认不存在遗留用户任务（验证 PID namespace 基线及可信 helper 行为），否则按不确定退出销毁，避免后台进程干扰后续操作；禁止后台服务作为 P0 正常模式。MCP/REST 输出属于不可信数据，不能作为更高优先级指令；截断内容不能隐式触发新工具调用。

## 10. 工作区与 Artifact 安全

文件接口只支持 `/workspace` 相对路径、普通文件、显式创建的目录；拒绝绝对路径、`..`、NUL、超长路径、符号链接、硬链接、设备、FIFO、socket、特殊 mode、归档嵌套与任意宿主目录。URL decode 后再校验，拒绝重复编码歧义。文件操作与 exec 互斥，不接受 Agent 提供的 tar：服务端构造受限归档，下载解析归档时检查所有条目与声明大小。避免仅靠字符串清洗防路径逃逸：P0 优先采用镜像内可信文件 helper，基于 Linux `openat2` 的 `RESOLVE_BENEATH/NO_SYMLINKS/NO_MAGICLINKS` 或逐级安全 fd 打开；使用 Docker exec 非 TTY stdin/stdout 传输（须验证 Kiri attach stdin 行为），原子写入临时普通文件后 rename。若 helper 传输路径未通过探针，archive 方案需单独证明路径、symlink、竞态和所有权安全；否则关闭文件接口并阻断 MVP 验收。

服务端本地 artifact store 使用随机 ID 而非用户文件名作为存储路径，目录 0700、文件 0600，所有权与 TTL 独立校验；默认不自动持久化任务原始数据，仅显式导出；限制内容大小、数量与总字节。跨任务不共享 workspace。文件内容以不可信附件下载，不在控制面执行；浏览器展示时防 HTML/XSS。节点全局预算包含结果文件、审计、DB 与镜像；磁盘低水位拒绝新任务。

## 11. REST API v1

所有业务接口认证、所有权检查、schema 验证、请求 ID；控制面本地默认 bearer token（权限 0600、可轮换），远程发布必须 TLS + OIDC/mTLS 及服务端授权。未知字段拒绝。错误不暴露宿主路径、token 或 runtime 原始堆栈。

| Method | Path | 语义 |
|---|---|---|
| GET | `/healthz`, `/readyz` | 存活 / 依赖与策略就绪 |
| GET | `/v1/profiles` | 可使用模板与能力（不暴露凭据） |
| POST | `/v1/sandboxes` | 202 创建；Idempotency-Key |
| GET | `/v1/sandboxes` | 按主体分页列表 |
| GET | `/v1/sandboxes/{id}` | 查询 desired/observed state |
| POST | `/v1/sandboxes/{id}/executions` | 202 执行；Idempotency-Key |
| GET | `/v1/sandboxes/{id}/executions/{execId}` | 查询状态、结果 |
| GET | `/v1/sandboxes/{id}/executions/{execId}/output` | 分页/流式输出，受限缓冲 |
| POST | `/v1/sandboxes/{id}/executions/{execId}/cancel` | 取消；P0 销毁沙箱 |
| PUT / GET | `/v1/sandboxes/{id}/files?path=...` | 上传/下载普通文件（binary） |
| DELETE | `/v1/sandboxes/{id}` | 202 幂等删除 |

创建示例：`{"profile":"python-data","ttl_seconds":600}`。TTL 可短于平台最大值，不可超出；owner 由身份上下文决定，不允许指定。响应示例：`{"id":"sbx_...","state":"Pending","expires_at":"..."}`。

执行示例：`{"argv":["python","/workspace/analyze.py"],"cwd":"/workspace","timeout_seconds":30}`。结果含 `execution_id,state,exit_code,stdout,stderr,truncated,duration_ms,reason`；输出超限通过分页/截断，不无限塞入 LLM 上下文。`exit_code=null` 表示未确认正常退出。

错误约定：401 unauthenticated；403 policy_denied；404 not_found（跨主体也返回 404）；409 state_conflict/idempotency_conflict；413 payload_too_large；422 invalid_request/unsupported_capability；429 quota_exceeded（Retry-After 可用时）；503 runtime_unavailable；500 internal_error。错误结构 `{"error":{"code":"...","message":"...","request_id":"..."}}`。非零退出码属于 execution 结果，不是 REST 500。

## 12. MCP / CLI

MCP stdio P0：只暴露 `sandbox_profiles`、`sandbox_create`、`sandbox_status`、`sandbox_exec`、`sandbox_execution_status`、`sandbox_cancel`、`sandbox_write_file`、`sandbox_read_file`、`sandbox_destroy`。工具 schema 严格，文本/小二进制 base64 限制 256 KiB；大文件走 REST/CLI。工具不能执行控制面 shell、管理其他租户、修改策略、访问底层 Socket 或新增 Provider。MCP 权限与 REST 一致；stdout 只输出协议，日志 stderr。未来远程 Streamable HTTP 单独认证、校验 Origin、限制请求及会话，不复用匿名本地 token。

CLI（计划命令，尚未实现）：
```bash
sbxctl doctor
sbxctl create --profile python-data --ttl 10m
sbxctl put sbx_ID ./metrics.json metrics.json
sbxctl put sbx_ID ./analyze.py analyze.py
sbxctl exec sbx_ID -- python /workspace/analyze.py
sbxctl get sbx_ID result.json ./result.json
sbxctl rm sbx_ID
```
CLI 本地文件路径由真实操作者指定，不作为 MCP tool 的任意宿主文件访问能力。`doctor` 输出 provider 能力矩阵与失败原因；CLI 支持 JSON 输出与脚本退出码。REST 才是唯一执行规则来源，避免 MCP 与 CLI 权限漂移。

## 13. 威胁模型与安全基线

信任边界：宿主/daemon/runtime 管理员可信；Agent 输出、模型生成代码、数据文件、沙箱用户进程、网络响应不可信；模板镜像属于需验证的供应链。目标是限制误操作与一般不可信代码的影响，不承诺抵御共享内核漏洞。高风险敌对租户必须独立 VM/专用节点，并完成专业评估。

| 风险 | 必须控制 | 验收 |
|---|---|---|
| 宿主逃逸/Socket | 非 root、cap-drop、seccomp、no-new-priv、无 host mount/socket/device、专用宿主 | 负向测试；策略 fail closed |
| 访问宿主/内网 | network none；Mac daemon `KIRI_HOST_LOOPBACK=off` 作为纵深防御；无 SSH 转发 | 验证宿主、本地服务、外网不可达 |
| 恶意路径与归档 | fd 安全打开、链接拒绝、限额、操作互斥 | symlink、traversal、hardlink、tar 测试 |
| 资源耗尽 | RAM/CPU/PID/tmpfs/输出/队列/全局预算、deadline | 压测与 OOM 后回收 |
| 跨租户访问 | 身份、owner filter、逐对象授权、随机 ID | A 不得读写 B；不能通过 ID 猜测绕过 |
| 供应链 | digest pin、SBOM、CVE 扫描、签名/审批、离线模板 | 禁止未批准镜像与动态 pull |
| 数据泄露 | 不注入凭据、最小数据、输出/审计脱敏、TTL | token 不出现在日志/环境/结果 |
| 恶意后台任务 | PID1 reaper、串行、deadline 全容器销毁 | fork/后台任务清理测试 |

网络 P1：仅在专用环境加入受控代理，默认拒绝，限定方法、目的主机/端口/路径、DNS、重定向、IPv4/IPv6 与私网/metadata 地址，防 DNS rebinding/SSRF；防火墙证明不存在绕过代理的直连路径。生产业务访问由外部 Query Executor/MCP 工具完成，不向沙箱发 kubeconfig、VM/OpenSearch token 或宿主 socket。不得允许 Agent 通过网络策略自行放行。

## 14. 数据模型与配置

SQLite 表：`sandboxes(id,owner_id,profile,provider,runtime_ref,desired_state,observed_state,generation,created_at,last_activity_at,expires_at,hard_expires_at,last_error)`；`executions(id,sandbox_id,state,argv_hash,exit_code,deadline,created_at,finished_at,output_ref,reason)`；`idempotency(owner_id,operation,key,request_hash,result_ref,expires_at)`；`artifacts(id,owner_id,sandbox_id,size,sha256,expires_at)`；`audit_events(seq,actor,action,target,result,request_id,created_at,metadata)`；`runtime_operations(id,sandbox_id,kind,attempt,next_retry_at,status)`。外键、索引 owner/state/expiry、迁移版本、事务保护配额 reservation 与执行锁。命令明文、stdout/stderr 默认不进入审计表，业务输出按短期 retention 管理；审计只记录必要摘要、策略与结果，支持外部不可篡改审计接收端 P1。

```yaml
# 设计配置示例，非 Kiri 自带配置
server:
  listen: 127.0.0.1:8097
  auth_token_file: /path/to/private/token
runtime:
  provider: kiri
  socket: /path/to/verified/kiri/docker.sock
  require_identity: kiri
limits:
  max_sandboxes: 4
  max_per_owner: 2
  max_pending_jobs: 16
  max_exec_seconds: 120
  max_output_bytes: 4194304
  max_file_bytes: 16777216
  hard_ttl_seconds: 1800
  gc_interval_seconds: 15
  min_free_disk_bytes: 2147483648
profiles:
  python-data:
    image: agent-sandbox-python@sha256:<approved-digest>
    uid: 1000
    gid: 1000
    network: none
    readonly_rootfs: true
    cpu: 1
    memory_mib: 512
    pids: 128
    workspace_mib: 128
```

配置由管理员管理，文件权限受限；不允许 Agent 传任意 runtime 字段。策略 profile 不热变更活跃容器，绑定 policy revision；紧急吊销时管理员停止受影响任务。

## 15. 可观测性、可靠性与性能目标

Prometheus 指标：`sandbox_active`、`sandbox_create_duration_seconds`、`sandbox_exec_duration_seconds`、`sandbox_exec_total{result}`、`sandbox_gc_pending`、`sandbox_gc_failures_total`、`sandbox_provider_errors_total{operation}`、`sandbox_queue_depth`、`sandbox_artifact_bytes`、`sandbox_policy_denials_total{reason}`。禁止 sandbox_id、用户 ID、命令作为 metric label；日志中 request_id/trace_id 用于关联。告警：runtime down、GC backlog、磁盘低水位、OOM 突增、持续创建失败、资源超配。

初始验收目标（待实测，非 Kiri 性能承诺）：镜像预拉取、daemon warm、本地 4 并发时 create+ready p95 ≤ 1 s，简单 exec end-to-end p95 ≤ 300 ms；不满足则记录实际基线并优化，安全阈值不因性能而放松。分别统计冷启动/镜像拉取、warm create、exec、cleanup；100 次起步，报告 p50/p95/p99、平台/版本/镜像/负载。执行超时后目标 10 秒内确认销毁（runtime 正常）；runtime 故障时进入 Quarantined 并告警，不假装满足 SLA。正常过期任务 2 次 GC 周期内清除；故障恢复后收敛。连续 1000 次创建/执行/删除后核对本项目无残留容器/临时文件、磁盘/FD/内存无持续异常增长。

## 16. 部署与升级

P0 macOS 本地开发：安装经过验证的 Kiri release，确认 `docker context inspect kiri`，`sbxctl doctor`，通过 launchd 用户服务或前台启动 sandboxd，MCP stdio 通过私有 token 连接。Linux：专用 VM 内安装 kiri-lite/engine，systemd 运行 daemon 与 sandboxd，严格 Socket 权限、专用账户、磁盘监控。先在单机节点验证，不把 Kiri 当成 Kubernetes CRI；Kiri 自带 k3s 不代表能成为生产集群沙箱调度器。Windows 推迟。

发布物：Go 二进制（darwin arm64/amd64、linux amd64/arm64，按实测标记支持）、配置示例、模板 Dockerfile、OpenAPI、MCP 示例、systemd/launchd、SBOM、checksum、runbook。签名与依赖扫描进入 CI。升级前 drain 活跃任务、备份 DB、检查迁移；若新版本失败，使用兼容 DB 备份回滚，不保证 tmpfs 会话恢复。Kiri 自动更新可能改变 API/隔离，启动/升级后强制跑 doctor + 安全探针；禁止未验收版本进入生产。

## 17. 实施路线与依赖顺序

| Phase | 建议工作量（单名熟悉 Go 工程师，估算） | 交付与门禁 |
|---|---:|---|
| 0 / POC | 3–5 人日 | 真机验证 SDK、Kiri identity、exec/stream、文件 helper stdin、安全 flags、timeout kill、tmpfs 配额；失败项列阻塞清单 |
| 1 / Core | 5–8 人日 | Go skeleton、Fake/Kiri provider、模板、DB migrations、状态机与 idempotency；create-exec-destroy e2e |
| 2 / Policy & Files | 5–8 人日 | 授权、限额、安全文件、执行取消/后台清理、输出截断；负向测试 |
| 3 / API & MCP | 4–6 人日 | OpenAPI、REST、CLI、MCP stdio、错误契约与客户端示例；Agent 端完整调用 |
| 4 / Reliability | 5–8 人日 | TTL GC、崩溃恢复、孤儿清理、并发锁、监控、混沌测试；重启/故障验收 |
| 5 / Release | 4–6 人日 | Mac + Linux 独立验收、性能报告、SBOM、安装包、AIOps 示例与安全审查 |

总计约 26–41 人日（不含外部安全评估、上游缺陷修复、后续 P1/P2）；为计划预算而非交付承诺。若 Phase 0 核心隔离或取消/传输行为失败，先判定 Kiri 是否能修复；不以功能削减或绕过安全策略掩盖问题。代码提交按 phase 小步 PR，禁止一次性生成未验证的大型项目。

## 18. 测试矩阵与发布门禁

| ID | 用例 | 通过标准 |
|---|---|---|
| T01 | Probe / wrong socket | 识别 Kiri，错误引擎/缺少强制能力拒绝 |
| T02 | Create/Exec/Delete | stdout/stderr byte-exact（限额内）、退出码正确，删除后 inspect not found |
| T03 | 文件 round-trip | SHA256 相同；限额、owner 和安全路径正确 |
| T04 | 资源限制 | CPU/内存/PID/tmpfs 实际生效，节点未失控 |
| T05 | 隔离策略 | nonroot、cap、no-new-priv、readonly、网络隔离实际可测 |
| T06 | 文件负向 | 路径穿越/符号链接/硬链接/设备/超额全部拒绝 |
| T07 | Timeout/cancel | 目标容器及进程终止；状态确定；无后续执行 |
| T08 | 并发和幂等 | 同 key 同结果；不同 payload 冲突；同 sandbox 不并行 |
| T09 | 多主体授权 | A 不能 list/read/exec/delete B |
| T10 | 断线/后台进程 | 未知退出或残留任务被隔离并销毁 |
| T11 | 崩溃恢复 | create/delete 各阶段杀控制面，重启无重复/漏回收 |
| T12 | TTL/GC | 过期自动清理；无关容器保持不变 |
| T13 | runtime down | API 503 / readiness false；恢复后收敛 |
| T14 | MCP 工具 | schema/JSON-RPC、错误、输出边界与 REST 一致 |
| T15 | 数据与日志 | 不泄露 token；审计可追踪；日志/产物有总量限制 |
| T16 | 压测/soak | 4 并发、1000 次循环、磁盘/FD/内存记录；无本项目孤儿 |
| T17 | 供应链 | 未批准镜像和配置被拒，SBOM/漏洞审批完整 |
| T18 | 跨平台 | macOS 和 Linux 分别通过 T01–T17，不以一端通过替代另一端 |

CI：`go test ./...`、`go test -race ./...`、`go vet ./...`、lint、依赖审计、构建；Fake runtime 测试每个 PR；真实 Kiri 测试在隔离 runner 运行；安全/混沌/性能测试在专用节点执行。Release Gate：所有适用 P0 功能与安全门禁通过，未解决高危风险阻断发布，性能偏差需记录与批准。不得用单纯 inspect 字段证明运行时实际安全。

## 19. AIOps 实战验收（Mall 订单服务示例）

目标：对模拟订单延迟告警自动调查，不在生产注入故障。夜莺触发事件后，Agent 调用 UnifiedModel 获取业务实体及拓扑、生成查询计划；外部受控 Query Executor 查询 VictoriaMetrics、OpenSearch、Jaeger、CMDB、Kubernetes，生成脱敏 `metrics.json`、`logs.json`、`traces.json`（不含凭据）。沙箱不直接查询生产系统。

```text
Alert -> Agent -> UnifiedModel -> Query Executor -> bounded data
             -> sandbox_create(profile=python-data)
             -> sandbox_write_file(input + generated analysis.py)
             -> sandbox_exec(python /workspace/analysis.py)
             -> sandbox_read_file(result.json)
             -> Agent evidence-based report
             -> sandbox_destroy (finally)
```

使用已知原因的合成数据（例如下游服务延迟/连接池耗尽的模拟证据），检查报告能否引用指标、日志、Trace 时间范围和实体，明确证据/推断/缺失数据；不能将统计相关性直接作为因果。成功标准：任务全程不联网、不注入凭据、输出可下载、审计可关联、沙箱无残留。故障路径：分析超时、文件超限、runtime 下线、Agent 崩溃，仍触发可验证清理。该例是拟实施验收场景，未核对商城实际服务名或指标名称；接入前从真实模型/项目确定映射。

## 20. 20 轮专项优化记录（R01–R20）

本计划采用 20 个独立设计审查主题逐项收敛，而非声称进行了 20 次软件开发、部署或外部评审。下表记录每轮具体修订，已落实在最终方案相应章节；实施阶段仍须逐项验收。

| 轮次 | 初始问题 | 最终修订 | 复核位置 |
|---|---|---|---|
| R01 | Kiri 与 Box/PR 混淆 | 锁定 main commit，未合并 PR 不作为依赖 | §1 |
| R02 | 容易同时开发 Agent 和沙箱 | 固定 Sandbox 产品边界，排除 LLM/镜像构建服务 | §2 |
| R03 | Fork 带来长期维护 | 独立 Go 控制面，现有 API adapter | §3–5 |
| R04 | SDK 兼容性被假设 | 版本协商、Kiri identity、真实探针 fail closed | §5–6 |
| R05 | 普通容器被误称强隔离 | 明确共享内核、专用节点、敌对租户独立 VM | §3,13 |
| R06 | Agent 可配置任意容器参数 | 管理员 profile、严格 schema、digest pin | §7,11 |
| R07 | CPU/RAM 限制遗漏磁盘 | readonly root、bounded tmpfs、节点级预算 | §7,10 |
| R08 | 网络默认 bridge 泄露风险 | 默认 none，代理仅 P1，外部 Executor 访问生产 | §7,13 |
| R09 | 创建请求失败可能重复建容器 | DB intent、确定性名字、幂等 key | §8 |
| R10 | 取消 HTTP 未杀进程 | 整沙箱终止并验证，失败 quarantine | §9 |
| R11 | 多轮命令留下后台任务 | 串行 exec、PID1 reaper、残留检测 | §9 |
| R12 | 输出爆量或 exit code 丢失 | multiplex、限额、截断、显式退出状态 | §9,11 |
| R13 | 文件路径校验不足 | fd 级路径约束、普通文件、互斥、限额 | §10 |
| R14 | REST/MCP 各自实现权限 | 共享 service、逐对象授权、最小工具集 | §11–12 |
| R15 | token/业务数据进入沙箱 | 数据权限外置、审计脱敏、产物 TTL | §10,13–14 |
| R16 | daemon 重启遗留容器 | reconcile、孤儿标签、GC 重试、tombstone | §8,14 |
| R17 | 并发吞吐与可用性无约束 | 有界队列、节点配额、指标与基准分层 | §7,15 |
| R18 | 本地方案误当 K8s 生产方案 | Mac/Linux 分别验收、K8s 独立 Provider | §16 |
| R19 | 开发计划缺乏门禁 | 6 phase、18 验收用例、故障与 soak 测试 | §17–18 |
| R20 | MVP 无真实业务验收与扩展边界 | Mall AIOps 闭环、合成数据、P1/P2 条件与交付清单 | §19–22 |

## 21. 风险登记、决策与后续扩展

| 风险 / 未决事项 | 级别 | 处理 |
|---|---|---|
| Kiri Box 官网无法读取；不清楚是否另有专用产品 | 中 | 不纳入依赖，取得官方文档后重新比较 |
| Kiri 主分支与发行版能力不一致 | 高 | Phase 0 锁发行版、记录二进制及 digest、行为探针 |
| exec stdin、tmpfs 权限、swap、PID 检测与资源语义未实测 | 高 | 每平台验证；失败即阻断相应 P0 门禁 |
| 共享内核漏洞 | 高 | 专用 VM/节点、更新与审计；不服务敌对多租户；后续 microVM |
| SDK/MCP 依赖变化 | 中 | lockfile、协议测试、升级门禁 |
| 文件 helper 或归档实现存在竞态 | 高 | fd 级约束与负向测试；安全审查前不公开服务 |
| runtime 掉线无法立即清除 | 高 | Quarantine、独立 worker 重试、告警、人工 runbook |
| 企业合规与数据保留 | 中 | P0 不接真实敏感生产数据；审批后制定加密、留存、审计要求 |

P1 扩展：持久卷须真实磁盘 quota + 加密 + 清理；egress proxy 须防旁路；Web/OIDC 需权限审计；自定义镜像需管理员构建审批，不开放 Agent 构建特权。P2 Provider：Kubernetes 通过独立 API 实现，使用受限 ServiceAccount、NetworkPolicy、ResourceQuota、Pod Security、RuntimeClass（实际选型与隔离测试）；E2B/Daytona/独立 VM 仅在验证能力、私有部署和数据合规后加入。可借鉴上游 `kiri-sandbox`，但不自动替换已验收的 Provider。能力不同必须明确拒绝不支持的请求，不允许从 microVM 自动降级为普通容器。

## 22. 最终交付清单与第一轮开发任务

最终交付：源码、三个 CLI/daemon 入口及镜像 init、模板镜像构建文件、OpenAPI/MCP schema、数据库迁移、自动化测试、性能及安全测试报告、安装卸载文档、运维 runbook、AIOps 演示、版本清单和 SBOM。当前仅交付 Plan，尚无上述软件及报告。

第一轮开发（Phase 0）直接按以下顺序：

1. 新建独立 `agent-sandbox` Go 仓库，写 `docs/adr/0001-kiri-provider.md`，固定上游 commit 与选定 release（待实测）。
2. 在 macOS、专用 Linux VM 安装 Kiri，保存 `docker context inspect kiri`、`docker --context kiri version`、`kiri doctor --json` 的脱敏输出。
3. 实现 `sbxctl doctor` 探针原型、Docker SDK adapter 与固定 Python 模板，完成无网络 create/start/exec/inspect/delete。
4. 验证非 root、cap/seccomp、no-new-privileges、资源限额、只读 root、tmpfs、网络、无宿主文件/SSH/socket；逐项生成 capability matrix。
5. 验证 exec 退出码、stdout/stderr、stdin 文件 helper、超时后 kill/remove 与运行时故障，确认不存在残留任务。
6. 生成 `docs/poc-report.md`，只有强制探针通过才进入 Phase 1；对失败项列复现、修复责任、是否阻断及替代方案。

**最终验收定义：不是“Agent 能运行一条命令”，而是“Agent 能在受控、可追踪、资源有界、可取消且可确认回收的环境内完成完整任务”。**
