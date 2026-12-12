# P1b 单项代码流程推进

2026-12-12，基于 HEAD `1cb30c54` 和包含 P1a、P2 的工作区。范围见 [方案 §4.2](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#42-p1b其余推进归位首批后再做)。

## 调用链与边界

1. [Room dispatcher](../../internal/room/collaboration_dispatch.go) 在新派发门禁之前轮转已有 Runner，保留每轮 20 秒、每项 5 秒预算、Room 控制重查和确认后的退役。单项只调用 `AdvanceCode`，按 `CodeAdvancedSince` 唤醒，单纯刷新 Review 时间不会触发连续调度。
2. [Runner.AdvanceCode](../../internal/app/collaboration/code_advance.go) 优先检查控制、终态与未决操作。P2 的首次交付和返工交付均复用原 submission，依次确认 publication、Review 和 delivery，每轮至多一个业务写步骤。已保存交付的正式输入继续沿原幂等通知路径补发。
3. [SavedCodeNext 和 CodeReviewNext](../../internal/app/collaboration/code_next.go) 分别解释原交接／完成回执及当前候选，供推进、进度与指引共用。已计划的自动交接保留原 ID，未决发布和 Review 指向 operator 核对，明确拒绝的完成请求不自动重发。投影不授予写权限。
4. 已交接的 Review 可只读刷新。普通 auto 通过原 SubmitAutomatic、MergeAutomatic、FinishAutomatic 重新准入，验证准确结果并结清。strict 与最终集成仍等待 Lead 显式交接、合入、验证及完成。原 MergeCoordinator 与 ObservePendingMerge 保留，后者通过 syncCollaborationOperations 的独立只读预算核对原结果。

删除 Room 的 submission／auto／strict 分派和独立 AdvanceAutomatic 入口。交付推进、通知补发与 Review 刷新改为包内步骤。保留旧执行与冻结角色消费的 publish、review、delivery、finish、merge 及原控制恢复入口。未新增工具、持久版本或 Session，不涉及 P3a，不评估模型调用降幅。

## 确定性验证

- `TestCodeSubmissionAutomaticDownstreamClosure` 逐轮检查提交到完成的六步、Progress.next、写入次数和唤醒条件。自动交接重启复用原 ID，原生门禁等待只刷新事实。
- `TestCollaborationOperationApprovalRefreshWakesStrictLead` 检查查询无平台 I/O、暂停不观察、批准后只唤醒 Lead，保留原技术结论。最终集成继续等待独立验证。
- `TestCodeMergeHTTPCLIAndLegacyIsolation` 暴露旧执行先校验交付 ID 而返回普通冲突。合入入口在身份检查与原回执匹配后先拒绝无 CodePolicy 的执行，恢复原测试要求的 ErrUnsupported。授权与写入准入未放宽，修正后单测与分批回归均通过。

按 `go test -count=1 ./internal/app/collaboration/... ./internal/room -run 'Collaboration|Code|Progress'` 的范围分批执行，排除已通过或已跳过的顶层测试后续跑。按测试名去重，collaboration 142 项、Room 214 项通过，另有 12 项 opt-in 浏览器测试跳过。未运行真实 DSH、Scion／Hub 扩展验收，未切换日常服务。
