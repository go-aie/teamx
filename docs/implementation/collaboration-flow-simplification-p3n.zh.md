# P3n Agent 下一步与按需唤醒

2026-12-12。范围见[方案 §6.5](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#65-p3n-agent-下一步与按需唤醒)。沿用 P3a 和 P3r 的工作区实现。Definition v4／Execution v5 仍限内部验证，公开启动沿用 Definition v3／Execution v4。

## Agent 如何继续

[CodeReviewNext](../../internal/app/collaboration/code_next.go) 决定当前责任方、动作及准确引用。进度的 `next` 和 Assignment 的 `guidance` 使用相同引用。Room 继续检查可见性、控制与任务观察新鲜度。查询不推进执行，也不授予写入权限。

- `assignment_id` 选择执行对象，`delivery_id` 选择交付，`acceptance_id` 标识技术结论。作者验收使用匹配本次发布和候选的 `review_request_id`，结果验收使用原 `merge_request_id`。删除用技术结论 ID 填充 `operation_id` 的回退。后者只指向已保存操作。
- 交接后，`handoff_evidence` 指向原 ready 结论。保留仍有效的检查来源和执行者，重验受影响的检查，处理原未验项。独立结果验收仍需检查真实合入结果。[默认视图](../../internal/room/collaboration_agent_view.go)保留所需回执及未决操作，完整历史可用 `collaboration status --assignment ID --detail` 查看。
- 新 Lead 角色、公共指南、usage、独立帮助和 Scion managed-code 都按返回责任方指引。服务交接、收尾时结束当前回合。保留旧角色和原 Session，原 Lead 负责的交接、收尾及中断恢复仍走原 `finish`。旧 worker 的独立发布、Review 和交付命令也保留。

## 哪些变化会投递

原 dispatcher 在同步人工事项时复用同一次进度投影。[Room 投递](../../internal/room/collaboration_reviewed_inputs.go)只处理新格式的严格子任务和最终集成，沿用正式事件、冻结 Lead Membership 和 Room 持久回执。交付回调与缺失补发使用同一事件。交接后首次可验收、需要返工、可明确合入或需要核验原合入结果时，按交付、动作及相关证据去重。观察时间及刷新 revision 不产生新输入。

服务处理、门禁等待和本地结清期间不催促 Lead。保留原生批准、原用户授权卡片和有界沟通兜底。新流程把授权后继续与门禁解除后的唤醒合并到可行动步骤，旧流程保留原通知。最终集成达到完整完成条件后，即使执行已归档，仍可提醒 Lead 核对全局范围并报告。普通 auto 子任务不新增验收。

## 验证边界

[Room 输入测试](../../internal/room/collaboration_reviewed_inputs_test.go)用受控执行快照、真实 Room 存储和输入读取验证 strict 与 auto 最终集成。漏掉初始回调后补发，Lead 读取并以 `end_turn` 结清，重开 Room 存储后下一回合取得一次交接输入。对照进度与指引，检查门禁等待、授权、显式合入、结果验证、目标变化和返工。归档后的汇报使用投影夹具。核心测试单独验证真实 Runner 的原操作、检查复用与失效、服务交接和收尾。

此处验证正式输入的投递和消费。真实模型调度、实际空转回合数、人工催办次数、成本和 Scion／Hub 代表旅程留给 P3v。没有切换 Mac 或 Linux 日常服务。

定向验证通过。核心和 Room 使用 `go test -race`，覆盖 reviewed、进度、指引、授权与原操作恢复。授权回归还检查已保存的最终授权不会遮住后续平台审批或未知合入核对。Scion 原生包、内置适配、平台工具和架构检查使用 `go test -count=1`。未运行可选浏览器验收。
