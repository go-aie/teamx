# P3a.0 代码协作的执行责任和下一步

2026-12-12，基于 HEAD `e16b024` 和工作区内已有的 P1b。范围见[方案 §6.1](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#61-p3a0-冻结执行责任与下一步判断)。

## 格式与启用边界

Room 继续以 Definition v3、Policy v2、Execution v4 启动代码协作，保留旧 Definition v2／v3 和 Execution v1—v4 的原入口。新组合 Definition v4、Policy v2、Execution v5 只供内部测试。Room 配置拒绝新 Definition，公开预检和 NewRunner 以 reviewed_workflow_unavailable 阻止启动，核心校验拒绝新旧版本交叉配对。v5 沿用 v4 的 submission，启动摘要由外层 Definition 决定，角色文字和缺省字段都不能切换责任。

| 快照 | 交接 | 合入 | 实际结果与收尾 |
| --- | --- | --- | --- |
| 旧 strict 或旧最终集成 | Lead 在 ready 后 submit_review | Lead 明确 merge | Lead 验证结果后 finish |
| 普通 auto | 服务按作者报告 automatic_submit | 服务按策略 automatic_merge | 服务验证原结果后 automatic_finish |
| 新 strict 或新最终集成 | 服务按 ready 执行 reviewed_submit | Lead 明确 merge | Lead 独立验证结果，服务按结果 accepted 执行 reviewed_finish |
| auto 已保存 reviewed 操作 | planned 保留原执行者和原 ID | 未决合入只核对原请求 | reviewed 合入仍需 Lead 独立验证结果，原 Lead finish 不转交服务 |

## 调用链与保留边界

- [CodeReviewNext 与 SavedCodeNext](../../internal/app/collaboration/code_next.go) 先解释未决写入、控制和已保存意图。DeliveryID、AcceptanceID、MergeRequestID 分别定位交付、独立结论和合入，OperationID 标识已存在的操作。Reasons 表达等待或阻塞原因。
- [Progress](../../internal/app/collaboration/task_progress.go) 和 [Room guidance](../../internal/room/collaboration_execution_guidance.go) 删除代码任务单独推断 ready 后 submit、结果 accepted 后 finish 的分支。Room 继续负责可见性、原控制和投递，服务交接或收尾不产生额外 attention。非代码任务保留原路径。
- [prepareReviewedFinish](../../internal/app/collaboration/code_reviewed.go) 只在宿主内部生成未保存的 FinishReceipt。沿用 reviewed，Actor 为 service，By 留空，AcceptanceID 关联原 Reviewer、Verifier 和实际检查，结果另绑定原合入 ID 与版本。对当前结论重用原验收校验。历史格式校验允许已被返工替代的交接引用，不把历史结论当作当前授权。
- 保留 AdvanceCode、原 transition、completion、MergeCoordinator 和最终授权。未接入新的后台写入、恢复调度或唤醒路径。P3a.1／.2 接入时仍需在写前复查平台事实、责任和控制，并沿原路径结清。

## 可复用样例

- P3r 可使用[核心夹具 reviewedSnapshots](../../internal/app/collaboration/code_reviewed_test.go) 的 delivery、ready、handoff、author、merged、result 六份独立快照。TestReviewedHostAndReceiptFormats 展示 planned → pending、暂停、版本拒绝和 JSON 往返。原链通过隔离 Git 与受控原生接口取得，新回执仅在测试快照内构造。
- P3n 可使用同文件的 TestReviewedWorkflowSnapshots 对照 Progress，并使用 [reviewedRoomSnapshot](../../internal/room/collaboration_execution_guidance_test.go) 对照新旧 Room 指引和服务等待时的通知。既有授权卡、门禁观察和通知去重保持原职责。

## 验证范围

核心与 Room 定向 race 覆盖版本配对、v5 submission 恢复、原回执、错误验收、指导与提醒，以及旧授权唤醒。另跑了核心交付、自动推进、验收、收尾和 Progress 定向回归，以及 internal/architecture、internal/platform/scion/...、internal/workspace/scion/...。

本步验证组件合同。真实 DSH、Scion／Hub 联调、服务交接与收尾的写入次数和端到端收益留待后续阶段。未迁移存量协作，未切换 Mac 或 Linux 日常服务。
