# Scion 合入／收尾阻塞定位与本地修复

日期：2026-12-10。承接 [P3.8 联调记录](scion-collaboration-code-integration-p38.zh.md)。本轮重新读取原始失败回执，并认证读取官方源码；没有只依据历史“未通过”结论停止排查。

结论：两项主要阻塞位于 Scion Hub 的公开写入协议及服务端行为，不能通过接通 TeamX 宿主或更换客户端解决。TeamX 另有一个可修复的错误分类缺项，本轮已修复。P3.8 仍未完成。

后续方案修订：上述缺口针对原生 submit／resume 交接路径。主方案现新增 [P3.8a 过渡路径验证与最小接入](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#p38a过渡路径验证与最小接入)，先验证准确目标受限 token＋持续维护原 claim 的替代组合，可行且复杂度可控才接入；不能从原路径失败推断替代组合不可行，也不能把候选列入方案当作已验证通过。

## 核对依据

- 原始真实失败：`.local/scion-review-contract-20261210-05/target_guard_blocker.json`、`completion_blocker.json`，保留原失败及清理证据。
- 本轮官方源码固定为 `c157e425bc1d3198ef4a50cb878703eb990d6e0da0d3506b86fc951ee53129a680`。先读取 main，再逐文件按该不可变版本复读并比较字节，确认协议和实现来自同一版本。
- 本轮官方 release API 仍列 `v0.1.35`／`v0.1.34`／`v0.1.33`；当前 main 的关键缺口也仍存在，不能把升级至 0.1.35 当作已解决。
- 源文件、准确版本和 SHA-256 保留在 `.local/scion-code-blocker-diagnosis-20261210/`。通过现有已选 Scion 账号读取固定官方 origin，凭据仅进入临时私有副本并已自动清除；没有远端写入。

## 目标保护：调用方授权目标没有进入服务端比较条件

| 位置 | 实际实现及后果 |
| --- | --- |
| `proto/scion/hub/v1/review.proto:936`，`LandReviewRequest` | 只有 `expected_revision`／`expected_head`，没有调用方授权的目标身份 |
| `hub/hub/src/review.rs:6133`，`land_review` | 从当前 Review 读取 target 并按它校验权限／合入；调用方只发旧 revision／head，无法要求服务端继续使用原目标 A |
| `hub/store/src/review_control.rs:2663`，`begin_review_intent_guarded` | 同一事务锁内确实校验 revision／head 和 Issue guard；缺的正是预期 target，而不是事务或本机互斥锁 |
| `hub/store/src/reviews.rs:1572`，`update_review_audited` | retarget 更新 `reviews.target`、当前 revision 的 base 等，没有产生新 revision／head。因此现有两项 CAS 不会拒绝 A → B 漂移 |

这与真实回执一致：旧 snapshot 的 land 请求推进 B，A 未动。再读一次 target 只能缩小窗口；给 TeamX 增加锁也不约束外部客户端。

建议的最小上游修复是为 LandReview 增加明确的 expected target，并沿原请求完整传递：

1. proto／REST／SDK／CLI 接收规范化分支身份，进入原幂等 payload hash 和持久合入意图。
2. 在原 `issue -> review` 锁序和事务内比较 `reviews.target`；不一致明确返回未写入的目标冲突。原 revision／head、批准、checks 和权限继续检查。
3. 排队、后台执行、丢响应恢复都保留原目标；同一目标的 tip 前移仍可按首批合后验收策略处理。
4. 实测客户端快照之后、请求准入之前，以及排队／重启后的 retarget；两个分支都不得被错误推进。旧服务端对新 protobuf 字段可能静默忽略，必须证明当前服务端支持该保护，不能仅根据 CLI 帮助放行。

让 retarget 原子产生新的可校验版本也是可能的上游方案，但会改变 revision、批准和检查的失效语义，需完整验证；本轮没有把它当作已存在的能力。

## 安全收尾：执行 run 完成与 Issue 完成是两个独立操作

| 位置 | 实际实现及后果 |
| --- | --- |
| `hub/store/src/issue_submissions.rs:339`，`observe_issue_submission` | 发现准确 Review landed 后删除 submission，推进原 fence，标记 `issue_runs.outcome=completed`；**没有关闭 Issue** |
| `hub/hub/src/links.rs:247`，`on_review_landed` | 只有 landed target 是仓库默认分支、`auto_close_issues_on_land=true` 且有 closing link，才进入 Issue 自动关闭 |
| `hub/store/src/issues.rs:2782`，`update_issue_scoped` 的 fence 检查 | 普通 fenced PATCH 要求原 editing lease 仍有效；submit／land 后原 lease 已退休，按设计拒绝，而不是 TeamX 再发一次就能成功 |
| 当前 `issue.proto` 的公开 RPC | 有 claim complete／submit／resume／release-submission，没有按原 landed Review／Issue／生命周期显式完成并恢复结果的公开步骤 |

因此这不只是现场 `auto_close=false`：本方案要求普通任务先合入专属的非默认 Epic 分支，单纯开启自动关闭设置也不会覆盖这个目标。把 `issue_runs` 的 completed 当成 Issue completed、重新认领或去掉 fence PATCH，都会失去当前合同所需的原责任依据。

当前 main 的 `close_issue_for_landed_review` 已有准确 landed Review／closing link 的服务内关闭与竞争处理，可以作为上游复用基础；它属于受上述策略控制的内部回调，当前公开 API 和 Scion CLI 不能直接调用，不能将其存在视为 TeamX 已可使用。

建议的最小上游路径是复用这段准确关系校验，提供正式的 landed Issue 完成／原请求查询步骤，或保留 land 后可正式完成的原责任。无论哪种实现，都须记录原 Issue、责任代次、Review、合入结果、原请求和授权；原子拒绝错误对象、接管及外部 reopen，并允许丢响应后只读确认。默认分支自动关闭保持原语义，无需为 TeamX 改现场设置。新增接口及持久证明必须由实际 Hub 实现并部署，客户端不能自行补出。

## 已修复的 TeamX 缺项

`internal/platform/scion/tasks.go` 的两个 CLI 失败入口只识别 `CLAIM_LOST`，漏掉官方结构化 `SUBMISSION_LOST`，导致原责任明确消失时仍报告 unknown。

本轮将 exit=1、准确 schema／reason 的 `SUBMISSION_LOST` 映射为既有 `ErrTaskOwnershipLost`，经原 Scion 应用适配成为 `taskapi.ErrOwnershipLost`。既有控制／结清规则继续处理责任丢失；不把它解释为任务完成，也不自动重认领。stdout 被原进程 owner 丢弃时，`TaskExecutionError` 同样保留该受限结论。纯诊断文本、错误 schema、错误退出码和未知 reason 不取得这个语义。

同步新增结构化错误夹具、扩展负向变体测试，新增 resume／release-submission 的原句柄及单次调用验证，覆盖原生 JSON 和进程层丢弃 stdout 两条路径。原生合同探针今后预期这个修正后的分类；历史失败回执不改写。

验证通过：

- 新增定向 race：`go test -race ./internal/platform/scion -run 'TestTask(SubmissionLost|VerifiedRejections|ProcessBusinessFailure)' -count=1 -timeout=2m`。
- `go test -race ./internal/platform/scion ./internal/app/builtinplatforms/scion -count=1 -timeout=3m`：4.214s／2.698s。
- `go test -race -tags=e2e ./internal/platform/scion -count=1 -timeout=3m`：7.469s，包含探针编译与非 opt-in 检查；**没有重新执行真实 Hub 写探针**。
- 本轮修改的 Go 文件 `gofmt -l`、`git diff --check`：通过。

本地修复日志保留在 `/tmp/teamx-scion-blocker-repair.log`、`/tmp/teamx-scion-blocker-probe-compile.log`。未修改 Scion 上游源码或打包私有 scn，未向上游发送消息，未变更生产 lock。Mac／Linux 日常服务均未升级或重启，未采用该修复。后续要完成 P3.8，须先让上述 Hub 保护／收尾协议可用并实证，再接原生产宿主。
