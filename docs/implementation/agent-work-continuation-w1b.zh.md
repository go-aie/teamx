# Agent 中断工作续办 W1b：持久安全闭环

日期：2026-12-08。源码基线：`8ecf954d8e575cba867a72ddb5febc0c77e85c51` 的工作区，包含此前 W1a 实现与其他未提交改动。对应[主方案 14.2 节](../AGENT-WORK-CONTINUATION-PLAN.zh.md#142-w1b持久安全闭环)，前批证据见 [W1a](agent-work-continuation-w1a.zh.md)。

本批完成持久材料与准确停止的隔离验证。恢复记录仍由测试装配创建；MemberAgent 产品调度不创建记录、不自动续办。没有迁移、切换日常服务，也没有新增中间阶段的用户开关。W2–W4 的读取／上下文、自动运行、真实 Session 和采用门槛仍保留。

## 实现边界

- `work_continuation.go` 保持版本 1。正式页保存准确位置；私有页校验 provider／成员分区，Room 页校验 Room／成员流，共享页保存原生 fixed page、Inbox、grant、execution 和摘要身份。验证依据继续来自原 settled／Session receipt 协议；高 cursor 或相同 WorkID 不构成交付证明。
- 输入存储打开时先校验恢复记录与原 agent checkpoint，保存仍可核对的原同页依据，补关闭已持久化的同 execution 成功；准备阶段的绑定不借用上一回合的成功。缺失的已跟踪记录、身份／checksum／proof 损坏会拒绝打开或回收，不当成空工作。
- `SaveAgent` 在原输入 owner 内维护关联，拒绝无关回合覆盖未关闭记录；同 execution 的旧 worker 快照不能抹去已建立的关联。新工作只在已关闭之后以更高 turn 替换小回执。原 Store unknown-commit 冻结规则保持有效，不能用旧投影重试。
- 私有维护在同一次 Store 串行边界内，将恢复引用叠加到原 `ReleaseFacts.InFlight`，并阻止过期流程跳过受保护候选。原消费、来源释放和业务关联仍各自提供依据。
- Room 前缀清理检查磁盘上全部当前 membership 的恢复引用，包括未打开输入 owner 的成员。离线执行页检查复用新增的只读 `inputstream.LoadExecutionState`：使用原 coordinator 完整校验，不打开正文、不写文件、不引入新的 authority。已关闭的原执行不会仅因文件存在而永久挡住清理。
- 共享维护保留原成员释放汇集流程，最终 shared owner 提交时，在 Store 锁内重新读取全部成员的持久引用；准备候选与提交回收共用该锁。关闭／撤销 grant 不绕过仍存在的恢复保护。原共享证明压缩保留未关闭工作涉及的页，避免新 Begin 或维护先删除验证依据。

恢复投影仅保留 WorkID、revision、原 execution、状态与原因；实际运行／暂停／故障来自 MemberAgent。自动次数和退避尚未实施，本批不显示虚构次数或 deadline。`work_context` 操作继续避免全量刷新输入投影；普通未跟踪路径不新增恢复文件或快照写入。读取成本与维护锁竞争仍须在 W4 完成整体测量。

## 人类停止入口

复用 `/v1/member/cancel`，两种互斥目标：

```json
{"agent_id":"A","membership_id":"membership","execution_id":7}
{"agent_id":"A","membership_id":"membership","work_id":"work","expected_revision":9}
```

CLI 使用成员状态中返回的准确编号与修订：

```sh
teamx member list ROOM --json
teamx member cancel ROOM --agent A --work-id WORK_ID --expected-revision REVISION
teamx member cancel ROOM --agent A --execution-id EXECUTION_ID
```

CLI 普通列表也显示 `work_id`、`work_revision`、`work_state` 与原因。成员界面在有空闲恢复工作时显示“停止本次处理”，暂停期间也可用；按钮冻结该工作及修订。活跃执行继续使用原 execution_id 停止入口。这些均为人类管理入口，没有新增 Agent 工具或 History 参数。

停止顺序：

1. MemberAgent 校验认证人类与准确目标，将 WorkID／expected_revision／原 execution 写入原 `collaboration.json` 的 UserStop。
2. 撤销调度申请，停止本工作的恢复意愿。重启读到尚未完成的 WorkStop 时，先补停止，不运行模型。
3. 复用后端 `checkReset` 结清检查；active=false、nil Session 或 failed checkpoint 均不视为结清证明。检查失败保留材料并显示等待停止结清。
4. 对原协议确定尚未 Handoff 的 reserved／prepared 候选，用原 Abort 中止，保持输入未消费。共享候选先退出成员 owner，再由原 shared owner 释放原生页，随后重入成员 owner 复查目标与控制意愿；期间恢复记录仍保持打开。
5. 已 Handoff、尚待原证明核对的页继续阻止关闭。只有原输入 Barrier 通过后才 Seal 原执行并提交 `user_stop` Closure；随后沿原停止结果／Room 事件发布流程保存结果。停止事件没有目标成员，不变成新未读任务。

同一原始停止目标可重复返回小回执；传入关闭后的新 revision、不同 WorkID 或后来替换的记录均冲突。正常成功的关闭不能冒充停止回执。停止不改消费位置、不启用成员、不改动作结果或长期事项状态。

## 附件与容量

Room 本地附件由保留正文的原引用索引自然保护。测试实际上传图片与孤儿附件，推进过期时钟，重开 Store 后验证：保留正文的图片仍在，孤儿可清理；合法停止并清理正文后，原图片随原引用释放。没有增加附件 pin 文件或另一套 GC。

私有／共享通知正文保留其原 payload 与图片定位信息。远端图片和临时下载缓存仍沿原 History／材料管线处理，本批不承诺远端素材始终可用，也不把临时缓存升级为持久归档。

固定限制保持 256 页、4096 个去重定位、编码 1 MiB。加载同时校验原生每页上限：Room 100 条，平台 25 条。验证包括原生最大 Room 页、五个私有流共享 25 条预算、256 页边界、41 个 Room 页构成的 4096 个准确位置，以及接近／超过文件上限的编码样本。超限不截断旧材料，不输出新正文，不确认消费；交付前的原预留被安全 Abort，因此模型仍可基于已有材料正常收尾。

前缀背压用真实 10,000 条 Room 正文夹具验证：一条最早恢复引用会挡住整个后续前缀；满载时新增输入返回原容量错误，不自动释放证据。合法停止后清理 128 条前缀，再用原失败请求 ID 写入，得到原序列的下一条。私有与共享维护使用推进 30 天的时钟验证仍受工作保护。该结果明确说明间接保留量，不表示完成全部生产吞吐、附件字节或长期运行测量。

## 行为证据

| 测试 | 本批出口 |
| --- | --- |
| `TestWorkContinuationDurableRoomPrivateProtectionAndStop` | 正式确认后失败并移除原执行保护，重开后 Room／私有正文与证明仍在；拒绝无关 checkpoint 和停止后的重新绑定，停止意愿再重开后可关闭，原消费位置不变，合法回收恢复，旧停止不作用于新根。 |
| `TestWorkContinuationSharedOfflineMaintenanceAndRelease`（integration） | 两成员实际读取共享正文并确认，原生页已释放；卸载跟踪成员输入 owner 后，生产 shared maintenance 仍保留正文。重开成员存储后原 grant／页证明完整，合法停止后同一维护路径回收。 |
| `TestWorkContinuationSharedAckLossKeepsExactProofAcrossReopen` | 原框架确认已提交到共享消费和 SettleOwned，但后续 release 响应丢失，Store 冻结。重开用原同页证明核对，不凭 cursor 推断；原调用重试不重复消费，证明完整保留。 |
| `TestWorkContinuationCandidateStopRetainsNativeBarrier` | 已 Handoff、未确认的候选重开后仍不能关闭或回收，零消费、无伪造证明。 |
| `TestWorkContinuationUnhandedCandidatesStopWithoutConsumption`、`TestWorkContinuationSharedPreparationIntentCanStop` | Room／私有／共享的 reserved 和 prepared，以及共享 Fix 前／后的准备意愿窗口均能准确停止；沿原 Abort／共享释放关闭，正文保持未消费、不遗留原生保护。 |
| `TestWorkContinuationAttachmentProtectionOfflineAndRelease` | 实际图片上传、离线成员、过期清理、合法停止及重开后正文清理，均复用原引用关系。 |
| `TestWorkContinuationHumanIdleStopControls` | 原 service → MemberAgent → 输入 owner 控制链：暂停时停止有效，互斥／过期目标拒绝，结清前不释放，重复请求仅一条停止事件，不启用成员。 |
| `TestWorkContinuationStopIntentStartupCompletesWithoutModel` | 意愿已提交、Closure 未提交时重开，MemberAgent 先补停止与结果发布，没有模型执行。 |
| `TestWorkContinuationStopUnknownCommitReopensSafely` | 停止意愿替换后，以及 Closure 替换前／替换后丢失结果：原 Store 冻结，重开核对后幂等关闭，不回退或重放消费。 |
| `TestWorkContinuationCorruptionFencesStartupAndGC` | checksum、成员身份、原证明损坏及跟踪文件缺失均阻止打开／清理，不修改原文件。 |
| `TestWorkContinuationMetadataCapacityIsAtomic`、`TestWorkContinuationPageCapacityPreventsDelivery` | 三种元数据上限有效，超限不修改旧记录、不交付、不消费，原 reserved 页安全中止。 |
| `TestWorkContinuationMaximumNativePagesAndMultipleStreams` | 原生 Room 100 条页＋五个私有流／25 条平台预算，重开保持全部准确页和证明。 |
| `TestWorkContinuationPausedPrefixBackpressure`、`TestWorkContinuationReclamationRacesStop` | 满载前缀背压与准确释放；原 Room／私有回收和停止并发，只有合法关闭后材料才可回收。 |
| `TestWorkContinuationCLIStopTargets`、Web app 测试 | CLI 保留原始停止目标，经 HTTP 序列化发送；互斥／缺修订目标在请求前拒绝。界面在暂停时提供准确工作停止，保持原活跃执行停止。 |

W1a 的同根新执行、成功提交／关闭窗口、cursor TTL／淘汰、候选不冒充交付、保存失败不 Handoff 及写入成本断言继续复用，没有机械重建这些夹具。

## 验证命令与结果

```sh
go test ./internal/room \
  -run '^Test(WorkContinuation|HistoryRecoveryEviction)' -count=1 -timeout=3m

go test -race -tags=integration ./internal/room \
  -run '^Test(WorkContinuation|HistoryRecoveryEviction|RoomInputClearProtects|SharedInboxConsumedMemberRelease|UserStop)' \
  -count=1 -timeout=4m

go test ./internal/room \
  -run '^Test(History|Input(Calls|Tools|Normal|Receipt|MCP).*|Unified(DSH|Room|Event).*|SessionRecovery.*|AutomaticRotation.*|.*UserStop.*|StopReasonsAndFaults.*|MemberAgent.*|SharedInbox.*)' \
  -count=1 -timeout=4m

go test ./internal/inputstream ./internal/agent/dsh ./internal/calendar \
  -count=1 -timeout=4m

node --test internal/web/tests/web_app_test.mjs
```

上述隔离行为、相关回归、带共享集成的 race 检查及依赖包检查通过；Web app 227 项通过。opt-in 真实模型／DSH 进程／平台验收未启用，不能把跳过记作真实验收通过。

完整 `go test ./internal/room -count=1 -timeout=4m` 未通过：出现以下四项平台声明相关失败，并达到包级超时。四项均用 Go overlay 将修改的已跟踪 Go 文件还原至 HEAD、将本批及 W1a 新增的 continuation／History helper 文件替换为空 package 后独立复现，未覆盖实际工作区：

- `TestSharedCapacityAndHelpAreEffectiveCapabilities`：已有 Gmail 帮助／工具声明与原断言不符。
- `TestUnifiedUnusedProviderDoesNotExpandBaseInformation`：实际 provider 为五个，原断言固定为四个。
- `TestInputStorageUsesStaticSourceAssembly`：原静态装配数量／字段断言未适配四个平台。
- `TestSingleRoomCapabilityProjectionUsesSelectedDeployment`：Gmail 声明进入实际能力投影，原选择／禁用夹具断言未适配。

本次保持这些原测试不变。完整包不计为通过；本批结论以隔离行为出口及相关回归为依据，W4 仍需收口完整验收和成本。
