# P3a.1 由服务交接作者版本

2026-12-12，基于 HEAD `e16b024` 和工作区已有的 P1b、P3a.0。范围见[方案 §6.2](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#62-p3a1-由-ready-推进作者交接)。

## 从独立结论到交接

1. [Room](../../internal/room/collaboration_execution.go) 在保存验收结论后取响应快照。若当前应由服务交接，就唤醒原 dispatcher。请求内不等待作者结清，Lead 回合退出不撤销已保存的 ready。重试沿用原 acceptance ID、revision 和报告。
2. [AdvanceCode](../../internal/app/collaboration/code_advance.go) 使用 CodeReviewNext 判断责任。新操作 ID 绑定 Assignment、StartID、交付 ID 与摘要、验收 ID 和动作。已保存的 planned 操作沿用原 ID 和完整请求。pending 仅允许核对原结果。
3. [服务交接](../../internal/app/collaboration/code_reviewed.go) 沿用[原 transition](../../internal/app/collaboration/code_transition.go) 保存 finish 和交接意图，结清作者，复查原分支、Review、依赖、执行责任和验收依据，再写 EnterReview。执行者为 service，By 留空，技术结论经 AcceptanceID 追溯到原 reviewer。交接沿用 Room 单步预算。
4. 门禁就绪时下一步为 Lead 的 `verify_delivery`，原生检查等待时为 `await_native_checks`。交接不需要最终合入授权。独立作者 accepted、显式 merge、实际合入结果验证仍各有原入口。

## 证据与验证

交接后的 `handoff_evidence` 引用原 ready。检查索引对应原报告的 checks，未验项索引对应 delivery.unverified，均从零开始。目标输入变化只影响声明依赖目标的检查，作者候选变化后整份证据失效。精简视图保留被引用的报告，即使它已经失效。复用只用于编写独立报告，系统不会自动生成 accepted。

核心测试使用隔离 Git 和受控原生接口，覆盖严格子任务、最终集成、重复提交、原 planned 回执、未知结果、暂停、撤权、候选变化和目标变化。Room 测试检查指引及精简输出。新版本仅供内部测试，公开启动仍用 Definition v3／Execution v4。自动收尾、跨重启恢复扩展、按需唤醒和真实 DSH／Scion／Hub 联调留待后续阶段。
