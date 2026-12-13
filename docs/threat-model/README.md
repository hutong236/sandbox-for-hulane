# 威胁模型 / 安全基线

范围：P0 可信租户中的不可信代码，非公网敌对多租户。宿主管理员、控制面、运行时、批准模板为可信边界；Agent 生成代码、脚本、数据、输出不可信。普通 Kiri 容器共享内核，不能替代独立 VM 安全等级。

| 风险 | 强制控制 | 证据 |
|---|---|---|
| 宿主文件/Socket/SSH 暴露 | 不传 host mount、socket、SSH、device、privileged；专用 VM | T05/T17 |
| 宿主/内网通信 | network none、禁止端口暴露，Mac 禁 host loopback 纵深防御 | T05 |
| 资源耗尽 | CPU 1、RAM 512MiB、PID 128、tmpfs workspace 128MiB/tmp 32MiB/home 16MiB；总预算/输出/截止时间 | T04/T16 |
| 权限逃逸 | nonroot 1000:1000、readonly root、drop ALL、no-new-privileges、seccomp | T05 |
| 文件路径与归档 | FD 约束、拒绝链接/特殊文件、互斥、大小上限 | T03/T06 |
| 超时/后台进程 | 整容器 kill/remove + 缺失确认；不确定状态 quarantine | T07/T10/T11 |
| 越权 | 身份与 owner 逐对象校验、404 隐匿、幂等作用域 | T08/T09 |
| 数据泄漏 | 外部 Executor 持凭据、仅最小脱敏数据、审计不含明文输出 | T15 |
| 供应链 | 预批准 digest、SBOM、CVE、无动态 pull | T17 |
| 回收错误 | 标签 + installation ID、禁止全局 prune、保留 intent | T12/T13 |

P0 默认限额见 Plan §7/14：输出 4MiB、单文件 16MiB、执行 30s/最大120s、idle 10m/hard TTL 30m、全局4/每 owner 2。swap、tmpfs、隔离真实行为待测；失败禁止启用。当前初始化代码不创建/执行任何 sandbox，readyz 固定 503。禁止把 Phase 0 骨架当作已实现安全服务。
