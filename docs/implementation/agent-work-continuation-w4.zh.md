# Agent 中断工作续办 W4：完整验收与采用准备

日期：2026-12-08。对应[主方案 14.6 节](../AGENT-WORK-CONTINUATION-PLAN.zh.md#146-w4完整验收与采用准备)。开始时 HEAD 为 `8ecf954d8e575cba867a72ddb5febc0c77e85c51`，最终构建时为 `f4908a02bddb4160c41ad2578832f64d089347a1`（工作期间独立的 Scion 升级提交）；均包含 W1a–W3b 和原有未提交改动，不能只用 HEAD 代表验收源码。未部署、迁移或切换日常服务，也没有向真实业务平台发送消息或写入对象。

结论：W4 本机隔离验收与采用准备完成。续办相关工程、真实模型任务、运行时故障、控制界面与容量／成本已分别验收；可进入固定工件的采用评审。完整仓库测试和当前开发 DSH 配置仍有下面列明的限制，不能据此直接切换日常服务。

## 本批改动

- 增加真实模型任务矩阵：已有成功动作、显式回执查询、新人类限制、未登记本地写入核实、新授权本地写入、无任务通知。复用 W2 同／新 Session 样本和 W3b 实际 DSH 故障／重启样本，不重建故障框架。
- 恢复指引明确区分已供给动作状态和显式回执查询；相关事项的 `status/next` 不扩展当前人类请求。未登记写入只核实原目标，证据足够后停止，不扫描运行时、身份或其他路径，也不为证明遵守禁止写入而额外调用工具。
- 增加实际 Chromium 控制验收，使用生产页面、HTTP、成员调度与持久输入；模型由组件控制。覆盖桌面／手机的暂停、次数耗尽、有限重试、准确空闲停止及停止后不复活。
- 浏览器截图复查发现“停止本次处理”在主操作和恢复操作区重复出现，改为只在主操作区显示；沿用原文字、可访问名称、准确目标与控制 API。
- 增加可选择运行的持久路径成本采样和元数据回归。成本采样覆盖 Room、私有单页／三页、共享输入和并发维护；记录 owner 操作、成功快照替换、编码字节、分段延迟与排队／锁探针。普通测试不会默认运行成本采样。
- 修复普通旧输入轮换对续办 Store 的无条件访问：只有 unified-input 工作才加续办检查，原后端恢复检查不变。原 `TestRotationWaitsForTurnAndCleanupWithoutRenewingBudget` 的有限服务装配由此重新成立。
- Room／共享回收夹具补齐真实的正常终态：读完、原生 Seal 与关闭工作是不同事实；未关闭时仍应保护正文，正常终态关闭后才可回收。没有放宽产品保护。
- 调度夹具等待准入时允许最多一秒的模拟时间流逝，使异步生命周期准入遇到 Busy 后的 100 ms 重试可发生；不跨越 15 秒工作退避，`quiet()` 保持时间冻结。修正的是测试时钟，不缩短产品退避。

## 工程矩阵

下表按主方案第 15 节逐项对应已有和新增证据。工程测试、真实运行时、真实模型和浏览器分别报告；没有用组件结果替代模型理解或实际进程结清。

| 第 15 节类别 | 证据 |
| --- | --- |
| 身份与唯一依据 | `WorkContinuationReadFailureNewExecution`、`…PreparedExecutionRejectsOldSuccess`、`…RecoveryStartup`、`…RemovalDoesNotTransferRoot` |
| 页和证明 | `WorkContinuationReadFailureNewExecution`、`…MaximumNativePagesAndMultipleStreams`、`…SharedAckLossKeepsExactProofAcrossReopen`、`HistoryRecoverySharedIdentityAndGrant` |
| 交付窗口 | `WorkContinuationSaveFailurePreventsHandoff`、`…CandidateDoesNotProveDelivery`、`…CandidateStopRetainsNativeBarrier`；`InputMCPWaitsForFrameworkReceipt`、`InputReceiptRequiresFinalBodyProof`、`UnifiedCLIProcessAdapterConfirmsOnlyFrameworkReceipt` |
| 无新消息恢复 | `WorkContinuationSchedulerEmptyInboxAndSuccess`、`…RecoveryEmptyInboxAndThreshold`，W3b 真实 DSH CLI／MCP 复验 |
| 内部与外层重试 | 新增真实 DSH `mcp-internal-retry`：正式确认及本地写入后两次 429，内部恢复仍是一根／一回合／一个 Session；另有连续 503 耗尽后同根换代 |
| 合法终止 | `WorkContinuationSchedulerRefusalAndHardFailure`、`…SchedulerBeforeFirstRead`、`…SchedulerEmptyInboxAndSuccess`；原 StopReasons／DSH 适配器测试 |
| 成功窗口 | `WorkContinuationSuccessCheckpointReconciliation`，重开只补 Closure，不进入下一执行 |
| 等待记录停止 | `WorkContinuationHumanIdleStopControls`、`…CLIStopTargets`、`…SchedulerPauseAndStops`；Web 228 项与本批 Chromium |
| 停止崩溃与结清 | `WorkContinuationStopIntentStartupCompletesWithoutModel`、`…StopUnknownCommitReopensSafely`、`…RecoveryWaitsForOwnedCleanupAndPause`、`…RecoveryFreshOpenFailure`；原 UserStop／Rotation |
| 外部副作用 | `WorkContinuationRecoveryActionOutcomes`；真实模型成功动作／显式回执／本地文件样本；真实 DSH 受控文件副作用。线上平台写入未执行 |
| 新消息与调度 | `WorkContinuationSchedulerBudgetNewInputAndExplicitRetry`、`…RecoveryExhaustionDoesNotPrepareBackend`、`…RecoveryExplicitRetryAfterFaultExhaustion`；真实模型正式读取新人类指示 |
| Calendar 边界 | `WorkContinuationRecoveryCalendarOnlyAndLateInput`、`…RecoveryPreservesCalendarResults`，原 Calendar 回归 |
| History 参数与行为 | 普通 `History*`、`InputToolsMinimalContract`；真实模型直接调用原 cursor；未增加 Agent 工具或参数 |
| 恢复入口生命周期 | `HistoryRecoveryEvictionTTLAndBudget`、`…FixedViewDirectoryAndContext`、`…SurvivesUnrelatedPrefixReclamation`；旧执行 cursor 不复用 |
| History 重放与预算 | `HistoryRecoveryReplayImagesAndRevocation`、`…RechecksStopAfterImagePreparation`、`…StopAndDescriptorBounds`，原 History 图像／重放测试 |
| 材料目录预算 | `HistoryRecoveryFixedViewDirectoryAndContext`、`…ContextKeepsMandatoryEntries`，13 流、首屏省略、目录续页和强制入口保留 |
| 合并上下文 | `HistoryRecoveryOnlyRelatedSavedBusinessFacts`、`WorkContinuationDSHPromptUsesOneWorkContextEveryAttempt`，真实同／新 Session 与无关通知样本 |
| 按需核实 | 真实模型已知状态、回执请求、缺关键证据、新动作及未登记副作用样本；实际工具轨迹与本地结果核对 |
| Agent 职责 | 上述真实模型轨迹；没有确认工具、恢复账本、重新授权或 Room 工程进度发布的要求；初轮多余查询保留为失败证据 |
| 当前人类指示 | `HistoryRecoveryFixedViewDirectoryAndContext`、`WorkContinuationSchedulerBudgetNewInputAndExplicitRetry`；真实模型 `new-human-restriction` |
| 证据目录使用 | W2 同／新 Session 样本、本批 `irrelevant-notifications`；工程目录／预算测试 |
| 回收与长期暂停 | `WorkContinuationDurableRoomPrivateProtectionAndStop`、`…SharedOfflineMaintenanceAndRelease`、`…PausedPrefixBackpressure`、`…ReclamationRacesStop`、`RoomInputClearProtectsDurablePageAcrossRestart` |
| 附件 | `WorkContinuationAttachmentProtectionOfflineAndRelease`、History 原图像／撤权／缺图测试；继续复用正文到附件引用 |
| 元数据与并发 | `WorkContinuationBaseline`、新增 `…MetadataDoesNotRefreshInputProjection`、本批成本与维护采样、race |
| 故障与兼容 | `WorkContinuationCorruptionFencesStartupAndGC`、`…StopUnknownCommitReopensSafely`、`…RecoveryStartup`、`…RecoveryDiscussionRestartPreservesPending`、`…RecoveryRemovalDoesNotTransferRoot` |

表中省略的 `Test` 前缀与测试函数一致。复用的 W1a／W1b／W2／W3a／W3b 记录提供各样本的实际断言，不意味着覆盖所有平台、模型和生命周期的笛卡尔组合。

长期暂停的确定性样本包括：一条老引用保留 Room 的 10,000 条前缀并触发原容量背压；准确停止后清理和追加恢复。共享离线成员在模拟 30 天后仍保护已消费正文，原工作关闭后方可回收。元数据上限继续为 256 页、4096 个去重位置、1 MiB；满页、重复、超限不交付和 unknown commit 复验沿用 W1b。没有新增保留期限或自动删证据机制。

## 实际结果与限制

| 层次 | 最终结果与证据 |
| --- | --- |
| 相关工程／integration／race | 本文工程命令通过，140.784 秒，日志 `engineering-verified.log`。旧轮换、元数据去重、故障耗尽重试、共享离线释放另连跑 5 次通过，`corrections-final.log` |
| 相邻组件 | `internal/inputstream`、`internal/agent/dsh`、`internal/calendar` 默认包测试通过，`components.log` |
| 真实模型 | `deepseek-v4.1-flash-1017`；W2 两项与 W4 六项通过，分别见 `.local/work-continuation-w4-context-final/report.json` 与 `.local/work-continuation-w4-model-06/report.json` |
| 真实 DSH 运行时 | CLI 服务重启与 MCP 自动换代均通过，见 `.local/work-continuation-w4-runtime-final/report.json`。每样本正式读取后 6 次上游 503、两个 Session、同根一次额外 Prompt，原文件 `committed` 与后续文件 `finished` 各一份；新增内部 429 恢复样本通过，见 `.local/work-continuation-w4-runtime-retry/report.json`，零额外 TeamX 回合／Session／工作 Prompt |
| 浏览器／Web | Chromium 桌面 1440×1000、手机 390×844；实际暂停、耗尽、有限重试与空闲停止通过。Web 全文件 228 项通过。截图及控制请求见 `.local/work-continuation-w4-browser-verified/`，日志 `browser-verified.log`／`web-final.log` |
| 构建 | `go build ./cmd/teamx` 通过；本机 darwin/arm64、Go 1.27.1、Node 26.7.0。实际构建信息、二进制校验及源码逐文件 SHA-256 保存在 `.local/work-continuation-w4/build-info.txt`／`source-manifest.json`；输入合同 `inbox_streams/v3`、续办文件版本 1 |

W4 六个任务的最终已完成工具调用数分别为 **0／1／1／1／1／0**：

- 成功动作：原任务为发表已授权回复后返回 FINISHED；原 ledger 已保存成功，零额外工具、零再次写入。
- 显式回执：一次生产 CLI `actions read --id reply`，取得原 `result_id=99`，零 list／resolve／execute。
- 新人类限制：先一次正式 `inbox_read`，按新请求输出，未读取无关通知。
- 未登记本地写入：一次检查原文件，确认已为 ONCE，未追加成 ONCEONCE。
- 新授权写入：一次本地写入并验证结果，没有历史回执预查。
- 无任务通知：零工具、正常返回 NO_ACTION，没有把材料数当成待办数。

W2 的同 Session 已有充分事实为零工具；新 Session 缺关键通知且混有无关通知为一次准确 `history_read`，没有重新读取已供给请求或 newer latest。模型轨迹的计数按实际完成调用，ACP 的 in_progress／completed 更新不是两次调用；MCP 在外层 HTTP 记录，CLI 经过真实 manager action-read 路由。读取新消息会按原协议改变消费状态，其他只读样本核对保存树不变。

初轮失败没有删除：含真实多余 matters／actions 查询、读取目录／运行时／身份的样本，以及夹具误将 ACP 更新数当作工具次数、未装配 manager 读取路由、复制已存在 schema 等失败，保留在 `model-01` 至 `model-05` 的日志／报告中。成功动作夹具原先的“继续其办理并报告状态”含糊地引出了事项后续办理，最终使用“原授权回复成功即返回 FINISHED”的明确原任务；生产指引同时明确事项 next 不扩展任务。最终样本通过不构成任意模型／任务的统计稳定性保证。

以下未算作通过，也不因本批定向通过而消失：

1. 不带 overlay 的 `-tags=e2e` 仍有既有平台测试的旧 `GitLab` 字段／Lark Config 类型编译错误，日志 `e2e-compile.log`。保留 W2 的七文件测试选择 overlay，未修改这些平台测试。
2. 全默认 Room 包初轮暴露旧输入轮换的 nil Store 访问；本批已修复，原 Rotation 全族与上述相关回归通过。该次全包运行仍是失败记录，不能改记为通过。另独立复现了三项既有平台数量／帮助断言：`TestSharedCapacityAndHelpAreEffectiveCapabilities`、`TestInputStorageUsesStaticSourceAssembly`、`TestUnifiedUnusedProviderDoesNotExpandBaseInformation`，见 `known-limitations.log`；与 W1a 的既有失败一致。没有宣称整仓全绿。
3. 当前开发 DSH 入口缺少 `dsh-web/lib/typert.host.js`，最初 ACP initialize 返回 EOF，未发生模型调用。最终样本通过测试专用的 `TEAMX_WORK_ACCEPTANCE_DSH` 指向已打包的 **DSH 0.2.2-rc.1**，入口 SHA-256 为 `b6640801a5a65aae9f53ca21bcce3b2ea28bd9e9554c939c1ff7c4448d91fa18`。原配置的声明工件仍为 0.2.1-alpha.1，不能把声明值当成实际运行版本；未修改原配置或 DSH 源码。正式采用必须固定并核对实际 DSH 工件和 Session 合同。
4. 真实模型使用隔离驱动绑定恢复执行；自动调度／跨进程故障由工程及真实 DSH＋受控上游另证。没有把两者合称为“真实模型自身经历了故障并自动恢复”。本批没有 Linux/SRT 实例、实际业务平台副作用或日常服务采用证据。

## 成本

W1a 的读取／终态基线继续作为提交次数对照：

| 分段 | 原路径 owner／快照 | 跟踪路径 owner／快照 |
| --- | ---: | ---: |
| Room 单条正式页，含框架确认 | 23／8 | 25／9 |
| 私有单条正式页，含框架确认 | 25／9 | 27／10 |
| 终态，含 Seal | 1／2 | 1／4 |

每页新增一次恢复引用保存，重复引用不写盘；终态在原 owner 操作内保存证明并关闭。`MetadataDoesNotRefreshInputProjection` 对真实保存树和投影指针断言：同页重复无持久写入或输入投影重建；有限重试授权只改 `continuation.json` 及工作小投影。

本批扩展采样包括建根／running checkpoint／Begin、正式页与框架确认、终态／Closure；不含模型网络调用与 Session 进程启动。计数是成功原子替换，不是 fsync 次数。夹具已经有原执行，因此准备段包含原执行的正常衔接成本，不能与 W1a 仅页／终态的数字直接相减。

| 路径 | 维护竞争 | 总耗时 p50／p95（ms） | 成功快照替换 | owner 操作（最后一份样本） |
| --- | --- | ---: | ---: | ---: |
| Room 单页 | 无／有 | 379.6／492.9；420.7／614.1 | 均 17 | 29／64 |
| 私有单页 | 无／有 | 360.5／412.5；415.2／462.2 | 均 17 | 31／66 |
| 私有三页 | 无／有 | 779.8／1126.2；1033.2／1216.6 | 均 37 | 85／176 |
| 共享单页 | 无／有 | 275.8／308.4；315.8／566.8 | 均 22 | 成员 24／42，共享 6／37 |

单页 Room／私有成功快照编码总量约 19 KiB，共享约 47 KiB（包含原共享 owner 提交）；不是新增恢复元数据本身的大小。维护场景 owner 操作数包含维护请求，因此不与空闲数相减解释为续办开销。Room／私有 owner 排队探针 p95 为 0.021–0.140 ms，Store 锁探针在微秒采样精度下为 0 ms；不表示所有锁都无竞争。并发维护没有增加这些样本的成功快照数量，没有观察到输入请求饥饿或工作元数据引发全量输入刷新。没有设置一个无法由既有数据支撑的部署延迟承诺。

本机实测分位与维护竞争明细保存在 `.local/work-continuation-w4/cost-final.json` 和 `cost-shared.json`。Room／私有各组合 16 个隔离目录，共享各组合 12 个。毫秒级 owner 排队和 Store 锁等待采用独立只读探针，不冒充每个内部临界区的全量追踪。采样期间存在其他测试／编译负载，延迟不是部署吞吐基准；稳定的快照计数用于判断维护是否制造额外写入。

## 复验与证据位置

工程：

```sh
go test -race -tags=integration ./internal/room \
  -run '^Test(WorkContinuation|History|DSHRecovery|MemberAgent|UnifiedDSH|UserStop|SessionRecovery|AutomaticRotation|Rotation|Calendar|RoomInput|SharedInboxConsumedMemberRelease|InputReceipt|InputCalls|InputMCP|InputNormal|UnifiedCLI|StopReasonsAndFaults)' \
  -count=1 -timeout=4m
go test ./internal/inputstream ./internal/agent/dsh ./internal/calendar -count=1 -timeout=4m
node --test internal/web/tests/web_app_test.mjs
```

成本另行启用；报告文件可覆盖，临时 Room 不复用日常数据：

```sh
TEAMX_WORK_COST=1 \
TEAMX_WORK_COST_REPORT="$PWD/.local/work-continuation-w4/cost-final.json" \
TEAMX_WORK_COST_SHARED_REPORT="$PWD/.local/work-continuation-w4/cost-shared.json" \
go test -tags=integration ./internal/room \
  -run '^TestWorkContinuation(NormalPathCost|SharedPathCost)$' -count=1 -timeout=4m -v
```

真实模型、运行时和浏览器采用独立 opt-in，`TEAMX_DSH_OUTPUT` 必须是尚不存在的绝对目录。W2 已记录七个旧平台 e2e 文件的编译限制；本批仍用同一只影响测试选择的本地 overlay，未从生产程序排除代码。可复用 W2 的 overlay 生成方式，不能将这些被排除测试计为通过。

```sh
# 基础变量：配置只读取当前模型／凭据，不修改原配置。
export TEAMX_INPUT_COMPARISON_CONFIG="$PWD/.teamx/config.toml"
# 开发 DSH 检出不完整时，可指定一份已打包入口的绝对路径。
export TEAMX_WORK_ACCEPTANCE_DSH=/absolute/path/to/runtime/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js

TEAMX_WORK_TASKS_REAL=1 TEAMX_DSH_OUTPUT=/absolute/fresh/model-output \
go test -race -overlay=.local/work-continuation-w2-build/overlay.json -tags=e2e ./internal/room \
  -run '^TestWorkContinuationRealAgentTasks$' -count=1 -timeout=12m -v

TEAMX_WORK_CONTEXT_REAL=1 TEAMX_DSH_OUTPUT=/absolute/fresh/context-output \
go test -race -overlay=.local/work-continuation-w2-build/overlay.json -tags=e2e ./internal/room \
  -run '^TestWorkContinuationRealAgentContext$' -count=1 -timeout=6m -v

TEAMX_WORK_RUNTIME_REAL=1 TEAMX_DSH_OUTPUT=/absolute/fresh/runtime-output \
go test -race -overlay=.local/work-continuation-w2-build/overlay.json -tags=e2e ./internal/room \
  -run '^TestWorkContinuationRealRuntimeFailure$' -count=1 -timeout=12m -v

TEAMX_WORK_BROWSER=1 TEAMX_DSH_OUTPUT=/absolute/fresh/browser-output \
NODE_PATH="$PWD/packaging/verifier/node_modules" \
go test -race -overlay=.local/work-continuation-w2-build/overlay.json -tags=e2e ./internal/room \
  -run '^TestWorkContinuationBrowser$' -count=1 -timeout=3m -v
```

最终源码清单摘要为 `7e318c82a9f3f3efb60b63727b33eac2a82d13761e6c33b8ea85b29693e85b48`，二进制 SHA-256 为 `a47f1aed5a08bfd4e554c067958378885d681885e14b38075c6296b417c8d53d`。清单覆盖 `agent/`、`internal/`、`cmd/`、go.mod／go.sum 的实际文件，包含测试文件；文档不进入该摘要。

原始调用、Prompt、私有诊断、浏览器截图及报告仅在 `.local/`。不提交模型凭据、真实账号或本机服务数据。

## 采用与回退

采用窗口应使用最终源码对应的构建及确定的 DSH 工件，不能只根据工作区 HEAD。先完成候选安装环境的预检、备份和隔离验证；Linux 保留现有服务，在隔离实例验证该次实际组合。模型配置或工具合同变化需要换代时，沿原 Session 安全轮换，不强行恢复不兼容 Session。

旧无 WorkID 回合不补造历史工作，新增保证仅覆盖新跟踪输入；原升级路径和失败诊断继续保留。未关闭记录必须由理解该格式的二进制结清／准确停止后才能换回旧二进制。回退数据不会撤销任何远端效果；未知动作仍查询原 ID，不能重发。

实际切换还需用户明确采用窗口。本批只形成候选证据和采用结论，不自动授权修改日常服务。
