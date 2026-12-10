# Scion 执行 R2.1：Workspace 准备与基本恢复

日期：2026-12-10。对应[多用户仓库执行方案 R2.1](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md#r21workspace-准备与基本恢复)。**R2.1 候选范围通过：Workspace 执行接缝、准备事务和基本恢复已完成。** R2.2 产品入口、真实平台开发闭环、R3 故障组合及 Linux 协作均未交付，R2 尚未完成。

## 实现

| 接缝 | 行为 |
| --- | --- |
| [Scion Workspace](../../internal/app/builtinplatforms/scion/workspace.go) | 多用户使用 Space 受信临时根；同一份独占凭据快照用于 version、whoami 与业务；个人版继续原 native 程序和系统临时目录 |
| [Workspace 准备](../../internal/room/workspace.go) | 仅隔离候选预建成员独占空目标，以该目标为 clone cwd；保留原 clone-pending、失败现场、配置提交与 retry owner |
| [Room 执行桥](../../internal/room/workspace_command.go) | 复核冻结 operation／有效配置中的成员路径；远端核验使用本次私有 cwd；工作副本命令只获得一个成员目录，未授权的父目录或同伴副本被拒绝 |
| [SRT 命令策略](../../internal/agent/srt/command.go) | 新增显式绑定一个 Workspace 的命令能力；普通 Commands 仍只接受私有材料；沿用物理路径、权限、挂载、预存硬链接／符号链接和扫描上限检查 |
| [命令监督](../../internal/execution/command/supervised_linux.go) | 沿 preparation tracker 回报 starting、可信 running 和 settled；原 reaper 继续拥有后代／代理／I/O 结清，调用方丢失时仍清理本次 supervisor scratch |
| [准备记录](../../internal/room/workspace_records.go)与[恢复核对](../../internal/execution/command/recovery_linux.go) | 在原 operation 中增加 boot ID、原生 PID 启动时间、宿主私有回执路径及本次材料路径；旧 native PID 记录继续按原合同处理 |

候选能力通过内部 `serviceConfig.workspaceCommands` 显式注入，绑定当前受信 Factory 和真实 User／Space。常规部署装配保持未启用，因此页面、普通成员 cwd／工作副本工具、通知仓库关联、Git 和 Linux 协作门禁均未开放。R2.2 再接产品入口；不以选入 Scion 或 `ManagedProgram` 自动启用。

没有新增 Runner、执行数据库、授权对象、账号缓存或个人版优化。R1b 的逐次 version／whoami 和原 8 秒身份核验预算保持。Workspace 的业务／Call 和配置事务仍由原 owner 结清。

## 启动记录与恢复

1. 宿主创建独占回执文件，在启动进程之前持久化 starting。文件位于 Space 私有根的另一个独占子目录，不在命令的读写授权中。
2. 启动后直接从 Linux `/proc` 取得 reaper 的 PID、boot ID 和启动时间，写入原 operation 的 running 记录；不接受业务 stdout／stderr 提供身份。
3. 进程、后代、代理和父侧 I/O 均结清后，tracker 才清除 Preparation，再由原调用清理凭据并 Finish。记录写失败会取消并等待已启动命令，保留失败结果。
4. 调用方突然退出后，reaper 可继续完成原调用并同步写入持久结清回执。恢复仅在回执为 settled 且原身份的 reaper 已消失时允许显式 retry；单独的 PID 消失不算结清。
5. retry 只清理已核对的本次私有材料和回执目录，保留成员副本及 clone-pending。缺失／损坏回执、仍在运行或仅有 starting 的记录继续阻止恢复，不猜测、不发信号给记录中的 PID、不自动重放。

可信身份、回执与私有材料路径只持久化在原准备记录中，Workspace HTTP 视图仍只返回既有 phase／PID。回执恢复的权限核对和公开投影均有实际入口断言。reaper 的 scratch 清理仅对带持久准备跟踪的调用启用，未跟踪命令继续由原调用管理临时目录；原故障注入合同也保留。

starting 的 spawn／身份记录缺口、强杀 reaper、断电、PID 复用及多 Space 故障组合继续留在 R3；本单元没有将这些保守拒绝改为自动恢复。

## 验证入口与证据范围

- [组件与原事务回归](../../internal/room/workspace_command_integration_test.go)：受限候选的预建目标、最小授权、部分失败、marker 阻止重放、正常管理器重启、同 operation 显式重试、已完成副本保留和离线 revisit。
- [策略回归](../../internal/agent/srt/command_policy_test.go)：普通命令不能获得 Workspace；绑定副本不能授权同伴、父目录、Space／临时根；拒绝预存符号链接和硬链接。
- [Linux 正式 Workspace 接缝](../../internal/room/workspace_command_linux_real_test.go)：正式 apply／retry／后台准备、真实 SRT／wrapper／锁定 scn、原生非空 clone、准确 endpoint／规范仓库名／base、准备取消、running 记录、工作副本 status、同伴／原 profile／Room 配置访问拒绝和本地 revisit。
- [Linux 调用方丢失](../../internal/agent/srt/command_recovery_linux_real_test.go)：子进程在持久化 running 后直接退出；新进程等待孤立 reaper 的真实结清回执，损坏回执仍拒绝。

Linux 使用普通 UID、空 capabilities、no-new-privileges、nice 15 和有外层时限的独立 unit，在日常服务之外运行。固定组合沿 R0／R1：Linux amd64 standard、scn 0.1.33、Node 26.13.1、SRT 0.0.83。复用已核对摘要的 C5 归档，仅在本轮独立提取目录放入当前 helper／wrapper 和测试 workload，不运行安装器。

远端为临时 TLS／gRPC fixture；合成 PAT、subject 和 changeset 身份不对应真实平台账号。非空 fixture 通过真实锁定 CLI 的对象协议下载一个具有正确 BLAKE3 摘要的 tree／blob，核对真实 `.scion` 元数据和文件内容；不是伪造工作副本目录，也不等于真实 Scion 服务的编码／提交验收。Session／模型组件使用既有 `controlledActivationFactory`，本轮没有真实模型或浏览器验收。真实平台开发随 R2.2 产品闭环另证。

本轮修复了 Workspace 清空继承环境时的空 CA／原生依赖覆盖值被命令策略误拒绝的问题；空值现在被忽略，非空路径仍须受信。保留早期拒绝记录。fixture 同时明确采用 scn 0.1.33 的 `user/...` 规范仓库名，未放宽产品仓库身份核对。

本地私有证据位于 `.local/scion-execution-r21-20261210/`，不提交日志、JSON 或临时凭据。最终结果、摘要及收尾回执见下节。

## 结果与停止点

最终 `TestScionWorkspaceSRTPreparation` 通过，测试整体 41.38 秒。`linux-workspace-09.log` 覆盖先失败、重启不重放、marker 拒绝、显式重试、准备取消、最终三成员完成和每个副本的原生 status；同时核对准确 endpoint／规范仓库名／base、非空 README、公开响应不暴露私有恢复材料，以及同伴／原 profile／Room 配置不可读。

| 新增负载 | 实测 |
| --- | --- |
| 最后三成员准备，含原核验、SRT 启停、配置提交和受控 Session 装配 | 8,838 ms |
| 三条成功 clone，仅业务命令，含各自 SRT 启停／结清 | 651／735／618 ms |
| 三条工作副本 status，仅业务命令，含各自 SRT 启停／结清 | 622／728／697 ms |
| 离线本地 revisit | 小于 1 ms，日志取整为 0 ms |

首次受控失败从 apply 开始到结清为 11,389 ms；operation 的 `preparing=21,694 ms` 是失败、取消与最终重试的累计值，不能当成单次成功耗时。原 8 秒身份核验和 5 分钟准备命令预算未改变，也没有缓存或减少 whoami。上述合成小仓库时延不是生产远端延迟或大仓库承诺。

`TestCommandSRTPreparationRecovery` 通过，10.95 秒：实际调用方退出、孤立 reaper 结清、可信回执恢复、损坏回执和临时根权限变化拒绝。原 `TestCommandSRTContract` 的 16 个子项全部通过，18.31 秒，覆盖真实退出／signal、字节流、反压、取消、后代、控制 FD、伪造回报、supervisor 强杀、策略拒绝及双 Space／socket。日志分别为 `linux-recovery-09.log`、`linux-contract-09.log`；早期失败回执保留，没有改写成通过。

同一最终候选的 `TestScionCommandFormalToolRead` 再次通过，16.27 秒，原 CLI → HTTP／NDJSON、账号 HTTP、通知、服务 REST 准备和身份复核仍核对 15 条命令及原 Call／凭据寿命；记录为 `linux-formal-09.log`。这也复核了未启用 Workspace fixture 时原默认消费者行为。

最终冻结 2,972 个源码／资源文件，实际 helper、wrapper、锁定 scn、Node 和 SRT 与描述符核对。源码清单和完整输入摘要保存在 `source-files.json`／`expected.json`；代码冻结后只补文档。

| 输入 | SHA-256 |
| --- | --- |
| `source.tar.gz` | `1c7eaacc3d748a936dc72d9404edf4142873bc2fde0da8ed0ed3dbaa30ef7cdd` |
| `room.test` | `6bf1fb640fa90630388ad3691860c5d645285bec476d8295421026b4aea0fb2c` |
| `srt.test` | `27be9bc8fa5041146b84069fd8bdd3bdcdaa034b6ff5d44effc9b1c4f41d9c5d` |
| `teamx` helper／CLI | `f6b23fee49fc6c8b28cde829108c2ef7b5c024655127b3005ccf1ee3ed4e8704` |
| `teamx-scion` wrapper | `4a4ad169642ec0f48ef2da446699c24e44ac814ffe4a39774ea618bf556a057b` |

本机平台／工具／Scion Workspace 全包 integration race、Room Workspace／Preparation／Command／Call／PreparedAccount／协作准备及拒绝定向 race、SRT／DSH 定向 race、架构边界检查和 e2e 编译通过。公开投影改动后补跑准备／恢复／记录定向 race，通过。默认 Linux integration vet 仍被六条既有 `Author` 非具名字面量告警阻断；未修改这些无关测试。`go vet -composites=false -tags=integration` 的其他分析通过，未将它记作默认全量 vet 通过。

收尾逐项核对 28 个本单元生产／测试／探针文件与冻结源码，全部一致；最终远端输入摘要也与本机一致。`verified.json` 证明测试进程无残留、私有根只剩测试预置 TLS key，既有服务仍 active，MainPID、启动时间、可执行路径、unit 摘要及 NRestarts=0 与执行前一致。取回回执后已删除该 key 和整个独立 Linux 测试目录，见 `cleanup.json`；未安装、升级、重启日常服务或修改已有 Space 数据，不将进程事实扩大为请求延迟没有波动。

不把组件、合成远端、实际 SRT 与真实平台／模型／浏览器证据混算；R2.2 与 R3 未完成前，不声明普通 Room 的 Linux 多用户首批支持。
