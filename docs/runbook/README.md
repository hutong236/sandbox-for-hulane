# 运维手册（实施草稿）

P0 当前仅开发骨架，不提供真实沙箱。正式安装需 G0/G5 验收。Mac 与专用 Linux VM 使用明确的 Kiri socket；不授权普通用户访问高权限 daemon。配置/凭据文件 0600、状态目录 0700；不提交 token 或真实业务数据。

| 故障 | 操作原则 |
|---|---|
| readyz 503 | 停止新任务；检查明确 Kiri identity、版本/探针；当前骨架 503 属预期 |
| 执行超时/断线 | Quarantine；整容器终止并验证不存在；不重用该沙箱 |
| Kiri offline | 保留 delete intent；恢复后按 installation 标签对账；不得宣称已删 |
| GC backlog | 告警、禁止盲目 prune；记录关联对象和失败原因 |
| 磁盘低水位 | 暂停准入；仅清理已过 TTL 的受管 artifact/container |
| 升级回滚 | drain、在线 DB 备份、重跑真实探针；恢复兼容备份；tmpfs 不保证恢复 |

Metrics 计划见 Plan §15（无 user/sandbox ID 高基数 label）。生产根因调查凭据保留在外部 Query Executor；仅脱敏数据进入沙箱。发布前补充 launchd/systemd 配置、备份恢复和告警实测。
