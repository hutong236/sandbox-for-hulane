# 架构与信任边界

```mermaid
flowchart TD
  Agent[Agent / CLI / MCP] --> REST[REST / shared service facade]
  REST --> Auth[AuthN / AuthZ / Policy / Quota]
  Auth --> S[Sandbox Service]
  S --> DB[(SQLite intent / state / audit)]
  S --> E[Execution Supervisor]
  S --> G[Reconciler / TTL]
  S --> A[Bounded artifact store]
  S --> P[Provider]
  E --> P
  G --> P
  P --> K[Kiri adapter / private socket]
  K --> C[Offline container]
```

唯一可信控制面持有 socket；Agent 不持有 socket 或生产凭据。runtime 不接收用户任意 HostConfig。主状态流见 Plan §8；REST/MCP 走同一 service；持久化工作区、远程网络、强多租户均非 P0。

## 组件接口
- `Provider`：Probe、Create、Start、Inspect、Exec、PutFile/GetFile、Destroy、ListManaged；定义位于 `internal/runtime/provider.go`。
- domain：状态及 Capabilities，禁止不安全状态迁移；真实 CAS 由 store 实现。
- daemon：当前仅 health/readiness；后续通过 service 注入认证、配额及业务路由。
- sbxctl：当前 doctor/version；未来 create/put/exec/get/rm；MCP 复用 REST client。
- init/helper：可信 PID1 回收、文件安全访问、进程检查；尚未实现，镜像不发布。

## 部署
Mac 使用显式 Kiri context socket；Linux 用专用 VM 和管理员服务配置；无默认 engine fallback。正式 deployment 依 G0/G5，`deploy` 目录只保留规划，不生成误导性的可生产启动服务。
