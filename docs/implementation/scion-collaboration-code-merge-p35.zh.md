# P3.5：受管合入

日期：2026-12-10。对应[协作代码评审与合并方案 P3.5](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#114-p3代码评审产品三线并行)。基线 HEAD `948a8bef416e6c53049c74918d7c1982c447483b` 加既有 P1／P2／P3.1—P3.4 和其他工作区修改。

本项完成通用隔离组件、必要拒绝／恢复和最小 CLI／HTTP／指导。Scion 目标保护门槛仍未通过；没有新的官方候选，本轮未重探原生合同、实现 native land fallback 或开放完整 launch。P3.5 通用组件完成与 Scion 原生接通分别记录。

## 原 owner 与前置门禁

`Runner.Merge` 消费保存的 `delivery_id`、最新作者版本 `accepted` 结论、稳定操作 ID 和 Execution.Revision。调用者须为原 Lead 的准确 Membership 或认证操作者，拒绝作者；技术结论不授予目标写权限。仓库、原 Review、head／token、固定 Epic／最终目标与 merge_commit 策略均由冻结策略及保存事实决定，不接收调用者覆盖。

写前核对 Assignment、三类绑定及账号／程序依据、发布分支实际 head、Review 当前快照及原生 checks／批准、独立结论及验收 epoch、范围／依赖、原执行权的 MergeReview 许可、本地作者已物理结清和当前控制。缺原子目标保护、目标合入授权、当前结论或执行权时写前拒绝。新结论、返工、普通代码写入均受已保存 merge 的 pending／unknown／applied 门禁约束。

目标身份与同目标 tip 前移分开：适配必须在写入时原子约束准确 Review/head/token、目标分支身份及原生门禁，宿主预检不能代替该合同。目标前移只允许继续使用不依赖旧目标输入的作者结论；`target_input` 检查仍要求准确输入一致。首批不声称合入前已验证实际结果。

## 目标协调、持久回执与恢复

`CodeServices.Merges` 注入应用共享的轻量 `MergeCoordinator`，按 RepositoryRef＋目标分支协调，独立于任务／评审来源和单个 Runner。正常应用装配须共用同一个 owner，不能按 Assignment 新建；缺少协调器拒绝 merge。另一意图占用同目标时返回 `code_merge_target_busy`，不保存新合入意图、不写远端；待原操作查清后按当前事实重试。不同仓库／目标不互相阻塞。

通过预检后，原 Execution 先保存有界 CodeMerge pending 意图，再锁外调用所选 Reviews.Merge。复用原可取消 I/O 槽，不占 Authority 维护 PendingID，不持 Runner／Room 全局锁或控制锁跨远端 I/O。共享目标在 queued／unknown 期间保留，只有保存确定拒绝或已核验合入结果后释放。重建 Runner 时先恢复未决目标保留；未来生产装配须在恢复完所有原意图后才开放新合入准入，当前完整策略仍关闭。

回执区分准确作者 head、实际目标输入和真实结果。核对原 request／Snapshot／仓库与新鲜观察，再由所选 Repository.Contains 验证结果包含作者和实际目标输入；不以对象存在、当前目标 tip 或 merge=true 代替这些证据。公开 `status.code_merges` 保留原意图 ID、交付／结论 ID、状态和回执，不暴露私有目录、执行权句柄或账号／程序指纹。

queued／gate pending 不算 merged。丢响应、保存失败、无准确查询结果或坏回执保持未决；同 ID／body／revision 重试只返回原回执／状态，不再调用 Merge，不换 ID 探测。操作者 reconcile／Recover 仅调用原 InspectMerge 和代码事实核对；即使合入已结束原执行权、Review 已变 merged，先恢复原 merge 事实，不受旧 open-Review／editing 前置条件阻塞。无法证明时继续占用目标和原责任。

暂停／停止可取消并等待原 I/O；已提交的远端写只读结清，不伪称撤销。迟到事实不启动模型、不抬起暂停、不继续其他业务。stop 在未决 merge 查清前不释放原责任，已合入后也不借 stop 自动完成／重新认领。原作者 Baseline、历史交付和评审结论保留。

## 入口与完成边界

最小入口为 `teamx collaboration merge --assignment ID --id STABLE_ID --revision EXECUTION_REVISION --input FILE|-`，结构为 `{"merge":{"delivery_id":"...","acceptance_id":"..."}}`；HTTP 沿原认证路由 `/v1/collaboration/merge`。Lead／操作者可请求，worker 被拒；普通旧流程返回 unsupported。help 和 Scion tools guidance 同步，未扩展 UI 或原生工具权限。

最小进度区分 `merge_pending`、未知待 reconcile 和 `merged_awaiting_verification`。合入事实不设置 completed／AcceptedBy、不结束原名额、不解锁依赖；再次 merge 和作者返工不能改写已合入结果。结果验收、正式任务收尾、最终目标后续授权回执及本地完成闭环留给 P3.6，完整产品装配／UI 仍按 P3.7—P3.8 汇合。

## 验证与限制

夹具使用独立测试任务／评审来源、非整数 token、本地真实 Git bare 远端、作者 clone 和独立合入 clone；不注册生产来源，不需要 Scion 凭据或 submission。覆盖真实 merge commit 双亲／来源分支保留、预检后同目标前移与实际输入、预检后 retarget／token／checks 原子拒绝、授权／独立结论／版本／身份／工具／执行权门禁、pending／unknown、丢响应／保存失败、真实 Runner 重建、暂停／维护竞争、共享目标保留及无提前完成。

首轮夹具将最终集成任务当作已有 Epic 授权任务，按正确的后端门禁被拒；补齐最终目标夹具授权后重验。重启夹具一度调用 Close（可能触发原 Stop／责任收尾），改为模拟进程退出并保留持久意图。未知结果清理同样保留责任，不放宽生产拒绝规则。

第一轮核心整组 race 在既有交接前返工旅程遇到 `execution_operation_in_progress`。定位为健康状态下的 `pauseBlockedCode` 每秒也尝试占用 controlMu，和正常交付的 TryLock 偶发竞争；改为先核对确需暂停，再获取控制锁并重新核对。暂停／执行权门禁未放宽。相同旅程五次 race 和随后核心整组 race 通过。另一次 Room 定向构建遇到并行临时诊断测试文件在 Go 扫描后被移除，沿原命令重跑，未关闭 vet。保留这些失败轮次，不计作原生验收。

已通过的检查：

- `go test -race ./internal/app/collaboration/... -count=1 -timeout=8m`：核心、代码合同和任务合同整组通过，核心 162.893s。
- `go test -race ./internal/room -run 'Test(Code|Collaboration(Execution|Acceptance|Publication|Code|Finish|Control|Recovery|Lifecycle|RequestChanges|Technical))' -count=1 -timeout=8m`：原认证入口及协作定向回归通过，186.089s。
- `go test -race ./internal/app/collaboration -run '^TestCodeAcceptanceAndOriginalResponsibilityRework$' -count=5 -timeout=120s`：交接前后原责任返工五轮通过，24.423s。
- `go test ./internal/app/collaboration/codeapi ./internal/app/builtinplatforms/scion ./internal/app/platforms ./internal/architecture -count=1 -timeout=5m`：平台／Scion／合同及架构检查通过；Scion Merge／InspectMerge 缺能力拒绝保留。
- 最终 `go test -race ./internal/app/collaboration -run '^TestCodeMerge' -count=1 -timeout=180s` 通过，43.404s；包含 queued 后来源合入／拒绝、来源提前 completed 仍保留名额和依赖等待。收口时曾误把 RuntimeComplete（运行态观察覆盖）当作业务完成断言，修正测试语义后重验，未改产品判定。
- 最终 `go test -race ./internal/room -run '^TestCodeMergeHTTPCLIAndLegacyIsolation$' -count=1 -timeout=90s` 通过，6.554s；Scion 原生 Review 定向回归亦通过。
- 所改 Go 文件已 gofmt，`git diff --check` 通过。

没有新增真实 Scion Hub／DSH／浏览器／发行归档／Linux SRT 证据；两项 Scion 原生门槛、P3.6 和完整 launch 均未通过本项自动放行。未提交、push、部署或升级 Mac／Linux 日常服务。
