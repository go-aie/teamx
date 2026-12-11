# 代码协作停止时的原责任核对

日期：2026-12-11。范围：修复 `maintain` 结果待核对、随后已请求停止时，停止和普通 reconcile 相互阻断的路径。结束、删除旧协作和新 Epic 测试由用户操作，本轮不操作真实协作或远端任务。

## 行为

- 原 `stopCode` 在工作线程、工具及在途代码写入结清后，通过原 Authority 的只读 `Observe` 核对原 Task、ClaimRef 和 acquisition ID；保留原停止意图、成员、Session、发布和 Review 记录。普通 continue/reconcile 仍不能重新开放已请求停止的执行。
- 对待核对的 acquire/maintain：确认原责任仍有效时，先保存核对结果，再保存并执行一次原释放意图；确认责任已结束时，保存 `released`，允许本地归档，不产生任务完成记录或解锁业务依赖。
- 对未知释放：仅核对责任，不重放释放；当前仍持有责任也不等于原释放确定未执行。新鲜、同身份的 ended 观测只证明责任已结束，不伪造原释放成功回执。
- Scion 适配器区分原租约已过期/已无认领与接管。原匹配租约的准确过期时间，或 open 任务无 claim、无 submission 的事实，可以返回 ended；接管、外部关闭、在途 submission、旧账号或原私有凭据缺失不因此获得结束或业务准入。
- 核对失败、身份不符、陈旧/未来观测、仍未确定的代码写入继续保留阻塞。已合入但尚未完成结果验收/官方完成的责任，仍拒绝通过停止绕过。
- 不新增持久化协议、重新认领、任务完成或原生写入旁路。工作区同步的 stop 子命令帮助属于已有的协作接口简化改动，留待其单独提交；本次独立修复只包含停止恢复、Scion 责任观测、对应测试及本记录。

## 验证与采用

以下为修复阶段混合工作区的验证，包含既有接口简化；本次独立提交另行检查暂存快照中的修复用例。

- 新增 Runner 停止测试，覆盖 acquire/maintain/release 的 held/ended、未知释放不重放、无效观测、保存失败先于释放、释放响应丢失后的重启恢复及原操作幂等性。
- 新增 Scion 观测测试，覆盖原租约过期、无 claim、有效持有、接管、已过期的其他租约、外部关闭和原生 submission；核对不发起续租或远端写入。
- Runner 全部 `TestCode` 定向 race 通过（224.068s）；最终新增 `TestCodeStop` 的 4 个顶层用例单独通过 race（14.516s）。
- Scion `TestRetainedClaim` 定向 race 通过（1.511s）。
- 结束/删除入口 5 个既有回归通过 race（56.018s）：`TestCollaborationSourceEndPausedAndSubmittedResponsibility`、`TestCollaborationSourceEndUnknownReleaseRequiresOriginalReconcile`、`TestCollaborationSourceDeleteWaitsForEndWithoutDeletionSlot`、`TestCollaborationSourceDeleteHumanPausedResponsibility`、`TestCollaborationSourceDeletePendingEndRestart`。这些使用隔离后端，不是真实 Hub 或业务 Room 操作。
- architecture race 通过（3.954s）；`go vet ./internal/app/collaboration ./internal/app/builtinplatforms/scion` 通过。
- 当前源码产品二进制构建及离线 `collaboration stop --help` 通过，隔离产物位于 `.local/acceptance/collaboration-stop-authority-20261211/teamx`；全部子命令独立帮助回归通过（0.532s）。

开发期间先修正了测试夹具：不能用会主动 Stop 的 Close 模拟进程崩溃；过期 claim 的时间仍须满足原生结构约束；原生 submission 必须经 REST 夹具完整传递。测试随后暴露 Scion 的匹配过期租约在 TaskClaims 中已经标记 Released、但仍保留准确 ExpiresAt，适配器已据此修正，同时保留过期接管拒绝。没有将这些首次失败记为通过。

首次合并命令 `go test -race ./internal/app/collaboration ./internal/app/builtinplatforms/scion -run 'TestCode|TestRetainedClaim' -count=1 -timeout=4m` 中 Runner 通过，Scion 因上述过期分类问题失败；最终 Scion 修正后单独重跑 `TestRetainedClaim` 并通过。没有重跑已通过且未再修改的 Runner 全量分组，也不将首次合并命令报告为整批通过。

本轮没有真实 Hub、模型或浏览器全链路验收；没有升级或重启 Mac/Linux 日常服务，也没有结束、删除或重建真实协作。源代码和隔离构建通过不代表日常服务已采用。完整闭环由用户使用新构建后测试。
