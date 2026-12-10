# P3.2：受管发布与原意图恢复

日期：2026-12-10。对应[协作代码评审与合并方案 P3.2](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#114-p3代码评审产品三线并行)。基线 HEAD `948a8bef416e6c53049c74918d7c1982c447483b` 加既有 P1／P2／P3.1 和其他在途修改。实施期间另有 P3.3 评审代码并行变化，保留其修改，不将其实现或测试列为本项成果。

P3.2 在原 Runner 上实现唯一任务分支的受管发布、准确远端 head 回执与失败恢复，并同步提供 CLI／HTTP、状态、帮助、指导及对应普通工具限制。验收范围为隔离组件与既有装配回归；没有启动现场新代码协作，也没有证明 Scion 真实 Hub 发布接通。完整新代码策略准入仍关闭，目标保护与安全任务收尾两项原生门槛保持原结论。

## 原 owner、版本与回执

原 worker 使用 `teamx collaboration publish --assignment ID --id STABLE_ID --revision EXECUTION_REVISION --input -`，输入为 `{"publish":{"expected_head":{"repository":{"provider":"...","instance":"...","repository_id":"..."},"id":"EXACT_COMMIT"}}}`。仓库、原目录与唯一任务分支来自冻结绑定和成功准备回执，不允许调用者替换。HTTP 路由与 Agent 执行凭据白名单同步接入；操作者、Lead 与其他 Membership 不能冒充作者发布。

Execution 保存有界 CodePublications 历史，绑定 Assignment／Membership、三类来源、非秘密账号／程序指纹、原目录、准确候选、原请求 ID／revision 与结果。公开 `publications` 仅投影请求 ID、候选、步骤状态及远端回执，不暴露目录、凭据或 ClaimRef。初始 Baseline 不因发布、暂停或恢复而改写。通用核心独立保存候选和实际远端版本；来源改写版本时不继承旧候选上的检查，已有成功回执也不能被后来的不同版本覆盖。

发布先核对当前任务范围、依赖、原执行权和工具／控制，再持久保存意图；长 I/O 不持 Runner.mu／controlMu，不占用任务 PendingID。使用原准备链路的可取消 I/O 槽和维护循环，没有第二个执行器或平台调度器。发布完成后重查原身份、控制修订、原执行权及真实回执，保留同时发生的维护更新。

## 失败、暂停与恢复

保存意图后只允许调用一次 Publish；相同成功 ID／body／revision 重试返回保存结果，不重复发布或回滚当前版本。回执保存失败、丢响应和重启均保留原意图，后续只调用 InspectPublication，不换分支、账号、任务或请求 ID。status 不继续写入；未知结果返回 `code_publication_unknown`／`outcome=unknown` 及原操作 ID，由原操作者 reconcile。

来源明确证明尚未发生写入时保存 `not_applied` 回执，返回 `code_publication_precondition`，允许 worker 修正准确 HEAD、干净状态或工具等前提后，以当前 revision 创建新意图；原拒绝记录保留，不把已知写前失败泛化成操作者 reconcile。远端已保存的终态 rejected 可只读确认未应用；queued、verifying、unknown／过期仍不能推断未写。

pause／stop 取消并物理等待发布 I/O；迟到成功不能恢复编码。停止时先保留控制意图、结清本地工作，再只读核对未知发布；尚不能确认结果时保留原任务责任，不提前释放。后续停止重试只读核对后才可完成原责任释放。

编码后恢复使用 WorkspaceInspector 核对原准备标记、仓库／目录／分支、干净完整检出和初始 base 的真实包含性，允许正常已提交后继版本。尚未交接编码的准备仍使用 P3.1 严格准确核验，不放宽初始 Baseline；dirty、冲突、元数据或身份变化保留现场，不 reset、stash、sync 或重新 clone。

## Scion 适配与工具边界

原 Workspace Account Call 局部仓库对象增加发布／检查能力，继续复用固定程序、私有凭据、账号 fence、进程隔离与结清；完整 Repository.Bind／ManagedWrites 并未因此开放。

适配核对私有原准备标记、native remote／status／HEAD、完整 metadata、已提交 pending head／stack，以及包含性。Scion 的 pending commit 是正常未发布代码；它与协作未知写入不同。只允许准确本地 HEAD，写前确认目标任务分支和 fast-forward 关系，拒绝无变化发布。以 0600 独占文件保存原发布意图并同步文件与目录后，仅执行一次 `land --fast-forward-only --request-id ORIGINAL_ID`。

响应和恢复均通过 `land --status ORIGINAL_ID` 的准确 repo／request／landed／tip／version／rebased 字段，以及远端唯一任务分支实际 head 核对。无原标记、不同意图、版本改写、远端漂移和非完整响应拒绝；原生 24 小时状态保留边界不被本地同名分支替代。只读恢复不再次 land 或修改本地副本。固定 `scn 0.1.33` 的帮助与已有该版本源码用于核对参数／响应形状，受控组件结果不代替当前 Hub 合同证据。

Scion 自己解析新代码策略的普通工具 argv，Room 只选策略与适配钩子。查看、commit 和文件恢复／冲突处理可用；land／push、分支创建删除／切换、sync／rebase／reset／undo、目的地覆盖和未知写变体拒绝，任务与 Review 生命周期由受管入口负责。只读 land status 可用。普通 Room 和既有非代码协作保留原规则；没有在全局先禁用旧发布能力。

## 验证与边界

通用组件使用独立任务／评审绑定、有界无租约 Authority、真实 Git 工作副本与本地 bare 远端，覆盖真实发布、历史与稳定 ID、防止未知结果换 ID、回执保存失败／重启只读恢复、已知写前拒绝纠正、准确身份／版本／执行权、维护与暂停／停止竞态、原 Baseline 和公开信息边界。

Scion 组件使用真实 metadata／私有意图文件与受控 native 响应，覆盖正常 committed head、准确单次 land argv、丢响应只读恢复、dir／repo／branch／HEAD／dirty／sparse／conflict／symlink 保真拒绝、未知／排队／拒绝／响应缺字段、远端漂移和不同原意图。原生参数测试覆盖 git 拼写别名、分支简写、全局覆盖及未知写变体，并验证普通 Workspace 仍允许原 land。

HTTP／CLI 使用原 Room、执行身份和认证入口，验证结构化输入、原 ID／revision、非作者拒绝、新旧流程隔离及 reason／outcome 保真。完整新策略的正常启动仍按原预检写前拒绝；本项没有生产专用的“仅发布到待合并”模式。

最终验证结果（对应本轮工作区的测试快照）：

- `go test -race ./internal/app/collaboration/... ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/architecture -count=1 -timeout=4m`：通过；协作核心 81.146s、Scion 适配 2.181s、native Scion 3.558s、架构 4.934s。该整组也包含并行 P3.3 的当时用例，不能据此将 P3.3 标为本项已验收。
- `go test -race -tags=integration ./internal/room -run '^(TestCode|TestCollaborationPlanRepositoryReadinessAndLaunchPreflight|TestCollaborationLaunchIntent|TestCollaborationLaunchStatus|TestCollaborationExecutionReviewAndWorkerAuthority|TestCollaborationConversation|TestPrepared|TestRuntimeRecovery|TestDirectConversation|TestRoomWithoutDirectFields|TestDefaultAssistantInitialEnableAndPauseSurviveRestart|TestCollaborationStdinHelpExamplesThroughAuthenticatedCLI)' -count=1 -timeout=8m`：通过，64.390s。
- 发布核心定向 race：通过，11.926s；Scion 发布／参数门禁定向 race：通过；HTTP／CLI 发布定向 race 复验通过，6.092s。
- 本项 Go 文件 `gofmt -l` 与 `git diff --check`：通过。

保留首轮失败：Room 回归在认证 CLI 用例收到 forbidden，定位为 Agent 入口白名单缺少 `/v1/collaboration/publish`；补齐后定向与上述整组复验通过。首轮核心整组在并行 P3.3 的 `TestCodeReviewLostResponseAndSaveFailureInspectOnly/save` 等锁而于 4 分钟超时；后续工作区该用例锁修正后，上述整组通过。该超时不能记为本项发布用例通过，也未被删除或隐去。

本项完成口径是 P3.2 隔离组件、受管入口和对应绕过限制，后续真实 Scion 连通仍需以当前目标的独立证据确认；没有将组件结果当成真实 Hub、模型或完整旅程。

本项未运行真实 Hub／DSH、浏览器、发行归档或 Linux SRT 验收，未操作现场 Epic／任务／仓库策略。Mac 和 Linux 日常服务均未升级或采用；本项未提交、push 或部署。Review／交付绑定、独立验收、受管合入和完成闭环按各自后续阶段另行验收。
