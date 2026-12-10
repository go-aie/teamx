# P3.1：准确代码准备与失败恢复

日期：2026-12-10。对应[代码评审与合并方案 P3.1](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#114-p3代码评审产品三线并行)。基线 HEAD `6d096a2a08dc55b8185f1e6d175fb230ed921a6c` 加已有 P1／P2 及其他在途工作，保留原工作区修改。收尾时 HEAD 前移到 `948a8bef416e6c53049c74918d7c1982c447483b`（独立协作 UI／控制视图提交），未涉及本项新增准备实现；该提交及已有 UI 改动不计为 P3.1 成果。

**P3.1 的原 Runner 隔离组件、Scion 准备适配和失败恢复验收已完成。** 当前实现准备 Assignment 的唯一任务分支：从准确仓库绑定下的 Epic head 取得候选 base，验证所需合入版本，再准确准备原工作目录。完整流程的正常 launch／恢复准入仍关闭；本项没有提供“只开发到待合并”的产品模式，没有执行生产任务或新建现场 Epic。

## 原执行 owner 与锁边界

Execution 在原责任记录上保存一个有界 CodePreparation，包含原 Assignment／Membership、三类绑定、非秘密账号／程序指纹、原目录、稳定操作 ID、准确任务分支、候选 base、依赖交付与实际合入版本、Review 来源和准备回执。私有目录、账号／程序指纹和 ClaimRef 不进入 ExecutionView；公开投影仅返回步骤状态、准确分支／base、所需版本和观察时间。

原 Runner 内部启动顺序为：原任务事实／ready → Acquire 并保存原责任 → 再查范围与依赖 → 保存准备意图 → 锁外准备 → 原 owner 核验并保存回执与 Baseline → 原稳定定向消息及 seq → 原 host.Start。clone 初始版本不再填新策略的 Baseline；只有准确成功回执能冻结它，后续恢复仍要求相同初始值。

准备读取和写入均不持 Runner.mu／controlMu，不占用任务 PendingID。维护使用既有 Runner ticker 和所选 Authority 的 Maintain／Observe 指示；没有第二个执行器或平台后台循环。没有租约的来源使用有界、排他的执行权观察，不伪造 ExpiresAt。准备完成后再 Observe 原责任，并保留并发维护产生的较新观察，不以普通 Revision 改变重做准备或整份覆盖 Execution。维护失效关闭准入，并沿原宿主暂停／结清链路处理已运行工作。

完整生产构造入口仍先拒绝未接通的新策略。隔离用例直接经过该入口之后的同一 Runner 构造、Begin、维护、Control、Recover 和 Close，未注册测试来源，也不开放一个生产准备专用入口。P3.2 及后续受管写、最终完整装配仍按主方案逐项接入；当前不把少量已实现步骤当成 ManagedWrites。

## 取消、恢复与目录保真

pause／stop 先保存原控制意图，再取消并等待准备 I/O 物理返回，随后调用原宿主 Pause／Settle。准备的迟到成功必须重新核对操作、控制修订、执行权和任务未知写，不能在暂停／停止后触发模型。恢复检查同样释放控制锁；后来的 pause 可以取代并结清耗时 continue／reconcile，被取代的原控制 ID 持久标记取消，重试不会复活模型。

准备意图一旦存在，后续只能 InspectPreparation，不重发 Prepare、不换分支／ID、不再 Acquire。响应丢失、回执保存失败、进程恢复均核对原意图。Recover 保留暂停，不执行模型；明确 continue 完成原回执核验、原定向交接后才继续。若首次候选读取在保存准备意图前取消，Recover 只恢复原执行权和事实，后续明确 continue 才能执行第一次准备；没有意图也就没有已授权的代码写，不能因此重新认领。

目录、Membership、仓库、依赖、账号／程序指纹不符，或 dirty／pending／conflict／不完整检出均阻塞并保留现场。Scion 适配不 reset、stash、重新 clone 或清理用户文件。依赖同时保留作者交付版本与实际合入结果；只将后者作为准备包含性前提，不能用任务 completed 或对象可读取代替集成证明。前置本地完成／结清事实由原宿主供应，正式依赖解锁仍属 P3.6。

## Scion 局部贡献

既有 CodeRepositorySource 增加 Workspace Account Call 内的 Preparation 局部工厂，复用 executeWorkspace 的固定程序、凭据快照、账号核验、Check fence、SRT／进程调用与结清。对象仅可在原 Call 有效期内使用；不保留结束的 SelectionAccess。完整 Repository.Bind 仍未提供，预检不会误报发布或完整仓库流程已可用。

写前复用原 Workspace.Check 的目录／metadata／origin 安全边界，并读取 native remote、status、HEAD 和完整检出状态，拒绝同名远端分支及不完整分支列表；用 merge-base 验证 base 实际包含所需结果。原意图以 0600 独占文件保存到私有 `.scion/teamx-preparation.json`，同步文件及目录后才执行一次 `switch -c --base`。只读恢复要求原标记、绑定、请求、目录 ref、准确 HEAD、远端分支和包含性均一致；同名分支或相同 base 本身不足以接管。标记与现场在失败后保留。

发布入口与工具绕过限制属 P3.2，Review／合入／正式完成属后续阶段。Scion 目标原子保护与安全任务收尾没有新增证据或放宽门槛。Epic 分支的正式启动写入、原成员装配与完整新策略入口仍随完整流程汇合，本项隔离用例提供已存在的准确 Epic 分支，不绕过当前 launch 的写前拒绝。

## 验证范围

非 Scion 组件使用独立任务来源、有界非租约 Authority、真实 Git bare 远端与完整副本。验证准确旧 base 会移除仅存在于较新 clone tip 的文件；真实 merge-base 的依赖正反例；准备中维护与状态保留；暂停／停止迟到结果；准备前取消与原责任继续；保存失败及重启只读恢复；恢复检查可被暂停；原控制 ID 取消；仓库／Membership／目录／程序指纹变化拒绝；公开投影不泄漏私有证据。

Scion 组件使用受控 native 响应和真实本地 metadata／意图文件，验证准确 argv、单次写、丢响应只读恢复、无标记拒绝接管、原意图不符拒绝，以及 dirty／pending／sparse／conflict／detached／身份／同名分支／列表不完整／metadata symlink 等保真拒绝。本项没有新增真实 Hub 或真实模型证据，P1.2 的既有原生观察与两项未通过门槛保持不变。

最终验证结果：

- `go test -race ./internal/app/collaboration/... ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/architecture -count=1 -timeout=4m`：通过；最终协作核心 46.537s、Scion 2.544s、架构 6.475s。
- `go test -race -tags=integration ./internal/room -run '^(TestCode|TestCollaborationPlanRepositoryReadinessAndLaunchPreflight|TestCollaborationLaunchIntent|TestCollaborationLaunchStatus|TestCollaborationExecutionReviewAndWorkerAuthority|TestCollaborationConversation|TestPrepared|TestRuntimeRecovery|TestDirectConversation|TestRoomWithoutDirectFields|TestDefaultAssistantInitialEnableAndPauseSurviveRestart|TestCollaborationStdinHelpExamplesThroughAuthenticatedCLI)' -count=1 -timeout=8m`：通过，56.955s。
- 新增准备用例已单独通过 race；最终整组包含补充的准备前取消、恢复 I/O 取消和原身份变化拒绝用例。原 CodePolicyUnsupported／完整准入关闭、旧流程和普通 Room 的回归继续通过。
- 本项 Go 文件 `gofmt -l` 与 `git diff --check`：通过。

以上不是完整仓库／浏览器／发行组合验收，没有将未运行的项目记为通过。本轮未出现测试失败；实现收尾中发现的锁边界和无意图恢复缺口已补实现与定向用例，再通过最终整组 race。

本项未运行浏览器、发行归档、Linux SRT 或真实 Hub／DSH 验收。Mac 和 Linux 日常服务均未升级或采用；本项未提交、push 或部署。
