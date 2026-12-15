# Collaboration 后端流程与 Agent 协议收敛方案

日期：2026-12-12。状态：**P0、P1a、P2、P1b、P3a.0、P3a.1、P3a.2、P3r 和 P3n 已完成，P3v 扩展联合验收已通过**。P0 固定基线为 HEAD `1cb30c54a5c930ed6ba877e58af9430f545b39fd` 加实际工作区文件；人工提醒、原合入只读观察及相关指引已进入该提交。3,322 个文件、实际 diff、消费者、Instructions 与历史真实轨迹见 [P0 短基线记录](implementation/collaboration-flow-simplification-p0.zh.md)；交付边界、锁／回执合同与定向验收见 [P1a 实施记录](implementation/collaboration-flow-simplification-p1a.zh.md)；一次提交交付、真实模型与隔离 Hub 验收见 [P2 实施记录](implementation/collaboration-flow-simplification-p2.zh.md)。后续实施前重新核对差异，不覆盖并行修改。

首批结束后按用户指令单独实施 P1b，见 [P1b 实施记录](implementation/collaboration-flow-simplification-p1b.zh.md)。[P3a.0 实施记录](implementation/collaboration-flow-simplification-p3a0.zh.md)列出责任、回执与快照样例。[P3a.1 实施记录](implementation/collaboration-flow-simplification-p3a1.zh.md)说明服务交接和检查复用。[P3a.2 实施记录](implementation/collaboration-flow-simplification-p3a2.zh.md)说明结果验收、原生完成与本地结清。[P3r 实施记录](implementation/collaboration-flow-simplification-p3r.zh.md)说明重启恢复、写入结果核对和阻塞提醒。[P3n 实施记录](implementation/collaboration-flow-simplification-p3n.zh.md)说明下一步指引、证据引用与按需唤醒。[P3v 实施记录](implementation/collaboration-flow-simplification-p3v.zh.md)列出新建代码协作的版本切换与隔离验收结果。旧协作未迁移，日常服务未切换。现有架构入口见 [Collaboration 架构与流程](collaboration-architecture.zh.md)。

## 1. 推荐结论与实施主线

目标是让后端大流程本身清晰、步骤可控，小机制在步骤内部组合；Agent 使用对应的业务操作。保留准确版本、独立验证、人类授权、未知结果核对与物理结清，减少跨层编排、重复参数及提示词中的流程补丁。

**已完成**　P0 → P1a → P2（首批验收）→ P1b（单独验收）→ P3a.0（内部合同）→ P3a.1（自动交接）→ P3a.2（自动收尾）→ P3r（原操作恢复）→ P3n（指引与按需唤醒）→ P3v（扩展联合验收）。

**[P6v 定向联合验收](implementation/collaboration-flow-simplification-p6v.zh.md)已完成，按 §10.4 停止。** checkpoint 可一次纠正，两次 Lead 合入后均直接验证回执中的结果。整体查询和成本收益尚未证明。Lead 的 DSH 工具隔离（讨论中的 P6a）已单独提交于 `5ed6464`，不重复实施。具体范围和验收见 [§10](#10-p6-agent-执行效率优化)。

```text
P3v 之后的 P6 实施顺序
  ├─ P6b    checkpoint 字段纠错与最小示例（已完成）
  ├─ P6c.1  Agent 默认返回与查询帮助（已通过定向验收）
  ├─ P6c.2  正式输入携带当前动作和必要引用（已完成）
  └─ P6d    三个显式合入案例与回归测试（已完成）
P6c.1 与 P6c.2 汇合 → P6d 三例复测（已完成）
P6b、P6c、P6d 汇合 → P6v 定向联合验收（已完成） → 停止
```

**单人顺序**　P6b → P6c.1 → P6c.2 → P6d → P6v。人手有限时优先让 P6b 和 P6c 并行。P6d 只要求验证三个案例，保留显式 merge 和准确引用。P3b、P4、P5 仍按 §7 的实际证据另行决定。

| 阶段 | 产出 | 相对投入／收益 | 依赖与停止点 |
| --- | --- | --- | --- |
| P0 短基线 | 固定当前流程、权限、失败轨迹和比较口径 | 小／必要 | 不建设新观测平台，不重跑广泛矩阵 |
| P1a 交付步骤边界 | 整理原 publish／review／delivery 的调用、准入、回执和 I/O 边界 | 小到中／直接支撑 P2 | 依赖 P0；不整理全流程、不改格式和对外行为，独立出口见 §4.1 |
| P2 提交交付 | worker 一次业务意图，后端组合 publish／review／delivery，简化工具与指引 | 中／高，后端与 Agent 同时收益 | 仅依赖 P0＋P1a；首批完整出口，不依赖 P1b／P3a |
| P1b 其余推进归位 | Runner 内显式主线，宿主只调度；收敛自动／评审／收尾分派 | 中／高，主要改善后端可维护性 | P1a 后可独立进行；推荐 P2 取得收益后再做，独立出口见 §4.2 |
| P3a 服务交接与收尾 | 分离技术结论与执行者，复用有效证据，减少两次 Lead finish | 中／高 | P1b 后先定 P3a.0，再依次做交接与收尾 |
| P3r 原操作恢复 | 可恢复中断有明确责任方，无法确认的写入不重放 | 中／高 | P3a.0 后开始，逐步接入交接与收尾，见 §6.4 |
| P3n 指引与按需唤醒 | Agent 直接获得当前对象和动作，减少空转与漏唤醒 | 中低／高 | P3a.0 后开始，真实操作接通后验收，见 §6.5 |
| P3v 扩展联合验收 | 三线联调、真实代表旅程、恢复与收益评估 | 中／必要 | P3a.2、P3r、P3n 全部完成后进入，通过后停止，见 §9.3 |
| P6b checkpoint 纠错 | 无版本时能正确报进度，错误能一次定位 | 小／高 | 独立实施和验收 |
| P6c 当前动作与引用 | 精简 Agent 默认结果，减少为拼装一次请求反复读取 | 中／高 | 默认返回与正式输入可并行，按同一快照联调 |
| P6d 显式合入 | 减少用错结论、冲突后盲重试和过早合入 | 小／按复现结果投入 | 案例先行，P6c 后决定是否调整指引和诊断 |
| P6v 定向联合验收 | 对照真实工具轨迹，确认查询减少且证据、授权与恢复完整 | 中／必要 | 样例可提前准备，最终验收使用同一候选 |
| P3b 评审通过后自动合入 | 严格模式也按冻结授权由服务合入 | 中高／中，扩大服务写入责任 | 可后置；主线保留 Lead 明确 merge 意图 |
| P4 状态结构整理 | 减少 blocked／恢复阶段及重复维护判断 | 高／条件性收益 | 仅在主线仍有实际跨阶段故障时做 |
| P5 合并双重作者结论 | 评估 ready_for_review 与 accepted 是否可只提交一次 | 高／收益未证 | 涉及独立验证时点和失效规则，不作为主线前置 |

以上是相对排序，不承诺工时或节省比例。P1a 必须整理真实交付边界并复用原路径；P1b 必须有旧决策路径删除；P2／P3a 必须有正常 Agent 操作减少。只有增加门面函数而未减少实际编排，不算收敛完成。

### 1.1 P6 并行分工与汇合条件

| 工作 | 独立修改范围 | 汇合条件 |
| --- | --- | --- |
| P6b | Runner.Progress、checkpoint 独立帮助和诊断测试 | 可先交付，不等 P6c／P6d |
| P6c.1 | Agent CLI 投影、status／overview 帮助和返回测试 | 负责共享字段及 CLI 帮助入口，接收其他线的必要文案 |
| P6c.2 | 首次交付与后续 Room 正式输入、补发及去重测试 | 直接用现有 Progress.next 和交付事实，不等待 P6c.1 的输出格式 |
| P6d | 独立合入测试、merge 专用帮助及必要的拒绝诊断 | 用 P6c 前后相同样例复测。投影问题交 P6c.1，输入问题交 P6c.2 |
| P6v | 可从第一天整理脱敏样例和对照统计 | 确定性测试可分线跑，真实对照等汇合后再跑 |

各线直接复用 P3n 的动作和引用，见 §10.2。共享角色、agent-guide 和 managed-code 由 P6c.1 在汇合时统一核对，保留另线的 Lead 工具隔离修改。无需先建公共框架或等待 P6a 的完整旅程。

### 1.2 P3 已完成批次的并行分工

| 时点 | 可以并行 | 必须等什么 |
| --- | --- | --- |
| P3a.0 期间 | 复用 P0 轨迹准备对照，复现旧 strict 的 planned 中断、候选变化，准备通知测试 | 新行为以 P3a.0 确认的版本、责任、动作及回执样例为准 |
| P3a.0 完成 | 核心线做 P3a.1，P3r 用旧回执和故障夹具验证恢复，P3n 用固定快照验证进度、指引和通知 | 交接与收尾共用执行身份和原 finish 路径，推荐串行修改 |
| P3a.1 完成 | 核心线做 P3a.2，另两线接通交接中断恢复和 Lead 下一次唤醒 | 收尾真实回执与完成通知等 P3a.2 |
| P3v 三线汇合后 | 在隔离资源上并行跑 auto 与 lead_review 旅程 | 先验证新旧格式、控制、恢复与消费者一致性，两条旅程使用同一冻结构建 |

核心线统一维护 `code_basis`、`code_next`、`code_advance`、transition／completion 写入及格式。P3r 先做恢复入口与故障测试，P3n 负责投影、Room 通知和 Agent 消费者。共享决策的变更汇回核心线，避免分别实现同一规则。P3a.0—.2 是内部实施步骤，三线联调通过前不对新协作启用半套流程。

P3a.1、P3r、P3n 的起点见 [P3a.0 可复用样例](implementation/collaboration-flow-simplification-p3a0.zh.md#可复用样例)。

## 2. 实现基础与调整范围

### 2.1 已有能力与实际缺口

| 当前入口 | 已有能力 | 本方案调整 |
| --- | --- | --- |
| [`code_advance.go`](../internal/app/collaboration/code_advance.go)、[`code_next.go`](../internal/app/collaboration/code_next.go) | 普通 auto 子任务由后台推进；分类 native gates；准确下一责任方 | 收敛单项业务推进结构，复用这些判断，不再建设独立全阶段 guidance 引擎 |
| [`collaboration_dispatch.go`](../internal/room/collaboration_dispatch.go) | 已统一通过 AdvanceCode 调度单项推进 | 保留 Room 级任务图和公平预算 |
| [`code_publication.go`](../internal/app/collaboration/code_publication.go)、[`code_review.go`](../internal/app/collaboration/code_review.go)、[`code_inputs.go`](../internal/app/collaboration/code_inputs.go) | 保存原发布／Review 意图，准确版本及引用恢复 | P2 已组合为 submit_delivery，继续复用原生操作回执 |
| [`code_transition.go`](../internal/app/collaboration/code_transition.go)、[`code_completion.go`](../internal/app/collaboration/code_completion.go) | 作者交接、原责任保留、安全完成及物理结清 | 从默认 Lead 工具编排中移走机械 submit／完成，保留底层协议 |
| [`acceptance_inputs.go`](../internal/app/collaboration/acceptance_inputs.go)、[`collaboration_agent_view.go`](../internal/room/collaboration_agent_view.go) | subject 短引用、当前独立执行者恢复、当前／未决记录保留 | 直接复用；首批不再省略更多验收字段、不改证据合同 |
| [`task_progress.go`](../internal/app/collaboration/task_progress.go)、[`collaboration_execution_guidance.go`](../internal/room/collaboration_execution_guidance.go) | Progress 与局部说明均为投影 | 投影解释原业务事实；不把 Progress、UI 文案或 guidance 当执行准入 |
| [`collaboration_operations.go`](../internal/room/collaboration_operations.go)、[`collaboration_attention.go`](../internal/room/collaboration_attention.go) | 当前工作区已有原合入只读观察、Lead 沟通及有界兜底 | 保留并接入主线；不得退回“所有 unknown 立即提醒人”或重建通知账本 |

后端已有合理的平台解耦和原操作回执。主要问题是业务推进、维护、控制和结果解释交叉分布，局部机制经常需要理解整条执行链；Agent 又承担了其中一些机械串联。Scion 是底层复杂度来源之一，TeamX 的流程组织也需要收敛。

当前 Scion retained-claim 的 enter_review／resume_editing 主要维护 TeamX 私有责任阶段，并非一定要由模型发起一条原生 submission，见 [`code_authority.go`](../internal/app/builtinplatforms/scion/code_authority.go)。但这不意味着可以删除执行权、准确 Review 绑定或作者结清。

### 2.2 证据与边界

[此前定向补验收](implementation/agent-cognitive-load-reduction-p4-followup.zh.md)保留了错误 Assignment、结束后新 finish、额外探索与验收缺项等真实失败；候选完整门禁 14/18，不能当作统计成功率或当前构建的结论。[旧完整旅程](implementation/collaboration-scion-agent-simplification-s4.zh.md)有发布／Review／交付、多个验收与收尾调用，适合作为行为归因材料，不构成配对成本对照。

此前方案已实施的短引用、局部诊断、历史压缩与提示词去重均保留。本方案继续处理后端流程边界；不重复宣称上述能力尚待建设，也不以增加提示词作为主要解决方式。

## 3. 目标结构：两级流程与步骤内机制

```text
Room 级：核对冻结任务图 → 派发就绪任务 → 等待依赖完成 → 最终集成 → 范围收尾

Assignment 级：准备 → 执行 → 提交交付 → 评审 → 合入 → 验证结果 → 收尾
                         ↑          │
                         └── 返工 ──┘

每一步内部：校验当前意图／权限 → 保存原操作 → 调用平台或运行时
            → 保存回执 → 确认该步完成；未决结果留在原步骤核对
```

这些是业务组织边界，**首批不新增一份持久 WorkflowPhase**。完成事实继续来自 Execution、原 publication／Review／transition／merge／completion／finish 回执。已有 Phase、控制和失败字段先保留，避免为主流程整理强制迁移所有状态。

| 步骤 | 输入及完成条件 | 组合的内部能力 |
| --- | --- | --- |
| 准备 | 冻结 Assignment、依赖与基线；取得有效责任、合法工作副本，任务输入准确交付 | Authority、Workspace、任务事实、正式输入；当前准备 owner 保留 |
| 执行 | worker 按范围工作；有明确交付意图后进入提交 | 原 MemberAgent／Session、检查点、工具准入，不另建执行器 |
| 提交交付 | 指定不可变 commit 和真实报告；原发布、原 Review 与正式 delivery 均确认 | publish、review create/update、delivery 校验及原回执 |
| 评审 | 已有交付及模式要求的有效结论；返工显式开启原责任 | 独立检查、未验项处理、作者交接、request_changes |
| 合入 | 获准的准确候选、目标、用户授权和 native gates；原 merge 结果确认 | 原 MergeCoordinator、账号 Call、平台合入及原请求观察 |
| 验证结果 | auto 普通子任务取得准确结果／包含事实；严格／最终任务取得独立结果结论 | 原结果检查与 Acceptance，不能互相冒充 |
| 收尾 | 原生完成确认、本地责任及输入／Session／工具结清，随后归档 | 原 Authority.Complete、FinishReceipt、Settle、成员退役 |

`auto` 和 `lead_review` 共用业务骨架，策略只决定所需证据、执行责任方及允许的推进方式。最终集成始终保留独立验证和最终目标授权。原 `task_branch/non_code` 继续原流程；首批不强制将其塞入代码闭环。

### 3.1 职责归位

- **Room dispatcher：** 刷新任务图、挑选就绪任务、维护容量、唤醒各 Runner、处理确认后的归档；不自行串 publication／Review／merge。
- **Runner：** 单项业务步骤的推进 owner，调用原步骤实现；保存的用户／技术意图决定可推进范围。HTTP 只接纳意图并唤醒原 owner，读请求无业务推进副作用。
- **步骤实现：** 准入、准确目标、外部调用、原回执和该步骤恢复；不能顺带推进下一个未授权业务步骤。
- **平台适配器：** scn 命令、原生版本／fencing／token／续租／门禁映射，不拥有 Room 调度或 Agent 指引。
- **运行时与输入 owner：** MemberAgent、WorkContinuation、Session、工具和正式输入结清；Collaboration 只通过既有宿主能力协调。
- **投影：** 使用原事实解释进度和待办；保留现有可见性及当前／未决记录，不重新计算并执行写入许可。

“单一推进 owner”是业务责任约束，不要求把所有维护变成同一个 goroutine。续租、来源观察与业务推进仍可有各自预算，但修改同一执行时遵守原锁、控制代次和在途 I/O 槽；不增加全局调度器。

## 4. P1 拆分：P1a 先支撑交付，P1b 后整理其余主线

### 4.1 P1a：交付步骤边界，首批必做

**输入：** P0 固定的当前调用链、相关 diff、原操作与恢复合同。**目标：** 使后续 P2 能在原 Runner 内组合交付，不再通过外层 CLI／HTTP 或复制底层准入实现。

限定工作项：

1. 梳理 `PublishCommit/Publish → Review → DeliverReferences/DeliverRevision` 三项操作的接纳、回执比较、实际 I/O 和结果保存边界；已有方法可安全复用时直接保留，仅提取确有需要的包内函数。
2. 明确每个方法的锁约定、原 I/O 槽占用、保存前后失败含义、原 ID／revision 比较及准确 publication／Review 绑定。消除本次提取涉及的重复实现，原入口与后续组合入口共用同一底层路径。
3. 在原 dispatcher／Runner 调用关系中明确 P2 交付步骤的唯一接入点和预算；P1a 不新增空的全流程 planner、持久 submission、工具或新后台写入。后台组合及其唤醒在 P2 实现。
4. 运行原发布／Review／交付和受影响控制／恢复测试，核对提取后的原命令行为等价；只有真实边界未被覆盖时补必要测试。

主要文件限定为 `code_inputs.go`、`code_publication.go`、`code_review.go`、`code_delivery.go`、`acceptance.go` 中的 delivery 路径；必要时触及 `execution.go` 和 Room 的原调用／调度接缝。默认不改 Lead acceptance 规则、`CodeReviewNext` 全部阶段、自动合入、transition／completion 协议、持久格式、角色快照或 Session 恢复策略。

**P1a 独立出口：** 三项原操作各有可复用且职责明确的执行边界；组合调用不会递归加锁、复制准入、选择 latest 或覆盖原请求；原工具／回执／控制行为保持。交付步骤以外尚有分散编排不阻塞该出口。P1a 单独结束不宣称模型调用减少，也不宣称全流程已统一。

### 4.2 P1b：其余推进归位，首批后再做

P1b 承接 P1a 的边界，整理自动子任务、评审观察、交接、合入及收尾的单项步骤分派。P2 可以先独立完成；P1b 不得要求反过来重写 P2 的原交付回执或新建第二个提交 owner。

在现有 collaboration 包内组织明确的代码流程入口，例如 `AdvanceCode`，以及少量命名步骤函数；名字可随代码惯例调整。保持 Go 显式控制流，不引入注册式 step 列表、DSL、插件化 workflow engine 或通用 saga 框架。

建议职责顺序：

1. 读取本执行快照和已冻结策略，优先识别 stop／pause、未决原操作和已结束责任。
2. 原操作需要核对时，指向所属步骤和原恢复 owner；只有当前已有授权的只读观察可自动执行。
3. 依据已保存事实定位当前步骤和下一责任方；没有新证据或本步条件不足则等待。
4. 在原业务 I/O 预算内至多发起一个有外部副作用的子操作，沿原入口重新准入并保存回执；纯本地解释可一并完成。
5. 事实变化后唤醒原 dispatcher；不得忙等、循环调用所有后续步骤或因响应丢失重新分配 ID。

复用并整理 `CodeReviewNext` 与现有 basis／candidate 判断，形成少量 **包内、非持久** 的步骤判断。若决策需要额外结构，只含本步、责任方、原引用和等待原因，不携带可绕过准入的执行 payload。下一步说明与执行仍分别承担“解释”和“实际校验”的责任，不能删掉写入边界的重验。

将原 `AdvanceAutomatic` 的步骤分派搬入该结构，使 dispatcher 不再按 auto／strict 分别理解单项流程。P1b 中 strict 路径仍只观察或等待原 Lead 操作，不提前实施 P3a 的新增后台写入。已实施的 P2 交付步骤接入同一推进路径。

需要实际收敛的代码：原自动步骤 switch、宿主内重复的模式／步骤分支、重复的局部阶段解释。`AdvanceAutomatic` 可暂留为内部兼容调用，但只能转入同一实现，不保留第二套判断。准备／停止／恢复实现按所在步骤归组即可，不要求先拆完大文件。

**P1b 独立出口：** 正常 auto 与 strict 路径分别可顺着一处入口读完；源读取、续租、通知不再自行决定新业务写入；所有现有权限、回执与控制测试保持行为。此阶段不新增持久格式和工具，不宣称其本身减少了模型调用。

## 5. P2：把发布、Review 和交付组合为一个步骤

### 5.1 Agent 合同

新增明确的业务入口，建议命名 `collaboration submit_delivery`，避免与原 `finish action=submit` 混用。示意输入：

```sh
"$TEAMX_CLI" collaboration submit_delivery --assignment EXACT_ASSIGNMENT \
  --id STABLE_DELIVERY_ID --revision EXECUTION_REVISION --input delivery.json
```

```json
{
  "commit": "ACTUAL_IMMUTABLE_COMMIT",
  "changes": ["实际改动"],
  "author_checks": [
    {"commit":"ACTUAL_IMMUTABLE_COMMIT","description":"实际检查","result":"passed","required":true,"evidence":["实际记录"]}
  ],
  "unverified": [],
  "verification_refs": ["实际验证记录"],
  "review": {"title":"交付标题","body":"交付说明"}
}
```

这是 P2 已采用的合同；校验边界复用原 Delivery、ReviewInput 和 author_checks。返工另带准确 `supersedes_delivery_id`，不自动选择最新交付。保留原必需证据与完整不可变 commit，不接受 HEAD／模糊任务名，不在首批省略 revision 或验收 original。

模型只提供一次交付意图，不提供 publication_id、review_request_id、仓库／账号／分支、基线或依赖快照。后端从原 Assignment 和准备回执恢复这些机械关联。

### 5.2 最小持久意图与子操作

仅串三个现有方法不足以恢复：发布后服务重启时，还需要原测试报告、Review 正文和替代交付关系。因此允许在 **原 Execution** 中增加有界 `DeliverySubmission` 历史，保存一次真实业务意图，不另建文件、Actor 或通用操作账本。

记录最小内容：原提交 ID、原作者完整身份、首次 execution revision、规范化输入、技术请求／被替代交付引用，以及确定性子操作引用。完成进度从原子回执判断，不再保存可与回执矛盾的一套步骤状态。后续交付版本中的 ID 使用该提交 ID，完成依据就是原 DeliveryVersion。

子 ID 由原 Assignment、提交 ID 和固定动作派生并持久核对；不能含当前时间、实时 revision 或“最新 Review”。沿用原长度／容量限制，并将 submission ID、子 ID 纳入 `idUsed` 的冲突校验。保留每个子操作第一次准入的实际 revision，已保存请求绝不改版本重试。

执行顺序固定为：

1. 身份、原 ID 查重、输入静态校验、版本及当前准入；保存 submission，之后才允许远端操作。同 ID 修改正文、commit、替代关系或原版本均拒绝。
2. 通过原 `PublishCommit/Publish` 保存并执行一次准确版本发布。
3. 从该 publication 的成功回执构造原 `Review`，固定原 Review 身份及目标；返工更新同一 Review。
4. 从该 publication／Review 的准确成功回执恢复完整 Delivery，再走原 delivery 校验和版本保存；不得使用 latest 辅助函数替换已绑定记录。
5. 返回保存的交付或当前阻塞。每次后台推进最多执行一个有副作用的子操作，后续由同一 owner 有界唤醒；客户端断开不撤销已接纳意图。

首个外部写入前就能识别的坏字段、checks 与 supersedes 错误应提前拒绝。外部事实导致后续失败时保留已成功步骤，不回滚真实发布、不伪造交付完成，也不要求 Agent 重新提交另一条相同交付。

### 5.3 并发、恢复与幂等

- 同一 Assignment 的交付步骤只有一个活动 submission；首次接纳固定意图后，拒绝交错的新 publish／review／delivery。原 ID 读取、控制、维护及已有合法恢复仍允许。
- 接纳 submission 后关闭该 worker 新的编码／原生业务写准入，由保存的 submission 独占后续受管交付。步骤内部凭原意图和原身份进入相应原校验，不能通过重新启用整个 worker 来获得发布权限；原生责任的 edit grant、用户控制和工具权限仍需有效。已在途工具由原 owner 结清，实际工作副本不符合提交 commit 时停止推进，不替模型选择新版本或重新声明测试通过。
- 复用原 Runner 锁和可取消 I/O 槽；不要在持有 `mu` 时递归调用再加锁的公开方法，也不要持有 manager 锁跨网络或 Session 等待。逻辑步骤占用与实际 I/O 结清分开处理。
- 提交 HTTP 在保存意图后即可返回处理中，并唤醒原 dispatcher；worker 随后结束回合，不轮询内部步骤。不得在该 worker 的提交工具调用尚未返回时同步 `Settle` 并等待它自己退出。原 `TurnFinished`、业务工具准入和正式输入结清需识别活动 submission，不把它当无进展重新唤醒 worker；对应改动是 P2 的必要组成。
- 步骤内部生成新的子操作时，以当次准确执行事实构造请求并保存；这是原意图内尚未发生的下一步，不是把已有子请求换 revision 重放。控制或技术请求改变后必须重验，不能机械“刷新版本重试”。
- 已成功子步骤只复用原回执。未知发布／Review 继续原 operator 只读恢复 owner；P2 不扩展自动恢复权限。原恢复确认后可按保存的 submission 继续尚未执行的步骤，前提是暂停／停止／权限和 Session 准入仍满足。
- 返工必须已由原 request_changes 准入，提交绑定该技术请求和原 delivery；旧 response／重启恢复不能改投新交付或新成员。补充验证可保留 commit，代码返工仍须新准确版本。
- 明确未应用的永久拒绝使该 submission 停止新步骤，保留已经确认的局部成功；此状态从原失败回执判断，不另建取消协议。修复前置条件且尚无已保存的拒绝子操作时可继续原意图；需要修改正文／版本或替换已拒绝子请求时，使用新的明确提交意图。第一版不建设跨 submission 的成功工件复用优化，允许新意图按原发布合同重新核对同一准确 commit；绝不能以此绕过旧 unknown。
- 升级 Execution 格式时扩展 ValidateFormat、clone、加载、原 ID 比较、容量预算与公共投影；旧程序必须明确拒绝新格式，不能忽略 submission 后继续部分工作。旧执行不自动补写或推断 submission。

### 5.4 返回与消费者

默认返回原 `assignment` 引用、提交 ID、已保存 delivery 或当前处理结果、实际缺项／原操作引用和下一责任方；复用现有诊断字段。历史完整回执仍可通过 `status --detail` 查看，全部未决记录不得裁掉。处理中只表示原意图已接纳，不能显示“交付成功”。

新 worker 角色默认只指导 `submit_delivery`；公共指南、子命令帮助、Scion managed-code 和真实模型夹具同步。旧发布／Review／delivery API 暂留给历史角色／原请求恢复；新路径不再调用外层 CLI／HTTP 三次，而是在 Runner 内调用原步骤实现。需要明确技术交付到 Lead 的通知继续由原输入 owner 发布，不靠 worker 另发一句“已提交”证明交付。

**P2 出口：** 正常 worker 从三个业务写命令降为一次交付提交；故障恢复不重发原生写入；有界历史、返工、暂停和重启可继续原意图；worker／公共指南相关段落／帮助／managed-code 已采用新业务入口，默认返回不再要求搬运中间引用。只增加一个 CLI 门面不算完成。该出口不依赖 P1b 或 P3a，首批到此验收并停止。

## 6. P3a 服务交接与收尾、P3r 恢复、P3n 指引与唤醒

首批保留现有两类作者结论及独立结果结论。Lead 负责真实检查、处理原未验项、明确返工或通过；减少的是自己调用 finish 串接流程。

| 当前操作链 | P3a 新执行的正常链 |
| --- | --- |
| ready_for_review → Lead finish submit | 保存真实 ready → Runner 依原结论完成交接与作者结清 |
| accepted → Lead merge | 保留；合入仍由 Lead 明确请求，后端重新验证原授权与平台条件 |
| merge_result accepted → Lead finish close_completed | 保存真实结果结论 → Runner 依原结论完成原生任务和本地收尾 |

后台在当前 auto 路径已拥有这些机械步骤的实现；strict 复用相应能力，但必须保留独立证据。不能把 strict 伪装成 auto、填 `automatic_delivery_id` 或虚构 acceptance。

### 6.1 P3a.0 冻结执行责任与下一步判断

先固定四种组合。旧 strict 的技术结论与操作都由原 Lead 负责。普通 auto 继续使用冻结策略和作者报告。新 strict 与最终集成的交接、收尾由服务执行，依据来自真实独立验收。新旧 reviewed 合入都由 Lead 明确请求。不能用单个 `automatic` 布尔值同时表示是否独立验收和是否服务执行。

沿用 [SavedCodeNext／CodeReviewNext](../internal/app/collaboration/code_next.go)，补齐交接前、合入结果验证和收尾的责任判断。优先处理控制、原未决操作和已保存意图。让 [Progress](../internal/app/collaboration/task_progress.go)、[guidance](../internal/room/collaboration_execution_guidance.go) 和通知消费同一业务判断，各自保留展示、可见性与投递职责。删除各处重复推导 ready 后谁 submit、结果 accepted 后谁 finish 的分支，保留非代码任务原路径。

新行为采用新的冻结流程语义，通过外层 Definition 版本区分；新启动摘要说明“服务在已授权范围内按技术结论交接与收尾”。不靠运行时开关改变旧协作，也不解析角色文字决定是否自动推进。

为 reviewed 路径提供仅宿主可调用的内部推进入口，依据真实保存的 Acceptance 和原责任构造动作依据。记录执行者为服务、技术结论来源为原 reviewer／acceptance；不得把 `by` 伪装成 Lead、以人类调用身份绕过入口，或公开接受 `automatic=true` 等控制参数。`CodeActionBasis`、finish／transition receipt 按实际所需最小扩展，并升级格式校验。

每次执行仍检查：结论属于当前 delivery／digest／epoch、作者或 merge_result subject 正确、独立验证角色有效、原未验项完整处理、控制／工具／执行责任允许。技术结论不授予合入权；最终目标授权与 native approval 保持原 owner。通知和卡片继续当前 Lead 沟通及有界兜底，不要求人另发“继续”。

**出口**　同一快照可断言责任方、动作、原引用和等待原因。覆盖旧 strict、普通 auto、新 strict、最终集成，以及 auto 子任务已有 reviewed 原操作的情况。测试样例可供 P3r／P3n 使用。原执行行为保持，新版本仅用于内部测试。

### 6.2 P3a.1 由 ready 推进作者交接

保存结论后由服务唤醒原流程；客户端响应丢失时原 acceptance ID 返回原结果，不再新增结论。服务动作 ID 从确切 Assignment、delivery、acceptance 和动作派生；存在原 transition／finish 时复用其完整回执，不重新产生另一个动作。

交接涉及 worker 的结清，可以在它的原工具／回合结束后有界办理；收尾涉及 Lead 工具时也必须先返回已保存结论，再由后台进入原结清路径。不能在 acceptance HTTP 内同步完成整条后续链而等待当前调用者自身，也不能将“结论已保存”直接返回成“任务已完成”。

ready 仍仅授权交接，不能据此生成 accepted。交接后的准确版本或目标相关输入变化时，按原规则要求真实新证据；无变化时复用仍有效的检查，不要求重复跑测试。完成结论仍必须绑定原实际合入结果；后台不能将“已合入”升级成独立测试通过。

**证据复用**　沿用 [acceptanceCandidateMatches](../internal/app/collaboration/code_acceptance.go) 和原检查记录。交接后向 Lead 展示仍适用于同一准确对象的检查、未验项及失效原因。目标相关输入改变时重验受影响的检查，作者候选改变时不得沿用原候选结论。证据不足时明确补验。保留独立 accepted 报告，不自动复制结论，不新增证据库。

**出口**　Lead 保存 ready 后，服务按原责任结清作者并完成交接。即使 Lead 随即结束回合，交接也能继续。用已就绪和仍待原生门禁两个样例验证下一步。交接不得等待最终合入授权，也不得直接发起合入。

### 6.3 P3a.2 由实际结果验收推进收尾

只有与原 merge 回执和准确结果绑定的独立结果验收通过后，服务才能沿 [code_completion](../internal/app/collaboration/code_completion.go) 重新核验实际结果与目标包含关系，办理原生完成及本地结清。原生已完成而本地结清失败时，保留两项事实，禁止提前报告整体完成或释放归档名额。分别验证子任务依赖放行和最终集成的 CanArchive。

新 Lead 指引只描述查任务、检查准确对象、报告结论／返工、明确 merge 和沟通；自动交接／收尾等待由返回事实表达。旧角色或人工重复提交旧 finish 时，若已有确切原完成回执，返回可核对的原结果或明确旧操作冲突，不发起第二次原生写入；不能把不同请求静默当成同一个请求成功。

**P3a 核心出口**　每项新 strict／最终集成正常链省去两次 Lead finish。保留作者两次真实结论、显式 merge、最终授权及独立结果验证。P3r／P3n 接入后再验收完整旅程。

### 6.4 P3r 原操作恢复与阻塞处理

优先验证 [交接](../internal/app/collaboration/code_transition.go) 和 [收尾](../internal/app/collaboration/code_completion.go) 两处中断。先复现再修正，已有实现满足时保留测试即可。复用原 dispatcher、只读观察预算和通知兜底，不新增恢复调度器。

| 已保存事实 | 恢复责任与动作 |
| --- | --- |
| planned，确认尚未发起写入 | 无在途执行者且恢复检查通过后，新服务动作按原 ID、原依据重新准入。旧 strict 指明原 Lead 如何恢复原请求，不能转交服务。正常在途期间只等待 |
| pending／unknown | 只沿已授权的原核对路径检查。仍无法确认时保留阻塞并指明核对责任方，超时不代表未执行 |
| 明确拒绝或 not_applied | 保留原拒绝原因，指出可修正的前提及原入口，不定时重发 |
| 原生已完成，本地未结清 | 仅恢复原验证与结清，禁止再次关闭。缺少原 Session 结清证据时继续阻塞 |
| 读取暂时失败或事实过期 | 沿现有轮询预算有界重试，保留业务步骤，预算耗尽转原提醒路径 |
| 新鲜观察确认候选改变 | 区别于读取过期，停止沿旧依据推进，交 Lead 检查差异或正式返工。仅目标输入变化按 §6.2 处理 |

**出口**　至少覆盖保存 planned 后重启、写入后响应丢失、原生完成后结清失败。断言每项原生操作至多一次、恢复后责任可见、暂停／停止／撤权不越过、旧 strict 不擅自接管。持久状态重构仍归 P4。

### 6.5 P3n Agent 下一步与按需唤醒

复用已有 Agent view、Progress.next、原正式输入和通知去重机制。默认结果给出当前 Assignment、责任方、动作及本步必需的准确引用或等待原因。区分 Assignment、delivery、acceptance 与原 operation ID。服务处理中明确无需 Agent 再写，保留查询完整回执的入口。同步新角色、公共指南、CLI 独立帮助和 managed-code；旧角色及旧执行仍可恢复原命令。

| 变化 | 预期行为 |
| --- | --- |
| strict／最终交付就绪，或交接后首次可验收 | Lead 能取得当前对象及有效证据，上一回合已结束也能继续 |
| 服务交接、结清中，门禁仍等待，或仅观察时间变化 | 不重复唤醒 Lead，不要求轮询或再次 finish |
| 原生门禁解除、发现需返工或需人工授权 | 按当前责任方投递，同一业务事实去重，保留原授权卡片及有界兜底 |
| 已完整结清 | 根据原沟通策略报告结果，普通 auto 子任务不新增 Lead 验收 |

**出口**　验证重复刷新、通知丢失后补发、重启和 Agent 当前回合结束。需要行动时能收到一次有效输入，无变化时不启动额外回合。正常链无需人发送“继续”，真实授权与必要决策单独计数。

## 7. 可后置事项与投入触发条件

### P3b：严格路径的合入也由服务推进

只有轨迹显示 Lead 反复忘记 merge、等待错误门禁或重复请求授权时优先考虑。需要新的明确冻结语义：accepted 是技术依据，另有原用户的有界合入授权和新流程委托，服务才能发起 merge。普通 accepted 不能自动升级旧策略权限。

复用 P1b 合入步骤和共享 MergeCoordinator、当前只读原合入观察。实际请求、排队、未知、拒绝及目标推进均继续原 owner；不得增加第二个后台 land 入口。若新增授权／兼容成本超过收益，保留 P3a 的 Lead 明确 merge 即可。

### P4：状态与维护结构整理

目标是业务步骤不因临时来源读取失败被覆盖，控制意愿、维护健康与原操作结果分别表达。先核对 `Phase` 全部消费者：admission、CanArchive、dispatch、recover、scope recovery、ProjectProgress、UI、Session 恢复和旧快照。

首选复用已有 ScopeFailure／RenewalFailure／ControlRevision 等事实调整判断；只有旧字段无法清晰表达时才修改持久结构，并同时移除被替代的 resume-phase／重复状态来源。保留旧业务快照的显式读取映射；不并存新旧两套长期业务状态。没有反复故障证据时不实施，不阻塞首批或 P3v。

### P5：是否合并 ready 与 accepted

先证明它们是同一准确作者候选的重复报告，且作者结清、Review 交接、目标相关检查和平台事实变化均能清楚处理。可以评估“先完成作者交接，再一次独立作者验收”，但这会改变现有交接前技术门槛，必须单独比较，不能作为字段或命令重命名顺带实施。

Scion 原生协议替换、多平台流程引擎、worker 池、持久全阶段 action catalog、统一 recovery framework、更多验收短引用与运行时角色迁移均不在推荐主线。

## 8. 开发落点、兼容与删除要求

| 改动 | 主要位置 | 必须同步的消费者 |
| --- | --- | --- |
| P1a 交付步骤边界 | code_inputs、code_publication、code_review、code_delivery、acceptance 中的 delivery 路径 | 原 CLI／HTTP 调用、锁／I/O 槽、原 ID 恢复；必要时检查 execution／Room 调度接缝 |
| P1b 其余流程归位 | code_advance、code_next、code_transition、code_completion、Room dispatch | Progress.next、guidance、通知刷新与原合入观察 |
| P2 submission 与步骤 | execution、execution_format、code_inputs、code_publication、code_review、code_delivery、publishCodeAdmission | idUsed、clone、TurnFinished、历史／容量、恢复、停止／取消结清 |
| P2 工具与返回 | collaboration_cli、collaboration_execution、code input、agent view、HTTP 路由 | 独立 help、角色、公共 guide、managed-code、UI 人类完整投影 |
| P3a reviewed 交接／收尾 | code_basis、acceptance、code_transition、code_completion、code policy／Definition 格式 | 冻结启动摘要、旧快照路由、exact subject、final authorization、CanArchive |
| P3r 原操作恢复 | code_preparation、code_transition、code_completion、原只读核对入口 | SavedCodeNext、恢复指引、阻塞提醒 |
| P3n 指引与按需唤醒 | task_progress、collaboration_agent_view、collaboration_execution_guidance、collaboration_execution | Room 正式输入、通知兜底、角色、CLI 帮助、managed-code |

兼容原则：P1a 不变更格式和行为；P2 只对新执行使用新 submission 格式，旧执行保留原路径；后续 P1b 不新增格式或改变已实现步骤语义；P3a 再为新协作冻结新的交接／收尾语义。P0 已固定当前 Definition v3／CodePolicy v2／Execution v1—v3：P2 分配 Execution v4，P3a 分配 Definition v4／Execution v5，具体兼容消费者见 [P0 格式边界](implementation/collaboration-flow-simplification-p0.zh.md#4-当前格式与后续版本分配)。P2 已启用 Execution v4；P3a.0 已核对并在核心内部保留 Definition v4／Execution v5，P3v 联调时已为新建代码 Room 启用 Definition v4／Execution v5，配置外层版本为 6。旧配置 v5 仍按 Definition v3／Execution v4 创建后续任务。不能以“缺字段默认新行为”解释历史记录，也不能在 P3a 尚未完成时用新语义提前放行启动。

冻结角色和已恢复 Session 不重写、不强制轮换。新角色使用新入口，旧角色可继续已承诺的原命令与回执恢复；这是一层有边界的协议适配，不保留两套底层编排。阶段记录列明哪些旧入口仍有消费者，只有确认无旧请求／活跃消费者需要时才移除，不为了缩小命令数字破坏恢复。

每个阶段在评审中明确“移动／删除／保留”的判断及调用链。新增代码只负责原实现尚不具备的业务组合或最小意图；不得把整套准入复制进 planner，不引入新的 Session／账号生命周期，也不将原生 claim handle 或 token 放进 Agent 结果。

## 9. 验证与收益评估

### 9.1 P0 固定内容

保存相关源文件／diff、模型与工具组合、实际固定 Instructions、原正常调用链和具名失败轨迹。比较同一明确功能集；`auto` 普通子任务不要求 Lead 验收，strict 与最终任务不能通过减少真实验证来获得低成本。

不为取基线重跑全部历史验收；有完整 journal 的旧记录先复用作归因。若后续要比较收益，需准备同任务／同模型／同约束的两侧样本，计入失败、help、查询和 shell 批处理中的真实命令，不用字节代替 token、不把失败提前结束解释为节省。

### 9.2 必要确定性测试

| 范围 | 必验行为 |
| --- | --- |
| P1a 等价性 | 原发布／Review／交付、准确引用与 revision、原 ID 恢复、暂停／停止及 I/O 结清；提取后原命令行为不变，无递归加锁 |
| P1b 等价性（后续批次） | 原 auto 全闭环与 strict 等待；先控制／未决结果后新操作；每轮副作用预算；查询不推进；投影与实际 owner 一致 |
| P2 正常与返工 | 三原子步骤各一次、完整交付关联；同 ID 响应丢失／重启恢复；同 ID 改正文拒绝；原 Review／基线／成员保留；补验和代码返工差异 |
| P2 分步故障 | 每个保存／调用边界中断：发布前、发布响应丢失、发布成功后、Review 响应丢失、delivery 保存前后；不会第二次写入、不会选 latest、不误报成功 |
| 并发与容量 | 相同 submission 并发、不同 submission 冲突、旧命令／原生编码写入交错、暂停／停止／end、工具撤权、责任丢失、输入／Session 未结清；当前提交工具不自等待、TurnFinished 不重启 worker；bounded history 和旧格式拒绝 |
| P3a 正常与拒绝 | valid ready 自动交接，accepted 作者版本不当结果结论，真实结果结论自动收尾；陈旧／不完整／错误成员结论均不推进；暂停／撤权／未知不越过 |
| P3r 恢复 | §6.4 各切点、旧 strict 原请求恢复、候选变化与临时过期分别处理 |
| P3n 消费者 | 同一快照的推进、进度、指引与通知一致，验证必要唤醒、重复抑制、有效检查复用及失效重验 |
| 既有边界 | 依赖 exact version／实际结果包含、共享目标合入协调、not_planned、归档名额；问题可见性、原授权、提醒兜底和来源 end/delete |
| 历史消费者 | 旧 Definition／Execution、旧角色与自定义角色、原 ID／原 revision 恢复；新格式旧程序拒绝，不隐式迁移 |

以原测试夹具和 owner 为基础增加跨步骤故障测试，避免用逐函数镜像测试证明结构更好。按阶段跑受影响 Room／core race、Scion 适配与架构检查；没有相关变化时不重复扩大矩阵。

### 9.3 按批次验收与停止条件

**首批 P0＋P1a＋P2：** 完成 P1a 等价性及 P2 正常、返工、分步故障、并发、旧消费者测试；取得至少一条真实 worker 使用新提交入口的模型轨迹，核对它没有另行 publish／review／delivery 或搬运中间引用。再用真实 Scion／Hub 核对原发布、原 Review 和正式 delivery，并接回原 auto 或 strict 的一条代表闭环，证明现有下游仍能完成。另一模式补受影响的共享协议／定向验证；若改动触及该模式特有准入，则补相应真实路径。受控平台模型证据与真实平台证据分别声明。

首批验收必须包含工具入参／默认返回及 worker、公共指南相关段落、独立帮助和 managed-code 的实际采用。Lead 仍沿原验收／merge／finish 链工作；不以 Lead 自动交接／收尾、全流程重排或后续扩展旅程作为首批通过条件。首批达到上述出口即可以停止，报告实得收益和未覆盖项。

#### P3v 扩展联合验收

**已通过**　同一冻结构建的真实 DSH 与隔离 Scion／Hub 两条旅程均完成。strict 发生 DSH 内部等待误用及自动 Session 轮换。后续仅对协作 Lead 关闭 DSH 内部多 Agent 工具，worker 和普通会话保留。Lead 结束回合后由 TeamX 正式输入唤醒。运行中崩溃的原 Session 结清、配对成本收益仍未证明。详见 [P3v 实施记录](implementation/collaboration-flow-simplification-p3v.zh.md)。

**进入条件**　P3a.2、P3r、P3n 均达到 §6 对应出口。先联调新旧执行兼容性、控制与恢复路径，核对推进、进度、指引和通知一致后，再用同一冻结构建并行验证两条隔离旅程。

**验收范围**　完成对应推进等价性与服务 reviewed 交接／收尾测试，至少一条真实 Lead 作者验收、显式 merge、实际结果验收和服务收尾轨迹。定向受控平台先验证协议使用，真实 Scion／Hub 再验证平台组合，证据分别声明。

使用真实 DSH 与 Scion／Hub 分别跑一条 auto 和一条 lead_review 代表旅程，每条包含两个有重叠执行的子任务、一项最终集成；strict 返工保留原身份／Review，最终授权与实际合入结果验证完整。选取一个分步响应丢失或重启恢复场景，其余故障由确定性测试覆盖，不要求每个异常都重跑完整模型旅程。该要求用于 P3v，不倒挂为首批 P2 的前置。

正常关闭后的重启与运行中崩溃恢复分别记录。既有 DSH 原 Session 结清出口未证明时保持该限制，不能通过新流程补造 settled 证据或静默换 Session。真实平台、浏览器、安装包、Linux／多用户和日常部署各自声明覆盖范围；默认使用隔离实例并保留现有 Mac／Linux 服务。

验收同时检查：正常路径业务写调用是否实际减少、错误 ID／重复 finish／未修正拒绝是否减少，以及帮助、查询、完整参数／结果和实际 provider usage。未知写入重放、授权越界和伪造技术结论任一出现即不通过。成本收益无配对证据时如实保留“未证明”，不以继续采样凑成功。

按旅程记录有效业务写入、实际工具与展开命令、help／status、拒绝与原请求恢复、重复执行的检查及原因、无有效行动的唤醒、人工催办、总耗时和可得 usage。依据原 journal 和回执逐项核对，区分必要重验与无变化重跑、真实授权与人工催办。缺少配对样本时只报告本次实测和协议变化。

**P3v 停止点**　未覆盖的真实环境或恢复场景单列，不用组件通过替代。通过后停止，P3b、P4、P5 按 §7 的实际证据另行决定。

## 10. P6 Agent 执行效率优化

目标是让 worker 能一次报对进度，让 Lead 从当前事实判断该检查、合入还是结束回合。优先消除已知错误和重复读取，保留独立检查、显式合入、授权、原回执和物理结清。

依据 [P3v 同构建旅程 07](implementation/collaboration-flow-simplification-p3v.zh.md#同构建并行旅程-07)，按所有角色展开后的 CLI 命令计数。两个模式分别对照各自样本，strict 含一次真实返工。

| 样本 | CLI 总数 | help／status／overview | 无效 checkpoint | Lead 合入调用／实际合入 |
| --- | ---: | ---: | ---: | ---: |
| auto-07 | 93 | 16／14／5 | 3 | 1／1 |
| lead_review-07 | 189 | 18／36／9 | 4 | 6／3 |

35 和 63 次帮助或查询中包含必要操作。保留首次学习、事实过期、冲突复核、未知结果核对以及最终全局确认。优先定位同一事实未变却反复读取、为寻找一个字段多次筛选，以及已有明确结果仍继续轮询的调用。

**范围边界**　[Lead 工具隔离](implementation/collaboration-flow-simplification-p3v.zh.md#p3v-后续调整)已独立验证工具可见性，尚未重跑完整旅程。本批不改 DSH 工具、Session 或轮换策略。保留 `cf8d925` 对 Scion 交接明确未生效的恢复，不能将其泛化为未知写入重试。07 未重现早期发布核对和调度超时问题，本批不扩展后台核对权限、不调整 I/O 预算。已有 `handoff_evidence` 继续复用，不另建证据库。

### 10.1 P6b 让 checkpoint 错误能够一次纠正

07 多次出现计划阶段填了 branch、commit 为空，收到通用错误后改进度文本或改 ID 再试。[Runner.Progress](../internal/app/collaboration/execution.go) 要求二者成对出现，且 commit 不能是 `HEAD`。原[独立帮助](../internal/room/collaboration_execution_help.go) 只有带版本的例子。

1. 先展示无准确版本时的最小输入 `{"checkpoint":{"stage":"plan","progress":"已完成任务分析"}}`。有准确版本时再同时填写 branch 与 commit。列出允许的 stage，保留明确等待原因的用法。
2. 在原校验处用 [Diagnostic](../internal/app/collaboration/diagnostics.go) 指出缺失或非法字段，经 [Room 映射](../internal/room/collaboration_diagnostics.go) 到 HTTP 和 CLI。例如只填 branch 时，提示补准确 commit 或同时省略二者。仅在确认本次未保存时报告 `not_applied`。不回显私有内容，不改变原请求回执匹配和冲突优先级。
3. 不自动填 HEAD、推断版本或为无效请求换 ID。保留现有进度、等待、续租和恢复语义，暂不改变 checkpoint 频率。

**出口**　覆盖两项都省略、两项都合法、只填一项、HEAD、非法 stage。真实 CLI 经认证 HTTP 能看到具体纠错方式，错误输入不改变 revision、进度或回执，修正后一次成功。已保存的同 ID 同正文可取回原结果，改正文仍冲突。

**P6b 定向验收已通过。** [Runner 测试](../internal/app/collaboration/checkpoint_test.go)覆盖字段诊断、拒绝前后快照一致和原回执优先级。[Room 测试](../internal/room/collaboration_checkpoint_test.go)用生产 CLI 和 worker 凭据访问隔离的认证 HTTP 服务。只填 branch 时收到 `checkpoint.commit` 和 `not_applied`，用原 ID 提交帮助中的最小示例一次成功。另验证同正文重放、改正文冲突、带版本和明确等待原因的示例。真实模型旅程见 §10.4。

### 10.2 P6c 让一次读取足以完成当前判断

两支并行使用现有 [CodeReviewNext 和 CodeReferences](../internal/app/collaboration/code_next.go)、`progress.tasks[].next` 与 `guidance`。下表是两支共同的验收样例。引用来自同一执行快照，按本步需要选取，不要求通知复制整个查询结果。

| 当前事实 | Agent 需要知道什么 | 预期动作 |
| --- | --- | --- |
| 首次交付或正式返工后重新交付 | Assignment、当前 delivery、准确作者候选、Review 引用和未验项 | 只检查当前版本，旧通知不能指向替代版本 |
| ready 已保存，服务交接中 | 已保存的结论、责任方、等待原因 | 结束回合，不补 finish、不轮询 |
| 交接后需验收 | 原检查来源、执行者、有效范围及失效原因 | 复用仍有效的检查，补验变化输入，保存独立作者结论 |
| 等待原生门禁或最终授权 | 分类原因、实际责任方、已有授权状态 | 依原机制等待或沟通，不用 merge 试探 |
| Lead 可合入 | 当前 delivery、已通过的作者 acceptance、执行 revision | 明确请求 merge，写入时仍重新准入 |
| 原合入未决或已确认 | 未决时保留原操作 ID，确认后提供准确 merge 请求及结果 | 分别走原核对或实际结果独立验收 |
| 汇报完成 | 全部选中任务、依赖、最终集成、结清与未决项 | 仍通过 overview 核对完整范围 |

**P6c.1 默认返回和帮助。** [CLI](../internal/room/collaboration_cli.go) 对 Agent 的 status 与多数写操作使用 [紧凑执行视图](../internal/room/collaboration_agent_view.go)，submit_delivery 已有专用返回，overview 则直接返回 Lead 可见的进度。先从 07 提取 Agent 反复筛选的字段，按收益依次处理。

- 先改成功写入的回执和 status。优先给出本次操作结果、现有 guidance、执行 revision 与当前动作所需证据，减少重复携带的无关历史。区分“请求已保存”“外部已完成”“已结清”。保持现有字段路径，保留当前、指定、未决和缺少成功证据的记录，以及 `status --detail`、人类与 HTTP 的完整输出。
- 区分 overview 查全局与 status 查单项，避免两者串行读取同一事实。先改帮助和消费指引。若仍需精简 overview，先核对 Lead 专属权限、冻结范围、任务与历史消费者。当前 `--detail` 仅适用于 status，不能靠删除全局证据换取短输出。
- 帮助优先给最小合法示例与纠错方式，删除同一段落内重复规则。同步实际受影响的角色、公共指南和 Scion managed-code，不新增查询命令。旧执行、旧角色、非代码任务和已有 submit_delivery 路径保持可用。

**P6c.1 定向验收已通过。** lead_review-07 的 6 次 Lead 合入工具调用参数均出现 `revision`、`delivery_id`、`guidance` 和 `code_merges`。Agent CLI 现在按命令和原 ID 提取 `receipt`，重放时与当前 `guidance`、`revision` 分开。例如合入已确认时，可直接用 `receipt.id` 和 `receipt.result` 定位实际结果，无需遍历合入历史。仍要独立验收，另核对原生任务完成和本地结清。只有请求或结论已保存时，不能据此宣称外部完成。

[返回测试](../internal/room/collaboration_agent_view_test.go)覆盖服务接手、原操作重放、缺少合入结果和旧交付历史。[生产 CLI 测试](../internal/room/collaboration_acceptance_diagnostics_test.go)核对验收纠错后同一响应中的结论、当前责任和执行版本。Lead 用 overview 核对全局，单项事实缺失或变化时再查 status。保留 overview 全量返回和 submit_delivery 专用回执。

用 07 保存的两份 `latest-view.json` 各取 3 个已完成的执行快照，对同一输入分别运行 `9bddd39` 和本次 Agent 默认投影。紧凑 JSON 合计字节数在 auto 为 61,465 → 55,566，在 lead_review 为 70,659 → 64,387。这里只比较完成后的返回长度，未测真实模型的查询次数或 token 收益。

**P6c.2 正式输入。** [首次交付](../internal/room/collaboration_execution.go)和[后续输入](../internal/room/collaboration_reviewed_inputs.go)按动作附上可见且稳定的必要引用，已足够判断时不再固定要求补查。缺证据、版本变化或收到旧通知时，按 Assignment 读取当前事实。不能将投递时的 revision 或授权当成当前准入。

沿用现有事件 ID、冻结成员、正式输入和补发机制。不要把轮询时间或刷新 revision 加进去重键，不向 Room 摘要写入私有材料、原生凭据或完整检查正文。同一事件补发必须与原回执兼容。

**共同出口**　同一快照下进度、指引和输入的责任方及引用一致。验证原回合已结束、补发、重复刷新、返工后迟到输入、暂停和撤权。至少展示一条原来需额外查询或解析、现在可直接判断的真实路径。保留必要的准确版本读取，不能把查询成本转移成等量的通知或长提示词。

### 10.3 P6d 显式合入只补实际缺口

先用 [原合入入口](../internal/app/collaboration/code_merge.go) 和 [独立帮助](../internal/room/collaboration_code_merge_help.go) 固定下列用例，与 P6b、P6c 同时开始。P6c 汇合后复测，已有结果足够时以测试收尾。

| 07 真实案例 | 应有行为 |
| --- | --- |
| beta 误传 ready 结论 | 交接完成后仍需准确作者 accepted。只在 Lead 的下一步确为 merge 时，才把相应 acceptance 引用作为合入参数展示 |
| alpha revision 冲突 | 区分未保存的前置拒绝与已有原请求。先核对原回执和当前候选，证据仍有效才按原规则继续，不自动刷新 revision 重发 |
| 最终目标未授权 | 保持原用户的授权入口，已有匹配授权不重复索取。授权后按现有唤醒机制继续，仍检查原生门禁 |

仅在复测仍有误导时，修正对应提示、示例或错误字段。保持 delivery_id、acceptance_id、执行 revision 和稳定请求 ID。响应丢失按原 ID、正文及 revision 核对，未知或排队中不得另起操作。保留共享 MergeCoordinator，不选择 latest，不开放自动合入。是否省略参数另看实际证据。

**P6d 的 core／Room 定向 race 已通过。** [Runner 案例](../internal/app/collaboration/code_merge_explicit_test.go)和[认证 HTTP／CLI 案例](../internal/room/collaboration_code_merge_test.go)复现了三处提示缺口。已有准确作者结论却误传 ready 时，原提示仍要求重新验收。现提示复用当前结论，只有 Lead 的动作是 merge 才从同一快照取两个 ID 和执行 revision。未保存的 revision 冲突返回 `not_applied`，提示先核对 `status.code_merges` 和当前候选。已有合入请求改正文或 revision 返回 `attempt_saved`，原参数可查回执。[未决与排队测试](../internal/app/collaboration/code_merge_test.go)核对原 ID 和写入次数。最终授权拒绝带回请求 ID 和原用户入口，授权后仍会因原生门禁变化拒绝合入。真实模型行为与调用次数见 §10.4。

**P6c 汇合后复测。** 在同一工作树复跑上述三例及[正式输入恢复](../internal/room/collaboration_reviewed_inputs_test.go)。交接后的 ready 仅供核对，最终目标获授权后 Lead 收到一次带 accepted 引用和执行 revision 的 merge 输入。重复刷新不重复投递，原生检查失败时转为 request_changes。alpha 案例补测了[紧凑状态与原请求回执](../internal/room/collaboration_agent_view_test.go)的差异。旧请求已保存也可能不在默认列表中。仅当历史被精简且找不到原 ID 时，按 merge 帮助和 `attempt_saved` 提示用 `status --assignment ID --detail` 核对。保留原请求及显式合入准入规则。

### 10.4 P6v 定向联合验收与停止点

1. **准备对照，可提前并行。** 从 07 原 journal 提取脱敏样例，标注角色、动作、输入、拒绝原因和下一次修正。固定本批改动前的代码、工具策略和模型。若 Lead 工具隔离或交接恢复版本不同，单列差异，不把消除 wait_agent 等待算作 P6 收益。
2. **分线验证。** P6b 走 Runner、认证 HTTP、CLI 和离线帮助。P6c 复用 `TestCollaborationAgentViewKeepsCurrentAndUnknownEvidence`、`TestCollaborationProgressViewAndLeadOverviewAgree`、`TestCollaborationReviewedInputRecovery` 补同快照与补发用例。P6d 复用 `TestCodeWorkflowCLIHTTPAndLegacyIsolation/merge`，补原回执、未知结果和授权边界。跑受影响的 core／Room 定向 race。
3. **汇合后验证真实使用。** 同一候选上并行跑真实 DSH 的 worker 进度／交付与 Lead 验收／显式合入定向场景，优先复用现有受控平台夹具。至少一条覆盖服务等待、下一回合唤醒、准确结果验证。若改动涉及实际平台写入、授权或恢复语义，追加隔离 Scion／Hub 对应旅程，按影响范围选择模式。真实模型、真实平台和组件证据分开记录，不切换日常服务。
4. **判定收益。** 按相同任务与阶段对照无效 checkpoint、错误引用、未修正重试、重复查询与检查、help、实际工具和展开命令次数。连同通知、输入及返回长度、可得 usage、耗时和人工干预一并报告。保留失败样本，不用字节推算 token。无配对证据时只报告具体行为变化。

**停止点**　已知输入能一次纠正，必要证据可见，重复读取有实际减少，服务负责的步骤无需人为催办。丢失原回执、未知写重放、越权、漏唤醒或省略必要验收均不通过。P6v 完成后停止，不顺带实施 §7 或新增恢复、调度重构。

**验收结果**　[实施记录](implementation/collaboration-flow-simplification-p6v.zh.md)列出 07 原 journal 对照、定向 race、真实 DSH 与受控平台的分轮数据。三次 worker 均在一次拒绝后用原 ID 修正 checkpoint。一轮交付抄短提交 ID 被安全拒绝，改用夹具工作区版本文件后单独复测通过。两轮 Lead 均在服务交接后收到第二条正式输入，显式合入和准确结果检查各一次，服务自行收尾。合入后不再查询结果，仍有重复 overview、错误 ID 和重复检查。不据此宣称整体效率提升。未改变实际平台写入、授权和恢复语义，未重跑 Scion／Hub 或切换日常服务。
