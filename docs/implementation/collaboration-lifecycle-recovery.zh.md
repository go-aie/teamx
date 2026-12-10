# 协作负责人启动、交付交接与续租诊断修复

日期：2026-12-10。

## 问题与行为

协作 runtime 原先跳过全部成员的自动恢复，Assignment 启动只运行 worker，导致保存为启用的负责人仍停在 paused。即使收到交付事件，负责人也没有模型回合。修复后只恢复负责人的安全、已启用意图，worker 仍由原 Assignment 的认领与恢复流程启动。负责人独立暂停、整体暂停、结束及重启恢复门槛继续生效；恢复请求携带成员 pause revision，避免覆盖并发人工暂停。

整体暂停／结束撤回负责人的执行准入并等待当前回合与工具结清，保留其独立启用意图。明确继续整体协作后才恢复该意图；失败时保留原 control receipt 为 pending，供相同操作继续核对。

原消息接口以执行准入判断能否通信。保存 delivery 后进入 delivery_ready，执行准入关闭，向负责人的正常交接也返回 busy。现在以独立的报告准入允许原执行者向负责人报告交付和阻塞；仍检查原 Assignment、当前 Membership、已交付的任务输入及准确目标，已归档／停止身份不能获得新通信权限。向同伴发送消息继续要求执行准入，整体暂停／结束继续阻止新消息；原成功回执可只读重放。该变化不恢复模型或原生写权限。

续租失败保存 `renewal_failure`，记录固定原因分类、观察时间及结果是否不确定，并通知负责人。Scion 适配器保留超时、中断、无效响应、明确权限拒绝及所有权丢失等安全分类，不持久化原生错误正文或私有句柄。任务详情同时显示可读的续租原因。

不确定续租保留原 pending 操作，通过已有显式 reconcile 只读检查原认领；不自动重发续租、重新认领或重跑模型。有有效原租约时可继续原交付；已经释放或失去租约时先独立结清原执行，保留交付记录。未知所有权保持受阻。不能因本地保存了交付或租约到期，就直接宣称完成或重新派发相同工作。维护暂停与人工继续串行化，避免迟到的维护暂停覆盖已经完成的核对／继续。

## 验证

- `TestCollaborationLifecycleDeliveryWakesLeadAndPublishesAcceptance`：真实 Room／MemberAgent／输入消费／执行与技术验收 owner，模拟 Hub 和模型组件；worker 保存交付后正常交接，负责人无需手动 enable 即启动，正式读取、核验并发布公共结果。worker 模型回合和原生认领均仅一次。
- 同组验证交付后的执行与消息目标边界、整体暂停、负责人独立暂停，以及负责人实际运行后的重启。重启保留整体暂停和独立启用意图，明确继续不重放已结清回合。
- `TestExecutionRenewal*`：续租失败分类和安全投影，通知负责人，原操作只读核对、保留交付、不重发写入；释放和未知认领均不重新认领／执行，错配响应不能授予权限。
- Scion 传输及应用适配器验证错误分类跨边界保留，原生私有正文不进入公开错误。

定向验证入口：

```sh
go test -race ./internal/app/collaboration/... ./internal/platform/scion \
  ./internal/app/builtinplatforms/scion -run 'TestExecution|TestTask' -count=1 -timeout=2m
go test -race -tags=integration ./internal/room \
  -run '^TestCollaboration(Lifecycle|Execution|Recovery|Coordination|Constraints|Dispatch)' \
  -count=1 -timeout=6m
go test ./internal/architecture ./internal/platform/tool -count=1 -timeout=90s
```

这是组件及隔离组合证据，不替代真实模型、真实 Hub 写入或现有服务升级验收。未自动修改现有 Room／Assignment、认领或已保存的交付；正式恢复先检查原租约及执行结清结果。
