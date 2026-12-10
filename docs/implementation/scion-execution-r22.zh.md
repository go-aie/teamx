# Scion 执行 R2.2：普通 Room 与产品闭环

日期：2026-12-10。对应[多用户仓库执行方案 R2.2](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md#r22普通-room-开发与产品闭环)。**R2.2 候选范围通过，R2 完成。** 真实 Linux／平台／模型／浏览器组合结果见下文。R3、Linux 协作和既有服务升级独立处理。

## 实现范围

- [Space 装配](../../internal/room/space_runtime.go)仅在内部验收显式设置 `workspaceCandidate` 时，为真实 User／Space 绑定当前受信 Factory 的 Workspace 命令能力；绑定先于 retained Agent release 选择。该字段没有 HTTP、CLI 或 Space 设置入口，常规装配保持关闭。
- [成员工具](../../internal/room/workspace_member_command.go)复用原工具授权、账号快照、Call、HTTP／NDJSON、取消和结清 owner。仅普通 Room 的匹配 Membership 获得自己的受管 Scion 副本；外部目录不获得新增授权。每次业务启动前复核冻结成员路径及原生仓库身份，version／whoami 使用本次独占私有目录。成员可使用同 origin 的另一条显式连接，不强制继承 clone 的 profile。
- Scion adapter 的可选 `WorkspaceArguments` 仅由已准入的隔离成员副本选择。允许日常开发、显式提交、任务分支发布及 Review；成员 `-C`（含组合短参数）、clone/import、登录、配置、daemon 和自更新仍拒绝。执行层继续核对物理路径、符号链接、硬链接、挂载和授权上限，没有 native fallback。
- [Workspace 判断](../../internal/room/workspace_command.go)共用于准备和产品能力。响应增加最小的 `repository_kinds` 类型列表；[原页面](../../internal/web/assets/features/workspace.mjs)只提供可用类型，旧表单提交不可用类型也被拒绝。`managed_repositories` 保留为摘要，不连带开放 GitLab 仓库 OAuth 权限。
- [通知仓库关联](../../internal/room/notification_workspace.go)沿原 offer／intent／operation／retry 接通候选 Scion，保存通知与仓库初始化仍分别结算；目标推进时再次核对能力。原回执、失败现场、成员 Session 切换与配置事务不重建。Linux 协作创建、动态准备、启动和执行原门禁保持。

个人版保留 native／wrapper 程序选择、逐次身份核验、临时材料与 cwd 行为；其他平台不获得 WorkspaceArguments。没有新增缓存、Runner、任务数据库、通用授权层或个人版 SRT 要求。

## 组件和静态验证

- Room 定向 integration race 通过（66.576 秒）：Scion Workspace、准备／重试、原通知关联、成员独立 cwd、修改原生仓库身份后的拒绝、缺失后端、Git 及协作拒绝。
- 平台、Process、Scion adapter、Catalog 和 SRT 的 Workspace／Arguments／Command／Guidance／Policy 定向 race 通过。
- 原 hosted 组合与双 owner／Space 撤权回归通过（9.716 秒）；共享测试请求助手改为使用实际配置的 public origin，原固定 origin 夹具行为保持。
- 16 项受影响 Web 入口测试全部通过，覆盖只显示 Scion、陈旧 Git 表单拒绝、原失败／重试／刷新与个人流程。此项是 DOM 组件证据，不代替 Chromium。
- 架构边界检查通过。Linux `integration,e2e` 原生测试二进制编译通过。
- 默认 vet 仍由六条既有 `RepositoryEvidence` 非具名字面量告警阻断；保留原日志，不修改无关测试。`go vet -composites=false -tags=integration` 的其他检查通过。

## 实际组合与证据

正式 opt-in 入口为 [TestScionRestrictedRoomRealDevelopment](../../internal/room/workspace_room_linux_real_test.go)：普通 UID、空 capabilities、NoNewPrivileges、独立 systemd unit；原多用户登录准入、SpaceRuntime、首次模型验证、Room、Store、DSH、SRT、平台账号、工具和准备 owner。身份 Provider 是受控测试实现，平台与模型使用真实服务。只为测试 Space 复制已有选定凭据，不打开原业务 Space。

[Chromium 驱动](../../internal/room/testdata/scion_restricted_room_browser.cjs)从原成员页面选择真实仓库及「同时设为工作仓库」，观察准备失败，沿原 OperationID 显式重试，刷新后核对通知关联及工作副本。失败注入仅在一条 clone 派发前返回已结清失败；探针核实原失败 operation、空目标和无准备进程后才清除该测试 marker。它不代表平台故障或未知写入自动恢复。

开发与独立评审均由原普通 Room 成员执行，任务只写 demo 仓库的新任务分支，禁止合入、关闭或改写 main。首版显式 author／paths commit、land、Review 创建；修正继续原任务分支与 Review，核对 revision／full head 变化；独立 reviewer 使用自己的副本精确 detach，测试后发布版本化普通评论。Linux 协作不参与。

私有证据目录：`.local/scion-execution-r22-20261210/`。冻结源码与产物只部署到独立测试目录；日志、截图、凭据及私有 JSON 不提交。早期登录 origin 的夹具接线失败保留原回执，发生在真实模型和平台写入之前。

早期候选的部分开发与首次评审已经产生真实任务分支、Review 和普通评论，保留其原结果；没有合入或关闭。后续探针改用正常的统一输入装配，并明确 Python 文件名采用下划线。各候选的 Room、分支和实际结果分别保存在私有记录中，不把早期部分成功拼成完整闭环。

一次恢复探针中途替换了辅助二进制，旧模型验证记录与程序摘要失配，触发执行兼容性拒绝。恢复原摘要并继续原轮换操作后，新一代 Session 缺少模型快照，成员继续暂停；该候选未恢复，失败回执保留，不计作恢复通过。后续普通开发组合从启动到结束固定同一组产物；产物升级、Session 兼容与故障组合仍由 R3 单独核对。本轮没有修改这些恢复门禁或手工补写模型快照。

## 最终结果

固定候选的 `TestScionRestrictedRoomRealDevelopment` 通过，整体 450.12 秒，外层命令退出码 0。首次真实模型验证 7,907 ms；使用 scn 0.1.33、Node 26.13.1、SRT 0.0.83 与 DSH 0.2.3-alpha.4。只替换独立提取目录中的 helper／wrapper，不运行安装器。身份 Provider 为受控测试实现，真实外部 SSO 不计作本轮证据。

| 出口 | 实际结果 |
| --- | --- |
| 原通知与初始化 | 浏览器选择实际授权仓库并关联 Workspace；一次 clone 派发前失败，核对空目标及结清后，原 operation 显式 retry 完成三个成员副本 |
| 页面与刷新 | 原设置页只提供 Scion；刷新后配置和通知关联保持 completed；桌面及 390×844 手机视口无页面错误、无横向溢出 |
| 首版开发 | developer 创建唯一任务分支，修改两个 Python 文件、运行 4 项测试；显式作者及路径 commit、land 后核对远端 full head，再创建 Review revision 1 |
| 首次独立评审 | reviewer 在自己的副本精确 detach revision 1 head；检查文件和差异，运行测试，重读版本后发布含 full base／head 的普通评论 |
| 同一 Review 更新 | developer 增加忽略 `None` 及两项测试，显式提交并发布同一任务分支；对同一 Review 执行原生 push，revision 1→2，full head 改变 |
| 二次独立评审 | reviewer 精确切到 revision 2 head，核对 detached／base／head／pending，6 项测试通过，发布对应版本普通评论 |
| 独立结果核对 | 测试退出后另用原生 scn 读取两次 show、Review、评论及分支；提交作者和两个路径准确，两个版本评论包含对应 full base／head；同一 Review 保持 open，`approved`／`landed` 均为 false，main 未变化 |

最终 reviewer 副本由独立 Python 进程再次执行 `unittest`，6 项通过：空列表、正数、负数、正负混合、整数中包含 `None`、全部为 `None`。这项结果与模型自报分别保留。

日志与浏览器结果为 `linux-development-16.log`、`linux-result-16.json`、`browser16/`；`evidence16/` 保存原生远端回执、Room／Session 元数据和三份 DSH 压缩日志。完整账号、Room、Review、任务分支及 full head 身份只保存在这些本地私有材料中。

## 产物与收尾

冻结 2,990 个源码／资源文件；正式命令 helper 从冻结 11 构建，候选测试进程从冻结 16 构建，其间只修正验收探针。成功候选从启动至退出保持相同 helper／wrapper／原生程序及描述符。此前曾变更程序的候选及其拒绝结果独立保留。

| 输入 | SHA-256 |
| --- | --- |
| `source16.tar.gz` | `a78bb084ebba559b5d9909758036bbc4d543f22757fa524f8cd4bc5e93285c87` |
| `room16.test` | `4d51ef6ddead483b37bfd05c8d7ab073e8ee350aabc59be24841c1c12ea019c7` |
| `teamx` helper／CLI | `974be9bcd74a55a197aa4419496c3932cad8da0d6215753b26f2d7fda7ac3390` |
| `teamx-scion` wrapper | `4a4ad169642ec0f48ef2da446699c24e44ac814ffe4a39774ea618bf556a057b` |

`source-comparison16.json` 逐文件核对本单元的 19 个代码／测试文件。三个共享文件还包含并行协作任务新增的 Lead 字段、发布调用或指导段落；`source-owned-hunks16.json` 单独比较这些增量，本单元代码块保持一致，不将整个当前脏工作区声称为已执行快照。最终探针编译及真实组合通过；当前共享代码的指导与成员工具补跑亦通过。

`verified.json` 核对 76 份保留材料（包括解压后的 DSH 日志）未包含复制的 Scion／模型凭据，远端测试进程无残留；既有服务仍 active，MainPID、启动时间、可执行路径、unit 摘要和 NRestarts 与执行前一致。归档取回后复核摘要，再扫描 178 份本地回执，删除独立 Linux 目录、本机／远端复制凭据及 9 份临时 cookie 文件，关闭本轮 SSH 隧道；`cleanup.json` 保存收尾结果。平台上的任务分支和未合入 Review 保留原结果。

R2.1 的准备与基本恢复、R2.2 的普通开发及产品闭环分别通过。R3 的并发／故障／升级兼容／原流程完整组合尚未验收，常规部署、Git 和 Linux 协作保持门禁；本轮不声明普通 Room 首批支持。
