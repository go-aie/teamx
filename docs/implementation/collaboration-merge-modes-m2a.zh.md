# M2a：统一动作及完成依据

日期：2026-12-11。基于 `e273167` 及工作区已有 M0、M1a 和相关展示修改增量实施；HEAD 不代表全部验证源码。范围依据：[主方案 M2a](../COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)。

状态：M2a 已实施并通过阶段验证；核心全量、架构检查、Room 定向及相关 integration／race 回归通过。自动调度、正式自动启动和日常部署仍未放行。

## 动作与完成链路

- `taskapi.Delivery` 和短输入 `DeliveryReferences` 同时支持有界 `author_checks`：准确 commit、description、result、required 和 evidence。报告作者来自当前 Assignment worker；输入不能指定 executor 或伪装 independent_execution。报告进入原 delivery、digest、历史版本、重试比较及公共 view。
- 自动准入要求至少一项 required passed、无 failed、所有 required 通过、unverified 为空。结构错误或不匹配 commit 的报告拒绝保存；缺失、失败或待验报告可如实交付，但阻塞自动交接，沿原责任正式补测／返工。
- 原 `CodeTransition`、`CodeMerge`、`FinishReceipt` 保存小型 `CodeActionBasis`。`reviewed` 引用真实 acceptance；`automatic` 引用 delivery ID／digest／epoch，完成时再绑定原 applied merge ID 和准确结果。自动依据明确 `actor=policy`，不填 Lead／人类 reviewer，不增加策略验收账本。
- 宿主 Go 入口为 `SubmitAutomatic`、`MergeAutomatic`、`FinishAutomatic`。入口内部构造依据，不接收可由 CLI／HTTP 自报的 policy 身份。三步复用原交接、目标协调器、受管合入、准确结果核对、任务来源完成和本地结清实现；新入口没有接入 dispatcher。
- 自动完成前后继续调用原 `inspectCodeResult`：回读准确原 merge、核对实际输入／结果、依赖包含性和当前授权目标保留结果。成功核对记入原 finish 的 `result_verified`，并不制造独立技术结论。仅远端已合入或来源提前 completed 不能解锁依赖。
- `requireCodeBasis` 和 `completedCodeBasis` 集中处理两档依据。进度与代码依赖共用完成判定，代码依赖的调用显式传入冻结 Definition；普通旧任务分支仍保留原完成语义。
- 进度的自动步骤归 `service`，完成显示 `automatic_completed`；`DeliveryAccepted`、当前 acceptance ID 和 `AcceptedBy` 不冒充独立评审。公共 completion／merge／transition view 保留准确依据引用；模式从同一 Definition 投影。
- 自动子任务可通过互斥的 `automatic_delivery_id` 引用当前交付发起原 `request_changes`；仍限定 Lead／操作者、当前版本、原控制及责任。新交付和正式返工使旧依据失效，历史报告及动作回执保留。

严格评审及最终集成继续要求真实的独立作者版本和结果 acceptance。相同目标 tip 前移仍沿原 `SameCandidate / SameVersion` 规则处理；实际合入输入由原 merge 回执证明，不把作者报告当结果测试。已保存的负面技术结论也会阻塞自动依据，不能被作者报告覆盖。

## 持久化与权限边界

新代码执行使用 Execution v2，由新 Definition 外层版本保护；旧构建原有 `Version != 1` 校验会拒绝它。旧 Execution v1 原样读取、保持旧严格动作回执，不迁移或自动升级。v1 不允许夹带作者报告、自动返工引用或新动作依据。

`ValidateFormat` 接入 Runner 构造、保存及 Room 读取：检查版本、历史交付 digest、依据类型／发起者、互斥 acceptance、原交接与 finish 一致性、结果引用和原有容量。重启装配另外核对冻结模式，自动依据不能装入严格模式或最终集成任务。`cloneExecution` 的原 JSON 深拷贝覆盖报告和依据；私有 claim、程序／账号绑定和目录继续不进入公共 view。

每次实际写入仍沿原取消 slot、锁外 I/O、控制版本重查、原责任和平台门禁。pending／unknown 保留原请求，只有原 reconcile 只读核对，不重放、不重新 acquire。恢复保留原暂停；后续写入必须走既有 continue，不因 automatic 解除控制。成功历史回执的重复读取不会重复远端动作。

公开 Preflight 仍返回 `automatic_subtask_merge_unavailable`。M2a 的 Go 组件入口证明统一依据可执行，不证明原 Room 循环已会自动推进；M2b 负责唤醒、预算、通知选择和原请求驱动，M4 负责真实旅程与综合放行。

CLI help、agent-guide、usage 和 Scion managed-code 指导已同步说明作者报告、自动动作 owner、正式补测及独立评审边界。没有改动原生平台批准规则或 worker 合入权限。

## 验证与证据边界

已通过新增自动依据矩阵：真实本地 Git 发布／合入／包含性，隔离任务来源与 Review fixture；不依赖真实账号。覆盖无 acceptance 的完整收尾、进度和依赖一致性、作者报告缺失／失败／pending／unverified、短／完整交付重试、历史补测与依据失效、新旧格式、严格 v2 回执，以及交接／合入／完成丢响应后按原意图重启恢复。

首次恢复测试直接推进下一步，被原暂停拒绝；已改为先断言暂停仍在，再调用原 continue。未修改生产恢复规则。共享工作区同步修改期间曾出现重复声明及尚未创建的展示类型导致的编译失败，合并接点后复验，未以该轮失败声明通过。

通过的验证命令：

```sh
go test ./internal/app/collaboration -run '^TestCodeAutomatic' -count=1 -timeout=4m
go test ./internal/app/collaboration ./internal/architecture -count=1 -timeout=12m
go test ./internal/room -run '^(TestCollaborationAuthorChecksInput|TestCollaborationExecutionGuidance|TestCollaborationCode(Input|Delivery)|TestCollaborationMergeMode)' -count=1 -timeout=4m
go test -race -tags=integration ./internal/app/collaboration ./internal/room -run '^(TestCode(Automatic|Merge|Completion|Result|Acceptance|Next)|TestCollaboration(AuthorChecksInput|CodeInput|ExecutionGuidance|MergeMode)|TestManagedScionLocalRejectionAndHelp|TestUsageSkill)' -count=1 -timeout=10m
go test -race -tags=integration ./internal/app/collaboration ./internal/room -run '^(TestCodeAutomatic(FullClosureAndDependencyBasis|FormatAndOriginalDelivery|SharedStrictV2Receipts|OriginalIntentRecovery)|TestCodeNext|TestTaskProgress|TestCodeProgress|TestCollaborationAuthorChecksInput|TestCollaborationExecutionGuidance(LocalFacts|StrictCodeNext))' -count=1 -timeout=5m
go test -race ./internal/app/collaboration -run '^TestCodeAutomatic(FormatAndOriginalDelivery|ReferencesRejectedByLegacyWorkflow)$' -count=1 -timeout=2m
```

核心无筛选全量通过（631.841s），架构检查通过（5.179s）；Room 定向回归通过（145.994s）。较大 integration／race 核心通过（504.752s）、Room 通过（225.053s）。扩大回归运行期间，最终小型修订包括按实际原 merge 依据选择结果 owner、空依据用 omitzero 保留旧序列化、旧任务分支提前拒绝自动返工字段及持久互斥校验；这些修订后的投影／历史／恢复／严格 v2 核心 race 复验通过（48.481s）、Room 通过（2.778s），最后的旧流程与持久格式收紧 race 复验通过（4.013s）。`git diff --check` 通过。

未执行全仓回归、真实模型／Hub／浏览器自动旅程或 Linux 组合验收。作者检查是 worker 的报告，本地 Git 组件验证不证明模型实际执行了作者所述测试。

本轮未提交代码、执行远端业务写入或更新 Mac／Linux 日常服务。
