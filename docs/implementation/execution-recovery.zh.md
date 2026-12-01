# 执行故障恢复闭环

更新：2026-11-30。对应 [执行监控与自愈方案](../EXECUTION-OWNERSHIP-AND-SELF-RECOVERY-PLAN.zh.md)。阶段一、阶段二已实施并通过对应验收；阶段二保留取消和最终退出屏障，内部子任务的正常在途取消仍不可复用，物理结清后才可换代。

## 行为与责任

- ACP EOF 保留 `ErrTransportClosed` 和 `io.EOF` 身份；打开失败即使不返回 Session，也在原错误链附上打开阶段及脱敏、限长的退出状态。不开启 stderr 转储，不新增持久诊断文件。
- 清理返回的错误同时保留触发首因和取消／清理错误；用户意愿仍来自原有 UserStop／StopIntent。
- 每次失败独立更新原 `session_recovery`。换代后新打开 EOF 必须重新取得结清事实，再沿原调度进入 1 秒、15 秒、1 分钟、5 分钟、15 分钟退避。永久错误、未结清、未知提交等阻塞时清除重试时间，不再显示旧 deadline。
- 只有成功 Ready 的执行享有 10 秒连续观察失败宽限。成功采样清除窗口；新 Prompt 在原任务及原槽位内等待可信采样。直接子进程 Wait 已确认退出、基础设施退出或身份不匹配立即失败。首次 Ready、取消结清和最终 Stop 继续要求可信事实。
- 观察频率仍为 100 ms，进程表采集预算仍为 1 秒；取消、握手、最终清理屏障、目录锁及额度 owner 保持原路径。
- Inspect 超时返回 `status_delayed`，前端显示“状态读取延迟，正在重试”，沿原 members 资源调度重查。清理中、恢复等待和明确阻塞各自展示，不用状态读取延迟授权重置。

公共 Execution 接口、安装配置、代际／轮换操作模型和持久字段保持不变。`session_recovery.blocked=true` 时允许现有 `next_at` 为零，表达没有自动重试；原先带时间的阻塞记录仍可读取。没有引入新的 owner、队列、定时器或状态缓存。

入口：`internal/agent/dsh/{acp,process,execution,session}.go`、`internal/room/{member,automatic_recovery,dsh_lifecycle,service,execution_notice}.go` 及现有前端成员状态展示。

## 定向回归

新增测试按行为命名，覆盖连续观察窗口、采样成功重置、启动不享有宽限、关键退出不享有宽限、未知时不准入 Prompt、工作中瞬时失败不取消、清理首因、打开失败的错误链及安全诊断。

Room 组合覆盖：运行失败 → 旧执行结清 → 换代 → 新打开 EOF → 最新退避 → 再次恢复成功；以及新失败变成认证错误／缺少结清证据／用户暂停时不能继续自动执行。回合计数、轮换 operation ID、持久 deadline 和恢复成功后清除旧错误均有断言。历史错误只识别完整的已知打开失败封装，不按任意包含 EOF 的文本授权恢复。

已通过：

```sh
make test-integration TEST_PACKAGES='./internal/agent/dsh ./internal/agent/srt ./builtin/agents/dsh'
go test -tags=integration ./internal/room \
  -run 'Test(SessionRecovery|AutomaticRecovery|AutomaticRotation|UnifiedInputAutomatic|Rotation|MemberListInspection|ExecutionNotice|Cancel)' -count=1 -timeout=3m
make test-race TEST_PACKAGES='./internal/agent/dsh ./internal/agent/srt ./internal/room' \
  TEST_RUN='Test(Cancellation|CancelTimeout|Close|Execution|Process|Observation|Observer|SystemCleanup|FailedOpen|SessionRecovery|AutomaticRecovery|AutomaticRotation|UnifiedInputAutomatic|Rotation|TurnTimeout|MemberListInspection)'
node --test internal/web/tests/web*_test.mjs
go test ./internal/web
make test-e2e-check
```

最终增加直接 Wait 退出检查后另跑 DSH 定向 race；Inspect 只将 deadline exceeded 视为读取延迟的边界另跑 Room 定向 race。前端最终共 1001 个检查通过。另修正取消端点测试沿用旧“要求停止”文案的断言，保持其对已确认停止、成员和操作者归属的检查，单独 race 通过。

## Linux 最小真实执行验收

用例：`TestLinuxSRTAutomaticRecoveryAfterFreshOpenEOF`（`e2e && linux`）。普通 UID 65534、清空 capabilities、no-new-privileges、新隔离目录及本地 mock upstream；不操作日常服务，不使用真实外部模型或平台账号。

复用现有锁定运行时的只读依赖副本：DSH `0.2.2-rc.1`、SRT `0.0.83`，npm lock SHA-256 分别为 `32d6292ff1222f9d47d0708e905046f2a2e7828691c1b54271880c1be4028044`、`96a2de952c50dd41fd0547ff05bef1bcce90fc46a16186745f7e8ecf23862cd5`。宿主 Ubuntu 22.04，使用已有隔离验收的兼容 host tools，不变更生产安装 descriptor。

夹具复用生产 MemberAgent、DSH Host、工厂、ACP、SRT、Store、调度和轮换检查。故障注入在执行原有 observation failure 回调；第二次启动给真实 DSH 附加无效 CLI 参数，使真实进程在握手前退出并产生 EOF，不以直接返回一个 EOF 替代真实打开及清理。

真实用例通过（79.28 秒），已核验的出口：

1. B 完成真实 Bash turn；A 的前台 Bash 工具在途时收到保护性故障。
2. A 原执行 Stop 返回后才启动下一代；下一代打开失败也结清后才允许再次恢复。
3. 第二次失败更新新的恢复原因、次数和 deadline；第三次执行自动成功，累计尝试数保留。
4. B 原 Session 继续完成新工作；等待超过旧工具迟到写入期限后，无迟到写入，工作区业务标记只写入一次。
5. 最终 Stop/Wait 全部结清；独立 `/proc` 核对没有执行文件或工作目录属于本次隔离根目录的残留进程，日常服务仍 active 且 MainPID 不变，记录在 `audit.json`。

实际 containment 为 fallback：同一真实 Bash 环境的只读 user-manager 探针返回无法连接总线，未提供 DBUS_SESSION_BUS_ADDRESS／XDG_RUNTIME_DIR；结合锁定 DSH 的选择逻辑确认未使用 user-systemd scope。没有向沙箱开放宿主 D-Bus 或 systemd 权限。

本地证据目录：`.local/execution-recovery-acceptance/`，成功记录为 `run-6.log`、`report-6.json`；`source-sha256.json` 保存实际测试源及二进制校验，`audit.json` 保存独立进程／服务核对。报告记录三次启动、最终关闭前两次结清、零重叠、无迟到写入、单次 A 业务标记写入、B 新输入成功和最终结清。

报告及二进制 hash 取回本地并与远端核对后，已删除本次新建的远端临时运行时目录，清理回执为 `cleanup.json`；未修改或删除原有验收运行时及日常服务目录。

早期夹具在 SRT 启动验证、Space 绑定、端点及输入通知装配上失败，相应日志保留为失败证据；这些失败不计为验收成功。最后一轮在补齐与生产相同的装配前提、向 B 明确交付新输入后通过。日常服务未停止、重启或升级。

## 保留边界

阶段一交付时没有开展扫描优化、后台 job／内部子 Agent 矩阵或性能对照。两阶段均未新增 cgroup、安装权限或跨启动接管机制。平台代执行及未知动作的原结清检查保持；真实业务写入仅限隔离工作区标记，不代表真实平台操作已验收。没有部署这次修改或迁移原故障会话。

## 阶段二：边界与精简决策

先保留阶段一的进程实现构建基线，再增加同一份真实测试；基线与候选仅在后代发现实现上有差异。新的测试入口为 `TestLinuxExecutionBoundaries`、`TestLinuxExecutionObservationLoad`，均在 `internal/agent/srt`，使用真实 native／SRT 工厂与锁定 DSH、合成模型响应，不使用外部模型、账号或业务平台。

| 分类 | 决定及依据 |
| --- | --- |
| 需要保留 | 100 ms 后代发现、启动时间身份核验、Prompt 准入时的可信采样；fallback 中工具可以另建进程组并被重新托管，不能仅凭主进程／PGID 判断结束 |
| 需要保留 | `WaitToolsStopped`、取消失败后的原 `Stop`、目录锁和结清记录；在途内部子任务仍可超过正常取消预算，只能在收回旧执行后换代 |
| 已证明可替换 | 发现新后代时反复遍历整机表，替换为 parent → children 索引遍历；归属集合与原固定点算法一致 |
| 已验证无需增加 | 正常 `end_turn` 的全后代清空屏障；后台 job 在回合完成后合法存活，随后正常 Close 负责结束它 |
| 尚未证明可删除 | 正常取消的后代退出屏障、持续观察、最终物理退出核验；少量正常样本不能覆盖内部子任务和异常关闭 |
| 暂不实施 | 并发采集合并、降频、直接读 `/proc`、pidfd 或 cgroup；本轮只做有局部成本证据的索引优化 |

实际没有删除任何观察入口或退出屏障。`process.snapshot` 先做原有的单次发现；没有新后代时不分配索引。只有发现新节点时才为剩余关系建立索引，从身份匹配的已追踪进程遍历，不再按深度反复扫描整机表。索引只保存 PID，仍使用同一次只读采样；不存在跨执行共享快照或持久状态。原来的 group 锚定、重新托管后保留、PID 复用拒绝及 4,096 个存活归属上限保持。

`TestProcessDiscoveryPreservesOwnership` 用固定随机种子生成 300 组图，与原算法核对精确集合；覆盖缺失／复用父进程、独立组、重新托管和环。另有明确的复用父 PID 不得接管其新子进程用例。

## 阶段二真实边界

普通 UID 65534、清空 capabilities、no-new-privileges，使用新隔离运行时副本。包版本及 lock 摘要与阶段一相同；没有借用日常服务的 Session、私有账号或数据。每个用例各自持有状态目录，工具在磁盘留下真实 ready 门槛；最终以宿主 `/proc` 的 PID／启动时间、cwd／exe 及超过迟到写入期限的检查核对退出。工具内的 PID 处于 namespace 中，不作为宿主 PID 使用。

| 场景（native 和 SRT） | 检查的出口 |
| --- | --- |
| 前台工具在途取消 | 真实工具已启动；协议取消及物理屏障后，同一 Session 完成下一回合，关闭结清，无迟到写入 |
| 合法后台 job | 正常 end_turn 不调用全工具退出屏障；job 仍在运行，Close 后退出，无迟到写入 |
| 独立组／父退出后孙进程存活 | 子孙先 setsid 并被观察，再在中间父退出后写 ready；正常回合结束后 Close 仍收回完整归属 |
| 取消时 fork | 忽略 SIGTERM 的父进程持续 fork、子进程另建组；确认至少一个子进程已产生，取消／关闭后无残留和迟到写入；异常结清不授权原 Session 复用 |
| 内部子 Agent 正常完成 | 确认子模型请求及实际 Bash 工具，正常完成后允许正常关闭／恢复 |
| 内部子 Agent 在途取消／关闭 | 工具门槛确由子请求执行；记录正常取消失败，并要求最终收回、CheckReset 通过、CheckResume 拒绝 |
| 关闭时 DSH 故障 | 只强杀本用例精确 DSH_HOME 对应的 DSH；EOF 后仍收回旧执行，允许 Reset，拒绝原 Session 恢复 |

内部子任务在途取消／关闭的**正常复用仍未通过**：基线已复现 `cancelled DSH tools did not stop within settlement budget`，候选必须继续执行原保护清理。这些用例的 PASS 指退出安全合同通过，不把强制清理称为正常取消成功。正常子任务完成和在途子任务的出口分别判定，不能互相覆盖；本轮也不解决子 Agent 的 History MCP 可达性。

候选完整矩阵 16 项通过（366.30 秒），修正后的基线内部子任务六项通过（142.02 秒），基线的其余出口分别保留初始及重新托管复跑报告。候选前台取消后原 Session 续接通过；SRT fork 在取消时触发 5 秒协议超时，内部子任务两条路径在 native／SRT 下均触发约 5 秒的退出屏障失败，随后均物理结清并拒绝原 Session 复用。正常后台 Close 与重新托管 Close 均可正常结束；关闭故障均保留 EOF 诊断及 Resume 拒绝。候选报告为 `report-candidate-final.json`，基线内部子任务报告为 `report-baseline-final.json`。

重新托管用例在父退出前保留约 600 ms 的发现机会，不能据此证明两个观察周期之间出生、脱离并消失的短命父进程可被完整发现。该限制继续阻止降频和删除后代追踪；本轮未发现受测边界中的残留或迟到写入，尚无新增 cgroup 的实测必要性。

最初夹具误把 namespace PID 当作宿主 PID、使用错误的内部工具名，以及仅按最后一条 user 消息辨别子请求；DSH 实际会追加运行时上下文。上述失败样本保留，修正后才重新验收；不把未启动子工具的样本计作生命周期成功。原始记录保存在 `.local/execution-boundaries/`，不纳入版本控制。

## 扫描成本与复跑

固定 4,096 行宿主进程表，分别使用无新后代、8 层和 128 层新后代链。Mac Apple M1 Pro 同机、同源码测试、无其他本次回归并行，三组交替基线／候选，500 ms benchmark 窗口，中位数如下。此项只测采样后的发现和复制，不包含 ps 或真实 DSH 启动。

| 新后代链深度 | 原扫描 | 索引扫描 | 原／新每次分配 |
| --- | ---: | ---: | ---: |
| 0 | 129.3 µs | 136.3 µs | 1.36／1.36 KiB |
| 8 | 649.3 µs | 360.0 µs | 3.70／129.16 KiB |
| 128 | 10.59 ms | 0.368 ms | 65.32／213.12 KiB |

深链发现约减少到原耗时的 1/29；代价是发现新后代那次采样的临时内存增加。空闲分配不增加，耗时样本范围重叠，不能宣称空闲提速。这是采用局部索引的依据，不推导整个执行链的 CPU 或 ps 次数同比下降。早期与其他回归并行、以及不同宿主拓扑的试跑另存，不混入此表。

Linux 同负载对照使用两条真实 Session，分别测量 2 秒空闲、2 秒工具在途、取消及清理窗口。通过 `strace` 统计实际 `/bin/ps` 启动，Go Rusage 和 `/proc/self/io` 记录 CPU、读取及物理块计数；这些是测试进程／已回收子进程的聚合指标，不能独占归因于观察器。清理窗口回收的 DSH CPU 含其此前整个生命周期，不作为该窗口的即时 CPU。计时含相同的追踪开销，不等于无追踪生产延迟。

Linux 5.15 同机、相同锁定运行时、两个 Session、三组交替配对全部通过。测量时已结束边界／恢复验收，日常服务保留原运行状态，没有新增本次外部负载。下表为各版三次的中位数，箭头表示原扫描 → 索引扫描。空闲和工具窗口均约 2,001 ms；取消＋清理包括两条 Session 的最终关闭，并非单次 ACP 取消延迟。

| 路由／窗口 | ps 次数 | 本进程 CPU（ms） | 本进程逻辑读取（MiB） | 取消＋清理墙钟（ms） |
| --- | ---: | ---: | ---: | ---: |
| native 空闲 | 40 → 40 | 100.7 → 100.8 | 19.64 → 19.63 | — |
| native 工具在途 | 40 → 42 | 101.7 → 101.9 | 20.21 → 21.14 | — |
| native 取消＋清理 | 19 → 19 | 56.0 → 62.7 | 65.20 → 65.22 | 1,141 → 1,123 |
| SRT 空闲 | 39 → 38 | 96.5 → 97.2 | 21.03 → 20.12 | — |
| SRT 工具在途 | 38 → 38 | 99.5 → 95.7 | 20.64 → 20.61 | — |
| SRT 取消＋清理 | 19 → 19 | 61.5 → 56.2 | 15.40 → 15.44 | 1,216 → 1,218 |

全部窗口的测试进程 `read_bytes` 和聚合 `in_blocks` 均为零，表示热缓存／虚拟读取，不表示没有读取。空闲和工具窗口的聚合 `out_blocks` 为零；取消＋清理中 native 两版均为 1,544、SRT 两版均为 32。清理包含既有持久化和指纹核验，因此不能把该窗口逻辑读取全算作 ps。已回收子进程 CPU 也保存在原始 JSON；空闲／工具窗口的中位数约 1.36～1.48 CPU 秒，受 ptrace 对大量 ps 系统调用的开销影响，不能外推为无追踪生产成本，更不足以单独决定建设采集合并。

**该实际负载没有证明总 CPU、ps 次数、读取量或取消延迟稳定改善。** 保留的优化收益限于新深链的遍历；没有宣传整体提速，也不以此放松退出检查。原始六次指标、exec／wait 轨迹和汇总位于 `.local/execution-boundaries/comparison/`，中位数和范围见 `comparison-stats.json`；源码、测试二进制及包摘要另存 `source-sha256.json`，原扫描源码和只读 Go overlay 保留用于复核基线。

复跑边界需要普通 UID 能访问已核验的新运行时副本及可写证据目录，依赖布局沿用现有 Linux 执行夹具（node、dsh、srt、tools），不得把日常数据目录当作临时目录：

```sh
TEAMX_EXECUTION_BOUNDARIES=1 \
TEAMX_EXECUTION_RUNTIME_ROOT=/root/luop/teamx/agent-runtime-NEW \
TEAMX_EXECUTION_REPORT=/absolute/private/boundaries.json \
go test -tags=e2e ./internal/agent/srt -run '^TestLinuxExecutionBoundaries$' -count=1 -v -timeout=10m

go test ./internal/agent/dsh -run '^$' -bench '^BenchmarkProcessSnapshot$' -benchmem -count=3
```

配对脚本接收用相同测试源构建的两份 Linux e2e 二进制，不安装依赖、不切换源码或部署服务。输出目录必须不存在；默认三对，第二对反转顺序。测量时结束其他本次验收，保持同机、任务、并发和背景负载：

```sh
python3 scripts/execution_observation_compare.py \
  --baseline /absolute/srt-baseline.test --candidate /absolute/srt-candidate.test \
  --runtime-root /root/luop/teamx/agent-runtime-NEW \
  --output /absolute/private/new-comparison
```

本轮定向 DSH／SRT／builtin 工厂 integration＋race、Room 恢复／轮换／取消集成及定向 race、全仓 e2e 编译均通过；e2e 编译不代替真实验收。阶段一真实恢复链在索引版本再次通过（79.09 秒），继续核验另一成员独立工作、结清后再启动、EOF 后重新退避、单次业务标记和无迟到写入。

最终独立 `/proc` 审计未发现本次执行文件／工作目录下的残留进程；日常服务仍 active、MainPID 不变。远端二进制、包 lock 和配对汇总与取回文件核对一致；失败原生记录另存 `failed-fixture.tar.gz`。证据取回后删除的仅为本次新建临时运行时，原验收运行时保留，回执为 `audit.json`、`validation.json` 和 `cleanup.json`。没有升级服务、迁移原故障会话或重放平台业务。

## 部署前的失败打开盘点

首次部署预检发现：原会话在 ACP 打开失败后已有 `opening.json`、`settled.json` 和已释放的执行锁，但未生成 `backend.json`。升级盘点将所有当前引用都视为已有后端，因缺文件拒绝升级；此时旧服务仍在运行。

盘点现在仅在后端确实缺失、两个标记均为准确的版本 1 记录、原锁文件存在且可由原 Factory 的 CheckReset 取得时接受该已结清状态。已有后端仍照常检查，冻结模型和安装依赖也继续盘点；缺少或损坏结清证据、活跃锁、符号链接、损坏的后端及旧模型身份仍阻断升级。缺锁时不创建文件；不改写会话引用或补造后端记录，不授权原 Session 恢复或业务重放。

回归入口为 `TestExecutionInventoryHandlesSettledOpenWithoutBackend`，覆盖上述边界、原恢复拒绝及盘点前后文件内容不变；原实现通过只读 Go overlay 复现缺失后端错误，修复通过组件与定向 race 后用于重新打包部署。

## 启动前失败的结束记录

Room 在调用组件 Open 前提交会话引用。原先组件先检查 context 和本机进程表，再建立状态目录与清理 owner；这两项提前返回会留下引用，但没有目录或结束证明，后续自动恢复和手动换代都会被安全检查阻止。

现在配置校验和状态准备通过后，先建立原有清理 owner，再检查 context 和首次进程表。检查失败时不启动版本查询或 ACP，沿现有清理流程写入 `settled.json` 并释放锁；进程采集失败保留首因并标记 `ErrUnavailable`，Room 沿原退避、安全换代和业务结果检查继续恢复。启动仍不享有运行中观察失败的宽限；失败原代不能直接恢复或重放。

不增加持久格式或恢复协调器。配置校验、状态写入、锁和身份检查失败仍保持原保护边界；已有目录完全缺失的历史引用不能凭错误文本自动补造结束记录，本次也不迁移这些引用。

回归入口：`TestPrelaunchFailureRetainsSettlement` 覆盖新建／恢复时组件与执行器的启动前观察失败、已取消 context、未发送 ACP 请求、允许换代及新代正常运行；`TestSessionRecoveryAfterPrelaunchFailure` 通过真实组件产生启动前失败及结束记录，再验证 Room 自动退避、重启重建成员后恢复、用户暂停和历史目录缺失的拒绝边界。前者在修复前源码的只读 overlay 上八个子用例均失败。

本地 DSH／builtin 工厂全套 integration、Room 恢复／轮换／升级盘点定向 integration、DSH／工厂相关定向 race、Room 新用例 race 和相关包 `go vet` 通过。上述回归使用隔离测试目录及本地 ACP 子进程夹具，不依赖日常开发服务或业务平台。

## ps 进程表解析分配优化（2026-12-01）

**正式路径继续使用原 `/bin/ps`，本轮仅降低其进程表解析分配。** 此前 `/proc` 原型及原始对照保存在本地 `.local/proc-collection-20261201/`、`.local/proc-allocation-20261201/` 和 `.local/ps-allocation-20261201/`，未纳入正式采集器；原型的 87.6% 分配降幅不代表本次 ps 优化收益。

`parseProcessTable` 改用逐行／逐字段迭代和固定八字段数组，避免为整表、每行创建临时切片；根据行数预估 map 容量，初始容量最多按 4,096 行分配，实际表仍可增长。保留八字段校验、整数解析、空行处理、Unicode 空白规范化、启动时间身份和错误时拒绝局部表。没有全局池、缓存或共享采样，ps 命令、1 秒预算、100 ms 观察、取消和最终退出核验均保持原路径。

在 macOS ARM64／Go 1.27.1 上，以旧版 `process.go` 的只读 Go overlay 对照正式改动，三组交替运行同一份 benchmark，500 ms 窗口。下表为三次中位数，只覆盖解析阶段，不包含外部 ps 进程：

| 进程表行数 | 分配字节／次：旧→新 | 分配次数／次：旧→新 | 解析耗时：旧→新 |
| --- | ---: | ---: | ---: |
| 350 | 113,259→35,753 B | 716→354 | 115.444→60.327 µs |
| 4,096 | 1,611,044→557,435 B | 8,241→4,114 | 2.350→0.941 ms |

**解析阶段分配字节减少约 65%～68%。** 另对实际 `processTable` 进行三组交替测量，约 908 个宿主进程时，完整采集的 Go 分配中位数由 580,518 降至 336,703 B／次，约减少 42%；分配次数由 1,894 降至 971。完整采集墙钟中位数为 39.08→41.92 ms，新版一组达到 70.12 ms，未证明端到端延迟改善。宿主进程数和背景负载略有变化，这些是本机 Go 分配数据，不代表外部 ps 的内存、CPU 或目标 amd64 服务的整体收益。

验证包含混合／Unicode 空白、末行无换行、空快照、字段不足／过多、整数错误／溢出、重复 PID 的最新身份、非法行拒绝局部表，以及真实 ps 中调用进程的 PID／PPID／PGID／启动时间。既有进程归属、观察容错、取消／关闭、启动前失败结清相关组件 race 和 builtin 工厂回归保持；不新增后代退出屏障或放宽结清。

macOS 定向组件 race、builtin 工厂完整 race 和相关包 vet 通过；普通 UID 的隔离 Linux ARM64 容器中，真实 ps 采集、解析、进程归属、观察容错、取消／关闭和启动前结清相关用例通过。Linux amd64 二进制编译通过，未在目标服务运行或部署。

原始基线、overlay、三组解析／完整采集日志和统计保存在 `.local/ps-allocation-20261201/`。性能对照不使用 strace，也不向高负载 Linux 服务增加试验任务。验证完成后仅提交正式 ps 实现、相应回归与 benchmark 和本记录；不提交 `/proc` 实验文件。
