# Collaboration 与 Scion 的 Agent 接口简化方案

日期：2026-12-11。状态：**S0、S1、S2a/S2b 与 S3a/S3b 已实施；S4 已在固定 macOS arm64 个人 standard 组合完成综合验收，已存在的启动简化作为基线保留**。基线见 [S0 实施记录](implementation/collaboration-scion-agent-simplification-s0.zh.md)，本地验证、首次失败及构建/部署边界见 [S1 实施记录](implementation/collaboration-scion-agent-simplification-s1.zh.md)；消息业务目标、兼容与恢复验证见 [S2a 实施记录](implementation/collaboration-scion-agent-simplification-s2a.zh.md)；原问题短引用、原 owner 与 notice 恢复见 [S2b 实施记录](implementation/collaboration-scion-agent-simplification-s2b.zh.md)；发布/交付装配、幂等兼容及模型验证见 [S3a 实施记录](implementation/collaboration-scion-agent-simplification-s3a.zh.md)；有限验收、完整 subject 边界、恢复与模型证据见 [S3b 实施记录](implementation/collaboration-scion-agent-simplification-s3b.zh.md)。

S4 的最终归档、真实模型 / Hub / 浏览器 / 重启、首次失败与修正见 [S4 实施记录](implementation/collaboration-scion-agent-simplification-s4.zh.md)。结论限定于固定官方 retained-claim 组合；既有平台根 Skill 大小检查失败和模型纠错单列保留，不代表仓库全绿或日常服务已采用。

本文基于当前工作区代码梳理，最新复核 HEAD 为 `694e083 feat: simplify collaboration startup`；启动输入/返回、账号选择恢复、`integration_id`、指导及验收用例已包含在该提交中。本文同时按实际文件核对后续范围，开发前须重新检查提交与工作区差异。本文不授权修改运行中的协作、重新派发任务、平台写入、服务升级或 Session 轮换。

## 1. 目标与范围

让 Agent 主要负责理解要求、编写代码、执行检查、说明证据和作出技术判断；将准确身份解析、保存记录装配、目标校验、状态归类和可执行路径判断交给已有后端。

本轮统一整理 collaboration 和 Scion 的提示词、工具参数、返回、帮助及恢复指导。不是只缩短文案，也不另建工作流引擎、通用 Agent 框架或一套 Scion 命令体系。继续使用 `teamx collaboration …`、`teamx tools run ENTRY …` 及原有 Runner、账本、平台适配和调用结算。

范围覆盖源会话启动与生命周期查询、Lead/worker 沟通、问题发布、代码发布、Review、delivery、独立验收、返工、合入和完成。启动已经实现的简化主要做一致性检查，开发重点放在执行阶段；本轮不简化 end/delete 的准确目标输入，不开发旧 Room/Session 的指导迁移。

完成标准是：正常流程少拼参数、少读无关帮助，参数错误能就地纠正，恢复时仍能找到准确原操作和证据。减少 token 是结果之一，不以删除业务事实或放宽校验换取。

### 1.1 收紧后的实施边界

| 本轮实施 | 本轮保留或后置 |
| --- | --- |
| 指导去重、独立子命令帮助、准确本地拒绝诊断、受管 Scion topic | 不重做启动、不另建命令体系或动态指导框架 |
| 消息业务目标解析、Assignment 内原问题引用解析 | 不新增路由账本、全局问题索引或跨成员通用搜索 |
| 发布/交付的准确保存记录装配；普通作者版本和合入结果的有限验收简化 | 目标输入相关作者检查保留原完整 subject，不以 Review 操作 ID 替代受检目标版本 |
| 沿现有 ExecutionView/Progress 做局部展示整理 | 不新增下一步规则引擎；历史裁剪和 detail 入口不作为首轮必做项 |
| 同一业务 owner 下的必要输入适配和现有 Session 调用兼容 | 不新增简化请求账本；不自动迁移、覆盖或轮换已有 Room/Session |

默认链路保持为：`Agent 紧凑请求 → 原认证/权限与准确记录解析 → 原完整业务请求 → 原 Runner/平台 Call/结算 → 原持久回执`。简化层不取得派发、合入、完成或恢复的独立决定权。若某项省字段必须依赖新的持久状态、全局索引或另一套生命周期管理，本轮保留原字段。

## 2. S0 基线代码与已确认的问题

以下表格保留 S0 的问题基线；S1 已完成的帮助、指导及本地拒绝诊断见实施记录，S2a 消息业务目标与 S2b 原问题引用已实施；S3a 发布/交付与 S3b 有限验收合同已实施。

| 位置 | S0 基线事实 | 本轮处理 |
| --- | --- | --- |
| `internal/room/collaboration_launch_input.go`、`collaboration_conversation.go`、`collaboration_launch_output.go`、`collaboration_launch_status.go` | 最新工作区已有单一 launch 入口、链接/账号/默认策略/唯一集成目标解析、字符串 integration_id、紧凑卡片回执，以及原 launch ID 的账号选择恢复 | 作为已有基线复用；本轮只做一致性与回归，不重做启动流程或另建选择/恢复状态 |
| `internal/room/collaboration_cli.go`、`collaboration_help.go` | 根帮助包含大量操作细节；message、question 等多个子命令仍返回根帮助；根帮助还叠加完整验收指导 | 根帮助做目录，子命令只讲本命令；必要的阶段约束跟随对应步骤 |
| `internal/room/prompts/agent-guide.md`、`collaboration_defaults.go`、`internal/platform/tool/skills/usage/SKILL.md` | 公共指南、产品说明、Lead/worker 角色和代码流程重复解释协作内部合同 | 按公共规则、角色职责、命令帮助分工去重，同步检查实际 Session 指导合成 |
| `internal/app/builtinplatforms/scion/guidance/`、`workspace.go` | 普通与受限 Skill 分流；最新 Scion Skill 已同步 launch 短路径，但通用正文仍含 `--repo`、原生 land/Review 写入等受管代码协作不可用的示例 | 保留已有启动指导，重点分开受管执行指导；沿用已有 topic/指导装配，普通 Room 保留原生能力 |
| `internal/platform/scion/code_arguments.go` | 受管代码策略禁止仓库覆盖和原生 Review 写入；`review create --help` 也被拒，`help review create` 则可通过 | 明确帮助请求与执行准入的边界，提供 TeamX 场景说明，拒绝时给出正确受管入口 |
| `internal/room/tools.go`、`tools_builtin.go`、`service.go` | `managed_code_write_required` 等普通错误未被转换为准确可披露诊断，可能退化成 `operation failed; Outcome may be uncertain` | 在本地拒绝点生成结构化诊断，不改写真正的原生结果未知 |
| `internal/room/collaboration_coordination.go` | 消息要求 Agent 同时提交目标 Assignment 和 Membership；空 Assignment 特指 Lead | Agent 提交业务目标，后端恢复并冻结准确目标身份 |
| `internal/app/collaboration/{code_publication,code_review,acceptance,code_acceptance}.go`、`taskapi/tasks.go` | 发布重复提交仓库身份；delivery 复制完整 Review 快照；作者验收区分 SameCandidate 和目标输入相关的 SameVersion | 从准确保存引用恢复可确定的字段；目标输入相关作者验收保留完整 subject，继续使用原校验 |
| `internal/app/collaboration/task_progress.go`、`execution.go`、`internal/room/collaboration_progress.go` | 已有 ExecutionView、TaskProgress.Reasons/Next；每次 save 都推进 Execution.Revision | 直接复用既有分类和 Next 结构，不再增加另一套 next_owner/next_action 计算；保留版本前置条件 |

### 2.1 本次故障应如何进入设计

对 `teamx-demo-epic-20` 原始记录的排查发现：

- worker 查询 Review 时携带受管策略禁止的 `--repo`，校验在 TeamX 本地拒绝；改成无仓库覆盖的 `review ls` 可通过参数准入。另两次所谓远端探测使用了不被当前受管入口接受的 `op-status`、`repo info`。这些拒绝本身不能证明 Hub 断连。
- worker 发给 Lead 的消息未提供有效目标 Membership；Lead 发给 worker 时把目标 Assignment 留空，触发目标校验。不能据此认定定向消息通道损坏。
- Room 实际 `session_max_turns=16`。Lead 将临时诊断输出中的字符串长度 `2` 当成配置值，并进一步错误推导出“回合耗尽”。会话轮换阈值也不是任务总回合上限。
- #21 已有 published 记录，但没有保存的 Review 和 delivery，因此后续依赖继续等待。该依赖规则需要保留。

这是一条“调用错误 → 不准确诊断 → Agent 误判 → 未完成纠错就请求人工处理”的链路。方案同时修工具契约、指导和错误，不能只要求模型更仔细。以上结论来自记录和本地参数复现，不代表重新完成过真实 Hub/模型验收。

### 2.2 最新代码带来的范围收敛

启动短路径的代码与说明见 [协作启动的单一入口](implementation/collaboration-launch-entry.zh.md)。本次复核确认以下内容已存在，后续阶段应复用而非再次实施：

- **入参归一化**：正常请求使用 `source_seq + task_url`；用户指定集成任务时使用字符串 `integration_id`，后端在原范围内构造和核验准确引用。完整 root/integration 输入仍可用，同时提供必须一致。唯一终点可默认选择，歧义沿用启动卡片。
- **原记录优先**：已保存启动、原卡片及账号选择保留其身份、选择和控制结果。账号选择完成后继续原 ID/输入；同原 ID 下取消或过期优先于新增连接/显式补账号。确认后的原卡片请求可读取当前保存结果，不重新创建或恢复执行。跨 ID 防绕过仍须按原人类请求去重规则验证，不能仅凭同 ID 取消用例推定所有分支已验收。
- **回执收敛**：CLI 的 launch/launch-status 已用 `writeCollaborationLaunchOutput` 输出启动卡片的紧凑状态，保留 `missing_fields`、`selection`、`effects`、`query`、`next_action`、Room/链接等必要信息；浏览器仍用完整卡片。`launch-status --id` 可以恢复创建 Room 前的原账号选择，不应要求先出现 Room。
- **及时回复**：`dispatch_enabled` 后源 Agent 应立即发送准确 Room 链接并结束本轮；已知 `not_applied` 且所有效果均为 `not_started` 时应报告阻塞并结束，不作无效轮询。只有部分准备/失败或真实不确定性才需要原操作查询/恢复，后续 worker 进度由目标 Room 的 Lead 负责。
- **S0 时的指导缺口**：当时 launch 专属帮助及 agent-guide、usage、platforms、Scion Skill 已同步正常启动入口，但根/执行帮助、消息/交付/验收合同和受管 Scion 拒绝诊断仍待简化。当前帮助、指导与本地拒绝诊断已在 S1 实施，消息业务目标与原问题引用已分别在 S2a / S2b 实施，发布/交付装配已在 S3a 实施；有限验收合同已在 S3b 实施。

上述启动实现现已包含在 `694e083`。启动实施记录已报告真实 DSH 成功启动 3/3、空仓库阻塞 3/3，以及定向检查结果；平台事实来自隔离合成 Scion 子进程/HTTP，不是真实 Hub 写入。这里引用仓库既有记录，不是本轮重新验收，也不据此报告 Mac/Linux 日常服务已采用。

## 3. 责任划分与保留边界

| 内容 | 后端负责 | Agent 负责 |
| --- | --- | --- |
| 操作身份与目标 | 从认证执行上下文、冻结 Definition、Assignment 和保存记录恢复完整身份；拒绝歧义和跨边界访问 | 选择要处理的准确任务或收件方，提供正文 |
| 发布与交付 | 恢复仓库、准备分支、初始基线、保存的 publication/Review 快照；重新校验远端准确版本 | 明确提交的实际 commit，给出改动说明、实际测试记录、未验证事项 |
| 独立验收 | 恢复被验对象，绑定认证 reviewer，校验阶段、版本、失效与原责任 | 在合法独立目录真正执行检查，报告结果，判断要求是否满足 |
| 流程推进 | 维护 claim、原生调用、账本、结算、阶段和依赖；按已有规则判断允许的下一步 | 依据真实证据提交验收、返工或合入请求；解释有意义的阻塞 |
| 人类决定 | 验证真实来源、作者、范围及对应原问题；保留 pause/stop/end 与未知结果边界 | 只就不能自行解决的实际业务决定提问 |

后端能从准确既有记录唯一恢复的身份、快照和关联不再让模型重复输入；无法唯一恢复的实际受检目标输入仍需显式提交。后端不能生成“测试通过”、独立审查充分性、未明确授予的合并授权，也不能把外部文本证据升级为受管执行证明。

以下约束贯穿全部阶段：

1. 同一稳定 ID 的重试复用原输入和原回执；完成认证与原记录访问校验后，原操作查重先于重新解析当前状态。未知写入不换 ID、不重放、不重认领。
2. 保留原 Assignment、Membership、初始基线、Review 和责任代次；不能因“简化”把旧操作指向新成员或最新版本。
3. 身份、授权、版本、原生条件和物理结算仍由原 owner 校验；暂停、撤权、接管和失效结论照常阻断。
4. public discussion、定向消息、正式问题和 request_changes 的业务区别保留。普通消息不能重新开放已交付的编码阶段。
5. published、Review 已保存、delivery、作者版本验收、实际合入、合入结果验收、原生完成和本地结清仍是不同事实。
6. 普通 Room 的 Scion 原生工作流及平台特有语义保留；受管代码协作的规则仅作用于准确的受管场景。

## 4. 提示词、Skill 和帮助的统一设计

### 4.1 各层只承担一种主要职责

| 层 | 保留内容 | 移至按需帮助的内容 |
| --- | --- | --- |
| 公共 agent-guide | 身份、输入读取、公开/定向沟通区别、证据真实性及授权边界；协作提供简短入口 | 完整参数结构、所有 code-policy 分支和平台底层恢复细节 |
| Lead 角色 | 查看进度；独立检查准确版本；提交技术判断；汇报实际阻塞和人类决定 | worker 发布参数、Scion claim/凭据实现、多阶段长示例 |
| worker 角色 | 在自己的目录实现和测试；publish → review → delivery；提交真实未验证项 | Lead 的合入、结果验收和最终完成参数 |
| Scion 工具指导 | 当前入口的执行位置、仓库/账号绑定、可用读写边界，以及对应工作流入口 | 与当前受管模式冲突的原生开发示例 |
| 子命令帮助 | 用途、角色、必要参数、一个准确示例、关键返回和直接相关的恢复规则 | 其他子命令的完整合同 |
| 产品 usage Skill | 从真实 UI/会话入口说明用户如何启动、查看、结束协作 | Agent 需要复制的内部身份、快照和长技术验收流程 |

根 `collaboration --help` 只返回按 source/worker/Lead/operator 职责标记的目录和必要公共规则。保留最新 `launch --help` 的正常路径与回执行为，不恢复强制 plan 或让 Agent 拼 code_policy 的旧流程。其他子命令不再回退到整份根帮助；`message`、`question`、`question_read`、`publish_question`、`checkpoint`、控制类命令都需要独立帮助。`acceptance`/`finish` 的代码策略补充放在对应帮助，不附加到所有帮助后面。

保持 CLI 帮助离线可读。没有认证上下文时显示带适用条件的静态帮助，不能声称当前账号或当前阶段可执行；实际工具执行仍以服务端准入为准。已知准确 ENTRY 和已读指导直接复用，不强制每一步重新 list/skill。

### 4.2 Scion 指导按执行场景一致

沿用 `guidance.ToolText.Topics`，在 Scion 扩展声明受管代码协作 topic，例如 `managed-code`；公共入口用很短的说明引导到准确 topic。工具目录和角色指导直接提供该 topic，不要求先读完整 Skill 再发现它。最新 platforms Skill 已把 claim/凭据细节指向平台 Skill，保留这个归属，不再把 Scion 实现细节复制回公共指导。

至少区分：普通 Room 原生开发、无工作副本的远端访问、受限环境下已准备工作副本、显式 code-policy 协作。受管代码指导必须明确仓库已绑定，示例使用 `tools run ENTRY review ls`，写入走现有 collaboration 入口。

首轮优先利用现有 topic 和已知协作上下文，不扩建通用规则引擎。若需要自动选择默认文案，只在现有工具指导交接处传递受管模式等最小事实；Scion 文案和 argv 知识留在 Scion 扩展，Room 负责认证及选择视图。检查 `guidance/` 公共声明、裁剪构建和未选择 Scion 的组合，避免把平台依赖带回核心。

自动选择默认文案不是本轮前置条件；若需要扩大公共声明或增加多个执行模式的动态组合，首轮直接使用已声明 topic 和明确入口。

### 4.3 帮助与准入使用一致分类

Scion 扩展明确识别“纯帮助请求”和“可执行请求”，支持实际需要的 `--help`、`help …` 位置；不能依赖“参数里出现 --help 就全部放行”。帮助调用不能夹带其他执行、仓库切换或文件访问。

受管模式查询原生写命令帮助时，返回适用边界和准确 TeamX 替代入口，必要时附原生语法说明。真实 `review create/push/land`、branch pointer 写入仍按原规则阻断。禁止的 `--repo` 不静默丢弃，也不为匹配旧示例放宽目标限制。

## 5. 工具入参的必要简化

以下为 S2 / S3 的 Agent 合同；§5.1 / §5.2 已分别在 S2a / S2b 实施，§5.3—5.4 已在 S3a 实施；§5.5 的有限验收简化已在 S3b 实施。版本与幂等继续遵守 §5.6，发布/Review 的准确 revision 诊断已随 S3a 补齐。内部 Runner、持久记录和浏览器/operator 合同继续保留准确完整数据。新增显式 DTO/转换函数放在原业务边界，不使用全局 JSON 字段删除或隐式 CLI 缓存。

### 5.1 定向消息：提交一个业务目标

保留 `--assignment` 表示当前关联任务，`--id` 表示稳定消息操作。正文改为以下两个互斥目标：

```json
{"target":{"kind":"lead"},"text":"实际进展或问题","shared":false}
```

```json
{"target":{"kind":"assignment","id":"准确目标 Assignment ID"},"text":"具体交接内容","shared":true}
```

服务端从当前冻结 Lead 或目标 Assignment 恢复完整 MemberIdentity，验证关联任务的 caller 权限、目标阶段及可报告性，再使用原 `AppendDirectedMessage` 发布。Lead 给某个 worker 发消息也必须选择对应 Assignment，避免空字符串特殊语义。

首次成功接纳固定实际收件 Membership 集合、关联 Assignment 和正文；重试使用原 Assignment 的历史身份和 directed 记录/receipt，不因任务重派、成员归档或 roster 变化重新路由。同 ID 改目标/正文冲突。继续复用原消息 key/digest 和保存正文，不增加“业务目标→当前成员”的持久映射或第二份路由回执；原事实不能准确恢复时明确拒绝，不选择替代成员。新旧目标字段同时出现拒绝，错误指出 `target`；不接受显示名称、昵称或自动挑选“当前最新 worker”。

只发给 Lead 的消息不再要求 Agent 填其 Membership。`shared` 仍只表示必要的 Lead 抄送，不扩大正文可见范围。

### 5.2 问题：通过原问题引用恢复 owner

保留保存原问题与公开发布的区别，首轮不合并成新的自动通知流程。`question` 的正文和稳定操作 ID仍由 caller 提供；`question_read`/`publish_question` 允许使用准确的 `question_ref`，后端在当前协作与 Assignment 内解析唯一的原 owner/object/unit。

复用现有 question 存储和 followup notice receipt；不能将 Lead 变成 worker 问题的作者。多重匹配、缺失、跨协作或不可见对象明确拒绝；答案仍通过真实 human 回复和原关联路径保存。

解析限定在该 Assignment 的 worker 和冻结 Lead 两个合法 owner 内：复用 `ensureAssignmentFollowup` 的对象/单元引用推导方式，直接读取现有保存单元并匹配 question_ref，经过原权限和发布准入后继续原流程。现有 `collaborationQuestionsLocked` 只枚举已有公开 notice receipt 的问题，不能直接作为首次 `publish_question` 的解析入口，否则未发布问题无法找到。不扫描所有 Room/成员、不新增全局索引，也不为解析先创建缺失单元。

`turn_number` 首轮保留。只有证明执行凭据唯一绑定本次回合后才可省略，不能按“服务端当前正运行的回合”猜测。若同一稳定 ID 重试跨 Session，优先恢复原问题而不是创建新问题。

### 5.3 发布：只重复提供必须由作者确认的版本

保留准确 `--assignment`、`--id`、`--revision`，Agent 输入可简化为：

```json
{"publish":{"expected_head":"完整 Scion ObjectId"}}
```

从原准备记录恢复 Repository/Branch/Directory，转换为现有 `PublishInput.ExpectedHead`。不能自动读取 HEAD 后替作者选择要发布的版本，也不能将短 ObjectId、分支名或标签当作准确版本。成功返回实际发布 head；发生重写时沿用现有重新检查要求。

### 5.4 Review 与 delivery：使用保存记录引用

现有 `review` 已只要求 publication_id、title/body，方向合理，保留。正常 worker 不需要为执行这一步先自行扫描原生 Review；首次创建、已有 Review 更新和未知写恢复由原 Review owner 控制。

delivery 使用保存的 publication 和 Review 操作引用代替复制完整 snapshot，例如：

```json
{
  "delivery": {
    "publication_id":"已保存发布 ID",
    "review_request_id":"已保存 Review 操作 ID",
    "commit":"实际检查和交付的完整 ObjectId",
    "changes":["实际改动路径"],
    "verification_refs":["真实作者检查记录"],
    "unverified":[],
    "notes":[]
  }
}
```

后端在原 Assignment 内解析准确的成功记录，恢复初始 base、branch、ReviewID、完整 ReviewSnapshot 和保存的依赖版本，生成现有 `taskapi.Delivery`。保留现有远端复读与一致性校验；commit 必须匹配选定 publication 和 Review head。

不使用“latest Review”自动装配；旧引用、不同 publication、未确认或 unknown 的 Review 请求都不能自动升级成当前交付。依赖版本只能来自原合法执行输入；如果确需更换依赖，沿用既有重验/返工流程。

修订交付继续显式提供 `supersedes_delivery_id` 和当前 revision；不因同一个 commit 或同一个任务就覆盖历史。普通非 code-policy 交付保留自身合同，不强制附加 Scion Review。

### 5.5 验收：按受检对象有限简化，保留目标输入证据

现有代码用 `SameCandidate` 表达准确作者版本，用 `SameVersion` 额外绑定目标分支输入。目标 tip 前进时，原 Review 操作 ID 和作者 commit 可能都没有变化，因此它们不能唯一证明目标相关检查使用的准确快照。首轮按以下三种情况处理，不统一删除 snapshot：

| 情况 | Agent 合同与后端装配 |
| --- | --- |
| author，全部检查只依赖作者代码自身 | 可用准确 delivery_id/digest、review_request_id 和实际受检 commit，由成功保存的原 Review 记录恢复完整 subject |
| author，任一检查 `target_input=true` | 保留现有完整 `subject.snapshot/version` 合同，明确实际受检目标输入；首轮不提供仅 Review ID/commit 的简写 |
| merge_result | 可用准确 delivery_id/digest、merge_request_id 和实际受检结果 commit，由该不可变成功合入回执恢复完整 subject |

阶段必须显式指定 `author` 或 `merge_result`，不按当前阶段静默选择。compact 与完整 subject 形状互斥，混合拒绝。转换层只装配确定性字段，继续使用原 validateCodeAcceptance、SameCandidate/SameVersion、epoch、远端核验和原 Runner 的保存路径；decision、checks、resolutions、summary 继续由真实检查与判断产生。

以下紧凑 author 示例仅适用于全部检查不依赖目标输入的情况：

```json
{
  "acceptance": {
    "delivery_id":"准确交付 ID",
    "delivery_digest":"所检查交付的 digest",
    "subject":{
      "stage":"author",
      "review_request_id":"所检查的保存 Review 操作 ID",
      "commit":"实际受检的完整 ObjectId"
    },
    "decision":"ready_for_review",
    "checks":[{
      "commit":"同一实际受检 ObjectId",
      "description":"实际执行的检查",
      "result":"passed",
      "source":"independent_execution",
      "evidence":["真实检查记录"],
      "required":true
    }],
    "resolutions":[],
    "summary":"基于检查结果的技术结论"
  }
}
```

合入结果验收的 subject 改为 `{"stage":"merge_result","merge_request_id":"准确合入操作 ID","commit":"实际受检的合入结果 ObjectId"}`，从该合入回执恢复原 Review snapshot。`resolutions=[]` 只适用于确实没有原始未验证项的情况；已有项继续按原 index/正文对应规则逐一处理。

紧凑 author 输入出现 `checks[].target_input=true` 时明确返回未执行的字段诊断，提示使用现有完整 subject 和准确受检快照；不能偷偷清除此标志，也不能替换成创建 Review 时的旧 target 或当前最新 target。完整输入继续允许对实际新目标输入重做检查，再交原 SameVersion 规则核验。首轮不新增快照注册表、快照索引或“读取最新快照后自动代填”的隐式链路；保留这部分必要字段不影响本轮阶段完成。

`independent_execution` 的本成员执行者由认证 reviewer 绑定，不要求模型拼接 `agent:ID/MEMBERSHIP`；对于真实外部人工报告保留明确来源/执行者，不能统一伪装成当前成员的受管执行。实际测试、失败项、未验证项及其解决理由仍由 Agent 如实提交。

`merge` 和 `finish` 现有 delivery_id/acceptance_id 已较紧凑，首轮保留明确引用。不要自动选择“最新 accepted”、自动把作者验收提升为合入结果验收，或把保存技术结论合并成自动合入/完成。

### 5.6 版本与幂等：首轮保留有意义的前置条件

本轮不把省略 `--revision` 后“服务端查询最新 revision 再执行”当作简化。Execution.Revision 会随维护保存增长，确实可能造成无关冲突，但它还承载了现有并发与原输入约束。

首轮同步做到：帮助明确 execution/control revision 的归属；状态和错误返回准确字段；重试先匹配原 ID/body/revision；紧凑输入转换不能修改原已保存 intent。服务端仍在原锁和 owner 内重新检查实际业务对象。

转换与重试顺序固定如下：

1. 先完成原认证和记录访问校验，取得准确原 Assignment/业务 owner。
2. 用稳定操作 ID 检查原 owner 是否已有 attempt/receipt；已有时依其保存的准确输入、引用和原结果处理，不再用当前最新 publication、Review、roster 或配置生成请求。
3. 新请求仅从显式选定且已成功保存的记录装配完整输入，交原 Publish/Review/DeliverRevision/Accept 等方法校验、保存和执行。跨远端读取的原锁释放/重校验、取消和结算规则不变。
4. 同 ID 的紧凑/完整请求，最终仍由原 owner 比较其规范化完整业务输入及原 revision；换正文、版本或实际目标不得因“自动补齐”而通过。无法证明等价时拒绝或保留完整合同。

原发布、Review、交付、验收和定向消息账本继续是唯一事实来源。不能为了记录转换结果，再保存一份简化请求状态、重试计数或操作结果。

如验收证明维护冲突仍阻碍正常流程，再单独设计按准确业务对象版本绑定的前置条件，只忽略已证明无业务影响的维护变化；范围/约束、责任、交付、Review、验收失效与人类控制必须继续冲突。不能通过自动刷新、盲重试或新增隐式全局上下文绕过。这项不是首轮简化的前置工程。

### 5.7 源会话启动、结束与删除

启动沿用当前工作区已有的 `source_seq + task_url + 必要业务选择` 短路径。用户明确指定终点时提交 `integration_id` 字符串（如 `"28"`），不传 URL/对象，也不要求先 plan 再拼完整 TaskRef；未指定时保留唯一终点推导/歧义卡片。缺失选择沿用原卡片和稳定 ID，不能为“更自动”推断人类尚未决定的交付范围或最终合并许可。

源会话必须沿用当前回执的职责边界：

| 结果 | 源 Agent 的正常行为 |
| --- | --- |
| `needs_input` | 只补充 `missing_fields` 对应的用户信息；如有 `selection` 则使用原账号卡片，完成后继续原 launch ID/输入 |
| `awaiting_confirmation` | 原用户在原启动卡片确认；不通过新 ID 或省略确认绕过 |
| `dispatch_enabled` | 立即通过 send 发布准确 `room_link` 和启动结果，结束本轮；不 sleep、不等 worker、不查原生 workbench |
| 明确 `not_applied` 且所有 `effects` 均为 `not_started` | 报告具体 blocker，结束本轮；不额外轮询 launch-status 或重试未变化的前置条件 |
| 部分准备、部分失败或结果未知 | 保留原 ID、输入和已创建目标，必要时按 `query` 查询/恢复，不推断整项未执行 |
| 原选择取消/过期，或已有暂停/结束/删除结果 | 报告真实结果，保留原控制和责任，不通过简化自动重启 |

只有当实际回执证明全未开始时才能使用第四行；普通读取失败或某一阶段失败不能类推成全无副作用。用户后来明确追问进度时可按现有权限查询；这与启动成功后主动等待 worker 不同。

`launch-status` 继续通过原 launch ID 或源消息序号查询已保存启动；创建 Room 前的账号选择恢复沿用当前原 launch ID 入口，不承诺仅凭 source_seq 就能恢复所有前置选择。多条历史匹配保留明确候选，不自动挑选一个目标；成功、pending、结束、删除与不可核验的结果不能统一成一个布尔值。

结束/删除首轮保留当前完整 target RoomIdentity、原 launch_id、真实人类 source_seq、稳定操作 ID 和首个预期 control revision；只整理帮助，不改变入参和恢复合同。删除恢复还依赖可能已部分移除目标的最小持久证据，省略 target 会扩大路径与兼容范围，对本次执行阶段故障的收益有限，因此后置。

结束和删除保留独立意图、原控制 owner 及既有结清过程，不合成一个万能操作。重试仍读取原 end/delete receipt、首个预期版本和固定目标；删除后的查询使用最小保留证据，不能因目标文件不存在就重建或认定删除成功。将来只有实际轨迹证明目标复制是重复故障来源时，再单独评估省略 target 的收益及各删除阶段的准确恢复，不作为 S1—S4 的完成条件。

## 6. 状态、返回与错误

### 6.1 Agent 状态视图

复用现有 ExecutionView 和 progress 分类逻辑，增加明确 Agent 投影。启动已有 `writeCollaborationLaunchOutput` 的按用途投影可以作为实现参照，不另加全局 JSON 过滤器，也不要求源 Agent 对已精简回执执行 head、字符切片或 Python 过滤。执行阶段默认提供：准确任务与 Assignment、当前阶段/运行状态、原始 waiting 或诊断、观测时间与 stale、当前 publication/Review/delivery/验收/merge/完成引用、原操作恢复信息、下一责任人及允许的下一步。

下一责任人与动作直接复用 `task_progress.go` 的 `TaskProgress.Reasons`、`TaskProgress.Next` 和原 `ProjectProgress`。Room/CLI 仅将其投影到可见结果，不重新推导相同业务阶段、不另建 next_owner/next_action 字段与平行判断规则。原分类确有缺项时只在原分类函数补齐，并让原有消费方共用。

原 Next 应能区分 worker 继续执行、Lead 独立核验/技术处理、等待依赖或原生结果、operator 恢复及真实人类授权。unknown 仍关联原 ID 的只读恢复；提示不是授权或可执行脚本，实际操作继续走原准入，不保证执行时一定通过。

当前业务要求、补充约束、全部 unresolved unverified 项、失败检查和未解决操作不能被摘要删掉。首轮仅移除经逐项验证无决策影响的重复表示，保留现有历史读取能力；`status --detail`、历史裁剪和新分页协议不作为必做项。只有测量证明默认历史明显影响正常调用时，才另列字段清单及完整补读设计；不能先隐藏历史再补接口，也不能仅保留 unknown 而丢失成功写入去重依据。不截断正文来省 token。

给 worker 和 Lead 的可见范围继续分离；详细读取不扩大私有消息、凭据或 claim handle 访问。浏览器和 operator 不被动切换成 Agent 精简输出。

回合信息从 MemberAgent/SessionTurns 取得，显示 `used`、`limit`、累计值及实际是否需要轮换；不能由模型读取私有配置后诊断。若读取不到实时运行状态，应明确 unknown，而不是把 idle、turn ended 或计数等同于预算耗尽。

### 6.2 错误必须说明实际执行边界

复用已有 `apiError`、`requestDiagnostic`、`platformtools.Diagnostic` 和 collaboration Diagnostic，按拒绝发生点转换。不要通过字符串猜测所有平台错误，也不直接返回可能含凭据的原始 stderr。

| 情况 | 返回与指导 |
| --- | --- |
| 禁止的仓库覆盖/原生受管写入、缺失目标、互斥字段、非法 stage | 稳定 reason + field，明确本次 `not_applied`，给出准确示例或 TeamX 命令 |
| 引用不属于本 Assignment、目标不合法或无权限 | 准确字段与安全提示，不泄露其他成员对象；保持原拒绝语义 |
| revision/交付/Review 已变化 | conflict，说明需重读哪个对象；不自动刷新后重发 |
| 已有本地 intent 或同 ID 操作 | 原 ID、实际保存阶段、是否开始原生调用及原恢复入口，不能一律说整项未执行 |
| 只读查询失败 | 描述读取失败和已知原因；不据此声称写结果未知或 Hub 故障 |
| 原生写已开始但未确认结果 | unknown，保留原意图及 operator 只读 reconcile，禁止另发写入 |
| 暂停、工具撤权、责任丢失、物理结算未完成 | 原 owner 与对应恢复入口；技术消息/验收不解除限制 |

示意返回：

```json
{
  "code":"request",
  "reason":"managed_repository_override",
  "field":"args.--repo",
  "outcome":"not_applied",
  "message":"此协作已绑定仓库，不能覆盖。",
  "hint":"去掉 --repo；查询使用 tools run ENTRY review ls。"
}
```

`not_applied` 只在本次尚未保存业务变化或发出原生操作时使用；原本已有保存 intent 的场景返回其真实状态。真正 unknown 不为方便重试而降级。正常成功回执保留足够的准确目标、实际版本和链接，能直接汇报，不要求强制重复查询。

## 7. 实现归属、兼容与现有协作

| 层 | 预期修改 |
| --- | --- |
| Room/Agent 边界 | `collaboration_cli.go`、`collaboration_coordination.go`、`collaboration_execution.go`、`collaboration_progress.go`：小型紧凑入参解析、准确记录装配、原 Progress 投影和命令帮助路由；不复制完整业务校验 |
| 共享协作 owner | `internal/app/collaboration/`：仅补必要的原操作查重/准确记录解析入口，复用现有 Publish/Review/DeliverRevision/Accept/Merge/Finish 和原账本；保持各方法的状态转换、锁、远端前置检查、取消与结算职责 |
| Scion 扩展 | `internal/platform/scion/code_arguments.go`、`internal/app/builtinplatforms/scion/process.go` 及 `guidance/`：argv 分类、场景指导和可披露拒绝原因 |
| 公共指导与角色 | agent-guide、collaboration_defaults、usage Skill、Scion Workspace 指导：同步新的正常步骤和精确帮助入口，去掉冲突示例 |
| 返回适配 | 复用现有错误/投影机制；确有需要才增加局部 DTO，不对全产品做批量字段改名 |

保留原内部持久结构及人类控制接口。Agent 新旧输入在同一适配层转为原合同，复用唯一业务处理器；两种形状混用拒绝，旧输入继续完整校验。目标输入相关作者验收的完整 subject 是本轮正式保留的合同，不是等待删除的兼容分支。其余旧形状只为冻结指导提供必要过渡，退出条件是已知调用方/历史重试验证完成，不能为了兼容建立两套状态机，也不为退出兼容强制迁移现有 Session。

`collaboration_defaults.go` 的角色文字会冻结进 Room，`dsh.go` 将公共指南、角色和 Workspace 指导合成进 Session；只改模板不能声称现有 Room 已使用新指导。开发必须区分：新 Room、新 Session、恢复中的 Session，以及已有人类自定义 instructions。

首轮不批量覆盖 Room 配置、不自动轮换 Session、不修改用户角色，也不开发内置指导版本识别/迁移工具。新建 Room 使用新角色模板；已有 Room 正常创建新 Session 时只按现有合成规则取得当前公共/Workspace 指导，Room 内冻结的角色文字仍保留。恢复中的已有 Session 保留原冻结指导，可读取当前帮助并沿兼容入口调用。分别验证这些实际行为，不把模板更新或正常新建 Session 报告为已有 Room 的全部角色指导已更新。若旧文字持续导致已证明的调用障碍，再单独设计采用路径，不作为本轮前置条件。

## 8. 开发顺序与阶段完成条件

保留 S1—S4 四个里程碑，S2/S3 各分为两个可独立交付单元；不继续拆到单个 DTO、帮助文件或内部函数。S0 是实施前的短准备，不是另建基础设施或重新做一轮全面调研。

| 阶段/单元 | 接入前提 | 范围与完成条件 |
| --- | --- | --- |
| S0：短准备（已完成） | 当前代码可核对 | 已固定提交与相关工作区差异，记录 §2.2 启动实现、原失败及纠正、所用验收组合和部署边界；见 [S0 实施记录](implementation/collaboration-scion-agent-simplification-s0.zh.md)。未重做启动流程或新增底座工程 |
| S1：执行指导、帮助和准确错误（已实施） | S0 | 实施及局部验证见 [S1 记录](implementation/collaboration-scion-agent-simplification-s1.zh.md)，真实行为综合验收仍归 S4。保留启动短路径；收敛根/执行子命令帮助、Scion 受管 topic、帮助准入及本地拒绝诊断，并同步角色指导。准确解释参数/身份/回合问题，不将本地拒绝误报为 Hub 故障；原写限制和启动及时反馈不回退 |
| S2a：消息业务目标（已实施） | S1 的公共指导/诊断约定确定 | §5.1 已接入原消息发布及 key/digest；worker→Lead、Lead→worker、peer/shared、旧合同互通、错目标拒绝、归档/新身份/清理正文/重启恢复见 [S2a 记录](implementation/collaboration-scion-agent-simplification-s2a.zh.md)。新建角色模板与当前帮助已同步，已有 Room/Session 不迁移；不代表 S2b 或 S4 完成 |
| S2b：原问题引用解析（已实施） | S1；不依赖 S2a 或 S3a | §5.2 已接入原问题读取/发布：在该 Assignment 原 worker 与冻结 Lead 内解析保存问题，未公开问题可首次发布；并发、旧合同、真实答复和原 owner 恢复见 [S2b 记录](implementation/collaboration-scion-agent-simplification-s2b.zh.md)。保留实际 turn_number 和原权限，不新增问题索引/请求账本；不代表 S4 完成 |
| S3a：发布与交付装配（已实施） | S1；推荐先完成 S2a，但无硬业务依赖 | §5.3—5.4 已接入原 Runner：发布提交完整 commit，交付选择成功 publication / Review 操作引用。新旧输入、原回执、错引用、漂移、unknown、依赖与返工/重启验证见 [S3a 记录](implementation/collaboration-scion-agent-simplification-s3a.zh.md)。真实模型路径通过，保留原 Review 与 revision 门禁；不代表 S3b / S4 或日常服务已采用 |
| S3b：有限验收简化（已实施） | 推荐在 S3a 通过后接入；不等待 S2b | §5.5 已接入原 Accept：普通 author / merge_result 从准确成功操作恢复 subject；target_input=true author 保留完整 subject。新旧输入、原 ID、返工/重启、目标前移、独立验收及真实模型 author 路径见 [S3b 记录](implementation/collaboration-scion-agent-simplification-s3b.zh.md)。SameCandidate/SameVersion、epoch、原 revision 和独立验收门禁不变；不代表 S4 或日常服务采用 |
| S4：综合验收（固定组合已完成） | S1、S2a、S2b、S3a、S3b 的各自验收通过 | 复用隔离 P4 归档旅程，真实源 / worker / Lead 完成 3/3、正式返工、原完整输入同 ID 恢复、准确最终合入、独立结果验收、原生完成 / 物理结清、浏览器及只读重启；见 [S4 记录](implementation/collaboration-scion-agent-simplification-s4.zh.md)。修正代码汇报准入、删除后人类重试、登录静态依赖及已保存最终授权的指导；保留原业务门禁。Mac / Linux 日常服务未由本轮升级，其他部署组合未验收 |

每个增量都必须同时具备解析、原校验、相应帮助、回执和针对性验证，不先删字段再补后端。指导随该增量同步，不先全面替换为尚不可用的未来参数。只要正常路径已简化且原业务门禁保留，就可结束该单元，不以移除全部快照、所有版本字段或历史为完成目标。

针对性验证贯穿每个增量：先证明其输入/输出和恢复等价，再做该路径必要的真实 Agent 检查，不把所有验证推迟到 S4。S4 验证合在一起后的完整业务闭环，不能被若干独立用例简单相加替代。S4 以前仅报告对应路径已验证，不宣称整体协作稳定性已提高；部分单元完成不等于整个 S2/S3 里程碑完成。

开发不顺带更换 Scion 版本或 provider、不重新启动截图中的协作，也不改变 final merge 授权。现有工作区共享文件有其他未提交改动，实施时只修改本方案相关范围。

### 8.1 串并行依赖与推荐主线

推荐主线：`S0 短准备 → S1 → S2a → S3a → S3b → S4`。S2b 在 S1 后独立推进，完成后汇入 S4；不阻塞发布、交付和有限验收单元。

```mermaid
flowchart LR
    S0[S0 短准备] --> S1[S1 指导、帮助、错误]
    S1 --> A[S2a 消息目标]
    S1 --> B[S2b 原问题引用]
    S1 --> C[S3a 发布与交付]
    C --> D[S3b 有限验收]
    A --> E[S4 综合验收]
    B --> E
    D --> E
```

图中 S1 之后的 S2a、S2b、S3a 没有相互等待的硬业务依赖，可并行实施、分别验收；人员有限时优先按主线完成消息和交付，再补齐原问题单元。S1 优先收敛公共指导/诊断是工程安排，不需要为各分支抽出新的基础框架。

S3b 的设计和针对既有完整回执的局部验证可以提前，但推荐在 S3a 验收后再接入共享 CLI/适配边界并完成联合验证，避免同时调整交付和验收两个敏感合同。不能把这一推荐顺序解释成需要重构原核心依赖。

并行需遵守共享文件的修改边界：`collaboration_cli.go`、`collaboration_help.go` 和公共指导由一个集成任务统一维护；S2a/S2b 共用 `collaboration_coordination.go` 时优先各自提取局部解析函数/独立文件，再顺序接入。分支测试尽量独立，禁止相互覆盖共享修改或各自复制一套入口/校验。无法清晰隔离时串行修改共享文件，业务分支的其余部分仍可并行。

整合时核对相同基线、简化/完整输入兼容、旧 ID 重试和原 Progress 语义，再进入 S4。局部分支的完成声明只覆盖本单元，不代表共享入口合并后的行为或全流程已经通过。

### 8.2 复杂度控制与停止条件

| 内容 | 预期复杂度 | 开发边界 |
| --- | --- | --- |
| 指导、帮助、错误、单一受管 topic | 低 | 在原入口/平台扩展整理；不引入动态指导组合框架 |
| 消息目标、原问题、发布仓库装配 | 低到中 | 有界本地查询和小型转换；不新增持久索引/映射 |
| delivery、有限 acceptance 装配 | 中 | 原不可变引用、原业务 owner 和规范化输入比较；跨 I/O 仍复用原前置复核 |
| 目标输入相关验收、完整历史重排 | 较高 | 保留现有准确合同；本轮不为省字段新增存储或重构核心 |
| 删除目标推导、旧 Room/Session 迁移、版本语义重构 | 较高且非当前必要 | 后置；没有实际阻塞证据不启动 |

新持久文件/表、第二份操作账本、独立状态机、后台维护循环、全局缓存和跨平台通用框架均不属于本轮范围。若实现遇到“必须增加其中一项才能完成简写”，保留该项原合同并记录原因，继续完成独立的低复杂度工作，不扩大方案作为绕行。

核心业务不变量包括：Room/Membership 输入隔离；Assignment/Work/Session 与原责任身份；claim/Authority 维护；平台 Call 取消和物理结算；精确版本与独立验收；正式返工；实际合入后的单独结果检查；原生完成与本地结清后才释放依赖；原 ID 的持久回执及 unknown 只读恢复。上述不变量的 owner 和状态迁移不因接口简化改归属。

## 9. 验收矩阵

### 9.1 必要的确定性验证

| 场景 | 必须证明 |
| --- | --- |
| 已有启动短路径回归 | 不要求 plan；integration_id 必须为准确字符串且属于原范围；账号/终点歧义沿用原卡片，取消/过期不被绕过；原 ID 可恢复账号选择和保存启动 |
| 源会话及时反馈 | 正常 dispatch_enabled 直接 send 链接并结束，无例行状态查询/等待 worker；明确全未开始的 not_applied 直接报告 blocker；不截断已精简输出 |
| 受管读命令及帮助 | 无 `--repo` 的合法查询通过；非法覆盖明确本地拒绝；纯帮助可读，夹带执行不放行 |
| 不同执行模式 | 普通 Room、受限无副本、受限有副本、受管代码协作的指导与准入一致；无 Scion 构建不受影响 |
| 定向目标与重试 | 正确解析准确 Membership；同 ID 同正文复用原 receipt；正文/目标变化拒绝；旧消息不重定向给新 worker；私有可见性保留 |
| 原问题读取/发布 | Assignment 两个合法 owner 内可找到尚未发布问题；不以只返回已发布项的 UI 列表代替解析；双发仅一个原 notice；真实答复及权限归属保留 |
| 源会话生命周期回归 | 沿用完整 target、原控制和删除恢复合同；不同 source/人类作者/目标冲突仍拒绝；结束不代替删除；删除后原 ID 可查询 |
| 紧凑交付等价性 | base/branch/dependencies/ReviewSnapshot 从准确原记录恢复；错误 publication、外部 retarget/head 漂移、未成功 Review 不通过 |
| 独立验收 | 作者不能自验；普通 author/merge_result 简写恢复准确对象；author 简写带 target_input=true 明确拒绝并引导完整 subject；完整受检目标前移后按 SameVersion 要求重验；失败项、阶段、executor 规则保留 |
| 并发与恢复 | 原操作先于当前记录重新装配；同 ID 新旧输入规范化后仍受原完整比较；维护变化、修订、暂停/撤权/接管、响应丢失、unknown 不越过原安全门；不自动再写 |
| 返回完整性 | 直接复用 TaskProgress.Reasons/Next，无第二套阶段判断；正文/约束/未验证项/原历史可取得；成功及未知操作能恢复；idle/会话阈值不误报为不能继续 |
| 历史合同与采用 | 旧保存记录能读、旧 ID 能查重、冻结旧指导的调用按过渡策略工作；新 Room 采用新角色，已有 Room 的正常新 Session 不覆盖冻结角色；不以批量迁移为前提 |

优先扩展已有 `collaboration_ui_test.go`、`collaboration_execution_test.go`、`collaboration_acceptance_test.go`、`collaboration_diagnostics_test.go`、Scion arguments 和 code workflow 测试，避免另建镜像实现的测试框架。启动短路径直接复用 `collaboration_launch_input_test.go` 中的链接/重试、账号选择继续、紧凑确认卡、集成任务范围、取消防绕过及歧义终点用例。按修改范围运行对应 package/race 与 architecture 检查；对声明不支持的分支必须有拒绝验证。

### 9.2 真实行为与业务验收

先使用隔离 Room/工作副本和可控平台替身验证真实模型调用；再在授权的隔离 Scion Epic 上复用现有真实验收入口，完成代表性的 worker 编码发布 → Review → delivery → Lead 独立作者检查 → review handoff → 合入 → 独立结果检查 → 原生完成/结清。加入一次需要返工的交付和一次原操作恢复。保存全部首次失败，不通过重复试跑覆盖掉。

源会话启动行为复用现有 `TestCollaborationLaunchRealDSH`：最新用例已检查正常启动不调用 plan/例行 launch-status、不 sleep/等待 workbench，也不截断回执。其平台事实来自合成 Scion 子进程/HTTP，不能代替真实 Hub 编码交付验收。执行阶段可复用 `TestCollaborationAcceptanceRealDSH`、`TestCodeEntryRetainedClaimRealHub` 等入口，但须按真实覆盖区分：`TestCollaborationEpicRealCoding` 原场景不包含完整合入，不能只运行该用例就宣称 code-policy 全流程通过。

已有固定组合下的完整模型/Hub/浏览器/重启证据见 [P4 综合验收](implementation/scion-collaboration-code-acceptance-p4.zh.md)，应作为受保护的业务基线，复用其完整归档旅程驱动对变更后的正常交付、返工和恢复做回归，不另造一套证明完成的夹具。核对 build tags、环境开关、准确后端组合与真实写范围；历史验收不自动覆盖新接口，也不扩大到公共 Hub 或其他部署组合。

记录正常业务 CLI 命令数、帮助/发现调用、格式修正、无效重试、读取私有文件诊断次数和输出量；shell 批处理中的多条命令分别计数。相同任务/模型条件下比较，未取得可比旧轨迹时只报告当前实测，不能虚构改善比例。

关键行为门槛：Agent 不再因仓库覆盖拒绝报告 Hub 不可用；消息不再要求拼 Membership；不靠读取私有 Room 文件判断可执行性；delivery 和可确定的普通 author/merge_result 验收不复制完整快照，目标输入相关作者检查仍正确提交完整受检证据；正常技术推进不因参数错误转成人工授权问题；真正 unknown、控制和授权不足仍准确停止。

最终交付分别列明：代码/组件验证、真实模型验证、真实平台验证、新建与既有 Session 采用情况，以及 Mac/Linux 日常服务是否实际运行新构建。任何缺项明确保留，不能用“已简化”统称全部完成。

## 10. 与既有方案的关系及本轮取舍

本方案承接 [Agent 全景简化分析](AGENT-CONTEXT-SIMPLIFICATION-ANALYSIS.zh.md) 的分层指导和真实行为度量原则，以及 Agent CLI 简化方案 的准确引用、信息完整性和幂等约束；不重复实施其全产品范围。

业务语义继续以 [Scion 协作代码审查与合入方案](SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md)、[协作生命周期方案](COLLABORATION-CONVERSATION-LIFECYCLE-PLAN.zh.md) 和当前实现为准。本文只收敛 Agent 接口，不借此变更底层完成/责任合同。

首轮明确不做全面 MCP 化、所有命令重命名、全平台输出统一、自动推进全部业务步骤、无条件省略 revision、自动生成验收结论或服务部署。删除目标省略、旧 Room/Session 指导迁移、目标快照注册、历史裁剪/detail 新协议和版本语义重构均后置。必要简化在原认证、业务 owner、状态与回执内完成，按 §8.1 主线及独立单元交付，再由 S4 证明整体效果；保留必要完整合同是有效完成结果。
