# Phase 0 POC 验证报告（v0.0.2-dev）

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

## 本轮代码及本地测试（非实机证据）

- `make check`：Go 格式、vet、race、Python helper 单测通过。
- `make build`：四个程序编译通过；MCP 与生产 init 仍为失败占位。
- Unix socket 模拟服务：API 协商、错误引擎拒绝、Socket 更换拒绝、非 TTY multiplex、stdin half-close、退出码、超时连接关闭、pre-start 拒绝不安全 profile、生命周期及所有权清理通过。
- Linux 本地 Python fixture：二进制读写、FD 路径、拒绝链接/FIFO/越界、原子替换、超额保留旧文件通过。
- 实际 Kiri 镜像构建、内核隔离、SDK 与 MCP 协议、压力/后台进程/断线恢复均未通过 G0。自动探针输出 `g0_passed=false`。详见 [Phase 0 指南](phase0.md)。

每次记录实际请求、退出码、运行时状态及脱敏证据路径。标记 PASS/FAIL/BLOCKED，列失败复现、修复责任人、替代方案和是否阻断。任一强制项未通过不能进入可执行服务开发门禁 G0；不得因不兼容而降级安全策略。
