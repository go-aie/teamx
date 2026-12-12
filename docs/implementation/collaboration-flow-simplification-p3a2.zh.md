# P3a.2 根据实际合入结果验收自动收尾

2026-12-12，基于 HEAD `e16b024` 和已有工作区。范围见[方案 §6.3](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#63-p3a2-由实际结果验收推进收尾)。仅供 Definition v4／Execution v5 内部验证，公开启动仍使用 Definition v3／Execution v4。

## Lead 的操作

严格子任务和最终集成都保留四次明确操作。Lead 保存作者版本的 `ready_for_review`，交接后保存独立的作者版本 `accepted`，明确请求授权范围内的合入，再独立检查原合入回执中的准确结果并保存 `merge_result` 的 `accepted`。交接和收尾各省去一次 Lead `finish`。最终目标授权与原生门禁仍由合入入口检查。

新指引要求按返回的责任方行动。旧协作、普通 auto 下原有的人工操作及非代码任务仍使用原入口。对服务负责的交接或收尾，人工调用 `finish` 返回 `operation_conflict`，可从原任务状态核对回执。相同验收 ID、调用者、内容和 revision 可重取原结论。

## 保存与结清

1. [Room](../../internal/room/collaboration_execution.go) 保存结论后取得响应快照并唤醒已有 dispatcher。验收调用不等待自身工具或回合退出，也不把保存成功当成任务完成。
2. [Runner](../../internal/app/collaboration/code_reviewed.go) 按 CodeReviewNext 选取服务动作。新 ID 绑定原执行、交付及摘要、验收和动作。已有操作保留原请求。执行者为 service，By 留空，AcceptanceID 指向实际验收成员和报告。
3. [原收尾路径](../../internal/app/collaboration/code_completion.go) 共用计划保存、合入结果及目标包含关系检查、原生完成与本地清理。结果未知时只允许核对原操作。原生已完成而清理失败时，保留 source_completed 和失败阶段，local_settled 为假。再次结清时只读核对原生完成，不重复 Complete。

## 验证范围

[核心测试](../../internal/app/collaboration/code_reviewed_completion_test.go)使用隔离 Git 仓库、独立结果检出和受控平台接口，覆盖正常链、未授权合入、错误结果或验收依据、包含关系检查失败、结清失败、重复请求、子任务依赖和最终归档。[Room 测试](../../internal/room/collaboration_execution_guidance_test.go)核对新旧结果指引。跨重启恢复、按需唤醒和真实 DSH／Scion／Hub 组合按 P3r、P3n 和扩展联调分别验收。
