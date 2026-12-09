# Scion 协作 C3b：协调与人工答复

状态：本单元实现与本地验收已完成；此前归档恢复回归阻碍已关闭。

日期：2026-12-09。对应[协作方案](../SCION-MULTI-AGENT-COLLABORATION-PLAN.zh.md) C3b。接通定向同伴通信、原问题受控公开、真实人工答复回投、无进展提醒和暂停结清后的补充约束修订。验证使用真实本地 Store／Room／MemberAgent／输入 owner 与确定性 Hub、Backend；不计为真实模型、Hub 人工问答、浏览器或服务部署验收。

## 通信与原问题

`teamx collaboration message --assignment ID --id STABLE_ID --input FILE|-` 接收 `text`、`target_assignment_id`、`target_membership_id` 和可选 `shared`。每次固定准确 Assignment 与 Membership；目标为 lead 时 target_assignment_id 为空。Worker 只能关联自己的执行，Lead 和操作者可以协调已知 Assignment；非执行成员、跨 Room 或替代 Membership 不会获得入口权限。`shared` 将 Lead 纳入同一固定接收集合，用于共享接口／依赖变化。重试先核对 Room 原回执和不可变正文／目标，不解析为后来承接同一任务的新成员。

局部补充和同伴消息直接进入原 Room 定向日志／Inbox。Lead 无权自动读取全部同伴聊天；需要其判断的上下文由发送方明确交付。Lead 通过原正常回合公开总结并引用问题和交付，没有自动摘要队列。原 Worker 公共 send、FollowupNotice 和工具权限规则继续生效。

`collaboration question` 接收 `text` 和实际 `turn_number`。它在原 worker 的 followups Store 中创建一个以不可变 Assignment 为依据的本地 matter，沿用原 followupUnit、questionReference、未解决问题去重、question／answer 结构和原子保存。它不创建可独立办结的第二套问题状态。本地 matter 不包含平台 proposed action、instructions 或 actions；平台原生事项仍走既有目标、授权和行动 owner。

问题保存后只向 Lead 定向交付原 question_ref、object_ref、unit_ref 和原文。保存／投递间断由既有维护循环核对同一记录和 Room 回执修复。`question_read` 可读取准确原问题；`publish_question` 只供 Lead／操作者使用，正文和作者只能来自已保存问题，不接受自由公开文本。Room 的可信内部入口允许这个受控问题保留原 worker 作者，普通 Worker 公共发送仍拒绝。公开沿原 FollowupNotice 回执去重，链接失败按原回执恢复。

## 人类答复和权限

人通过普通公共回复的明确 `reply_to` 提供答复；也可用 `collaboration reply` 提供原问题引用及 `source_seq`。详情入口可提供 `text` 和稳定操作 ID，先公开所选原问题，再保存普通人类回复。没有明确原问题关联的孤立“可以”、Agent 转述或技术同意不会被保存为人类授权。

原 question owner 保存完整真实人类作者、Room Seq、reply_to 和正文，复用 addFollowupAnswer 与原事项修订。随后以 question_ref／原答复 Seq 为稳定 ID 产生一条 human_update，固定给原 worker 和 Lead。即使 Lead／worker 已暂停，保存和投递也不要求新的模型回合。普通回复提交后立即尝试同步，原协作维护循环修复保存／通知间断；不增加轮询循环或消费游标。迟到答复保留原记录，退役目标不转投新成员。原正式输入证明和 ReadThrough 不变，收到通知不表示正式已读、授权或完成。

原平台 actions 的操作者、对象、操作、范围、版本、撤销与有效性检查未改变；DSH 权限回调仍由原策略处理，没有新增审批弹窗或 Lead 代授权。未新增通用审批引擎。

## 进展和约束

Execution 分开保存 LastProgressAt、ProgressEpoch 与租约／观察时间。重复 checkpoint 不重置进展时钟；真实 checkpoint 变化开启新提醒区间。默认十分钟无业务进展只产生同一区间的一条 attention_required，等待原因即时通知。未知通知结果保留待通知标记，由原刷新循环按同一 ID 重试；暂停不计为新的无进展提醒。提醒不重启模型、不重新认领、不判断 backend 无响应。

`collaboration constraints --id STABLE_ID --revision N --input FILE|-` 接收 `{"source_seq":N}`，初始约束 revision 为 0。必须全局暂停已结清，所有已装配执行的 Paused／LocalSettled 已确认，且没有未完成控制；source_seq 必须是当前操作者已保存的真实公共消息。每次保存一份完整的补充约束上下文及原始依据，不合并猜测修改含义；任务、分支和外部操作范围仍被冻结的 Definition 约束。

约束先持久保存准确接收集合和 pending，再定向投递；未完成投递时阻止新启动和继续，可重试原请求修复。同一 revision 对当前成员一次交付，后续新 Assignment 的冻结交接包含当前 revision 和正文。DSH 每个回合（包括原 WorkContinuation 续办）也读取当前补充约束上下文，不改变旧输入的接收集合／读取证明。正式消费仍归原输入 owner；约束记录和事件都不是平台授权。

## 验证与边界

新增确定性集成覆盖真实委托凭据／CLI／HTTP 消息入口、两个实际受管 worker 的私有／共享同伴交接、原作者、普通 Worker 公开发送拒绝、真实 human reply_to、Lead／worker 暂停答复、保存／公开链接间断修复、通知去重、准确目标重试、原正式读取证明保持、运行中拒绝修订、暂停结清后修订、稳定操作重试、回合上下文 revision，以及原成员退役后新身份的交接实际带入同一 revision。补验服务重启时从原公共答复自动修复原事项及定向通知，不重跑 worker；旧 Assignment 退役后的迟到答复仍保留在原事项，新成员不能读入或继承。进展测试覆盖通知失败重试、区间去重、重复 checkpoint、真实进展后的新区间及暂停。测试与代码按业务能力命名。

复验入口：

```sh
go test -race ./internal/app/collaboration ./internal/room \
  -run '^(TestDispatchFailedClose|TestExecution|TestCollaboration(Execution|Recovery|Coordination|Constraints|Directed)|TestReferenceConversation|TestReferenceAction(AnswerAuthority|InstructionAuthority|RuleAuthorityLifecycle))' \
  -count=1 -timeout=4m
go test ./internal/app/collaboration/... ./internal/architecture \
  ./internal/app/builtinplatforms/scion ./internal/app/platforms \
  ./internal/platform/scion ./internal/workspace/scion -count=1
node scripts/check-packaging.mjs
```

此前停止验收时，TestCollaborationRecoveryRetiresExecutedMemberAndUsesNewIdentity 和 TestCollaborationRecoveryControlStopArchivesAndExplicitTaskContinue 仍分别遇到 HTTP 500／403。继续验收时，当前共享工作区已补齐退役输入 owner 的处理，这两项单独 race 复验通过（13.274 秒）；后续完整相关执行／恢复回归再次通过，原阻碍已关闭。更早的 manager／Runner 锁顺序超时也保留为历史失败，使用不可变 AssignmentID 查找后的相关回归已通过，不再作为未解决问题。

补验整个应用包时另外发现 TestDispatchFailedCloseRetainsRenewal 失败：第一次宿主关闭在结清前失败后，Paused 被下一次 Close 当作操作者要求保留租约，可能在未释放责任时返回关闭成功。Execution 现持久保存 StopRequested，区分宿主停止意愿与操作者暂停；关闭重试继续原责任的结清／释放，停止意愿也阻止普通 continue 再启模型。TestExecutionFailedHostCloseCannotResumeAsOperatorPause 覆盖该门禁，原 failed-close／续租测试通过。

最终证据：上面的执行／恢复／协调／约束／正式输入／授权 race 命令通过，应用包 4.266 秒、Room 包 114.267 秒；新增同伴私有性与新成员约束继承 race 补验 17.329 秒通过，问题重启／迟到答复 race 补验 27.326 秒通过。应用／平台／Workspace／架构包、packaging inventory 以及 git diff --check 均通过。本次 C3b 实现和本地退出验收完成。工作区同时有 C3a 调度及 C4 界面改动，保留其独立记录，不据此宣称完整产品或真实组合已验收。

C3a 的并行时间重叠、依赖解锁与全局组合验收独立记载；C4b 的待答复／问题详情浏览器、C5 的真实模型／Hub 人工答复及最终发行归档尚未计入本记录。本阶段没有升级日常服务或操作远端正式任务。
