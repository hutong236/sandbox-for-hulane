# Phase 0 — Kiri 兼容性与安全 POC（第二轮）

版本 v0.0.3-dev，原始 [PLAN.md](PLAN.md) §17–18、§22 不变。此文档面向测试节点管理员，不面向 Agent。**真实 Kiri 尚未验证；G0 不通过；禁止把本工具暴露为网络沙箱服务。**

## 1. 实现与边界

| 模块 | 已实现 | 尚待验证/开发 |
|---|---|---|
| Go File Helper（#2） | 独立 Linux 文件读写原型及测试，使用可信串行工作区 | #9 验证镜像内传输、挂载及系统调用策略，#17 处理生产集成 |
| `sbxctl doctor` | 只读 ping/version、API 版本交集、拒绝非 Kiri/非 Unix socket | 发行版、socket 权限签核 |
| `sbxctl poc` | 显式版本、镜像 digest、专用节点确认；固定探针、持久化意图和 JSON 报告 | Mac/Linux 分别真实运行 |
| `internal/runtime/kiri/client.go` | 标准库 Unix HTTP、API 1.41–1.47 候选窗口、Docker upgrade、严格 multiplex、4 MiB capture、stdin half-close、ExecInspect | SDK 选型、真实版本兼容测试；候选窗口不代表已支持所有版本 |
| `sbxctl poc-recover` | 原始 journal、精确 ID/名称/归属/镜像校验及独立清理 | 真实断线后同一节点确认 |
| `internal/runtime/kiri/poc.go` | image inspect，固定 profile，create→pre-start inspect→start→post-start inspect；超时/取消整容器回收；后台与可选压力探针 | 实机响应字段、镜像、进程与清理确认；断线/崩溃恢复 |
| Python fixture | PID1 收养/回收原型、固定隔离/资源探针、FD 相对路径文件 helper、负向路径测试 | 同 UID 并发/残留进程审查、真实镜像构建、安全评估；未来生产 Go helper |
| `sandboxd` | healthz，readyz 固定 503 | Phase 1 后按门禁开放业务 API |

不自动下载镜像，不自动安装或启动 Kiri，不读取默认 Docker context，不允许操作者通过此 CLI 传任意命令或原始 HostConfig。执行时固定离线 profile；工具只对随机 `hulane-poc-*` 名称及 `org.hulane.phase0.run` label 匹配的对象做清理。普通容器并非独立 VM。Socket 真实路径/inode 检查是防误连接而非密码学身份验证。API 自报版本不可替代发行版可信来源和行为验证。

## 2. 准备专用环境

macOS 与 Linux VM 分别执行。Linux Kiri 直接使用宿主机内核；使用独立测试 VM，不与任何真实业务容器共用引擎。只用合成数据；管理员确认引擎与镜像来源、资源预算及无其他任务。记录平台、内核、Kiri 发行版及校验和、Go 版本、实际 Docker/MCP SDK 选型、镜像 SBOM、策略 `poc-v2`。当前 Go 1.23.2 是本次开发验证工具链，不是发行版支持声明。

```bash
git clone https://github.com/hutong236/sandbox-for-hulane.git
cd sandbox-for-hulane
make check
make build
./bin/sbxctl version
docker context inspect kiri
docker --context kiri version
kiri doctor --json
```

macOS 专用测试 daemon 按官方文档禁用宿主 loopback (`KIRI_HOST_LOOPBACK=off`)，关闭任何不必要的 SSH agent/socket 共享。Linux 保护专用 socket（kiri 组等同 root 权限）。确认 context 输出的实际直连 Unix socket 路径（不接受最终路径是 symlink；不默认使用 `/var/run/docker.sock`）。环境变量与镜像命令示例由管理员显式设置：

```bash
export KIRI_SOCKET='/absolute/verified/kiri.sock'
export KIRI_VERSION='REPLACE_WITH_VERIFIED_KIRIVERSION'
./bin/sbxctl doctor --socket "$KIRI_SOCKET"
```

`doctor` 即使身份验证成功也返回 1：G0 尚未通过。这是预期行为。

## 3. 准备固定 Python POC 镜像

下面仅在专用测试节点使用获批的真实 digest 和专用测试 registry；字符串是占位符，**不直接复制运行**。不允许浮动 base tag。不向公共仓库推送任何测试数据或业务内容。

```bash
export PYTHON_BASE='python@sha256:REPLACE_WITH_APPROVED_BASE_DIGEST'
export POC_TAG='TEST_REGISTRY/TEST_PROJECT/hulane-poc:0.0.3'
docker --context kiri build \
  --build-arg PYTHON_BASE="$PYTHON_BASE" \
  -f images/python/Dockerfile.poc -t "$POC_TAG" images/python
docker --context kiri push "$POC_TAG"
# 记录推送返回的 manifest digest，使用准确 repository@sha256 引用
export POC_IMAGE='TEST_REGISTRY/TEST_PROJECT/hulane-poc@sha256:REPLACE_WITH_APPROVED_FIXTURE_DIGEST'
docker --context kiri pull "$POC_IMAGE"
docker --context kiri image inspect "$POC_IMAGE"
```

批准实际架构、镜像 digest、SBOM、漏洞与来源；如果 registry 不可用或本地 API 不能解析 RepoDigests，记录阻断，不改为浮动 tag 或无审批镜像。`poc` 在任何 create 前检查本地精确 RepoDigest、image ID、linux OS、架构和隐式 Volume，再在容器启动前后比对 inspect。POC 镜像只用于固定脚本；没有安装真实业务软件、没有凭据。

## 4. 自动探针

```bash
umask 077
mkdir -p poc-evidence
export POC_NODE_ID='REPLACE_WITH_STABLE_DEDICATED_NODE_ID'
export POC_JOURNAL_DIR='/absolute/private/path/for-poc-intents'
mkdir -m 0700 "$POC_JOURNAL_DIR"  # 每个专用节点只需建立一次
./bin/sbxctl poc \
  --socket "$KIRI_SOCKET" \
  --expect-kiri-version "$KIRI_VERSION" \
  --image "$POC_IMAGE" \
  --node-id "$POC_NODE_ID" --journal-dir "$POC_JOURNAL_DIR" \
  --dedicated-test-node \
  >poc-evidence/report.json 2>poc-evidence/cleanup.log
```

CLI 总运行 deadline 5 分钟；普通单次 exec 15 秒，固定 timeout/cancel 探针 2 秒，回收 context 独立最多 10 秒。程序在 create 前持久化精确名称及标签，取得完整 ID 后先持久化再启动。整理证据时保留原 journal 和 stderr。每个测试容器创建后先 inspect，再运行；失败停止后续步骤并尝试清理。出现故障时不得重跑以掩盖残留。报告中 `automated_probes_pass` 表示本轮自动子集通过；0 exit code **不代表 G0**。`g0_passed` 固定 false，未列出的用例视为未运行。第二轮报告必须包含所有选中自动探针及相应清理 PASS 各一次；缺失或重复必需项、FAIL 均使 `automated_probes_pass=false`。

| 检查 | 自动证据 | 必须补充的独立证据 |
|---|---|---|
| P0-A | identity、API 协商、指定版本与 socket inode | 发行版来源/真实权限、SDK/MCP 锁定 |
| P0-image | 本地 RepoDigest/image ID | 镜像审批与 SBOM |
| P0-B | 生命周期、非 TTY byte-exact stdout/stderr、非零 exit | Mac/Linux 实测 |
| P0-C/E-basic | UID/GID、cap、NNP、seccomp 状态、EROFS、lo-only、常见 socket/挂载 | 实际 syscall 过滤、宿主边界、网络路径验证 |
| P0-D-basic | cgroup v2 数值、tmpfs 容量/权限/flags | 受控 CPU/RAM/PID/tmpfs 压力与 swap 行为，节点监控 |
| P0-F-basic | stdin EOF、普通文件、原子替换 helper、二进制回环与固定链接/路径/FIFO/超额拒绝 | 同 UID 竞态、设备/特殊文件、真实权限与安全审查 |
| P0-G-timeout/cancel | 已升级 exec stream 后触发 deadline/cancel；整容器 kill/remove、ID 与名称均 404 | 第二轮固定脱离会话子进程、PID/starttime 与 PPID 检测；实际宿主侧消失仍需独立证据 |
| P0-H | `poc-recover` 重新识别 Kiri、完整 ID/名称/标签/镜像检查，独立清理与缺失确认 | 管理员控制真实 runtime 断线恢复、unknown exit、孤儿清理 |

### Memory / Swap（#5）

`--memory-pressure` 独立于原有 `--pressure`，默认关闭。专用环境仅运行一个固定压力容器。管理员与外部 watchdog 负责独占调度整个 Kiri 节点，避免并行启动多个 CLI 或其他负载。前置签核须记录 #8 批准的运行时及镜像、外部 watchdog、节点余量和异常时回收手段。完成确认后，以现有 `sbxctl poc` 参数追加 `--memory-pressure --confirm-memory-watchdog`。普通 CI 不启动该容器。

容器脚本首先核对隔离和 cgroup v2 归属，检查 512 MiB 内存和零 swap 限额，同时要求 guest MemAvailable 至少 1 GiB。单个子进程最多触页 520 MiB，在 4 秒内停止尝试，父监督 6 秒后终止仍未退出的 worker。CLI 为压力本身设置 10 秒截止，保留独立的整容器清理窗口。监测到 swap 使用或超过观测预算时立即停止。有效的非零 swap 采样记录为失败，监督者主动终止不计为 OOM 证据。宿主异常时由外部 watchdog 停止并核实容器已回收。全过程不提高内存、swap 或运行时权限限额。

`memory_pressure_evidence` 保存前后 memory.current、本地 max/oom/oom_kill、swap current/max/peak/events 和 worker 信号。Memory 通过需要本地三个事件计数均增加，且固定子进程确实以 SIGKILL 终止。Swap 通过需要 guest 有 active swap、观察到该 cgroup 的拒绝且其 current/peak 均为零。缺少 active swap、峰值或拒绝证据时保留 PENDING，记录真实限制并在 #9 复核。退出码 137 或配置值不能单独作为证据。

选择此探针时还要求对应精确容器清理检查通过。#9 采集宿主与 guest 的独立监控先后值及实际清理状态。当前模拟与 Linux CI 只覆盖解析、评分、选项和超时回收路径。

## 5. 手工门禁与异常恢复

1. P0-D 压力测试由管理员在独立 VM 设置整体资源预算、监控及硬停止条件，分开验证 CPU 节流、memory.max、swap.max、pids.max、tmpfs 写入边界；若任何限制实际未生效即停测并阻断。
2. P0-E 检查宿主测试服务、宿主文件、SSH/Docker socket 访问均被拒绝；Linux 用专用 VM，macOS 检查 host-loopback 配置。独立检验 syscall 过滤及 namespace；不要在生产系统测试。
3. P0-F/G 评审 helper 逐级 `O_NOFOLLOW`、`fstat`、nlink、原子 rename 和文件限额，验证后台进程、进程组脱离和 PID1 回收。当前 fixture 假设串行且无其他用户进程，不能作为生产文件 Helper；没有完成对恶意同 UID 并发的审查。
4. P0-H 在专用节点由管理员控制停止/恢复 Kiri，检查 unknown exit 时不会继续执行，socket 更换会拒绝继续，保留日志和未清理对象；重启后用原版本/直连 socket 再确认，仅回收标签匹配对象。当前工具不会自行停止 daemon，也无持久化 GC；断线期间清理失败为阻断。使用下节精确恢复命令，不能续跑未知执行。
5. 异常时根据 `cleanup.log` 中准确名称、随机标签，对照 `docker --context kiri inspect <exact-name>` 确认运行时和标签；只有确认属于本次 POC 后才手工 `docker --context kiri rm -f -v <exact-id>`。核对 ID/名称均不存在；如果 create 响应丢失而暂时 404，继续检查是否迟到创建，不可立即宣称清理完成。**禁止使用全局 prune、按模糊前缀删除或自动回退到其它引擎。**
6. 各平台填 [poc-report.md](poc-report.md)，记录版本、批准 digest、请求/行为、失败责任人及修复；真实测试证据只提交脱敏报告，不提交原始敏感日志或 token。

## 6. 发布门禁

本轮仍使用 Go 标准库最小 HTTP 客户端作为可审计 POC，不宣称 Docker Go SDK 已锁定；待实机兼容后按原 Plan 做 SDK/MCP 依赖选型及版本记录。所有自动及手工强制项、真实镜像和 Mac/Linux 独立签核完成后才可开启 G0。未通过不增加特权、网络、可写 root、宿主挂载或取消安全限制。`sandboxd` 与 MCP 业务执行仍关闭。

## 7. 第二轮增量：行为压力探针与恢复

使用本版本重新构建并审批 fixture digest；旧镜像不包含 `poc_behavior.py`，必须拒绝通过。默认运行包括后台探针：先确认 /proc 仅见 PID 1 与当前探针，再启动固定 12 秒、重定向 stdio 的脱离会话子进程，保存 PID/starttime，下一次 exec 确认子进程及 PPID=1/session=PID，随后销毁整个测试容器。任何异常停止并清理。它不是生产级进程监管器。

**压力测试默认关闭。** 仅在管理员批准、无其他任务、独立 VM 且至少有两个可调度 CPU 的节点上，确认资源预算及监控后，才在上文 `sbxctl poc` 命令追加 `--pressure`。独立容器先运行隔离及 cgroup 检查，然后有限地运行 2 个约 1 秒 CPU worker（要求 nr_throttled 增加）、最多 128 次 fork 尝试（子进程最长等待 4 秒，要求 EAGAIN 且 pids.events max 增加）、最多 33 MiB 写入 32 MiB `/tmp`（要求 ENOSPC），每项失败立即停止。压力容器独立回收，`pressure_requested` 记录是否启用。CPU 节流未观察到不能通过；不通过提高权限规避。内存/swap 压力、主机网络/文件边界及宿主进程消失仍须独立验证。严禁直接在宿主 Python 运行这些压力函数。

真实断线由管理员在原专用节点操作。保留原 journal、日志和报告，暂停该节点上的 POC。日志目录须为管理员所有的 0700 本地持久化目录，祖先路径和内容由管理员专管，确认继承及扩展 ACL 均未授予其他主体读写权限，支持独占锁、原子 rename 和同步操作。每个节点使用不同且在重启后仍稳定的 `POC_NODE_ID`（小写字母、数字、点、下划线或短横线）。记录默认位于版本库之外，具体的 `<JOURNAL_RUN>.json` 及其锁文件应留在原节点。

核对现有日志和运行记录，从精确的容器名称 `hulane-poc-<32-hex-run>` 中取原始运行号。恢复示例：

```bash
./bin/sbxctl poc-recover \
  --socket "$KIRI_SOCKET" \
  --expect-kiri-version "$KIRI_VERSION" \
  --image "$POC_IMAGE" \
  --node-id "$POC_NODE_ID" --journal-dir "$POC_JOURNAL_DIR" \
  --journal-run "$ORIGINAL_JOURNAL_RUN" \
  --dedicated-test-node --confirm-remove
```

仅在节点标签、运行标签、名称、完整容器 ID 和两种镜像身份相符时回收。新日志记录从 `prepared` 到 `create_uncertain`，取得完整 ID 时推进为 `created`，清理前写 `cleanup_pending`，确认 ID 与名称均未找到后写 `absent_verified`。只有符合只读对账条件的确切对象可以补录完整 ID。若创建结果未知且按精确名称查询返回 404，保持 `create_uncertain`，由管理员调查迟到创建。保留终态记录和锁文件，重复恢复只复查缺失。

历史上未使用 journal 的运行仍可用准确的 `--name` 和 `--id` 从原日志确认并恢复。已使用 journal 的容器应使用原日志记录恢复。`absence_confirmed=true` 提供本次 API 级证据，真实 daemon 重启、孤儿清理与 G0 签核由 #9 执行。

POC 文件 Helper 增加逐级目录所有者、组/其他用户写权限、`st_dev` 边界及文件打开/临时文件 inode 一致性检查；同文件系统 bind mount、恶意同 UID 并发 rename 竞态及生产 Go Helper 审查仍不在已验收范围。

## 8. Go Sandbox Init 原型（#3）

`make build` 生成 `bin/sandbox-init`。原型只在经批准、以 1000:1000 启动的独立 Linux PID namespace 内作为 PID1 运行。stdin 与参数均不提供通用命令转发。用于 #9 的镜像须包含对该架构静态编译的二进制，并由受信任管理员将其设为唯一入口、锁定镜像 digest。现有 Python 镜像与 POC 仍使用原入口。

| 调用 | 契约 |
|---|---|
| 无参数 | PID1 回收子进程。SIGTERM/SIGINT 启动一秒收尾。确认无未回收子进程且 procfs 仅剩 PID1 时退出 0。 |
| `--reap-probe` | 在 PID1 启动固定内部子进程。收到实际成功退出且无残留时输出 `reap-ok`。非零退出、信号终止及不确定状态分别报告，测试窗口两秒。 |
| `--check-idle` | 从同一 namespace 启动同一个二进制，核对 PID1 可执行文件与两次 procfs 观测。仅 PID1 与检查进程均满足条件时输出 `idle-ok`。 |

部署端继续负责串行操作、判断运行时退出状态、强制截止时间与整容器回收。回收时不会根据 procfs 条目向其他进程广播信号。任何残留、超时、未知状态或诊断输出不完整均不得恢复该容器的使用。

专用节点验收先核对批准的镜像、PID namespace 和身份，再分别验证固定子进程退出、容器信号、子进程回收和只读 idle 检查。用既有固定残留探针配对验证能检测残留及收尾异常。保存实际退出状态、日志和从宿主确认容器已回收的记录。macOS Kiri guest 与 Linux VM 两侧分别执行。PID1、信号传播、重领与 namespace 级清理归 #9 验收。
