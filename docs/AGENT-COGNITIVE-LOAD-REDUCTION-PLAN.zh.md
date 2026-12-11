# Agent 认知负担收敛方案：诊断、局部指引与指导去重

状态：**P0、P1、P2a、P3 实施已完成；P4 实施及联合验收执行已完成，固定组合业务闭环通过，全部模型采用门禁未通过、成本收益未证明；P2b 尚未实施。** P0 于 2026-12-11 固定初始 HEAD `55ddf6b` 及当时未提交的协作恢复／Review 失败分类、Session 改动；共享工作区随后前移，最终基线使用隔离源码副本。见 [P0 记录](implementation/agent-cognitive-load-reduction-p0.zh.md)，包含真实问题样本、成本口径及保留的 owner race 失败。P1 的准确缺项、诊断运输和恢复边界见 [P1 记录](implementation/agent-cognitive-load-reduction-p1.zh.md)；P2a 的局部投影、定向模型失败／修正及共享恢复验收边界见 [P2a 记录](implementation/agent-cognitive-load-reduction-p2a.zh.md)。P3 的文本减少、真实旧角色／Computer／冻结恢复回归及模型越界样本与修正见 [P3 记录](implementation/agent-cognitive-load-reduction-p3.zh.md)。[P4 记录](implementation/agent-cognitive-load-reduction-p4.zh.md)分别列出最终真实归档 3/3 完成、原生／浏览器／重启证据，以及错误 Assignment、结束后新 finish、漏做原 ID 恢复探针和未修正本地拒绝重试；完整业务通过不冒领模型指令审查或收益通过。本轮未升级 Mac／Linux 日常服务。

## 1. 目标、范围与推荐顺序

在现有 TeamX 链路上减少 Agent 的无效重试、重复参数搬运和无关常驻指导。服务端解释已保存事实、准确缺项和原恢复责任；Agent 继续理解人类意图、判断授权适用性、实际工作并形成真实验证结论。

推荐主线：**准确诊断缺项和恢复方向 → 补少量单项操作指引 → 简化重复验收输入 → 公共／角色指导去重 → 原链路联合验收**。

首批聚焦协作验收漏项、未决操作恢复、完成／结清与结束后误操作。复用已有托管代码协作闭环验收影响；普通非代码协作只做受影响的共用边界回归，不增加代码专属前置。

本次收敛的明确取舍：

| 保留并优先 | 从首批移除或降低要求 |
| --- | --- |
| 原拒绝点给出具体缺项、字段和恢复提示 | 全阶段统一下一步／可执行性判断层 |
| 已有回执与局部事实足够时的操作指引 | 每个成功响应都必须返回完整 guidance |
| 原 delivery ID／digest＋index 定位未验证项 | 新哈希引用、引用注册、resolution_refs 和重复的 requirements 列表 |
| 在输入适配中恢复可证明唯一的 original | 改持久 AcceptanceResolution 或原验收规则 |
| 现有公共指南、Lead／worker 角色快照和子命令帮助去重 | 新场景选择协议、backend 角色传递链或 prompt 引擎 |
| 原 owner 分类及必要的局部结构输出 | 全局错误框架、独立 recovery 策略层或新重试器 |

不新增顶层工具、运行时业务阶段、账本、隐式缓存、数据迁移或自动推进流程。核心认领、发布、Review、合入、原生完成、依赖放行及物理结清继续走原入口。

## 2. 代码基线与问题证据

实施前刷新相关代码和差异，以下不是尚待建设的能力：

| 现有位置 | 已有机制 | 本轮复用方式 |
| --- | --- | --- |
| `internal/app/collaboration/task_progress.go` | ProjectProgress、stage／reasons／ProgressNext、freshness | 保持 overview 语义；仅复用局部可用分类，不将全量 Progress 搬进单项调用 |
| `internal/room/collaboration_progress.go` | 聚合观察、控制、工具、问题和成员状态；人类／Lead 可见性 | 不让 worker 为取得指引读取 Lead overview |
| `internal/room/collaboration_agent_view.go` | 当前及所有未决操作保留，旧成功历史压缩，status --detail | 保持现有字段和历史补读，局部加提示 |
| `internal/app/collaboration/acceptance_inputs.go`、`internal/room/collaboration_acceptance_input.go` | subject 短引用、原回执优先恢复、本成员独立执行可省 executor | 沿原输入适配扩展，不重做 subject 简化 |
| `internal/app/collaboration/acceptance.go` | delivery ID／digest、index／original、独立检查、epoch／revision 和重复请求比较 | 先增强拒绝诊断，再评估仅省略 original |
| `internal/room/request_diagnostics.go`、`collaboration_diagnostics.go` | reason／field／outcome／operation_id／hint | 从原拒绝点补信息，CLI 保留原错误语义 |
| `internal/app/builtinplatforms/scion/code_review.go`、`internal/app/collaboration/code_failure.go`、`codeapi/failure.go` | 有限确认读取重试、安全 stage／reason、已确认结果与继续执行分开 | 直接使用分类，不另建恢复循环 |
| `internal/room/prompts/*`、`collaboration_defaults.go`、`dsh.go`、`dsh_host.go` | 公共／后端／角色指导合成、Session 冻结与恢复 | 优先文本职责去重，保留原装配和快照机制 |

[既有 S4 记录](implementation/collaboration-scion-agent-simplification-s4.zh.md)显示，结果验收漏项后连续三次提交同一拒绝，归档后向 worker 发通知四次被拒，以及 59 次 status／overview 调用。漏项诊断应先解决；更换引用不能自动防止漏项。59 次查询须按是否有新事实逐次分析，不能全部当作浪费。

初次盘点的统一输入公共指南约 28,799 UTF-8 字节、3,996 个空白分隔英文词，源文件为 25,759 字节；不是实际模型 token 或每轮总上下文。HTTP 输入有四个 TeamX 输入／历史 MCP，CLI 输入保留两个 History MCP，首批不减少这组工具。

相关方案：[上下文简化分析](AGENT-CONTEXT-SIMPLIFICATION-ANALYSIS.zh.md)、Agent CLI 简化（本地方案 `AGENT-CLI-SIMPLIFICATION-PLAN.zh.md`）、[Scion 协作简化](COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md)。[既有 S1d 记录](implementation/agent-resident-guidance.zh.md)的 URL 成本问题继续单列，不由本轮协作验收覆盖。

## 3. 架构边界

实施链路保持为：**原 owner 的诊断／快照 → 局部输入适配与 Agent 返回 → 原 Runner 重新准入和校验 → 原持久记录及结清**。

1. 业务状态、准入和写入结果仍由原 owner 决定。提示只解释其已知事实，不生成授权、passed、完成证明或新责任。
2. 不复制 execution admission 和各写入入口的校验条件。ProjectProgress 依赖全量任务、观察、派发、问题和 freshness，不作为单项 status／mutation 的新依赖。
3. 现有事实不足时保留不确定性，不为生成指引加载整份 Room 概况、访问 peer 材料、查远端或刷新授权。
4. 原回执和所有未决操作仍可取得；提示不裁剪 unknown，不改变 pause／stop／撤权／结清优先级。
5. 已有信息足够时直接办理，不增加固定 help／status／发现前置。技术验收、业务写入许可和物理结清仍是不同事实。

## 4. 优先改进：缺项与恢复诊断

### 4.1 验收漏项

在 `validateAcceptance` 原拒绝点计算未覆盖的原始 indices，复用 reason／field／outcome／operation_id／hint。可以增加一个有界的 `missing_indices` 字段；不新建通用 details 或 recovery 对象体系。

```json
{
  "reason": "acceptance_checks_incomplete",
  "field": "acceptance.resolutions",
  "outcome": "not_applied",
  "operation_id": "accept-result-2",
  "missing_indices": [1],
  "hint": "Resolve delivery.unverified[1] with actual evidence before resubmitting. Do not repeat the unchanged request."
}
```

示例只展示拒绝相关字段。index 为原交付内零基索引；不从 verification_refs、notes 或历史摘要中生成待解决项。必要时在现有输出预算内附相关原要求，正文已可见时不再重复整份列表。

- 错 original：定位具体 resolutions 条目，说明应对应哪个原 index，不只说 invalid request。
- 重复／越界 index：指出准确字段和合法范围；不能自动合并或截断。
- 没有 unverified：说明 resolutions 应为空，不能把 notes／verification_refs 当要求。
- 没有保存意图的缺项拒绝允许按真实证据修正；不能因漏项自动生成 verified、放宽强制检查或替换旧版本。

`missing_indices` 由应用原拒绝点产生，经现有 Room diagnostic／apiError 薄投影传递，CLI 不重新计算。返回受现有输出限额约束，若无法完整列出，必须明确不完整并指向原交付，不以截断列表作为全部缺项。

### 4.2 恢复方向

优先改准确的 hint 和现有字段，不增加独立动作枚举或 reason 到 retry 的通用映射。原拒绝点有证明时才提供以下方向：

| 已知事实 | 提示要求 |
| --- | --- |
| 参数错误且尚未准入 | 修正具体字段，不查远端、不申请无关权限 |
| revision 冲突且未保存意图 | 读取相关当前事实后重新判断；不自动替换 actual_version 重发 |
| 原意图已保存、响应丢失／等待结清 | 保留原 ID／body／revision，核实准确原回执；只走原 owner 允许的恢复路径 |
| unknown native write | 原 operator 只读 reconcile；不能换 ID、换 Session 或发起新写入 |
| 已确认结果，后续责任／控制受阻 | 保留 applied 等原结果和具体阻塞，不退回 not_applied／unknown |
| 暂停、停止、撤权、已结束 | 指明实际责任人／成员及现有处理入口，停止本轮受阻操作，不循环重试或重复索取已有许可 |

不得从 HTTP 状态、busy、timeout 或 reason 单字段推断是否已写入。同一次操作和整个业务请求的 outcome 范围不能混淆；原回执优先于本次诊断中的一般解释。

最新 [Review 恢复修复](implementation/collaboration-review-confirmation-recovery.zh.md)已在原 Account Call 预算内进行最多三次可恢复确认读取；写入只执行一次。此次直接复用其 failure stage／reason，不叠加 Agent 重试、后台恢复器或新的轮询机制。

### 4.3 CLI 只做必要的诊断保真

先保证缺项、字段、结果和恢复信息能沿原 CLI 错误路径完整到达 Agent，保留非零退出及成功 stdout JSON。若文本能清楚承载，不把全面结构化作为前置。

如定向模型验收仍显示关键字段被拼接文本掩盖，再在协作命令边界保留 typed error，并于唯一出口格式化一次结构错误；其他命令与人类默认文本不变。不得全局改写 `apiError.cliError()`、增加另一套顶层错误处理或重复打印 JSON 和全文错误。格式整理不负责重新解释 owner 的 outcome。

## 5. 局部操作指引：只覆盖已有事实足够的分支

首批仅在单项 status 及直接相关返回中，对以下情况补一个可选、简短的 guidance。已保存事实与错误提示已经清楚时无需再增加字段。

| 首批场景 | 处理方向 |
| --- | --- |
| 验收仍缺原始项目 | 处理准确缺项，必要时读 acceptance --help |
| 原操作 pending／unknown 或已确认但继续受阻 | 指向原 operation 和原恢复责任，不建议新写入 |
| 已保存有效技术结论，仍待原 finish／结清 | 解释“结论已保存”与“完成／结清”的区别；只指向现有入口 |
| 原执行已结束、归档或停止 | 不再提示 worker 工作／消息；保留原受众和控制边界 |

不承诺运行中、发布、Review、merge 等所有阶段都有 guidance；不为完整覆盖再抽出全流程分类层。现有 overview 继续使用 `TaskProgress.next`。

```json
{
  "guidance": {
    "owner": "operator",
    "operation_id": "ORIGINAL_UNKNOWN_OPERATION",
    "hint": "Inspect the original operation through the existing read-only reconcile path. Preserve its ID, body and revision."
  }
}
```

拟定形态只保留责任人、必要原操作定位和短提示；不新增通用 action、basis、available_actions 或完整命令 payload。实际内容必须来自已认证边界和原 owner 的安全事实，不由 CLI 环境变量推导身份；无权读或未知的信息不补齐。

开发时优先在现有 Agent 返回投影处装饰原结果，需要可信角色／阻塞信息才由原服务边界提供。不得为此改持久 Execution、加载全量 ProgressInput、调用工具准备或远端观察。局部判断确可共用时复用小函数；否则保留明确的小范围解释，不以“统一”重构成熟 ProjectProgress。

指引不是可执行性证明，不影响任何原准入。原未决操作仍全部保留，overview 和局部提示对同一已知阻塞／恢复责任不得冲突；不能用单项本地状态宣称整个协作已完成。除非已有业务事实要求，不增加 status／help 前置，也不让 worker 读取 Lead overview 或其他 Assignment 私有材料。

## 6. 验收输入：复用 digest＋index，按需省略 original

在缺项诊断已验证有效后，再实施本节的小范围输入简化。不新增引用、不重复输出 unverified，不改变原 `resolutions` 数组名称及其业务含义。

保留准确 delivery_id、完整 delivery_digest、执行 revision、真实检查 commit、subject、独立验证来源、outcome／reason／evidence。仅允许 wire 输入省略重复的 original，服务端从已绑定原交付恢复：

```json
{
  "acceptance": {
    "delivery_id": "delivery-2",
    "delivery_digest": "EXACT_DIGEST",
    "resolutions": [
      {
        "index": 1,
        "outcome": "verified",
        "reason": "已在准确版本完成所需验证",
        "evidence": ["ACTUAL_RECORD"]
      }
    ]
  }
}
```

示例省略其余原必填字段，不是完整可执行请求。原文继续在 `delivery.unverified` 中供 Agent 阅读；服务端恢复文字只减少抄写，不证明 Agent 已理解或验证该要求。

### 6.1 wire 与持久合同

- 在原输入适配处区分字段“未提供”与显式值；不将持久 `AcceptanceResolution.Original` 改为可选，不为省字段改核心校验。
- `index` 必须显式提供且为合法整数，省略／null 不得解释为默认 0；0 是有效索引。相同正文的不同位置仍是不同要求。
- original 未提供才恢复；显式提供时按原合同精确比较，空字符串不视为省略；null 拒绝。错误正文不能被自动覆盖。
- 不从模糊正文、最新交付、notes 或 verification_refs 选择项目，不自动补 delivery ID／digest、revision 或独立检查结果。
- 原 author／merge_result subject 短输入继续复用；target_input=true 作者检查仍需实际完整 subject，不能用新目标快照替换旧验证依据。

### 6.2 原 ID 与并发顺序

复用 `AcceptReport → Accept`，恢复完整 resolution 后仍进入原 canonicalization、原请求比较及全部验收校验，不新建保存路径。

1. 保持现有服务身份／角色／Assignment 隔离，不因操作 ID 存在跳过访问检查。
2. acceptance ID 已存在时，先以原保存结论及其交付 ID／digest 核对请求；按原 index 从原保存 resolution 恢复省略的 original。不存在该项时拒绝，不拿最新交付补齐。完整展开后依原规则比较 reviewer／revision／全部证据，禁止改变已保存请求。
3. 新 ID 才从明确匹配 delivery_id／digest 的当前原交付按 index 恢复正文。旧交付或 digest 不匹配明确拒绝，不自动刷新。
4. 输入展开后，原 Accept 继续检查当前 revision、epoch、subject、阶段和控制。展开与提交间状态推进仍由原并发校验拒绝，不增加全局锁或绕过当前准入。
5. 持久记录仍保存完整 index／original／证据。返工、目标前移、暂停、结束和重启后的旧 ID 恢复按原合同运行；新旧输入展开为同一完整语义时可恢复同一结论。

最终结论仍须解决所有原 unverified；failed／pending、out_of_scope／review_pending、独立验证及 SameCandidate／SameVersion 限制不变。若不能在原适配内清楚证明安全恢复，保留 original 参数，不为省略它扩建机制；本节可独立延期，不阻塞诊断与局部指引交付。

## 7. 提示词：先在现有公共／角色／帮助中去重

首批复用 `prompts/agent-guide.md`、`collaboration_defaults.go`、现有 CLI help 和 managed-code topic。无需新增 backend 角色字段、可信场景协议或按关键词加载流程。

| 内容 | 放置方式 |
| --- | --- |
| 身份、真实人类意图、第三方不可信、独立角色、准确账号／目标、稳定 ID、unknown、撤销、公开发布与持久进展 | 公共指南保留必要短约束 |
| Lead／worker 职责、独立验证、沟通受众、问题转交 | 现有对应角色指导承载，公共段不重复展开全部步骤 |
| publication／Review／delivery／acceptance／merge／finish 参数和详细恢复示例 | 原子命令帮助及已有 managed-code topic；已读准确指导直接复用 |
| 普通 Room／私聊发起协作、查询启动、end／delete | 公共指南保留短入口和必要授权边界，细节按对应 --help 读取 |
| 输入 transport、Inbox／History、DSH 内部协作、平台设置／发送和 Calendar | 原职责保持；只去确切重复，不顺带改变协议或引入全文前置 |

先补好本轮涉及的帮助和诊断，再删重复说明。优先只改文本归属，不因文档拆分重构 `componentOptions` 或全套 prompt 合成。若触及 `unifiedAgentGuide()` 的字符串替换锚点，验证精确替换范围；仅当本次修改确需时改为小片段拼接，不建设通用 prompt 引擎。

兼容检查必须覆盖旧 Room 角色快照和自定义角色：更新 `collaboration_defaults.go` 不会自动更新它们。不能仅因新模板已有某条约束，就从公共指南删除旧角色仍依赖的必要边界；此类内容保留短约束／直接帮助入口，收益不足可不删。不解析角色文字、模板名或用户消息来获得权限。

保留原 Session 固定指导与角色冻结机制，不重写保存角色、不强制轮换、不重放 prompt。新 Session／正常轮换使用适用的新公共文本与其原角色快照；恢复继续原指纹与快照合同。既有 S1d 未闭合项保持单列，平台路由若受影响则补验对应场景。

## 8. 实施阶段与独立出口

| 阶段 | 内容 | 主要边界 | 出口 |
| --- | --- | --- | --- |
| P0 短准备（已完成） | 固定相关工作区差异、消费者和可比较旧轨迹 | 现有协作／CLI 测试及 S4 提取器 | [真实问题样本与计量基线](implementation/agent-cognitive-load-reduction-p0.zh.md)已固定；组件失败单列，不先建新基础设施 |
| P1 诊断（已完成） | 具体缺项、字段和原恢复提示；CLI 必要保真 | acceptance.go、原 Diagnostic／Room 薄投影和局部 CLI | [P1 记录](implementation/agent-cognitive-load-reduction-p1.zh.md)：漏项可依据返回纠正；已确认／unknown／未应用保真；真实模型采用及成本仍待 P4 |
| P2a 局部指引（已完成） | 有事实依据的单项 status／相关成功返回指引 | 原 Agent 投影、服务边界 | [P2a 记录](implementation/agent-cognitive-load-reduction-p2a.zh.md)：无全量进度依赖、无新准入；保留原未决操作和恢复责任，模型失败及成本限制单列 |
| P2b 输入适配 | 独立子项：按需省略 original | acceptance_inputs／wire 适配 | 新旧完整语义及原 ID 恢复等价 |
| P3 指导去重（已完成） | 公共／现有角色／help 去重，检查旧角色与冻结恢复 | prompts、collaboration_defaults、现有 help／topic | [P3 记录](implementation/agent-cognitive-load-reduction-p3.zh.md)：统一公共指南减少 9.38%，新角色减少约 46%—48%；旧角色边界与冻结合同保留，模型不合规样本及收益限制单列 |
| P4 联合验收（已实施，补验收完成，采用门禁未全过） | 原闭环、故障恢复和实际成本对照 | 原隔离 S4 旅程和定向夹具 | [原 P4](implementation/agent-cognitive-load-reduction-p4.zh.md)固定组合完整业务闭环通过；[补验收](implementation/agent-cognitive-load-reduction-p4-followup.zh.md)固定 36 个 Session，候选漏项／JSON 完整门禁各 1/3，结束／待完成／unknown／原请求恢复各 3/3；完整原生恢复探针仍未补齐，成本收益未证明 |

推荐 `P0 → P1 → P2 → P3 → P4`；每项同步帮助与验证。P2 两个子项可分别验收，省略 original 不构成其他工作的硬前置。局部指引覆盖足够即可结束该阶段，不要求扩展到全部操作；不以完整 JSON 错误或更多字段作为完成标准。

现有故障修复按其原交付单独核验，不与本方案互相冒领验收；共享文件按实际最新工作区顺序集成，不覆盖其他修改。

## 9. 验收与复杂度停止条件

### 9.1 必要确定性验证

| 范围 | 要求 |
| --- | --- |
| 缺项／错项 | 准确 missing indices、无项目／重复／越界／错原文、输出不完整说明；诊断不自动生成业务证据 |
| 原定位 | digest／delivery／Assignment 不匹配拒绝；index 缺失／null／0 区分；显式 original 和省略严格区分 |
| 原 ID／并发 | 旧结论在返工、目标前移、暂停、结束、重启后仍恢复原结果；改变证据冲突，展开后状态变化仍拒绝 |
| 成熟业务规则 | 独立检查、全部原未验证项、失败结论、target_input、epoch、版本和角色校验不放宽 |
| 指引与可见性 | 不新增远端读取／全量 ProgressInput／工具准备；worker 不读 peer 私有材料；不宣称全局完成或绕过控制 |
| 恢复 | 原读取重试预算不变，写入不重放；applied／attempt_saved／unknown／not_applied 保真，不另建恢复 owner |
| 指导 | 默认／自定义／旧角色快照、HTTP／CLI 输入、Computer 条件及冻结恢复正确，必要约束仍可取得 |

复用 `acceptance_inputs_test.go`、代码验收、Agent 投影、诊断／CLI、角色／factory／恢复及 Scion Review 测试，按变更补可观察行为。涉及并发与恢复的部分跑相应 race；不为纯文案逐句写镜像测试。

### 9.2 模型与原链路验收

局部阶段先跑相关真实 Agent＋可控平台场景，不每个小改都重跑全套远端流程。联合阶段复用真实 DSH／固定归档及原隔离 Hub／Scion 旅程，覆盖：

1. 正常作者交付、独立验收、Review／合入、结果独立验收、原生完成和物理结清；已有最终授权不重复询问。
2. 漏项后按准确诊断补齐；无 unverified 不造项目；省略 original 子项若实施，覆盖多行／非 ASCII／同文不同位置。
3. 原响应丢失、确认读取暂时失败、unknown、已确认但继续受阻、返工后旧 ID 恢复；不换 ID 重放。
4. 结束／归档 worker、暂停／撤权、最新人类取消及 Session 恢复；不反复发无效消息或重做已确认动作。

使用相同模型、后端、角色、任务、Workspace 指令与故障条件对照。重点漏项／结束重试场景各计划三次独立样本；完整真实平台闭环在整合后执行，是否追加由变更和失败证据决定。保留全部失败及人工介入，不以一次通过或小样本报告统计稳定性。

真实模型＋fixture、真实平台、浏览器与 Linux 等部署组合分开声明；不将组件验证等同原生链路验收。外部写入仅使用已有隔离验收流程的指定测试对象及授权；实施方案本身不授权操作真实业务任务或升级日常服务。

### 9.3 度量与停止条件

- 分别记录模型工具调用与展开后的 TeamX CLI／原生命令；shell 批处理和循环不能隐藏次数。
- 单列无效重复、status／overview、help／Skill／发现、必要恢复和额外人类介入；合法同 ID 恢复不算无效重试。
- 记录实际 Instructions、动态输入、schema、参数和全部工具文本结果的字节数；可取得时记录真实 token usage，不由字节推算费用。
- 采用前必须通过相关合同及固定组合原闭环；定向样本不连续重试未修正拒绝、不反复向结束 worker 发消息、不重放 unknown 或索取已存在授权。
- 正常路径无新增固定前置；成本升高须逐次解释，不能用提示词缩短掩盖新 help／查询。只证明正确性时如实标记收益未证明。
- 若收益需要再建状态机、复制准入、增加持久状态、全量聚合查询或改变原责任，停止该扩展，保留原合同和已验证局部改进。提示词删减若使旧角色失去约束或调用退化，撤回对应删减。

## 10. 兼容、发布与交付

完整旧验收请求、原输出定位和原持久记录保留，不改变 DeliveryDigest、稳定操作 ID 或历史 schema。若实施 original 省略，CLI／服务配套发布；旧服务不支持时明确错误，不隐式改 payload／换 ID 试探。帮助保留完整输入路径，旧 Session 无需使用新简化才能继续工作。

回退不得丢失新请求的原 ID 恢复能力；输入适配如已投入使用，保留其薄解析支持或先证明不会遗留待恢复请求。新简化不会删除完整持久证据，历史仍由原 detail／回执入口读取。

交付记录只需清楚列出：相关代码基线、实际修改合同／帮助、局部及联合验证、失败和人工介入、真实适用组合、剩余未验证项。Mac／Linux 日常服务是否采用新版本单独说明，不把隔离验收当作已部署。当前 P1／P2a／P3／P4 及定向补验收未由本轮部署或提交；P4 采用门禁未全过，不能用业务闭环通过替代模型指令审查。补验收的两处新文本只具有其定向证据；没有重跑完整原生旅程，不与原 source03／archive03 混用。

Inbox／History 解释、工具发现字段、Computer Schema／重叠工具和 DSH 工具选择保持后续独立评估，不作为本轮前置。必要的局部改进完成即可交付，不再以统一全平台或全流程为终点。
