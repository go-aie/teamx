# P3.4：独立核验与原责任返工

日期：2026-12-10。对应[协作代码评审与合并方案 P3.4](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#114-p3代码评审产品三线并行)。基线 HEAD `948a8bef416e6c53049c74918d7c1982c447483b` 加既有 P1／P2／P3.1—P3.3 与其他工作区修改。

本项沿原 Runner／Acceptance／FinishReceipt／TechnicalReady 实现版本化独立验收、评审交接和交接前后原责任返工。范围是通用隔离组件；没有新增部分生产模式，没有开放完整 launch、Scion 原生合入或任务完成。

## 验收对象与独立身份

沿原 `collaboration acceptance` 输入增加 `subject`：`stage=author`、`snapshot` 为完整的已保存 ReviewSnapshot 对象、`version` 为该 Snapshot.head 对象。实际调用结构由 `acceptance --help` 提供。原 `delivery_id`／`delivery_digest`、检查、原未验项处置和回执保持不变。该对象只表示准确作者版本，`merge_result` 留给 P3.6，不把作者通过结论当作合入结果通过。

后端从认证调用者绑定 Lead 的准确 Membership，拒绝作者和其他／旧 Membership 自验；人类操作者保留准确调用身份。`ready_for_review`／`accepted` 必须含真实核验者具名、准确 commit、通过且 required 的 `independent_execution` 报告；executor 须等于认证核验者。作者报告、手工引用或自填他人名字不能单独满足独立执行条件。保留原 failed／pending／unverified 门禁。这些仍是负责人的报告，不称为后端自动验证的测试执行回执。

交接前保存 `ready_for_review`；交接后才允许保存作者版本的 `accepted`，还须所选评审来源报告其 required checks／批准条件已满足。保存前锁外核对实际发布分支、当前 Review、三类绑定、原执行权、范围／依赖及原 Session／工具恢复准入；回到 owner 再核对控制修订、交付和验收 epoch。等待期间的合法维护不被旧快照覆盖。相同 ID／body／revision 返回原回执，不创建第二份结论。

新 head／token／目标身份、交付修订或正式返工使相关旧结论失效，历史保留。`checks[].target_input=true` 额外绑定准确目标输入；同一授权目标仅 head 前移时，作者版本结论可以保留，依赖旧目标输入的结论不能放行。最新 `code_review_observation` 只投影已观察的准确快照和原生 checks 门禁，状态读取不访问远端或自动推进。

## 评审交接与两段返工

`finish action=submit` 复用原 FinishReceipt，先保存原意图，物理结清作者，再重新核对当前版本／独立结论／执行权与控制；调用所选任务能力 `EnterReview`，保存回执并进入 `awaiting_review`。这只转换业务责任：关闭编码，继续来源要求的维护／观察，占用原未结清名额，不归档或解锁依赖。

交接前 `request_changes` 沿原 TechnicalRequest／TechnicalReady 保存一次稳定定向输入，再恢复原 worker。交接后先保存 `ResumeEditing` 意图，来源确认原责任已恢复编辑，再核对范围／依赖、控制、Session 和工具准入，才发布同一稳定输入并沿原 MemberAgent／Session 启动。两者都失效旧验收 epoch，保留同一 Assignment／Membership／WorkContinuation／Review、初始 Baseline 和依赖版本。`rework` 必须产生新作者 head；`verification` 可以保留 head。后续更新原 Review 并提交 superseding delivery，不创建新责任或改写旧交付。

原 FinishReceipt 的确切 pre-native 失败在物理结清后可由正式返工 supersede；旧 finish ID 返回 `collaboration_finish_superseded`。未结清／未知操作、工具撤销、暂停／停止、Review 已关闭／合入或执行权丢失不会由技术返工解除。

## 持久意图与恢复

少量有界 `CodeTransitions` 附于原 Execution，保存原请求／动作／Review 快照、Assignment、三类绑定和账号／程序依据，使用原 Runner 可取消 I/O 槽；不占维护 PendingID，不持全局／控制锁跨远端 I/O。公开 `code_transitions` 不包含私有责任引用。

新增任务消费者 `Authority.InspectTransition` 只读核对原请求、动作、责任代次和准确 Review，不能凭“现在有 edit／review grant”推断某次丢响应请求成功。pending 的同 ID 重试不再写；操作者 reconcile／Recover 只查询原意图，未知保持阻塞，stop 在查清前不释放原责任。查询／恢复不会重新 acquire，不启动模型，不抬起暂停。明确尚未写的 planned 步骤仅在原显式操作／continue 下推进，stop 可取消它。

暂停／停止可以取消并物理等待交接、恢复编辑和定向输入 I/O。迟到成功可以保存已发生的原生事实，但不能重新开放编码；继续执行仍由原控制路径决定。等待评审的来源 grant 不必伪装成 editing 租约，维护继续依照来源返回的有界观察和维护类型。

测试发现 Execution 的 JSON 内存复制会过滤 `AuthorityObservation.ClaimRef`，导致交接前返工在复制后失去原执行权引用；已在内存复制中保留原私有引用。转换请求的原私有责任另存在 Execution 内部记录，公开类型仍不序列化该引用；实际重启经过原 Observe／InspectTransition 确认原责任，不能从公共状态重建句柄。

## 验证与边界

已通过的检查：

- `go test -race ./internal/app/collaboration/... -count=1 -timeout=180s`：核心、代码合同及任务合同整组通过（核心 107.270s）。
- `go test ./internal/app/platforms/... ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/architecture`：平台装配、Scion 适配／参数和架构检查通过。
- `go test ./internal/room -run 'Test(CodeAcceptance|CodeReview|CollaborationAcceptance|Collaboration.*(Technical|Rework|RequestChanges|Finish|Recovery|Control|Pause))' -count=1 -timeout=180s`：认证入口及原协作定向回归通过，137.206s。
- `go test -race -tags=integration ./internal/room -run '^TestCodeAcceptanceCLIHTTPPreservesSubjectAndOriginalCaller$' -count=1 -timeout=90s`：新 subject 的认证 CLI／HTTP 用例通过，7.053s。
- 最终 `go test -race ./internal/app/collaboration -run '^Test(Code|TaskProgress)' -count=1 -timeout=180s`：全部代码组件及进度回归通过，83.260s；包括最终 handoff／原责任返工、容量历史保真和 planned／unknown 投影。另一次进度定向 race 通过，1.320s。
- `git diff --check` 通过，所改 Go 文件已 gofmt。

首轮新增用例发现私有执行权引用在内存复制／转换请求持久化时被公开 JSON 规则过滤，修复后交接前后返工、实际 Runner 替换／Recover 和丢响应恢复通过。一次整组检查因“保持未知”的测试在断言后没有恢复可查询事实，清理阶段按预期拒绝释放责任而失败；仅补齐夹具清理，后续核心整组 race 通过。容量拒绝测试首次将人为超大记录与后台维护同时运行，先触发了维护写入保护；隔离该夹具干预后，验证了容量拒绝不删除既有验收结论。收尾一轮组件 race 中，普通旅程夹具恰遇后台维护推进 revision，按原门禁返回了 execution_revision_conflict；将普通夹具的观察期限稳定为 20 秒，专门维护竞态用例仍显式推进 DueAt，生产 revision 检查未放宽。保留这些失败轮次，不计作原生／生产验收。

最后复核另补新策略的范围检查：允许与原 Review／head 精确匹配、且已有原交接／交接意图的被动 Task Handoff 事实，实际业务准入仍分别由 Authority 和 Review 确认。旧 ScopeCheck 保持拒绝 handoff，不把旧数字 revision 当成通用 token。补验覆盖来源公开 handoff 后的独立验收、事实刷新、恢复、同一责任返工，以及外来 handoff 拒绝。

组件使用独立任务来源、本地真实 Git bare 远端／作者 clone、独立 Lead clone 和不透明 token 的测试评审来源。正常旅程覆盖准确发布、独立目录检出和读取、验收、交接前后返工、同一 Review 更新、superseding delivery、新验收和再次交接。故障包含 submit／resume 丢响应、回执保存失败、真实 Runner 替换／重启、未知查询、维护／暂停竞争、定向输入迟到、撤权、版本／目标／身份漂移、原生 checks 拒绝、目标输入失效与 pre-native supersession。

CLI／HTTP 验证沿原认证入口传递完整 subject／快照／稳定 ID／revision，拒绝作者验收和伪造 verifier，旧流程拒绝新 subject；未增加 API 路由或业务 CLI。help 与 Scion tools guidance 同步，最小进度投影说明评审已通过仍在等待受管合入，未改 UI。

本项不提供新增真实 Hub／DSH／浏览器／发行归档／Linux SRT 证据。Scion 的任务 Authority 生产贡献和完整策略准入仍关闭，当前没有把通用 InspectTransition 实现成未经验证的原生 fallback。P3.5 仍需目标原子保护，P3.6 仍需安全任务收尾。Mac 和 Linux 日常服务均未升级或采用本次工作区修改；未提交、push 或部署。
