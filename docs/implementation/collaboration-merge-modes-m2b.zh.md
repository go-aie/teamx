# M2b：原循环自动推进

日期：2026-12-11。基于现有工作区 M0、M1a／M1b、M2a 和 M3a 修改增量实施；HEAD 不代表全部实现。范围依据：[主方案 M2b](../COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)。

状态：M2b 已实施并通过隔离宿主、核心及相关 integration／race 阶段验证。公开自动启动仍等待 M4 综合验收，Mac／Linux 日常服务未更新。

## 推进及权限边界

- `Runner.AdvanceAutomatic` 只读取冻结模式和原 Assignment，最终集成始终保留严格流程。每次最多调用原自动交接、合入或完成中的一步，不创建执行器或另一套业务状态。
- 动作 ID 稳定派生自 Assignment、原 StartID、delivery ID／digest 和动作种类。正式返工必须生成新交付 ID；轮询时间、观察和控制版本不生成新写请求。已保存的计划和结果继续使用原请求及参数。
- `NewRunner` 检查已接通的运行期能力，允许隔离宿主装配自动流程；公开 `CodePolicy.Preflight` 和正式 launch／确认仍返回 `automatic_subtask_merge_unavailable`，等待 M4。CLI／HTTP 没有 policy 身份或自动依据参数，worker 的合入和完成权限未扩大。
- 正常路径调用 M2a 的统一动作链：正式交付 → 原责任交接及作者物理结清 → 共享目标受管合入 → 准确结果及当前目标包含性核对 → 来源完成和本地结清。没有技术 acceptance 或冒充 reviewer，作者检查仍是作者报告。

## 原 Room owner、预算及通知

- 在原 dispatcher 中、读取新 ready 和新任务派发门禁之前推进已装配的自动子任务。关闭新任务派发或暂停新派发不停止原任务收尾；全局暂停／结束、任务 stop 和 pending 控制优先。每个步骤前重读持久控制，实际写入仍由原 Runner 复核控制、责任、账号、版本和平台门禁。
- 继承原 45 秒迭代总预算；自动部分最多 20 秒，单 Runner 最多 5 秒，每个 Runner 每轮至多一步。排序并轮转起点，慢任务超时后继续其他任务，并保留源观察及新派发时间。不在同轮重试或忙等。
- 自动 I/O 和物理结清不持 manager.mu；沿原 Runner 的可取消检查 slot 执行，责任维护 ticker 保持独立。普通 GET 不触发自动写入。
- 原 delivery 写入口成功后唤醒保留的 dispatcher；交接／合入／完成成功后合并唤醒继续下一步。原 continue、reconcile、finish 和最终授权入口同样唤醒；周期观察回补漏事件并刷新等待中的原 Review。
- 普通自动子任务的 `DeliveryReady` 不发布 Lead 验收输入，也不逐项发送成功通知。真实完成事实仍保存并更新 UI。最终集成启动时发布一次聚合提示，其正式交付仍走原 Lead 事件。
- 作者报告不足、平台检查失败、当前候选变化、明确拒绝及未决写入沿原 attention 事件通知 Lead／操作者。事件使用原交付／动作等稳定事实去重；平台 checks／批准等待不会不断请求 Lead 验收。人类通知、卡片写入及完整人工恢复仍按 M3b 判断。
- Lead／worker 冻结指导、CLI help、agent-guide 和 usage 同步说明正常自动流程由后端负责，不通过普通消息再要求逐项 Lead 验收；其他任务保留原交付及技术检查流程。

## 原请求、控制和恢复

pending／unknown 只保留并观察原请求，不再次调用 merge、submit 或来源 complete，不重新 acquire，也不解锁依赖。重建沿原构造及共享目标恢复，再走已有只读 Recover／reconcile；原暂停保持，后续写入由原 continue 恢复。

明确 not_applied 不自动生成新意图；原 prewrite 计划可按原参数恢复，已确认拒绝需沿原责任正式补测／返工。当前拒绝的合入在 next 和展示中明确交给 Lead 处理；历史拒绝不会阻塞新正式交付。成功历史仍保留，不删改旧动作回执。

## 验证和证据范围

新增核心测试使用真实本地 Git 发布／合入／包含性及隔离任务来源／Review；宿主测试使用真实 Room、Store、dispatcher、Runner 和事件去重，平台与模型响应受控，不访问真实 Hub 或账号。

覆盖：

- 普通自动子任务三步走到准确完成、无 Lead 技术结论／正常通知，来源及本地均满足后通过下游准入；关闭新派发仍收尾。
- 原 delivery API 自动唤醒循环，后续步骤无需等待 10 秒周期；单个慢任务有界退出，其他独立任务仍推进。
- 作者报告失败、严格模式、最终集成、暂停／Freeze／stop、持久全局控制；checks／批准等待及其变化，失败后正式处理。
- 交接／合入／完成丢响应、排队合入和原 prewrite 计划重启；保留原 ID／body、原责任和暂停，不重放写入，不重认领。
- 明确拒绝后无通用重试；原正式补测生成新交付后可继续，历史回执保留。严格流程、旧模式、格式和原下一步回归。
- 准确结果包含性检查失败时保留原未写完成意图，通知可见；事实恢复后仍沿该意图完成，不重复 merge 或提前调用来源 complete。

初轮失败来自新增测试夹具：宿主未返回 EnterReview grant、旧夹具保留了后台循环，以及核心步骤夹具未装配公开构造需要的全部能力。已修正隔离 grant、显式停止旧循环后再装配候选、补齐运行期能力；没有放宽生产责任／恢复门禁。

通过的验证命令：

```sh
go test ./internal/app/collaboration -run '^TestCodeAdvanceAutomatic' -count=1 -timeout=3m
go test ./internal/room -run '^TestCollaborationAutomatic' -count=1 -timeout=2m
go test ./internal/room -run '^TestCollaborationAutomaticDeliveryWakesRetainedLoop$' -count=1 -timeout=90s
go test ./internal/app/collaboration ./internal/room -run '^(TestCode(Policy|Preflight|MergeMode)|TestCollaboration(Defaults|MergeMode|AuthorChecksInput)|TestManagedScionLocalRejectionAndHelp|TestUsageSkill)' -count=1 -timeout=4m
go test -race -tags=integration ./internal/app/collaboration ./internal/room -run '^(TestCode(AdvanceAutomatic|Automatic|Next|Merge|Completion|Result|Stop)|TestCollaboration(Automatic|Dispatch|Lifecycle|MergeMode|ExecutionGuidance)|TestManagedScionLocalRejectionAndHelp|TestUsageSkill)' -count=1 -timeout=12m
go test -race ./internal/app/collaboration -run '^TestCodeAdvanceAutomaticRejectedIntentAndFormalSupplement$' -count=1 -timeout=2m
go test -race ./internal/room -run '^TestCollaborationAutomaticDurableHostControls$' -count=1 -timeout=2m
go test ./internal/architecture -count=1 -timeout=4m
go test ./internal/web -count=1 -timeout=3m
go test -race -tags=integration ./internal/app/collaboration -run '^(TestCodeAdvanceAutomatic|TestCodeNext)' -count=1 -timeout=3m
go test -race -tags=integration ./internal/room -run '^TestCollaborationAutomatic' -count=1 -timeout=4m
node --test internal/web/tests/web_collaboration_presentation_test.mjs
```

扩大 integration／race 核心通过（258.755s）、Room 通过（207.130s）；拒绝／正式补测的核心 race 追加验证通过（6.068s），持久宿主控制 race 通过（14.905s）。策略／合同回归核心通过（0.238s）、Room 通过（34.693s）；Web 展示 14／14 通过，架构检查通过。日志保留在本地 `/tmp/teamx-m2b-*.log`，不纳入版本控制。

最终集中复验的核心 race 通过（46.201s）；同轮 Room 在共享工作区 M3b 通知字段同步期间遇到 `NoticeAction.Text` 编译不同步，失败日志保留为 `/tmp/teamx-m2b-final.log`。当前字段齐备后，Room 自动推进全部用例的 integration／race 补验通过（46.334s）。追加结果核对失败可见性后，最终核心推进及 next 的 integration／race 通过（40.780s）。Web Go 包及架构再次检查通过（0.488s／3.363s）。

未执行全仓回归、真实模型／Hub／浏览器自动旅程、Linux 组合或 M4 综合验收。上述组件和宿主证据不证明真实 worker 执行了作者报告中的测试，也不放行日常自动启动。

本轮未提交代码、执行真实远端业务写入或更新 Mac／Linux 日常服务。
