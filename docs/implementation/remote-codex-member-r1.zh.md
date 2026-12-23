# R1 · 远程 Codex 私信的正式执行与恢复

**2026-12-23，基线为本地 main `30baf793`。** [R1](../REMOTE-CODEX-MEMBER-PLAN.zh.md#r1--固化共用执行工具调用与恢复仍不开放普通用户入口) 已接通正式执行链路。受控夹具在隔离的个人部署创建新的 assistant 私信。用户创建、配对界面、默认助手、已有 Room 和旧设备授权保持原状。未发布或替换日常服务。初验时工作树另有协作、任务和 Web 改动，整仓测试反映组合状态。收尾时从基线单独提取 R1 复验。

## 执行边界

- [WorkerLink](../../internal/collaboration/workerlink/work.go) 保留原协作协议。新授权显式声明 `Scope.Members`，可独立启用或与仓库授权并存。Hello 分别校验后端和 `room-text/v1`。成员归属由用户、Space、Room 与实例、Agent 和 Membership 生成。代际标识独立。协作继续按 Assignment 使用原目录和回执。
- [Room](../../internal/room/remote_member.go) 冻结设备与主机。在会话和轮次预算之前预留名额，按成员归属对临时预留和 Proxy 的未结操作去重，并合计协作日志。设备不可用时保留未读并退避。已派发的操作必须核对原设备、归属、代际与请求摘要。撤权后原凭据不能读取、写入或提交退出回执。只保留[本地核对入口](../../internal/collaboration/workerlink/server/member_exit.go)，需要通过独立可信渠道取得原回执。未提供远程管理命令。
- [设备](../../cmd/teamx-worker/execute.go) 按成员隔离状态，按代际隔离受管目录、线程及工作区。成员没有协作源码、上传和交付权限。设备和模型均不接收 Server 执行令牌。每页按需启动，复用页内进程。工作阶段只注册三个动态工具。历史限当前 Room，正式发布复用 Room 的身份、目标、幂等和消息提交。发言前重新检查用户更新。成员活动和 finish 只传有界工具摘要与终止信息。
- [恢复](../../internal/room/collaboration_remote_backend.go) 分别核对输入、消息和设备退出。缺少正文证明时保留原页并阻止工作。已确认末页且设备明确返回工作尚未开始时，原线程重新核对同一调用和正文。已放行的工作不能再沿同一调用执行。发送前保存原请求，结果未知时按原消息 ID、成员、正文和回复目标核对。无匹配证据时阻断，退出成功不能代替发布回执。

## 验证与修正

1. 用 `30baf793` 原版 WorkerLink 连接器连接本次 TLS Server，在受控执行器下完成协作领取、status 和 finish。新旧协议测试另覆盖缺能力、混用用途、跨 Space、代际冲突、事件重传、失效授权、撤权后独立退出核对和重启。旧连接器测试通过临时 Go overlay 运行，未替换已安装二进制。
2. [混合名额](../../internal/room/collaboration_remote_worker_test.go) 复用真实协作预留日志。在最后一个空位上，成员先预留会阻止协作申请，协作先预留也会阻止成员派发。执行中的成员只计一次。设备暂停时轮次未增加，恢复后继续执行。
3. [受控私信](../../internal/room/remote_member_test.go) 在 21 条未读时暴露了第一页确认后空闲的问题。原唤醒已包含第 21 条，未产生更新序号。现在按原快照继续读取，前页禁止发言。另验证确认前误调、异参重试、跨流读取、工作中追加用户消息后拒绝旧回复、原消息与退出回执分别核对。
4. 起初工作尚未开始的中断被归为普通失败，重新启用后仍然阻塞。现在由设备保存原生状态后报告 `member_work_pending`，Server 独立核对已确认的末页和原操作。真实设备试验在 Server 已接受第一次 proof 后用 HTTP 409 替换返回，主动启用续办。共两次领取、一次读页、两次 proof、一次原生工作回合、一次发布、两次 finish。提交至发布 21.964 秒，结清 24.145 秒。

## 真实 Codex 对照

macOS arm64，Codex 0.179.0，gpt-6.1-sol。使用同一安装和本机登录，依次进行三组原生回显与同机双进程对照。每组新建线程，组内沿用原线程。前三题为短答、代号追问和指定命令，第四题额外要求查询历史。Room 使用实际成员调度、独立构建的 teamx-worker、回环 WorkerLink 和真实 Room 落库。[逐轮记录](remote-codex-member-r1.csv) 包含耗时、输入、缓存、输出和工具调用。

| 任务 | 原生到回显，秒 | Room 到发布，秒 | Room 到结清，秒 |
| --- | --- | --- | --- |
| 首问 | 11.836 / 12.138 / 11.635 | 17.498 / 13.819 / 16.851 | 19.325 / 16.144 / 19.747 |
| 追问 | 1.722 / 1.821 / 1.614 | 9.219 / 9.477 / 13.155 | 11.359 / 11.000 / 15.372 |
| 命令 | 4.306 / 2.322 / 3.915 | 17.450 / 11.927 / 12.294 | 19.855 / 14.610 / 13.823 |
| 历史 | 未测 | 18.099 / 18.126 / 10.015 | 20.464 / 19.778 / 11.633 |

前三题每轮公开答案正确，Room 每轮一次正式读页、一次确认、一次发送、一次原生工作回合。原生回显保留跨轮进程，Room 每页重新启动并核验账号和线程。Room 追问输入约 2.17–2.19 万 token，原生约 1.77 万。部分轮次与测试套件并行。三组间补充了回执检查和私有结果过滤。计时点、进程和指引均有差异，不用总时差推算网络开销或稳定性能增益。原生使用量取后端报告，Room 使用量按原生记录的累计值作差。更新数仅代表可观测的用量事件。未单独计量模型网络、每次鉴权和全部本地子进程。

**第三组历史任务未通过。** 答案正确，模型直接使用已有上下文，跳过了用户指定的两个历史工具。原指引将历史限制为缺少上下文时使用。改为用户要求或上下文缺失时使用。独立复测四题通过，历史题各查询一次、发送一次，16.872 秒发布，18.860 秒结清。

进一步将成员命令的退出核对覆盖到三个动态工具的装配。收不到命令退出证据时保留未决。再次运行四题，命令题收到一次已完成的命令活动，历史题各查询一次。历史题两次复测均通过，仍不能据此保证模型长期稳定遵循指定步骤。CSV 中较早的 Room 样本没有独立统计命令完成数，相关列留空。

## 初验回归结果

- Codex、WorkerLink、独立 Worker、架构测试和 Room 的 `Codex|Remote|Worker` 定向回归通过。WorkerLink 和设备包的竞态检查、Room 的远程执行定向竞态检查通过。暂停接单后，已结清的成员可在不派发任务的情况下轮换代际。
- Web 模块测试 1,300 项通过。未修改前端，也未将模块测试计作浏览器验收。
- **全仓集成未全绿。** `make test-integration` 的其他包通过，Room 包在 8 分钟上限超时。当时正在运行的协作恢复用例已在分批复测通过。按 `go test -tags=integration ./internal/room -list '^Test'` 的清单分批复跑，保留 8 分钟上限。两批再次超时，未取得终态的用例拆为每批最多 64 项继续执行。按顶层名称去重共 2,532 项，初次取得终态时 2,487 项通过、38 项按原条件跳过、7 项失败。
- 原限时下串行复跑失败项，两个 Scion 通知取消、会话恢复退避、两项续办恢复及 Workspace 准备测试通过。**复测后共 2,493 项通过、38 项跳过、1 项失败。** 分批期间完成了命令退出检查、finish 摘要和轮换测试的收尾，相关功能另在最终工作树做定向验证。
- [TestCollaborationMembersMissingSourceAndAdmission](../../internal/room/collaboration_test.go#L201) 预期任务源不可用时返回 409，实际先返回 403 身份错误。用临时 Go overlay 仅移除 R1 改动并保留原工作树中的协作等改动，得到相同失败。本次未改变协作创建的准入顺序或相关断言。

## 独立候选复验

从 `30baf793` 建立独立工作树，只带入 R1 文件和 [runtime_assembly.go](../../internal/room/runtime_assembly.go) 的远程成员装配。普通创建入口继续拒绝指定设备。收尾修正未改变运行时 Agent 的工具、参数或指引。

- **撤权回执。** 正式 Worker 会将有界工具摘要随退出结果落盘。修正前，本地导入只接受无摘要的结果，导致有摘要的合法回执一直未决。扩展 [TestRemoteMemberUpgradeAndRecovery](../../internal/collaboration/workerlink/server/work_test.go) 复现后，改用与在线 finish 相同的摘要校验，并保留原结果参与去重。撤权、原设备、成员、操作、请求和退出状态仍须匹配。夹带私有正文、归属错误或重复导入时摘要改变均被拒绝。旧单槽协议仍只接受最小回执。
- **输入确认响应丢失。** 同机真实 Codex 接入独立 Worker，原确认已落库后丢弃第一次响应。续办共领取两次、读页一次、确认两次、工作一次、发送一次、退出两次。17.515 秒发布，19.424 秒结清。
- **同机四轮与撤权补验。** Codex 0.179.0，gpt-6.1-sol。首问、追问、命令、历史均通过。历史轮调用 `history_list` 和 `history_read` 各一次，发送一次。用临时 Go overlay 在最后一次 finish 处理前复制授权快照。等 Worker 退出后，单独打开这份仍待结清的快照并撤权。从设备目录读取原始完成回执（含三条工具活动），导入后重开，重复导入再重开，均确认原请求已结清、成员无剩余占用。这里验证了真实回执与重开恢复，未在四轮对话中撤销在线授权。首次直接以相对路径启动测试二进制时，夹具因要求绝对路径而在建房前退出，改用 `go test` 运行通过。
- **定向回归。** Codex、WorkerLink、独立 Worker、输入流和架构测试通过。WorkerLink 与独立 Worker 的全包竞态、Room 远程路径定向竞态及相关 Go 包的 `go vet` 通过。Room 定向集成按顶层用例计 215 项通过，两项可选耗时测量跳过。Web 模块 1,300 项通过。未重跑全仓集成。
- **原有失败。** 在干净的 `30baf793` 和独立 R1 候选各运行一次 `TestCollaborationMembersMissingSourceAndAdmission`，均在同一断言预期 409、实际 403。保留原断言，协作创建的校验顺序单独处理。

## 复验入口

```sh
go test -tags=integration ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./internal/architecture ./internal/inputstream -count=1 -timeout=8m
go test -tags=integration ./internal/room -run 'Remote|Codex|Worker|^Test(DirectConversation|DSH.*(Session|Member)|History|WorkContinuation|PlatformMember|ManagedModel)' -count=1 -timeout=8m
go test -tags=e2e ./internal/collaboration/workerlink/server -run '^Test(RemoteMemberUpgradeAndRecovery|MemberReplyAuthorization|MemberLastSlot)$'
go test -race ./internal/collaboration/workerlink/... ./cmd/teamx-worker
go test -race ./internal/room -run 'Remote|ParallelCancellation|PendingAfterReplacement|RecoverOnlyJoinedTurn'
go vet ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./internal/inputstream ./internal/room
node --test internal/web/tests/web*_test.mjs
make test-integration
```

仅在隔离环境显式执行真实模型对照和确认响应故障试验。首次运行需已登录 Codex。

```sh
TEAMX_R0C_CODE=ABCD234 TEAMX_R0C_NATIVE=echo TEAMX_REMOTE_MEMBER_REAL=1 \
  go test -tags=e2e ./internal/room -run '^(TestRemoteCodexNative|TestRemoteMemberManagedReal)$' -count=1 -v
TEAMX_REMOTE_MEMBER_REAL=proof \
  go test -tags=e2e ./internal/room -run '^TestRemoteMemberManagedReal$' -count=1 -v
```

本轮未做跨机、浏览器用户流程、多用户部署或真实平台交付验收。未重新执行 R0 的本机直连和跨机长会话矩阵。服务商侧账号撤销和 macOS 自然重启保留为 [R0 的补验项](../REMOTE-CODEX-MEMBER-PLAN.zh.md#r0c10--长会话跨机与最终验收)。
