# ADR 0002 · Phase 0 Go File Helper 的 Linux 系统调用

仓库维护者于 2026-12-13 批准在 #2 的 Linux 原型中使用 `golang.org/x/sys v0.35.0`。项目的 Go 模块基线为 1.23.0。发行版和 Docker / MCP SDK 由 #8 审批及锁定。[Issue #2 实施 Plan](https://github.com/hutong236/sandbox-for-hulane/issues/2#issuecomment-7672377838)

使用 `unix.Openat2` 与 `unix.Renameat2` 获取随架构生成的系统调用定义。对可信工作区根以下的路径启用 `RESOLVE_BENEATH`、`RESOLVE_NO_SYMLINKS`、`RESOLVE_NO_MAGICLINKS` 和 `RESOLVE_NO_XDEV`。创建目标要求 `RENAME_NOREPLACE`。内核、文件系统或 seccomp 拒绝所需能力时操作失败。真实节点的兼容性待 #9 核验。

Go 1.23 的标准库没有原型所需的接口。v0.35.0 的模块要求 Go 1.23.0，许可证为 BSD 3-Clause。仓库使用 go.mod 和 go.sum 锁定版本及校验和。Go 漏洞库中的 GO-2022-0493 已在此版本之前修复。GO-2026-5024 涉及 Windows 包，原型仅在 Linux 文件中导入 `golang.org/x/sys/unix`。[模块版本](https://go.googlesource.com/sys/+/refs/tags/v0.35.0/go.mod) · [许可证](https://go.googlesource.com/sys/+/refs/tags/v0.35.0/LICENSE) · [GO-2022-0493](https://pkg.go.dev/vuln/GO-2022-0493) · [GO-2026-5024](https://pkg.go.dev/vuln/GO-2026-5024)

回退通过原型 PR 或其提交完成，同时撤回依赖及构建入口。生产文件操作仍以 G0/G2 的实机证据及独立审查为准。
