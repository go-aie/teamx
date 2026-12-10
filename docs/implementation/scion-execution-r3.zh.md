# Scion 执行 R3：首批组合与原流程回归

日期：2026-12-10。对应[多用户仓库执行方案 R3](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md#r3首批组合与原流程回归)。**R3 首批冻结组合通过，R0–R3 完成。** Git、Linux 协作、整个多用户发行门槛与日常服务升级分别保留。

## 改动与恢复合同

[SpaceRuntime](../../internal/room/space_runtime.go)在受限部署明确选中并验证 SRT、具备当前服务的受保护 CLI 时，绑定真实 User／Space 的命令及单成员 Workspace 能力。移除 R2 的内部候选开关；可用类型仍由所选平台、`WorkspaceApplication.Isolated`、私有临时根及两项执行能力共同判断。没有新增用户配置。Git、Linux 协作、未受管目录及缺能力拒绝保持，个人版仍走原 native 路径。

命令能力先于 retained Agent release 选择绑定：旧 Agent 的 DSH、CLI、策略与 Session 继续保留，Scion 工具及内部核验使用当前可信服务程序，不随旧 Agent 切回旧程序。

[持久结清回执](../../internal/execution/command/recovery_linux.go)补充产生回执的 reaper boot ID、PID 和启动时间，恢复时必须与原准备记录完全匹配。此前只检查 `settled`，无法拒绝另一调用／进程身份的错配回执。本次同时验证原生 PID 的当前 incarnation；PID 已被复用时不向新进程发送信号。

starting 的 spawn／身份记录缺口、强杀 reaper、缺失／损坏／身份错配的回执继续保留原责任并拒绝重试，进程消失不是结清证明。旧候选的无身份回执也不自动获准；本次不迁移日常服务或改写旧现场。只有可信回执与原执行身份相符，且该执行已消失，才允许原 operation 的显式恢复。未知写入沿原结果核对，执行层不重放。

[命令 supervisor](../../internal/agent/srt/command_supervisor.mjs)在读取可信原生结果之后、清理代理之前核对本次私有 HTTP／SOCKS 本地 socket。锁定 SRT 原先只记录 relay 异常退出日志；本次将失效 relay 明确回报为 `sandbox_supervision`，不再伪装成业务退出码。核对只连接本次本地代理，不访问远端或新增认证请求；原核验次数和预算保持。

## 验证入口与分层

- [命令故障组合](../../internal/agent/srt/command_faults_linux_real_test.go)：实际 SRT，双 Space／四成员并发，同伴材料拒绝及一侧取消；精确终止本次 Node supervisor 或 HTTP socat relay，等待后代／代理／I/O 结清。写入后故障用独立合成文件证明只核对结果、不自动重放，不把它算作真实平台远端写入。
- [强杀调用方](../../internal/agent/srt/command_caller_kill_linux_real_test.go)：核对调用进程确实收到 SIGKILL，独立新 owner 只在存活 reaper 完成后才接受原身份回执。
- [强杀 reaper](../../internal/agent/srt/command_unsettled_linux_real_test.go)：独立子调用保留原 running 记录及合成凭据；没有结清回执时不返回、不释放。测试最终以外层隔离环境清理，不声称产品自动修复。
- [恢复身份](../../internal/execution/command/recovery_linux_test.go)：活跃身份、错配／无身份回执、starting／缺记录，以及模拟 PID incarnation 复用。PID 复用采用实际活跃无关进程与受控旧身份记录，不声称内核实际循环分配过同一 PID。
- [首批普通 Room 组合](../../internal/room/workspace_combination_linux_real_test.go)：正式多用户准入、SpaceRuntime、普通 Room、真实模型／DSH／SRT／Scion，两个 owner／Space、原成员副本、旧 CLI 与 retained release。before／after 是两个独立进程，复用同一数据根、Room、Membership、generation 和冻结模型快照。
- [浏览器](../../internal/room/testdata/scion_combination_browser.cjs)：对两个 Space 分别验证桌面／手机、刷新／重进、原 Room 和实际 Workspace 身份及可用仓库类型。

身份 Provider 为受控测试实现；真实平台仅使用复制到隔离 Space 的指定账号，模型使用复制的指定凭据，不打开既有业务 Space。当前测试账号的两个 Space 使用独立复制的同一指定 Scion 账号；不同凭据换号／注销隔离继续复用原定向回归。普通 Room 的真实开发、任务分支／Review 两次 revision 和准确 head 独立评审沿用 [R2.2](scion-execution-r22.zh.md)未受影响的业务证据；本轮对改变的准备、执行、结清和恢复接缝分别补验。C5 的个人协作基线按实际变更复用，Linux 协作留 R4。

## 冻结与早期探针

初始冻结期间，工作区有独立协作 UI 的并行改动：新模块 import 已进入快照，但该模块尚未进入资源清单，浏览器返回 404，页面停在加载状态。本轮不修改这组 UI 工作；最终候选复用 R2.2 `frozen16` 的完整、已验证 Web 资源，R3 的平台／执行／恢复代码单独冻结。当前工作区的并行 UI 不在本轮整体验收声明中。

早期探针还触发当前部署 launcher 与历史 Space launcher 的正确分离拒绝、后台 busy、撤权参数／准确版本冲突；这些测试假设已修正。首次真实 Session 建立后，SSH 隧道和浏览器选择失败的回执保留。后续显式继续同一 Space／Room／Membership／generation，读取原快照核对，未新建 Room 替代恢复、未补写模型快照或重做初始化。

## 结果、产物与收尾

固定组合为 Linux amd64 standard、scn 0.1.33、Node 26.13.1、SRT 0.0.83、DSH 0.2.3-alpha.4。真实 SRT 测试全部以普通 UID、空 capabilities、NoNewPrivileges 和独立有界 systemd unit 运行。身份 Provider 为受控实现，不计真实外部 SSO；截图中的更新流断开提示保留，本探针仅以原 HTTP 读取核对刷新／重进，不将它计作 SSE 重连恢复证据。

| 验证 | 结果与实际边界 |
| --- | --- |
| Linux 命令合同及故障 | `run14-faults.log`，58.96 秒，五个顶层入口通过；原 16 项合同、双 Space 四成员、一侧取消、Node／HTTP relay 故障、调用方 SIGKILL、reaper SIGKILL 责任保留和回执恢复分别核对 |
| 代理故障修复 | 早期实测仍返回原生退出 5；修复后为 `exit_code=-1`、`failure=sandbox_supervision`，结清后才返回，业务结果不重放 |
| 正式消费者和准备 | `run14-workspace.log`，65.16 秒；CLI／HTTP、账号、通知、REST 内部核验及 Workspace 准备通过。正式消费者 19.23 秒；准备流程 44.95 秒，最后三成员成功准备 11,451 ms，离线 revisit 小于 1 ms；原核验／查询／准备预算保持，无缓存或检查次数优化 |
| 原 Room 前后两进程 | `run14-combination-before.log`／`after.log`，122.71／139.74 秒；前半段显式继续既有验收数据，后半段另启独立进程；两名 developer 的 Room／Membership／generation／Session ID 和模型快照字节完全相同，runtime epoch 更新，真实模型回复先前代码 |
| 当前命令与保留 release | 原模型建立时使用早期候选；最终核心使用另一个受保护 current release，Agent 保留旧 DSH／CLI。旧 CLI 调新宿主、当前 Scion 程序和四成员并发通过；没有覆盖旧程序或修改模型快照 |
| 在途撤权 | 在正式 tools run 后、真实 SRT 内注入一条受控等待 workload，原核验和 Call 保持；另一 Space 先完成真实 scn status，然后准确撤权取消、结清并拒绝后续旧 CLI，再按真实回执版本恢复原授权。这不冒充真实远端慢写取消 |
| 浏览器 | 两个 Space、两阶段、桌面／手机各三次导航／刷新／重进，四份浏览器报告通过，无 page error／横向溢出，原 Room 与 Scion Workspace 身份保持；八张截图留本地 |
| Linux 恢复组件 race | 回执绑定、活跃进程与模拟 PID incarnation 复用通过。此纯组件编译／race 使用有权读取既有 Go 工具链的管理员，不能替代上面的普通 UID SRT 证据 |

平台／Process／Scion adapter 全包 race，Room 的 Workspace／Call／账号／撤权、原 C5 受影响合同、协作 Runner、SRT／DSH 兼容恢复定向 race，以及架构边界检查通过。个人版 native 的程序选择、逐次核验、输入输出、退出／取消与临时材料保持。17 项受影响 Web 测试和 e2e 编译通过。

较宽的首次 Room 批次超时，并发现裁掉通知能力的旧测试夹具仍保留通知指导示例；夹具同步裁掉对应声明后单项及定向回归通过。默认 Linux vet 仍有七处既有 `Author` 非具名字面量告警；命令／SRT vet 和 Room 的 `-composites=false` 其他分析通过，不将其写为默认全量 vet 通过。最终 `git diff --check` 通过。

私有证据目录为 `.local/scion-execution-r3-20261210/`，不提交 JSON、日志、截图或凭据。最终 3,009 个源码／资源文件来自 `source14.tar.gz`；helper 与测试程序来自这一固定快照，外部 Chromium 驱动单独记录摘要。与 R2.2 的五个实际消费者／Workspace 业务文件逐文件相同；新准备、监督与正式装配接缝另验。不把当前其他并行 UI／指导改动声称为这个产物。

| 产物 | SHA-256 |
| --- | --- |
| `source14.tar.gz` | `5ed303e8521f5015d1a8f9d5cc7a41cb3125a3d5d21f83b13cccaac86cc89628` |
| 当前 `teamx` helper／CLI | `182ed0665be18bbf285685bbc70888fc6d3ac2e0532e2d2bbbef51a99c1879b9` |
| `room14.test` | `b4eb13785806470baa2f9951db0c704f88435a3909d21340276a7ceb8219e48a` |
| `srt14.test` | `0c846ec5c5bfb9114e99d5fd620cfdbda10879bb4bec727be954e39d32672609` |
| 保留的旧 CLI | `bab383af235eb977991cdbfd7086be6f27159c200189fa4bec4490532492bddf` |

`verified.json` 扫描 55 份远端归档材料，未发现本次复制的真实 Scion／模型凭据；原两个 Session 的身份与快照独立复核通过。取回并核对归档后，扫描 223 份本地文本回执，删除复制的本机／远端凭据、四份 cookie 输入及整个独立 Linux 目录，候选进程无残留。`cleanup.json` 保存收尾结果。

Linux 日常服务一直 active，MainPID、启动时间、可执行路径、unit 摘要和 NRestarts 与执行前一致。Mac 日常服务本轮也未安装或升级此候选。安装／升级链按未受影响的 C5 基线复用，本轮只在独立提取目录运行，不声称重新执行过完整安装器。R3 的普通 Room 首批冻结范围完成，R4 仍独立开放。
