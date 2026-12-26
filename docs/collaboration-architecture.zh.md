# Collaboration 架构与流程

Collaboration 将一组有依赖的任务组织为一个协作 Room：Lead 面向用户协调，worker 在独立 Workspace 执行，后端负责派发、执行权维护、交付回执与结清。模型回合经 `Room → MemberAgent → Backend / Session` 运行。默认后端是 DSH，个人部署的受管代码 Worker 可通过[启动卡片](scion.zh.md#按任务协作开发)在同机使用 Codex。

本文是当前源码的核心阅读入口，覆盖后端、Agent 上下文和工具协议。部署是否支持某种任务／代码来源，以实际能力预检为准；阶段验收与已部署版本另行核对。日常入口见[会话使用](conversations.zh.md)和 [Scion 使用指南](scion.zh.md)。

## 1. 分层与事实归属

```mermaid
flowchart TD
    UI[用户界面 / 来源会话 Agent] --> API[Room HTTP / collaboration CLI]
    API --> Host[Room manager：身份、配置、持久化、生命周期]
    Host --> Core[Collaboration：派发决策、Runner、交付与恢复协议]
    Core -->|ExecutionHost| Runtime[MemberAgent / 输入 owner / Session / DSH 或 Codex]
    Core -->|taskapi / codeapi| Adapter[选定平台适配器]
    Adapter --> Call[账号 Call / Workspace / 原生 CLI]
    Host --> View[Progress / overview / status / UI 投影]
```

| 层与入口 | 负责什么 |
| --- | --- |
| [`internal/app/collaboration`](../internal/app/collaboration/state.go) | 冻结范围、Assignment、候选筛选、每项执行的 Runner、交付／验收／合入／完成协议；通过注入的能力访问宿主 |
| [`taskapi`](../internal/app/collaboration/taskapi/tasks.go) / [`codeapi`](../internal/app/collaboration/codeapi/repository.go) | 任务事实、执行责任、版本、仓库与 Review 合同；本身不管理账号或持久化 |
| [`internal/room/collaboration*.go`](../internal/room/collaboration.go) | 校验来源和调用者，创建 Room／成员，保存记录，装配 Runner、账号和 Workspace，发布定向输入及用户操作卡片 |
| [`platforms.Catalog`](../internal/app/platforms/collaboration.go) | 按构建选入任务、仓库和 Review 能力；构造目录本身不连接账号或启动维护 |
| [Scion 适配](../internal/app/builtinplatforms/scion/collaboration_code.go) | 将通用合同映射到 Scion 原生任务、认领、仓库与 Review；调用复用既有账号 Call 和固定 CLI |
| [Room / Agent 运行时](room-architecture.zh.md) | 公共消息、定向可见性、正式输入消费、回合名额、Session／工具取消与物理结清；Collaboration 不另建模型执行器 |

任务源拥有正文、依赖、业务状态与执行责任。平台任务由原生平台管理，内置任务由 [localtasks](../internal/app/localtasks/execution.go) 管理。Room 保存本次协作范围、控制意愿、任务到成员的关联及本地回执。Progress 是这些事实的只读聚合，不是另一份持久任务状态，也不授予执行权。浏览器查看与 `overview/status` 不负责推进任务；来源刷新、维护和自动步骤由保留的后台 owner 执行。

代码流程分别绑定任务源、仓库源和 Review 源，不把任务 scope 当仓库 ID。每次外部调用重新进入账号 Call，不把已经结束的账号访问对象保存在 Runner 中。具备某个平台工具，不代表已具备完整协作流程；完整启动还要验证选定组合的执行责任、目标保护、安全完成、Workspace 和权限合同。

### 内置任务与独立代码服务

[Room 任务入口](../internal/room/collaboration_tasks.go)在预览时核对 Space、来源会话和原用户，执行时按已绑定的协作 Room 读取冻结版本。内置任务无需平台账号，Runner 与代码服务共用任务事实，执行责任由内置任务库维护。仓库和 Review 分别解析账号，Workspace 与成员工具使用仓库绑定。[Scion 独立代码适配器](../internal/app/builtinplatforms/scion/code_independent.go)要求仓库与 Review 同库、同账号且世代一致。它检查分支保护和实际主体权限，阻止合入自动关闭 Issue，不为内置任务申请平台任务责任。未装配独立代码能力时仍可管理任务集。

原会话通过 `collaboration tasks create` 新建草稿。「规划任务」只给当条消息标记 `plan_tasks`，提示 Agent 使用内置草稿。Room 拒绝以这条消息启动协作。私信的普通消息和规划消息沿用同一套发送时绑定规则，在 Room 私有记录中保存当时的成员、计划和版本。原成员用 `collaboration tasks open` 查看绑定的概览、原文或附件。用户明确要求改稿时才编辑，要求另建时保留原计划。普通房间仅支持新建。界面按请求消息序号匹配新建卡片或修订反馈。

在原私信中，本机 DSH 本轮只有一条有效人类消息时，[Room](../internal/room/task_plan_request.go)自动为建稿、读取、改稿保存和恢复操作定位当前请求。只看本轮输入范围，排队的新消息不会改变目标。向唯一绑定计划的请求发送普通答复时，`send` 自动关联原消息。显式回复目标优先，按相同消息 ID 重试沿用原关联。

同一请求默认建一份草稿，重试复用原操作，内容不一致时拒绝。一次要求多份草稿时，从第一份起分别指定稳定的 `--id`。同一请求不能混用默认建稿和指定 ID 建稿。已发布的原操作仍可按原参数核对。自动关联新消息时，如果指定的 ID 已用于同一成员的可见旧稿，服务会拒绝误建。本轮有多个请求时用 `--source-seq SEQ` 指定来源，答复用 `--reply-to SEQ`。跨轮核对建稿或保存回执时用原请求和相同参数。恢复和放弃仍要通过 `--recover OLD_SEQ` 选定旧副本。

明确改稿时，本机 DSH 用 `--edit` 取得项目外的独立副本。Room 将可写路径限定在本轮收到的请求，结束或取消时收回路径，重启时先隔离残留目录。原用户在新消息中可以核对、恢复或放弃未保存内容。副本沿用部署已有文件权限，同一系统用户下的本地进程仍可能访问已知路径。

`collaboration tasks save` 先收回工作路径，核对候选字节和删除清单。任务库在发布锁内核对来源、版本、摘要、修订号与可编辑状态，将原请求的回执和新版本一起提交。重试复用原回执，未保存内容不参与卡片投影或启动。原卡只向原用户显示最新版本和变更文件数。新版通知不会替换正在查看的版本或编辑器内容。

原成员的本机 DSH 通过统一 Inbox 收到已绑定计划的新消息时，`plan_hint` 提供查看和答复入口。提示不含计划正文或标识，也不授予编辑权限。私信中的改稿结果附在本次用户消息下，用户另发追问时仍需用 `send` 答复。交互列表核对来源、成员和发送时绑定，用任务库对应请求的回执确认发布。仅当前版本附带变更文件数。保留副本没有对应回执时，按基准版本和修订号提示未保存或冲突。存储提交结果不明时，保留副本并提示待核对，重开服务后再对照原回执。以上反馈复用私有交互视图，不写入共享历史，不向模型转发私有输出。

原私信的已有草稿沿用 `launch`。本机 DSH 单请求只需传已确认的 `repository_url` 和用户指定的设置。服务定位启动消息，按原私信实例和消息生成稳定启动 ID，并按发送时的计划和已发布版本解析。多请求时输入须指定启动消息的 `source_seq`。跨轮核对仍沿用原请求、原操作和原参数。显式提供的版本必须匹配。同一请求建稿并启动或在普通 Room 启动时，仍需建稿回执中的 `task_set` 和 `task_version`。均由原用户在启动卡上确认。

私信进入 Room 前先在本地核对消息中的单个仓库地址，提交时记录计划选择。启动时重新解析连接、仓库和分支。已有平台任务链接或完整任务引用沿用平台路径。来源冲突、仓库不明或组合缺能力时停止，保留草稿和原请求。

[会话工具](../internal/web/assets/features/conversation-tools.mjs)按当前房间决定「任务」打开的内容。私信和普通房间的[目录](../internal/web/assets/features/task-sets.mjs)分别读取内置任务集和协作目录，按来源及目标的 Room ID 和实例匹配，保留历史执行。可见行按需读取待处理摘要，选中后带 `task_source` 读取只读进展。协作房间直接打开[协作面板](../internal/web/assets/features/collaboration.mjs)，成员、执行历史和控制操作沿用房间权限。启动卡、侧栏与原执行链接仍按各自保存的身份定位。

启动卡按代码策略 v3 保存任务集身份、版本、摘要、仓库、Review 和目标分支。确认时重新检查任务版本和分支保护。接受后以原操作 ID 占用任务集，再创建 Room 并绑定回执。中断后沿原卡重试，缺失版本时停止恢复。旧 Scion 策略沿用原绑定指纹。降版前先关闭新建入口，保留可读取 v3 的服务，直至未决写入和活动责任全部结清。

### 内置计划如何确定最终集成任务

[CodeScope](../internal/app/localtasks/integration.go)只处理完整的已验证任务图。没有后继的任务称为终点。未指定最终任务时，唯一终点直接承担最终集成。多个终点则仅在执行图追加 `/integration`，直接依赖全部终点。比如「接口 → 缓存」与独立的「前端」并行，集成等待缓存和前端完成。用户无需补写汇总任务，原任务包、版本、摘要和下载内容保持不变。

- 显式指定的任务必须在原图上满足覆盖检查。派生节点最多有 32 个直接前置，执行范围连同任务集根和派生节点最多 256 项。超限时拒绝启动，不能截断依赖。
- 启动确认复核原计划版本、选择和授权。恢复时从绑定的任务包重建执行图，核对冻结的任务集合和最终任务身份。平台原生任务仍使用各自的任务图。
- [任务库](../internal/app/localtasks/execution.go)只在用户任务全部完成且没有占用后，才允许领取派生步骤。用户任务的完成计数不包含该步骤，需另查原集成完成回执。
- 仅对派生步骤，[受管交付](../internal/app/collaboration/code_submission.go)允许在无需改动时直接提交准备版本的检查证据。工作区须干净，检查摘要须匹配，必需检查至少一项通过且没有未验项。若 Scion 返回 `no_target_diff`，先核对目标是否已包含结果，不制造空提交。
- 最终集成逐项核验整份计划。[待答问题检查](../internal/room/collaboration_question.go)能拦住已记录的未决选择。若没人提问，仍需 Worker 和 Lead 对照计划识别缺失的业务决定，不能用最终合入授权代替用户答复。

## 2. 身份、持久化与生命周期

| 对象 | 含义与边界 |
| --- | --- |
| `Definition` | 创建时冻结的原始来源消息引用、任务根、任务集合、最终集成任务、Lead、并发数、分支／操作范围和可选 `CodePolicy` |
| `TaskRef` | `provider + instance + scope + native_id`；不是查询条件，也不是 Assignment ID |
| `Assignment` | 一次任务承接及其准确 worker 身份；新任务使用新的 AgentID／MembershipID 和独立工作副本 |
| `Execution` / `Runner` | Assignment 的持久执行责任／运行协调器：执行权、依赖版本、交接、交付、验收、原操作回执与恢复 |
| `WorkID` / Session generation / turn | 既有输入续办、Session 代际和模型回合；都不能替代任务或 Assignment 身份 |
| operation ID / `revision` | 一次稳定操作及所属记录版本；技术操作的 execution revision 与人工控制的 control revision 分开使用 |

一个协作 Room 恰有一个 `lead`，执行成员为 `worker`；普通成员为 `conversation`，类别来自保存的配置。默认工作并发为 3，可配置 1—31；Lead 不占工作名额，但占 Room 成员总额度。并发上限之外仍受成员容量、平台 WIP 和执行资源限制。

未归档的 Assignment 占用 Room 并发名额，包括准备、等待答复、交付后评审、停止结清和结果未知。`submitted` 仅表示作者本轮编码结束，责任及名额仍保留。只有责任已结束并确认 `LocalSettled`，才能归档、移出活动成员并释放名额；历史身份、交付和消息仍保留。远程设备的跨 Room 名额单独计算。任务暂停且本地执行已结清时释放设备名额，继续时在原设备重新预留，绑定和任务责任不变。[生命周期判断](../internal/app/collaboration/lifecycle.go)分别表达 `CodingEnded`、`BusinessCompleted`、`CanArchive`，不能统一当作“任务完成”。

主要记录由 Room Store 保存：

| 位置 | 保存内容 |
| --- | --- |
| `collaboration-startups/<id>.json`（Store 根下） | 原启动卡片、选择、确认与启动状态 |
| `rooms/<room>/room-config.json` | 冻结的协作定义、角色、模型、身份与 Workspace 配置 |
| `rooms/<room>/collaboration/members.json` | 准备／退役事务及 Assignment 与成员的关联 |
| `rooms/<room>/collaboration/control.json` | 原发起人、派发／暂停／结束意愿、控制回执与 Epic 准备记录 |
| `rooms/<room>/collaboration/executions/<assignment>.json` | Execution、交付版本、技术结论、原生操作与结清回执 |
| `rooms/<room>/collaboration/claims/<assignment>/…` | 服务私有的原生责任记录；不提供给模型或公共投影 |

正式输入、问题、Room 消息、Session 和 Workspace 继续保存在各自 owner 的记录中，不复制到新的协作账本。实际目录以当前 Store 根为准，见[存储架构](storage-architecture.zh.md)。

## 3. 从发起到完成

### 发起与派发

1. **确认启动意图。** 用户在私信或普通 Room 明确要求协作。来源 Agent 用 `collaboration launch`，`plan` 仅为可选只读预览。默认返回启动卡片，用户调整后开始；仅显式要求按默认设置直接开始时才使用 `start_immediately`。缺少账号或任务信息时沿原卡片／选择流程补齐。
2. **预检并冻结。** 后端从保存的原人类消息绑定发起人，核对任务集合、依赖、最终集成任务、账号、仓库、模型与工具。完整代码流程额外预检三类绑定和闭环能力，不能因某一步可用而放行全部流程。
3. **创建关联 Room。** 保存来源引用、通用或显式选择的角色及执行配置，准备 Workspace 和 Lead；代码模式按原启动意图准备专属 Epic 分支。`dispatch_enabled` 表示已允许派发；来源收到链接后结束本轮，后续进展与决策留在协作 Room。
4. **后台选择候选。** [Room dispatcher](../internal/room/collaboration_dispatch.go)按定时／唤醒循环统一刷新选定范围和 native ready 事实。[候选决策](../internal/app/collaboration/dispatch.go)检查观察完整性、新鲜度、已占用／停止任务、平台认领和容量；父子层级不替代 `blocked_by` 依赖。
5. **建立执行。** 依赖必须有已确认的准确版本，代码依赖还要求相应合入与结清依据。同一轮内，宿主按候选顺序预留名额、准备成员工作区并持久化 Assignment，再按最终成员版本逐个校验和绑定工具。Room 服务和成员按顺序装配，每个 Runner 装配完成后即可独立领取任务、准备代码基线并发布 `assignment_ready` 定向输入。并行任务无需等待前一个任务完成代码准备。worker 沿正式输入和既有 MemberAgent 回合执行；后端持续维护责任，不依赖页面在线。

### 工作与交付

worker 读取任务正文、验收要求、仓库指令、初始基线、依赖版本和操作范围，在自己的 Workspace 工作。`checkpoint` 记录实际进展或等待原因；模型 idle、回合结束和心跳都不证明业务完成。

无 `CodePolicy` 的任务沿 `TaskFacts / TaskClaims / TaskDeliveries` 合同认领、检查点、交付核对和完成；仅发布任务分支不等于合入目标分支。显式 `CodePolicy` 使用受管代码流程：

```text
专属 Epic 分支与准确任务基线
  → worker 实现并在本地测试
  → submit_delivery 保存文件清单、内容摘要、提交说明、作者报告和 PR 正文，worker 结束回合
  → 后端分轮 commit → publish → review → delivery，复用原步骤与准确回执
      （原工具／Session 结清后才推进；processing 不表示已交付）
      ├─ auto 普通子任务：后端交接、合入、核对实际结果、完成与结清
      └─ lead_review 子任务 / 两档最终集成：Lead 独立验收流程（见下表）
  → 原生任务完成 + 本地结清 → 归档 → 下游任务准入
```

个人部署启用本机 Codex 后，新卡片展示服务机、运行账号和受管模型。原用户选择 Codex 时，先在临时目录检查真实只读回合、线程恢复、权限和检查命令，再保存启动选择。创建时只从已确认卡片读取后端，成员事务沿用冻结的 Worker 预设。已保存的执行不因安装配置改变而切换后端。

个人版和多用户版都可选择私有远程 Codex。待确认卡片只在发起人的网页视图实时列出本 Space、当前仓库的候选设备。确认后，代码授权中的原用户、Room 配置中的 Space 和允许设备集合共同限定派工范围。Assignment 在成员日志中占用一台设备，恢复时继续使用原绑定。服务端按 Space 装配远程会话，Worker 通过主服务的 `/v1/collaboration/workers/` 凭设备密钥领取操作和读取源码。多用户连接使用站点 HTTPS。个人版同机可用回环 HTTP，显式启用局域网访问后也允许通过面板列出的私有 IP 和端口进行明文测试。网页管理沿用所属 Space 的浏览器身份。其他成员和来源 Agent 看不到候选清单。

新建代码协作冻结 `managed_commit=true`。Worker 的账号绑定用于服务端授权和撤权，不能直接调用平台工具。缺少评论或历史时通过 `message` 向 Lead 补问。旧协作保留原角色、准确 commit 输入和已有工具权限。

在工作副本根目录运行 `"$TEAMX_CLI" collaboration status --check -- go test ./...`（按任务替换测试命令）。命令只在本机执行。CLI 比较执行前后的工作副本、依赖和执行版本。使用返回的 `checked_digest`、`revision` 和实际证据交付。测试条件改变后重新检查，无法关联的证据列入 `unverified`。服务端在原执行记录中保存请求，待 Worker 和工具退出后核对清单，再以原成员身份提交。丢失应答时按原操作只读核对父版本、消息、作者、路径、内容和模式，结果未知时保留现场。正式补验可复用已发布版本，代码返工必须换版。

交付报告优先通过 `submit_delivery --input -` 传入。使用文件时放在工作副本外，发布前仍检查副本是否干净。

发布和 Review 回执都已保存后，正式交付仍需核对工作区、候选、任务范围、依赖和权限。遇到明确的读取超时或暂不可用，服务按原交付最多再查三次。确认冲突、拒权或重试耗尽后，任务详情和 Room 事项提供「核对原交付」。工作区不符时，先保留本地改动，确认并恢复原提交和干净工作区，再核对。核对通过后点击「继续任务」。服务沿原交付重新检查准入，保留已确认的发布和 Review，不要求 Worker 再次提交。

运行中的 Room 接入新 Worker 时，先保存初始检查点，再启动成员。即使第一次交付前就停止，也能沿正常路径检查和结清。Room 装配成功后，单个任务启动失败仍可打开房间查看进度和操作其他任务。

代码准备写入返回暂时不可用或结果未知时，Runner 在原超时范围内只读核对一次原请求。确认分支、基线和依赖后，仍须通过原责任和启动检查才能交付。若结果仍不明确，任务保留原责任和准备记录，等待核对或显式停止，不自动重建分支。用户已发出的停止请求仍然有效。

运行中、交付后或等待评审与最终授权时，如果心跳结果未知且首次只读核对暂时失败，服务从续期失败和相关范围读取失败中较早的一次起算，保留 90 秒自动恢复窗口。任务范围读取先恢复时，服务继续等待原责任核对。只有原责任仍有效、本地工作已结清、故障后的任务范围和依赖校验通过、控制版本及交付归属未变且没有其他未决写入，服务才按故障前的进度继续。

- 编码期间核对原责任遇到任务读取失败（`timeout`、`unavailable`、`unclassified`）时，服务只对同一笔未决心跳重试只读核对。重复失败不延长窗口，权限拒绝时转人工核对。
- 尚未保存提交时，服务检查原会话、启动条件和权限，恢复原 Worker 的同一份输入。版本冲突且明确未生效的提交不会自动重放。
- 原提交已保存且正在处理时，服务按已有回执继续处理，跳过已确认成功的发布和 PR 创建步骤，不重启 Worker。
- 交付已保存且尚未交接时，服务恢复到待验收，沿用原有验收规则。
- 已交接且尚未取得最终授权时，服务还会核对原分支、Review 版本和评审阶段的执行权。核对通过后回到原评审阶段，保留验收记录，仍按原策略等待授权。

交付后等待验收时，任务范围读取暂时失败也会触发只读核对。服务从首次失败起保留 90 秒，重复失败不延长窗口。待本地工作结清后，服务重新核对任务、依赖、分支、Review 版本和原执行权。交接前恢复到待验收，交接后恢复到原 Review 阶段。已有验收记录保留，仍按原规则独立验收和授权，不重启 Worker 或重建 Review。

任务已经暂停时，临时读取失败会显示待核对。后续完整、及时的任务和依赖核对通过后，只清除本次临时读取错误，保留暂停。权限拒绝、事实冲突和其他未决操作仍需显式处理。

当下一步是由操作者继续任务时，列表和拓扑图优先显示「已暂停，待继续」，原阶段作为补充信息。任务详情把失效、已处理等操作记录放在「执行详情」中。暂停期间不向 Lead 派发复评。继续后，若当前交付仍需独立核验，服务按验收轮次区分旧结论失效后的复评通知。同一轮的重复同步复用原回执。技术评审由 Lead 处理，满足最终合入条件且仍需人工授权时，原用户才可操作授权卡片。

服务不重放结果未知的心跳或其他写入，不覆盖用户暂停或停止。窗口到期仍未恢复或发现责任丢失等明确异常时，保留人工核对入口。

启动卡片分别确认子任务与最终目标的合入方式。子任务默认自动合入 Epic，也可以要求 Lead 逐项评审。最终合入默认手动确认，原用户也可在启动时选择自动合入，提前授权本次协作的指定目标分支（`Authorization.MergeFinal`）。两种选择都保留最终独立核验、平台门禁和合入结果核验。更换目标分支时需重新选择自动合入。

| 环节 | `auto` 普通子任务 | `lead_review` 子任务及所有最终集成任务 |
| --- | --- | --- |
| 交付依据 | 绑定准确 commit 的作者检查：有必需通过项、全部必需项通过、无失败项及未验项 | 保存真实交付、测试证据和全部未验项，交由 Lead 处理 |
| Review 交接 | 后端 `automatic_submit`，停止作者编码、结清本地执行并保留原责任 | Lead 保存 `ready_for_review` 作者版本结论，服务据此结清作者并交接；这一步不要求最终目标授权 |
| 合入前 | 后端按作者报告和平台事实推进，不生成独立技术 acceptance | 交接后 Lead 独立核验准确作者版本及原未验项，保存 `accepted`；复用仍有效的结论 |
| 合入 | 后端 `automatic_merge`，重查原授权、原生门禁及执行责任 | Lead 用受管 `merge`；最终目标缺权限时，由原人类在协作 Room 授权 |
| 合入后 | 后端核对原合入回执、准确结果与目标包含关系，`automatic_finish`；不声称独立测试 | Lead 独立验证实际 merge result，保存对应结论，服务复核后完成原生任务并结清 |

普通子任务从专属任务分支合入本次 Epic，最终集成任务合入冻结的目标分支。新代码策略默认 `auto`；保存的旧策略保留原语义。最终集成始终使用独立验证。正常自动路径中，Lead 等最终 worker 正式交付后再验证最终候选及其合入结果，不逐项测试普通子任务，也不提前把 Epic 基线测试当最终验证。

Execution v4 和 v5 使用相同的交付机制，将有界 `DeliverySubmission` 存在原 Execution 中，完成进度由原 publication／Review／DeliveryVersion 回执推导。每次调用 `AdvanceCode` 最多执行一个有副作用的交付子步骤。Room 只有一个 Runner 时，首次交付的上一步确证并释放调用后，调度器可在原 20 秒窗口内再次调用。每次都重新检查已保存的进度、控制、成员和剩余预算。正式交付后只可继续已就绪的服务交接，合入另等下一轮。多个 Runner 仍按原轮转和配对规则推进。

停用新派发时，唯一 Runner 完成并结清后，Room 仍读取写后的完整任务范围。若本轮读取新鲜、完整且控制版本未变，就省去这次完成自身触发的额外唤醒。失败或观察不完整时保留唤醒。外部信号、显式刷新和 10 秒定时复查保持独立。

受管交付首次创建 Review 后遇到超时或服务暂不可用时，调度器最多再用三轮只读核对原请求。确认后沿用原交付，仍须验证工作区、远端版本、任务范围和执行权。暂停、控制变更或核对次数耗尽时停止自动核对，未决结果交由操作者处理，禁止重发写入。旧执行、冻结角色和已恢复 Session 保留原路径，不自动迁移。

Room dispatcher 轮转唤醒各 Assignment 的 [Runner.AdvanceCode](../internal/app/collaboration/code_advance.go)。Runner 先核对控制与未决回执，再推进已保存的交付或恢复原操作。两档都可以只读刷新已交接的 Review，只有普通自动子任务由服务发起合入。原合入结果沿独立只读预算观察，进度查询不触发平台操作。

新建代码协作（Room 配置 v6、Definition v4、CodePolicy v2、Execution v5） 在严格子任务和最终集成上由服务按已保存的 `ready_for_review` 结清作者并交接。Lead 仍需单独保存作者版本的 `accepted` 并明确请求合入。Lead 独立验证原合入回执中的准确结果并保存通过结论后，服务复核目标包含关系，完成原生任务并结清本地执行。原生完成后若本地结清失败，依赖和归档仍需等待。旧 Room 配置 v5 的 Definition v3 继续以 Execution v4 创建后续任务，独立验收路径保留 Lead 的两次 `finish`。

新流程的 Room 调度器根据同一份进度投影恢复 Lead 所需的正式输入。交接后在可验收时唤醒，原生门禁仍在等待时不重复投递。Agent 从 `guidance` 取得当前动作和原引用，从 `handoff_evidence` 查看可复用检查和需重验项。最终授权仍沿原卡片及沟通兜底处理。

两档都保留真实 Review、原生 required checks／approval、执行责任和用户授权检查。技术结论、原生平台批准、最终目标授权是不同事实：普通同意消息不替代批准；原始 `approved=false` 或 optional check 未通过，也不能自行解释成必需批准缺失。按保存的分类门禁和 `next` 选择下一步，实际写入入口仍重新检查。

返工通过 `request_changes` 对准确当前交付发起补充验证或代码修改；普通聊天不能重新开放已交付 worker。补充验证可保留原 commit，代码返工需新准确版本，后续 delivery 显式替代原交付；旧验收随技术请求／交付换版失效。原责任和 Review 能合法继续时复用它们，不随意换成员。

复查已合入结果时，服务并行读取任务范围和原合入回执，并校验合入结果的两个父版本。两路读取都结束且校验通过后，才核对依赖、读取当前目标分支并验证祖先关系。合入复查失败时取消任务范围读取，等待其退出后再返回。每次复查独立读取，不跨轮缓存。

Scion 的服务端收尾分三轮调度，每轮沿用 20 秒上限。第一轮复核合入结果和权限，关闭任务并保存原请求的成功回执（`acknowledged`）。第二轮只读核对 Review 和任务关闭时间线，通过后记录来源已完成（`applied`）。第三轮复查实际合入版本、当前目标和依赖祖先，结清本地执行后才可归档或放行依赖。只有同一 Runner 紧接的下一轮可沿用仍新鲜且执行版本未变的来源核对结果。重启、控制变化或结清重试时需重新核对。缺少持久成功回执的 `pending` 保留原请求，禁止自动重发。

全局收尾由 Lead 核对冻结范围：原生任务状态、最终集成及准确依赖版本、实际验证、执行结清和未决回执。`not_planned` 的已结清取消任务单独呈现，不伪装成成功交付；总体完成仍取决于有效范围与集成依据。代码合入不包含部署授权。

## 4. Agent 提示词、输入与工具

### 上下文如何进入模型

| 来源 | 内容及作用 |
| --- | --- |
| [公共指引](../internal/room/prompts/agent-guide.md) | 普通会话与协作 Room 共享参与规则、启动入口、定向可见性、授权边界和未知结果处理 |
| [协作执行指引](../internal/room/prompts/collaboration-guide.md) | 在协作 Room 的公共指引后追加分派、交付、验收、合入和负责人提醒的执行说明 |
| [DSH guide](../internal/room/prompts/dsh-guide.md) | worker 和普通会话可用内部助手，助手沿当前 membership 工作。协作 Lead [关闭 DSH 内部多 Agent 工具](../internal/agent/dsh/state.go)，通过 TeamX 定向通信，等待期间结束回合，由正式输入唤醒 |
| [冻结角色](../internal/room/collaboration_defaults.go) | Lead 负责协调、独立验证和范围收尾；worker 负责准确版本的执行、测试和交付；模型配置与角色文本在创建时保存 |
| [任务交接](../internal/app/collaboration/execution.go)与[代码准备](../internal/app/collaboration/code_preparation.go) | Assignment、原生任务及验收要求、基线、准确依赖、分支／操作范围及代码准备事实；通过定向正式输入交付 |
| 本轮通知与恢复上下文 | 当前回合、规则、输入目录和相关材料；轮换后恢复有界可见上下文，不授予新权限或重放旧工作 |
| [CLI 帮助](../internal/room/collaboration_cli.go)、[Scion managed-code](../internal/app/builtinplatforms/scion/guidance/managed-code.md) | 按需获取准确参数、原操作恢复规则和平台工作方式；复用已知指引，无需每步重读 |

[`dshBackend.componentOptions`](../internal/room/dsh.go)将公共指引、DSH 指引、Session 身份和角色组合成固定 Instructions，DSH 写入 Session 专属 `home/AGENTS.md`。任务和动态状态通过正式输入及回合上下文提供；完整组装与生效边界见 [Agent Instructions](agent-instructions.zh.md)。当前组装还支持恢复冻结 Instructions，不应通过手改 Session 文件同步新提示词。

### 工具按责任开放

模型通过 `"$TEAMX_CLI" collaboration COMMAND` 调用业务协议，CLI 绑定当前成员后请求 `/v1/collaboration/…`；命令可见或离线帮助可读都不代表有执行权限。以下按责任归类，实际准入由服务端验证：

| 调用者 | 常用入口 | 边界 |
| --- | --- | --- |
| 来源 Agent | `launch`、可选 `plan`、`launch-status`；明确获原人类指令后的 `end/delete` | 查询原关联结果；不能作为新 Room 的 Lead 或控制其他会话 |
| Lead | `overview`、`status`、`message`、问题相关入口、`acceptance`、`request_changes`、`merge`、`finish` | 技术判断不授予工具、控制或最终目标权限；自动子任务的正常推进归后端 |
| worker | `status`、`checkpoint`、`message`、`question`、`submit_delivery`（新代码执行）；旧执行保留 `publish/review/delivery` | 仅原 Assignment 的合法阶段；不能手动认领、完成、关闭或释放原生任务 |
| 人／操作员 | `prepare-lead`、`constraints`、`reply`、`start/stop`、`pause/continue/reconcile`、`control` 及准入的技术操作 | 保留原控制身份、版本和恢复 owner；Agent 不能借帮助或普通答复取得这些控制权 |
| Lead 和保留原生入口的旧执行 | `tools run ENTRY`、`tools skill ENTRY --topic managed-code` | 准确工具绑定、账号和自己的工作副本；受管发布／Review／合入不能被原生写命令绕过 |

`--assignment` 选择任务承接，`--id` 标识本次操作；launch ID、delivery ID 与 Room ID 各有用途。`--input FILE|-` 接受文件或标准输入。需要 revision 的操作使用所属记录的准确版本；回执不确定时保留原 ID、原正文和原版本。字段细节以相应 `COMMAND --help` 为准，本文不复制 JSON 协议。

`overview` 只向目标 Lead 返回冻结范围及 `progress.tasks`；来源查 `launch-status`，单项查 `status --assignment`。Agent 状态输出保留当前证据、所查询操作和全部未决操作，旧成功／被替代历史按需用 `--detail`。`stage`、`runtime_state`、`reasons`、`next` 和临时 `guidance` 分别说明业务阶段、运行状态、原因和下一责任方；都不是放宽准入的指令。

### 消息与人类问题

协作公共讨论自动交给 Lead；worker 接收订阅的定向输入，可以按权限回看 History。定向正文仅操作员、作者及固定接收人可见，Lead 不自动读取所有 worker 私聊。

[`message`](../internal/room/collaboration_message.go)使用 `target={kind:lead}` 或 `target={kind:assignment,id:准确Assignment}`，服务端解析冻结成员；`--assignment` 是消息关联的任务，`target.id` 才是接收方任务。`shared` 仅额外抄送 Lead。消息保存和正式输入消费由 Room／输入 owner 负责，投递成功不代表任务完成；历史同 ID 回执不改投后来的替代成员。

[`question → question_read → publish_question → reply`](../internal/room/collaboration_coordination.go)复用已有 followup／matter owner：保存原作者和准确问题引用，Lead 读取并组织人类决策，原问题 owner 保存真实答复，服务定向返还执行者。业务答复不授予工具或取消暂停。

需要最终授权、合格原生批准或操作员修复时，后端保存操作通知／卡片并向 Lead 交付 `collaboration_attention_required`；Lead 核对仍未解决的事项，用真实公开回复关联原通知并简洁说明所需操作。后台保留有界兜底；日常执行、等待和可恢复瞬态失败留在进度投影中。相关入口为[操作通知](../internal/room/collaboration_operations.go)及[提醒协调](../internal/room/collaboration_attention.go)。

## 5. 暂停、恢复与结束

派发暂停、单项执行暂停／停止、Room 整体控制和结束是不同意愿。禁用新派发不等于取消正在执行的任务；暂停保留原身份、续办与责任，停止／结束沿原 owner 取消并等待 Session、工具、输入及原生责任结清。执行责任过期或丢失也不能代替本地结清证明。

外部写入先保存意图再执行，保存准确请求和结果。超时、断连、进程中断不证明写入失败：`unknown/pending` 保留原 ID、正文、版本和恢复 owner，通过原回执／原生只读核对确定结果，不换 ID 重放、不重新认领。明确 `not_applied` 的拒绝才允许在既有授权内修正请求；已完成回执直接复用。

托管提交已落盘后，发布前的工作区、任务范围或责任读取遇到临时错误，服务在原超时内最多重查一次，重新检查权限和执行控制。调用发布接口后不走这条重试路径。最近一次发布明确为 `not_applied` 且本地版本未变时，同一 Worker 可在原任务和同一轮技术要求下重跑检查，用新交付 ID、空 `paths`、原变更说明和新证据重交，省略提交消息。服务保留原拒绝回执，复用本地提交，生成新的发布请求。补充验证沿用已交付版本的发布回执。

合盖休眠后，代码任务沿原执行身份续期。若心跳报告执行权丢失，服务只读核对原责任。确认仍有效时沿用原进度和人工控制。平台确认原责任已结束后，服务保留交付和验收记录，对已结清且有交付的执行核对原 Review、提交版本及目标分支。任务详情中可先「归档原执行」，再单独决定是否「重新安排此任务」。归档会再次核对原责任。若归属不明或已被接管，先「核对执行权」。新执行仍须独立验收。

对于已经发出的合入，保留的后台服务可以在原恢复准入内只读核对原结果；这不执行第二次合入、不解除暂停，也不替代完成与结清。仍无法确认时保留原操作员核对入口，见 [`ObservePendingMerge`](../internal/app/collaboration/code_merge.go)。

恢复先核对原 Assignment、执行责任、依赖与来源事实、工具和人工控制，再通过既有 Session 恢复检查；不能以新 Session 或补造结清记录绕过。已分类的瞬态 scope 读取故障可在重新验证全部条件后自动恢复原执行；结构冲突、截断、过时事实和未分类历史状态保留阻断。[实现入口](../internal/room/collaboration_scope_recovery.go)说明自动恢复条件。

来源会话的 `end` 需原人类明确意图及准确关联目标：停止后保留历史，不把未完成原生任务标成成功；`delete` 另需明确删除意图、结清与删除回执。`launch-status` 只读查询原启动／结束／删除事实，查询本身不继续这些操作，目标缺失也不证明删除成功。入口见[来源结束](../internal/room/collaboration_source_end.go)、[来源删除](../internal/room/collaboration_source_delete.go)。

## 6. 开发时从哪里继续读

| 需要修改的行为 | 首先阅读 |
| --- | --- |
| 启动卡片、默认模式、创建与预检 | [`collaboration_conversation.go`](../internal/room/collaboration_conversation.go)、[`collaboration_startup.go`](../internal/room/collaboration_startup.go)、[`collaboration_code_policy.go`](../internal/room/collaboration_code_policy.go) |
| 派发、成员准备／退役、运行装配 | [`collaboration_dispatch.go`](../internal/room/collaboration_dispatch.go)、[`collaboration_members.go`](../internal/room/collaboration_members.go)、[`collaboration_execution.go`](../internal/room/collaboration_execution.go) |
| 代码闭环、自动推进、下一步判断 | [`code_policy.go`](../internal/app/collaboration/code_policy.go)、[`code_advance.go`](../internal/app/collaboration/code_advance.go)、[`code_next.go`](../internal/app/collaboration/code_next.go)；再按步骤读同目录 publication／review／acceptance／merge／completion |
| 状态聚合和 UI／Agent 投影 | [`task_progress.go`](../internal/app/collaboration/task_progress.go)、[`collaboration_progress.go`](../internal/room/collaboration_progress.go)、[`collaboration_agent_view.go`](../internal/room/collaboration_agent_view.go) |
| 提示词、CLI 或平台工作方式 | 公共 guide、冻结角色、对应 `collaboration_*_help.go`、平台 managed-code 指引及真实消费者一起检查 |

验证按改动选取核心 collaboration 测试、Room 协议／输入／权限测试和[平台依赖边界测试](../internal/architecture/collaboration_test.go)。真实 DSH、Hub、浏览器、安装包与部署验证是不同证据层，不能相互替代，入口见[测试说明](testing.zh.md)。检查业务结果时分开记录任务完成、合入版本独立验证、执行结清、重启后的状态和用户收到的最终答复。已有真实样本完成了合入与结清，却缺少 Lead 的最终文字，不能以任务状态替代消息回执。
