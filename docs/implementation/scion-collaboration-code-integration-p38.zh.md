# P3.8 联调准备与未通过项

后续状态：P3.8b 已完成同一固定受限组合的正式入口与联调收口，见[P3.8b 记录](scion-collaboration-code-integration-p38b.zh.md)。本文件保留当轮状态及证据；P4 与日常服务采用仍未完成。

后续状态：本记录保留当时结论；调整恢复范围后的 P3.8a 继续实施已完成固定隔离组合验证与最小接入，见[最新 P3.8a 记录](scion-collaboration-code-retained-claim-p38a.zh.md)。正式入口仍待 P3.8b，以下“未接入”等表述属于本轮历史状态。

日期：2026-12-10。对应[方案 P3.8](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#114-p3代码评审产品三线并行)。核对基线 HEAD `5a6f561f1c3a9e29c73a80ec30cb843fa1d8d940` 加已有工作区。保留 P1—P3.7 和其他在途修改。

**本次完成可用组件的交接补测与回归；P3.8 尚未完成。** 当时方案规定 P3.8 依赖 P3.6、P3.7 及两项 Scion 原生门槛均通过。该轮 P3.6 是通用隔离组件完成，目标原子保护和安全任务收尾仍未通过。没有把已有测试接口改作生产来源，也没有解除完整策略准入。

后续已继续追到当前官方不可变源码，定位两项 Hub 协议缺口，并修复 TeamX 漏分 `SUBMISSION_LOST` 的问题；具体函数、最小上游修复和本地验证见[阻塞定位与修复](scion-collaboration-code-blocker-diagnosis.zh.md)。两项原生门槛不会因分类修复自动通过。

后续方案修订：P3.8 已拆为 P3.8a「过渡路径验证与最小接入」和 P3.8b「三线联调收口」。P3.8a 随后已执行有界真实探针，直接受限合入及原 claim 收尾部分可用，但原关闭请求的只读恢复证据不足，按当时标准停止、未接入；详见[独立验证记录](scion-collaboration-code-restricted-claim.zh.md)。之后用户决定将更强的关闭异常自动恢复留待 Scion 增强，当前继续验证正常自动闭环、已有成功回执恢复和异常安全阻塞／人工处理，见[方案第 9.4 节](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#94-当前异常恢复边界与后续增强)。本记录已有组件结果不计为该组合的新范围通过证据。当前计划及复杂度边界见[方案第 11.4 节](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#114-p3代码评审产品三线并行)，下文保留本轮历史接通状态与验证。

## 当前接通边界

| 链路 | 当前代码依据 | 尚缺条件 |
| --- | --- | --- |
| 正式 UI／CLI plan、launch | `internal/room/collaboration_code_policy.go` 共用独立绑定预检；完整流程标记仍为关闭 | 新策略在所有启动写入前拒绝；尚无正式入口成功旅程 |
| 原 Runner 代码步骤 | `internal/app/collaboration/execution.go` 的公共 `NewRunner` 拒绝代码策略，组件测试使用包内构造入口 | 不能以包内组件已通过代替公共构造、持久配置恢复及生产宿主装配 |
| Scion 准备／发布／Review | Catalog 提供 `CodeRepositorySource.Preparation`、`CodeReviewSource.Drafts` | 部分能力不等于完整 `Bind`、安全合入或正式完成 |
| Scion 原责任维护／交接／返工／完成 | `TaskSource.Authority` 尚未提供新策略装配，`SafeCodeCompletion` 为 false | 需沿原私有责任 owner 接入新 Authority，证明安全收尾和只读恢复；不能复用旧 claim 冒充新协议 |
| 生产执行宿主 | `internal/room/collaboration_execution.go` 在装配代码策略前拒绝 | 原 Account Call／Workspace／私有责任桥及共享合入协调尚未串接；需分别核对独立绑定，不保存已结清的调用外观 |
| 最终目标完成 | 核心结果／依赖组件和公共 UI 投影已存在 | 尚无正式入口从准备、返工、合入 Epic、依赖到最终目标的完整联调证据 |

以上来自本轮本地代码核对。两项原生门槛继续沿用 [P1.3 冻结记录](scion-collaboration-boundary-freeze.zh.md)，本轮没有新的官方候选或隔离原生复验，没有重新探测相同失败协议、升级固定 CLI 或变更远端仓库设置。

## 新增交接验证

`TestScionCodePreparationPublicationReviewHandoff` 复用已有适配夹具，让发布与 Review 读取同一组分支事实，直接传递实际适配返回的 Publication：

- 一次准确准备后，在同一分支连续发布两版，创建并更新同一个 Review；核对作者 head、目标输入和新旧 token。
- 发布和 Review 分别丢响应后，重建调用内适配器，仅沿原意图查询恢复；准备、发布、Review 写入次数分别保持一次、两次、两次。
- 交接成功仍报告缺少目标保护，原生 Merge 继续返回 unsupported。

`TestCodeEntrySelectedScionRefusalAndLegacyPlan` 通过现有认证 CLI／HTTP、所选 Catalog 和真实本地账号子进程，使用受控远端响应核对：三个绑定已 resolved 时，UI preview、CLI plan 和重复原 ID launch 仍返回一致缺项；步骤不宣称可用；拒绝不创建 Room／runtime／Workspace／启动回执、不认领、不写分支，也不降级为普通协作。单独的普通 plan 继续保留原语义。

这些用例没有真实 Hub、模型或最终目标合入，不构成 P3.8 正式贯通或 P4.1／P4.2 验收。

## 验证

本地验证均通过：

- `go test -race ./internal/app/collaboration/... ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/architecture -count=1 -timeout=12m`：协作核心 381.173s，CodeAPI／TaskAPI、Catalog、Scion 应用／原生适配和架构检查均通过。
- `go test -race ./internal/room -run '^(TestCode|TestCollaborationCode|TestCollaborationUIProjection|TestCollaborationStdinHelpExamplesThroughAuthenticatedCLI|TestCollaborationExecution|TestCollaborationRecovery|TestCollaborationConversation|TestUsageSkill)' -count=1 -timeout=12m`：234.755s，通过原入口、执行、恢复、投影与指导的定向回归；不是完整 Room 包验收。
- 新增适配交接用例落盘后的 `go test -race ./internal/app/builtinplatforms/scion -count=1 -timeout=2m`：3.640s，整包通过。
- 新增正式入口用例最终补强后的 `go test -race ./internal/room -run '^TestCodeEntrySelectedScionRefusalAndLegacyPlan$' -count=1 -timeout=2m`：4.368s，通过。
- `node --test internal/web/tests/*_test.mjs`：1,192 项全部通过。
- `TEAMX_COLLABORATION_UI_BROWSER=1 go test ./internal/room -run '^(TestCollaborationCodeUIBrowser|TestCodeEntrySelectedScionRefusalAndLegacyPlan)$' -count=1 -timeout=4m`：21.749s，通过真实 Chromium 桌面与窄屏展示和入口用例。代码阶段仍使用公共响应夹具，没有成功 launch／原生合入旅程。
- 本项新增 Go 文件 `gofmt -l` 及 `git diff --check`：通过。

验证在已有混合工作区上执行，新增用例单独复验；没有建立发行快照，不将这些结果汇总为同一冻结候选的 P4 验收。原始日志保留在本机 `/tmp/teamx-code-integration-{go,room,scion,entry,web,browser}.log`。

新增适配交接用例首轮失败：第二次发布的夹具仍返回第一次 request_id，被既有身份门禁拒绝。已让夹具返回第二次原操作状态后通过，没有放宽生产检查。

## 恢复实施条件

P3.8a 的原轮有界验证已执行并按当时标准停止，没有补 Scion 私有映射或开放宿主装配。按后续用户决策，当前先补正常成功回执恢复、关闭 unknown 安全阻塞及其他必需安全探针，关闭无证据自动恢复后置，不等待上游先增强。具体分界见[主方案第 9.4 节](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#94-当前异常恢复边界与后续增强)；上游增强仍按[受限组合的复验条件](scion-collaboration-code-restricted-claim.zh.md)及 [P1.3 的最小上游需求与复验触发条件](scion-collaboration-boundary-freeze.zh.md#最小上游需求与复验触发条件)定向验证。当前范围实证通过后才补最小接入，再做 P3.8b 和 P4。两条路径的证据不能混用，不能只切换 `ManagedWrites` 或补两个布尔声明。

Mac 与 Linux 日常服务均未采用本次新增测试或文档，未构建部署、升级或重启。未提交。
