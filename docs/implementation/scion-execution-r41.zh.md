# Scion 执行 R4.1：多用户装配与单 worker 生命周期

日期：2026-12-10。对应[多用户仓库执行方案 R4.1](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md#r41多用户装配与单-worker-生命周期)。**R4.1 候选范围通过。**R4.2、整个多用户协作支持声明和日常服务采用仍独立。

## 实现范围

[部署能力判断](../../internal/room/collaboration_deployment.go)复用所选 TaskSource、隔离 Workspace、账号命令及成员目录命令能力，要求原 User owner 与 Agent 执行装配。`serviceConfig.collaborationCandidate` 只供本阶段隔离候选显式注入，不从环境、公共配置或 Space 设置启用。常规多用户部署仍拒绝协作；候选缺少执行能力、私有材料或所选贡献也拒绝。没有新增执行层、租约 owner、任务数据库、缓存或 native 回退。

创建、仓库 preflight、动态准备、启动、派发、继续和恢复使用同一能力判断，原 UI 的 options 投影沿同一判断。原 TaskClaims、TaskDeliveries、Runner、账号 Call、私有 claim、fencing 和技术接受／finish 继续负责业务；普通 Agent 的服务认领命令限制保持。

[目录授权](../../internal/room/workspace_command.go)在正式 Workspace operation 与已提交成员之外，识别原成员事务中本次新 worker 的冻结目录。新目录必须与原 Room／Membership／Assignment 和 preparing 事务一致，不授权父目录。原准备器仍只收到新成员，已有成员保留各自工具权限、工作副本及 Session。新成员提交后沿正常配置授权。

[动态成员事务](../../internal/room/collaboration_members.go)复用 R2 的私有准备材料、可信启动记录和结清回执。重入时仍先核对原执行身份及实际结清，再清理本次私有材料／回执并持久化原事务；未知、缺失或不相符的结清证据继续占有原责任。失败副本和 clone-pending 标记不被当成已恢复或自动覆盖。

## 可复跑入口

[TestScionRestrictedCollaborationSingleWorker](../../internal/room/collaboration_command_linux_real_test.go)是 Linux opt-in e2e，使用正式多用户选型、SpaceServer／SpaceRuntime、已注册的真实 User／Space 和原 HTTP 接口。身份 Provider 是受控测试实现；Scion、模型、DSH、SRT、wrapper 和工作副本均为实际执行。

```sh
TEAMX_SCION_R41_REAL=1 \
TEAMX_HOSTED_RELEASE=/absolute/protected/standard-release \
TEAMX_SCION_CONFIG=/absolute/isolated/config.toml \
TEAMX_SCION_ORIGIN=https://your-hub \
TEAMX_SCION_REPO=owner/demo \
TEAMX_SCION_SUBJECT=expected-subject \
TEAMX_SCION_TEST_CREDENTIALS=/absolute/isolated/credentials.json \
TEAMX_DSH_OUTPUT=/absolute/new-evidence-directory \
TEAMX_R41_LISTEN=127.0.0.1:38464 \
go test -tags=e2e ./internal/room \
  -run '^TestScionRestrictedCollaborationSingleWorker$' -count=1 -v -timeout=24m
```

真实写入只限新建的隔离 Epic／叶任务和任务分支。不重复使用失败目录；先检查原报告、原生对象及责任是否已结清。任务分支保留作证据，不合入 main，不部署。

同一候选最多一个 worker：先让停止探针启动实际前台 Python 子进程，经原 stop 取消／释放／退役；再为编码任务创建新 Membership，暂停其前台子进程，等待原维护周期的真实 heartbeat，继续实际编码／测试／显式 commit／land 和准确交付。已有交付经原暂停后，在同一测试进程内完整关闭并重建 hosted 服务，核对同一交付和原 Turn，无新模型回合；这不是两个 Linux 进程之间的强杀／重启验收。另建普通 Room，先沿原 open 打开服务，再以正式 Workspace 准备取得新的远端副本，核对准确 commit 并独立执行 unittest，再由原技术接受／finish 关闭任务、退役成员。

该入口不把顺序的两个新 Membership 算作并行 worker；真实并行、双 owner／双 Space、慢 clone 下续租和扩展故障组合仍由 R4.2 验证。

## 定向回归与证据边界

[候选集成测试](../../internal/room/collaboration_deployment_integration_test.go)覆盖缺候选授权／Agent 后端／账号命令／成员命令／私有根／owner 时，在远端读取和新责任前拒绝；也核对原 UI options、动态 preparation tracker、只克隆新成员、父目录拒绝、同伴文件／原目录权限保持及恢复门禁。这组测试使用确定性 CLI，不替代真实 SRT 或模型证据。

平台与原 Runner 全包 race、Room 协作定向 race、架构边界、e2e 编译及 Room 的 `-composites=false` vet 已执行。最终协作批次 138.249 秒通过；参数诊断／指导定向 race 19.280 秒通过，Scion／tool 全包 race、架构检查及 e2e 编译通过。默认全量 vet 的既有 composites 告警不在本轮消除，Room 使用 `-composites=false` 的检查通过。未改变 SRT supervisor、原 Process／账号核验、任务源、DSH 恢复或个人版 native 程序选择；适用的 [C5](scion-collaboration-c5.zh.md)和 [R3](scion-execution-r3.zh.md)证据按未受影响范围复用，不重做全档位矩阵。

首轮真实探针成功初始化多用户模型并创建协作，但 Workspace operation ID 使用了不符合原接口格式的字符串，被正确拒绝。探针改为原 `newOpaqueID`；原失败回执保留，原测试任务已核对无 claim／submission 并结清后才使用新目录继续。

第二轮已完成真实停止／暂停、原周期续租、编码／发布和已有交付恢复，但独立验证 Room 尚未打开服务，初始化仓库被原准入正确拒绝。补齐探针的原 open 步骤，保留失败记录；该轮测试任务同样先核对并结清，已发布任务分支保留，不重复原写入。两处均未放宽产品校验。

随后一轮真实 stop 的 Bash 工具增加了 `timeout` 进程组。ACP 报告取消，但工具观察超过结清预算，DSH 按原合同禁用旧 Session，并在完整关闭后写入可信 `settled.json`。原协作 settle 仍将该 actor 的恢复诊断一律当作资源未结清，导致 stop 保留 stopping。修正在原协作 owner：沿其他成员退役已有的 `backendCleanupSettled` 判定，只有可信物理结清后才等待原工具 Call 并释放 claim；旧 Session 仍不可恢复，不能据此重放工作。确定性回归覆盖正常／已结清但不健康／pending／未知／混合错误，保留原 actor exit 诊断，未确认的资源不放行。

该失败候选的原 stopping／Session 记录保留，没有补写成功或当作自动恢复。独立只读核对确认原生 claim／submission 均已不存在后，使用一次性操作者清理关闭本轮三个隔离测试任务；回执单独保存。最终候选重新验证完整闭环。没有修改 DSH supervisor、取消预算或恢复摘要，也没有放宽原 Session resume。

较宽 race 回归发现验收夹具在读取 revision 后可能被维护回合更新，造成 `execution_revision_conflict`。夹具及真实探针现在在独立验证后重读准确交付，只在服务明确回报 `not_applied` 的 revision 冲突时有界重读；交付 ID／digest 必须不变，unknown／已保存意图不重放。定向重复三次通过，最终批次另列。

一轮候选因本次保留了过多旧 release 副本，在新证据目录创建前遇到磁盘不足，尚未启动模型或创建远端对象。仅清理本次可重建的旧候选 release，保留最终受保护程序、原源码／报告和归档摘要后释放约 5 GB。日常服务 PID／NRestarts 未变，相关时段日志未发现磁盘写入错误。后续使用新的证据目录，不把该轮计为通过。

含结清修正的后续候选已完成准确交付、恢复、独立三项 unittest、技术接受、原生 completed 和两名顺序成员的 archived，但探针 defer 再次向已退役的 Runner 调用 Stop，因原 target 已移除而报 identity mismatch。改为原有幂等 Close：已关闭的 Runner 不重做 settlement，未结清的 Runner 仍沿 Close／Stop 原责任处理。原失败报告及已完成交付保留，未关闭的隔离父任务／停止任务经只读确认无 claim 后清理；最终完整复跑另列。

下一次模型把 TeamX tool entry 后的额外 `--` 当成 CLI 分隔符，所有相关请求在 Workspace 参数准入时被拒绝，实际没有启动原生命令；只有不带额外分隔符的 help／version 成功。原适配器把该纯本地错误直接返回，CLI 错误被误报为未知结果，worker 保存等待 checkpoint 后未继续。修正在 Scion ProcessAdapter：保持原参数限制，转换成明确的 args 请求诊断，并在原受限指导中给出直接传参示例。定向回归核对额外分隔符被拒绝、返回可操作的请求诊断且不触达后端，不添加解析兼容或 native 回退。该失败轮按原 owner 结清，无提交或发布；迟到的定向纠正因实例已结束未送达，不计作输入交付证据。

本阶段不新增浏览器验收声明，也不将工作区内并行的协作 UI 改动计入本轮通过范围；R4.2 仍须核对原页面和扩展产品组合。固定安装／归档链、命令隔离合同、保留 release 与个人流程回归沿未受影响的 C5／R3 基线复用；本轮候选使用独立提取目录，不声称重新执行完整安装器。

## 冻结、结果与收尾

最终冻结包含 3,038 个源码／资源文件，固定组合为 Linux amd64 standard、scn 0.1.33、Node 26.13.1、SRT 0.0.83 和 DSH 0.2.3-alpha.4。以普通 UID、空 capabilities、NoNewPrivileges 和独立有界 systemd unit 执行。`run07.log` 记录正式单 worker 入口 **402.87 秒通过**；包含 SSH／unit 收尾的驱动耗时 404.45 秒。

| 验证 | 结果 |
| --- | --- |
| 动态准备 | 停止探针与编码成员分别 6,187／6,222 ms；独立新 Membership／副本，原事务 tracker 和准备回执保持，同伴文件未重配 |
| 停止与暂停 | 前台子进程取消后才确认 LocalSettled、原认领释放／成员退役；编码暂停后继续同一执行 |
| 原周期维护 | 真实 heartbeat 业务 CLI 843 ms；version／whoami 最大单条核验 1,013 ms。两者分开计量，不将 843 ms 当成含内部核验的整个维护 Call。既有 45 秒 Call 预算与 2 分钟续租提前量成立，无优化或缓存 |
| 编码与交付 | 真实修改、三项 unittest、显式 commit／任务分支发布、准确 base／完整 commit；新克隆副本再次核对同一 commit 并独立运行三项 unittest，main 保持原版本 |
| 交付恢复与关闭 | 同进程重建完整 hosted 服务，同一交付 ID／digest／commit 和原 Turn 保持，无新模型回合；原技术接受／finish 得到 completed，两名顺序成员均 archived |
| 收尾 | 所有本轮测试任务核对无 claim／submission 后关闭；幂等 Close 不重复结清已退役 target。178 份远端证据扫描与取回通过，279 份本地文本材料扫描通过，复制凭据和整个远端隔离目录清理完成，无候选进程残留 |

命令观测共 314 条；其中一条 version 在 74 ms 后回报已结清的 `supervisor_receipt` 故障，不计入成功调用，也不写成平台权限不足。观测未保存该条完整上下文时点，不据此宣称其根因已精确定位；它是只读版本探测，最终续租、发布版本及关闭事实均另有成功证据，没有重放未知写入。

| 产物 | SHA-256 |
| --- | --- |
| `source09.tar.gz` | `b30daccf26e17a37d45e6d7cc5125e93600cb55623e3d3682c1f0db9b4be90d3` |
| 当前服务 `teamx` helper／CLI | `96d30b3965451b6e4b88b54ab2ea7b6915ddedd695804b3d5f113aacec8e0c3a` |
| `room09.test` | `754238bc242c6836d34c0d232ead78a587ab8e10169584fffe012639b9a86e1f` |

私有证据目录为 `.local/scion-execution-r41-20261210/`，JSON、日志、截图、账号与模型凭据不提交。最终产物的受影响业务源码与当前工作区一致；`collaboration.go` 另有并行 UI 工作将初始引导中的“任务与协作”改为“协作”，仅此文案差异单列，不将当前其他并行 UI 工作算作该产物验收。

Linux 日常服务在本轮前后的 MainPID、启动时间、NRestarts、程序路径和 unit 摘要一致，相关磁盘不足时段未发现服务写入错误。Mac 日常服务本轮未安装或升级此候选。**R4.1 完成不开放常规多用户协作；R4.2、正式发行与日常服务采用继续独立。**
