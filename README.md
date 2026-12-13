# sandbox-for-hulane

基于 Kiri 的独立 Agent Sandbox 工具。Go 控制面，Kiri 容器运行时，计划支持 REST / CLI / MCP。项目不包含 LLM 框架、镜像构建服务或原生容器内核。

**状态：v0.0.3-dev，Phase 0 POC 开发中。** 已增加管理员专用 `sbxctl poc`、固定 Python POC 镜像模板、协议/文件 Helper 与模拟测试；第二轮增加后台残留探针、显式启用的 CPU/PID/tmpfs 压力探针、按原始 ID 恢复清理与报告完整性门禁。真实 Kiri 尚未验证。没有可用的沙箱执行、文件上传、MCP 或数据库功能。不得部署为生产沙箱；普通容器共享内核，不是独立 MicroVM。

## 文档导航

- [原始 R20 Plan](docs/PLAN.md) — 保留原文，设计基线。
- [开发文档](docs/DEVELOPMENT.md) — 工作拆解、接口、状态机、代码规范、发布门禁。
- [架构](docs/architecture/README.md)、[ADR 0001](docs/adr/0001-kiri-provider.md)、[威胁模型](docs/threat-model/README.md)。
- [API / MCP 契约](docs/api/README.md)、[OpenAPI](api/openapi.yaml)、[Phase 0 POC 报告](docs/poc-report.md)、[实机运行指南](docs/phase0.md)。
- [开发任务清单](docs/BACKLOG.md)、[运维手册](docs/runbook/README.md)。

## 本地验证（当前可用）

需要 Go 1.23 或以上；1.23 为初始化编译基线，正式发行版本须在 Phase 0 锁定仍受支持的版本。无需第三方依赖。

```sh
make test
make build
./bin/sbxctl version
# 真实管理员确认 Kiri socket；禁止连接默认 Docker engine
# docker context inspect kiri
./bin/sbxctl doctor --socket "$HOME/.kiri/run/docker.sock"
```

`doctor` 仅验证 Unix socket、ping、Kiri 身份及 API 版本，**即使身份成功也返回非零退出码并报告 not ready**，因为 G0 尚未完成。它不创建容器，不执行代码。

管理员可在专用 Kiri 测试节点按 [Phase 0 指南](docs/phase0.md) 运行 `sbxctl poc`。该命令仅运行固定探针，不接收任意 Agent 命令，不代表业务 API 已开放。

```sh
./bin/sandboxd
curl http://127.0.0.1:8097/healthz
curl http://127.0.0.1:8097/readyz
```

`/healthz` 返回存活，`/readyz` 固定 503；daemon 只监听 loopback，所有业务 API 未启用。`sandbox-mcp` 与 `sandbox-init` 入口仅为明确失败的占位，不提供协议或执行能力。

## 安全约定

仅管理员可以配置 Kiri socket、镜像 digest 和策略。禁止向 Agent 暴露宿主 Docker socket、bind mount、业务凭据、特权容器。正式发布前必须在 macOS 和专用 Linux VM 完成 T01–T18 验收。初始代码不代表安全能力已实现。
