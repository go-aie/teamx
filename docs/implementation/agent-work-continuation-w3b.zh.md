# Agent 中断工作续办 W3b：故障换代与重启

日期：2026-12-08。源码基线：`8ecf954d8e575cba867a72ddb5febc0c77e85c51` 的工作区，包含此前 W1a／W1b／W2／W3a 和其他未提交改动。对应[主方案 14.5 节](../AGENT-WORK-CONTINUATION-PLAN.zh.md#145-w3b故障换代与重启组合)。本批完成隔离生命周期接入与受控运行时验证，未部署日常服务。

## 实现

- 待续办工作使用同一份准入条件约束 Prompt 和 Session 准备：启用意愿、准确终态、输入屏障、工作额度及有效退避均需通过。故障恢复继续经过原 `session_recovery`、rotation operation、结清和业务 unknown 门禁；完成轮换后才允许将旧根绑定到新 execution。没有新消息、Pending=0 也可继续。
- 工作额度耗尽后，不再仅为它准备或轮换后端。新目标 Open 再次失败但未进入 Run 时，不计工作 Prompt 次数；仅独立结清证明通过的可恢复失败重新进入原后端退避。显式启用可在需要换代时授予有限新额度，审计不丢失；重启、换代和内部普通 run 不续额。
- 启动核对保留准确 WorkID、材料、代次和用户意愿。准备记录领先 running checkpoint 一轮时，以已预留的回合额度恢复该准备尝试，不使用旧成功关闭新记录；缺少后端结清证明仍不放行。正常可恢复 Session 惰性恢复，故障 Session 沿原 operation 换代。
- `TurnRecord.EndKind=service_interrupted` 仅由启动协调器核对遗留 running／prepared 窗口后形成。纯取消仍使用原 `cancelled`。取消夹带硬错误的 interrupted 终态，即使尚未来得及保存 scheduling 阻塞，也不能获得重启恢复资格；不从错误文字推断这一类别。旧无 WorkID 回合维持原兼容行为。
- 轮换前增加原输入 barrier 检查；未知动作、未确认共享页、旧执行清理未结清或 failed Open 无独立证明时，均不打开替代 Session。输入 owner 仍只保存材料／依据，动作和消费结果仍由原 owner 决定。

## Calendar 与管理边界

- Calendar-only 回合及其空页不建立输入工作。首次正式读取有正文的普通输入时，在输出前经原输入 owner 保存根、running 关联和页引用；终态先 drain，再采用同 execution 的持久关联，避免旧 worker 快照覆盖 WorkID。原先未跟踪的空页不冒充缺失正文。
- 输入恢复回合不供给、也不能新 claim 无关 queued Calendar run；普通／最初混合回合保留原供给与 claim。已关联 run 的编号与保存状态按需进入同一恢复上下文，不复制 Calendar 状态，也不把输入成功当成 Calendar finish。unknown 和旧绑定保持原算法。
- 暂停在清理和换代回调之后仍有效；持久停止意愿在启动时先补完，不调用模型。移除成员继续先结清，再由 roster／membership 隔离旧记录；同名新成员不继承旧根。
- 保留环境／任务范围的保守边界：讨论重启遇到仍保护旧正文的工作时，清理不能越过保护，重启失败、团队保持暂停、原根和材料保留。先准确停止该根，再重试讨论重启。Workspace 变化缺少匹配的原轮换关联时，原根保留，状态接口给出 `work_generation_requires_reconciliation`；仅换环境不会自动继续，也不会重置预算。未增加强制清理或另一个管理授权入口。

## 工程证据

| 测试 | 出口 |
| --- | --- |
| `TestWorkContinuationRecoveryEmptyInboxAndThreshold` | 已正式读至零未读后故障／达到 Session 阈值；自动换代，同根、一次预留，成功不自激。 |
| `TestWorkContinuationRecoveryFreshOpenFailure` | 新目标再次 Open 失败：有证明才恢复；认证／无证明阻断；未进入 Run 不耗工作额度。 |
| `TestWorkContinuationRecoveryContinuesOriginalRotation` | 暂时生命周期失败后，继续原 operation_id 与目标，不另建轮换。 |
| `TestWorkContinuationRecoveryExhaustionDoesNotPrepareBackend`、`…ExplicitRetryAfterFaultExhaustion` | 故障续办耗尽后不再准备后端；人类原启用入口可授予有审计的有限尝试。 |
| `TestWorkContinuationRecoveryStartup` | 实际关闭／重开同一存储目录；正常恢复、遗留 running、准备窗口、需换代的中断、暂停、停止意愿、无证明、硬取消及其阻塞未保存窗口、Workspace 变化。 |
| `TestWorkContinuationRecoveryCalendarOnlyAndLateInput` | Calendar-only／空读取不建根，后来普通输入交付前关联，故障换代不丢根。 |
| `TestWorkContinuationRecoveryPreservesCalendarResults` | 原 run 失败由 Calendar 进入 unknown；输入恢复不供给／claim 新 run，输入成功不改旧 run／绑定或发布报告。 |
| `TestWorkContinuationRecoveryWaitsForOwnedCleanupAndPause` | 清理未 join 前不替代；期间暂停不会被回调覆盖。 |
| `TestWorkContinuationRecoveryActionOutcomes` | 原已确认 action 在新回合仍返回原 ID 回执；unknown 阻止替代，ledger 不变且无重复执行。 |
| `TestWorkContinuationRecoverySharedDeliveryBarrier`、`…PrivateInputWithoutRoomUnread` | 私有输入无 Room 未读时自动换代；共享页未确认阻断，确认后原 grant／证明随根保留。 |
| `TestWorkContinuationRecoveryDiscussionRestartPreservesPending`、`…RemovalDoesNotTransferRoot` | 讨论清理不能越过保护；移除后同名新 membership 不接手旧根。 |

复用前批 History 精确材料、同页证明／ack 丢失、共享离线保护、成功窗口、停止重开及原 SessionRecovery／AutomaticRotation／UserStop／Calendar 测试。共享维护夹具现在明确让另一个已读成员正常结束，释放其真实建立的工作保护。

上述定向工程／integration／race 及相邻组件检查通过；本批没有把定向回归等同整个 Room 包通过。验证命令：

```sh
go test -race -tags=integration ./internal/room \
  -run '^Test(WorkContinuation|HistoryRecovery|DSHRecovery|MemberAgent|UnifiedDSH|UserStop|SessionRecovery|AutomaticRotation|Calendar|DiscussionRestart|UnfinishedDiscussion|.*MemberRemoval)' \
  -count=1 -timeout=4m

go test ./internal/inputstream ./internal/agent/dsh ./internal/calendar \
  -count=1 -timeout=4m
```

正式页成本计数保留 W1a 文档中的旧基线；当前 `TestWorkContinuationBaseline` 比较预先建根与 Calendar 后来读取时建根：两者正式页各 25／27 次 owner 操作；后来建根在该读取中额外保存 root 和 running 关联。正常成员的预先关联路径及终态 1 次 owner 操作保持 W3a 合同。完整正常路径延迟、长期容量及并发成本仍由 W4 收口。

## 真实 DSH 与受控上游

`TestWorkContinuationRealRuntimeFailure` 使用本机 Node `v26.7.0`、DSH `0.2.1-alpha.1` 的实际 ACP／input bridge／Shell／进程清理，以及隔离 Room 的生产 CLI／MCP。模型上游是本地脚本服务，未调用真实模型或业务平台。

两个样本均按相同故障顺序运行：

1. 原正式 Inbox 读取及框架确认，使 Room 未读归零。
2. 实际 Shell 向隔离 `effect.txt` 写入一次 `committed`。
3. 上游持续返回 HTTP 503，观察原 DSH 内部 6 次失败，最终回合失败。
4. MCP 样本由原服务自动换代；CLI 样本关闭、重开同一服务目录，然后自动恢复。关闭可能返回已结清旧 Session 的历史诊断，测试依据独立 cleanup receipt 与后续原 CheckReset，不将诊断文字当成未结清。
5. 每次替代 Open 前运行原 `dsh.CheckReset(oldDir)`；在新 Session 检查原写入，只写剩余步骤 `subsequent.txt=finished`，正常结束。

两项均通过 race：各打开两个 Session，WorkID 保持、额外 Prompt 次数为 1；原写入恰一份，后续步骤恰一份，独立成员 B 的一次既有写入及回合数保持不变。结果与调用计数保存在本地 `.local/work-continuation-w3b-runtime-02/report.json`。这证明受控任务和实际运行时的结清／续办链，不宣称任意 Shell 或线上平台副作用恰好一次。

复验命令（输出目录须不存在）：

```sh
TEAMX_WORK_RUNTIME_REAL=1 \
TEAMX_INPUT_COMPARISON_CONFIG="$PWD/.teamx/config.toml" \
TEAMX_DSH_OUTPUT="$PWD/.local/work-continuation-w3b-runtime-FRESH" \
go test -race -overlay=.local/work-continuation-w2-build/overlay.json \
  -tags=e2e ./internal/room -run '^TestWorkContinuationRealRuntimeFailure$' \
  -count=1 -timeout=12m -v
```

沿用 W2 已说明的本地 Go overlay，只排除七个既有平台 e2e 文件；保留全部生产实现和本批真实测试。当前不带 overlay 的 e2e 编译仍被原 `member_notifications_real_test.go`／`platform_notification_selection_real_test.go` 等旧平台字段引用阻断，复查日志为 `.local/work-continuation-w3b-e2e-compile.log`。没有把这一限制或跳过测试记为通过。

本批未执行真实平台写入、Linux 隔离服务采用或日常部署。真实模型完整任务矩阵、浏览器控制、正常路径成本和采用准备继续归 W4；完成 W3b 不授权切换运行服务。
