# Agent 执行监控与自愈最小改进方案

状态：阶段一、阶段二已实施并通过对应验收。阶段二完成真实 native／SRT 边界、同负载扫描对照及局部索引优化；保留观察频率、取消及最终退出屏障，在途内部子任务仍需异常结清后换代。更新：2026-11-30。实现与证据见 [执行故障恢复闭环](implementation/execution-recovery.zh.md)。

规划代码基准：本地 HEAD `6831821a44051d498f5a172e84e4c6022a70437d` 及当时读取的工作树。两个阶段现已按用户请求实施，下面的原代码审阅和既有回归仍作为规划时证据保留；新增验证及实际边界见实施记录。迁移原故障会话和部署服务不包含在本阶段内。

## 1. 决策与范围

主线是修复“观察瞬时失败引起系统取消，以及新会话失败后没有继续恢复”。**不以引入 cgroup、抽取执行框架或重做会话持久化为前提。**

必须保证：

1. 用户取消与系统保护性取消能够区分；一次观察超时不立即取消正常工作。
2. 会话失败后，在旧执行及业务结果可核验的前提下，沿现有调度自动恢复。
3. 取消、关闭、轮换时旧执行不能与新执行重叠；未知外部操作不直接重放。
4. 状态查询暂时失败不冒充 Agent 执行失败，不误导用户重置会话。

不要求 TeamX 常态下精细管理每个工具的内部进程，也不为保留一个故障 Session 而无限增加恢复分支。原 Session 不能安全复用时，走原有结清后换代机制。

本轮实施默认不增加：cgroup／pidfd、systemd delegation、特权 helper、新执行 owner 文件、新 descriptor 格式、OS 插件体系、监控服务、第二套恢复状态机、资源限额或持久诊断历史。暂不搬迁 MemberAgent、Store 或整套进程实现。

## 2. 已核验事实与证据边界

### 2.1 当前故障与入口

先前服务诊断保存了：进程观察超时、系统取消、ACP 取消确认超时、旧执行结清后换代、新打开 `ACP transport EOF`、旧恢复时间未推进。这支持观察失败与恢复缺口的故障链，但不能证明 EOF 的具体退出原因，也不能从 ACP 的 `aborted/user` 推断用户点击了取消。

| 入口 | 现有行为与结论 |
| --- | --- |
| [`dsh/process.go`](../internal/agent/dsh/process.go) | 每个实例约 100 ms 检查一次，启动 ps 读取整机进程身份再筛选归属；检查超时 1 s，观察错误可触发禁用回调 |
| [`dsh/session.go`](../internal/agent/dsh/session.go) | `disable → startCleanup → active.cancel`；默认取消确认期限 5 s；正常 end_turn 没有额外全工具结束屏障，取消后才调用 WaitToolsStopped |
| [`dsh/acp.go`](../internal/agent/dsh/acp.go) | EOF 构造成普通文本错误，未自动具有可恢复的类型身份 |
| [`room/member.go`](../internal/room/member.go)、[`dsh_lifecycle.go`](../internal/room/dsh_lifecycle.go) | 错误满足分类、资源结清等条件才重新安排恢复；新打开失败需要独立作出决定 |
| [`room/rotation.go`](../internal/room/rotation.go) | 轮换后清除 RecoveryPending，不能用之前的候选状态代替新失败的恢复判断 |
| [`room/service.go`](../internal/room/service.go) | 成员 Inspect 等待 100 ms，失败当前显示 unavailable，不等于执行本身已经失败 |

检查历史提交 `0b08026` 时，尚无 SRT 包，但已有后代追踪、100 ms 观察和取消结清。问题起源是长期 Agent 执行的生命周期，不是 SRT 的强制要求。

### 2.2 DSH 已有能力，不能重复建设或过度相信

核验对象是 [`packaging/dsh/package.json`](../packaging/dsh/package.json) 锁定的 `@deepseek-ai/dsh 0.2.2-rc.1`，本地解包源码位于 `teamx-space/runtime/dsh/node_modules/@deepseek-ai/`。这是依赖源码核验，不等于本轮真实模型／目标环境的行为验收。

| 包／符号 | 已确认的能力 | 尚不能推导的结论 |
| --- | --- | --- |
| dsh-acp：prompt／cancelPrompt／settleAfterQuiescence／close | Prompt、取消及关闭已有 idle、输出、子 Agent 和持久化等等待逻辑；close 会取消、drain、flush、dispose | ACP cancelled 响应不单独证明所有 OS 后代已结束；取消与 close 的屏障也不完全相同 |
| dsh-tool-bash：processJob／waitOnJob | 工具有取消控制器，调用 kill，并等待 job／进程完成 | 等待逻辑存在不等于所有环境下后代归属完整 |
| dsh-subprocess-local：LocalSubprocessRuntime／disposeManagedProcesses | 管理活动进程、终端和控制通道；dispose 会终止并等待；宿主退出另有尽力清理 | 宿主被强杀时的尽力清理不是可靠退出证明 |
| 同包：selectContainmentMode／SystemdScopeOwner | Linux 正面探测后可使用 user-systemd scope；不可用时退回较弱的 process-tree／进程组模式，并记录警告 | TeamX 在 systemd 系统服务中运行，不代表 DSH 在 SRT 内有可用的 user manager／scope |

依赖自身的 fallback 警告明确承认，脱离进程组或直接父子树的后代不保证被完全约束。因此，当前证据足以避免重做 DSH 的 job 管理，**不足以删除 TeamX 所有后代观察和退出核验**。也不能为了开启 DSH scope 而向沙箱额外开放宿主 D-Bus／systemd 管理权限。

### 2.3 SRT 清理的真实覆盖范围

读取了 Linux 服务所选 descriptor 指向的 SRT `0.0.83` 源码，并与本地同版本源码复核：

- cleanupAfterCommand() 调用 cleanupBwrapMountPoints()，主要清理挂载占位文件；不是任意工作负载后代的结束屏障。
- reset() 清理运行时状态、监视器、代理桥接与套接字，并等待桥接停止；不能据此证明 DSH 生成的任意工具都结束。
- TeamX [`supervisor.mjs`](../internal/agent/srt/supervisor.mjs) 已在 child 退出后调用上述方法；保留复用，不在 Go 中复制一套相同代理清理。

已有 [`agent-execution.zh.md`](implementation/agent-execution.zh.md) 记录了真实 SRT／DSH 配合 mock upstream 的取消无迟到写入和轮换验证；但 [`agent-collaboration-boundaries.zh.md`](implementation/agent-collaboration-boundaries.zh.md) 也保留了内部子任务在途取消无法正常结清、随后受控轮换成功的失败边界。两者不能互相覆盖。

本轮另执行以下现有组件回归并通过（2.779 s）：

```sh
go test ./internal/agent/dsh \
  -run '^Test(CancellationRetainsSlotAndAllowsReuse|CancelTimeoutReapsDetachedTool|TurnTimeoutCancelsAndSettlesPrompt|CloseDuringTurnAndWithoutCapability|ProcessObserverSurvivesGroupInterrupt|ExecutionPartialOpenRetainsHandleAndLock)$' \
  -count=1 -timeout=2m
```

这验证当前替身进程下的取消、脱离进程组工具清理、部分打开保锁和正常复用等既有边界；没有验证尚未实施的修复，也不等于真实 DSH／SRT／模型组合全部通过。本轮没有改动日常服务或执行平台业务写入。

## 3. 保留现有责任，不新建核心框架

继续使用 [`agent.ExecutionFactory / Execution`](../agent/execution.go)、DSH Session 和 Room 已有生命周期合同：

| 责任 | 现有 owner |
| --- | --- |
| 工具启动、job 取消、DSH 内部子 Agent drain | DSH 依赖自身 |
| sandbox、代理及其清理 | SRT／现有 supervisor |
| 执行句柄、stdio、唯一 Wait、必要的后代观察和最终停止 | 当前 native execution／process 实现 |
| ACP 打开、Prompt、取消／关闭、正常续接证据 | DSH 适配 |
| 启停意愿、持久退避、轮换、业务结果和输入消费证明 | Room／MemberAgent 原 owner |

平台 CLI／HTTP 可能由服务端代执行，不是 DSH 后代；Computer 也有独立生命周期。保留 [`platform_call_lifecycle.go`](../internal/room/platform_call_lifecycle.go) 等原有取消与等待入口，以及轮换时先结清平台调用再关闭 Session 的顺序。

优先在现有包内增加小的 helper／错误类别；不扩大公共 Execution 接口。只有实际出现第二份重复实现或明确循环依赖，才局部抽取内部执行模块，不把代码搬迁作为交付条件。系统差异继续留在平台文件和已有执行装配中。

## 4. 首批必须实施的修复

### 4.1 观察失败不立即升级为执行失败

稳态区分“这次没看清”和“确认关键进程退出／身份不匹配”。前者在已有观察循环内做有限重查，不立即调用 observationFailed → disable；后者立即保护性清理。

最小实现仅增加内存中的连续失败起点／最近错误，成功观察清除；使用单调时间。以约 10 s 的连续未知窗口作为试验起点，实施时用负载与故障用例确定并固定，不新增持久状态和配置面板。不要同时重试整个模型探测、打开和业务 turn。

- 宽限只适用于已建立可信归属的运行中执行；首次启动／Ready、取消完成、关闭结清仍需可信事实。
- 宽限内不因单次失败终止当前工作，但不能在未知状态下再准入新 Prompt；在现有任务内有界等待观察恢复，避免把“等待观察”转成永久暂停。
- 持续未知超过预算时停止复用并清理，继续持有原句柄、目录锁和资源；不可宣布已结束或并行启动新执行。
- 不把单次检查 timeout、发出 cancel／kill 或调用者等待超时作为物理结清证明。

此修复先不直接把 100 ms 改成任意更长间隔：原生 fallback 靠观察发现短命父进程的后代，盲目降频会增加漏跟踪风险。频率／扫描精简走第 5 节的验证出口。

### 4.2 保留取消首因，统一传输故障分类

最终诊断同时保留“为什么开始清理”和“清理过程中出了什么问题”。用户意愿以现有 UserStop／StopIntent 为准，不从 context canceled 或 ACP 的统一 user 原因倒推。

将 ACP transport EOF 包装为明确的传输关闭类别，DSH 适配映射到已有可恢复后端错误；保持 errors.Is/As 链。已有永久错误和 cleanup pending 优先，不能用 EOF 遮掉认证、额度、身份损坏、未知提交或未结清。

打开失败时即使 Session 最终未返回，也要在清理返回边界保存经过脱敏、限长的退出诊断，帮助区分程序退出、握手失败与超时。不新增日志库、历史表，不记录凭据、环境变量、完整命令和 Prompt。取消／握手预算先保持已有默认值；只在可复现证据表明预算不合理时调整。

### 4.3 每次失败都完成恢复决策

沿用 collaboration.json.session_recovery 和退避 1 s、15 s、1 min、5 min、15 min；不加第二套队列／定时器。

| 最新结果 | 必须形成的后续状态 |
| --- | --- |
| 临时打开失败／EOF，失败打开已物理结清，身份及业务检查通过 | 重新置位恢复候选，保存最新原因／次数／deadline，并有实际调度唤醒 |
| 清理仍在进行 | 等待同一 owner，不并行换代；展示清理中 |
| 未知业务动作、未知提交、损坏／身份不符、永久错误 | 明确阻塞及原因，不能继续展示旧时间仿佛仍会重试 |
| 用户暂停／停止 | 保留启停意愿，迟到回调不重新启用 |
| 成功完成一次工作 | 清除旧恢复记录，计数与输入证明按原规则提交 |

轮换完成后新打开再次失败，必须根据新错误重新判断，不能依靠旧 RecoveryPending、旧 error 或旧 deadline。未完成轮换继续原 operation ID／目标 generation；只有原轮换完成且其目标执行也结清，才允许下一个恢复操作。

修复集中在 member.go 的结果处理、dsh_lifecycle.go 的分类和已有恢复 helper，不增加“总恢复协调器”。启动时结合代际、轮换记录、结清证据及启停意愿恢复调度；历史纯文本仅按明确已知链识别候选，不能任意匹配包含 EOF 的文字授权恢复。

### 4.4 区分状态读取延迟与 Agent 故障

Inspect 单次超时显示“状态读取延迟，正在重试”，沿现有资源刷新重查，不直接提示重置或归为执行失败。保持有界查询，不引入新的高频轮询。

首批不建立状态缓存；若现有刷新仍有明确体验问题，再复用原状态观察入口提供带时间的只读快照。任何旧快照都不能授权取消、轮换或业务写入。

## 5. 核验后才允许做的精简

先修首批问题形成稳定基线，再用锁定 DSH／SRT 做隔离测试。源码存在 cleanup 函数、ACP 返回 cancelled、父进程退出或少量历史成功样本，都不单独构成删检查的依据。

| 边界 | 目标与可做的精简 | 保留条件 |
| --- | --- | --- |
| 正常 turn 完成 | 复用 ACP 的正常终态，不新增全后代清空检查 | 正常 end_turn 可能保留合法后台 job；正常完成不同于取消 |
| 正常取消后继续原会话 | 若真实在途工具／子 Agent 退出与无迟到写入均成立，可复用协议已有等待，减少重复观察 | 当前保留 WaitToolsStopped；未通过目标环境用例不能删除 |
| 取消未确认／会话异常 | 不追求强行保留原 DSH；用原有 closeOwned／Stop 清理并在结清后换代 | 结束 DSH 主进程或单个 PGID 不代表脱离进程组的后代结束 |
| 正常关闭 | 先走 ACP close 和 SRT 原清理，再由原执行 owner 验证结束 | CheckResume 的正常证据与 CheckReset 的物理结清不可混同 |
| 常态健康与进程归属发现 | 区分关键进程退出通知和后代发现，前者优先使用已有 Wait／ACP EOF | 较弱 containment 下不能删除后代发现，仅在关闭时扫描可能已丢失父子关系 |

扫描优化按收益和改动成本依次评估，不要求全部实施：

1. 将后代发现改为 parent → children 索引遍历，避免反复遍历整机表；保留启动时间／身份核验和已追踪后代。
2. 多执行实例重复采集确有开销时，复用进程内的一次只读采集。优先有界合并并发查询，不建立常驻采样服务；准入、取消和最终清理必须取得符合各自新鲜度要求的事实。
3. 调低观察频率前，先验证短命父进程、独立进程组、父退出后子孙存活和取消时并发 fork。未通过不降频；不通过不断提频弥补无法保证的归属模型。
4. Linux 直接读 /proc、关键进程 pidfd 等留到测量证明外部 ps 成本仍值得解决时；不为当前故障预先加入跨系统实现矩阵。

这些改动仍留在当前执行实现内，不要求新增 owner 文件、改公共接口或搬迁所有测试。单个受控一次性 CLI 的 Wait／超时／进程组取消不扩成 Agent 级监控；对能够后台派生的命令继续按其实际边界处理。

## 6. cgroup 的条件性出口

**当前不列为必做阶段。**已有证据同时表明 DSH 提供清理能力，也承认 fallback 的限制；尚未证明 TeamX 新建一套 cgroup 管理体系的增量收益大于复杂度。

只有边界核验发现以下明确缺口之一，再单独评估：

- 取消／关闭后仍有无法可靠收回的工具后代，且现有 provider 合同或小范围修复不能解决。
- 保持所需正确性后，全机观察仍是实测的主要成本或故障来源，普通局部优化无法满足。
- 执行环境新增明确的独占集合要求，需要内核提供归属，而不是常态推断父子关系。

必须提供：实际 containment 模式（scope／fallback）、最小复现、旧执行残留／迟到写入或资源开销证据、最小修复对照。先确认 DSH 已有 scope 能否在原权限边界内使用；不可用不自动授权开放宿主管理接口。

若决定引入 cgroup，其价值应是替换后代推断与复杂清理，不是在两套逻辑上叠加第三层。限于 ExecutionFactory／Execution 内部及 Linux 服务装配；保留其他系统现有路径。原子入组、普通 UID 权限、集合完整停止、SRT 管理面不可访问等再形成独立可评估设计。

本方案不预先保留待实现的 cgroup 目录树、execution-owner 持久格式、descriptor 升级或跨 boot 接管方案。若确需，应由缺口和实际合同推导，不让未决定采用的机制进入核心。

## 7. 实施阶段与完成标准

推荐主线：**先让现有执行可靠失败并自动恢复，再证明哪些监控可以省掉，最后只做收益明确的局部优化。**保留两个交付阶段，不把错误分类、观察容错、前端提示或纯抽包各自拆成一个阶段，也不把所有真实验收推迟到阶段二。

### 阶段一：修复当前故障闭环

范围：第 4 节全部必要修复；保持现有进程归属／最终清理机制、公共接口、持久格式及安装配置。过程中的 helper 只收敛实际重复判断。

阶段内按以下顺序形成可审阅的小改动，每项附自己的定向回归；它们是同一行为闭环的开发步骤，不是额外的产品阶段：

1. 先补最小故障复现及错误首因，修 EOF 分类和新打开失败后的恢复决策。先保证真故障仍有后续处理，再降低误触发。
2. 加入观察瞬时失败的有限容错；不改归属算法、最终结清规则和观察频率。确认关键退出仍能被处理，持续未知仍会保护清理并进入前一步的恢复路径。
3. 同步状态读取延迟、清理中、恢复等待、明确阻塞的展示；不建立额外缓存或监控数据模型。
4. 完成组合回归及下面的最小真实执行验收，复核启停意愿、输入证明和未知动作边界。

行为出口：瞬时观察失败恢复后不取消；持续未知最终保护清理；EOF／打开失败在结清后继续退避；最新阻塞不伪装成未来重试；用户暂停优先；状态查询失败不提示 Agent 重置。

验证出口：定向组件／集成／race 与受影响的前端检查通过；在隔离的普通 UID Linux SRT 环境，用锁定 DSH 和 mock upstream 跑通“工作中断 → 原执行结清 → 新打开失败 → 再次自动恢复成功”，并证明另一成员不受影响、没有迟到写入或重复业务提交。优先复用现有 TestLinuxSpaceSRTCallbacksAndRecovery 等夹具；组件替身不足以代替这条最小真实执行链。尚不要求真实外部模型、所有后台任务边界或完整性能对照，也不操作日常服务。

阶段一无需 cgroup 即可独立交付；未完成最小真实执行验收时，如实标记为尚未达到阶段出口，不能以“留到阶段二”计为完成。

### 阶段二：边界验收与有证据的精简

前提：阶段一闭环已通过，进程管理机制仍是原路径，形成可比较基线。

范围：扩展 native／SRT 的工具和内部子 Agent 边界验收，以及同负载扫描对照。先给出“需要保留／已证明冗余／尚未证明”清单，再选择第 5 节中收益明确的改动；不把该节的候选列表当成必须全部实现的任务单。

阶段内顺序为：复现边界与测量 → 选一项必要优化 → 重跑受影响边界与同条件对照。优先局部索引优化；并发采集合并只有实测需要才做。降频、删除屏障、改平台读取方式必须另有相应证据，不能顺带加入。

出口分两种：现有清理保证成立，则保留最小补充并删除被证明冗余的观察；存在缺口，则明确保留相应屏障、记录最小修复或 cgroup 的待评估事项。不能为了宣布“已简化”放松结清，也不要求把条件性的 cgroup 做完才能结束本阶段。

无值得实施的优化也是有效结论，记录基线和保留理由后结束，不为交付第二阶段而新增抽象。若发现影响阶段一保证的缺陷，先补齐并复验阶段一，不能仅把它列成未来事项；只有超出现有保证的新能力才进入另行评估。

全部结束时写明实际删掉／保留了什么、为何需要、有哪些真实证据。生产升级作为阶段之外的交付动作，按届时授权和原部署流程执行；不另设一轮核心重构。不能直接改原故障会话的持久文件或重放其业务操作。

## 8. 验证矩阵与实施入口

| 层次 | 必须核验 |
| --- | --- |
| 组件／race | 单次及持续观察失败、关键进程退出、保留首因、取消预算、Close 幂等、部分打开非 nil＋error 持有资源 |
| 恢复组合 | 观察失败 → 系统取消 → 取消未确认 → 清理完成 → 换代 → 新打开 EOF → 再次恢复成功；状态／deadline／调度一致 |
| 真实锁定 DSH／mock upstream | 前台工具、合法后台 job、内部子 Agent、独立进程组、父退出后子孙存活、取消时 fork、关闭时故障；记录 scope 或 fallback |
| 取消／关闭出口 | 协议终态、无迟到写入、实际后代退出、目录锁／额度释放一致；不能正常续接的仍允许在结清后受控换代 |
| 原边界 | 未知动作和未知提交不重放、输入证明不丢、回合计数不重置、用户暂停获胜；重启不直接重放 interrupted turn |
| 隔离与兼容 | 一侧取消／关闭不影响其他 Space／Agent；平台代执行仍独立结清；现有 descriptor、指纹和正常恢复规则保持 |
| UI | 状态读取延迟、清理中、恢复等待、明确阻塞分开；恢复成功后旧错误消失，不靠旧快照授权动作 |

沿用 [`docs/testing.zh.md`](testing.zh.md) 的层级和现有 session_self_recovery_test.go、automatic_recovery_test.go、process_signal_test.go、execution_test.go。新增测试按稳定行为命名，不按阶段编号命名。入口示例：

```sh
make test-integration TEST_PACKAGES='./internal/agent/dsh ./internal/agent/srt ./builtin/agents/dsh'
make test-race TEST_PACKAGES='./internal/agent/dsh ./internal/agent/srt ./internal/room' TEST_RUN='Test(Cancel|Cancellation|Close|Execution|Process|SessionRecovery|AutomaticRecovery|AutomaticRotation|UnifiedInputAutomatic|Rotation|TurnTimeout)'
node --test internal/web/tests/web*_test.mjs
go test ./internal/web
make test-e2e-check
```

真实 native／SRT 验收使用新隔离目录、锁定包、mock upstream 和所需 opt-in；先阅读用例的 UID、能力、环境开关及目录前提。阶段一至少完成第 7 节的真实 SRT／DSH 恢复链，阶段二扩展后台 job／内部子 Agent 等边界和性能对照；发现影响已有保证的失败应回到修复闭环。规划核验时仅运行了第 2.3 节的现有组件回归；阶段一新增组件、组合与真实 Linux 恢复链结果已另记于实施记录，不以历史报告、源码审阅或 e2e 编译代替真实验收。

性能对照使用同机、同任务、同并发、同外部负载并重复运行；至少覆盖空闲、多会话工具执行和取消／清理。记录 ps 次数、观察 CPU／读取量、取消／恢复延迟及 I/O 压力。没有相同条件数据，不宣称提速，不以放宽结清换取耗时改善。

## 9. 复杂度上限与最终决策

这份收敛后的方案主要是已有决策点的修复和局部优化，复杂度中等；核心新增持久状态目标为零。主要工作量在正确复现连续失败、真实运行时边界和负载对照，不再预设执行管理大改。

允许新增：少量结构化错误、观察失败窗口的内存字段、小的恢复 helper、状态读取延迟展示，以及证明有用的局部索引／采集合并。

保持原样：业务生命周期 owner、输入／动作证明、session_recovery 主结构、轮换操作模型、CheckResume／CheckReset、SRT 原清理、服务账号权限及正常运行时身份核验。

暂不引入：新核心状态机、执行 owner 注册表、跨版本存活执行接管、OS 插件系统、资源限额、监控历史、强制 cgroup 和指纹／descriptor 迁移。

当前证据下的决策是：**可以减少误取消与恢复漏洞，也可以避免重复实现 DSH／SRT 已有职责；尚不能删除全部后代退出检查。**以后只有可复现缺口要求更强边界时，才为对应机制支付复杂度。
