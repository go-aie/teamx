# Agent Instructions 的组装

TeamX 将稳定指引组成一份 Session Instructions，由 DSH 写入 Session 专属的 `home/AGENTS.md`。每轮 prompt 只提供动态状态和本轮材料，不重复追加整份固定指引。固定指令仍属于模型上下文，减少的是每轮新消息中的重复副本。

## 内容与来源

| 内容 | 来源 | 用途 |
| --- | --- | --- |
| 公共指引 | [`agent-guide.md`](../internal/room/prompts/agent-guide.md)，通过 `go:embed` 编入 TeamX | 使用业务工具的 DSH 成员的参与、阅读、授权、规则维护、动作与工具协议 |
| 协作执行指引 | [`collaboration-guide.md`](../internal/room/prompts/collaboration-guide.md)，通过 `go:embed` 编入 TeamX | 仅在协作 Room 的公共指引后追加，说明分派、交付、验收、合入和负责人提醒 |
| 角色指令 | 团队成员的 `instructions`／`instructions_file` 或二进制内置角色，创建会话时保存文本 | 角色职责、介入条件、业务流程及交付要求 |
| Session 身份 | Go 根据当前 Room、Agent、Membership 和操作者生成 | 明确执行身份及提问时应提及谁 |
| 轮换状态 | Go 根据当前 Session 目录代际生成 | 标明私有上下文已重置；如何恢复共享上下文由公共指引说明 |
| 本轮上下文 | 当前轮次、长期规则上下文、未读数量、Inbox 状态和可用图片材料 | 本轮需要处理的状态与事实 |

公共指引说明“如何使用 TeamX”，角色指令说明“这个成员负责什么”。[Session 组装](../internal/room/dsh.go)按后端和工具范围选择指引。只读成员、远程文本成员、Codex 和受管执行者各自使用匹配的指引。角色的权限和任务条件仍须满足，拥有工具能力不等于获得业务授权。

使用公共指引的 DSH 成员按 Room 选择协作说明。普通私信和普通群聊保留任务分析、关联、建稿、启动与确认、查询、结束和删除的入口与授权边界。协作 Room 的负责人和执行者还会收到分派、交付、独立验收、合入和负责人提醒的执行说明。[启动装配](../internal/room/runtime_assembly.go)从已保存的协作定义取得负责人身份，因此自定义角色也能按所在 Room 获得相同的协作流程。

协作 Room 默认使用程序内置的通用负责人／执行者指引，创建时与模型／身份一起冻结；无需团队文件。任务交接提供具体职责、依赖和验收条件；用户显式选择自定义团队时才使用其角色文本。来源原始人类请求只作为负责人的限定上下文保存，不复制旧 Session 或其全部权限。

新代码执行的 worker 默认使用 `collaboration submit_delivery` 一次保存作者报告并结束回合，后端分步完成发布、Review 和正式交付／通知。旧执行和冻结角色继续原入口；完整参数及恢复合同见 `submit_delivery --help`。

协作角色、任务交接、按需 CLI 帮助与平台 Skill 如何共同参与派发和交付，见 [Collaboration 架构与流程](collaboration-architecture.zh.md#4-agent-提示词输入与工具)。

内置 `assistant` 使用嵌入的[个人助理指令](../internal/room/prompts/assistant.md)，创建私信时冻结，更新程序不会覆盖已有会话的角色文本。平台接入统一按需读取 `"$TEAMX_CLI" platforms skill`，该入口随二进制嵌入且独立于工具绑定；已有会话可通过公共指南读取当前 Skill。角色职责不改变服务端身份或授权边界，接入流程不复制进固定指令。

从私信选入普通房间的助理使用[讨论角色](../internal/room/teams.go)，不会带入个人助理指令。Session 身份采用房间内的成员 ID。显示名与 ID 不同时，[本轮上下文](../internal/room/dsh_host.go)提供当前显示名，便于识别消息中的提及。改名不改变授权身份。

远程普通成员的固定指引保留通用的 `send` 发言规则。[本轮发言提示](../internal/room/remote_member.go)按成员的执行方式写出工具名，Codex 使用 `send`，Claude Code 使用 `mcp__teamx__send`。该工具只向当前 TeamX 会话发言。开启[逐次确认发送](lark.zh.md#远程私信逐次确认群消息)的私信还可用 `propose_send` 直接发布待确认草稿，实际群发送由 `send_approved` 单独办理。Claude Code 的相应工具名带 `mcp__teamx__` 前缀。仅通知唤醒时不提示回复，群聊成员可自行决定是否发言。普通输出保持私有。

### 如何选择按需指引

公共指引要让成员在第一次调用前就能区分相近的请求，知道可以做什么、需要什么授权、该从哪个入口开始。例如“只接收这个群”需要修改来源范围，“关闭全部通知”才走总开关。收到同一批消息时，先按后续更正和撤回确定仍然有效的请求，再决定是否公开发言。

单条命令的参数、示例和恢复方法放在对应子命令的 `--help`。跨命令流程和平台知识放在 Skill。已知主题直接读对应章节，已有完整指引就复用。操作结果提供实际状态和下一步，参数错误在拒绝处指出缺项和需要保留的原请求信息。按需指引由 Agent 按用户语言解释。

| 需求 | 入口 | 前置条件 |
| --- | --- | --- |
| TeamX 界面、配置前提与执行控制 | `"$TEAMX_CLI" skill usage` | 当前绑定的 Agent 身份；无需平台或工具绑定 |
| 已选平台的通知开关 | `"$TEAMX_CLI" platforms skill --topic notifications` | 当前成员及真实用户指令；Scion 首次接收转完整配置 |
| 平台工具开关、首次配置与权限调整 | `"$TEAMX_CLI" platforms skill --topic tools` | 当前成员及真实用户意图；连接／授权修复有完整指引入口 |
| 账号、群、项目、仓库或 Gmail 标签选择卡片与结果接续 | `"$TEAMX_CLI" platforms skill --topic selection` | 当前成员及真实用户指令；选择不等于保存配置 |
| 接入、修复授权、调整来源范围或接续连接结果 | `"$TEAMX_CLI" platforms skill --provider PROVIDER --topic configuration` | 平台未知时用 `platforms skill` 查共享流程和可选平台 |
| 已绑定工具的参数或工作流程 | `tools run ENTRY --help` 或 `tools skill ENTRY --topic TOPIC` | 入口未知才用 `tools list`。仅使用该入口声明的 Skill 和主题 |
| 分析已有任务、关联链接、管理会话草稿 | `collaboration plan`、`collaboration link`、`collaboration tasks --help` | 前两者保留原链接与消息。三种请求都不授权启动 |
| 启动协作或查已有启动结果 | `collaboration launch --help` 或 `collaboration launch-status` | 启动需明确请求。查已有结果沿用原启动 ID 或原消息序号 |
| 修改日程、领取到期执行、发布执行报告 | `calendar update --help`、`calendar claim --help`、`calendar finish --help` | 私信中先核对最新意图。到期执行沿用给定的 `run_id`，报告仅由 finish 发布 |

使用指南只负责产品说明；接入 Skill 保留公共操作生命周期、各平台配置与固定表单；平台 Skill 负责日常处理和专业工作。GitLab 的 OAuth Workspace 网络操作使用 `workspace-git`，本地 diff／commit 仍使用 Git。读取任一 Skill 不启用工具、不更改配置、不产生定时任务，也不扩展跨会话或成员管理权限。所有资源随二进制嵌入，无需运行时访问源码目录，具体参数仍以当前 CLI 帮助和返回能力为准。

完整平台设置指引与三个 topic 共用正文：程序一次组合公共边界、所需流程及恢复说明；完整读取另外包含接入、授权与平台特有配置，不要求 Agent 先读取目录或自行拼文件。选择 topic 保留创建、提交结果核对、授权接续、acknowledge、冲突／unknown 恢复及编辑入口；参数细节可直接查询对应命令帮助。

## 角色模板的职责边界

角色文件保留四类内容：角色身份与关注点、介入条件、必要的团队场景及业务限制、交付与停止条件。公共指引负责通用参与和沉默原则、只代表自己发言、区分事实与建议、提问和授权、读取与发送协议；角色文件不再重复这些说明。平台命令、账号绑定、JSON 字段和未知写入处理留给公共指引及按需帮助。

| 团队 | 角色文件需要保留的内容 |
| --- | --- |
| 书店夜场 | 统筹、策划、运营、体验的不同视角；活动规模、预算、人手及空间；不强制社交、优先减轻负担、何时收口 |
| 外卖讨论 | 选菜、独立核算、口味需求的分工；以用户菜单和人数为准；模拟讨论、不联网查价或实际下单 |
| 软件开发 | 简单任务直接实施、复杂任务先设计；完整版本交接、逐步独立评审；各角色的修改与合入边界 |

各成员的 Session 相互隔离，必要的团队背景和业务约束可在角色文件中各保留一份短摘要，不能假设会读取同伴的提示词。这样的重复让每个成员获得完整任务边界，不是同一 Session 内的重复注入；当前不增加团队共享指令字段或文件 include 机制。

精简时优先删除公共规则和同义反复；涉及真实业务边界的条件应保留。例如，不能把“简单任务无需设计”泛化为“所有任务都可直接做”，也不能将“本步无阻塞”当作整体完成。模板简洁不等于放宽授权或角色权限。

## 组装路径

```text
team.json 的 instructions / instructions_file
  → 创建房间时保存角色文本与资源快照
  → runtime_assembly.go 从房间配置建立 dshProfile.Instructions
                                      ┐
公共指引及按需追加的协作执行指引       ├→ dshBackend.componentOptions
当前成员身份与必要的轮换状态           ┘    → dsh.Options.Instructions
                                           → DSH Session 的 home/AGENTS.md

每轮：policy JSON + dshNotification + 本轮可用材料
  → session/prompt（沿用同一个 Session）
```

`componentOptions` 按“公共指引及适用的协作执行指引 → 后端指引 → Session 身份 → 角色指令”的顺序组装，已轮换的 Session 另附状态提示。源码分开维护，运行时只有一份合成 Instructions；`AGENTS.md` 是其生成产物，不是另一套需要人工同步的指令。不要用段落顺序处理互相矛盾的协议，应修正源文件中的重复或过时说明。

选择 Inbox 传输方式只调整 TeamX 生成的调用说明。角色、用户规则和恢复材料可能逐字引用 `inbox read` 等命令，组装后保留原文。

旧单房间模式从 `--dsh-config` 中指定 profile 的 `instructions` 取得角色文本，后续组装相同。

主要实现位置：

- [teams.go](../internal/room/teams.go)：读取团队角色文件并建立房间快照。
- [runtime_assembly.go](../internal/room/runtime_assembly.go)：从已保存成员配置建立运行 profile。
- [dsh.go](../internal/room/dsh.go)：组装固定 Instructions、生成通知和每轮 prompt。
- [DSH state.go](../internal/agent/dsh/state.go)：写入 `AGENTS.md`、计算配置指纹及核对恢复条件。

## 每轮提供什么

[远程文本成员](agent-runtime.zh.md#普通文本成员的输入)在接收阶段按需获得流目录和读取工具。直接交付的页无需再读。私信的答复提示只用于有请求的工作，单独的通知唤醒不要求公开回复。接收和工作分开授权。

内置 DSH 每轮保留 `current_turn`、policy revision/token、Room 未读数量和 Inbox 批次可用性。完整身份仍随 policy JSON 提供，读取范围由服务端固定，Agent 无需从通知文本自行计算。

长期规则正文在新建、恢复或轮换后的供给作用域中首次提供；有效规则 token 改变时再次完整提供。连续成功回合中 token 未变，仅提供上下文元数据。`effective` 出现时整体替换旧集合，包括空集合；Agent 缺少对应正文时可用 `policy read` 恢复。失败回合不视为已成功供给。

可用图片材料按本轮固定读取范围另附；第三方材料警示、供应状态和不完整覆盖说明仍随材料提供。它们描述本轮证据，不替代授权，也不会自动消费 Room 或 Inbox。

## 修改与生效边界

- 修改公共指引需要重新编译 TeamX；公共指引没有额外的部署文件依赖。
- 修改团队角色模板，重启加载后只影响后续新建房间；已有房间继续使用保存的角色文本。单纯轮换 Session 不会重新读取最新团队模板。
- 合成 Instructions 参与 DSH 配置指纹。TeamX 恢复已有 DSH Session 时读取该代冻结的指令，仍校验完整配置指纹。更新公共指引后，新建或轮换的 Session 才使用新版。轮换保留公共历史、Workspace 和身份，重置私有上下文。
- 冻结指令无法读取或配置不匹配时拒绝恢复。程序不会自动改写生成文件、替换 Session 或重放旧操作。

操作入口见[运行手册](../internal/room/README.zh.md)，配置来源见[团队配置](../.teamx/teams/README.md)。

## 维护与后续改进

1. 启动授权、原请求保护、通用验证和未知结果处理等共享规则放在 `agent-guide.md`。仅协作 Room 执行任务需要的规则放在 `collaboration-guide.md`。角色文件保留特有职责、参与条件和业务流程，避免复制 CLI 字段或公共安全约束。
2. 平台命令、JSON 字段、可用动作和重试细节由当前帮助、动作解析结果及工具 skill 说明；协议变化时同步检查这些按需入口。
3. 本地检查应覆盖固定指引只进入 Session、连续回合不重复注入、角色与身份保持隔离，以及规则上下文和图片材料仍按原协议供给。
4. 固定指令在真实 DSH 恢复及上下文压缩后的可见性、有效性专项验收留待后续。本次沿用现有 Instructions / AGENTS.md 机制，不新增首轮标记、压缩回调或补注入策略。

这里记录当前实现与生效边界；后续若引入房间级指令编辑或公共指引版本管理，应同时明确快照、升级和 Session 轮换策略。

## 长期规则验证

自然语言规则的真实 DSH／模型固定场景和独立进程正常启动／恢复已有通过记录；平台写入边界使用本地 contract fixture。实际浏览器、真实平台写入和旧数据清理后的正式启用仍需分别核验。

下面的入口不触碰正式数据，输出目录须为尚不存在的绝对路径；模型及密钥来自显式配置和环境，`TEAMX_N3_MODEL` 可覆盖验收模型：

```sh
TEAMX_N3_PROCESS=1 TEAMX_N3_CONFIG="$PWD/.teamx/config.toml" \
TEAMX_DSH_OUTPUT=/absolute/new-rules-process \
go test -tags=e2e ./internal/room -run '^TestNaturalRulesBrowserProcessRecovery$' -count=1 -timeout=3m -v

TEAMX_N3_DSH_REAL=1 TEAMX_N3_CONFIG="$PWD/.teamx/config.toml" \
TEAMX_DSH_ENV_FILE="$PWD/.env" TEAMX_DSH_OUTPUT=/absolute/new-rules-model \
go test -tags=e2e ./internal/room -run '^TestNaturalRulesRealDSH$' -count=1 -timeout=23m -v
```

真实浏览器模式将 `TEAMX_N3_PROCESS=1` 换成 `TEAMX_N3_BROWSER=1`，超时改为 `22m`。打开 `browser-ready.json` 的 endpoint，在「长期规则」新增 `AgenticHub 产品负责人是 huayi` 和 `AgenticHub 创建智能体时报错优先建议找 hongwei 和 luojun。`；将第二条改为 `AgenticHub 创建智能体时报错，优先建议找 hongwei 和 luojun；联系前先询问。` 后撤销。核对正文、来源、有效期、v1／v2／v3 修订和第一条仍有效。完成实际操作后才写 `browser-done.json` 为 `{"status":"passed"}`；夹具重启后打开 `browser-restarted.json` 的新 endpoint，再核对状态和完整历史，完成后写同格式的 `browser-restart-done.json`。失败写 `failed`，页面截图与后端持久化核对分别保留。

旧结构不兼容且 `policy.json` 仍为版本 1。启用前由操作者停服并核实准确的数据目录，按已选择的重建方式处理旧规则、含旧规则快照的事项／动作和旧 Session；仅删除 `policy.json` 不够，不因本说明自动清理数据。核对实际可用模型后使用干净数据重建规则。模型固定样本通过不保证自然语言语义永不误判；真实平台动作仍须独立核实目标、账号和具体授权。
