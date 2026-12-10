# P3.3：Review 与准确发布／交付绑定

日期：2026-12-10。对应[协作代码评审与合并方案 P3.3](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#114-p3代码评审产品三线并行)。基线 HEAD `948a8bef416e6c53049c74918d7c1982c447483b` 加既有 P1／P2／P3.1 与其他在途修改；P3.2 由另一个会话同时实施，本项沿它的受管发布回执接入，不将其成果计为 P3.3。

P3.3 已实现原 Runner 的 Review 创建／原对象更新、准确 Snapshot、交付门禁、原意图恢复、CLI／HTTP 和对应工具限制。验收口径为非 Scion 真实 Git 发布组件、受控 Scion 适配与原认证装配回归。没有证明当前 Hub 上 P3.2 → P3.3 的真实接通；完整新代码策略准入仍关闭，P3.4 的独立核验／正式返工及后续合入／完成没有提前开放。

## 原对象与准确版本

原 worker 使用 `teamx collaboration review --assignment ID --id STABLE_ID --revision EXECUTION_REVISION --input -`，输入为 `{"review":{"publication_id":"SAVED_PUBLICATION_ID","title":"Actual change","body":"Actual checks"}}`。后端从原成功准备和发布回执取得仓库、唯一任务分支和实际 head；普通任务 target 固定为 Epic 分支，最终集成任务 target 固定为冻结的最终目标。调用者不能传入替代目标、Review ID、原生账号／fencing 或任意命令参数。

首次请求创建一个 Review；后续代码版本更新同一 Assignment／Membership 的原 Review，并绑定上次准确快照。原始请求、输入 revision、三类绑定、非秘密账号／程序依据和 Snapshot 留在有界 CodeReviews 历史中；公开 `code_reviews` 只投影请求 ID、publication_id、步骤状态和准确 Snapshot。Review token 按不透明值处理，非 Scion 用例使用非整数 token，任务范围、Git 仓库和评审空间保持独立。

Review 写入前重新读取来源范围、依赖、原执行权、实际源分支以及已有 Review；不变更初始 Baseline，不重新认领任务。耗时 I/O 复用原 Runner 的可取消槽，不持 Runner.mu／controlMu、不占用维护 PendingID，原续租／观察继续运行。完成时核对身份、控制修订、执行权和结果快照，保留同时发生的维护更新。新候选使旧验收 epoch 失效；正式版本化验收和返工准入仍属于 P3.4。

## 交付门禁与恢复

新策略的 delivery 必须同时引用 `publication_id`、完整保存的 `review_snapshot` 和匹配的 `review_id`；commit 必须等于实际发布 head 和 Snapshot.head，branch 必须是原成功准备的唯一任务分支，base 仍等于原 Baseline。保存前锁外回读远端真实分支、Review、任务范围／依赖和原执行权，回到原 owner 后再次核对当前绑定与控制。只有 ReviewID、伪造或过期快照、外部改 head／target、Review 关闭、错仓库／成员／程序依据均不能交付。Snapshot 和发布引用进入原 delivery digest 与历史，旧流程不接收这些新代码证据字段。

先保存意图，再调用一次 Create 或 Update。丢响应、回执保存失败、重启及相同未知请求重试均不再写；操作者 reconcile 只读 InspectWrite 原请求。未知 op-status 不证明从未创建，也不允许换 ID 再建 Review。明确 `not_applied` 的失败尝试保留历史，但不遮蔽此前仍有效的成功发布／Review 回执，后续仍需按当前真实分支和快照验证。已知尚未调用原生写的前置拒绝保存 `not_applied`，返回可纠正诊断；不把这种拒绝强迫为操作者 reconcile。未知写返回 `code_review_unknown`、原操作 ID 和 `outcome=unknown`，经 HTTP／CLI 保留。

恢复保留成功历史，只读复查最新原请求；发布回读观察时间更新时按原 request／准确 head 匹配，而非把观察时间作为对象身份。暂停／停止取消并物理等待 I/O，迟到成功不能重新开放编码；停止时未知 Review 未查清就保留原任务责任，查清后才沿原释放步骤推进。已交付任务暂停／重启后继续保持 `delivery_ready`，不因 continue 再启动作者模型，不自动完成或解锁依赖。

## Scion 与装配边界

正常 Catalog 的 CodeReviewSource 增加 Account Call 内的 Drafts 局部贡献，消费已选三类绑定、原私有 ClaimRef 和原 PrivateClaims；不保留已结清的 SelectionAccess，不向模型或公开状态暴露原生句柄。同源 Issue fence 只在任务和评审确为同账号／实例／仓库时桥接；不满足这种原生映射的组合明确 unsupported，不猜任务 scope 对应的代码仓库，不切账号。

Scion 创建使用固定 repo、实际 published head、冻结 target、request-id 及原 Issue fence；更新使用原 Review 的 expected-revision／expected-head。写后和恢复通过 `review op-status ORIGINAL_ID` 核对原 repo／request／operation／head／Review number，再读取 Review 和目标分支，生成准确 Snapshot。Scion revision 的整数解析仅在适配层，恢复拒绝后来的额外 revision，不能将相同 head 上的其他改版当作原请求结果。更新只推进代码版本，不另行 edit 原 Review 的 title／description。

原生 Merge／InspectMerge 明确 unsupported，完整 Review Bind、目标保护和安全完成能力均未宣告可用；局部 Drafts 不会使完整策略准入通过。当前阶段仍通过隔离宿主注入 CodeServices 验证通用 Runner，正常 Room 的完整生产装配保持原写前拒绝，未增加部分产品模式。

CLI、HTTP 路由和 Agent 执行凭据路径白名单同步接入；原作者之外的 Lead／操作者／其他成员不能冒充作者建 Review。普通工具沿 P3.2 的平台原生 CodeArguments 钩子拒绝 Review create／push／edit／approve／close／land、目标覆盖及未知写变体，保留 show／list／op-status；普通 Room／旧协作不全局收紧。最小 help、通用 worker 指导和 Scion tools 指导已同步，UI 未改。

## 验证结果与边界

通用用例实际 commit／push 到本地 Git bare 远端，再经过原 Publish → Review → Deliver 链路，覆盖准确实际 head、原 Review 更新、旧快照和 digest、独立来源、不透明 token、原 Baseline、身份与公开信息边界。故障覆盖丢响应、回执保存失败后替换 Runner／Recover、未知查询不重复创建、已知前置拒绝纠正、维护／暂停竞争、停止保留未知责任和交付后恢复不重启模型。

Scion 组件使用受控原生响应，覆盖准确 create／push 参数及私有 fence、op-status 只读恢复、未知和不匹配请求／操作／仓库／head／Review、target 漂移、额外 revision、列表截断及缺执行权拒绝。认证 Room／HTTP／CLI 用例验证完整结构化输入、稳定 ID／revision、目标覆盖拒绝、非作者拒绝和旧流程拒绝；旧控制／交付／普通 Room 与完整策略拒绝继续回归。

最终验证结果：

- `go test -race ./internal/app/collaboration/... ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/architecture -count=1 -timeout=5m`：通过。首轮完整通过后补入停止／恢复保护，再次整组通过；最终协作核心 65.829s、Scion 适配 2.691s、native Scion 4.710s、架构 5.878s。
- `go test -race -tags=integration ./internal/room -run '^(TestCode|TestCollaborationExecutionReviewAndWorkerAuthority|TestCollaborationStdinHelpExamplesThroughAuthenticatedCLI|TestCollaborationConversation)' -count=1 -timeout=7m`：通过，35.827s；包括新的 Review 认证 CLI／HTTP 与原普通协作权限回归。
- 最后补入“已知拒绝不遮蔽有效发布回执”后，`go test -race ./internal/app/collaboration -run '^(TestCodeReview|TestCodePublication)' -count=1 -timeout=3m` 再次通过，29.056s；Scion 适配／参数门禁定向检查通过。本项 Go 文件 `gofmt -l` 和 `git diff --check` 通过。

首轮新增测试中，模拟外部分支回退的夹具曾被 Git 的 non-fast-forward 保护拒绝；已将显式回退限制在临时 bare 远端，并检查真实远端指针。重启用例随后发现回读刷新 publication.ObservedAt 会误触发 Review 身份冲突，已按稳定请求和准确版本匹配修正，并通过实际 Runner 替换／Recover 复验。编辑过程中的导入冲突／生成文本语法错误已修正；故障注入夹具也曾漏解锁，导致并行 P3.2 首轮核心整组在该 save 用例等待而于 4 分钟超时，已修正，并由后续两边完整 race 通过复验。不将失败轮次隐去。

本项没有新增真实 Hub／DSH／浏览器／发行归档／Linux SRT 验收证据，没有操作现场 Epic、任务或仓库策略。Mac 和 Linux 日常服务均未升级或采用；未提交、push 或部署。Scion 目标保护和安全收尾仍按 P1.3 的独立门槛保留。
