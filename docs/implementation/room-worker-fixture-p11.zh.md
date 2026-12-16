# P11 · Room Worker 轻量夹具

2026-12-16，macOS arm64，Go 1.27.1。沿用 P6 的 `collaborationWorkerFixture`，由本地仓库和任务源提供响应。两种夹具都走 `prepareExecutionWorker`，保留实际 Worker 激活、调度、输入、Store 和结清。Lead 提问与全局暂停重启用例继续启用 Lead。仅调整夹具调用，断言、超时和串行方式不变。

## 选择边界

- 消息清理后重放、人工回复重启补送和全局暂停恢复仍关闭并重开 Room，检查回执、身份或调度意图。共用的 `collaborationUnpublishedQuestionFixture` 覆盖两项直接调用和两项经 `collaborationSavedQuestionFixture` 调用的测试。
- 需要检查原生调用次数、续租、释放或重启时核对 Claim 的测试保留 `collaborationExecutionFixture`。例如 `RecoveryPauseContinueKeepsIdentityAndHandoff` 还检查只 Claim 一次及停止后已释放，不能只凭测试名归类。

## 三轮交替对照

基线使用本批修改前的工作树，包含已有未提交改动。分别用 `go test -tags integration -c` 预编译，在 `internal/room` 运行测试程序。每组按原生→轻量、轻量→原生、原生→轻量执行，每次新进程，`-test.count=1 -test.v`。下表累计顶层测试报告的秒数，子测试不重复计时。两组分别测量，不能据此推算整包耗时。

| 组别 | 第一轮 | 第二轮 | 第三轮 |
| --- | --- | --- | --- |
| 首批 9 项 | 36.53 → 19.57（−46.4%） | 35.70 → 18.81（−47.3%） | 35.69 → 23.21（−35.0%） |
| 补充 2 项 | 6.90 → 3.74（−45.8%） | 8.44 → 3.17（−62.4%） | 9.97 → 4.28（−57.1%） |

各项三轮中位数如下，测试名省略 `TestCollaboration` 前缀。

| 测试 | 原生（秒） | 轻量（秒） |
| --- | ---: | ---: |
| `CoordinationExactTargetsAndReplay` | 3.24 | 1.82 |
| `CoordinationRestartRepairsHumanAnswerWithoutModel` | 3.09 | 1.75 |
| `CoordinationLateAnswerKeepsRetiredOwner` | 3.41 | 1.71 |
| `LeadOriginalQuestionAndReply` | 3.56 | 2.16 |
| `LifecycleRestartPreservesGlobalPauseAndLeadIntent` | 3.55 | 2.22 |
| `QuestionReferenceUnpublishedAndConcurrentPublish` | 2.84 | 1.45 |
| `QuestionReferenceAuthenticatedCLIAndRejections` | 2.74 | 1.29 |
| `RecoveryRetiresExecutedMemberAndUsesNewIdentity` | 3.16 | 1.39 |
| `ScopePauseResumesOriginalInput` | 9.51 | 5.88 |
| `RecoveryFormallyReadWorkContinuesWithoutNewInput` | 3.55 | 2.06 |
| `RecoveryControlStopArchivesAndExplicitTaskContinue` | 3.73 | 1.59 |

## 验证

两组各通过三轮普通对照和一次 `-race -shuffle=on -count=2`。另用原生夹具复跑 `RecoveryPauseContinueKeepsIdentityAndHandoff`、`RecoveryGlobalPauseIsDurableAndDoesNotRelease`、`RecoveryRestartReconcilesPausedClaimWithoutModelReplay` 和 `RecoveryOpensArchivedWorkersWithoutRevivingThem`，全部通过。仅覆盖本地组件和受控 Scion 协议。

合并复跑迁移项可用以下命令。

```sh
go test -tags integration -race -shuffle=on -count=2 ./internal/room -run '^TestCollaboration(CoordinationExactTargetsAndReplay|CoordinationRestartRepairsHumanAnswerWithoutModel|CoordinationLateAnswerKeepsRetiredOwner|LeadOriginalQuestionAndReply|LifecycleRestartPreservesGlobalPauseAndLeadIntent|QuestionReferenceUnpublishedAndConcurrentPublish|QuestionReferenceAuthenticatedCLIAndRejections|RecoveryRetiresExecutedMemberAndUsesNewIdentity|ScopePauseResumesOriginalInput|RecoveryFormallyReadWorkContinuesWithoutNewInput|RecoveryControlStopArchivesAndExplicitTaskContinue)$'
```
