# REST / MCP / CLI 契约（设计稿）

OpenAPI 3.1 文件在 [api/openapi.yaml](../../api/openapi.yaml)。除 healthz/readyz 外，均未实现。HTTP 202 为接受 intent，不代表 runtime 成功；轮询至终态。所有业务接口 Bearer 认证，owner 由身份上下文决定；未知字段拒绝，跨主体 ID 返回 404。请求 ID 在错误及审计中关联。

| REST | MCP tool | 说明 |
|---|---|---|
| GET /v1/profiles | sandbox_profiles | 仅批准模板 |
| POST /v1/sandboxes | sandbox_create | profile, ttl_seconds, idempotency_key |
| GET /v1/sandboxes/{id} | sandbox_status | desired/observed/expiry |
| POST /v1/sandboxes/{id}/executions | sandbox_exec | argv,cwd,timeout_seconds,idempotency_key |
| GET /v1/sandboxes/{id}/executions/{execId} | sandbox_execution_status | result, exit_code nullable |
| GET .../output | via REST/CLI | 有界输出分页；MCP 只取截断摘要 |
| POST .../cancel | sandbox_cancel | P0 整沙箱终止 |
| PUT /v1/sandboxes/{id}/files?path=... | sandbox_write_file | relative path, bytes；MCP base64 ≤256KiB decoded |
| GET /v1/sandboxes/{id}/files?path=... | sandbox_read_file | regular file only；MCP ≤256KiB |
| DELETE /v1/sandboxes/{id} | sandbox_destroy | 异步幂等删除 |

GET /v1/sandboxes 支持 owner 隔离的 cursor 分页。MCP 不另开高权限接口。禁止任意宿主路径、容器 ID、image、device、HostConfig 和生产 token。参数 JSON schema additionalProperties=false。执行 argv 直接传给沙箱，不拼宿主 shell； cwd 默认 /workspace，超时默认30秒、最大120秒。MCP stdout 仅 JSON-RPC，日志 stderr。MCP 版本/SDK 在 POC 锁定，schema 实施阶段由 API 契约与一致性测试约束。

## 示例（未来实现）

创建 `POST /v1/sandboxes`, `Idempotency-Key: <unique-request-key>`：
```json
{"profile":"python-data","ttl_seconds":600}
```
执行：
```json
{"argv":["python","/workspace/analysis.py"],"cwd":"/workspace","timeout_seconds":30}
```
结果非零退出不返回 HTTP 500。`exit_code: null` 表示未确认退出；输出须有 byte limit/truncated/reason。错误：401 unauthenticated；403 policy_denied；404 not_found；409 state_conflict/idempotency_conflict；413 payload_too_large；422 invalid_request/unsupported_capability；429 quota_exceeded；503 runtime_unavailable；500 internal_error。错误 envelope `{"error":{"code":"...","message":"...","request_id":"..."}}`。

CLI 未来命令见 Plan §12；当前 `sbxctl doctor --socket ...` 只验证身份且退出码 1（not ready）。
