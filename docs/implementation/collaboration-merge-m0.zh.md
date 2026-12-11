# M0：协作 Review 事实与下一步基础

日期：2026-12-11。对应[子任务合入方式与评审交互方案](../COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)的 M0。本阶段核心功能已全部实施并通过阶段验收；扩大 Room race 回归已在固定候选整组补验通过，历史失败与边界单列如下。本阶段保持现有严格评审链路；不实现自动合入依据、启动选项、自动驱动或人工操作卡片。

## 实现

- `codeapi.ReviewObservation` 增加有界 `gates`：`code`、`state`（waiting／failed／unknown）与可选平台公开批准者引用。多个门禁可同时存在；适配层不选择 TeamX 的 Lead、人类或操作员。旧 `MergeAllowed` 和 `BlockReason` 仍保留。
- Scion 在原 `review show`／`branch ls` 只读路径解析草稿、必需检查、候选排队和批准缺额。检查只按 `readiness.missing` 中的必需 context 分类，非必需检查失败不自行变成门禁。`scion/review` 缺失只有结合明确的 `policy_status.min_approvals`／`independent_approvals` 缺额才报告 `native_approval_required`。
- `ready=false`、`approved=false`、缺 readiness／ready、未提供检查状态、无法解释的规则和未知候选状态保留 unknown。候选 rejected 本身不冒充检查失败。未从原生文本、`land_by`、owner confirmations 或 TeamX 身份猜测批准者；固定协议没有提供 eligible approver 引用，故实际 Scion 观察不填批准者。
- 协作核心新增只读 `Execution.CodeReviewNext`，由进度与 execution guidance 共同消费。有效独立作者验收、当前匹配且新鲜的原生放行、作者结清和原目标授权齐备后，下一步为 Lead 调用既有 `merge`；只有明确缺少原子目标保护时保留 `managed_merge_unavailable`。事实不足／陈旧需补充只读观察，缺最终授权走原用户授权，已有匹配目标授权继续复用。
- 原生门禁不满足时分别提示等待检查、正式返工、草稿处理或等待有权平台账号批准。停止／暂停、未知原写入、原 merge／transition／finish 回执保持优先；关闭新任务派发不阻止已授权严格流程收尾。合入后仍要求准确结果独立验收，再走原完成与物理结清。
- 同步既有看板的原因／动作文字、CLI help、Agent guide、Scion managed-code 指导和 usage 说明。没有新增卡片、持久通知或审批状态。

M0 的持久变化仅为已有原生观察附加诊断事实：旧记录缺 `gates` 时按原 `MergeAllowed`／`BlockReason` 安全读取，未知旧原因不解释成人工审批；没有变更动作准入语义或给旧记录增加写权限。`cloneExecution`／公共 view 继续使用原深拷贝与容量路径，测试确认 gate／批准者切片不会反向修改原记录。本阶段未升级持久格式；M1a 的策略和外层格式工作独立负责。

## 协议依据与验证边界

本轮只读核对仓库私有留存的官方固定源码 `c1af3615f334d232774c0e9e45cd5004da2aef39a813ca68a9f074b763f605433d`：`client/cli/src/cmd/review.rs` 的 `ReviewDetailOut`、`ReadinessOut`、`ReviewPolicyStatusOut`、`CandidateVerificationOut`，以及 `checks.rs` 的状态结构。该源码是既有固定 `scn 0.1.33` 受限组合的协议依据，组合详情仍见[P3.8a](scion-collaboration-code-retained-claim-p38a.zh.md)。

新增协议夹具通过公开 Scion adapter `Read` 校验映射、多个并存原因、缺字段、未知枚举、重复检查、无写入及公开输出不泄露原生诊断。它们不是本轮真实 Hub 读写或真实批准验收；未现场核对公共 Hub 或截图实例。组件测试不替代 M4 的真实模型、平台、浏览器和重启旅程。

已完成的验证：

| 检查 | 结果／日志 |
| --- | --- |
| M0 核心 next／进度、Scion 协议映射 race | 通过；`/tmp/teamx-merge-m0-final-next-race.log` |
| 目标输入变化使旧验收失效、控制与原请求优先级 race | 通过；`/tmp/teamx-merge-m0-target-input-race.log` |
| Scion 最终门禁补充矩阵 race | 通过；`/tmp/teamx-merge-m0-native-final-race.log` |
| Room execution guidance（含原身份、CLI 投影、只读和控制） | 通过；`/tmp/teamx-merge-m0-guidance-final.log` |
| codeapi、Scion 应用／原生适配、platforms、architecture 全包 race | 通过；`/tmp/teamx-merge-m0-core-race.log` 中对应包结论 |
| Web 测试 | 1222 项通过；`/tmp/teamx-merge-m0-web-tests.log` |
| 核心 collaboration 最终全包 race | 通过，566.225s；`/tmp/teamx-merge-m0-core-final-race.log` |
| 现有完整严格 Git 闭环 race（complete／compact） | 通过，18.074s；`/tmp/teamx-merge-m0-strict-workflow-race.log` |
| Room execution guidance race | 通过，35.614s；`/tmp/teamx-merge-m0-guidance-race.log` |
| Room 扩大回归（初次） | 历史未完成：旧版本夹具失败，累计 12 分钟触发预算上限；`/tmp/teamx-merge-m0-room-race.log` |
| Room 版本夹具与预算中断处定向 race 复验 | 两项通过，5.592s；`/tmp/teamx-merge-m0-room-recheck-race.log` |
| Room 扩大回归（固定候选最终整组） | 通过，1016.887s；185 个顶层用例全部有结果：177 通过、8 个原有 opt-in 浏览器用例跳过、0 失败；计入子用例共 413 通过、8 跳过；`/tmp/teamx-merge-m0-room-isolated-final.jsonl`、`/tmp/teamx-merge-m0-room-isolated-summary.json` |

复验命令：

```sh
go test -race ./internal/app/collaboration -count=1 -timeout=10m
go test -race ./internal/app/collaboration/codeapi ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/app/platforms ./internal/architecture -count=1 -timeout=10m
go test -race ./internal/room -run '^TestCollaborationExecutionGuidance' -count=1 -timeout=3m
go test -race ./internal/room -run '^(TestCodeAssemblyConfigVersionAndLegacyIsolation|TestCollaborationRepositoryPreflightNativeCancellationSettlesCall)$' -count=1 -timeout=3m
node --test internal/web/tests/*_test.mjs
```

初次扩大 Room 命令使用 `-timeout=12m`，未完成的原日志保留；最后在固定候选中保持原测试选择，仅将总时限调整为 30 分钟并增加逐项 JSON 记录，已整组通过。该结论不代表全仓测试或 M4 真实综合验收通过。

## 扩大 Room 最终补验与固定候选

日期：2026-12-11。本次补验没有新增 M0 业务功能或降低断言。上一轮版本兼容夹具已由对应阶段补齐；12 分钟总时限不足以跑完本机整组，最终实际耗时 1016.887 秒。

测试开始后，原工作区同时推进 M1b／M2a。列举用例时曾观察到进行中的 `CodeActionBasis` 未定义错误，因此停止该次共享工作区回归，保留 `/tmp/teamx-merge-m0-room-expanded-final.jsonl` 与 `/tmp/teamx-merge-m0-room-expanded-test-list.txt`，不将它们计为验收通过。

最终使用独立 detached worktree `/private/tmp/teamx-merge-m0-room-acceptance-20261211`，基于 `e273167` 装配补验启动时的源码快照。1785 个相关文件均按启动时 SHA-256 逐项还原并校验；正在变化的 M1b／M2a 修改未混入候选，也未回写或覆盖原工作区。快照包含启动时已有的 M0、M1a 和查看入口等相关代码，本结论不为后续阶段新增功能提供验收。

```sh
cd /private/tmp/teamx-merge-m0-room-acceptance-20261211
go test -race -json ./internal/room -run '^(Test(Code|Collaboration|Scion)|TestUsageSkill)' -count=1 -timeout=30m
```

最终 package 结果为 pass，退出码 0。185 个顶层用例全部覆盖，没有缺失；之前失败的 `TestCodeAssemblyConfigVersionAndLegacyIsolation` 与预算中断处的 `TestCollaborationRepositoryPreflightNativeCancellationSettlesCall` 均在整组中通过。测试后再次校验 1785 个文件，内容无变化。

8 个跳过项全部是原有显式 opt-in 浏览器验收：`TestCollaborationCodeUIBrowser`、`TestCollaborationReviewDisplayBrowser`、`TestCollaborationStartupCardBrowser`、`TestCollaborationUIMultiBrowser`、`TestCollaborationUIRefinementBrowser`、`TestCollaborationUISidebarBrowser`、`TestCollaborationUIBrowser`、`TestCollaborationUITopologyBrowser`。没有新增跳过或排除条件；本次不据此宣称这些浏览器旅程已通过。

本地证据：逐项结果 `/tmp/teamx-merge-m0-room-isolated-final.jsonl`，汇总 `/tmp/teamx-merge-m0-room-isolated-summary.json`，完整用例名单 `/tmp/teamx-merge-m0-room-isolated-test-list.txt`，源码校验清单 `/tmp/teamx-merge-m0-room-expanded-source.json`，覆盖快照 `/tmp/teamx-merge-m0-room-expanded-source.zip`（SHA-256 `cb15d3f5a20dfc010a912efbec305da42e4bcccf98c47501a1717ab421bd53f3`）。源码、日志和快照不纳入版本控制。

M0 的原生门禁事实、unknown 保真、严格 next／guidance、控制及原请求优先级、已有授权复用和严格 Git 闭环均已完成并通过阶段验收，扩大 Room 整组回归已补齐。M4 的真实模型／平台／浏览器／重启旅程仍按原阶段要求执行；本轮没有更新 Mac 或 Linux 日常服务。

## 失败记录与运行构建

首次 Room guidance 定向回归在共用策略夹具尚未与同时进行的 M1a 版本变更同步时，`TestCollaborationExecutionGuidanceAuthorConclusionIsNotFinish` 返回 `code_capability_unsupported: code_policy_invalid`。原日志 `/tmp/teamx-merge-m0-guidance.log` 保留；同样，在策略夹具同步前编译的首次全包核心 race 中，代码 Runner 夹具在入口返回 `task_request_invalid`，原日志 `/tmp/teamx-merge-m0-core-race.log` 保留。后续以更新后的同一工作区重新运行，不据此放宽策略校验。

扩大 Room race 编译时，`TestCodeAssemblyConfigVersionAndLegacyIsolation` 的旧夹具尚未同步新策略输入的 `delivery_mode`，返回 `invalid snapshot`；当前夹具已由对应阶段补齐。随后整组累计 12 分钟触发测试预算上限，正在运行的 `TestCollaborationRepositoryPreflightNativeCancellationSettlesCall` 才运行 2 秒，不能据此认定该用例自身超时或死锁。原日志 `/tmp/teamx-merge-m0-room-race.log` 保留，当时定向复验这两个用例，race 均通过（5.592s），当时不据此宣称整组完成；后续固定候选整组补验的通过结果见上节。

首次 Web 命令误用 `*.mjs`，包括独立夹具／浏览器驱动，已停止该调用及其子进程；不计为通过。改为仓库测试文件 `*_test.mjs` 后，1222 项通过，日志 `/tmp/teamx-merge-m0-web-tests.log`。

工作基于已有混合工作区增量完成；M1a 和查看入口等其他并行改动不算本阶段交付。Mac、Linux 日常服务均未由本轮构建、部署或重启，尚未因 M0 采用新构建。
