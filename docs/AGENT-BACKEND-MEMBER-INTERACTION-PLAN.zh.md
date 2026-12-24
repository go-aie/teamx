# TeamX Agent 架构解耦与多运行时接入方案

2026-12-24 · 按 `3c84fed7` 和 A8b 工作区候选核对。本文是 A 系列的开发与验收主线。[实施档案](implementation/agent-backend-member-interaction-history.zh.md)保存 A0–A5、A9a 和 A9b 的原始设计、命令、逐轮结果及失败样本。[原远程 Codex 方案](REMOTE-CODEX-MEMBER-PLAN.zh.md)仅用于追溯 R0–R2。

## 1. 下一步与已交付范围

**[A6a 已实施，隔离协作复测通过](implementation/agent-backend-member-interaction-a6a.zh.md)。** 重启 Worker 后，新会话可使用兼容的本机模型偏好。原命令、私信和建房操作不变。隔离实测通过了旧线程续聊、换代、建房和已绑定协作任务恢复。用 `gpt-6.1-terra / high` 新派并行任务时，原夹具两次缺少 BETA 结果文件。夹具改为复用正式工具指引后，一次完整复测通过。

**[A8a 已完成隔离验证](implementation/agent-backend-member-interaction-a8a.zh.md)。** Claude Code 2.1.132 在本地无工具进程接收文本，经 Room 确认后再恢复原会话请求 OpenCSG DeepSeek。三组对照和四个中断点已有记录。该阶段仅验证分阶段方案，正式入口由 A8b 接入。

**[A6b 已实施，同机双 Codex 隔离验证通过](implementation/agent-backend-member-interaction-a6b.zh.md)。** 一次配对可选择多个命名实例，共用设备名额。用同一登录和两套配置验证了私信重启续聊、并行协作和名额复用。第二种真实后端见 A8b。不同 Codex 账号与跨机多实例仍需分别验证。

**[A8b 已实施，同机隔离验收通过](implementation/agent-backend-member-interaction-a8b.zh.md)。** Claude Code 文本成员可新建私信，与同设备 Codex 和内置 DSH 组成房间。已验证三组原生对照、确认及退出回执丢失后的恢复、共享名额和受控只读调用。三后端房间前两次失败，恢复 DSH 显示名传递后连续两次通过。跨机、安装升级与真实平台仍待独立验收。

**后续推荐顺序为 A10b → A11。** A10a 是独立实验，最迟在开放 A10b 的对应来源前完成。下表区分推荐顺序和技术依赖。

| 工作 | 最小交付 | 依赖与停止条件 |
| --- | --- | --- |
| A6a · 单实例模型偏好 | 现有设备 Codex 选择性读取两个字段，验证普通成员和协作 Worker | 复用现有单实例，不等 A6b 或 Claude Code |
| A8a · Claude Code 原生验证 | 用 OpenCSG DeepSeek 和合成输入，验证工作放行前的接收证明、恢复及取消 | 受控两进程路径通过。版本、网关或接收方式变化时重新验证 |
| A6b · 同设备多实例 | 同一配对下可靠选择和恢复实例，共享设备名额 | 用 A8a 发现的真实差异确定最小协议。只有一个实例时可跳过。无需等 Claude Code 全部能力通过才验证两套 Codex |
| A8b · 接入正式成员 | 先新建文本私信，再用已有助理建 DSH、Codex、Claude Code 混合房间 | 需要 A8a 通过。同设备并存才依赖 A6b。首版不开放 Claude Code 协作 Worker、平台写入或自动通知 |
| A10a · 正式读取实验 | 在同一后端比较现有文本交付和 `inbox_read` 的证明、步骤与成本 | 隔离进行，不阻塞模型选择、文本私信或混合房间。每种后端独立判定 |
| A10b · 首条订阅 | 一个已授权来源从通知到确认、工作与回执的完整链路 | 仅开放已证明可靠的后端和来源组合。主动查询通过不能替代通知验收 |
| A11 · 按需办理 | 从一种实际业务动作验证授权、执行、结果未知与恢复 | 若由通知触发，先验对应 A10b。手动请求和日历唤醒分别验收 |

### 当前事实与并行收尾

| 工作 | 已有证据 | 仍需处理 |
| --- | --- | --- |
| A0–A3 · `e85f0aeb` | 已实施成员工具复用、角色与输入装配、运行时绑定和容量准入。原协作准入测试缺少来源的情况已在 A9a 补测 | [R2 私信 C](implementation/remote-codex-member-r2.zh.md#私信-c-的重启后复验) 的命令退出证据继续按原设备和操作核对，不能用新样本代替 |
| [A4](implementation/agent-backend-member-interaction-history.zh.md#65-a4-实施与验证记录2026-12-24) · `f49f8abd` | 真实 Codex + 受控 Gmail，单页搜索、读取、追问、停用已有隔离记录 | **继续默认关闭**。取得授权测试账号后补真实 Gmail、DSH 与 Codex 对照、跨机浏览器、分页、断线、完整重启、撤权和旧会话。没有账号时其他工作可继续 |
| [A9a / A9b](implementation/agent-backend-member-interaction-history.zh.md#a9-跨机联合验收2026-12-24) · `4ec1e8bc`、`dcc1d04c`、`c60d74eb` | 个人部署已跨机验证混合房间、助理复用、独立私信、重启及撤权 | 保留历史追问异常及无公开回复记录。空闲断线不覆盖执行中丢回执，同机并行不覆盖跨机并行，尚未交付 A9c |
| [A5](implementation/agent-backend-member-interaction-history.zh.md#71-a5-实施与验证记录2026-12-24) · `eb1d5c25` | 个人原生部署支持不配默认模型。标准包和去掉 DSH 的隔离副本有同机样本，工作区上级指令隔离修正有源码复验 | 发布前重打包含最后修正的候选包，补独立 Server/Worker、受管安装升级、重启及后续启用真实 DSH。未据此宣称已去除构建依赖或完成 Linux 多用户部署 |

A4、A5 的验收按上表独立收尾。涉及真实账号、日常服务或外部写入时单独确认实际范围，使用隔离目录与测试数据。多用户上线前还要核对同名设备跨用户拒绝、一方撤权不影响另一方及 A7 的命令隔离。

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
| 设备 Device | 工作在哪里执行、谁授权连接 | 现有私有配对、设备 ID、Host、用途及用户和 Space 归属。A6b 扩展为一次配对可提供多种运行时 |
| 后端 Backend | 如何驱动 Agent | DSH/ACP、Codex App Server 等原生适配。协议实现决定如何证明输入和恢复 |
| 运行时 Runtime | 使用哪个已配置的执行实例 | 所属宿主内稳定的实例标识，关联后端、账号边界、安装及可用能力。同类后端可有多个实例 |
| 模型配置 | 谁提供模型、账号和推理偏好 | 内置 DSH 使用 TeamX 模型目录。外部实例逐步支持设备侧配置，按能核实的范围展示。不能从执行位置推断配置归属 |
| 执行环境 | 进程可访问哪些资源 | 部署或设备控制 Native、SRT 或原生沙箱。普通成员和模型不能要求降低隔离级别 |

A6b 实施后，MacBook 上的个人 Codex 和工作 Codex 可共享同一后端实现，分别保留账号和私有目录，共用设备名额。一个实例可以供助理和开发者使用，各成员仍独立绑定会话、工作区和授权。模型名、设备显示名和安装路径均不适合作为运行时 ID。

**角色边界**　`teamx-worker` 是设备宿主，受管协作 Worker 是承担 Assignment 的业务角色。共用设备、Backend 或执行名额不授予彼此的业务权限。

| 角色 | 优先复用 | 必须保留 |
| --- | --- | --- |
| 普通助理与 Room 成员 | 适用的 inbox_list/read、history_list/read、send 及按需发现的平台入口 | 各自的可见范围、发言规则、订阅及账号授权。目标入口以实际支持和验收为准 |
| 协作 Lead | 已获准的成员交互、任务事实与协作工具 | 派工、判断交付和独立验收职责，不能由 Worker 自行代替 |
| 受管协作 Worker | 原生驱动、适用的页面证明、取消和退出处理 | 原 Assignment 正式交接、仓库与目录准入、定向沟通、检查点及交付。保留现有受限入口，不增加普通成员工具或额外找任务步骤 |

[Codex 工厂](../builtin/agents/codex/factory.go#L255) 区分普通成员与受管任务。[受限 collaboration 入口](../internal/room/codex_worker.go#L51) 继续只允许既有操作，沿用 [Assignment 与 HandoffSeq 校验](../internal/room/dsh_host.go#L216)。A6a 覆盖现有设备 Codex Worker。A8b 只接入普通成员。禁止要求它通过普通 Inbox 寻找已交接任务，也禁止普通成员伪造协作事件取得源码或提交交付物。

### 1.2 部署组合和验证目标

| 组合 | Agent 来源 | 服务端仍需承担的责任 |
| --- | --- | --- |
| 个人标准版 | 默认 DSH，可搭配私有设备 | 维持现有首次配置和 Native 执行，显式选择的隔离策略继续有效 |
| 个人版仅用外部 Agent | 用户设备 | A5 已有免配及无本机 DSH 的隔离样本，发行安装与维护需另验，工具按实际可用范围装配 |
| Linux 多用户标准版 | 服务端 DSH 与各用户的获准设备 | 保持现有部署准入、认证、SRT、Space 隔离及版本恢复要求 |
| Linux 多用户仅用外部 Agent | 各用户自己的运行时 | A5 与 A7 联合验证，服务端仍须隔离平台外部命令及 Workspace 命令 |

这些是装配和验收组合，不要求为每种组合发布独立产品。继续遵守 [boot.Run](../boot/run.go) 的显式扩展选择，包括空选择。区分“不需要默认模型配置”“不需要安装 DSH”和“构建依赖中没有 DSH”。最后一项涉及分包和构建选择，只有实际交付需要时才开展，需用独立构建和依赖检查证明。

### 1.3 用户入口与助理复用

沿用[统一会话列表](conversations.zh.md)和[创建对话框](../internal/web/assets/features/rooms.mjs#L841)。沿着用户的操作组织功能，保留“新建私信”“新建房间”两个入口。下表是交互目标。当前个人部署已支持从已有私信建房。纯外部部署不自动创建默认助理或装载内置团队模板。

| 用户想做的事 | 默认路径 | 需要用户决定的事 |
| --- | --- | --- |
| 第一次聊天 | 配置内置模型后进入默认助理。仅用外部设备时从新建私信进入配对 | 仅在缺少可用执行方式时引导配置或配对 |
| 增加另一位助理 | 新建私信，一次操作创建并进入。名称可用默认值，职责按需填写或后续编辑 | 有其他可用执行方式时才展示可选项，例如“内置助理”“MacBook · Codex”。模型和推理强度放在详情里 |
| 再次找 Bob | 从列表或有关联的房间成员档案打开原私信 | 不要求选择新聊天、线程或原生 Session。需要另一位独立助理时另建私信 |
| 请几位助理一起讨论 | 新建房间 → 勾选已有助理 → 创建。也可直接用团队模板 | 展示会接收房间内容的外部设备、模型服务和范围，确认后才可交付。无需逐人重选设备或模型 |

保留模板中独立定义的成员和 Assignment 临时 Worker。两者都不会自动出现在私信列表。首版不增加 Agent 管理中心、全局调度、联系人数据库或多层聊天导航。仅当需要在删除私信后保留联系人、独立维护档案或将修改显式应用到多个房间时，再评估独立 `AgentProfile`。不按名称合并历史私信。

**身份可复用，聊天内容各自独立。** 建房时说明“助理不会自动读取与它的私信或其他房间的聊天记录”。需要带入背景时由用户明确选择材料并按目标房间权限分享。通用专长可由明确保存的基础指令或适用 Skill 表达。项目知识留在所属房间和工作区，不自动从聊天提炼跨房间记忆或长期规则。

内置 DSH 继续使用 [TeamX 模型目录](../internal/room/models.go#L124) 的默认或固定选择。[单独改推理强度](../internal/room/member_reasoning.go#L20)只改变未来选择。远程实例各自解释模型偏好。成员选择与单个 Session 的实际快照分开，禁止为了接口统一给外部成员补填 DSH 配置。

## 2. A6a · 让单个设备 Codex 沿用本机模型偏好

**范围。** 仅调整 `teamx-worker` 启动的 Codex，覆盖普通私信、普通房间和已支持的协作 Worker。服务端本机 Codex、DSH 模型目录及已有账号边界不变。不新增 `--model`、`--reasoning-effort`、Worker 配置文件、运行时 ID 或 UI 设置页。

### 2.1 读取和生效规则

[安装与登录发现](../builtin/agents/codex/runtime.go#L20)已使用 `CODEX_HOME`，缺省为用户的 `~/.codex`。在切入私有环境前，从同一根目录读取一次 `config.toml`。`TEAMX_CODEX_BINARY`、`TEAMX_CODEX_AUTH` 仍只指定程序和登录来源，不从其所在目录推断偏好。下例是用户已有文件的两个顶层字段，TeamX 不改写它。

```toml
model = "gpt-6.1-sol"
model_reasoning_effort = "high"
```

| 情形 | 行为 |
| --- | --- |
| 没有文件或缺少字段 | 各字段独立回退到[内置配置](../builtin/agents/codex/config.toml)的默认值，当前为 `gpt-6.1-sol` 和 `low`。两项均缺省时保留原行为 |
| 用户填写了兼容值 | 复用仓库已有的 `go-toml/v2` 解析，校验类型、格式和当前适配器支持范围。按字段记录来源，用安全编码生成受控配置，禁止拼接未转义的原文 |
| 文件存在但不可读、解析失败、显式空值或不兼容 | 指出文件、字段及修正方式。停止受影响的新执行，不静默换模型、账号或降低推理强度。诊断不输出配置原文或密钥 |
| 自定义提供方、Profile 或项目级偏好 | 不解析配置合并链。只认顶层两项，明确展示这个范围。若依赖其他提供方、路由或账号才可用，拒绝该组合，不能把用户的请求改投默认服务。其他无关配置忽略 |
| 修改文件 | 每次启动 `connect` 或手动重新启动连接进程时解析，进程内自动断线重连保留已选配置。`doctor` 独立读取同一来源。无文件监控、热更新或隐式轮换 |

仅将这两个值写入 TeamX 生成的独立配置。保留私有 `HOME`、`CODEX_HOME`、临时认证副本、`project_root_markers = []`、受控 PATH、接收和工作两套权限。禁止继承用户 Hooks、MCP、插件、网络及沙箱策略、日常记忆或项目指令。原登录失效检测与撤权仍立即生效。

### 2.2 按调用链实施

1. **发现与预检。** 从 [doctor 和 connect](../cmd/teamx-worker/main.go#L68) 共用一次解析逻辑，将有效偏好交给 [CheckedRuntime](../builtin/agents/codex/preflight.go)，供该实例的成员及协作工厂使用。保留普通预检零模型回合。`doctor --full` 再测试实际请求和非空线程恢复。配置错误不得切断旧操作的核对和退出通道。
2. **新建与恢复。** [工厂](../builtin/agents/codex/factory.go#L332)在新代际冻结模型、推理强度和重建受控配置所需的最少事实。摘要只能校验，不能还原原值。旧记录无新增字段时使用旧固定值，沿用[历史摘要与 PATH 兼容](../builtin/agents/codex/python.go#L34)。恢复先还原原选择，再校验安装、账号、线程、模型、权限、工具及摘要。不得拿刚读到的本机偏好覆盖旧代际。旧配置已不可用时保留原请求，待核对结清后才允许显式换代。
3. **核验与展示。** [线程握手](../builtin/agents/codex/factory.go#L598)对比目标模型和实际返回值，保留提供方、目录和沙箱检查。现有握手未证明实际推理强度。`doctor` 和设备详情区分“新会话配置”“当前会话已核验模型”和“推理强度配置值”。没有证据的项留空或显示由运行时管理。禁止用新预检结果覆盖旧会话的实际展示。
4. **服务端约束。** 沿 [Report](../internal/collaboration/workerlink/link.go#L109)、[Worker 预检上报](../cmd/teamx-worker/main.go#L204)、[readyRemote](../internal/room/collaboration_remote_worker.go#L203)、[设备列表](../internal/room/collaboration_worker_pair.go#L353)、[成员详情](../internal/room/remote_member.go#L109)、[建房目标及确认版本](../internal/room/room_assistants.go#L104)和[协作启动](../internal/room/collaboration_startup.go#L502)核对固定值。新请求按获准目标、用户确认的选择和实际报告比对，避免确认后换模型。已有操作按原绑定恢复，新的设备默认值不得使它失去结清资格。本机 Codex 和旧设备沿用原约束。
5. **兼容上线。** 先让 Server 能区分旧固定值和新选择，再启用新 Worker。优先用现有 `Report.Model`，确需传输来源、强度或选择版本时先验证严格解码和旧记录兼容，再协商最少字段。旧端无法确认所选模型时拒绝新组合并提示升级。核对 Worker 重启并换模型后，旧建房确认会失效，已提交的同一创建请求仍可恢复。无需改动 `room-text/v1`、`room-read/v1` 或重算历史摘要。

### 2.3 交付与回退

- 扩展 [TestHostPaths](../builtin/agents/codex/process_unix_test.go#L271)、[连接预检](../cmd/teamx-worker/preflight_test.go)、[成员权限](../builtin/agents/codex/member_recovery_e2e_test.go)和[旧协议恢复](../internal/collaboration/workerlink/server/work_test.go#L447)。覆盖两种配置根、单字段缺省、无效值、无关字段、旧摘要、错账号、模型不符和两端版本交叉。用夹具证明恶意字段不能注入权限。
- 在隔离设备上用已获准的两组选择验证。先建立会话并留下可核对的输入，修改配置、重启 Worker，旧会话原线程续聊，新代际用新选择。复验已绑定协作任务和新派工，记录设备与用户侧显示、实际模型、发布和退出回执。只有强度配置可见时按配置证据记录。
- 任一新旧会话串用选择或权限意外扩大，立即停止新配置派发，保留能识别新记录的版本完成恢复。恢复默认设置只影响后续新会话，不直接降级读取新摘要。

## 3. A8a · 验证 Claude Code 能否承担正式成员

### 3.1 已有原生样本与证据边界

2026-12-24，本机 Claude Code `2.1.132`，原 OpenCSG 网关的 Anthropic Messages 接口，模型 `deepseek-v4.1-flash-1017`。使用授权测试额度和合成输入，未使用 Anthropic 订阅。独立临时 HOME、配置和空工作目录，`-p --bare`，禁用日常设置、内置工具和其他 MCP，仅在工具用例提供一个合成数据工具。没有改动日常 Claude Code 配置。

| 已执行 | 结果 | 尚未证明 |
| --- | --- | --- |
| 原网关合成请求、首轮随机代号 | 网关成功，CLI 首轮 1.36 秒，回答匹配，结束后 JSONL 中有同会话用户输入 | 模型工作前已持久接收、分段或多页完整性 |
| 新进程按原 Session ID 恢复 | 1.03 秒，未重复提供代号仍答对 | 进程异常中止、丢回执、压缩或撤权后可安全续办 |
| 本地 MCP `read_marker` | 2.29 秒，一次工具调用。回复匹配，结束后可关联原生 tool_use ID 与 tool_result | TeamX 工具、提前工作阻断、真实执行隔离和进程树结清 |

每项只有一个样本。可用同一个 DeepSeek 模型对照 DSH 与 Claude Code 的工具和业务结果，单独记录各自协议、提示和权限差异。后续需以相同客户端、网关、模型、权限和任务对比原生与接入路径。更换客户端或提供方后单独记录。不得外推至 Anthropic 原生模型表现、订阅登录、其他网关或生产稳定性。复验按表重新生成随机数据，不依赖某台机器的临时脚本或会话目录。

**凭据范围。** 本次使用已有账号只覆盖这次隔离验证。正式接入由设备为对应实例提供获准的网关、模型和凭据。Server 不向设备转发 TeamX 模型密钥，不默认读取日常 Claude 配置中的其他端点或执行脚本。凭据不得进入提示词、工具环境、日志或回执。网关或账号变化重新核验数据去向。

### 3.2 先验证从接收到工作的顺序

1. **原生基线。** 在隔离目录复验上表，记录版本、实际可见模型、原生 Session ID、一次工具的请求和结果关联及进程退出。普通设备预检不触发模型。隔离选项只减少自动加载，不能单独证明文件、网络或子进程受限。
2. **接收实验。** 用受控输入替代真实聊天，优先验证 Room 文本。接收期只开放证明所需的受限通道，禁用发言、写入、Shell、协作入口和其他原生动作。尝试在工作放行前，从原生持久记录独立核对会话、原调用、页序和完整正文。只看到命令返回、标准输出或事后 JSONL 均不够。若需经 MCP 读取，复用 A10a 的同一组实验。
3. **确认与放行。** 将证据交回[输入模块](../internal/room/input_stream_receipt.go#L59)验证，未确认不能推进游标。最后所需页面确认后再复核当前用户、成员、代际、授权和取消状态，才可开放实际工作。验证接收期尝试提前发言、错会话、截断和错工具调用均被拒绝。禁止靠提示词要求模型自律。
4. **恢复与退出。** 分别在读回前、确认响应丢失、工作已放行、发布响应丢失时中断。按原线程、原操作和业务回执处理，区分待证明、已消费、已发布与已退出。停止时验证 CLI、MCP 子进程及未决工具都已结清。不能确认的保留现场，不能重新派发换取成功。

**决策。** 只有上述证据成立，才进入 A8b。若只能在工作后读回记录，先验证可受控分开的接收和工作过程。仍不能保证顺序或权限时，保留原生实验结论，关闭正式入口。无需让 Codex 改变已验证路径。

### 3.3 A8a 验证结论

受控接收端点只返回固定本地回执，不连接上游。独立读回原生用户消息后，按会话、原生 UUID、页 Call、顺序和完整正文确认。21 条输入分两页，游标按 0 → 20 → 21 推进。确认响应丢失后核对原页仍为 21。工作中断和发布响应丢失分别核到 0 条与 1 条公开回复。[复验步骤及失败样本](implementation/agent-backend-member-interaction-a8a.zh.md)保留了一次夹具目录错误导致的发布结果未知。

A6b 可沿用现有业务语义，把 CLI 版本、会话记录、受控接收端点和原生工具调用关联留在设备适配器。A8b 须在正式设备授权和退出回执链路复验该顺序。接收期不得向真实模型转发请求。仅有 CLI 成功退出、固定回执或工作后的历史均不足以放行。

## 4. A6b · 同一设备上的多个运行时

**触发条件。** 同一设备需要同时提供 Codex 与 Claude Code，或同一后端需要两个独立账号或配置。只用一个实例时保留单实例路径。

### 4.1 配置归属

`teamx-worker connect` 继续接收 Server 地址、配对、`--state`、`--max-workers` 等设备参数。模型、推理偏好、程序和登录来源归各实例。下例为可选的 `~/.teamx-worker/config.toml`，详见[配置和恢复说明](scion.zh.md#同一设备使用多个-codex-实例)。`home` 只用于发现允许的本机来源，实际执行仍在成员或 Assignment 的独立目录中。

```toml
[[agents]]
id = "personal"
backend = "codex"

[[agents]]
id = "work"
backend = "codex"
home = "~/.codex-work"
model_reasoning_effort = "high"
```

- 文件缺省沿用原单 Codex。存在时只启用显式列出的实例，`agents = []` 表示不接新工作。无效配置、重复 ID 和歧义的旧目标映射要明确报告，不自动发现其他账号顶替。仅安装 Claude Code 不代表允许把数据发给它。
- 按字段采用实例显式值、该后端允许继承的本机偏好、已验证默认值的优先顺序。无效显式值直接报错。实例 ID 在设备内稳定，改名、重排和更换安装不能挪用旧账号或旧会话。配置文件不写密钥。重启生效。
- 引入显式列表时保留旧实例的原绑定，即使清单只剩一个同名项也不能自动接管。无明确对应关系时提示恢复原实例，保留旧请求的核对路径。不要为兼容批量改写历史数据。

**一个设备只设一个并发上限。** 沿用一次配对、一条连接和 [teamx-worker 的 `--max-workers`](../cmd/teamx-worker/main.go#L103)。在同一用户和 Space 内，先按设备 ID 定位宿主，再按该设备内的实例 ID 选择执行和恢复目标。名额仍向设备申请。实例之间仅共享容量，账号、权限、会话、工作目录和回执继续隔离。

例如一台设备上限为 4，Codex 协作占 2 个名额，另一个 Agent 的私信占 1 个。剩余 1 个名额可由任一合格任务取得。若设备已满，即使某个 Agent 当前空闲也要等。若尚有名额而 Codex 登录失效，其他可用 Agent 仍能工作，原 Codex 任务不能自动转交。

### 4.2 多实例选择和恢复

1. **设备只配对一次。** 在现有设备下声明各实例的稳定 ID、后端、安装和账号绑定、启停状态及能力。安装路径和凭据留在设备。拒绝重复 ID 和歧义配置。沿用重启生效，无需热更新。新增实例不扩大设备用途或用户授权。
2. **按实例预检和分发。** 在 [Connector](../internal/collaboration/workerlink/link.go#L138) 中分开设备连接与各实例的可用状态。按目标选择 Execute 和 Recover，常规预检不调用模型。实例暂停或登录失败只阻止该实例新工作，设备暂停阻止全部新工作。撤权沿用原取消和结清流程。
3. **冻结原目标。** 将实例 ID 纳入成员或 Assignment 绑定、[Job](../internal/collaboration/workerlink/work.go#L99)、Turn、请求摘要、会话和设备回执。移除或更换实例前停止新派发，保留原操作的核对入口。不能凭同名接管旧会话或绕过同一成员的互斥限制。
4. **先升级 Server，再启用新 Worker。** 旧单 Codex 按原设备、Host 和原绑定识别，沿用原握手、目录和摘要。新清单经双方明确协商，与 A4 的工具集版本分开。不兼容时保留旧任务恢复能力，拒绝无法准确选择目标的新请求。

旧配对和 [Hello](../internal/collaboration/workerlink/link.go) 仍严格解码。Worker 通过 `X-TeamX-Runtimes` 提议 `runtimes/v1`，收到 Server 确认后才上报清单，与只读工具集的 `MemberRead` 独立。单实例沿用原记录，旧协议不能承载多实例时明确拒绝新派发。不同实例的可用状态、原生凭据与回执分开，实例清单不能成为第二份业务权限表。

### 4.3 复用已有设备准入

- **选择与计数分开。** 先过滤用途、授权和运行时可用性，再按设备申请名额。保持 [remoteLimit](../internal/room/collaboration_remote_worker.go#L195) 和 [chooseRemote](../internal/room/collaboration_remote_worker.go#L284) 的设备粒度。同一设备有多个合格实例时，其上限和可用数只计一次，不能按实例数量放大容量或调度权重。
- **沿用现有占用事实。** [remoteOccupancy](../internal/room/collaboration_remote_worker.go#L52) 继续合并成员预留、Proxy 未决操作和 Assignment。临时预留转为正式操作只计一次。[Server](../internal/collaboration/workerlink/server/work.go#L58) 预留并复核，[设备](../internal/collaboration/workerlink/work.go#L329) 在启动时校验总量。整批恢复按原设备汇总需求，逐项核验原实例可用性。降限不强杀已有工作，不阻碍旧操作结清。
- **按原成员或任务等待和释放。** 无名额时归还房间许可，不扣回合、不推进输入。重新获准后复查新输入、权限和暂停意图。普通成员在该轮退出结清后释放，协作沿用[安全暂停和归档条件](../internal/app/collaboration/lifecycle.go)，不能仅凭模型空闲或断线释放。不抢占、不划分业务保留名额、不建全局等待队列。若实测出现持续插队，先排查释放通知和重试时序。
- **不增加助理或实例级配额。** 同一成员保持回合互斥，同一助理的不同房间可独立工作。保留 Room 调度、协作并行上限和部署 Session 限制，内置 DSH 不增加并发设置。无需为 Backend 增加容量接口、为实例新增计数器或为不同 Agent 分配固定份额。仅当同机运行时有明确且不同的并发硬限制，或有可复现的资源争用证据时，再独立评估。

### 4.4 用户入口与验收

沿用第 1.3 节的私信入口。只有用户选择外部执行时才展开设备和可用实例，选择结果显示数据去向。设备管理在设备行展示总占用和上限，在实例行展示启停、登录与配置来源。区分“等待设备名额”和“所选执行方式不可用”。建房复用已有选择，运行时 Agent 无需填写设备或实例 ID。

先以现有 Codex 和受控替换实现验证，第二种真实后端由 A8b 验收。复用 [跨 Room 名额测试](../internal/room/collaboration_remote_worker_test.go#L419)和[安全暂停测试](../internal/room/collaboration_remote_worker_test.go#L1026)，只补多实例引入的差异。

| 场景 | 通过条件 |
| --- | --- |
| 单实例调整模型或推理强度 | 核对未配置的默认行为、配置来源及新旧 Session。模拟实际模型不符、旧摘要不兼容、换账号和设备重启。原回执仍能核对，普通私信和协作均不静默切换 |
| 同设备两个实例竞争最后一个名额 | 服务端只计一台设备，两个实例最多一个获准。任一实例结清后，另一实例可取得释放的名额 |
| 私信、不同 Room 与协作连续派发 | 双向竞争均能取得进展，不突破设备和协作上限。满载时无依赖的内置 DSH 和其他设备仍可工作。沿用 A9a 混合房间复验 |
| 单实例暂停、失效或移除 | 其他实例在有余量时可用。既有任务不换账号或实例，整批恢复缺少原目标或容量时不部分启动、不遗留临时预留 |
| 降限、断线、撤权、重启和旧版本重连 | 核对 Server 占用、设备进程及原回执，未结清不提前释放。桌面和移动端均能辨别设备满载与实例故障 |

## 5. A8b · 接通 Claude Code 文本私信和混合房间

**[实施与逐轮记录](implementation/agent-backend-member-interaction-a8b.zh.md) · [配置 Claude Code](installation.zh.md#配置-claude-code-文本成员)**

先通过 A8a，再扩展生产接线。 同设备选择依赖 A6b。复用已有 [Factory、Host、Session](../agent/backend.go) 和[接入检查](agent-runtime.zh.md#接入与复用检查)。只为原生进程、工具协议、持久接收和恢复差异新增适配，不让业务模块识别模型提供方。

| 顺序 | 实施范围 | 通过条件 |
| --- | --- | --- |
| 1. 设备与后端 | 设备侧发现可用程序和独立登录来源，按被选实例预检、执行、恢复。核对 [Hello 校验](../internal/collaboration/workerlink/server/work.go#L18)、[任务用途](../internal/collaboration/workerlink/work.go#L74)、[成员工厂与退出核对](../cmd/teamx-worker/member.go)中的 Codex 假设 | 不兼容端明确拒绝新请求，仍可核对原操作。获准文本成员用途不授予仓库或协作权限 |
| 2. 文本私信 | 将 [membertools](../internal/membertools/) 的 `send`、`history_list`、`history_read` 映射到受控 MCP。程序绑定成员与原生调用，复用[服务端授权和分发](../internal/room/remote_member.go#L188)。MCP 不接收 Server 凭据，不将任意命令透传给 CLI | 完成首次发言、静默、追问、历史、暂停、断线、重启及撤权。历史不消费输入，只有业务回执证明公开发言。模型最终文本不重复发布 |
| 3. 组合房间 | 从[已有私信选择助理](../internal/room/room_assistants.go)，按成员冻结运行时及房间指令。先验两个外部后端，再加内置 DSH。同一助理进入第二房间 | 原私信可直达。消息、工作区、游标和权限独立。错成员或错实例回执不能释放名额。串并行、离线、满载和重启仍满足 A9 的边界 |

**复用检查。** 先以受控账户或夹具跑 A4 只读调用的适用路径，平台真实开放仍按其单独授权和验收。新增后端若要逐个修改 Calendar、Actions、GitLab 等模块，先定位缺失的共同交互事实。新增同类平台若需要改 WorkerLink 或 Claude Code，回查工具定义和平台声明。保留必要的原生差异。只展示已验证的入口和参数，不增加统一推理档位、计费或压缩策略。

## 6. A10 · 多来源正式输入

### A10a · 验证读取方式

可在 A6a 期间独立开始。先用相同的受控 Room 文本比较接收路径，再增加第二个受控来源。对 Codex 保留原生页面基线。对 Claude Code 复用 A8a 的验证记录，只补缺少的证明。使用已有 [inbox_list 和 inbox_read](../internal/room/input_stream_transport.go#L16) 的目录、参数、分页、预算和消费规则。目录信息已足够时可直接读取。`history_read` 只查历史，不作为正式消费证明。

#### 接收与工作必须分开

[Codex 工具处理](../builtin/agents/codex/server.go#L188) 仅在原生 `worker` 工作权限下接受工具调用，[Server](../internal/room/collaboration_remote_backend.go#L528) 在末页确认前拒绝普通业务工具。这里的原生权限名与协作 Worker 角色是两个概念。只在现有工作工具中增加 inbox_read 会导致未确认时无法读取。直接取消限制又会提前放行工作。

在隔离实验中，接收阶段仅允许对获准来源发现目录和正式读取。设备和 Server 都核对阶段与调用归属。禁止提前发送、写入、启动工作命令或借协作入口执行。验证能否在工作放行前独立读回原生记录中的完整工具结果。由输入模块核对原会话、原流、原页、原生 Call 和正文，本次工作所需各页均已确认后再复核当前授权并放行工作。传输成功、模型自述或活动日志均不足以确认。

#### 候选路径与选择标准

| 路径 | 验证范围 | 采用条件 |
| --- | --- | --- |
| 原生页面交付 | 保留现有 Room 文本注入、独立核对及末页确认，作为基线 | [原生接收验证](implementation/remote-codex-member-r0c.zh.md)与[性能对照](implementation/remote-codex-member-r0c10-performance.zh.md)仅覆盖对应版本和场景 |
| 原生工具主动读取 | 优先用 inbox_read 读取与基线相同的 Room 输入，再验证受控的第二来源 | 持久接收、工作隔离和恢复均成立，效果及成本可接受时优先复用。是否需要独立接收回合由实测决定 |
| 按来源选择交付方式 | 单一 Room 文本直接交付，多来源主动读取 | 仅当前两者对照证明收益足以承担双路径维护成本时再做。由程序选择，同一页只走一种路径 |

**故障与决策记录**　按第 8 节记录质量、步骤、误用、上下文、模型回合、耗时和维护差异。模拟工具结果返回前后断线、错 Call、正文不完整、确认响应丢失、撤权、取消、压缩、重启和新消息插入。逐项核对消费游标、工作是否放行、发布次数及退出回执。确认响应丢失时沿原调用核对，禁止换路径重投。若无法证明原生持久接收或阻止提前工作，停止该候选，保留已验证的 Room 路径和已获准的主动查询。其他后端独立判断。

### A10b · 验证一个真实通知来源

从一条明确授权的订阅开始。按成员筛选目录，只交付所选流的必要页面和材料。验证与 Room 输入交错、分页及恢复，不批量推送全部 Inbox。对照通知来源、服务端投递记录、原生接收证据、各成员游标及实际发布，核对重启不重复消费、撤权后无新交付。输入已消费后若业务失败，由原业务操作续办。只有该来源在实际后端上的完整证明与故障验收通过后才开放自动消费。失败时关闭新增交付，保留已确认游标和待核对原页。受管协作 Worker 继续使用原 Assignment 正式交接。

## 7. 按场景扩展

### A11 · 业务操作与授权写入

按场景复用 Matters、Actions、Policy 和任务计划的既有业务入口。每个平台写入单独授权、单独验收。覆盖用户拒绝、权限变化、结果未知及重启，沿原操作 ID、请求和业务回执核对，禁止换入口重发。Calendar 独立验证无 Room 未读时的到期唤醒、领取、完成和中断恢复，确保不伪造用户消息、不重复报告。

### A12 · 独立扩展场景

沿用 [设备工作区和会话目录](../cmd/teamx-worker/execute.go#L255) 的现有隔离。Workspace 按成员或 Assignment 承载文件与成果，Session State 保存原生会话及恢复材料，临时数据按执行需要清理。多一种 Backend 不增加一层工作区。现有远程私信按代际分目录，不能承诺轮换后文件仍可见。仅在长期文件需求明确后决定跨代际保留范围，不默认同步 Server 与设备目录。

| 场景 | 开放前必须验证 |
| --- | --- |
| 图片、附件及文件交付 | 材料可达、传输获准、原生输入完整、接收方可读取交付物，失败时明确缺项 |
| Workspace、用户本机目录与 Computer | 明确执行设备和目标，验证目录范围、浏览器审批、撤权及资源结清 |
| 协作 Lead | 验证派工、交付、独立验收及未决任务恢复，保持 Lead 和 Worker 权限分离 |
| 既有成员更换运行时 | 先结清旧代际，告知原生上下文边界，经用户明确选择后启用新代际，旧回调继续被拒绝 |

### A9c · 按需支持邀请、移除与重新加入

当前[受管房间隐藏添加入口](../internal/web/assets/features/rooms.mjs#L527)，底层 [Room.Add](../internal/room/room.go#L100) 只负责部分状态。先解决受管成员配置、Room 快照、目录和工作区的一致提交及中断恢复，再开放入口。私信成员固定，协作 Worker 继续通过 [Assignment 生命周期](../internal/room/collaboration_roster.go#L10)增删。

邀请时重验来源和设备，明确新成员可见历史及其数据去向。默认从加入后的新消息开始，另验 History、回复引用及共享材料不能绕过可见范围。移除时停派、撤销访问、核对原操作并结清资源，其他房间与来源私信继续工作。重新加入生成新 MembershipID，不沿用旧游标、权限、工作目录或未决执行。保留旧发言的原作者及核对依据。

### A7 · 将 SRT 作为部署级执行隔离基础设施

**Linux 多用户版即使完全使用外部 Agent，服务端仍有跨 Space 的工具隔离责任。** Agent 在用户设备工作，平台业务调用可能在服务端启动进程。配对授权、平台账号授权与服务端进程隔离相互独立。部署选择实现，用户配置和 Agent 请求不能放宽策略。

#### 现有三条执行路径

| 调用方 | 现有装配 | 必须保持的边界 |
| --- | --- | --- |
| Agent 原生进程 | [selectAgentExecution](../internal/room/agent_execution.go#L18) → [ForSpace](../internal/agent/srt/factory.go#L104) → ExecutionFactory | 身份、代际、指定启动器和端点、私有控制通道、进程树及工具退出 |
| 服务端平台外部命令 | [SpaceRuntime](../internal/room/space_runtime.go#L102) → [platformExecutionEnvironment](../internal/room/platform_connection_runtime.go#L61) → [Commands](../internal/agent/srt/command.go#L22) | 在受限部署中绑定用户、Space、受信程序、临时根与环境。业务执行与相关身份核验共用该路径，运营者登录和发现保留原受控入口 |
| Workspace 命令 | [workspace_member_command.go](../internal/room/workspace_member_command.go#L54)、[workspace_platform_runtime.go](../internal/room/workspace_platform_runtime.go#L26) → [WorkspaceCommands](../internal/agent/srt/command.go#L28) | 只授予已核准的成员目录，不授予父目录、同级副本和整个 Space。命令结清与成员回合结果分别核对 |

Agent 可以固定到旧发行目录以恢复原会话。服务端命令仍使用当前可信发行版及部署策略。[历史执行环境](../internal/room/space_execution.go#L16)的恢复校验和 Space 归属必须保留。不能从旧 DSH 目录推导当前业务 CLI，也不能用旧部署描述扩大端点或可读根目录。

#### 按实际阻塞点拆依赖

下列改动按部署、隔离测试和替换需求选择。若只需解除首次模型配置依赖，在 A5 完成即可，无需同时迁移执行包。

1. [SRT Factory](../internal/agent/srt/factory.go#L99) 目前调用 [dsh.NativeExecution](../internal/agent/dsh/execution.go#L53)。先盘点进程所有权、观察、取消、诊断和退出实现，提取与 ACP 无关的原生执行代码供两者复用。保留 `agent.ExecutionFactory` 与 `command.Run` 两个用途明确的契约，避免强行统一交互式 Agent 和一次性命令。
2. 在部署装配处生成按用户和 Space 绑定的 Agent 执行器、命令执行器和 Workspace 命令工厂。逐步收回业务层具体 `*srt.Factory` 类型判断。保留 SRT 对当前可信程序、环境变量、网络端点、私有目录、代理、临时目录和子进程的校验。后端提出需求，部署决定允许范围。
3. [安装描述](../internal/agent/srt/installation.go#L129) 目前固定包含 `runtime/dsh`。按实际安装组合生成受信清单。仅外部部署仍校验 Node、SRT、服务端工具、依赖和命令监督程序。通过明确的部署选择区分“未安装 DSH”和“应有文件丢失”，禁止忽略缺项或放宽旧描述校验。升级、回退、备份及恢复保留原物理发行目录和描述。
4. 个人 Native 路径保持无 SRT 初始化。当前 Linux 多用户模式继续要求 SRT、认证及既有发布准入，隔离不可用时拒绝相关启动或执行，禁止静默回落到宿主机。先证明依赖方向，再按价值决定是否将包移至 `internal/execution/srt`，同步修正嵌入资源和架构测试。目录改名不作为退出条件。

**通过条件**　在独立 Linux 测试实例用两个用户、两个 Space、同名目录与不同标识内容，分别验证平台命令和 Workspace 命令。各自可用，跨 Space、同级成员目录、未获准程序和端点被拒。核对取消、异常退出、临时目录清理、重启后的未决记录及升级时旧 Agent 与新命令共存。再去掉内置 DSH 重跑服务端工具和隔离验收。个人版回归确认未增加 SRT 依赖。不得操作现有 Linux 日常服务。

## 8. 验证与回退

**按风险选择最小验证。** 优先扩展已有夹具和失败用例，避免每个阶段复制整套矩阵。示例命令在仓库根目录执行，新增用例随实现纳入相应批次。下列组件命令不包含真实厂商模型验收。

```sh
# A6a 的发现、预检、配置与线程
go test -count=1 ./builtin/agents/codex ./cmd/teamx-worker
# A6b、A8b 的连接、恢复、成员身份与共享名额
go test -race -count=1 ./internal/collaboration/workerlink/... ./builtin/agents/claude
go test -count=1 ./internal/room -run '^Test(RemoteLastSlot|RemoteSettledPause|RemoteMember|RemoteGroup|DirectConversationAssistant)'
# A10 的输入消费与授权
go test -count=1 ./internal/inputstream ./internal/membertools
go test -count=1 ./internal/room -run '^Test(InputReceipt|RoomConfirmation|History)'
# 涉及依赖调整时
go test ./internal/architecture
```

- **原生对照。** 交互变化按同版本、同模型、同权限和可比任务交替实测至少三组，列出全部样本和异常。记录首问、续聊、重启、工具调用、模型回合、可见上下文、发布时间、消费游标与退出时间。统计不可得时留空。不同后端可比较业务结果，速度优先与各自的原生执行比较。
- **产品验收。** 区分组件、真实模型、真实平台、跨机浏览器及安装升级。沿用[隔离跨机流程](implementation/remote-codex-member-r2.zh.md)。验证桌面与手机视口、模型和数据去向提示、选择已有助理建房、原私信返回、撤权及未决恢复。记录候选提交、二进制版本、部署范围和跳过项。真实任务不临时增补提示或替代 Agent 进行判断。
- **停止与回退。** 错误消费、越权、错实例、重复发布、未退出即释放名额或旧会话不可恢复时，停止受影响的新建与派发。保留识别原版本和原配置的执行端、操作 ID、请求摘要及业务回执。先沿原目标核对和结清。旧端无法读取新记录时禁止直接降级，不删除未知结果。按场景关闭入口，其他独立运行时保持可用。

### 部署与运行时专项

| 阶段 | 优先扩展的现有证据 | 回退约束 |
| --- | --- | --- |
| A5 | [首次设置](../internal/room/first_use_test.go)、默认助理、旧房间模型盘点，分开记录免配置和免安装的重启结果 | 停止创建新组合，保留可读取外部房间的版本。不能给既有成员自动补一个默认模型 |
| A6a / A6b | 第 4.4 节模型配置、共享名额与恢复用例、握手及回执兼容、设备与实例展示 | 出现目标不符、超额、提前释放、长期饥饿或无关成员被阻塞时停止扩展。先停新增配置与实例，按原绑定逐项结清，保留原配置和实例记录读取与恢复能力 |
| A7 | [命令隔离](../internal/agent/srt/command_policy_test.go)、[Space 版本恢复](../internal/room/space_execution_test.go)、[双用户撤权](../internal/room/hosted_users_test.go)、[命令结清](../internal/agent/srt/command_unsettled_linux_real_test.go) | 保留旧发行目录、描述、数据备份与待核对记录。只回退到能满足原隔离和读取约束的版本 |
| A8a / A8b | A0 的同后端原生对照、A6 设备并存、真实故障和恢复 | 停止新派工，保留原后端处理旧会话和未决回执。未证实退出前不得让其他后端接替 |

按实际触及的路径补充以下测试。Linux 专项需要满足用例中的独立发行目录、普通用户和容器等前提。[平台 Hosted 测试](../internal/room/platform_hosted_linux_integration_test.go#L22)使用真实 SRT 和受控平台环境，[命令合同测试](../internal/agent/srt/command_linux_real_test.go#L22)需要隔离配置，两者均不能替代真实平台或模型验收。若移动执行包，同步更新命令。

```sh
go test -count=1 ./internal/room -run '^Test(FirstModel|DefaultAssistant|SpaceExecution|HostedUsers|ServiceExecutionNative)'
go test -race -count=1 ./internal/room -run '^Test(RemoteLastSlot|RemoteSettledPause|RemoteMember)'
go test -count=1 ./internal/agent/srt ./internal/architecture

# Linux 隔离环境，准备好各用例要求的环境变量后执行，逐项检查 SKIP
go test -tags=integration -count=1 -v ./internal/room -run '^TestPlatformHostedLinuxSRT$'
go test -count=1 -v ./internal/agent/srt -run '^TestCommandSRT(Contract|MissingSettlementRetainsCaller|CallerKillRecovery)$'
```

**最终评审问题**　用户能否直接聊天、选择已有助理建房、从房间回到同一私信，且无须理解 Backend 和 Session？新增符合已有契约的平台时，是否只需平台声明、原生实现和对应验收？新增支持相同交互的后端时，是否只需原生适配、执行装配、输入证明、恢复与验收？若还要修改无关业务模块，说明具体缺失的业务事实或交互条件，再决定是否扩展公共契约。
