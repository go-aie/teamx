# 从原对话结束协作与删除房间的设计方案

状态：P1／P2／P3 已实施；P3 的删除后查询、防重放、浏览器、真实模型／平台及 Mac／Linux 分层验收见实施记录。日期：2026-12-11。

P1 的接口、原结束回执、权限及恢复验证见[实施记录](implementation/collaboration-conversation-end-p1.zh.md)。P2 的删除衔接、catalog 证据与本地验证见[P2 实施记录](implementation/collaboration-conversation-delete-p2.zh.md)。P3 的查询、防重放、组合证据和未验证边界见[P3 实施记录](implementation/collaboration-conversation-lifecycle-p3.zh.md)。

本版按可行性复核结果收紧设计，以 HEAD `a900afd` 加工作区代码为依据。相关协作、Scion、Room 和测试文件仍有未提交变更，实施须核对最新接点。当前已实施下文 P1／P2／P3；验收只使用隔离 Room／平台任务，不操作日常 Room／认领，不升级日常服务。

## 1. 结论与设计约束

推荐支持用户在原私信中要求 Agent 结束关联协作，以及明确要求结束后删除房间。实现应集中于来源权限和管理操作的衔接，保持现有任务执行、责任维护、交付验收和 Session 链路。

采用四条约束：

1. **来源校验补入口**：复用当前 execution credential、Membership、人类消息证据和 launch 关联，不开放任意 Room 管理权限。
2. **原 control 负责结束**：继续以 Ended、Pending 和原 end receipt 为准，不新增一份 end 状态机。
3. **原 delete 负责删除**：先由原 end 流程结清，再进入已有 `closing → removing`，不让 end 在 deleting 房间内嵌套运行。
4. **最小删除回执负责查询和防重放**：仅保存目标删除后仍必要的授权、关联及完成证据，不成为正常协作的第三套准入权威。

相比初稿，本版取消独立 `collaboration-lifecycle.json`、通用生命周期编排状态、`deletion_phase=ending`、新 `lifecycle-status` 命令及 `never_started` 自动收尾分支。开发分成三个包含自身验收的业务阶段，不设单独的基础设施阶段。

## 2. 产品语义与首批范围

| 操作 | 语义 | 首批入口 |
| --- | --- | --- |
| 暂停派发 | 不再派新任务，现有执行按原规则继续 | 保留现有人工入口 |
| 暂停协作 | 暂停业务执行，保留责任以供继续 | 保留现有人工入口 |
| 结束协作 | 持久禁止本轮继续派发，结清执行／工具，释放应释放的责任并退役成员，保留历史 | 新增原对话入口，复用原 end |
| 删除房间 | 先结束并确认责任结清，再删除房间拥有的内容 | 人工与来源入口共用同一衔接流程 |

“结束”不等于完成任务，不通过关闭未完成的原生任务来凑齐结束条件。删除也不重开 Epic／Task，不撤销发布或合入，不清理远端分支／Review。

来源首批支持证据完整、已初始化的关联协作 Room，包括运行、暂停、已交付、已结束及已删除后的准确查询。creating、初始化损坏、未结清的 Workspace 准备或缺失必要证据的目标，明确返回原因及现有人工处理路径；不为清理恢复 launch、创建 worker 或发明新的未启动证明协议。

已有人工创建中 Room 的删除仍沿原路径和准备／Session 门槛处理；不因来源功能削弱其安全检查，也不将它扩展为自动修复创建事务。

不增加批量／强制删除、任意 Room 管理、来源代暂停／继续／reconcile、重新发起协作或通用审批框架。来源 Agent 不能删除无关房间、来源对话自身、默认助理或其他 Space 的数据。

重新测试首先需要释放旧责任；结束并保留历史通常已经足够。新一轮仍须满足原启动意图、任务就绪、认领和仓库准入条件，不能以换 ID 绕过。

## 3. 现有机制与改动位置

以下路径相对于仓库根目录。

| 位置 | 已有能力 | 必要改动 |
| --- | --- | --- |
| `internal/room/collaboration_conversation.go` | 当前来源成员、人类消息作者和可见性校验 | 共享来源目标解析与结束／删除授权验证 |
| `internal/room/collaboration_launch_status.go` | 按 launch ID／启动消息查询准确目标，多结果不自动选择 | 增加原 end 结果、删除操作引用及删除后回执投影 |
| `internal/room/server_access.go`、`collaboration_cli.go`、`collaboration_help.go` | execution 路由白名单、角色边界、CLI 绑定身份和按需帮助 | 仅增加 source-end／source-delete 写入口；查询继续使用 launch-status |
| `internal/room/collaboration_control.go` | Ended／Pending／稳定 receipt；负责人结清、Runner.Stop、成员退役 | 提取包内可信调用接点；仅在必要终止分支修正责任判定；原 receipt 附最小授权证据 |
| `internal/app/collaboration/execution.go`、`lifecycle.go` | Stop、Close、CanArchive 及稳定原生意图 | 直接复用，不重写停止／释放或全局状态含义 |
| `internal/app/collaboration/code_preparation.go` | code-policy 的停止、核对与合入待完成保护 | 保留原 gate，不因来源删除开放额外平台操作 |
| `internal/room/deletion.go`、`runtimes.go` | 删除 runtime slot、closing/removing、Session 检查、后台操作及显式重试 | 在进入删除前调用原 end；进入后沿原 owner；最终移除时保存最小回执 |
| `internal/room/management.go` | catalog 的持久提交、Room 状态和管理入口 | 由同一 catalog owner 保存删除关联／回执，避免新增跨文件控制权威 |
| `internal/room/collaboration_dispatch.go`、`collaboration_members.go` | iteration、成员事务、CanArchive 和退役 | 收紧 end 与已进入派发／成员事务的竞争；删除前 join 原 dispatcher |
| `internal/web/assets/features/rooms.mjs`、`collaboration.mjs` | 人工结束／删除入口、后台进度及重试 | 展示原 end 结果与原删除阶段，不增加独立管理面板 |
| `internal/room/prompts/agent-guide.md`、`internal/platform/tool/skills/usage/SKILL.md` | 原对话启动、查询和角色说明 | 同步新命令、授权语义及准确恢复方式 |

源码风险与复用证据应分开：普通 Runner.Close 存在保留暂停责任的路径，不能作为删除已释放认领的证明；原 end／stop_task 循环跳过 CodingEnded，可能漏掉仍不可归档的 submitted。底层 Runner.Stop 已支持显式 ReleaseSubmission，现有定向测试也覆盖该能力，不应再增加平台释放实现。

## 4. 主链路与唯一 owner

```mermaid
flowchart TD
    A[原对话中的明确人类指令] --> B[来源身份、消息及准确 launch 目标校验]
    B --> C[包内可信管理调用]
    D[已认证人工 UI] --> C
    C --> E[原 control end：持久回执、结清、释放、退役]
    E --> F{原 end 已确认结清}
    F -->|仅结束| G[保留房间与原 end 回执]
    F -->|明确删除| H[原删除 owner：closing 到 removing]
    F -->|阻塞或未知| I[保留原操作，返回具体处理入口]
    H --> J[移除房间并保存最小删除回执]
```

来源与人工 handler 各自验证权限，再调用同一包内业务接点。内部参数携带已验证的 operator、目标和原操作引用，不从 Agent JSON 直接构造 human caller，不重入人工 HTTP 接口。

协作应用层继续拥有责任与执行状态；Room 层只装配权限、原 owner 与结果投影；平台适配继续唯一拥有原生写入；Web／CLI 只提交及展示。不得由 Agent 调用原生 claim／release／complete 绕过服务。

## 5. 授权、目标与自然语言

来源写入须同时验证：当前 execution credential／Space／service epoch／来源 RoomIdentity／Membership；非 worker 的合法来源成员；原 launch 的来源正是当前对话；准确的目标 room_id 与 room_instance；可见的真实启动消息；本次 source_seq 是同一真实人类发起人的明确新指令，且晚于启动消息。control.Initiator 若非空还须与该作者一致。

沿用已有“来源对话”合同，不虚构最初调用 launch 的 Agent Membership 历史。私信是固定成员；群聊继续按定向消息可见性处理。证据不足时来源写入拒绝，不猜测名称或读取私有凭据补足权限。已认证人工 UI 的管理权限不依赖原来源消息仍然存在。

模型判断自然语言意图，后端验证结构权限与精确引用，模式与现有 launch 一致。source_seq 的存在不能机械证明正文授权删除，不新增关键词授权器。

| 表达 | 行为 |
| --- | --- |
| “旧 Room 可以删吗？” | 解释能力及影响，不写入 |
| “暂停一下” | 不转换成结束／删除，提供现有暂停入口 |
| “结束刚才的旧协作，保留历史” | 目标准确时调用 end |
| “把刚才创建的旧协作房间删掉” | 目标准确、删除意图明确时调用 delete，后端先 end |
| 多个同名目标／同消息多个 launch | 给出有界候选并澄清，不自动选择或批量执行 |

明确指令无需重复笼统确认；人工永久删除保留已有确认。创建不自动授权未来删除，结束也不自动授权删除；来源入口不扩大 pause／continue／reconcile、验收、合入、部署或工具配置权限。

## 6. CLI、接口与查询合同

### 6.1 两个写入口，复用一个查询

| CLI | HTTP | 用途 |
| --- | --- | --- |
| `collaboration end --id OP_ID --revision N --input FILE|-` | `POST /v1/collaboration/source-end` | 原对话结束关联协作 |
| `collaboration delete --id OP_ID --revision N --input FILE|-` | `POST /v1/collaboration/source-delete` | 原对话结束并删除关联房间 |
| `collaboration launch-status --id LAUNCH_ID` 或 `--source-seq SEQ` | 原 `/v1/collaboration/launch-status` | 原目标、end、删除进度及删除后回执查询 |

写入口的 --id 是当前操作 ID；launch-status 的 --id 仍是原 launch ID，不改变已有语义。查询的 --source-seq 仍指启动消息，不是本次删除消息。拒绝 --assignment、Agent 代传 human caller、跨来源 --room 和无关 action。

写入正文：

```json
{
  "source_seq": 42,
  "launch_id": "original-launch-id",
  "target": {
    "room_id": "managed-room-id",
    "room_instance": "exact-room-instance"
  }
}
```

当前来源 ServiceInfo／Caller 由执行绑定取得。首次 --revision 使用 launch-status 返回的原 control revision；受理后保留原值，相同 ID／正文重试匹配原 receipt。若目标已经结束，删除仍读取并检查最新 control 依据。首批不支持创建中来源操作，不引入 revision=0 特例；原 control 缺文件默认 revision=1 的合同保持不变。

建议响应在现有信封中增加有界 `end`／`deletion` 摘要，包含 operation_id、完整目标、原 control receipt 引用／Done／Pending、已证实的责任结清结果、原 catalog 删除阶段、最终删除事实，以及 blocker／next_owner／next_action。phase 由原数据投影，不另存一套 accepted／ending／ended 状态。

复用现有 outcome、静态诊断和错误过滤。受理且尚未完成时可返回 202/pending，完成返回 200；断开或超时不等于 not_applied。不存在有效回执时不得将“查不到房间”投影成删除成功。

### 6.2 严格只读与可见性

launch-status 不创建 runtime、不恢复 launch、不刷新远端认领、不重发 end/delete，也不修改回执。目标存在时读原 catalog／配置／control；目标消失后读最小删除回执。按启动消息查询时合并两类结果，以完整身份去重，保留多结果和截断警告。

仅返回当前来源可见的关联摘要，不暴露其他成员的定向消息或授权正文。删除后不再返回失效的 Room 导航入口。无需新增按任意操作 ID 查询所有 Room 的管理接口。

## 7. 结束：复用 control，局部修正终止分支

### 7.1 原 receipt 保存授权，不保存第二份结束状态

在原 collaborationControlReceipt 上按需附加最小来源授权上下文：来源成员、launch ID、本次 source_seq、真实人类作者及规范化请求摘要。仅保存引用和主体，不复制消息正文。人工 end 沿原合同运行；来源 end 通过可信包内参数进入同一业务函数。

同 ID／同正文返回原 receipt；改 action、目标、source_seq 或首次 revision 则冲突。service epoch 和传输 credential 不属于跨重启的语义摘要，但每次仍验证当前合法身份。不同来源操作 ID 通过现有安全 ID 规则和稳定派生隔离，并返回实际保存的原 ID。

原 Ended／Pending／Receipts 是结束的唯一持久依据。受理时沿原 control 提交冻结意图，执行任务由服务持有，HTTP／模型断开不取消。只结束不分配删除记录，不受删除回执容量影响。

### 7.2 按原顺序收尾

1. 原 control 持久保存 Ended／Paused／DispatchPaused 和 end receipt，冻结新业务准入。
2. 通过原 dispatcher.iteration 与成员事务 owner 等待已进入的准备／派发结清，再取得准确 journal；不得遍历后又漏入一个 Assignment。
3. 沿 settleCollaborationLead 结清负责人，沿原 Runner.Stop 处理仍有责任的 Assignment。
4. 达到 CanArchive 后沿原成员事务退役，保留历史；最终确认原 end receipt Done、Pending 为空且责任均已结清，再回复“已结束”。

仅对 **end／stop_task** 的终止分支修正 CodingEnded 判定：submitted 仍需显式 Stop 释放 submission，已可归档执行不重复写入。pause／continue 继续使用原业务语义，禁止在共用循环中全局替换谓词。普通 Close 对暂停责任的保留逻辑也不修改。

原 Runner.Stop 内已有授权的只读核对继续保留；“来源无 reconcile 权限”不等于禁止原 owner 的合法核对／自愈。新增来源命令不能自行扩展未知写入的重放权限。

## 8. 删除：结束完成后进入原 owner

### 8.1 删除授权随原 end 回执衔接

人工和来源的“结束并删除”都先走包内的协作删除入口。目标仍未结束时，以原 end receipt 承载最小删除后续意图：原删除操作 ID、真实 operator、准确目标、来源授权引用（人工入口可无 source_seq）及规范化摘要。它表示已经明确请求结束后删除，不是另一份 end 状态。

原 end 尚未受理／目标繁忙时，返回明确 not_applied 或原冲突；已有不相关 pending end 时返回原操作引用，不改写或自动接管该 end。用户明确请求的来源 end 重试继续沿原 ID／正文。结束已完成时直接验证原结束结果，无需再生成一个新的 end。

同一目标已有删除意图时，重试核对原 ID／授权摘要；其他新 ID 返回原规范操作引用，不替换原意图。目标已删除时只返回已确认回执，不为新 ID 伪造一次新的删除成功记录。

结束期间保持 catalog ready，使用原 Ended／Pending 和成员事务规则排除新业务；准备入口若缺少 end/pending 校验，只补该处原 control 条件。不要因新功能让普通工具、运行时装配和启动过程普遍查询删除记录。

### 8.2 先结清，再占用删除 runtime slot

end 成功后，在原 manager.mu 的短临界区重新检查：准确 RoomIdentity、无其他 runtime／Workspace／成员事务、原 end 正式完成且无残留责任。随后一次 catalog 提交保存删除关联并进入原 `deleting / closing`，再占用原删除 runtime slot 执行 runDeletion。

不得先调用 startDeletion 占用 busy，再在其中嵌套 end／restore／retire；不得为 deleting 目标新增绕过 ready 或 busy 的通用分支，也不临时把 deleting 改回 ready。若原 end 与成员事务的串行化需要调整，只限终止分支及已有锁顺序。

原删除 owner 继续负责停止授权／平台查询／通知、关闭 service、当前及历史 Session 检查、removing 持久授权和目录清理。删除前取消并 join 该 Room 的 dispatcher／scope 查询；停止释放时仍需要的维护由原 Runner 持有，不能提前取消。

### 8.3 最小持久记录纳入原 catalog owner

推荐在现有 roomsIndex 中增加有界的 `CollaborationDeletions` 集合，由原 saveIndex 持久保存；首批不增加独立生命周期文件。记录按完整目标身份唯一，只保存：

- 目标 RoomIdentity、原 create/launch ID、来源 RoomIdentity／启动消息序号；可验证的原人类作者。
- 删除操作 ID、真实 operator、必要授权引用／规范化摘要，以及已有 end receipt 引用（若本次需要先 end）。
- 最终 deleted_at；缺少该值不代表已删除，进度仍读取原 control 和 catalog。

这是删除意图及最终凭据，不复制 Ended、Pending、Execution、任务列表、错误历史或 Session。准备／责任／执行状态仍只读原 owner。普通协作运行和只结束不依赖该集合。

catalog 推进 deleting 时与该记录在同一次 saveIndex 中提交；目录移除后，**移除目标 catalog entry 与写入 deleted_at 也在同一次 saveIndex 中提交**。这样避免“目录已删、catalog 已删、第三份完成回执尚未提交”的额外故障窗口。原目录与 catalog 之间的故障恢复沿既有 removing 规则处理。

格式变更在现有 index 读取／校验处做必要的版本转换，仅初始化新集合并保留原 entries／operations，不批量改 Room 配置或启动 runtime；版本号随实施时最新 schema 确定。不要引入独立迁移框架，不承诺旧二进制可降级写入扩展后的数据格式。

同步现有 copyIndex、校验和保存逻辑，确保其他 catalog 修改不遗失或原地污染回执。回执的结构校验不要求已删除目标目录、来源对话或原 control 文件仍存在；来源访问时再校验当前调用权限。回执不进入现存 Room 列表，也不改变 OwnedRooms／runtime 的所有权判断。

### 8.4 有界容量与人工入口

记录条数和大小使用命名上限，沿用原 catalog 文件大小限制；为已受理删除的最终提交留出容量，不保存无界重试历史，不静默淘汰防重放记录。达到上限时拒绝新的删除；原 end、查询和已受理删除收尾仍可运行，不新增自动 GC 服务。

可在结束前预检容量，但进入 deleting 时仍须原子重查；若此时容量不足，准确返回“协作已结束，删除未受理”，保留原结束结果，不伪称无副作用或回滚 end。

人工 UI 删除也必须保存可证明的 launch 关联。来源不存在时，不补造人类消息或向其他来源开放权限；已有人工删除权限仍成立。创建中人工清理沿原路径，仅从已有 catalog 初始化证据保存关联，不增加自动创建恢复。

## 9. 失败、重试与重启

| 边界 | 处理方式 |
| --- | --- |
| end 意图未提交 | 原请求明确 not_applied；不宣称已结束 |
| end 已保存但未结清 | 原 control 保留 Ended／Pending；沿原 receipt 明确重试，不另建执行 |
| end 已完成，删除尚未进入 catalog | 历史和房间保留；查询展示“已结束，删除未提交”；原回执有删除后续意图时可明确续接 |
| 已进入 deleting／closing | 原 runtime owner 继续；HTTP 断开不取消；失败后用原 UI／来源意图显式重试 |
| removing 时部分目录移除或 catalog 提交失败 | 保留原 deleting/removing 与最小关联；按原目录、身份和提交结果核查，不重新初始化 Room |
| catalog 已无目标且 deleted_at 已提交 | 返回已删除回执；不再依赖目标目录 |
| 缺乏可靠删除凭据 | 返回无法核实，不以目标缺失推断成功 |

重启继续沿原 control 与 catalog 门槛处理，不自动重跑模型、释放未知责任或继续删除；不增加“启动时扫描新生命周期文件”的要求。原 end 已持久冻结，而删除已进入 catalog 时由原 recoveryOperationErrorLocked 阻止恢复。

来源恢复仍验证当前合法 credential、来源和原意图。原授权 source_seq 及 ID／正文不变；需要新的明确恢复指令时，复用 source_seq 消息验证并附一个恢复消息引用，不另建恢复 token、revision 或通用恢复协议。人工保留现有重试入口。

新的恢复指令只能续接原 end／删除，不能改目标或将“只结束”升级为删除；未知原生写入仍保留原处理权限。已接受且正在服务内推进的安全步骤无需反复询问。

## 10. 必须保持的业务与数据边界

| 场景 | 必须保持的行为 |
| --- | --- |
| 活跃负责人／worker | 撤回新准入，等待真实回合、工具、内部任务和 WorkContinuation 结清 |
| 暂停责任／legacy submitted | 显式终止走原 Stop 释放，不用普通 Close 或租约到期代替证据 |
| 已 completed／released／rejected 且 LocalSettled | 复用原确认结果，不重复原生完成／释放，不重新结清已退役 Actor |
| 所有权丢失、未知发布／评审／合入／释放 | 沿原核对门槛处理，证据不足就阻塞，不靠删除抹去 |
| code-policy 已合入、正式完成待核验 | 保留 code_merge_completion_pending 等保护，不擅自完成任务或释放责任 |
| 历史 Session／已移除成员 | 原 checkDeletionSettled 覆盖全部历史，不仅是当前 roster |
| 旧数据已是 deleting/removing | 不重开 runtime；依据原 deleting 记录和残留责任证据核实，不伪造 end 完成 |

删除清理房间拥有的公共消息、成员状态、所有 Agent 私有 Session／历史代次、诊断、资源副本及房间内工作区。外部 Workspace／共享目录、团队模板、其他 Room、来源私信、平台账号和远端对象不随之删除，保留原符号链接和目录身份检查。

最小回执是防重放管理元数据，应在删除说明中如实告知；删除不是远端回滚或完整个人数据擦除。本功能覆盖已启用来源的责任合同，不替正在建设的 code-policy 流程补齐产品准入。

## 11. 删除后查询、防重放与 UI

所有 launch 原 ID 接续／创建前，复用原 catalog owner 检查删除关联：deleting 或已删除时返回原操作／最终回执，不创建新 Room、Workspace、工具绑定或认领。尚有目标且原 control Ended 时，沿既有规则保留结束，不恢复派发。

检查只保护同一原 launch；不永久禁止同一 Epic，也不新增跨新 launch ID 的全局去重策略。新的明确启动请求仍沿原 launch intent、任务和仓库准入检查。旧历史目标已删且无证据时不回填成功回执。

原私信中的 Agent 先用 launch-status 取得准确目标及控制依据。pending 时一次说明实际阶段，后续复用有界查询，不新增周期监控或自动摘要服务。只有结清确认才说“已结束”，只有目录清理和 catalog 完成凭据确认才说“已删除”。首批不承诺页面关闭后自动推送最终聊天消息。

人工 UI 保留原结束菜单及永久删除确认。结束前半段展示原 control 的“正在结束协作／需要处理”；开始原删除后展示原 closing/removing。无需新增 catalog ending 枚举。进入 deleting 后沿用目录消失确认、跨标签页、迟到响应和草稿处理。手机沿用原溢出菜单和可访问名称。

## 12. 三个实施阶段

```text
P1 原对话结束协作 → P2 安全删除协作房间 → P3 删除后查询、防重放与组合验收
```

| 阶段 | 可独立评审和验收的业务交付 | 必须同时完成的验证 |
| --- | --- | --- |
| P1 | 来源授权、source-end、原 control receipt 的最小上下文；局部终止判定修正；launch-status 返回原 end 结果；帮助／Agent 指引 | 同来源成功／无关身份拒绝；只结束保留历史；submitted／暂停终止；pause／continue 回归；丢响应和重启保持原意图 |
| P2 | 人工／来源共用“先 end 再 delete”；source-delete；原删除 owner 与最小 catalog 删除记录；原 UI 的衔接／重试 | 不嵌套 busy；end 与成员／派发竞争；Session／目录与部分删除；容量不足不阻止 end；普通 Room 删除回归 |
| P3 | launch-status 删除后投影；旧 launch 防重放；跨标签页、原对话、真实模型／平台与部署组合验收 | 删除后查询不重建目标；旧 launch 无副作用；隔离 Space；模型意图区分；真实责任释放及打包／运行证据 |

P1 完成自身验收后可单独发布“原对话结束协作”。P2 可独立本地验收，但完整删除能力须等 P3 的查询、防重放和组合门槛一起通过再公开，不提前在帮助中宣称可用。测试随阶段交付，不最后才补。

推荐仅在现有文件中提取短小、职责明确的包内 helper；需要拆文件时按来源操作／删除回执拆分。不预设新的 lifecycle 框架、统一操作执行器或多层通用意图类型。

## 13. 验证与完成条件

核心覆盖权限和完整身份、同 ID 幂等／改正文冲突、终止与暂停谓词隔离、submitted 原释放、已归档无重复写入、未知结果及合入待完成保护。最小删除记录覆盖容量、格式转换、授权关联和最终 catalog 原子提交；query 连续读取不改文件／mtime、不创建 runtime、不调用平台。

集成复用原 source CLI fixture、execution credential、平台模拟器、Room／MemberAgent、runtime slot 和重启夹具，重点验证：

- launch → source-end，责任释放恰好一次且历史可读。
- launch → 暂停 → UI/source-delete，经过显式停止释放，而非普通 Close 保留责任。
- source-delete 与原 end、成员事务、派发 iteration 竞争，无漏掉的 Assignment、无死锁、无跨房间影响。
- end 完成／删除未提交、closing/removing 中断、目录已删／catalog 未提交等窗口，原凭据可核对并明确续接。
- 删除后 launch-status 和旧 launch 重放，无目录重建、无新认领、无模型重跑。
- 两来源／两 Space 并行隔离；非协作删除、历史 Session、外部工作区、符号链接、跨标签页及迟到响应回归。

浏览器验收原结束／删除入口、确认、两段进度、准确阻塞与重试、删除后无失效导航和手机操作。真实 DSH 覆盖“可以删吗”不写入、明确结束只结束、明确删除安全执行、同名目标不猜和 unknown 不越权；不能只核对模型回复而不检查服务端副作用。

真实平台使用隔离 Epic／Task／分支核实实际责任已释放，不以本地 released 或等待租约过期代替。正式评审／合入／任务完成继续受原授权。Mac 与 Linux／多用户分开报告组件、包、隔离实例、真实模型／平台及日常服务版本；Linux 保留原服务，使用隔离端口／数据／账号范围。

实施时按实际测试落点选择入口，例如：

```sh
make test TEST_PACKAGES='./internal/app/collaboration/... ./internal/architecture ./internal/platform/tool'
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaborationSourceEnd|TestCollaborationSourceDelete|TestManagedDeletion|TestCollaborationRecovery|TestCollaborationLaunchStatus'
node --test internal/web/tests/web_app_test.mjs internal/web/tests/web_collaboration_navigation_test.mjs
make test-e2e-check TEST_PACKAGES=./internal/room
```

测试名须核对确实匹配，最终回归遵循 [testing.zh.md](testing.zh.md)，区分 integration、race、真实浏览器／模型／平台和仅编译证据。本轮修订只检查文档，不执行功能验收。

完成标准是：来源只能管理准确关联目标；结束和删除各有原 owner；暂停／恢复及正常执行语义保持；失败能沿原意图核对；删除后可查询且旧 launch 不复活；所有声明均有相应层级证据。若实现需要为大量业务写入口增加新状态判断或普遍绕过 busy，应停止扩展，回到上述边界重新收紧设计。
