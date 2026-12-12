# Collaboration 流程收敛 P1a：交付步骤边界

日期：2026-12-12。对应[主方案 §4.1](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#41-p1a交付步骤边界首批必做)。**P1a 已完成；P2、P1b、P3a 及其余阶段未实施。** 原发布、Review、delivery 入口及持久合同保留；本阶段不宣称 Agent 操作或模型调用减少。

## 1. 基线与实际改动

实施前重新核对 HEAD 为 `1cb30c54a5c930ed6ba877e58af9430f545b39fd`，与 [P0](collaboration-flow-simplification-p0.zh.md) 一致。起始已跟踪源码没有工作区差异；既有三份文档修改、未跟踪方案／测试及其他文件未覆盖。

| 判断 | 改动与消费者 |
| --- | --- |
| 保留原执行入口 | `PublishCommit → Publish → publicationIO`、`Review → reviewIO`、`DeliverReferences → DeliverRevision` 已可在不持 Runner 锁时直接复用；不另建只转发参数的 publish／review 门面，不经 CLI／HTTP 组合 |
| 移动并删除重复准入 | 将 `checkReviewWriteAdmission` 移为 `code_publication.go:checkCodeWriteAdmission`，发布和 Review 共用；删除 publicationIO 中重复的 scope／dependency／原 authority／control 检查。CheckTechnical、各自远端前置条件、原请求保存和回执处理仍由原步骤负责 |
| 分开 delivery 核对与保存 | `DeliverRevision` 保留原回执优先、远端 inspection、锁获取；锁内准入／准确 proof 校验／版本保存移入包内 `saveDeliveryRevision`。两处原 delivery ID／作者／revision／正文／supersedes 比较统一为 `Execution.checkDeliveryReceipt` |
| 明确锁与 I/O 合同 | 在三个入口、短引用适配与 delivery inspection 注明调用约束。没有新增字段、格式、工具、空 planner 或后台写入；Room dispatcher、automatic／strict 决策与 Lead 验收未改 |

修改限定在 `code_inputs.go`、`code_publication.go`、`code_review.go`、`code_delivery.go`、`acceptance.go` 的 delivery 路径，另新增 `code_delivery_test.go`。`execution.go`、角色、Session、transition、completion、merge 和平台适配器无实现改动。

## 2. 可复用调用与锁合同

| 步骤 | 调用、准入与准确绑定 |
| --- | --- |
| 发布 | `PublishCommit` 只补 repository，历史请求按原 ID 恢复；完整 commit 始终来自调用者。`Publish` 先比原 ID／原 revision／完整 ExpectedHead，再校验新请求。成功写入推进 revision，新 Review 使用当时实际 revision，不能刷新已有请求的 revision |
| Review | `Review` 先比原 ID／revision／完整 ReviewInput；新请求要求当前成功 publication 正好是指定 ID，并在 `ReviewWrite` 中保存完整 publication。返工仍绑定第一次原 Review，不替换为其他 Review |
| 正式 delivery | `DeliverReferences` 按明确 publication／review request ID 构造完整 Delivery；历史 delivery 优先恢复自身基线／依赖／Review 快照。`DeliverRevision` 先查原 receipt，再远端核对，最后重验准入和准确 candidate／control proof。旧入口的初次 delivery revision 兼容与返工 revision／supersedes 规则原样保留 |

上述三个公开步骤入口均在 **不持 `mu`、`controlMu`，也未自行占用 code I/O 槽** 的情况下调用。各步骤内部的具体合同如下：

1. `PublishCommit`／`DeliverReferences` 只在本地解析时持 `mu`，进入原执行方法前释放；解析结果不授予执行权限。
2. `Publish`／`Review` 在 `mu` 下保存 pending 原意图，交给消耗该锁的 `publicationIO`／`reviewIO`。两者和 delivery inspection 共用原 `preparationCancel`／`preparationDone` 槽。网络期间不持 Runner／control 锁，结束后清槽并关闭 done；原 pause／stop 取消并物理 join。
3. `checkCodeWriteAdmission` 只在已占用原 I/O 槽时调用：无锁读取 scope、检查依赖并观察原 authority；随后短暂持 `mu` 接受观察并检查 control generation、暂停／停止／pending。它不申请替代 authority，也不承担各步骤自己的 admission。
4. `inspectCodeDelivery` 自己获取并释放 I/O 槽，核对 branch、Review、scope／dependencies 和原 authority。返回 proof 只含观察 candidate 与 control generation。`DeliverRevision` 等其释放槽后，再依次 `TryLock(controlMu)`、获取 `mu` 并调用 `saveDeliveryRevision`；不得持 controlMu 递归调用公开入口。
5. `saveDeliveryRevision` 要求调用者已持两把锁、输入已 canonicalize；它先重复 receipt 比较，再重验原本地准入、完整 author checks、baseline／dependencies、branch scope 和 code proof，随后通过原 `commitTechnical` 保存。不会再执行平台 I/O。
6. 原 `DeliveryReady` 通知保留调用时点：新版本保存成功后及锁内竞争重验命中原回执时，在原锁内调用；入口快速命中历史回执时，复制 Execution 后解锁调用。通知失败不删除交付，不能在这个回调同步等待当前 worker 工具／Session 结清。

`currentCodePublication/currentCodeReview` 仍用于原步骤的新请求准入，并明确核对调用者指定的 publication／snapshot；它们不替组合 owner 挑选请求 ID。P2 必须按保存的子操作引用恢复输入，不能用“latest”改变已绑定的请求。

## 3. 保存前后失败与恢复

| 失败边界 | 原事实与后续动作 |
| --- | --- |
| publication／Review pending 保存失败 | 尚未调用远端写入；原内存意图及 persistence blocked 语义保留。不得把保存失败当成功或更换原请求重发，沿原 operator 只读恢复 |
| 写前前置条件拒绝 | 原请求保留 not_applied 回执；相同 ID 返回原拒绝，修复后用新的明确意图，不把确定拒绝当 unknown 核对 |
| 平台响应丢失／无效回执 | 保留 unknown／blocked、原 ID／revision／正文；原 `InspectPublication`／`InspectWrite` 核对，不再次 Publish／Create／Update |
| 平台已确认，后续 authority／control 检查失败 | 保存确认事实和 Failure，保持暂停或 blocked；确认事实不恢复编码权限，也不自动进入下一业务步骤 |
| publication／Review 成功回执保存失败 | 沿用原 unknown 与 receipt_save 处理；持久原 pending 可恢复，只读核对后才能继续，不因本地响应失败重写远端 |
| delivery inspection 或锁内重验失败 | 不保存新 DeliveryVersion，不通知交付完成；已成功 publication／Review 保留 |
| delivery 容量／持久保存失败 | 沿用原 `commitTechnical/saveVersion` 合同；保存失败返回错误并阻断执行。内存可能已安装待保存记录，磁盘仍是上一次成功快照；不把失败返回解释为持久成功。本阶段保留原内存回执优先比较行为，未扩展存储故障恢复协议 |
| delivery 保存成功、DeliveryReady 失败 | 交付已持久保存，返回通知错误；相同 ID／作者／revision／正文／supersedes 可重试原通知，远端不可用或重启后仍不重复 inspection、publication 或 Review 写入 |

## 4. P2 的唯一调度接缝

P1a 不增加执行器或唤醒代码。P2 的交付推进 owner 应位于现有 `roomManager.advanceCollaborationAutomatic` 的 Runner 轮转中：在原 Room control 检查通过、创建单 Runner `step` context 后，**先处理该 Runner 已接纳的活动 submission，再进入现有 auto／strict 分支**。有活动 submission 时本轮返回其一步结果，不再同轮执行后面的 automatic 或 strict 业务步骤；不用 `AdvanceAutomatic` 中要求已有 delivery 的分支来承载交付前推进。

继续使用单批最多 20s、单 Runner 5s、公平游标及 retained dispatcher 唤醒；每轮至多一个有副作用的子操作。publication／Review 的原 45s I/O 上限仍受传入 step context 的更短期限约束。下一子步骤由后续唤醒推进，不能在一轮里串完三项操作。

HTTP 在 P2 保存 submission 后只唤醒原 retained owner；保存回调可能运行于 `Runner.mu` 下，不能为了新增唤醒在回调获取 `manager.mu` 或创建 dispatcher。既有 `saveCollaborationRunnerExecution` 的 final authorization 保存 fence 仍原样保留。原保存后的通知刷新和 `wakeCollaborationDispatchLocked` 接缝可复用。P2 需要将 submission 事实变化纳入现有唤醒判断，不能只看当前 Phase／FinishID／merge 数变化；同时遵守主方案 TurnFinished／业务工具准入／结清约束。此处只确定接入位置，不提前实现 P1b 全流程分派。

## 5. 验证与出口

日志保存在忽略目录 `.local/acceptance/collaboration-flow-p1a-20261212-01/`。

新增两项真实边界测试，均复用原本地 Git publication／Review 夹具：

- `TestCodeDeliveryInspectionControlsJoinIO`：分别在远端 Review 读取途中 pause／stop，证明取消后 I/O 槽已结清、delivery 未保存、worker 未重新准入，原发布／Review 写入各一次。
- `TestCodeDeliveryNotificationFailureKeepsOriginalReceipt`：注入保存后的通知失败，核对磁盘交付先于通知；完整输入重试以及重启后短引用重试均取原回执、恢复通知，不重复远端读取或写入，不改变交付版本／acceptance epoch。

51 个顶层测试、含子测试共 172 个节点全部通过，均启用 `-race -count=1 -v`。准确命令、退出码、节点计数和日志 SHA-256 保存于同目录 `verification.json`。

| 检查 | 覆盖与结果 |
| --- | --- |
| `core-race.log` | 31 项／79 节点通过：原发布／短输入、Review／delivery、准确绑定、原 ID／revision、返工／重启、unknown／保存失败只读恢复、控制与新边界测试 |
| `room-race.log` | 8 项／8 节点通过：认证 CLI／HTTP 原命令、旧路径隔离、现有自动推进／唤醒／慢任务预算／持久控制 |
| `scion-race.log` | 11 项／80 节点通过：既有 Scion 发布、Review create／update、原请求只读恢复和交接的组件合同；不代表真实 Hub 写入 |
| `architecture-race.log` | 1 项／5 节点通过：既有 Collaboration 平台依赖闭包 |

P1a 的出口是原三项操作可安全复用、重复准入已删除、delivery 的远端核对与本地保存边界明确，且原命令／回执／控制行为保持。原工具、冻结／自定义角色、历史请求恢复、CLI／HTTP、managed-code 和模型夹具仍消费旧入口；未移除这些消费者。

本轮未执行真实模型／Scion Hub 联合旅程、浏览器、安装包或 Linux／多用户验收，未部署、重启或切换 Mac／Linux 日常服务。下一阶段为 P2，等待后续实施指令；P1b／P3a 不构成本阶段出口前置。
