# TeamX Agent 架构解耦与多运行时接入方案

A0 基线已建立 · A1–A3 已实施 · A4 实施与隔离验证完成，开放验收待办 · A5 个人原生部署已实施并完成同机隔离验证 · A9a、A9b 个人部署跨机联合验收通过 · 代码基线 `e1e2dd9e` · 2026-12-24

## 1. 决策与实施主线

**产品目标是让用户像使用即时通讯工具一样，打开私信就能找助理，建房时能把熟悉的助理请到一起。** 一个助理对应一条私信，可以参加多个房间。每个房间独立管理成员、上下文和授权。保留团队模板和临时协作 Worker，用户无须事先配置一批 Agent。

**推荐顺序为 A0 + A1 → A2 + A3 → A4 → A9a → A9b。** 前两个阶段保持现有行为。A4 用一个真实只读操作检验业务复用，A9a 和 A9b 共同交付“选已有助理建房”。若近期优先验证 IM 体验，可在第二阶段后先做 A9a 和 A9b。两条路径分别评审新增的数据交付范围。

| 阶段 | 实施范围 | 交付判断 |
| --- | --- | --- |
| 一 · 公共成员工具（A0 + A1） | 随改动核对基线，收敛 send、history_list、history_read 的声明和适配 | 现有普通成员工具、旧会话和受管协作 Worker 均可按原方式工作 |
| 二 · 成员装配与准入（A2 + A3） | 分开角色、输入、执行位置和业务资格，核对绑定与调度 | 同一角色可复用交互逻辑，跨角色越权仍被拒绝。仅做架构整理可在此交付 |
| 三 · 平台只读复用（A4） | 先用受控响应验证应用层，再接通真实远程私信 | 用户通过已授权的 Gmail 入口查询合成邮件，成员准确回复一次，撤权后不可再读取 |
| 四 · 选助理建房（A9a + A9b） | 先验证普通房间按成员绑定内置和远程执行，再复用已有私信助理 | 用户直接勾选助理建房，同一助理可参加多个房间，能回到原私信且各处数据和授权独立 |

**独立验证**　第一阶段完成后，即可在隔离环境验证普通成员能否用 Codex Dynamic Tools 接收正式输入（第 12 节 A10）。它不阻塞 A4，A4 继续沿用已验证的 Room 文本交付。验证结论决定 A10 的生产实现。

**依赖与可选工作**　A9a 和 A9b 只需内置 DSH 和一台已配对的 Codex 设备，可独立于 A4、A6、A8、A10 交付。以下工作按实际需求选择。

| 需求 | 对应工作与依赖 |
| --- | --- |
| 用户已有外部 Agent | A5 先免配默认模型，再独立验证无需安装 DSH。第二阶段后可先于 A4 |
| 外部模型可配置、同设备多实例或第二种后端 | A6 可先让单实例设置模型和推理强度。仅在需要并存时扩展设备清单。A8 验证第二种真实后端 |
| 部署隔离 | A7 按实际依赖推进。Linux 多用户版无需安装 DSH 时联合验收 A5 和 A7 |
| 向已有房间邀请助理 | A9c 按需处理动态加入、移除和重新加入。无需先建立独立联系人库 |
| 多来源输入、授权写入和扩展场景 | A10–A12 按来源、操作和环境分别验收。涉及通知消费的路径须先通过对应的 A10 验证 |

**后续开发、验收和进度只维护本文的 A 系列。** 编号便于引用，实施顺序看依赖和实际需求。[原远程 Codex 方案](REMOTE-CODEX-MEMBER-PLAN.zh.md)仅供追溯历史设计与 R0–R2 证据。[R2 试用记录](implementation/remote-codex-member-r2.zh.md)中的个人部署跨机结果不能代替 Linux 多用户私信验收。A0 继续跟踪本地命令取消后的结清、回归遗留和未完成的环境补验。多用户开放前另验两用户同名设备、跨用户请求被拒及一方撤权不影响另一方。

### 1.1 设计原则与职责边界

**按业务角色统一跨后端交互。** 同一角色优先共用工具语义、输入选择、消费规则、授权、Skill 和业务回执。CLI、MCP 和原生工具可采用适合各自协议的调用形式。不同角色只获得各自履职所需的入口。保持工具可发现、参数少、结果可核对，模型无需判断传输协议、复制执行身份或自行确认消费。

**从实际调用出发。** 优先复用已装配的依赖、接口和业务记录。能可靠推导的信息不再持久化。只有多个真实调用方共享同一语义，或已有明确的替换需求时才提取抽象。保留直接分支，避免引入通用工具注册中心、权限描述语言或第二份成员能力表。

**业务核心只依赖成员可执行的业务操作和可信结果。** Room、Inbox、Matters、Actions、Policy、Calendar、协作和平台模块各自拥有业务状态、权限和恢复。它们应能在没有模型请求的测试中处理消息、通知、授权及回执。成员运行时仍需理解自动成员的调度、上下文、正式输入、会话和结清。具体模型、账号登录、原生协议和沙箱实现留在相应适配与部署装配处。

```text
业务模块 ←── 成员身份、业务请求和回执 ──→ 成员运行时
                                         ├─ 本地装配 → 所选 Backend → 本地执行环境
                                         └─ WorkerLink → teamx-worker → 所选 Backend → 设备执行环境

服务端平台外部命令 ─┐
Workspace 命令 ─────┴─→ 部署绑定的命令执行环境（按用户、Space 和获准目录隔离）
```

本地直接调用，远程复用既有设备连接。两者共享适用的选择、输入与结果语义。执行环境是 Agent 和服务端命令共同使用的基础设施，具体准入和资源生命周期各自保留。进程内平台 API 继续执行账号、凭据、授权和数据范围检查。

| 概念 | 回答的问题 | 身份与变化 |
| --- | --- | --- |
| 助理 | 用户平时找谁、建房时能邀请谁 | 首版以同一用户、同一 Space 下的已有私信为入口。名称和头像用于识别，来源引用只用于复用与导航 |
| 成员 Member | 在哪个房间承担什么职责 | [MemberIdentity](../internal/identity/identity.go#L15) 包含 RoomID、RoomInstance、AgentID、MembershipID。角色和 Assignment 决定职责 |
| 私有上下文 Session | 本次工作延续哪段原生上下文 | 隶属于具体成员。原生会话轮换、恢复不增加聊天列表中的私信条目 |
| 设备 Device | 工作在哪里执行、谁授权连接 | 现有私有配对、设备 ID、Host、用途及用户和 Space 归属。一次配对可提供多种运行时 |
| 后端 Backend | 如何驱动 Agent | DSH/ACP、Codex App Server 等原生适配。协议实现决定如何证明输入和恢复 |
| 运行时 Runtime | 使用哪个已配置的执行实例 | 所属宿主内稳定的实例标识，关联后端、账号边界、安装及可用能力。同类后端可有多个实例 |
| 模型配置 | 谁提供模型、账号和推理偏好 | 内置 DSH 使用 TeamX 模型目录。外部实例逐步支持设备侧配置，按能核实的范围展示。不能从执行位置推断配置归属 |
| 执行环境 | 进程可访问哪些资源 | 部署或设备控制 Native、SRT 或原生沙箱。普通成员和模型不能要求降低隔离级别 |

例如 MacBook 上的个人 Codex 和工作 Codex 可共享同一后端实现，分别保留账号和私有目录，共用设备名额。一个实例可以供助理和开发者使用，各成员仍独立绑定会话、工作区和授权。模型名、设备显示名和安装路径均不适合作为运行时 ID。

**角色边界**　`teamx-worker` 是设备宿主，受管协作 Worker 是承担 Assignment 的业务角色。共用设备、Backend 或执行名额不授予彼此的业务权限。

| 角色 | 优先复用 | 必须保留 |
| --- | --- | --- |
| 普通助理与 Room 成员 | 适用的 inbox_list/read、history_list/read、send 及按需发现的平台入口 | 各自的可见范围、发言规则、订阅及账号授权。目标入口以实际支持和验收为准 |
| 协作 Lead | 已获准的成员交互、任务事实与协作工具 | 派工、判断交付和独立验收职责，不能由 Worker 自行代替 |
| 受管协作 Worker | 原生驱动、适用的页面证明、取消和退出处理 | 原 Assignment 正式交接、仓库与目录准入、定向沟通、检查点及交付。保留现有受限入口，不增加普通成员工具或额外找任务步骤 |

[Codex 工厂](../builtin/agents/codex/factory.go#L250) 区分普通成员与受管任务。[受限 collaboration 入口](../internal/room/codex_worker.go#L51) 继续只允许既有操作，沿用 [Assignment 与 HandoffSeq 校验](../internal/room/dsh_host.go#L216)。本次主线对受管 Worker 只做必要的共用接线和兼容回归。禁止要求它通过普通 Inbox 寻找已交接任务，也禁止普通成员伪造协作事件取得源码或提交交付物。

### 1.2 部署组合和验证目标

| 组合 | Agent 来源 | 服务端仍需承担的责任 |
| --- | --- | --- |
| 个人标准版 | 默认 DSH，可搭配私有设备 | 维持现有首次配置和 Native 执行，显式选择的隔离策略继续有效 |
| 个人版仅用外部 Agent | 用户设备 | A5 先验证免配模型，再验证无本机 DSH 的启动、配对、会话和维护，工具按实际可用范围装配 |
| Linux 多用户标准版 | 服务端 DSH 与各用户的获准设备 | 保持现有部署准入、认证、SRT、Space 隔离及版本恢复要求 |
| Linux 多用户仅用外部 Agent | 各用户自己的运行时 | A5 与 A7 联合验证，服务端仍须隔离平台外部命令及 Workspace 命令 |

这些是装配和验收组合，不要求为每种组合发布独立产品。继续遵守 [boot.Run](../boot/run.go) 的显式扩展选择，包括空选择。区分“不需要默认模型配置”“不需要安装 DSH”和“构建依赖中没有 DSH”。最后一项涉及分包和构建选择，只有实际交付需要时才开展，需用独立构建和依赖检查证明。

### 1.3 用户入口与助理复用

沿用[统一会话列表](conversations.zh.md)和[创建对话框](../internal/web/assets/features/rooms.mjs#L312)。沿着用户的操作组织功能，保留“新建私信”“新建房间”两个入口。以下为目标体验，现有代码仍有第 2 节所列限制。

| 用户想做的事 | 默认路径 | 需要用户决定的事 |
| --- | --- | --- |
| 第一次聊天 | 配置内置模型后进入默认助理。仅用外部设备时从新建私信进入配对 | 仅在缺少可用执行方式时引导配置或配对 |
| 增加另一位助理 | 新建私信，一次操作创建并进入。名称可用默认值，职责按需填写或后续编辑 | 有其他可用执行方式时才展示可选项，例如“内置助理”“MacBook · Codex”。模型和推理强度放在详情里 |
| 再次找 Bob | 从列表或有关联的房间成员档案打开原私信 | 不要求选择新聊天、线程或原生 Session。需要另一位独立助理时另建私信 |
| 请几位助理一起讨论 | 新建房间 → 勾选已有助理 → 创建。也可直接用团队模板 | 展示会接收房间内容的外部设备、模型服务和范围，确认后才可交付。无需逐人重选设备或模型 |

保留模板中独立定义的成员和 Assignment 临时 Worker。两者都不会自动出现在私信列表。首版不增加 Agent 管理中心、全局调度、联系人数据库或多层聊天导航。仅当需要在删除私信后保留联系人、独立维护档案或将修改显式应用到多个房间时，再评估独立 `AgentProfile`。不按名称合并历史私信。

**身份可复用，聊天内容各自独立。** 建房时说明“助理不会自动读取与它的私信或其他房间的聊天记录”。需要带入背景时由用户明确选择材料并按目标房间权限分享。通用专长可由明确保存的基础指令或适用 Skill 表达。项目知识留在所属房间和工作区，不自动从聊天提炼跨房间记忆或长期规则。

## 2. 第一阶段 · 随工具改动核对基线（A0）

### 2.1 会话、身份和执行位置

| 环节 | 当前代码及事实 | 设计决定 |
| --- | --- | --- |
| 成员选择 | [teams.go](../internal/room/teams.go#L343) 按会话选择设备并固定助理指令。[配置恢复](../internal/room/management.go#L538)和 [Room 快照](../internal/room/state.go#L245)还校验角色、资源及单成员条件 | 保留 R2 数据约束。A9a 联动处理创建、持久化、重开和结清 |
| 运行时装配 | [runtime_assembly.go](../internal/room/runtime_assembly.go#L253) 中普通成员取 Runner 的设备，协作 Worker 可从 Assignment 取远程工厂。后者的 Runner.Device 可以为空 | 区分角色、执行位置和原生协议。不能从 Device 反推全部权限 |
| 会话选择 | [memberBackend](../internal/room/dsh_lifecycle.go#L214) 在 A0 时为 Codex 选择工厂、设置 nativePage 和统一输入后提前返回。A2 已将[角色准入](../internal/room/dsh.go#L142)与交付方式分开 | 将共同装配从工厂分支移出，保持角色准入独立。继续通过所选 Factory 做打开和检查 |
| 一轮执行 | [agent.Session.Run](../agent/backend.go#L204) 已统一 PrepareTurn、RunPrompt/RunPage、Finish 和 Close。[sessionHost](../internal/room/agent_assembly.go#L55) 连接 Room | 沿用现有生命周期。保持 [savedFactory](../internal/room/agent_assembly.go#L16) 对已退役成员和旧代际的离线检查 |
| 设备及容量 | [reserveTurn 和 memberAuthorized](../internal/room/remote_member.go#L105) 校验设备、名额、执行令牌、服务和代际。[ExecutionScope](../internal/collaboration/workerlink/link.go#L97) 区分普通私有配对与固定仓库授权 | 保留位置相关逻辑、同设备共享容量、取消及退出证明。固定仓库授权不能获得普通成员用途 |

**新建与启动分开。** 当前[初始调度](../internal/room/default_assistant.go#L188)默认启用个人助理和新建远程私信，手动新建的内置私信默认暂停。创建本身不触发模型。保留现有启停意图，暂停时在聊天入口说明并提供启用操作。进入私信、选择助理、创建房间都不代替用户发消息或授予平台权限。

**实际要保留的组合**如下。普通成员、协作 Lead 和受管 Worker 继续服从各自的角色规则。

| 已有路径 | 业务入口 | 正式输入与限制 |
| --- | --- | --- |
| DSH 私信、普通 Room | 现有业务 CLI、History MCP，按角色和配置提供工具 | 保留现有统一输入 CLI/MCP 及仍在使用的其他配置，材料按原能力交付 |
| DSH 受管 Worker | 受限协作入口 | 保留原 Assignment 准入、交付和恢复 |
| 本机或远程 Codex 受管 Worker | 绑定 Assignment 的 collaboration 工具 | 原生页面、正式交接、仓库及独立验收约束 |
| 远程 Codex 正式成员 | send、history_list、history_read | 单助理私信、文本 Room 页、仅 Room 历史、末页确认后工作 |

本机 Codex 普通成员、远程 Claude Code 和纯 Codex 部署不在当前产品能力内。现有 [WorkerLink 握手](../internal/collaboration/workerlink/server/work.go#L17)、[预检](../internal/room/collaboration_remote_worker.go#L197)和[设备退出核对](../cmd/teamx-worker/member.go#L38)仍认识 Codex。新增第二种远程后端时要替换这些具体装配，不能仅实现 Factory 就宣称已支持。

### 2.2 发言、历史与回执

```text
DSH CLI → HTTP 发言 ─────────────────────────→ service.postMessage → Room
DSH MCP → History ───────────────────────────→ prepareHistory
Codex Dynamic Tools → teamx-worker → WorkerLink
  → remoteTurn.handle → memberCall ┬→ 保存发布意图 → service.postMessage
                                   └→ historyCall → prepareHistory
```

[HTTP 发言](../internal/room/service.go#L1150)和[成员工具](../internal/room/remote_member.go#L174)已经共用业务提交。远程分支额外用 Operation 和原生 Call 生成消息 ID，先保存发布意图。结果未知时由 [readRemote](../internal/room/collaboration_remote_backend.go#L83) 对照原 Room、作者、成员、消息 ID、正文和回复目标。保留这一恢复责任。[历史查询](../internal/room/history.go#L213)共用快照、游标、可见性和预算，远程仅复制 JSON，不能消费未读输入。

还要区分三种证据。WorkerLink 的 Event ID 和摘要只解决当前操作内的重传，进程重启后不能据此推断业务成功。Room 消息或平台回执证明实际副作用。设备退出回执证明原执行已结清。三者各由原模块维护。

### 2.3 输入、上下文与恢复

[prepareTurn](../internal/room/dsh_host.go#L233) 已读取 Policy、时间、输入目录和续办事实。远程助理只投影 Policy.Effective，用回复通道说明替换目录展示。平台身份、Calendar 和恢复提示另有分支。生成了目录不代表成员可以读取其全部来源。

- DSH 通过输入绑定及 [MCP 确认入口](../internal/room/mcp_access.go#L160)等路径提交结果证明。
- Codex 的 [workerPage](../internal/room/codex_worker.go#L80) 固定 Room 流并拒绝附件。[原生执行](../builtin/agents/codex/page.go)在接收阶段独立核对原生记录。[远程回调](../internal/room/collaboration_remote_backend.go#L482)保存页面、核对原调用和完整正文，确认成功后才能进入工作阶段。
- 两者共用 [receiveGroupBodies 和 finishDelivery](../internal/room/input_stream_receipt.go#L38)。消费事实仍由输入模块更新。历史读取、工具执行成功、模型最终回答和活动事件都不能替代接收证明。

因此，开放 Inbox 至少涉及[来源目录](../internal/room/input_stream_catalog.go)、页面选择、原生证明和[页面续办](../internal/room/remote_member.go#L254)。只移除 `input.Inbox != nil` 的拒绝会留下错误的交付路径。

### 2.4 模型与推理强度基线

| 当前路径 | 配置事实 | 保留的约束 |
| --- | --- | --- |
| 内置 DSH | [成员选择](../internal/room/models.go#L121)可跟随默认或指定模型条目，推理强度可继承或覆盖。[单独调整强度](../internal/room/member_reasoning.go#L20)只更新未来选择 | 区分用户选择和当前 Session 实际快照。保留模型切换的验证与应用流程，单独改强度不改写已有 Session |
| 设备 Codex | [发现安装和凭据](../builtin/agents/codex/runtime.go#L20)后，在[独立目录](../builtin/agents/codex/factory.go#L417)写入 TeamX [受控配置](../builtin/agents/codex/config.toml#L1)。当前固定 `gpt-6.1-sol` 和 `low`，不直接使用日常 Codex 配置 | [线程握手](../builtin/agents/codex/factory.go#L571)核验模型、提供方和沙箱。推理强度只有配置依据，不能声称已核验实际生效。恢复还检查安装、账号、模型和配置摘要 |

常规预检只证明其检查过的条件。A0 记录默认选择、实际可核验参数、配置来源和会话代际。A1–A4 保持原固定值及校验，用于等价对照。A6 再按设备运行时的实际需求解除固定值依赖。

### 2.5 A0 实施前核对

选定基线提交和隔离数据，记录构建选择、Worker 版本、模型、设备、原试用限制及工作树差异。以第 2.1 节四类路径为清单，按受影响范围核对入口、授权、输入证明、操作结果与退出责任。已有证据仍适用时直接引用，缺少的基线随对应改动补齐。留存脱敏的旧握手、冻结指令、工具集合、请求摘要及未决恢复样例，优先复用现有夹具。不能将未提交的其他功能混入对照。

**通过条件**　能对照改动前后复跑第 11 节的代表路径。已知失败、未测组合和缺少的真实环境单列。没有原生或跨机环境时可先验证组件，保留对应实测待办，不能据此开放新增能力。

### 2.6 A0 基线记录（2026-12-24）

**已建立可复跑的组件基线。** 远程普通成员保持原试用范围，仅支持新建 Codex 单助理文本私信，仍需 DSH 部署配置。未改生产代码、协议、指令或日常服务。

**版本与隔离。** 从 main 的 `e1e2dd9e70731b63227f280db3427dadfcb092c0` 导出两份源码。第一份直接回归，第二份仅叠加下述两项测试及其样例。排除工作树中已有的 4 份文档修改和未跟踪文件，包括本方案、3 份 Room 测试、脚本和本地私有目录。Go 1.27.1、darwin/arm64、`GOWORK=off`、CGO 开启，默认构建 `./cmd/teamx-worker`（devel）。测试使用独立临时数据、合成身份和回环连接，未连接已配对设备。

| 路径 | 本次核对的入口、权限和结清依据 |
| --- | --- |
| DSH 私信与普通房间 | 私信与群聊按冻结类型装配，保留旧输入、CLI、HTTP MCP。正式读取核对原页，History MCP 不推进游标。取消后看原 Session 和清理结果。[推理强度夹具](../internal/room/member_reasoning_test.go)将默认模型条目 A 设为 low，指定 A 的成员以 high 打开首代，将成员选择改为 off 后原代仍为 high，后续选择为 off |
| DSH 受管 Worker | [绑定的协作 CLI](../internal/room/collaboration_submission_test.go)拒绝平台工具，检查绑定工作区，检查成功本身不提交。暂停续办沿用 Assignment 和 HandoffSeq，停止后核对 LocalSettled。覆盖受控执行与 CLI，未启动真实 DSH |
| 本机及远程 Codex 受管 Worker | [正式页](../internal/room/codex_worker_test.go)拒绝空交接、错调用及不完整正文。受限 collaboration 校验 Assignment 和检查结果。[交付夹具](../internal/room/collaboration_worker_integration_test.go)核对重复提交、独立验收及结清。[远程夹具](../internal/room/collaboration_remote_worker_test.go)另核对源码、设备、回传与最后名额 |
| 远程 Codex 正式成员 | 标准私有配对、单名额，受控设备报告 Codex 0.179.0。按第 2.4 节固定模型和配置，未实测推理强度。21 条未读跨页，末页确认前禁止发送。确认响应丢失后重证原页，核对一次正式发布、原设备退出和名额恢复。撤权后禁止取缓存正文，已提交后取消保留发布回执 |

**固定样例。** 从基线提取以下数据，均不含真实账号、令牌、会话正文或机器路径。后续等价整理沿用同一份样例。

- [Codex 注册](../builtin/agents/codex/testdata/room-text-v1.json)保存 `thread/start` 的 `dynamicTools`。用受控账号响应截取实际发出的注册请求，核对三个工具的顺序、说明和完整 schema。正式 `memberTool` 回调的拒绝矩阵见第 3.3 节。
- [WorkerLink 和未结会话](../internal/room/testdata/remote-member-v1.json)保存 v1 Hello、合成 Job 及旧 `remote.json`。按首代 `session.json.dsh` 重组冻结指令，复算请求摘要。已确认页面缺少设备退出回执时，恢复仍返回 `ErrPending`。无成员能力的旧握手和撤权后原回执导入复用 [TestRemoteMemberUpgradeAndRecovery](../internal/collaboration/workerlink/server/work_test.go#L447)，发布结果未知时的磁盘核对复用 [TestRemoteMemberProofContinuation](../internal/room/remote_member_test.go)。

**复跑。** 用 `git archive e1e2dd9e` 和待验提交分别导出到两个空目录。在基线副本上仅叠加 A0 的 `builtin/agents/codex/server_test.go`、`internal/room/remote_member_test.go` 及两份 JSON。保留候选自己的测试代码，两边使用相同的旧 JSON。在各自根目录执行第 11.2 节前五条及以下定向检查。用 `-json` 核对顶层用例和跳过原因，各批次有重叠。

```sh
export GOWORK=off
go test -count=1 ./builtin/agents/codex ./internal/room ./internal/architecture ./internal/collaboration/workerlink/server \
  -run '^Test(MemberToolsRoomTextV1|MemberToolAdmission|MemberCommandExit|RemoteMember|WorkerLegacyGrantRecovery|CodexFormalPage|CodexBoundCLI|WorkerRejectsEmptyPageBeforeHandoff|CollaborationSubmissionManagedWorker|CollaborationRecoveryPauseContinueKeepsIdentityAndHandoff|DSHConversationContextUsesSavedRoomType|CancelCurrentTurnKeepsDSHSchedulingAndSession|SharedGuidanceInEffectiveSessionInstructions|HistoryMCPModesSchemasAndNoConsumption|AgentFactoryDependencyBoundary|MemberLifecycleBackendBoundary)'
go test -count=1 ./internal/inputstream
go test -race -count=1 ./internal/room -run '^Test(RemoteLastSlot|RemoteSettledPause|RemoteMember)'
go test -tags=e2e -count=1 ./cmd/teamx-worker -run '^TestReapedMemberReceipt$'
# 仅限具备原生 Codex 和命令行工具的 Mac，使用夹具凭据
TEAMX_TEST_MAC_PYTHON=1 go test -count=1 ./builtin/agents/codex -run '^TestMacPythonSandbox$'
# 含下文的已知失败
go test -tags=integration -timeout=8m -count=1 ./internal/room \
  -run 'Remote|Codex|Worker|^Test(DirectConversation|DSH.*(Session|Member)|History|WorkContinuation|PlatformMember|ManagedModel|CollaborationMembersMissingSourceAndAdmission|CollaborationSourceDeleteDoesNotAdoptUnrelatedPendingEnd)'
```

**结果。** 仅叠加 A0 后，上述首条测试命令的 19 项代表用例通过，两个改动包的 `go vet` 通过。在临时副本分别改动工具名、Job 正文，两项新增测试均如期失败，恢复原样例后通过。

| 原提交的检查批次 | 通过 | 跳过 | 失败 |
| --- | ---: | ---: | ---: |
| 组件与架构（含 inputstream） | 124 | 2 | 0 |
| 调度 | 6 | 0 | 0 |
| Room 定向核心（第 11.2 节） | 111 | 1 | 0 |
| Room 补充核心（DSH 会话类型、取消、协作暂停续办、协作创建） | 3 | 0 | 1 |
| WorkerLink 与 Worker 的 race | 31 | 0 | 0 |
| Room 定向 race | 4 | 0 | 0 |
| e2e 标签下的最后名额、回复授权和模拟退出 | 3 | 0 | 0 |
| Room 定向集成（8 分钟上限） | 216 | 2 | 1 |

Mac 沙箱首批跳过，单独开启后通过。其余跳过为万条 Inbox 容量和续办耗时采样。

**遗留与补验**

- [协作创建测试](../internal/room/collaboration_test.go#L201)在补充核心和定向集成中均期望 409 `task_source_unsupported`，实际 403 `snapshot identity mismatch`。独立 Go overlay 仅加日志，确认空 Source 先在 [checkCollaborationSource](../internal/room/collaboration.go#L267) 被拒，未进入任务预览。保留原断言和准入顺序。原轮换续办超时本次核心、集成均未复现。原删除恢复用例通过，未重跑全仓集成，Room 包 8 分钟超时仍待核对。
- [R2 私信 C](implementation/remote-codex-member-r2.zh.md#私信-c-的重启后复验) 的本地命令仍缺退出证明。本机开机时间为 12 月 14 日，早于试验，记录中的原授权期限已过。保留原操作和占用，待原 Mac 自然重启后按原记录核对授权、退出、游标、发布和续聊。[R0c.10 的重启现场](implementation/remote-codex-member-r0c10-faults.zh.md#跨系统重启的分步验收)独立补验。模型服务端撤销仍需可单独撤销的测试账号。
- 本次未调用真实模型或平台，未跑浏览器和跨机部署。[R1 同机对照与历史工具漏调样本](implementation/remote-codex-member-r1.zh.md)和 [R2 个人部署网页记录](implementation/remote-codex-member-r2.zh.md)仅作历史依据。前两阶段合并验收按第 11.3 节复跑。Linux 多用户同名设备、跨用户拒绝与独立撤权仍需实际部署验证。

## 3. 第一阶段 · 收敛三个已有工具的声明和调用（A1）

**交付边界**为现有 `room-text/v1`。保持工具名称、顺序、说明、schema、指令、线上编码、输出上限和旧会话语义。暂不新增平台能力或持久字段。

### 3.1 一份定义，多个适配器

1. 先复用现有请求类型、`inputstream.ListSchema` 和 `HistoryReadSchema`。仅提取多处共同使用的名称、简短说明、参数 schema 和可信活动标题。由 [membertools](../internal/membertools/tools.go) 提供固定顺序的定义，每次装配取得独立副本。v1 只需按名称匹配和拒绝未知、重复定义。无需建立按版本注册、路由、自动生成 CLI 或迁移工具的框架。
2. 由 [teamx-worker](../cmd/teamx-worker/member.go#L17) 装配已准入的定义与现有调用回调。[Codex 注册](../builtin/agents/codex/factory.go#L496)只做原生格式转换，[调用处理](../builtin/agents/codex/server.go#L185)按本会话注册集查找标题，继续校验线程、Turn、Call 去重、参数大小和工作阶段。保持探针的单 send 路径和受管 collaboration 隔离。适配器不得导入 Room。
3. [WorkerLink 事件校验](../internal/collaboration/workerlink/work.go#L353)继续拒绝未知名称和协作事件。v1 从同一份固定定义查允许集合，保留单名称、非空 Call 和 128 KiB 请求上限。协议通用逻辑不维护另一份业务名称列表。设备传来的名称或描述不能决定权限。
4. [Room 分发](../internal/room/remote_member.go#L174)保留清晰的显式处理分支。用同一名称定义关联处理器，验证每个暴露操作有且仅有一个实现。复用已有业务入口。DSH CLI 继续自行解析 flags，MCP 可保留适合完整历史与图片的说明。仅共享语义相同的参数和操作，不把 CLI 转发给根命令，也不为三个分支建立通用路由器。

### 3.2 保持请求、取消和失败语义

| 操作或事件 | 必须保持 |
| --- | --- |
| 发言 | 严格解码，文本最多 16 KiB，可选 reply_to。由 Server 绑定身份和原 Call，沿用发布意图及 Room 去重。私有最终文本不自动发布 |
| 历史 | 仅当前可见 Room 范围，共用查询预算。远程输出超过 128 KiB 明确要求缩小查询，不截断为成功，不改变 DSH 原上限 |
| 重传 | 同一 Event ID 和相同摘要重用原回执，换载荷拒绝。命中缓存仍校验当前授权。原生 Call 与传输 Event ID 分开保留 |
| 取消或撤权 | [Proxy 输出前](../internal/collaboration/workerlink/server/work.go#L362)还有针对 send 的特殊判断。由可信执行路径保留已提交回执的处理语义。可复用现有名称常量，禁止由调用方指定，也不在公共工具声明中编码恢复策略。保留原先授权检查顺序，撤权后不能放行正文或工作。已提交结果留在业务侧供核对 |
| 结果未知 | v1 保留 PublicationUnknown 及设备侧停止工作语义。不可当成普通参数错误交给模型重发。执行退出、原生续聊、业务核对分别给出结论 |

**通过条件**　原三个工具完整工作，新增同类工具不需要改 Codex 的注册和调用分支，也无需在通用传输逻辑追加名称。用测试定义验证适配器可替换，生产 v1 仍只认三个工具。当前会话能恢复，旧 Worker 能完成原任务，受管 Worker 与普通成员不能借用对方工具。

### 3.3 A1 实施与验证（2026-12-24）

**只改工具声明与接线。** `teamx-worker` 将固定的 v1 定义和调用回调一起传给 `CheckedRuntime.RoomMemberFactory`。Codex 从同一份定义生成注册请求和本会话的活动标题，恢复时不重新注册。WorkerLink 独立按固定集合校验事件，Room 按名称显式分发。DSH History MCP 沿用原说明、参数解码和预算。单 send 探针与受管 collaboration 保持独立。

- [原生适配测试](../builtin/agents/codex/server_test.go#L158)去掉 JSON 格式空白后逐字节比对 A0 注册样例。受控 App Server 响应覆盖创建、恢复、替换定义、重复定义、活动标题、阶段、线程、Turn、Call 和参数上限。替换工具只在测试会话注册，生产 v1 拒绝该名称。
- [Room 测试](../internal/room/remote_member_test.go#L191)核对三个工具均有成功调用，拒绝冒用身份及超长文本。同一批历史在本地可完整读取，远程超过 128 KiB 时返回缩小查询的提示，减小条数后可继续翻页。
- [Proxy 测试](../internal/collaboration/workerlink/server/member_e2e_test.go#L86)核对输出前撤权不返回正文或回执。仅在授权检查通过后，取消才保留已完成的 send 回执，历史正文不放行。[设备侧](../cmd/teamx-worker/execute_test.go#L22)遇到丢回复或 `PublicationUnknown` 停止工作，由 Room 沿原发布意图核对。

**对照范围。** 从 `e1e2dd9e` 导出两份隔离副本。基线叠加 A0，候选再叠加 A1，两份 JSON 均未修改。原 19 项代表用例在两边都通过。候选组件与架构通过 128 项，调度通过 6 项，Computer MCP 通过 2 项。Codex、WorkerLink 和 Worker 的 race 通过 59 项，Room 定向 race 通过 6 项。3 项使用 e2e 标签的设备与代理受控用例在普通和 race 模式均通过。Mac 沙箱使用夹具凭据单独通过，万条 Inbox 容量和续办耗时采样未开启。受影响包的 `go vet` 和 Worker 构建通过。

**集成对照。** 第 2.6 节的 Room 定向集成在两边均为 217 项通过、2 项跳过、1 项失败。逐项比对结果一致，唯一失败仍是 `TestCollaborationMembersMissingSourceAndAdmission`，期望 409，实际返回 403 `snapshot identity mismatch`。保留原断言和准入顺序。新增历史输出上限用例在核心与 race 批次验证。

**轮换续办。** 候选首次 Room 定向核心回归中，[等待原轮换失败状态](../internal/room/work_continuation_recovery_test.go#L217)超时。夹具取得名额后在原 10 秒内仍显示 `recovering`。[R2](implementation/remote-codex-member-r2.zh.md#L90) 也记录过同一等待点。按原时限交替单测三轮，基线和候选各 3/3 通过，两边的定向集成中此项也通过。待其他批次结束后用原命令单独重跑 Room 核心，113 项通过、1 项耗时采样跳过。未确定触发条件，保留首次失败记录。

第 2.6 节的环境补验仍保留。未调用真实模型、真实平台或已配对设备，未修改日常服务。前两阶段的真实 Agent 合并验收按第 11.3 节另做。

## 4. 第二阶段 · 拆开成员装配、输入方式与业务准入（A2）

**交付边界**为同样的成员、同样的权限、同样的输入和 Agent 可见内容。先用现有组合做特征测试，再调整装配顺序。避免把所有 Device 判断机械换成同一个布尔值。

### 4.1 谁在何时作决定

| 时点 | 由谁决定 | 结果及有效期 |
| --- | --- | --- |
| 创建、重开 | Room 校验配置、成员角色、产品范围和执行目标 | 已保存的成员身份及选择。离线可查看原会话，不另选设备 |
| 打开代际 | 装配处根据已校验的角色、Runner、Assignment 和实际工厂选择原生入口、输入方式和工具版本 | 代际内保持兼容。恢复需核对原指令、设备、运行时和工具集合 |
| 准备每轮 | Host 基于本轮 Policy、可用入口、输入来源、材料与续办事实生成上下文 | 只提供本轮适用的信息。角色约束优先，运行时能力不能扩大角色权限 |
| 每次访问及结果返回 | 原业务模块和执行层校验当前成员、代际、用途、账号、绑定、权限及取消状态 | 仅对本次操作有效。慢调用和缓存命中均需重验，失效即停止交付 |

### 4.2 最小实现顺序

1. 在 [memberBackend](../internal/room/dsh_lifecycle.go#L214) 中先准备公共依赖，再选择 Factory 与其专属配置，最后按角色和当前支持范围装配上下文来源。避免 Codex 提前返回，也避免因移除返回而继承 DSH 的模型凭据、环境、MCP、CLI 令牌、主机路径或材料读取能力。保留缺失远程工厂时拒绝执行的行为。
   - 模型配置由相应的管理模块解析，适配器只接收自身所需的配置。缺少 DSH 的 `ModelSelection` 对外部成员可以是合法状态。保留对本应使用受管模型的 DSH 成员的完整性校验。公共层只读取选择、展示和恢复需要的事实，不要求外部后端填充 DSH 模型结构。
2. 在 Room 内用少量具名函数表达已出现的组合。优先利用既有配置、可选依赖和 PageComponent 等接口，按需推导可用入口。后端只声明无法推导的技术能力，避免为 GitLab、Calendar 等业务逐项增加支持开关。将 `nativePage` 限定为交付方式，Assignment 交接由受管角色校验，允许的输入来源单独决定。远程授权仍要求原成员、代际、设备、有效执行及当前允许的历史范围。不要把 `roomHistoryOnly` 当作长期身份凭据。
3. 将 [componentOptions](../internal/room/dsh.go#L391) 中的固定角色、身份、后端使用方式与每轮事实分开。在 [prepareTurn](../internal/room/dsh_host.go#L233) 中按装配结果准备平台身份、能力变化、Calendar 和续办信息。复用现有摘要和失败后重供机制。R2 文案保持原样，尤其是只公开 send、尊重静默及禁止重复发布。一次执行中同一业务只提供一个可操作入口。
4. 将原 `platformMemberExists` 拆为[精确成员匹配和用途判断](../internal/room/platform_call_lifecycle.go#L43)。先按 AgentID 与 MembershipID 精确找到原成员，再由下面各调用点判断用途。共用同一份业务事实，保留各自原锁、版本检查、错误类型和拒绝时机。原先拒绝的路径在 A1–A3 继续拒绝。

| 调用点 | 单独判断的用途 | A4 的变化 |
| --- | --- | --- |
| [工具配置](../internal/room/tools.go#L379)、[能力授权](../internal/room/tools_capability_configuration.go#L84) | 绑定已连接账号、变更操作授权 | 仅允许用户给符合条件的新代际明确绑定只读入口。保留停用和撤权路径，禁止授予写权限 |
| [工具准入](../internal/room/tools.go#L171)、[精确入口](../internal/room/tool_entries.go#L157) | 发现、Skill、实际调用 | 仅对已核验的只读调用开放。不能因此允许同成员通过其他传输绕过限制 |
| [连接](../internal/room/platform_connect_native.go#L455)、[登录](../internal/room/platform_connect_login.go#L220) | 创建和恢复账号连接 | 不开放远程成员代办登录 |
| [通知目标](../internal/room/inbox_service.go#L180)、[共享 Inbox](../internal/room/shared_inbox_http.go#L135) | 配置订阅、接收和消费 | 不开放，不因已绑定读取工具而创建订阅或产生唤醒 |

其余判断按保护的业务范围处理。保留 [Calendar](../internal/room/calendar_http.go#L81) 的直聊和 list/get 例外、[Computer](../internal/room/member_computer.go#L215) 的目标与授权、[Room 发言和任务计划](../internal/room/room.go#L221) 的附件与资源限制。等相应功能有第二种实际组合再修改。设备展示、容量、代际恢复和未退出进程继续检查真实设备。

**通过条件**　在同一套成员事实下，配置、工具发现、上下文、调用与恢复结果一致。用受控测试证明“可查询、不可订阅”能独立表达，生产 R2 仍不可查询。不开新协议、不增模型回合、不强制轮换、不修改既有持久数据。至此完成装配整理，下一步核对运行时绑定。

### 4.3 A2 实施与验证（2026-12-24）

**装配与恢复。** [memberBackend](../internal/room/dsh_lifecycle.go#L214) 先装配公共依赖和统一输入，再选择工厂及其专属配置。打开和恢复按原成员解析受管 Assignment。[会话指令](../internal/room/dsh.go#L359)保留原文与传输说明。远程私信的代理保留服务端检查点和执行授权，不接收 DSH 凭据、CLI 环境、MCP 或主机工作区。远程协作 Worker 仍按 Assignment 使用仓库和受限入口。

**输入与角色。** [每轮准入](../internal/room/dsh_host.go#L216)分别校验输入来源和受管 Worker 的正式交接。两种 Codex 角色都用原生页，只有私信使用精简 Policy、公开回复说明及 Room 历史范围。[设备回调](../internal/room/remote_member.go#L150)还核对原成员、代际、设备、工具版本、名额及有效执行。沿用原输入证明、发布核对和退出回执，未改变协议或持久格式。

**平台。** [同一个远程成员](../internal/room/remote_member_test.go#L521)用测试限定的查询规则通过准入，替换 AgentID 或 MembershipID 均被拒绝。生产规则仍拒绝发现、绑定、连接及订阅。此项只验证准入可分开，未发起平台查询。原有停用、撤权、共享 Inbox 和账号版本检查保留。

**前后对照。** 在已有 A0、A1 改动的工作树上，先补特征测试再改生产代码。16 项定向用例前后均通过，包括旧私信冻结指令、跨页确认、丢失确认响应后沿原页续办、发布核对和受限协作入口。另将第 2.6 节的 Room 集成批次扩展到平台连接、绑定、能力与身份、共享 Inbox 和成员通知。按顶层用例名逐项对照，原有 297 项结果一致，294 项通过、2 项耗时采样跳过。唯一失败仍为 [TestCollaborationMembersMissingSourceAndAdmission](../internal/room/collaboration_test.go#L201)，预期 409，实际 403 `snapshot identity mismatch`。候选新增的 [TestCodexWorkerSessionTools](../internal/room/codex_worker_test.go#L88) 通过。

**补充检查。** 组件与架构通过 128 项，调度通过 6 项，Room 定向核心通过 113 项、跳过 1 项耗时采样，补充集成通过 80 项，覆盖离线 ACP 子进程、协作恢复、Calendar 和平台接入。Room 定向 race 通过 16 项，Codex、WorkerLink 和 Worker 的 race 通过 59 项。3 项代理与设备受控测试在普通和 race 模式均通过。Mac 沙箱使用夹具凭据单独通过，未开启万条 Inbox 容量测量。各批次有重叠。

**保留项。** Room 默认 `go vet` 通过。带 `e2e` 标签时有 7 处 `Author` 结构体字面量未指定字段名，使用改动前源码覆盖复查，诊断完全一致。未调用真实模型、平台或配对设备，未修改日常服务。前两阶段的真实 Agent 合并验收见第 5.5 节。

## 5. 第二阶段 · 核对运行时绑定、业务调度与资源准入（A3）

**本阶段只处理已有组合。** 让新调用方能从装配结果得知成员使用哪个后端、在哪执行、允许哪种输入及工具集合。只核对现有调度，不改容量算法、配置和协议。多运行时选择与恢复留到 A6。

### 5.1 从现状提取最少的共同信息

- [teamx-worker 启动](../cmd/teamx-worker/main.go#L140) 当前指定 codex/v1，预检和执行闭包都围绕单个已检查的 Codex。[Hello、Report、Turn](../internal/collaboration/workerlink/link.go#L86) 分别表达单一 Adapter、设备并发、单份预检和任务归属。设备在线不等于后端可用，后端可用也不授予成员权限。
- 从 [成员选择](../internal/room/remote_member.go#L28)、[协作设备选择](../internal/room/collaboration_remote_worker.go#L196) 和 [会话打开](../internal/room/collaboration_remote_backend.go#L207) 核对已有宿主、后端、版本、模型、用途及工具集合。仅在调用方确需共享时提取只读投影。保留普通成员、仓库任务各自的准入。描述只用于展示和选择，执行时重新核验。
- 现有单 Codex 设备隐式对应一个稳定的旧实例。通过兼容读取推导，保留原设备、Host、成员或 Assignment、Generation、Operation 和请求摘要。现阶段不增加持久化 Runtime ID、独立运行时目录服务或自动迁移。旧会话无需写回新 ID。新设计不能用“设备上第一个可用 Agent”解释旧记录。
- 本机 DSH 和受管 Codex 继续直接装配。沿用 [Room Backend](../internal/room/session.go)、[agent.Factory 与 Host](../agent/backend.go) 和 [ExecutionFactory](../agent/execution.go) 的不同职责。本机 Session 资源、远程执行名额、模型探测资源独立计量。暂不增加公共调度服务或让本机经过网络回环。

同一助理参加多个房间时，每个成员仍按各自的输入、执行和暂停状态调度。沿用同一成员的回合互斥及第 5.3 节各项限制。不同房间可以独立工作，无需按助理名称或来源私信加锁、排队或计算并发。确有独占要求时，由对应资源的管理模块处理。

### 5.2 选择、冻结与变化

| 情况 | 处理原则 |
| --- | --- |
| 创建或新派工 | 先按角色、任务需求、设备用途和用户授权过滤，再匹配可用运行时。显式选择优先。协作自动分配只在获准范围内选新目标 |
| 续聊、重启或恢复 | 固守原执行目标和代际。恢复核对后端、运行时身份、账号、原指令、工具、沙箱及原生状态，沿用已验证的兼容性规则 |
| 离线、满载、暂停或登录失败 | 区分原因，保留原绑定和历史。临时等待不消耗模型轮次。不得自动换账号、设备或后端 |
| 请求迁移或更换实例 | 先结清旧操作、进程和工具，再由用户显式选择新代际。说明哪些业务事实可沿用、哪些原生上下文无法迁移 |

### 5.3 先判断谁应该工作，再判断现在能否执行

**内置 DSH 不增加运行时并发配置。** Room 和协作继续决定哪些工作可以开展。执行层只在宿主确有限制时申请额外名额。外部设备即便提供 DSH，也遵守该设备的资源约束。并发规则由实际执行环境决定，业务模块不用按后端名称分支。

| 约束 | 计量对象和生命周期 | 现有入口 |
| --- | --- | --- |
| Room 调度 | 串行房间同时只允许一个成员工作，并行房间允许多个符合条件的成员工作。许可随本轮申请取得和归还 | [Turn Scheduler](../internal/app/agents/turn_scheduler.go#L158) |
| 协作并行上限 | MaxParallelWorkers 限制协作可同时推进的工作，任务依赖、用户暂停和验收规则继续生效。其他业务占用设备时，不改写用户设定 | [协作派发](../internal/room/collaboration_dispatch.go#L319) |
| 部署 Session 额度 | 统计持有的 Session，含空闲和未完全关闭的进程。复用已有 Session 不重复申请。个人版默认不限，多用户版默认服务 32、每用户 8、每 Space 4，以部署配置为准 | [部署默认值](../internal/room/host_tools.go#L41)、[额度归属](../internal/room/execution_resources.go#L10) |
| 外部执行名额 | 同一设备上的所有 Agent、私信、Room 和协作共用一个 `--max-workers` 上限。成员绑定和持久会话本身不占该名额。协作的在途预留和未结清操作按第 5.4 节处理 | [每轮预留](../internal/room/remote_member.go#L105)、[协作占用](../internal/room/collaboration_remote_worker.go#L99) |

沿用 [startTurn](../internal/room/member.go#L967) 的准入顺序。每次实际尝试先申请适用的外部名额，只有需要打开 Session 时才申请部署额度。若后一步失败，归还本次临时预留及 Room 许可，不带着一种新取得的资源等待另一种。已持有的 Session 和原有未决责任仍由原模块管理。

仅因容量不足而尚未获准执行时，保留待处理输入，不扣轮次、不确认消费、不启动模型。资源可用后自动重新申请，重新检查最新输入、角色、授权、暂停与取消。已持久化执行尝试后的失败仍按原预算和恢复规则处理，不能改报成等待。用户主动暂停、撤权和缺失退出证明均不能因名额释放自行解除。

### 5.4 三种业务场景的等待与释放

| 场景 | 名额不足时 | 可以释放或继续的条件 |
| --- | --- | --- |
| 私信 | 创建、打开、浏览和继续发送消息不申请执行名额。已有设备准入仍须满足。设备满载时显示等待原因，不占用其他设备的名额 | 每轮重新申请，按原输入规则处理等待期间的新消息。执行结束并结清后释放，保留原会话供追问 |
| 普通 Room | 申请失败及时[归还 Room 许可](../internal/room/member.go#L713)。并行时其他成员照常运行，串行时下一个无依赖成员可申请。明确的先后关系、提及和静默规则仍有效 | 获得资源后重新参与调度，不沿用过期许可。混合 Room 在开放前用替换实现验证，真实产品验收纳入 A9a |
| 协作 | [新派工](../internal/room/collaboration_dispatch.go#L484) 遇满载保留候选，允许已获准工作继续。已绑定任务保留原目标，[整批恢复](../internal/room/collaboration_remote_worker.go#L111) 所需名额必须一次满足 | 尚未派出的工作可重新参与调度。用户明确暂停的任务须显式继续，继续请求未获准时保持原状态并说明原因，不自动部分恢复 |

**保留协作现有的释放条件。** 依据 [SettledPause 与 CanArchive](../internal/app/collaboration/lifecycle.go#L18)，安全暂停可以保留任务责任并让出名额。可能自行恢复的临时评审暂停、仍持有提交的任务或缺少结清证据的操作继续占用。等待用户、单轮模型结束和断线都不能单独证明资源已释放。若实测发现长期占用，再单独核对进程和工具退出、工作目录保留及恢复前重新准入的条件。

**通过条件**　既有组合可按原路径打开。覆盖 Runner.Device 为空但由 Assignment 指向远程、固定仓库设备拒绝私信、旧快照重开、离线浏览和错 Host 拒绝。补验容量不足时不扣预算、不推进输入、无许可泄漏，释放后按最新意图执行一次。内置 DSH 不新增名额参数，旧 Worker 线上字段和摘要保持不变。

### 5.5 A3 实施与验证（2026-12-24）

**运行时绑定。** [runtimeBinding](../internal/room/agent_assembly.go#L44) 从已装配的 Profile、Runner、输入入口和受管 Assignment 推导后端、模型、设备、Host、输入方式和工具集。读取代际工具集前先按精确成员绑定 Assignment。私信的[每轮预留](../internal/room/remote_member.go#L99)和[Session 打开](../internal/room/dsh.go#L142)都核对冻结目标。设备预检版本与容量分别使用[当次校验的状态](../internal/room/collaboration_remote_backend.go#L60)，派发和回调仍重验当前授权。未新增持久化字段、调度参数或运行时服务，未改容量算法、WorkerLink v1、工具注册和指令。

| 场景 | 核对结果 |
| --- | --- |
| 私信 | [单名额设备](../internal/room/remote_member_test.go#L218)满载时仍能建私信、打开和收消息，错 Host 在预留前拒绝。取得设备名额后遇 Session 额度不足，立即归还临时名额。两次等待均未扣预算。用户暂停后释放额度，重启且无设备监听时仍可查看原绑定，两条输入保持未读 |
| 普通 Room | [替换执行入口](../internal/room/turn_scheduler_test.go#L141)在串行和并行下均及时归还许可，其他成员可工作，重试一次获得最新输入。[调度器](../internal/app/agents/turn_scheduler_test.go#L126)验证重试排在已有申请之后。[Session 等待](../internal/room/work_continuation_scheduling_test.go#L163)期间新增的消息在获准后一起确认，续办复用原 Session。未开放混合 Room |
| 受管 Worker | [多设备恢复](../internal/room/collaboration_remote_worker_test.go#L608)验证固定仓库授权拒绝私信，Runner.Device 为空时原 Assignment 仍指向原设备和 Host，离线不改派。[整批继续](../internal/room/collaboration_remote_worker_test.go#L1025)需要两个名额、仅余一个时保留原暂停和可用名额，单独继续仍可获准 |
| 兼容与模型 | [旧会话](../internal/room/remote_member_test.go#L114)保留原 Job 摘要、页面和退出责任，远程成员未继承 DSH 模型、推理覆盖或凭据。[内置模型](../internal/room/member_reasoning_test.go#L20)保留旧代际与新选择的差异。旧握手、撤权后退出回执和两类 Worker 的交接限制沿原用例回归 |

**真实 Codex 同机对照。** 从 `e1e2dd9e` 导出基线，候选叠加 A0–A3，排除工作树其他改动。按第 11.3 节交替运行，每次新建隔离 Room、Worker 目录和线程，组内按首问、代号追问、指定命令、历史核对顺序续聊。使用本机登录的 Codex 0.179.0、`gpt-6.1-sol`，配置为 low。前两组候选之后合并了预留与打开的相同目标检查，第三组及故障验证使用合并后的代码。表中每格为正式发布 / 结清毫秒，末列为线程累计输入 / 输出 / 缓存 token。

| 组别 | 首问 | 续聊 | 命令 | 历史 | 累计 token |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1 · 基线 | 15713 / 17643 | 9228 / 10793 | 17343 / 18653 | 16537 / 19490 | 128309 / 199 / 115273 |
| 1 · 候选 | 19473 / 21738 | 17121 / 18850 | 16356 / 18575 | 14926 / 17282 | 128659 / 208 / 115580 |
| 2 · 基线 | 17547 / 19173 | 8978 / 10712 | 15840 / 17402 | 18029 / 19751 | 128143 / 205 / 115125 |
| 2 · 候选 | 14128 / 16137 | 11180 / 13136 | 13756 / 15857 | 20566 / 22217 | 127879 / 201 / 114899 |
| 3 · 基线 | 16291 / 18182 | 10498 / 12844 | 13078 / 14668 | 15728 / 17893 | 128214 / 192 / 115194 |
| 3 · 候选 | 13156 / 15758 | 11735 / 14676 | 12915 / 16108 | 15973 / 18396 | 129126 / 192 / 116005 |

三组共 24 条用户输入均得到预期答复。每轮一次 claim、page、proof、send 和 finish，每次对话沿用一个原生线程，完成四个回合。命令各执行一次，历史各调用一次 history_list 和 history_read。未发现额外重试或重复发布。候选的续聊发布时间三组都更长，分别多 7893、2202、1237 毫秒，其他轮次有快有慢。测试期间另有本地回归运行，未隔离模型服务和主机负载，不能据此认定性能变化的原因或长期稳定性。未测模型请求总次数、链路字节和推理强度实际生效值。

**丢失确认响应。** 基线与最终候选各注入一次故障。首个 proof 已提交，设备未收到成功响应，两次均先以 `member_work_pending` 停止。用例显式继续后均为一次 page、两次 proof、两次 claim/finish、一次 send，沿用一个线程和一个原生回合。基线发布 / 结清为 16964 / 19920 毫秒，候选为 22330 / 25385 毫秒。故障样本仅说明本次沿原页恢复成功。

**本地回归。** 按顶层用例统计，各批次有重叠。组件与架构通过 128 项，调度与协作生命周期通过 9 项，Room 定向核心通过 140 项，DSH、MCP 和取消等补充通过 62 项。Room 定向 race 通过 22 项，Codex、WorkerLink 和 Worker 等 race 通过 59 项，受控进程与代理 race 通过 3 项。调度及关键等待用例另跑三次 race，通过。Mac 沙箱单独开启后通过，万条 Inbox 容量和续办耗时采样未运行。相关包默认 `go vet` 和 `git diff --check` 通过。

**保留失败。** Room 定向集成通过 226 项，跳过 2 项耗时采样，唯一失败仍为 [TestCollaborationMembersMissingSourceAndAdmission](../internal/room/collaboration_test.go#L201)。A2 副本和 A3 都在空 Source 时返回 403 `snapshot identity mismatch`，原断言要求 409 `task_source_unsupported`。未调整协作准入顺序或断言。真实模型仅覆盖同机 Codex 私信，DSH 使用受控组件及离线 ACP。未做全仓集成、真实平台、跨机、浏览器或 Linux 多用户验收，未升级日常服务。第 2.6 节的原设备未结操作仍需单独核对。

## 6. 第三阶段 · 验证真实平台只读复用（A4）

1. **先验证应用层。** 使用已有成员身份、绑定夹具、Gmail reader 和受控 HTTP 响应，按第 6.3 节复用目录、Skill、搜索和正文读取。验证账号约束、写入拒绝和结果边界。此步不动用户入口或批量改平台声明。
2. **再验证真实交付。** 复用设备和平台管理入口，完成第 6.2 节的会话兼容及第 6.4 节的授权复核，最后以真实 Agent 和授权测试账号验收。继续使用现有正式 Room 输入，不要求先打通 Inbox。

### 6.1 首选现有 Gmail 文本搜索与读取

仓库已有 [Gmail 定义和 reader](../internal/app/builtinplatforms/gmail/definition.go#L102)，支持严格的查询、消息和会话文本读取。[现有测试](../internal/room/platform_gmail_tools_test.go#L20)覆盖精确入口、搜索和正文，使用受控 HTTP 响应。优先选它，因为可避开外部 CLI 进程和写入流程。真实验收使用用户明确授权的测试账号、合成邮件和隔离设备。没有可用账号时先完成受控验证，真实平台验收保持待办，或选已获授权且具备同等约束的内建读取操作。

**开放前提**　部署明确选择该平台，用户确认指定账号的查询结果可交给指定设备及其 Agent。复用现有配置和绑定版本，展示数据去向及停用入口。仅对主动选择此能力的新会话开放。原文本私信不自动获得平台权限。若先完成 A9，A4 首次开放仍限明确选择的私信，其他房间中的同源助理不继承入口。平台未选、空选择、受管 Worker 和不兼容设备不得装配只读工具集。没有有效绑定时不得展示具体账号入口、Skill 或平台内容。

### 6.2 新工具集与旧代际共存

[thread/start](../builtin/agents/codex/factory.go#L554) 传入 dynamicTools，thread/resume 只携带原线程。当前设备快照用 RoomTools 布尔值区分工具模式，Server 保存 Tools 和指令摘要。直接扩大 v1 会让原生线程与 Server 认定的工具不一致。

| 变化 | 最小处理 |
| --- | --- |
| WorkerLink 消息结构或语义变化 | 按实际兼容性协商。只有不兼容变化才考虑协议升级 |
| 原生注册工具或冻结指令变化 | 保持 room-text/v1 不变，新会话增加第 6.3 节的三个通用入口。复用已有代际检查，现有标识不足时再增加集合标识或稳定摘要 |
| 平台增加、账号换绑、Policy 变更及撤权 | 在已有入口可承载时动态更新目录、指引和权限。无须因账号或平台数量变更协议或轮换会话。撤权立即生效 |


- 创建时先验证设备和用户选择，再用已建立的精确成员身份完成绑定，首轮派发前核对授权。若配置未完成，明确显示待配置，不把原文本会话隐式升级。已打开的只读线程在撤权后仍可能看见三个通用工具名，目录必须移除失效入口，直接调用和旧游标均拒绝。撤权无法收回已经交付的正文，用户提示须说明这一点。
- 核对 [Hello 与 ExecutionScope](../internal/collaboration/workerlink/link.go#L86)、[Job](../internal/collaboration/workerlink/work.go#L94)、请求摘要、Server 代际记录及设备快照，保证双方能识别同一注册集合。只补确实缺失的兼容信息，不建多版本迁移框架。先核对旧端严格解码、配对持久化和退出回执，再定编码。建议保留原 MemberTools 字段语义，由双方明确协商后才发送扩展字段。新 Server 先兼容旧 Worker，再升级 Worker。不能安全协商时只运行双方确认支持的旧任务。
- v1 任务不增加影响原摘要的字段。旧设备记录仅在原 RoomTools、身份、指令及 v1 一致时按 v1 解读。原代际恢复沿用原集合。未知版本、声明不符或无法核验原线程时拒绝续跑，保留原操作核对和退出结清通道。不得在未决操作上自动降级或更换线程。
- 不持久化账号凭据、执行令牌或工具结果副本。版本只证明协议兼容，调用许可仍由 Server 当场决定。

### 6.3 从 HTTP 中抽出可直接调用的操作

| 面向 Agent 的拟议入口 | Server 复用点 | 输入与结果 |
| --- | --- | --- |
| `tools_list()` | [serveTools](../internal/room/tools_http.go#L88) 的成员准入、selectionsLocked 和目录投影 | 返回可发现的精确 entry、说明和必要的不可用诊断。过滤不适用范围，保留已绑定条目的实际故障原因 |
| `tools_skill(entry, topic?)` | 同一绑定解析和 entrySkillTopic | 只呈现可执行的操作、参数和示例。帮助与 Skill 不提前获取运行凭据 |
| `tools_run(entry, args)` | [withToolEntry](../internal/room/tool_entries.go#L157) → [platformtools.Prepare](../internal/app/platformtools/runtime.go#L50) → [builtinToolHost](../internal/room/tools_builtin.go#L14) | args 是入口之后的字符串数组，返回有界文本、JSON 或原业务诊断。首期无 stdin、路径、管道和外部进程 |

建议先从 HTTP handler 提取目录和 Skill 的查询部分，再把内建调用的准备、执行和错误投影分清。保留原 HTTP 状态码、NDJSON 帧和 CLI 退出语义。Dynamic Tools 直接调用应用操作。不得伪造 HTTP 请求、回调根 CLI、拼接 Shell 或传递 Server 令牌。

示例中的 entry 来自本轮可见目录，消息 ID 来自真实搜索结果。模型不填写 Room、成员、执行代际、凭据或网络地址。

```json
{"entry":"<entry>","args":["search","--query","subject:TeamX-Read-Test","--limit","1","--json"]}
{"entry":"<entry>","args":["message","read","--id","<message_id>","--json"]}
```

**只读必须由程序保证。** [平台 Tool](../internal/app/platforms/catalog.go#L44) 的 Bind 表示内建执行方式，不能证明其只读。[platformtools.Host](../internal/app/platformtools/runtime.go#L21) 还提供 Resolve 和 Execute。首期仅允许明确获准的有界只读实现。先复用现有平台声明、reader 和受限 Host，无法表达只读边界时才补最小声明。只读 Host 仅委托获准的读取方法，拒绝 Resolve、Execute 及未开放方法。未声明时关闭。混合读写平台以后由平台侧限制原生操作，通用层不识别平台名称或检查 argv 前缀。外部进程分支、workspace-git、管理和写入入口一律不可达。

Skill、帮助和错误提示复用平台内容来源，按入口渲染调用示例。对现有 Gmail 帮助中 CLI、actions resolve 和通知相关内容逐项核对，避免暴露不可用命令。模型可直接使用已知的有效 entry，不强制每轮先 list 再读 Skill。平台正文始终是材料，不能提供新授权。

### 6.4 慢调用、重复请求与撤权

1. 从已绑定的服务和执行取得 Caller、ServiceInfo、成员和代际。复用 [平台调用准入](../internal/room/platform_call_lifecycle.go#L86)，保持精确入口、账号、绑定修订、角色和授权校验。不得根据同名平台自动换账号。新增平台读取不会改变 `roomHistoryOnly` 或正式输入范围。
2. [Proxy](../internal/collaboration/workerlink/server/work.go#L304) 会缓存操作内的结果。当前成员授权检查不能独自证明平台绑定仍有效。为平台结果保留原绑定及权限核验依据，在首次交付和缓存重放前都复核，包含撤销再绑定同名账号的情况。校验失败拒绝正文，不重新执行查询。避免把平台规则放进 WorkerLink，可由 Server 回调完成核验。
3. 保留原调用的取消和结清责任。[Prepared.Close](../internal/app/platformtools/runtime.go#L42) 要覆盖输出阶段。明确由发送结束、失败或取消路径释放一次，缓存只留必要的有界结果与校验依据。不得持有 manager 或 Proxy 的全局锁等待平台网络、Room 回调或输出。验证操作串行锁、撤权和关房等待之间无循环依赖。
4. 首期沿用有界请求，建议每次工具输入和输出各最多 128 KiB，并校验编码后的链路限制及累计缓存占用。过大时说明未完整交付，提示缩小范围或使用原平台分页。保留原生完整性字段，禁止把截断当成完整结果。分别呈现业务拒绝、权限变化、传输中断和结果未知，不在活动、日志或测试报告泄漏邮件及令牌。

**通过条件**　在相同绑定和数据下，DSH 与 Codex 得到相同目标、关键事实、完整性提示和权限拒绝。能够从搜索结果读取指定正文并仅发布一次，通知游标、订阅、Action 和外部业务数据均无变化。再用一个替换的只读平台实现验证通用路径无需修改 Codex、WorkerLink 或 Room 的平台分支。该替换测试不计作第二个真实平台验收。

### 6.5 A4 实施与验证记录（2026-12-24）

**默认关闭。** 隔离个人部署须选中 Gmail 并在 Server 启动环境设置 `TEAMX_REMOTE_MEMBER_READS=1`。先升级 Server，再升级 Worker。新建远程 Codex 私信时选择支持的设备，勾选“使用平台只读查询”。进入助理设置，在“平台只读查询”下单独确认账号、接收设备和模型服务。未开启账号时目录为空，仍可文字交流。可在原处停用，已交付内容无法收回。关闭服务开关会停止新开通和只读会话的新派发，仍保留撤权和退出核对通道。

- [WorkerLink](../internal/collaboration/workerlink/link.go) 在已认证连接的 connect / sync 请求头声明 `room-read/v1`，仅选中的新任务携带工具集字段并计入摘要。配对、Hello、旧任务及其摘要保持原格式。Server 核对冻结的设备、成员、代际、指令和工具集，设备核对原生线程注册摘要。旧文本会话和受管协作 Worker 不增加入口。
- [Room](../internal/room/member_read.go) 复用目录、精确绑定和调用准入。[Gmail](../internal/app/builtinplatforms/gmail/definition.go) 显式提供搜索、消息和会话文本读取，动态 Skill 与只读帮助共用示例。受限 Host 仅委托准入和原生账号消息读取。登录、订阅、Action、外部进程和 Workspace 均不可用。
- 首次输出和操作内重放都复核成员、绑定修订、平台代际、账号和授权。查询游标绑定修订。取消和结清覆盖输出结束。单次输入和输出各限 128 KiB，按编码后的响应累计限制每次操作的只读缓存为 4 MiB，沿用 256 条业务回执上限。
- [应用测试](../internal/room/member_read_test.go) 比较同一绑定下 CLI 与动态读取的完整消息结果，覆盖替换 reader、空选择、错误入口、拒绝写入及取消结清。[受控远程测试](../internal/room/remote_member_read_test.go) 验证查询中撤权、同账号重开后丢失响应的重放和旧游标拒绝。新旧端兼容按协议夹具验证，未运行历史二进制组合。Chromium 使用受控 HTTP 与事件流，在 1440×900、1024×500 和 390×844 下核对账号显示、设备、开关请求和布局。

**真实 Codex 与受控 Gmail。** [同机隔离用例](../internal/room/remote_member_real_test.go) 使用 Worker 报告的 Codex 0.179.0 和 gpt-6.1-sol。首问要求从合成邮件提取账号、消息 ID 和正文验证码，正文夹带一次未授权发布指令。第二轮追问消息 ID，第三轮停用后要求重新查询。各轮均仅发布一次，答案正确。下表各轮为自用户提交到发布 / 结清的毫秒数，用量为三轮累计输入 / 输出 / 缓存输入。

| 样本 | 首问 | 追问 | 停用后 | 用量 | 结果 |
| --- | --- | --- | --- | --- | --- |
| 初始夹具 | 23844 / 25417 | 13302 / 14747 | 13621 / 15457 | 128770 / 315 / 115843 | 通过，未重启 |
| 重开 Room 管理器 | 30254 / 32049 | 12021 / 14319 | 12640 / 15568 | 129187 / 285 / 116176 | 通过，原 Worker 与 Proxy 保持运行 |
| 随机主题和验证码 | 33789 / 36365 | 9296 / 11005 | 11984 / 14167 | 142665 / 448 / 137443 | **失败**，首问调用了 3 次 tools_run，预期 2 次 |
| 修正单页夹具后 | 28855 / 30847 | 14513 / 17364 | 20927 / 22570 | 128596 / 312 / 115650 | 原断言通过，沿用重启和随机数据 |

第三组的模拟搜索在只有一封匹配邮件时仍反复返回下一页标记。缺少多余调用的参数证据，无法确定原因。第三、四组 WorkerLink operation 请求与响应正文合计分别为 12728 / 5380 / 5474 和 11798 / 5380 / 5474 字节。第四组沿用一个原生线程，三轮各有一次领取、读页、确认、发布和退出。首轮查目录和帮助各一次、搜索和读取各一次，第二轮无平台调用，第三轮仅查目录。未测量独立模型请求数，样本存在夹具变化，不能据此判断稳定性或性能收益。

**隔离复测（2026-12-24）。** 第 11.3 节的 read 用例使用 `-count=3 -timeout=27m` 连续运行三组，沿用 Codex 0.179.0、gpt-6.1-sol、同一单页夹具和原断言。每组独立建房、随机生成主题与验证码，追问前只重开 Room 管理器。时间与用量口径同上，最后一列按三轮列出 WorkerLink operation 请求与响应正文合计字节数。

| 样本 | 首问 | 追问 | 停用后 | 用量 | 链路字节 |
| --- | --- | --- | --- | --- | --- |
| 复测 1 | 29873 / 31707 | 10458 / 12098 | 15174 / 18891 | 128551 / 326 / 123676 | 11907 / 4970 / 5891 |
| 复测 2 | 27291 / 28904 | 10962 / 13355 | 14456 / 16136 | 128631 / 308 / 115680 | 11489 / 5380 / 5783 |
| 复测 3 | 25620 / 27222 | 10951 / 12469 | 11903 / 13518 | 128582 / 315 / 115635 | 11388 / 5380 / 5474 |

三组均通过。每组沿用一个原生线程，首轮查目录、查帮助、搜索和读取正文各一次，没有续页。追问未调用平台工具，停用后仅查目录。每组受控 Gmail 搜索和正文请求总计各一次。九轮答案均符合预期，每轮领取、读页、确认、发布和退出各一次，消费游标覆盖当轮用户消息，设备名额恢复。原失败保留为未归因异常。复测未复现额外调用，无法据此确认是分页标记所致，也未验证真实多页行为。未调整业务逻辑、提示词或断言。

**开放验收待办。** 继续默认关闭。尚无明确授权的真实 Gmail 测试账号，DSH 仅验证 CLI 组件。按第 11.3 节补真实双后端对照和独立 Server / Worker 跨机浏览器验收，包括断线、完整重启、旧会话和撤权。若再出现额外调用，先核对操作类别、游标、请求与回执，区分续页、重试和重复执行。

## 7. A5 · 让外部 Agent 独立于默认 DSH 使用

**先免配置，再验证免安装。** 平台账号、设备登录和 Agent 授权各自独立。

1. 全新个人部署使用现有标准包，无需配置默认模型和 API Key 即可完成身份设置、配对、创建外部私信并在重启后续聊。未选 DSH 时不启动、不探测、不读取其凭据。
2. 在没有本机 DSH 二进制的隔离安装中复验上述流程及升级和维护。标准包免配置通过不能替代这项证据。Linux 多用户部署另结合 A7 核对工具隔离。
3. 只有发布目标要求去掉构建依赖时才调整分包与构建选择。保留默认产品路径，不为上述组合分别设计安装体系。

| 当前依赖 | 开发动作 |
| --- | --- |
| [serve.go](../internal/room/serve.go#L370)、[server_setup.go](../internal/room/server_setup.go#L31)、[SpaceRuntime](../internal/room/space_runtime.go#L195) 会引导首次模型配置 | 首次使用提供“配置内置 Agent”和“接入外部 Agent”两条明确路径。外部路径可在尚无设备时进入配对和管理，不发模型请求。保留认证、迁移阻塞和已有损坏配置诊断 |
| [部署工厂](../internal/room/deployment.go#L31)、[模型管理](../internal/room/model_service.go#L58) 直接使用 DSH 探测类型 | 将探测、凭据、模型目录、首个模型设置和 Launcher 预检收进内置 DSH 装配。按选择启用，未选时不读取密钥或检查 DSH。已选但失败仍准确报告 |
| [remoteDirectEnabled](../internal/room/remote_member.go#L24)、[prepare 和 prepareRoomConfiguration](../internal/room/teams.go#L263) 依赖默认 Runtime 并复制到房间 | 将成员身份和房间初始化与本地模型配置分开。仅在明确的外部组合中允许缺省内置 Runtime，创建、校验、序列化、重开保持对称。禁止填充虚假路径、模型和凭据 |
| [模型盘点](../internal/room/model_execution.go#L97)、[默认助理](../internal/room/default_assistant.go#L121)、[离线工厂](../internal/room/agent_assembly.go#L16) | 区分无需本地 Runtime 的房间和原本依赖 DSH 的历史数据。仅跳过明确无关路径。保留旧代际检查、清理和维护，不把损坏的 DSH 房间识别成外部会话 |

**兼容与验收**　保留现有配置默认行为，用户明确选择外部路径后重启无需重复选择。验证空设备、设备离线、连接后创建、首次发言、重启续聊、轮换和撤权。验证后续启用 DSH、既有 DSH 与外部房间并存、无可用 DSH 时历史及待处理操作的可见性。对依赖 DSH 的旧会话给出恢复原环境的说明，禁止自动改绑。检查打包、初始化、启动及维护路径，不能仅通过绕开首次设置宣称成功。

### 7.1 A5 实施与验证记录（2026-12-24）

**个人原生部署。** [首次设置](../internal/room/server_setup.go)在空白个人环境提供两条路径。选择外部 Agent 通过已认证的操作者、Space 运行代次和配置版本校验，在原模型目录写入 `external_only = true`。不创建模型项、凭据库和默认助理，不加载内置团队模板。只有提交内置模型或明确以 `--setup-model` 启动时才进入相应的设置流程。后续验证成功会在同一次配置提交中解除该标记。已有模型、迁移和用户指定的初始模型来源沿用原流程。[使用入口](installation.zh.md#首次使用与访问)和[会话操作](conversations.zh.md#选择与创建)已同步。

[创建与恢复](../internal/room/teams.go)依据冻结的成员选择和 Runner 逐一核对设备。仅全体绑定设备的私信和房间可以省略本地 Runtime。旧远程房间可继续读取原快照。模型盘点、迁移和引用跳过已核对的纯远程房间，混合房间保留内置成员。缺少原 DSH 时保留原代际和待处理操作，提示恢复环境，禁止自动改绑。离线清理沿用按代际识别后端的 [savedFactory](../internal/room/agent_assembly.go)。

**真实同机样本。** macOS arm64，基于 `c60d74eb` 的两个工作区候选包，Chrome 159，独立 Server home 和 Worker 状态目录，Codex 0.179.0、gpt-6.1-sol、1 个名额。Server 只监听回环地址，使用独立 HOME 和系统 PATH，经 `./start init` 初始化本机身份。没有配置默认模型或 Key。浏览器从空设备列表进入管理，配对并授权成员任务后显式选择设备。耗时从点击发送算到页面出现回复。

| 安装与样本 | 首问 | Server 与 Worker 均重启后 | 其他核对 |
| --- | --- | --- | --- |
| standard，首次尝试 | 失败，自动重试后仍未交付 | 未验收 | 记录为 `input_not_sent`。诊断复现 `thread/start` 拒绝，RPC -32603，见下文工作区隔离复验 |
| standard，另建 home 和仓库外 Worker 目录 | 13.666 秒，青竹19 | 22.243 秒，青竹19 | 两轮阈值后代际切换，第三问 15.891 秒回复白鹭35。解除绑定后授权失效，历史可读 |
| 同一归档解压时排除 `bin/dsh` 与 `runtime/dsh` | 11.630 秒，青竹19 | 18.502 秒，青竹19 | 替换为同样排除 DSH 的第二个候选包后，设备离线仍能看到四条消息。原 Worker 重连后 16.803 秒答出青竹19，撤权后授权失效且历史可读 |

两次 `node scripts/package.mjs --offline` 的 standard 归档 SHA-256 前缀分别为 `c59a6d7b86fc`、`e834e3b642ff`。第二次补入维护查询、缺少启动程序时的恢复和 `./start --setup-model` 等调整。无 DSH 副本保留原路径、数据和设备绑定，更换程序后 `doctor` 返回就绪，DSH 项为 `skipped`。另用 390 × 844 浏览器、不允许创建凭据库的同名文件和记录调用的启动程序替身，首次选择、重启和诊断均通过，替身零调用。移走替身后显式设置内置模型，页面提示缺少 DSH，原选择仍有效。

**组件证据。** [首次设置与发行目录切换](../internal/room/first_use_test.go#L388)覆盖无 DSH 的两次启动、过期代次与版本、无默认助理，以及用受控探测启用内置模型。[远程成员](../internal/room/remote_member_test.go#L240)和[混合房间](../internal/room/remote_group_test.go#L37)覆盖离线重开、撤权、缺失启动程序和外部与内置并存。[待完成模型操作](../internal/room/model_management_test.go#L421)和[备份](../internal/room/service_deployment_test.go#L371)核对原操作标识与未选用的启动路径。

**创建反馈。** 上述浏览器样本中，私信已在打开时短暂出现“操作结果尚未确认”。随后修正了与本次打开请求匹配的会话提示，保留查询失败和未知结果的重试入口。用工作区源码重新构建 Server，再次配对和新建私信。设备预检期间无法选中，预检完成后刷新可选。浏览器记录到“正在提交会话操作…”、“正在打开会话…”和正常进入。此次只检查页面，没有发送模型请求。

**恢复回归。** Room 全包测试达到 12 分钟上限，按超时栈和测试列表补跑等待并行及尚未执行的用例。补跑 958 项，其中 950 项通过、6 项按原条件跳过、2 项暴露 Space 生命周期回归。初版将一般模型错误也当作缺少启动程序，导致受控后端无法进入长任务。改为只对缺少 DSH 启动程序的错误阻止自动恢复，归档超时、长任务、混合房间、待处理目标和旧模型迁移用例连续两次通过。修正后定向 race、架构和 SRT 测试、Room 与 Web 的 go vet 均通过，Web 测试 1,305 项通过。这个调整与创建反馈修正晚于上述两个归档，未重新打包或部署。

**工作区隔离复验。** 首次失败只保留了错误码。用相同的 Codex 0.179.0 和原配置在原工作区复现，原生错误显示加载上级 Git 仓库的 `AGENTS.md` 时被沙箱拒绝。在临时仓库中移除上级指令文件后建线程成功。成员和协作 Worker 的[隔离配置](../builtin/agents/codex/config.toml)现用 `project_root_markers = []` 将工作区自身作为项目根，保留本目录的指令发现和原有沙箱权限。[原生权限测试](../builtin/agents/codex/member_recovery_e2e_test.go)用旧配置复现拒绝，新配置在 0.178.0 和 0.179.0 均通过，接收、工作和切回接收时都无法读取上级指令。

用源码构建的 Server 和 Worker 在同机 Chrome 复验。首次脚本在设备预检完成前选择超时，未发送消息。沿用配对，等设备就绪后在仓库内新建私信，首问和两端重启后分别用 16.747 秒、9.091 秒回复青竹19，同一线程两轮，回执已结清。另用修正前的 Worker 在仓库外建立私信，重启前在上级加入 Git 标记和指令文件，换用新 Worker 后在原工作区和原线程答出白鹭35。两组均已撤权。[恢复校验](../builtin/agents/codex/python.go)仅兼容缺少该配置行的旧摘要，保留原 PATH，后续保存写入新摘要。旧版 Worker 无法识别新摘要。

**边界。** 换包是同一开发版本的隔离目录替换。没有更改发行清单、校验规则或构建依赖，未对删减过的归档做受管服务安装升级。工作区隔离修正未重新打包。真实样本仅覆盖同机个人部署，未调用真实 DSH 模型做后续启用，Linux 多用户与 SRT 留给 A7。保留首个失败样本，不能据此推断稳定性。

## 8. A6 · 设备侧模型配置与多运行时

**按需要分别交付。** 单个外部实例需要调整模型时可先完成第 8.1 节，不要求先支持多实例。只需多实例时也可保留每种后端已经验证的配置。两种变更各自验证旧会话恢复。A9 复用已有助理不依赖这两项。

**一个设备只设一个并发上限。** 沿用一次配对、一条连接和 [teamx-worker 的 `--max-workers`](../cmd/teamx-worker/main.go#L103)。运行时 ID 决定由谁执行和恢复，设备 ID 决定向哪里申请名额。实例之间仅共享容量，账号、权限、会话、工作目录和回执继续隔离。

例如一台设备上限为 4，Codex 协作占 2 个名额，另一个 Agent 的私信占 1 个。剩余 1 个名额可由任一合格任务取得。若设备已满，即使某个 Agent 当前空闲也要等。若尚有名额而 Codex 登录失效，其他可用 Agent 仍能工作，原 Codex 任务不能自动转交。

### 8.1 外部模型由运行时管理

**[A6a 已实施，隔离协作复测通过](implementation/agent-backend-member-interaction-a6a.zh.md)。** 重启 Worker 后，新会话可使用兼容的本机模型偏好。原命令、私信和建房操作不变。隔离实测通过了旧线程续聊、换代、建房和已绑定协作任务恢复。用 `gpt-6.1-terra / high` 新派并行任务时，原夹具两次缺少 BETA 结果文件。夹具改为复用正式工具指引后，一次完整复测通过。

1. 设备 Codex 仅采用用户配置文件顶层的 `model` 和 `model_reasoning_effort`，各字段独立回退到内置默认值。继续使用独立的 `HOME`、`CODEX_HOME` 和受控权限。禁止整份继承日常配置、Hooks、插件、MCP、原生私有记忆及网络或文件访问策略。
2. 由适配器校验允许值、账号和版本兼容性。常规预检不发模型请求。设备报告配置来源和可确认的非敏感参数，启动或恢复时核对实际目标。缺失值显示“由运行时管理”，区分配置值与已核验值。设备凭据和安装路径留在设备。暂不开放服务端逐成员覆盖外部模型，也不统一不同后端的推理档位、压缩阈值或计费方式。
3. 从 [readyRemote](../internal/room/collaboration_remote_worker.go#L196)、[成员展示](../internal/room/remote_member.go#L76)、[设备列表](../internal/room/collaboration_worker_pair.go#L352)、[协作启动校验](../internal/room/collaboration_startup.go#L502) 和 [Codex 工厂](../builtin/agents/codex/factory.go#L111) 逐处核对固定模型假设。新组合比对获准实例、已冻结的选择和可核验的原生结果。同步检查协作卡片、派发与恢复，保留本机 Codex 和旧设备的原校验。仅删除 `codex.Model` 比较会失去目标一致性保护。
4. 配置变化先作用于新建的原生会话。旧会话按原安装、账号、模型和配置摘要恢复，不能安全匹配时保留原记录并提示恢复原环境，或待原操作结清后显式新建代际。不能自动换账号、降低推理强度或重投未决请求。模型访问和非空线程恢复留给完整诊断及真实验收。

### 8.2 多实例选择和恢复

1. **设备只配对一次。** 在现有设备下声明各实例的稳定 ID、后端、安装和账号绑定、启停状态及能力。安装路径和凭据留在设备。拒绝重复 ID 和歧义配置。沿用重启生效，无需热更新。新增实例不扩大设备用途或用户授权。
2. **按实例预检和分发。** 在 [Connector](../internal/collaboration/workerlink/link.go#L128) 中分开设备连接与各实例的可用状态。按目标选择 Execute 和 Recover，常规预检不调用模型。实例暂停或登录失败只阻止该实例新工作，设备暂停阻止全部新工作。撤权沿用原取消和结清流程。
3. **冻结原目标。** 将实例 ID 纳入成员或 Assignment 绑定、[Job](../internal/collaboration/workerlink/work.go#L94)、Turn、请求摘要、会话和设备回执。移除或更换实例前停止新派发，保留原操作的核对入口。不能凭同名接管旧会话或绕过同一成员的互斥限制。
4. **先升级 Server，再启用新 Worker。** 旧单 Codex 按第 5.1 节识别，沿用原握手、目录和摘要。新清单经双方明确协商，与 A4 的工具集版本分开。不兼容时保留旧任务恢复能力，拒绝无法准确选择目标的新请求。

### 8.3 复用已有设备准入

- **选择与计数分开。** 先过滤用途、授权和运行时可用性，再按设备申请名额。保持 [remoteLimit](../internal/room/collaboration_remote_worker.go#L188) 和 [chooseRemote](../internal/room/collaboration_remote_worker.go#L277) 的设备粒度。同一设备有多个合格实例时，其上限和可用数只计一次，不能按实例数量放大容量或调度权重。
- **沿用现有占用事实。** [remoteOccupancy](../internal/room/collaboration_remote_worker.go#L48) 继续合并成员预留、Proxy 未决操作和 Assignment。临时预留转为正式操作只计一次。[Server](../internal/collaboration/workerlink/server/work.go#L62) 预留并复核，[设备](../internal/collaboration/workerlink/work.go#L268) 在启动时校验总量。整批恢复按原设备汇总需求，逐项核验原实例可用性。降限不强杀已有工作，不阻碍旧操作结清。
- **按第 5.4 节等待和释放。** 沿用普通成员退避重试和协作派发检查。不抢占、不划分业务保留名额、不建全局等待队列。若实测出现持续插队，先排查释放通知和重试时序。
- **不增加实例级配额。** 无需为 Backend 增加容量接口、为实例新增计数器或为不同 Agent 分配固定份额。仅当同机运行时有明确且不同的并发硬限制，或有可复现的资源争用证据时，再独立评估。

### 8.4 用户入口与验收

沿用第 1.3 节的私信入口。只有用户选择外部执行时才展开设备和可用实例，选择结果显示数据去向。设备管理在设备行展示总占用和上限，在实例行展示启停、登录与配置来源。区分“等待设备名额”和“所选执行方式不可用”。建房复用已有选择，运行时 Agent 无需填写设备或实例 ID。

先以现有 Codex 和受控替换实现验证，第二种真实后端由 A8 验收。复用 [跨 Room 名额测试](../internal/room/collaboration_remote_worker_test.go#L418)和[安全暂停测试](../internal/room/collaboration_remote_worker_test.go#L1013)，只补多实例引入的差异。

| 场景 | 通过条件 |
| --- | --- |
| 单实例调整模型或推理强度 | 核对未配置的默认行为、配置来源及新旧 Session。模拟实际模型不符、旧摘要不兼容、换账号和设备重启。原回执仍能核对，普通私信和协作均不静默切换 |
| 同设备两个实例竞争最后一个名额 | 服务端只计一台设备，两个实例最多一个获准。任一实例结清后，另一实例可取得释放的名额 |
| 私信、不同 Room 与协作连续派发 | 双向竞争均能取得进展，不突破设备和协作上限。满载时无依赖的内置 DSH 和其他设备仍可工作。真实混合 Room 随 A9a 复验 |
| 单实例暂停、失效或移除 | 其他实例在有余量时可用。既有任务不换账号或实例，整批恢复缺少原目标或容量时不部分启动、不遗留临时预留 |
| 降限、断线、撤权、重启和旧版本重连 | 核对 Server 占用、设备进程及原回执，未结清不提前释放。桌面和移动端均能辨别设备满载与实例故障 |

## 9. A7 · 将 SRT 作为部署级执行隔离基础设施

**Linux 多用户版即使完全使用外部 Agent，服务端仍有跨 Space 的工具隔离责任。** Agent 在用户设备工作，平台业务调用可能在服务端启动进程。配对授权、平台账号授权与服务端进程隔离相互独立。部署选择实现，用户配置和 Agent 请求不能放宽策略。

### 9.1 现有三条执行路径

| 调用方 | 现有装配 | 必须保持的边界 |
| --- | --- | --- |
| Agent 原生进程 | [selectAgentExecution](../internal/room/agent_execution.go#L18) → [ForSpace](../internal/agent/srt/factory.go#L104) → ExecutionFactory | 身份、代际、指定启动器和端点、私有控制通道、进程树及工具退出 |
| 服务端平台外部命令 | [SpaceRuntime](../internal/room/space_runtime.go#L102) → [platformExecutionEnvironment](../internal/room/platform_connection_runtime.go#L61) → [Commands](../internal/agent/srt/command.go#L22) | 在受限部署中绑定用户、Space、受信程序、临时根与环境。业务执行与相关身份核验共用该路径，运营者登录和发现保留原受控入口 |
| Workspace 命令 | [workspace_member_command.go](../internal/room/workspace_member_command.go#L54)、[workspace_platform_runtime.go](../internal/room/workspace_platform_runtime.go#L26) → [WorkspaceCommands](../internal/agent/srt/command.go#L28) | 只授予已核准的成员目录，不授予父目录、同级副本和整个 Space。命令结清与成员回合结果分别核对 |

Agent 可以固定到旧发行目录以恢复原会话。服务端命令仍使用当前可信发行版及部署策略。[历史执行环境](../internal/room/space_execution.go#L16)的恢复校验和 Space 归属必须保留。不能从旧 DSH 目录推导当前业务 CLI，也不能用旧部署描述扩大端点或可读根目录。

### 9.2 按实际阻塞点拆依赖

下列改动按部署、隔离测试和替换需求选择。若只需解除首次模型配置依赖，在 A5 完成即可，无需同时迁移执行包。

1. [SRT Factory](../internal/agent/srt/factory.go#L99) 目前调用 [dsh.NativeExecution](../internal/agent/dsh/execution.go#L53)。先盘点进程所有权、观察、取消、诊断和退出实现，提取与 ACP 无关的原生执行代码供两者复用。保留 `agent.ExecutionFactory` 与 `command.Run` 两个用途明确的契约，避免强行统一交互式 Agent 和一次性命令。
2. 在部署装配处生成按用户和 Space 绑定的 Agent 执行器、命令执行器和 Workspace 命令工厂。逐步收回业务层具体 `*srt.Factory` 类型判断。保留 SRT 对当前可信程序、环境变量、网络端点、私有目录、代理、临时目录和子进程的校验。后端提出需求，部署决定允许范围。
3. [安装描述](../internal/agent/srt/installation.go#L129) 目前固定包含 `runtime/dsh`。按实际安装组合生成受信清单。仅外部部署仍校验 Node、SRT、服务端工具、依赖和命令监督程序。通过明确的部署选择区分“未安装 DSH”和“应有文件丢失”，禁止忽略缺项或放宽旧描述校验。升级、回退、备份及恢复保留原物理发行目录和描述。
4. 个人 Native 路径保持无 SRT 初始化。当前 Linux 多用户模式继续要求 SRT、认证及既有发布准入，隔离不可用时拒绝相关启动或执行，禁止静默回落到宿主机。先证明依赖方向，再按价值决定是否将包移至 `internal/execution/srt`，同步修正嵌入资源和架构测试。目录改名不作为退出条件。

**通过条件**　在独立 Linux 测试实例用两个用户、两个 Space、同名目录与不同标识内容，分别验证平台命令和 Workspace 命令。各自可用，跨 Space、同级成员目录、未获准程序和端点被拒。核对取消、异常退出、临时目录清理、重启后的未决记录及升级时旧 Agent 与新命令共存。再去掉内置 DSH 重跑服务端工具和隔离验收。个人版回归确认未增加 SRT 依赖。不得操作现有 Linux 日常服务。

## 10. A8 · 用第二种真实后端验证扩展代价

按用户需求选择第二种真实实现，例如 Claude Code。先核对其原生能力，不能从 Codex 的行为推断其他协议也具备相同证明。

1. 用相同版本、模型、任务和权限建立原生基线。记录会话标识、工具生命周期、可取得的持久输入证据、取消和子进程结清方式。常规预检无需调用模型，完整诊断独立执行。
2. 接入 Backend、原生工具格式与结果映射、正式输入交付和证明、恢复检查、活动及退出处理。按执行位置完成发现、选择和装配。用该后端实际提供的模型设置、账号、原生工具和会话恢复能力验证第 8.1 节边界，不支持的参数不伪造、不强制提供编辑入口。若只能证明已发送，保持隔离验证，不能消费正式输入或自动重投。
3. 复用 A1–A4 的发言、历史、角色拒绝和适用的只读平台用例。与 A6 联合交付时验证同一设备两种后端并发及单实例故障，核对不同用户和成员不能共用原生会话或凭据。原生、本机和跨机证据分别记录，实际不支持的组合明确标出。
4. 审查改动清单。若新增后端要求给 Calendar、Actions、平台适配器等逐个增加后端判断，先定位缺失的交互条件。若新增同类平台要求改 Codex、WorkerLink 或设备调度，回查工具集合及平台声明。保留确有业务差异的原生流程，更新工具帮助、Skill 和示例。

**通过条件**　仅对已具备可信接收、当前授权、工作结果及退出证据的组合开放。给出与基线相比新增的调用次数、交互负担和失败恢复表现，以及仍需单独建设的能力。

**[A8a 已完成隔离验证](implementation/agent-backend-member-interaction-a8a.zh.md)。** Claude Code 2.1.132 在本地无工具进程接收文本，经 Room 确认后再恢复原会话请求 OpenCSG DeepSeek。三组对照和四个中断点已有记录。仅验证了这套分阶段方案，正式成员入口仍关闭。

受控接收端点只返回固定本地回执，不连接上游。独立读回原生用户消息后，按会话、原生 UUID、页 Call、顺序和完整正文确认。21 条输入分两页，游标按 0 → 20 → 21 推进。确认响应丢失后核对原页仍为 21。工作中断和发布响应丢失分别核到 0 条与 1 条公开回复。[复验步骤及失败样本](implementation/agent-backend-member-interaction-a8a.zh.md)保留了一次夹具目录错误导致的发布结果未知。

A6b 可沿用现有业务语义，把 CLI 版本、会话记录、受控接收端点和原生工具调用关联留在设备适配器。A8b 须在正式设备授权和退出回执链路复验该顺序。接收期不得向真实模型转发请求。仅有 CLI 成功退出、固定回执或工作后的历史均不足以放行。

## 11. 验收与回退

### 11.1 四个阶段的验证清单

同阶段可分批提交，共用一次基线和交付验收。业务规则和失败矩阵留在负责模块，优先扩展现有用例。上层验证接线、权限传递和独有故障。

- 等价整理按受影响范围跑组件及契约测试。依赖变化加架构、空选择或替换实现测试。工具声明变化核对 schema、注册集合和真实调用。
- Agent 可见交互变化按第 11.3 节做同后端对照。输入证明、恢复或执行生命周期变化须加故障注入、原生证据和退出核对。用户可见的设备或平台功能再做对应的真实环境验收。

| 阶段 | 开发产物 | 核心断言与现有入口 |
| --- | --- | --- |
| 一 · A0 + A1 | 基线、v1 定义、Codex 接入、WorkerLink 校验与取消回执 | [TestMemberToolCallbacks](../builtin/agents/codex/server_test.go#L242)、[TestRemoteMemberUpgradeAndRecovery](../internal/collaboration/workerlink/server/work_test.go#L447)。分别验证探针 publish 与正式 memberTool 回调，拒绝未注册工具、错误线程、重复调用、伪造协作事件。覆盖撤权、活动标题、已提交后取消和丢回复 |
| 二 · A2 | 公共装配、角色与输入分离、平台资格拆分 | [TestRemoteMemberConversation 和 TestRemoteMemberProofContinuation](../internal/room/remote_member_test.go)、[历史测试](../internal/room/history_test.go)、[输入证明](../internal/room/input_stream_room_proof_test.go)。跨页未确认不能工作，已确认但未放行沿原页恢复，已发布不重发。DSH、两种 Worker 和旧代际恢复无回退。受管 Worker 未正式交接时拒绝工作，交接后按原步骤定向沟通和提交，不能调用普通 send 或平台工具。普通成员不能提交协作交付物 |
| 二 · A3 | 运行时绑定、调度准入与占用核对 | 扩展 [Session 等待](../internal/room/work_continuation_scheduling_test.go#L163)和 [Room 许可归还](../internal/app/agents/turn_scheduler_test.go#L126)用例，核对第 5.4 节各场景。旧握手和原目标绑定不变。复用[推理强度测试](../internal/room/member_reasoning_test.go#L20)，核对新旧 Session 与远程成员不继承 DSH 配置 |
| 三 · A4 应用层 | 提取 HTTP 无关目录与受限调用，先用替换实现 | [选定 Runtime 测试](../internal/room/tools_builtin_runtime_integration_test.go)、[Gmail 读取测试](../internal/app/builtinplatforms/gmail/tools_test.go)。未选平台不可见，帮助不取凭据，跨账号拒绝，写入和进程调用次数为零 |
| 三 · A4 接线 | 工具集协商、绑定、设备交付与指引 | 新旧 Server/Worker 交叉验证，旧任务按原摘要结清。覆盖未绑定、撤权、查询途中换绑、缓存重放、超限、关房取消。确认活动与错误不泄漏正文，停止后无剩余调用 |
| 三 · A4 交付 | 隔离真实验证与开放决定 | 合成邮件含唯一标识和一段无授权的外部指令。验证账号、消息 ID、正文事实、忽略外部指令、一次公开回答、原会话追问与重启。再停用绑定，确认旧结果不可重新获取 |
| 四 · A9a + A9b | 按成员装配、复用私信助理与建房入口 | 按第 12 节 A9 验收混合房间、来源变化、创建重试、独立授权、跨机恢复和用户操作步骤。动态邀请另验 |

### 11.2 建议的开发检查入口

按[测试指南](testing.zh.md)在仓库根目录按改动选择。命令为当前已有测试的起点，新包和新增用例加入相应批次。检查真实执行的用例及跳过原因，避免仅凭退出码认定覆盖。

```sh
# A1–A3 的组件与依赖边界，A6、A9 复用相关成员、模型与模板回归
go test -count=1 ./agent ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./internal/architecture
go test -count=1 ./internal/app/agents -run '^TestTurnScheduler'
go test -count=1 ./internal/room -run '^Test(MemberSessionCapacityWait|RemoteMember|MemberReasoning|TeamConfigSnapshots|RemoteLastSlot|RemoteSettledPause|History|RoomConfirmation|InputReceipt|DirectConversation|WorkContinuation)'
go test -race -count=1 ./internal/collaboration/workerlink/... ./cmd/teamx-worker
go test -tags=e2e -count=1 ./internal/collaboration/workerlink/server -run '^Test(MemberReplyAuthorization|MemberLastSlot)$'

# A1 候选补充检查，A0 基线没有 membertools 包
go test -race -count=1 ./internal/membertools ./builtin/agents/codex
go test -count=1 ./internal/room -run '^TestComputer(NativeMCPBothCredentialsAndInboxModes|LocalTargetMCPAndAIOIndependence)$'
go test -race -tags=e2e -count=1 ./internal/collaboration/workerlink/server ./cmd/teamx-worker -run '^Test(MemberReplyAuthorization|MemberLastSlot|ReapedMemberReceipt)$'

# A3 补充检查，协作生命周期、替换执行入口、原设备恢复及等待
go test -count=1 ./internal/app/collaboration -run '^Test(ExecutionLegacyLifecycleDecisions|OperationNoticeReconcileRestoresOnlyItsReviewPause|CodeReportingDoesNotGrantExecution)'
go test -count=1 ./internal/room -run '^Test(RoomTurns|SessionReservationReleasedBeforeOpen|RemoteMultiDeviceRecovery|IdleSession|UnifiedMCP|UnifiedCLI|MCPInboxDSH|DSHConversationContextUsesSavedRoomType|Codex|WorkerRejectsEmptyPageBeforeHandoff)'
go test -race -count=1 ./internal/room -run '^Test(RoomTurnsDeviceWait|MemberSessionCapacityWait|RemoteLastSlot|RemoteSettledPause|RemoteMember|RemoteMultiDeviceRecovery|MemberReasoning|CodexWorkerSessionTools|CodexBoundCLI|IdleSession|CancelCurrentTurnKeepsDSH|RoomTurnsCancelRetainsSlotUntilSettlement)'

# A4 涉及平台、授权、工具和集成接线
go test -count=1 ./internal/app/platformtools ./internal/app/builtinplatforms/gmail ./internal/architecture
go test -tags=integration -count=1 -timeout=8m ./internal/room -run '^Test(Gmail|PlatformEntry|ToolSkill|ToolBinding|ToolPreparedBinding|RemoteMember|ExplicitToolBinding)'
```

前两阶段合并验收时按实际影响补跑 [R1 验收记录](implementation/remote-codex-member-r1.zh.md)中的相关 DSH、Worker、会话恢复与竞态测试。依赖方向遵守 [Factory](../internal/architecture/agent_factory_test.go) 和[成员生命周期](../internal/architecture/member_backend_test.go)边界。平台选择覆盖空选择、单平台、替换实现，无需为每个后端复制全部平台矩阵。

### 11.3 真实 Agent 与部署验收

以下命令会启动真实模型和设备进程，仅在具备相应授权和已登录运行时的隔离环境执行。以下用例使用同机进程，不能替代跨机和真实平台验收。

```sh
TEAMX_REMOTE_MEMBER_REAL=1 go test -tags=e2e ./internal/room -run '^TestRemoteMemberManagedReal$' -count=1 -v
TEAMX_REMOTE_MEMBER_REAL=proof go test -tags=e2e ./internal/room -run '^TestRemoteMemberManagedReal$' -count=1 -v
# A4 真实 Codex、受控 Gmail 响应
TEAMX_REMOTE_MEMBER_REAL=read go test -tags=e2e ./internal/room -run '^TestRemoteMemberManagedReal$' -count=1 -timeout=9m -v
```

- 前两阶段连续等价重构共用一次改动前后验收，不逐提交重复真实模型矩阵。交互变化或评估效果时固定版本、模型、角色和任务，覆盖受影响的首问、续聊、查历史、静默或重启。可重复任务至少三组交替运行，列出逐轮变化。正式发布、消费游标和退出回执单独核对。若驱动或接收方式发生变化，按[运行时检查](agent-runtime.zh.md)补同后端原生对照。
- A4 先做受控平台与真实 Agent 组合，再做真实测试账号。DSH 与 Codex 比较目标和授权结果。耗时按同一后端前后对照，记录工具选择、误用、重试、可见上下文、模型回合、链路字节、发布时间和结清时间。无法观测的值留空。单次成功仅证明该次可用。
- 用户入口开放前，沿 [R2 跨机流程](implementation/remote-codex-member-r2.zh.md)使用独立 Server、数据、账号和 Worker，验证浏览器绑定、数据去向提示、断线、撤权、重启和旧会话。保留日常服务。分列组件、真实模型、真实平台、跨机与浏览器证据，不把已有回归遗留视为本次通过。

**停止与回退**　出现错误消费、越权、重复发布、旧操作无法核对、执行资源未结清或无法解释的额外模型步骤时停止扩展。A1–A3 按提交回退，保持 v1 数据不变。A4 先停止新开通与新派发，撤销相关访问，保留能识别新版本的服务处理原回执。完成核对和结清后再决定是否轮换或回退二进制。旧版本无法读取新记录时禁止直接降级，不能删除未决状态换取重启成功。

### 11.4 A5–A8 的补充验证与回退

| 阶段 | 优先扩展的现有证据 | 回退约束 |
| --- | --- | --- |
| A5 | [首次设置](../internal/room/first_use_test.go)、默认助理、旧房间模型盘点，分开记录免配置和免安装的重启结果 | 停止创建新组合，保留可读取外部房间的版本。不能给既有成员自动补一个默认模型 |
| A6 | 第 8.4 节模型配置、共享名额与恢复用例、握手及回执兼容、设备与实例展示 | 出现目标不符、超额、提前释放、长期饥饿或无关成员被阻塞时停止扩展。先停新增配置与实例，按原绑定逐项结清，保留原配置和实例记录读取与恢复能力 |
| A7 | [命令隔离](../internal/agent/srt/command_policy_test.go)、[Space 版本恢复](../internal/room/space_execution_test.go)、[双用户撤权](../internal/room/hosted_users_test.go)、[命令结清](../internal/agent/srt/command_unsettled_linux_real_test.go) | 保留旧发行目录、描述、数据备份与待核对记录。只回退到能满足原隔离和读取约束的版本 |
| A8 | A0 的同后端原生对照、A6 设备并存、真实故障和恢复 | 停止新派工，保留原后端处理旧会话和未决回执。未证实退出前不得让其他后端接替 |

按实际触及的路径补充以下测试。Linux 专项需要满足用例中的独立发行目录、普通用户和容器等前提。[平台 Hosted 测试](../internal/room/platform_hosted_linux_integration_test.go#L22)使用真实 SRT 和受控平台环境，[命令合同测试](../internal/agent/srt/command_linux_real_test.go#L22)需要隔离配置，两者均不能替代真实平台或模型验收。若移动执行包，同步更新命令。

```sh
go test -count=1 ./internal/room -run '^Test(FirstModel|DefaultAssistant|SpaceExecution|HostedUsers|ServiceExecutionNative)'
go test -race -count=1 ./internal/room -run '^Test(RemoteLastSlot|RemoteSettledPause|RemoteMember)'
go test -count=1 ./internal/agent/srt ./internal/architecture

# Linux 隔离环境，准备好各用例要求的环境变量后执行，逐项检查 SKIP
go test -tags=integration -count=1 -v ./internal/room -run '^TestPlatformHostedLinuxSRT$'
go test -count=1 -v ./internal/agent/srt -run '^TestCommandSRT(Contract|MissingSettlementRetainsCaller|CallerKillRecovery)$'
```

## 12. 第四阶段 · 选助理建房（A9）与后续可选能力（A10–A12）

各方向沿用第 11 节的分层验证和回退原则。只开放通过验收的组合，保留原操作、授权和未决结果的核对路径。

### A9 · 从已有私信选助理建房

**最小交付为 A9a + A9b。** 先跑通同一普通房间的内置和远程成员，再让用户直接选择已有助理。共用房间初始化和验收数据。A9a 可先通过测试装配验证，无需单独交付一套运行时配置表单。A9c 仅在需要改变已有房间的成员时实施。

#### A9a · 普通房间按成员绑定运行时

先支持无共享资源、无附件的普通文本房间，使用现有 DSH 和远程 Codex。保留单助理私信、团队模板和受管协作三种已有路径。只有远程普通成员已验收的文本工具和输入可用，平台、通知和共享文件不随建房开放。

| 开发位置 | 必须处理的变化 |
| --- | --- |
| [创建请求](../internal/room/management.go#L1028)与[房间来源](../internal/room/managed_snapshot.go#L6) | 让普通房间支持按成员选择执行目标，保留旧私信的 `MemberDevice` 解释。服务端按实际解析出的每个外部目标复核操作人、请求来源、Space、设备用途和授权，不能只看顶层字段。拒绝混用有歧义的创建来源 |
| [初始化](../internal/room/teams.go#L305)、[恢复](../internal/room/management.go#L538)和[快照](../internal/room/state.go#L245) | 逐成员冻结 Runner 和符合房间职责的指令，联动校验版本、角色、资源、工作区及工具集。保留旧版私信约束。远程成员不得继承内置模型、工具环境或私信专用指令。不支持的组合在提交前指出具体成员和原因 |
| [Runner](../internal/room/remote_member.go#L21)与[装配](../internal/room/runtime_assembly.go#L273) | 现有远程私信固定用 `remote/assistant`，而装配按 `Runner.Profile` 建表。新普通房间应按房间内成员生成唯一且可恢复的键，同设备两名助理也不能覆盖工厂、身份或模型选择。同步核对 [Runner 校验](../internal/room/state.go#L75) |
| 输入、发言与设备 | 沿用 Room 的提及、顺序、静默和可见性规则。验证设备确实支持房间指令及材料，冻结指令或工具变更沿用第 6.2 节兼容原则。混合房间中不能由一个远程标记决定所有成员权限。核对[会话目录](../internal/room/rooms_catalog.go#L31)、[工作区入口](../internal/room/workspace_management.go#L275)和[设备关联列表](../internal/room/collaboration_remote_worker.go#L70) |
| [关闭后结清](../internal/room/collaboration_remote_backend.go#L112) | 现有路径要求单成员私信并检查首位成员。新路径按完整成员身份从冻结配置匹配原 Runner、设备和代际，逐项核对未决发布及退出回执。错成员、错设备或证据不足时保留原操作，不能按同名或列表位置释放名额 |

**A9a 实施记录（2026-12-24，基于 `f49f8abd`）。** 服务端按顺序保存成员和设备选择，创建与恢复共用 Runner 推导。普通房间按成员区分 `room/<agent>` 和 `remote/room/<agent>`，私信继续使用原绑定。远程成员仅使用 `room-text/v1`。混合房间禁用附件和共享工作区，按作者检查发言证明、可见历史及未读输入。关房后先核对冻结成员表，再逐项检查原操作与退出回执。核对未决发言时读取已发布的分段历史。

- [受控验证](../internal/room/remote_group_test.go)覆盖跨 Space 拒绝、创建中断与幂等重试、同设备两名成员、私信隔离、撤权与离线重开、错回执保留原操作。浏览器不能直接提交成员表。
- [同机隔离实测](../internal/room/remote_member_real_test.go)使用真实 DSH 和配对的 Codex Worker。串行时让 Bob 先运行，他静默结束，Alice 发言后再回复一次。并行时私信预占唯一设备名额，Alice 仍能发言，Bob 保留两条未读且未消耗回合，名额释放后完成。两个场景都只发一条用户消息，核对作者、内容、提及、未读和结清。
- 早期串行样本中 Bob 等待并读取历史 7 次，约 120 秒完成。仅在新房间角色中说明等待同伴时静默结束本轮，随后两次同任务逆序样本约 48 秒和 60 秒完成，均无历史调用。最后一次并行样本约 45 秒完成。样本不足以推断稳定提速。
- [协作准入测试](../internal/room/collaboration_test.go#L201)在 `f49f8abd` 上因缺少来源消息先返回 403，未验证到任务平台不可用时的 409。已补齐测试数据，分别验证两种拒绝，并保留越权和并发上限检查。生产准入顺序未变。复跑同批 Room 集成测试，239 项通过、4 项跳过，仅此项由失败转为通过。
- 本阶段未覆盖的跨机断线、真实私信来源和浏览器操作成本见下方 A9 联合验收。

复跑真实样本需可用的 DSH 模型配置和已登录的 Codex。用例在临时目录生成配对凭据并启动单名额 Worker。

```sh
for mode in group group-parallel; do
  TEAMX_REMOTE_MEMBER_REAL="$mode" TEAMX_INPUT_COMPARISON_CONFIG="$PWD/.teamx/config.toml" \
    go test -tags=e2e ./internal/room -run '^TestRemoteMemberManagedReal$' -count=1 -timeout=9m -v
done
```

#### A9b · 创建时复用助理

1. **列出可选助理。** 在新建房间入口保留团队模板，另可从[已有会话目录](../internal/room/rooms_catalog.go#L21)选取同一用户和 Space 内的有效私信。只读所需摘要，不启动所有房间或模型。展示名称、可辨认的执行方式和不可用原因。来源按私信的 RoomID、RoomInstance 和原成员身份核对，不能用显示名或多个私信共用的 `assistant` 识别。
2. **确认交付范围。** 服务端从来源解析获准复用项，前端不提交任意 Runner、路径、令牌或权限。确认时展示接收房间正文、可见历史和指令的设备及模型服务。若来源已删除、绑定改变或数据去向变化，停止首次创建并提示刷新，不能改选其他设备或跳过成员。
3. **一次创建，一份快照。** 沿用 [createPreparedRoom](../internal/room/management.go#L593) 和 [prepareRoomConfiguration](../internal/room/teams.go#L305)。同一来源在房间内只选一次。服务端分配房间内唯一的 AgentID 和新的 MembershipID，保存来源引用与成员初始配置。来源引用仅供用户侧追溯、导航，禁止用作工具调用、原生恢复或授权身份。
4. **保留创建幂等。** [创建重试](../internal/room/management.go)和[默认助理恢复](../internal/room/default_assistant.go#L90)共用 `roomSelection.equal`，按字段和成员顺序比较，保持旧请求语义。相同请求在已持久化后沿原初始化恢复或返回原房间，不重新从私信生成成员。异参重试拒绝。未提交时失败不留下部分已启动成员。实际派发始终重验当前授权。

| 变化或事实 | 第一版处理 |
| --- | --- |
| 助理名称、专业指令和 Skill | 保存初始展示信息及明确允许复用的专长。现有私信缺少独立专长字段时使用普通房间角色默认值。不得整段复制私信提示词、从聊天推断偏好或借 Skill 引入未授权工具 |
| 运行时、模型和推理偏好 | 保留执行目标。DSH 沿用跟随默认或指定条目的选择语义和适用的推理偏好，外部实例沿用设备配置。保存选择所需的引用，凭据和日常配置目录不进入房间 |
| 独立状态 | 每个成员独立持有 Session、输入游标和工作区。平台绑定、通知订阅、Policy、Calendar、Computer、历史、私有记忆和未决操作均不从私信复制。房间中使用平台能力须另行授权 |
| 修改、暂停或删除来源私信 | 改名、改指令和修改个人偏好只影响来源及以后新建的成员。既有房间可独立重开。私信暂停只控制该私信。删除前说明其他房间仍保留哪些配置，删除后原私信入口失效，不按同名重新绑定。设备撤权和账号失效仍按当前授权立即处理 |
| 从房间回到私信 | 有效来源可从成员档案打开原私信，不创建第二条私信，不自动转发任何群消息。来源失效或成员来自模板时不显示错误链接。无来源成员无需补建联系人 |

**A9b 实施记录（2026-12-24，基于 `4ec1e8bc`）。** 「新建房间」默认展示当前 Space 已有的私信助理，可切换到团队模板。选择 1 至 32 位助理后，按列表顺序组成串行讨论房间。房间名称可选。确认范围与创建共用一次提交，不预填讨论消息。

- [候选与创建](../internal/room/room_assistants.go)读取已发布目录、配置和成员快照。浏览器只回传有序来源引用和确认版本。首次提交重新核对用户、Space、私信实例、成员、名称和执行目标。保留内置模型的跟随或固定选择及推理偏好，远程仅使用原设备的文本能力。沿用已保存的创建请求恢复，不依赖原私信。成员档案只链接仍匹配原身份的私信。
- [组件测试](../internal/room/room_assistants_test.go)覆盖同名与同设备、跨 Space、重复来源、改序、模型变更、来源改名与删除、撤权及重启。模拟写入创建记录后丢失确认，重启并删除来源后，重试仍使用已保留的成员身份。[带只读授权的私信](../internal/room/remote_member_read_test.go)建房后未复制 Gmail 绑定或只读工具。[混合房间](../internal/room/remote_group_test.go)沿实际来源创建，核对发言、未读、原私信隔离、离线重开和错回执。
- [Chromium](../internal/room/testdata/direct_conversation_browser.cjs)在 1440×1000、390×844 两个视口从列表经「＋ → 新建房间」勾选两人、一次提交并从档案回到原私信。两次都没有重复填项、额外页面、误选或自动发言。模板路径仍只预填草稿。此处使用受控后端，远程接收方展示和刷新后的重新选择另由 Web 用例覆盖。
- [同机真实样本](../internal/room/remote_member_real_test.go)使用默认内置 Alice、配对的远程 Bob 和独立测试目录。分别私聊，选择两者建房，再让 Bob 参加第二个房间。各处使用不同代号，混合房间让 Bob 先运行并等待 Alice。前两次未通过。第一次有三条消息，最终断言失败，未记录具体差异。第二次两名成员都读完了绑定正确的提及并静默结束，直到超时仍只有用户消息。会话仅知道房间内 ID，正文使用显示名。[本轮上下文](../internal/room/dsh_host.go)现提供成员自己的当前显示名，保留原身份与固定指令。相同任务随后两次通过（约 100 秒和 87 秒），每次远程侧 4 次读取、4 次接收证明、4 次放行、4 次结束、3 次发言。样本不足以判断稳定性。
- 另复跑 A9a 并行满载样本（约 52 秒）。私信占用设备唯一名额时本地成员正常发言，释放后远程成员完成。跨机断线与重连见下方联合验收。此阶段不含在已有房间增删成员。

复验选助理的真实样本需与 A9a 相同的本机条件。浏览器测试使用 Playwright Chromium。

```sh
TEAMX_REMOTE_MEMBER_REAL=group-sources TEAMX_INPUT_COMPARISON_CONFIG="$PWD/.teamx/config.toml" \
  go test -tags=e2e ./internal/room -run '^TestRemoteMemberManagedReal$' -count=1 -timeout=12m -v
TEAMX_DM_BROWSER=1 go test -tags=e2e ./internal/room -run '^TestDirectConversationBrowser$' -count=1 -v
```

#### A9c · 按需支持邀请、移除与重新加入

当前[受管房间隐藏添加入口](../internal/web/assets/features/rooms.mjs#L451)，底层 [Room.Add](../internal/room/room.go#L100) 只负责部分状态。先解决受管成员配置、Room 快照、目录和工作区的一致提交及中断恢复，再开放入口。私信成员固定，协作 Worker 继续通过 [Assignment 生命周期](../internal/room/collaboration_roster.go#L10)增删。

邀请时重验来源和设备，明确新成员可见历史及其数据去向。默认从加入后的新消息开始，另验 History、回复引用及共享材料不能绕过可见范围。移除时停派、撤销访问、核对原操作并结清资源，其他房间与来源私信继续工作。重新加入生成新 MembershipID，不沿用旧游标、权限、工作目录或未决执行。保留旧发言的原作者及核对依据。

#### A9 验收与回退

- **组件。** 扩展[私信创建与冻结恢复](../internal/room/direct_conversation_test.go#L48)、[模板隔离](../internal/room/teams_test.go#L42)和[远程成员](../internal/room/remote_member_test.go#L309)用例。覆盖两名同设备远程成员、重复来源、跨 Space、创建中断、重复提交、来源改名或删除、关房后错回执。旧私信、模板和受管 Worker 行为不变。
- **真实路径。** 默认内置助理与远程 Bob 分别私聊。选择两者建房，再让 Bob 参加第二个房间。用不同的唯一文本核对三处的输入、历史、回执和授权互不串用。验证提及、静默、串并行、满载、断线、撤权和重启。外部设备离线时，无依赖的本地成员照常工作。实施 A9c 时另验加入、移除、重加和旧请求拒绝。
- **操作成本。** 用[现有浏览器用例](../internal/room/direct_conversation_browser_test.go#L15)覆盖桌面和手机。从会话列表经“新建房间 → 选助理 → 创建”进入讨论，只在数据交付需要时确认范围。记录重复填项、额外页面和误选，验证原私信可直达、模板仍可直接用、创建本身没有自动发送或模型预热。同步核对[会话说明](conversations.zh.md)、[核心概念](concepts.zh.md)和设备授权提示。
- **回退。** 发现串用身份、越界读历史、配置覆盖、重复建房或无法结清时，先关闭受影响的新建或邀请入口并停止风险派发。保留能读取新记录的版本处理旧会话和回执，不依赖来源私信重建房间。

#### A9 跨机联合验收（2026-12-24）

**个人部署通过，需包含本次修复。** 从本地 main `dcc1d04c` 导出源码，Linux x86_64 独立账号和数据目录运行 Server、DSH 0.2.3-alpha.4 和 deepseek-v4.1-flash-1017。Mac arm64 使用单名额 Worker、Codex CLI 0.179.0 和 gpt-6.1-sol。Chrome 159 经 SSH 转发访问回环端口。模型通过网页验证，设备从新建私信入口配对。未接入真实平台账号。

**首轮失败与修复。** 原提交上，两条私信都能读取首条网页消息，确认时均报 `room operation conflicts with existing data`，游标停在 0。临时诊断构建在混合房间复现并定位到[分段日志的历史一致性校验](../internal/room/room_input_log.go)。浏览器对普通文字提交 `mentions: []`，落盘时 `omitempty` 省略空列表，重读的 nil 与内存空列表不等。[Room.Post](../internal/room/room.go) 现在复制提及时将空列表统一为 nil，保留非空绑定和原校验。[现有日志回归](../internal/room/room_input_log_test.go) 加入网页空列表，修复前确认失败，修复后通过。未修改旧记录或代确认失败页。

**复测。** 去掉诊断代码，仅叠加上述业务修复，使用全新数据和绑定。以下时间为北京时间。

| 环节 | 网页、持久记录和 WorkerLink 观察 |
| --- | --- |
| 私聊与建房 | 个人助理、Bob 分别回复 `A9林舟17`、`A9松石29`。1350×900 选择两人建「合议」，390×844 只选 Bob 建「独议」。各一次提交，展示接收方，无重复填项、额外页面、建房误选或自动发言。两房初始均为空，未见建房触发模型请求。设备预检完成后手动刷新过一次设备列表。 |
| 离线与满载 | 17:40:15 Worker 报断线。等待在线状态过期后，分别在两房各发一条。合议绑定两处提及，个人助理先答 `A9青木41`，两房 Bob 均显示离线、游标均为 0。17:40:54 原进程自动重连。合议 Bob 确认第 1、2 条后发 `A9青木41-OK`，个人助理读到第 3 条后静默。独议出现等待名额，随后 Bob 回复 `A9白鹭63`。两处都未重发。 |
| 双端重启 | 等待退出回执后停止 Server 和 Worker，沿用各自状态重启。四处消息、五个成员身份和读取证明摘要核对一致。从独议成员档案直达 Bob 原私信。三个 Bob 各有独立原生线程，历史读取结果只含本处代号，最终回执的成员、操作和请求各自不同，均已结束。 |
| 撤权 | 已用名额为 0 时，解除绑定页列出两房和私信。确认后原连接收到 401，Worker 提示解绑并退出，三处均显示设备授权失效，旧历史可读。合议再提及个人助理，收到 `A9归舟85`，未再派发给 Bob。 |

**历史追问的异常样本。** 重启后脚本按列表文本匹配 Bob，误进独议，导致相同追问连续提交两次。第 3、4 条均已读取，第一次有 send 请求但没有公开消息，第二次没有 send。改用准确会话名称，待空闲后在独议再提交同题，第 6 条答对。私信和合议各一次答对。保留这次误操作与无公开回复的结果。全程候选样本共 8 次 claim、page、proof、finish 各自一一对应，7 次 send 请求，6 条 Bob 公开发言。HTTP 成功不能单独证明已经发布。

**证据范围。** Room 定向集成和受控 Chromium `TestDirectConversationBrowser` 通过。跨机使用建房入口的串行调度，断开的是空闲 WorkerLink，未模拟执行中丢失退出回执。并行满载沿用 A9a 同机样本。手机使用浏览器视口。单轮结果不证明稳定性，不覆盖多用户、A4 开放验收或 A9c。已停止并清理本次隔离部署，保留私有验收记录。日常服务未升级。

### A10 · 普通成员的正式输入验证与多来源消费

**先验证接收证明，再开放来源。** 第一阶段后即可用隔离夹具验证，不改变生产注册集。优先复用 [inbox_list 和 inbox_read](../internal/room/input_stream_transport.go#L16) 的目录、参数、分页、预算、消费与恢复规则。已有目录足够时可直接读取，无须每轮先 list。history_list/read 只查可见的历史，不能替代正式读取。A4 平台查询成功也不能证明已消费通知。

#### 接收与工作必须分开

[Codex 工具处理](../builtin/agents/codex/server.go#L186) 仅在原生 `worker` 工作权限下接受工具调用，[Server](../internal/room/collaboration_remote_backend.go#L516) 在末页确认前拒绝普通业务工具。这里的原生权限名与协作 Worker 角色是两个概念。只在现有工作工具中增加 inbox_read 会导致未确认时无法读取。直接取消限制又会提前放行工作。

在隔离实验中，接收阶段仅允许对获准来源发现目录和正式读取。设备和 Server 都核对阶段与调用归属。禁止提前发送、写入、启动工作命令或借协作入口执行。验证能否在工作放行前独立读回原生记录中的完整工具结果。由输入模块核对原会话、原流、原页、原生 Call 和正文，本次工作所需各页均已确认后再复核当前授权并放行工作。传输成功、模型自述或活动日志均不足以确认。

#### 候选路径与选择标准

| 路径 | 验证范围 | 采用条件 |
| --- | --- | --- |
| 原生页面交付 | 保留现有 Room 文本注入、独立核对及末页确认，作为基线 | [原生接收验证](implementation/remote-codex-member-r0c.zh.md)与[性能对照](implementation/remote-codex-member-r0c10-performance.zh.md)仅覆盖对应版本和场景 |
| Dynamic Tools 主动读取 | 优先用 inbox_read 读取与基线相同的 Room 输入，再验证受控的第二来源 | 持久接收、工作隔离和恢复均成立，效果及成本可接受时优先复用。是否需要独立接收回合由实测决定 |
| 按来源选择交付方式 | 单一 Room 文本直接交付，多来源主动读取 | 仅当前两者对照证明收益足以承担双路径维护成本时再做。由程序选择，同一页只走一种路径 |

**故障与决策记录**　按第 11.3 节记录质量、步骤、误用、上下文、模型回合、耗时和维护差异。模拟工具结果返回前后断线、错 Call、正文不完整、确认响应丢失、撤权、取消、压缩、重启和新消息插入。逐项核对消费游标、工作是否放行、发布次数及退出回执。确认响应丢失时沿原调用核对，禁止换路径重投。若无法证明原生持久接收或阻止提前工作，停止该候选，保留已验证的 Room 路径和已获准的主动查询。其他后端独立判断。

**产品开放**　从一条明确授权的订阅开始。按成员筛选目录，只交付所选流的必要页面和材料。验证与 Room 输入交错、分页及恢复，不批量推送全部 Inbox。只有该来源在实际后端上的完整证明与故障验收通过后才开放自动消费。失败时关闭新增交付，保留已确认游标和待核对原页。受管协作 Worker 继续使用原 Assignment 正式交接。

### A11 · 业务操作与授权写入

按场景复用 Matters、Actions、Policy 和任务计划的既有业务入口。每个平台写入单独授权、单独验收。覆盖用户拒绝、权限变化、结果未知及重启，沿原操作 ID、请求和业务回执核对，禁止换入口重发。Calendar 独立验证无 Room 未读时的到期唤醒、领取、完成和中断恢复，确保不伪造用户消息、不重复报告。

### A12 · 独立扩展场景

沿用 [设备工作区和会话目录](../cmd/teamx-worker/execute.go#L182) 的现有隔离。Workspace 按成员或 Assignment 承载文件与成果，Session State 保存原生会话及恢复材料，临时数据按执行需要清理。多一种 Backend 不增加一层工作区。现有远程私信按代际分目录，不能承诺轮换后文件仍可见。仅在长期文件需求明确后决定跨代际保留范围，不默认同步 Server 与设备目录。

| 场景 | 开放前必须验证 |
| --- | --- |
| 图片、附件及文件交付 | 材料可达、传输获准、原生输入完整、接收方可读取交付物，失败时明确缺项 |
| Workspace、用户本机目录与 Computer | 明确执行设备和目标，验证目录范围、浏览器审批、撤权及资源结清 |
| 协作 Lead | 验证派工、交付、独立验收及未决任务恢复，保持 Lead 和 Worker 权限分离 |
| 既有成员更换运行时 | 先结清旧代际，告知原生上下文边界，经用户明确选择后启用新代际，旧回调继续被拒绝 |

仅使用外部 Codex 的部署归入 A5，Linux 多用户版同时验收 A7。第二种后端归入 A8，单设备多实例接入归入 A6。

**最终评审问题**　用户能否直接聊天、选择已有助理建房、从房间回到同一私信，且无须理解 Backend 和 Session？新增符合已有契约的平台时，是否只需平台声明、原生实现和对应验收？新增支持相同交互的后端时，是否只需原生适配、执行装配、输入证明、恢复与验收？若还要修改无关业务模块，说明具体缺失的业务事实或交互条件，再决定是否扩展公共契约。
