# Workspace

## Phase 0 Go File Helper

`make build` 生成 `bin/sandbox-file-helper`。Linux 原型接受 `read <relative-path>` 和 `write <relative-path>`。路径相对固定的 `/workspace`，仅支持单个普通文件，限 16 MiB。调用者须确保工作区及其挂载可信，串行调用，并确认其他工作区写者（包括后台进程）已经退出。调用方负责设置截止时间，状态未知时回收整个沙箱。

`read` 成功后向 stdout 输出原始字节。`write` 从 stdin 读至 EOF，提交并同步后向 stdout 返回 `written\n`。退出码 0 确认成功。退出码 1 表示操作或传输失败，stderr 提供固定错误码。退出码 2 和 `E_COMMITTED` 表示文件内容已发布，但后续同步或确认失败。写入者在未知退出或未收到完整确认时应先核对结果，避免盲目重试。读取者只消费成功退出时的完整输出。

写入在同目录创建 0600 临时文件，先同步数据，再原子发布。复核目录链和文件身份可发现部分意外变更。提交和清理依赖可信串行前提。清理仅在确认临时文件身份时尽力执行。目录、描述符或文件系统故障可能留下临时条目，此时由上层回收沙箱。tmpfs 文件在沙箱回收后消失。

Linux 内核与 seccomp 需允许 `openat2`，文件系统须支持新目标使用 `RENAME_NOREPLACE`。非 Linux 构建在合法调用时返回 `E_UNSUPPORTED`。真实 Kiri 镜像中的传输及挂载边界由 #9 验证。参见 [Phase 0 指南](../../docs/phase0.md)。
