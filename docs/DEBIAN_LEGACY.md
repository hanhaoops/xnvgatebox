# Debian 10 / 11 兼容

2026-12-16 开发范围：为 Linux amd64、systemd 的 Debian 10/11 增加统一安装、更新和卸载支持，保留现有 Debian 12/13、Ubuntu 和 CentOS Stream 行为。CentOS 7/8 不在本轮范围。

Debian 11 使用系统 Python；Debian 10 在项目专用目录构建并验证固定 CPython，不替换系统 Python，不混装其他发行版的软件包。缺失的 SSTP 客户端从固定源码构建本机 DEB，匹配当前 PPP ABI。原有凭据、目标数量和开关保持。

旧系统失效的软件源仅识别标准 Debian 条目并保存原文件，再使用签名校验的 Debian 官方归档；不关闭 TLS、包签名或全局有效期检查，不覆盖第三方仓库。

Debian 11 的安全套件名为 `bullseye-security`；部分系统镜像误沿用 `bullseye/updates`。安装器会纠正官方安全源中的该名称，也处理已被 v0.10.0 迁移到官方归档的错误条目，保留首次备份和签名选项。Debian 10 的 `buster/updates`、第三方源及其他发行版不作此转换。

旧内核无法用 pidfd 清理遗留进程，因此受管 VPN 子进程增加独立 PID namespace 和父进程退出联动：namespace 的 init 退出时由内核结束后代。init 保持独立且不降权，以免 SSTP/PPP 变更 UID 时清除父退出信号；管理器保持创建线程存活，直到 init 退出。恢复只删除已确认无进程的本实例资源；无法确认的旧残留仍拒绝清理，不按模糊 PID/进程名杀进程。

OpenVPN 2.4 与 2.5+ 分别使用其支持的密码协商参数。检测、订阅、故障阻断与恢复标准保持一致，不生成伪通过，也不将 unknown 称为家宽。

验收包括发行版依赖、实际订阅 HTTPS、新装/更新身份保留、关闭意图保留、取消/异常退出后子进程清理和卸载；共享新内核的容器验证与旧内核验证分别记录。CF 与 3x-ui 不修改，只有完整验证通过后才发布支持声明。

八系统容器矩阵和原生 Debian 10／Linux 4.19 的完整流程已通过 [49702210572](https://github.com/hanhaoops/xnvgatebox/actions/runs/49702210572)。原生虚拟机使用 2 核、2 GiB；未将它称为 1 GiB 内存测试。实际订阅使用本机 VLESS/REALITY 连接并验证 HTTPS 出口和内容，合成来源用于恢复测试，未将其当作真实 VPN Gate 可用节点。失败轮次与完整边界见 [验收记录](evidence/github-debian-legacy-20261216.json)。兼容旧系统不代表恢复其上游安全维护。
