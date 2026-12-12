# 协作房间自动合入与串并行 Epic 可靠性方案

2026-12-12 · 待评审 · 代码基线 `26fd4bb`，包含 `46bacaf` 的交接恢复与 PR 提醒改动。本文只定义拟议改动和验收条件。不包含对现有协作、仓库任务、配置或服务的变更。

## 1. 建议决策

**推荐主线为 R1 调度与失败分类 → R2 传递依赖验证 → R3 三处中断恢复 → R4 公网验收。** 将 R1 和 R2 分开提交，各自有独立回归测试。R1 后先用慢响应测试验证时间分配，R2 后用原始菱形图定位剩余中断。R3 按已经复现的三个位置逐个收敛。通过 R4 即可结束本轮。

产品目标是用户从私聊或 Room 确认启动，普通任务由 Worker 交付、服务自动合入，最终集成由 Lead 独立验收。用户只需再通过原卡授权指定最终目标。无人需要补发「继续」、手工核对已可证明的结果、修改任务依赖或重新派工。若仓库本身要求额外审批，仍须等待有权账号，单独记录该外部条件。

| 阶段 | 解决的问题 | 最小交付与退出条件 | 相对投入 |
| --- | --- | --- | --- |
| R1 | 首个普通任务就可能卡住，甚至误触发返工 | 长步骤有完整时间，短观察保留上限，未写入、未知和真实拒绝可区分，慢任务不会饿死同伴 | 中 |
| R2 | 标准串并行图到最终验收才冲突 | 原图无需增边，缺失任务和版本证明仍被拒绝，启动时能解释图错误 | 中 |
| R3 | 已有事实足够，流程仍依赖人类重新触发 | 发布只读核对、Lead 验收让行、返工定向投递三条故障用例通过 | 中，分三次提交 |
| R4 | 本地通过无法代表真实公网 | 固定候选、真实模型和 Scion，按第 7 节取证并判定 | 以验收时间为主 |

**如果只能先做一段，选 R1。** 它直接影响每个普通任务，也避免把超时交给 Lead 当作代码缺陷。要承诺原始菱形图可用，R2 必须完成。只把时间改为 15 秒，或要求用户给最终任务补齐所有冗余边，都不能作为交付标准。

沿用现有 [合入模式与评审交互](COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)、[Agent 使用简化](COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md) 和 [Scion 受管代码交付](SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md) 的责任边界。复用 Room dispatcher、Runner、Execution、平台适配器、现有操作卡与事件回执。首轮不另建队列、后台轮询服务、通用重试框架或第二套业务账本。

## 2. 实测依据与完成口径

12 月 12 日公网 Scion，真实 DSH、Lead、Worker 和浏览器。原版使用当时工作树构建，包含后来提交为 `46bacaf` 的协作改动。对照构建通过临时 Go overlay 增加计时，在 `awaiting_review` 采用 15 秒预算，同时改变了尾段准入和部分收尾预算。两轮交付版本不同。以下耗时是单次调度步骤的观测值，不能推算公网分位数或单个 HTTP 请求耗时。

```text
           ┌─ T2 ─┐
T1 ────────┤      ├── T4（最终集成）
           └─ T3 ─┘
```

| 位置 | 现场事实 | 设计含义 |
| --- | --- | --- |
| 原版 T1 | PR 可合入，反复观察，两分钟以上无合入意图。保留 5 秒计时复现，一次在执行权观察时超时，另一次本地已存意图、适配器尚无合入记录，随后显示 rejected | 核对写入边界，不能从 open、允许合入或超时推断远端结果 |
| 对照 T1–T3 | 自动合入分别用时 14.04、13.14、13.50 秒。两名 Worker 同时运行，交付和实际合入结果都传给 T4 | 保留现有并发与受管合入。验证真实耗时而非只跑快速替身 |
| 发布与收尾 | 一次发布 15.20 秒超时，原提交已到达，人工核对、继续后恢复。四次首次收尾都超时，之后自行完成 | 发布缺少同等恢复能力。收尾优先复用原流程 |
| 最终验收 | T4 直接依赖 T2/T3，Lead 独立测试通过，保存结论冲突。补 T1 直连边并重派后通过 | 任务就绪和最终覆盖采用了不同判定 |
| 人机协作 | Lead 两次遇到后台 I/O 占用并结束回合，人工提示后继续。另有返工已保存但投递无序号，Worker 未收到 | 不能依赖模型自行猜测是否重试或用户再次发消息 |
| 完成 | 对照最终 4/4，独立克隆 13/13 通过，父 Epic 开放、Room 未结束 | 这是干预后的业务闭环。原版无人干预验收仍未通过 |

分开报告三件事。① **交付完成**要求所有有效任务的真实合入结果、平台任务完成和本地结清均可核验，最终目标包含应有版本，Lead 有作者和结果两份独立结论。② **父 Epic 关闭**取 Scion 原生状态。③ **协作结束**取 Room 的 `control.ended`。[task_progress.go](../internal/app/collaboration/task_progress.go) 将容器排除在任务总数外。本轮只自动推进①，分别展示②③，不新增父对象写入或自动结束 Room。若要求三者全自动，需另行定义关闭权限、冲突恢复和用户可撤回边界。

## 3. R1 · 让每次调度有足够时间，并保留写入安全

### 3.1 按动作分配时间

入口在 [collaboration_dispatch.go](../internal/room/collaboration_dispatch.go) 的 `advanceCollaborationCode` 和 [code_advance.go](../internal/app/collaboration/code_advance.go) 的 `AdvanceCode`。当前约每 10 秒调度，Room 单轮最多 45 秒，代码推进共享 20 秒。交付中或 delivery_ready 通常 15 秒，已有合入结果通常 10 秒，其余 5 秒。自动合入恰落在最后一类。Runner 内部的 45 秒无法延长父上下文。另有 [collaboration_operation_actions.go](../internal/room/collaboration_operation_actions.go) 给每个待核对合入 2 秒，错误被丢弃。

**首版建议值**如下。生产参数先用包内常量，测试可缩放。保留 45 秒和 20 秒两个外层上限，不增加并发写入。若实测不足，先按阶段定位，再决定拆分步骤或调整上限。

| 工作 | 初始预算与准入 | 到期行为 |
| --- | --- | --- |
| 后台 PR 刷新、等待平台门禁 | 单次最多 5 秒，受本轮剩余时间限制 | 释放 I/O 占用，计入对应读取失败，不持有目标预留等待下一轮 |
| 发布、创建/更新 PR、自动合入、自动及已验收任务的收尾 | 单次最多 20 秒，进入长步骤前建议至少剩 18 秒。自动合入若已做同轮刷新，扣除已用时间，首次进入合入预检前至少剩 15 秒 | 准入不足则保留原动作并让到下一轮，未调用不计失败。结果不确定进入原请求核对 |
| 自动交接、已验收交接 | 保留单次 15 秒和至少剩 10 秒才启动的现有策略，继续使用已实现的交接检查退避 | 先区分纯读取、原交接状态待查和已应用，沿原交接路径处理 |
| 交付引用装配、普通等待、只读状态投影 | 依现有路径区分本地计算和外部读取，投影零平台 I/O | 避免为已完成、无动作的 Runner 预留长时段 |
| 原合入结果核对 | 复用 `ObservePendingMerge`，原 2 秒先量化。若完整核对稳定超过 2 秒，在原只读入口按剩余时间限额轮转，不得逐个 Runner 无上限累加。暂停时仍允许原有只读核对，禁止解除暂停 | 记录本轮结果，不因一次核对超时发出新合入 |

实现顺序如下。

1. 在 collaboration 包中从已有提交子步骤、`SavedCodeNext`、`ReviewedServiceNext`、`CodeReviewNext` 和已存回执推导本轮工作量。Room 只据此分配时间。复用同一决策逻辑，`AdvanceCode` 仍在实际执行时重读控制和准入。不得把预算分类当作写许可。
2. 拆开「刷新」和「刷新后可能合入」的超时。刷新使用短子上下文，后续使用仍有效的外层上下文。第一次没有 PR 观察时也能刷新。若刷新刚把任务变为可合入，允许在余量充分时继续，或让下一轮优先处理。避免每轮重复刷新又因余量永远不足而跳过。保留合入前的候选、执行权、目标和平台门禁复验。
3. 以实际 deadline 计算余量，淘汰 `budget == 15s` 判断。轮转游标只记录已经尝试的 Runner。若第一个慢读取已消耗 5 秒，同轮仍有约 15 秒，可按 10 秒准入下限执行另一任务的交接。若下一项是需要 18 秒的长步骤，则本轮结束，下一轮从该项开始。优先满足现有 `TestCollaborationAutomaticSlowPeerBudget` 的同轮同伴交接与 8 秒上界。禁止用放宽测试或把所有读取一律拉长来通过。
4. 优先保证长操作能拿到完整窗口。对已累计多次的串行检查记录耗时，尤其是 `refreshCodeReview → inspectCodeCandidate → Reviews.Merge → checkMergeResult`。进入适配器新写入前检查时间余量，首版可在适配器首次持久化私有合入记录前设置 5 秒最低余量，作为避免临界启动的保护，实际值按分段耗时校准。余量不足时在仍确定未写入的位置退出。已发出后到期，走结果核对。暂停、停止、服务关闭和调用方取消立即优先，禁止脱离父上下文执行。

### 3.2 修正「未执行」误判为「平台拒绝」

[Runner 合入](../internal/app/collaboration/code_merge.go) 在平台调用前保存 `CodeMerge`，`saveMergeResult` 会把 `ErrNotApplied` 归为 rejected，[code_next.go](../internal/app/collaboration/code_next.go) 又据此引导 Lead 返工。[Scion 合入](../internal/app/builtinplatforms/scion/code_merge.go) 可能在重读 PR、检查执行权、检查签发方时返回该错误。创建临时授权的结果不明也可能包含这个错误。必须保留失败阶段和副作用边界。

| 证据 | 原操作如何继续 | 绝对禁止 |
| --- | --- | --- |
| 尚无意图，纯读取暂时失败 | 下轮重做准入，绑定原交付，有限退避 | 生成返工请求 |
| 已存合入意图，适配器明确证明在任何私有写入、签发和发送前因暂时读取失败退出 | 仅自动模式可对相同原请求重新准入。能证明完整身份和版本不变才继续 | 单凭 ErrNotApplied、缺私有文件或 PR 仍 open 重试 |
| 签发可能发生、已保存 Sent、超时位置不明、响应丢失、回执保存失败 | 保留原 ID、预留和责任，沿已存在的 inspect 核对。无法确定时交操作端 | 再签发、再 land、删记录重试、换 ID |
| 原平台有明确拒绝证据 | 识别真实合入冲突、门禁未满足、权限问题、目标变化。按对应责任处理 | 把批准等待、账号问题归为代码缺陷 |
| 合入已成功 | 只核验实际结果、完成原生任务并结清 | 再次合入或只凭任务 closed 解锁 |

建议由适配器在**确实尚未开始任何副作用**的白名单分支返回有类型的阶段信息，复用 `codeapi.OperationError` 和 `Failure`。不要用错误字符串、通用 `transientCodeFailure` 或 `!Sent` 判定可重放。已跨越私有记录的 `!Sent` 仍可能存在签发副作用，需同时检查 `inspect` 的历史分支。

如需跨轮保留安全重试资格，只在原 `CodeMerge` 增加可选、可验证的预写失败记录（阶段、错误分类、尝试次数、最早重试时间），沿原请求恢复。保存成功后才可重新准入，每次调用适配器前必须先落盘清除重入资格，进程在此后退出按未知处理。保留原请求 ID、请求体、交付摘要、基础版本和授权。重新读取候选、分支、目标版本、绑定、执行权、控制与预留。任何漂移终止重试，转重新判断。原 `mergeCode` 对已有 ID 会直接返回历史状态，需有受限的内部续办分支。同步检查 `unresolvedMerge`、`MergeCoordinator.Restore`、`reconcileMerges`、状态校验与 UI，不能一边核对一边重发。旧记录没有明确证据时一律维持保守语义。对外同 ID 调用仍只返回既有记录。首个提交先做到正确分类和禁止误返工，再启用有证据的内部续办。如果无法证明原请求可安全续办，必须保留操作端处理，不得凭超时猜测。

沿用 [code_failure.go](../internal/app/collaboration/code_failure.go) 的读取重试和交接退避。新增自动重试建议同一操作、同一步骤最多 3 次额外尝试，间隔 10/20/40 秒，由现有调度驱动。已有交接策略保持原值。刷新成功不能清零另一阶段的连续失败。涉及写准入的次数须持久化，重启不得重置。耗尽后保留原操作卡和具体原因，不反复唤醒 Lead。

## 4. R2 · 保留直接派发，按传递依赖验证最终集成

### 4.1 统一判定

[code_dependencies.go](../internal/app/collaboration/code_dependencies.go) 的 `CompletedCodeDependencies` 只取直接 `blocked_by`。`checkFinalCodeDependencies` 却要求每个有效普通任务都在同一列表内。[execution.go](../internal/app/collaboration/execution.go) 的 `dependencySetMatches` 还要求列表与直接边完全相符。把祖先直接塞进原列表会破坏派发、准备和恢复。

建议保留两种用途，使用同一份原生任务观察。

- **直接依赖**决定当前任务何时可开工、交付引用和工作区准备。保持 `Execution.Dependencies`、`CodePreparation.Dependencies`、`Request.Required` 的直接依赖语义与原顺序。T4 仍只记录 T2、T3。
- **最终覆盖**决定是否可以接受、合入和完成 T4。沿 T4 的 `blocked_by` 向上遍历，得到 T1、T2、T3，T1 去重。父子关系只区分范围与容器，不产生前置边。不得根据编号、任务标题、分支已有内容或任意历史合入推断依赖。

在 collaboration 包增加纯函数，建议输出「直接边索引、最终可达任务、未覆盖的必需任务、结构性错误」。按完整 TaskRef 建索引，采用带访问状态的 DFS 或等价算法，复杂度 O(V+E)，只读原始观察。区分以下两次使用。

| 时点 | 输入与判定 | 失败处理 |
| --- | --- | --- |
| 启动卡预检、确认前 | 最终任务已选定，复用 [collaboration_code_policy.go](../internal/room/collaboration_code_policy.go) 已读取的完整范围。校验根、成员、集成任务为有效叶子、依赖可解析且无环、从最终任务沿前置边可达所有必需叶子。此时不要求任务已完成 | 列出缺失编号或环路，阻止创建执行。未选定集成任务时先走现有选择流程。来源暂不可读允许刷新 |
| 派发最终任务、作者验收、合入前、结果核验与收尾 | 对新鲜且完整的观察重新判定，再核对原执行和实际版本。核对已完成的最终任务沿用现有 scope 归一化 | 拒绝变更后的不完整证明，指明发生变化的任务。已经发生的写入保留回执，只处理剩余步骤 |

排除 Epic、存在子节点的容器，以及原规则允许忽略的已取消、无认领且无交接的历史叶子。任何显式前置指向取消项仍不能视作完成。拒绝重复任务、重复边、自环、未解析或跨范围前置。缺少范围、范围被截断或过期先标为观察不足。只作用于带代码策略和指定最终任务的流程。无最终集成的交付范围保持原行为。

### 4.2 验证每一条依赖边和实际版本

1. 在 [collaboration_code_services.go](../internal/room/collaboration_code_services.go) 提取按 journal 顺序读取原执行的逻辑，包括已归档执行。沿用 `CompletedCodeDependencies` 对最新责任的选择与结清条件，不可回退到较早成功的执行。最终任务可经只读宿主接口取得上游执行摘要。在 Runner 锁外读取，按同一 Room、任务范围和绑定过滤，提交前复查控制版本与候选。不要在每个普通任务或 UI 查询中递归访问 Scion。
2. 每个必需祖先都要有原生 completed、无认领/交接、业务完成、可归档、有效的交付、合入与完成回执。检查原任务绑定、仓库、Epic 目标、PR 身份、作者提交和实际合入版本。沿每条 `child blocked_by parent` 检查 child 原准备记录里的 parent 交付与结果，必须与 parent 当前有效完成凭据一致。任一缺失或错版都停下。不能用最新分支头替代旧凭据。
3. 从核验通过的记录构造临时、稳定顺序的祖先结果集合。任务身份逐一校验后，仓库版本可按完整 VersionRef 去重。让 `inspectFinalCodeInputs` 核验最终作者候选包含所有实际合入结果。让 [code_result.go](../internal/app/collaboration/code_result.go) 的 `inspectCodeResult` 核验不可变合入结果和当前授权目标都包含所需版本，保留现有合入双亲证明与实际结果自身的检查。应用在最终作者接受、受管合入和完成的共同路径，避免只修首次验收。
4. 原直接边上限为 32，Scion [Contains](../internal/app/builtinplatforms/scion/code_preparation.go) 单次最多 32 个 required。保留直接边限制。传递集合如需分批，固定同一个被检版本、每批最多 32、逐批校验原样返回的 required 和新鲜度，任一批失败均不放行。覆盖「32 个结果加实际合入本身」的边界，禁止截断或每批改查最新分支。首轮性能目标限定小 Epic。
5. 现有 Room 可用原准备和回执重新证明时继续。旧快照缺证据时展示缺失项，沿正式路径重新安排受影响任务。不得直接改 journal、把旧拒绝改成可重试、重算历史授权或补写平台依赖。新旧执行混用必须有恢复测试。

诊断建议区分「最终任务未覆盖 T1」「T2 使用的 T1 版本与原回执不符」「当前目标未包含 T3 合入结果」和「任务来源暂不可读」。在保存验收之前可以准确判定的失败返回 `not_applied`、原因和相关任务引用，不要求用户核对不存在的写入。若已持久化或回执不明，按真实结果返回。复用现有 acceptance epoch 失效规则。

## 5. R3 · 只修三处已复现的中断

### R3a 发布已到达，服务只读核对原操作

入口为 [code_submission.go](../internal/app/collaboration/code_submission.go)、[code_publication.go](../internal/app/collaboration/code_publication.go) 和 [Scion InspectPublication](../internal/app/builtinplatforms/scion/code_publication.go)。当前 `AdvanceCode` 见 publicationPending 即转提醒。单独延长预算无法消除此类故障。

- 仅处理服务接管的正式交付、原 publication ID 尚未确定且失败属于超时或暂不可用的情况。在通用 pending 早退之前识别，复用 `publicationIO(..., inspect=true)` 的原请求检查，和人工核对共享同一 I/O 槽。一次只处理该子操作，不自动执行整套 operator reconcile 或 continue。
- 必须验证原工作区标记、绑定、原请求、`land --status` 的精确结果、预期 head、未 rebase 和实际分支头。只凭远端有相同提交不足以确认。确认后先保存 published，再核对执行权、控制、交付与工作区，只有本次发布导致的 blocked 才可恢复原提交阶段。下一轮沿原 submission 的 PR 子操作继续，不能重新 push，也不能重启 Worker 开发。
- 已有 published 回执但后续执行权检查失败时只复核执行权。明确未应用沿正式失败路径反馈，冲突、证明不足或耗尽次数保留操作卡。若人工已暂停、核对、停止，服务不能自行解除。严格区分正在调用的 pending 和调用结束后仍未知的操作。PR 创建/更新未知沿现有原 ID 检查，首轮不扩展自动写入。

### R3b 让 Lead 能完成一次有效验收

[code_acceptance.go](../internal/app/collaboration/code_acceptance.go) 的 `preparationDone` 是共用 I/O 槽。看到非空无法知道占用者。仅对明确由 `refreshCodeReview` 持有的后台只读刷新让行。

- 给现有槽增加临时用途标识。Lead 验收遇到后台刷新，登记等待、释放锁，等待原 done 或请求取消，建议上限 5 秒。等待期间跳过下一次非必需刷新。重新持锁后沿原入口完整检查原 ID、请求体、revision、候选、验收阶段和控制。不自动替换 revision，不复用过期判断。活跃写入、结清和人工恢复仍由原持有者处理。取消和所有退出路径都要清理等待标识。
- 如果等待耗尽且明确未保存，返回可操作的 `execution_operation_in_progress / not_applied`。指导 Lead 先重读当前任务，同一证据有效时沿原请求继续。若模型回合已结束且原动作仍归 Lead，复用 [syncReviewedInputs](../internal/room/collaboration_reviewed_inputs.go) 为这次明确失败补一次可去重的就绪提醒，原验收已保存、阶段变化或暂停后抑制。已有提醒会按原 key 去重，不能假设再次轮询自然唤醒。禁止每个 tick 新建事件或替 Lead 保存结论。
- 同步 [执行指导](../internal/room/collaboration_execution_guidance.go)、相关 CLI 帮助、Agent 指导和 [Scion 受管代码说明](../internal/app/builtinplatforms/scion/guidance/managed-code.md)。明确用协作状态核对验收，区分未保存、原操作处理中和结果未知。普通自动任务无额外 Lead 技术验收。最终任务的两次独立核验、平台批准和原用户授权均保留。

### R3c 返工已落盘，补齐原定向投递

[code_transition.go](../internal/app/collaboration/code_transition.go) 已有 `TechnicalPending`、`resumeCodeTechnical` 和原投递序号。[collaboration_execution.go](../internal/room/collaboration_execution.go) 已按请求和 Assignment 派生稳定消息 ID。先用故障注入确定 busy 来自成员恢复、Room 写入还是启动。现场证据仅能证明尚未记录投递序号。

1. 在 `AdvanceCode` 现有 `TechnicalID != ""` 早退前识别持久化未完的返工。串行执行原续办逻辑，避免与 Lead 同 ID 重试、恢复和停止并发。若编辑权转换 pending 或 unknown，先核对原转换，不重复发起。无编辑权不唤醒 Worker。
2. 序号为零时以原消息 ID 投递。若投递已成功但保存序号失败，读回同一回执。序号已存只补必要的启动与结清，先确认原 Worker 是否已启动。全部确认后才清除 pending。保持原成员、交付、工作区、Session 和 PR。重派须由另一个明确控制动作发起。
3. 仅对可证明安全的 busy 做有界重试。投递未确认时显示「返工请求待送达」，不能把下一步标成 Worker 已开始修改。原生明确合入冲突应给 Lead 冲突依据。不得引导其虚构作者测试或代码问题。

## 6. 状态、提示和兼容

把最小的状态修正随 R1–R3 一起交付。核心层确定动作归属和原因，Room 负责观察与通知，UI 只消费投影。沿用 [task_progress.go](../internal/app/collaboration/task_progress.go)、[collaboration_progress.go](../internal/room/collaboration_progress.go)、[collaboration_attention.go](../internal/room/collaboration_attention.go) 和 [collaboration-presentation.mjs](../internal/web/assets/features/collaboration-presentation.mjs)。

| 事实 | 建议显示 | 谁继续 |
| --- | --- | --- |
| 只有 `next.action=automatic_merge` | 等待自动合入 | 服务 |
| 确有当前步骤在执行 | 正在检查合入条件 / 正在提交合入 | 服务 |
| 写入前读取超时，尚有次数 | 合入检查超时，将自动重试 | 服务 |
| 原写入待确认，仍在安全核对期 | 正在核对原发布 / 合入结果 | 服务只读 |
| 证据不足、预算耗尽或不允许自动恢复 | 结果待核对，说明原操作、失败阶段和下一步 | 原操作卡指定的责任人 |
| 原生审批、最终目标授权、真实技术冲突 | 等待平台批准 / 等待你授权 / 合入冲突待处理 | 有权平台用户 / 原用户 / Lead |
| 交付已经完成 | 已完成 4/4。另列父 Epic 与协作状态 | 有需要时由用户结束协作 |

- 建议在单个 Assignment 的只读投影上提供可选的当前步骤、是否正在调用、最近失败阶段/原因、失败次数和下次尝试时间。可从原回执得出的内容不再存一份。临时运行标志在退出和重启时失效，无可靠证据时只显示「等待」或「核对」。不能通过 Room 级 `dispatch.error` 推断某个任务失败。
- 聚合计数、任务图、详情、Lead 状态和用户提醒使用同一归属。等待依赖的节点仍显示等待前置。只有已经交给用户的操作才提供按钮。后台短暂占用、可安全恢复的等待和快照中的瞬态 pending 不产生催办或待答问题。复用现有通知宽限和去重，保留真实告警。旧失败回执保留在历史，不覆盖当前成功状态。
- 诊断记录只需任务、Assignment、阶段、剩余预算、实际用时、超时来源、结果类别、重试次数和是否进入平台写入边界。区分父上下文耗尽、步骤超时和显式取消。记录 **意图数、适配器调用数、真实推送/合入/关闭次数** 三个层次，禁止把工具调用数当作真实写入数。禁止输出令牌、租约、私有路径、请求正文与原始凭据。
- 存量记录先检查版本校验、恢复、同 ID 重入及旧二进制对新增字段的处理。若新增写入资格旧程序不能安全理解，必须使用现有版本机制拒绝不兼容恢复，或先只交付保守分类。回退前暂停新增派发，逐项核对在途操作与服务所有权。禁止清理预留、覆盖执行文件或用旧版本重放未决请求。正常关服可能释放活动责任，暂停保留与异常中断恢复分别测试。

## 7. 测试与发布判断

### 7.1 每个提交必须留下可复现的回归

| 层次 | 最少用例与断言 |
| --- | --- |
| R1 调度 | 模拟刷新约 2 秒、整次合入约 14 秒、剩余窗口不足、两个慢任务轮转、暂停与取消。短刷新被卡时另一任务同轮交接。长操作跨轮让出后能取得完整窗口。用可控时钟或缩放超时，保留原慢同伴测试 |
| R1 写入 | 预检超时、意图落盘后安全失败、签发响应丢失、Sent 后断连、平台明确冲突、回执保存失败、同目标竞争。注入点前后分别重启。断言不重复真实写入、不重签未知授权、不误发返工、目标预留最终正确释放 |
| R2 图与证明 | 单链、菱形、冗余直连、嵌套容器、取消历史、孤立任务、环、截断、跨范围、运行中变边、重复责任、祖先错版、目标回退、分批边界。成功用例同时断言直接依赖集合不变和全部实际结果可达。缺证据时不得合入 |
| R3a 发布 | 平台成功后丢响应，原标记及精确回执匹配时无需操作员即可继续。标记缺失、只有同名分支、预期头不符、暂停中、人工并发核对均不得自动放行 |
| R3b 验收 | 刷新占用与 Lead 保存同时发生，原证据只保存一次。等待时用户暂停、变更交付或 revision，必须重新判定。等待超限且回合结束时只补一次提醒。已有授权和已消费事件重启后不重复 |
| R3c 返工 | 转换成功后 busy、消息已发但序号未存、启动后回执丢失、同 ID 竞态、重启及终止。原消息只投递一次，原 Worker 不重复启动，真实冲突仍可正式返工 |
| Room / Web | 保留 lead_review 与旧严格流程、最终授权、平台批准和同目标互斥。模拟等待、重试、核对、真实冲突和完成，核对图、详情、按钮、移动端和读接口无写入 |

建议从 `code_advance_test.go`、`code_merge_{test,restore_test,observation_test}.go`、`code_cancelled_test.go`、`code_submission_test.go`、Scion 的 `code_merge_test.go` / `code_publication_test.go`、Room 的 `collaboration_automatic_test.go` / `collaboration_reviewed_inputs_test.go` / `collaboration_acceptance_test.go` 扩展。开发阶段先跑改动相关测试，合并前执行以下回归。新增竞态用例命名要覆盖筛选表达式，或指名补跑。

```sh
go test ./internal/app/collaboration ./internal/app/builtinplatforms/scion ./internal/room
go test -race -count=1 -run 'Automatic|CodeAdvance|CodeMerge|CodePublication|FinalScope|Reviewed|TechnicalRequest|Handoff' \
  ./internal/app/collaboration ./internal/app/builtinplatforms/scion ./internal/room
node --test internal/web/tests/web_collaboration_{presentation,operations,startup}_test.mjs
```

### 7.2 公网验收必须从用户入口开始

1. 固定最新候选，记录源码提交、未提交差异、二进制摘要、DSH/scn 与模型版本。独立目录、端口、数据、凭据副本、工作区和浏览器，保持 Mac/Linux 日常服务不变。使用获准的真实 Scion 测试仓库、新 Epic、独立代码目录和非默认目标分支。每次写入和最终授权按该轮批准范围执行。旧实验的授权不沿用。
2. 复用 [归档入口](../internal/room/collaboration_archive_real_test.go) 的隔离配置、[浏览器驱动](../internal/room/testdata/collaboration_merge_m4_browser.cjs) 的卡片路径及原模型证据采集。新增显式选择的公网场景，校验仓库、目标和运行标识。不要直接运行会建仓、改保护、注入故障或清理 Issue 的回环脚本。上轮本机临时驱动退出成功不构成验收。
3. 预建 T1 → T2/T3 → T4，仅四条边，T4 **不直连 T1**。两个中间任务使用不同文件且均调用 T1，T4 调用二者并测试组合结果。原会话自然语言发起，启动卡选自动合入、并发 2。保留正常 Agent 指导，不注入逐阶段答案。浏览器只确认启动和最终授权。真实平台审批如有需要由独立有权账号完成并另列，不改保护规则。
4. 采集四个任务的实际时间线、原操作 ID、状态/回执、平台结果和模型工具记录。验证 T1 结清前没有 T2/T3 开工，两名 Worker 的真实执行区间有交集，T4 在二者完成并结清后才启动。派发时间接近或 Worker 已预留不算并行。核对交付提交、合入版本和目标包含证明。普通任务不得由 Lead 代做技术验收。
5. Lead 在独立工作区核验准确作者版本，完成交接并接受作者结论。出现原用户授权卡，授权前无最终目标写入。授权后无需额外消息，Lead 发起受管合入并核验实际结果，服务完成收尾。独立克隆最终目标，确认 HEAD、运行全量测试、检查变更范围及默认分支未被本次验收修改。核对四个原生任务完成、四个本地执行结清、无悬挂认领/未决写入/重复问题，另记父 Epic 和 Room 状态。
6. 第一轮成功即可证明该候选跑通过一次。建议同一构建再独立跑一次原图后才报告「连续两次通过」。冗余边、慢响应和重启矩阵优先放在确定性测试或隔离 Hub，不要求在公网重复制造异常。若任一轮需要人工核对、补提示、改边、重派、临时 overlay 或手工关闭才继续，记录第一个阻塞点与后续干预，归类为「干预后完成」。修复换构建后重新计数，不拼接不同轮次的通过项。

### 7.3 本轮到此为止

不把父 Epic 自动关闭、自动结束 Room、旧协作批量迁移、Scion 协议改造、全量 UI 重做或跨平台发布纳入主线。若真实测量显示 20 秒仍经常不足，先根据分段耗时决定是否将可独立验证的原结果核对放到下一轮，再评估更大的调度改动。最终报告分列原版、候选、人工介入、实际部署与尚未验证的边界。
