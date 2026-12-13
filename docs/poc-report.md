# Phase 0 POC 验证报告（v0.0.3-dev）

实机状态：BLOCKED / NOT RUN。开发环境 Linux amd64 / Go 1.23.2 无 Kiri daemon 或 socket；未安装 Kiri、未构建或拉取真实 fixture 镜像。不要将 mock 单测填作实机通过。macOS 与 Linux 专用 VM 分别填写。

| 项目 | macOS | Linux |
|---|---|---|
| OS/arch/kernel | 待填 | 待填 |
| Kiri release/checksum/source commit | 待填 | 待填 |
| Go / Docker SDK / MCP SDK 版本 | 待填 | 待填 |
| API min/max / socket owner | 待填 | 待填 |
| approved image digest / policy revision | 待填 | 待填 |

仅使用专用测试节点、合成数据、批准镜像。保存脱敏 `docker context inspect kiri`、`docker --context kiri version`、`kiri doctor --json` 与 `sbxctl doctor --socket <verified socket>` 输出。不要执行全局 prune 或使用生产 socket。

| ID | 探针 | macOS | Linux | 证据/失败处理 |
|---|---|---|---|---|
| P0-A | identity、SDK 版本协商、错误 engine 拒绝 | 待测 | 待测 | T01 |
| P0-B | create/start/inspect/exec/delete、输出和 exit code | 待测 | 待测 | T02 |
| P0-C | nonroot、seccomp、cap、NNP、readonly | 待测 | 待测 | T05 |
| P0-D | 实际 CPU/RAM/swap/PID/tmpfs 限制 | 待测 | 待测 | T04 |
| P0-E | 网络 none、无 host/socket/SSH mount | 待测 | 待测 | T05 |
| P0-F | helper stdin/stdout、普通文件/FD 安全路径、原子写入 | 待测 | 待测 | T03/T06 |
| P0-G | timeout/cancel/后台进程终止、inspect 确认缺失 | 待测 | 待测 | T07/T10 |
| P0-H | runtime 断线/恢复、unknown exit 拒绝继续 | 待测 | 待测 | T13 |

## POC 意图持久化（#4）

- 本地 Unix API 模拟检查记录先于 create/start/delete 持久化，并覆盖迟到创建、身份不匹配、删除失败及重复恢复。真实 daemon 重启与文件系统耐久性由 #9 记录。

## Memory / Swap 探针（#5）

- 本地与模拟测试分别覆盖 cgroup 数字解析、证据归因和 Go 截止后的精确容器清理。真实压力、guest 可用 swap 和独立宿主 watchdog 证据由 #9 保存。

## 本轮代码及本地测试（非实机证据）

- `make check`：Go 格式、vet、race、Python helper 单测通过。
- `make build`：四个程序编译通过；MCP 与生产 init 仍为失败占位。
- Unix socket 模拟服务：API 协商、错误引擎拒绝、Socket 更换拒绝、非 TTY multiplex、stdin half-close、退出码、超时连接关闭、pre-start 拒绝不安全 profile、生命周期及所有权清理通过。
- Linux 本地 Python fixture：二进制读写、FD 路径、拒绝链接/FIFO/越界、原子替换、超额保留旧文件通过。
- 实际 Kiri 镜像构建、内核隔离、SDK 与 MCP 协议、压力/后台进程/断线恢复均未通过 G0。自动探针输出 `g0_passed=false`。详见 [Phase 0 指南](phase0.md)。

每次记录实际请求、退出码、运行时状态及脱敏证据路径。标记 PASS/FAIL/BLOCKED，列失败复现、修复责任人、替代方案和是否阻断。任一强制项未通过不能进入可执行服务开发门禁 G0；不得因不兼容而降级安全策略。

## Go Sandbox Init 本地验证（#3）

- 测试覆盖合成 procfs、状态变化、wait4 回收序列、真实测试子进程与非 Linux 拒绝。两个 Kiri 节点中的 PID1 信号、孤儿收养和整容器清理证据由 #9 记录。

## 第二轮本地验证（非真实 Kiri）

- `make check`、`make build`；Go 新增恢复矩阵（错误版本、镜像、标签、缺确认、ID/名称冲突、断线、删除失败与成功/已缺失）及报告必需项完整性测试。
- Python 本地新增合成 `/proc` 进程列表、stat 解析、缺少 PID 1/自身拒绝、可被组/其他用户写入的父目录拒绝测试；未在宿主运行压力或后台 fork fixture。
- 新代码待实机：后台子进程身份/脱离会话/PPID 与容器回收；可选 CPU/PID/tmpfs 压力；断线后按原始 ID 清理。内存/swap、宿主边界、生产 Go Helper 和依赖锁定仍待办。
- 证据要求：`poc-v2` 和新批准 fixture digest；默认与 `--pressure` 两类报告分开保存；不能用本地模拟证明 G0。上一轮 GitHub CI 已成功（mock/local）；本轮真实 Kiri 仍 BLOCKED。

## 第三轮 · Go File Helper（#2）

- macOS arm64，Go 1.23.12。make check、make build 和 go test ./... 通过。既有 Python 测试 8 项通过。独立 CLI 的非 Linux 拒绝路径经实际进程退出状态验证。
- Linux amd64、arm64 的 CLI 和测试二进制交叉编译通过。Linux 文件调用的执行证据见 #2 PR 对应的 GitHub Actions 记录。
- Mac 上现有 Kiri 0.3.2 的只读身份检查通过，协商 API 1.47，ready=false。P0-F 的镜像内文件传输、真实挂载与 seccomp 兼容性仍待专用节点验证。
