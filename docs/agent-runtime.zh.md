# Agent 运行时

TeamX 负责可靠地保存用户委托、组织 Agent 协作、控制授权、核对重要结果，并在执行中断后帮助工作继续。允许重新执行和重新规划，不普遍承诺恢复原生执行过程。

角色指令、公共指引与 Session 身份如何组成固定 `AGENTS.md`，以及每轮动态上下文和修改生效边界，见 [Agent Instructions 的组装](agent-instructions.zh.md)。

## 产品保证与验收范围

DSH、Codex 和 Claude Code 采用相同的验收原则，保留各自已有能力。下表规定接入要求，具体支持范围以对应版本、执行环境和任务的验收结果为准。

| 适用范围 | 需要保证什么 |
| --- | --- |
| 所有成员 | 按序保存请求、追加、更正和撤回，能找回已读未完成的工作。核对身份、当前授权、材料范围和操作目标。区分私有输出与正式交付。已完成的重要操作不重复，结果不明时如实告知并保留原请求和核对依据。执行停止和撤权要求，说明生效范围，防止旧执行干扰接手者 |
| 按后端能力提供的连续性 | 原生会话持久化与复用、历史核验、同轮接收追加输入、原线程恢复、自动换代续办和跨设备恢复逐项验收。只支持新建会话的成员也可以参与基础协作。既有路径依赖的证据仍须保留 |
| 按实际开放的用途 | 自主命令和后台进程要核实归属、退出与清理。工作区写入和共用目录要验证交接后旧执行无法干扰接手者。外部平台写入、浏览器和电脑控制要核对授权目标、在途操作及实际结果 |

**中断后如何继续。** 遇到复杂故障，允许明确中断并保留委托。重新开始前，先核对最新输入和当前授权，确认旧执行已退出，并到原目标核实重要操作的结果。根据[已有工作进度](room-architecture.zh.md#中断工作续办)重新规划，只做余项。用户明确停止的工作不得自动续办。结果未明时保留待查项，阻止冲突操作。

若以明确中断代替自动续办，用户必须能通过正式入口了解未决范围、核对结果并在条件满足后继续。只能手动修改数据库、删除运行记录或无限等待已无法取得的回执，均不满足要求。现有路径缺证时仍须阻塞，不能通过清空状态绕过检查。

**已知交接风险。** macOS 隔离实测中，DSH 0.2.3-alpha.4 正常关闭后仍有旧子进程写入，串行 Room 也复现过前一成员改写接手者刚写好的文件。收窄普通成员权限前，Codex 0.179.0 直接交付路径也出现过旧命令在正常结束或早期中断后继续写入。升级 Worker 不能保证已启动的命令退出。回合成功、归还名额或关闭自动续办都不能证明可以安全交接。相关用途仍须独立验证[退出与目标保护](testing.zh.md#agent-执行观察与退出边界)。

## 接入与复用检查

接入或替换 Agent Backend 时，从 [Session 与执行契约](../agent/backend.go) 追到正式输入、工具和结清的实际调用方。分别核对所选后端、执行位置、成员职责与实际权限、输入和交付方式。按实际可用的工具确定验收范围，普通文本成员也可能具备本地执行权限。

| 时点 | 核对什么 |
| --- | --- |
| 启动或复用 | 核实成员、代际、运行时、账号、指令和权限，复用时还要匹配原会话。分开验证本地登录、模型服务实际接受请求和 TeamX 当轮授权。预检或已有连接不能替代后续检查 |
| 消费输入 | 核对指定执行、原调用和完整内容的持久接收证明，由输入模块按原页确认消费。缺证据时保留待核对状态。分批交付时核对工作所需的全部输入已确认 |
| 正文可用性 | 分开验收主动读取与直接交付。用实际编码后的长单条、转义膨胀、多条同页及重开会话，检查工具输出预算、转文件和中间内容缺失 |
| 交付与工具 | 慢调用返回时授权可能已变化。交付正文、放行工作和提交业务操作时复核当前权限。取消不能抹去已经提交的结果，私有回答不能代替业务回执 |
| 失败与续办 | 分清已确认输入、已尝试工作、已产生的业务结果和执行退出。保留已消费的游标。分别验证冲突被阻止、用户能重新开始、程序能自动续办，按实际支持范围报告 |
| 退出与交接 | 正常结束、取消和断流都要核对在途调用、旧执行对目标的影响和资源归还。断线或超时不能证明未执行或已退出。未结清时保留相应占用，结清后验证下一任务能实际接单 |

[原代次的后端](../internal/room/agent_assembly.go)可按需实现[只读检查](../agent/recovery.go)。`CheckInputReceipt` 核对已退出执行的指定页是否完整接收。`RejectedModelShutdown` 核对末轮模型拒绝并返回对应的关闭错误。未实现或证据不足时保留原阻塞。这些检查均无权写入消费位置、续办次数或业务结果。[DSH 实现](../builtin/agents/dsh/recovery.go)保留旧诊断和原生历史的核对规则。

所选 Factory 可实现 `FailureClassifier`，分别解释实时错误链和重开时的旧诊断。[DSH 适配器](../builtin/agents/dsh/failure.go)识别服务故障、会话失效、取消和结构化停止原因。单回合达到上限或拒答只凭实时结果写入既有终态，重开时沿用已保存的终态。缺少分类能力时，宿主仍可识别通用取消、超时和已核实的远程操作结果。Room 另行检查用户停止、身份、存储提交、执行退出和业务回执，决定能否调度。可重试的故障不能覆盖同一错误链中的硬失败。

当执行可能仍占用资源时，后端可在错误链中保留 [`agent.ErrExitPending`](../agent/backend.go)。Room 在原组件上重试关闭，Worker 保留未完成的操作记录。服务重启后，只有原操作已绑定退出核对，且 `CheckResume` 或 `CheckResumeConfig` 单独返回该错误时，才可延后核对退出。调度仍要等待匹配的退出回执。包装或合并的错误、发布结果未知、输入页待确认各自保留原有阻塞条件。

[最小接入示例](../internal/room/input_harness_integration_test.go)仅用于集成测试。只新建会话的文本后端经 `PageComponent.RunPage` 和 `RoomInbox.Call` 读取私信，核对接收端保存的成员、执行、Work、Call 和完整内容摘要后调用 `RoomPage.Confirm`。丢应答时只核对原调用，原执行退出后由调度器另行决定能否新建会话续办。该示例不提供服务重启后离线判定旧进程退出的能力。

**替换接收机制前**，分别在接收端应答后、来源提交后和工作放行后中断。核对能否沿原调用补证、是否只推进一次游标、能否区分已经开始的工作。工具完成事件可能早于持久记录。即使回显全文，仍需验证取消、断线和重启后能找回哪些证据。原生历史、请求前刷新和独立接收进程按各端需要保留。新后端可用等价证据，能否复用原会话另行验收。

优化时先在相同版本、模型、权限和任务下交替测量原生执行与接入路径。分列新会话、续聊和重启，分别记录步骤次数、耗时、用量、首个可用结果、正式发布和结清。原生回合数与实际模型请求数分开统计，无法观测的项留空。再逐项改变接收或复用方式，复查错误证明、账号与授权变化、取消、重试和资源释放。只有效果与可靠性保持、收益可复现时才采用。复验入口见[外部成员测试](testing.zh.md#外部成员)和[输入与续办测试](testing.zh.md#agent-输入工作续办)。

### Go 工厂接口迁移

[`agent.Factory`](../agent/backend.go) 由 `Open` 分配组件，保留 `InspectRuntime`、`CheckResume`、`CheckResumeConfig` 和 `CheckReset` 四项原生检查。使用 v0.0.4 至 v0.0.7 接口的 Go 调用方需要迁移两处方法调用。只做转发的实现可以直接删除这两个方法。

| 原调用 | 迁移后 | 调用方责任 |
| --- | --- | --- |
| `f.Reference(c, id, path)` | [`agent.SessionReference(c, id, path)`](../agent/reference.go) | 继续持有原 Store 或目录锁，校验成员和路径。待建代仍须与已启动代区分 |
| `f.OpenSession(ctx, h, resume)` | [`agent.OpenSession(ctx, f, h, resume)`](../agent/backend.go) | 传入本次选中的工厂，保留其 `Open` 包装。若原方法会包装 Host，先在调用处完成包装。即使返回错误，也要负责关闭非空 Session |

会话引用和原生存档格式不变。Room 的 `Backend.OpenSession` 和设备端直接调用 `Open` 的路径无需迁移。

### 普通文本成员的输入

[Room](../internal/room/remote_member_inbox.go)按当前成员和授权生成 [Inbox 目录](inbox.zh.md#选择与正式读取)。支持 `MemberInbox` 的远程普通文本成员按目录使用 `inbox_read`，需要补查时才用 `inbox_list`。回合开始时，若唯一待处理流为私信 Room，固定范围中的可交付项都是正文完整、无附件的普通人类消息，且默认读取能一次覆盖全部消息，程序可直接交付这一页。单条沿用含元数据的 4 KiB 预览限制。多条按 Room 默认页读取，最多 20 条，编码后的正文须在 1 MiB 内。群聊、混合输入、超页或无法确认完整时走主动读取。

两种方式共用正式页、授权、逐页证明和 Work。直接交付无需模型选流或重读。消息保留原作者、序号和顺序，补充、更正或撤回由成员理解。固定范围之后的新增消息另行读取。

[长页复验](testing.zh.md#普通成员长页正文)分别检查持久接收和模型请求中的实际正文。内置 DSH 0.2.3-alpha.4 的 MCP 和 CLI 主动读取都可能把长工具结果转存到文件，Session 和请求中的工具结果只保留首尾及路径。转义单条和五条同页已复现。缺证时成员暂停，重开后游标仍停在上一已确认位置。

[WorkerLink](../internal/collaboration/workerlink/member_input.go) 将连接声明与会话绑定的实例报告逐项核对。仅支持旧页面的线程继续接收 Room 页。选流另需 `MemberSelection`，原线程中断续选还需 `SelectionRecovery`。Claude Code 新会话接手须另有 `MemberRecovery`，自动换代还需 `MemberResume`。Codex 0.179.0 的单页换代和绑定原操作的复用由 `CodexRecovery` 单独协商，混合选流仍须复用原线程。运行中追加读取单独协商。Server 在派发和回调时复核，Worker 按本机所选实例复核。重连后仍按原实例、操作和请求摘要结清。来源、成员、账号绑定和订阅版本另行校验。当前真实平台均未向远程普通文本成员开放通知订阅。内置 DSH 保留 MCP 与 CLI 主动读取，`room-read/v1` 私信和受管协作 Worker 的输入方式不变。

[运行中更新](../internal/room/remote_member_inbox.go)只在原范围全部确认、工作已经开始后提供。检查时若已有多条新消息，全部留给下一回合按序读取。若已提示一条，之后的消息不会扩入这次读取。提醒后没有取页，消息仍未读。已取页但未确认，须沿原 Call 核对。每次新发布前，[Room](../internal/room/room.go)都会检查待处理输入，拒绝过期回复。已提交的发布仍按原回执核对。

[工作放行后中断](../internal/room/remote_member_work.go)由 `WorkRecovery` 单独协商。仅限普通文本私信的一页完整请求，以及 Codex 或 Claude Code 已记录的一条运行中更正或撤回。设备须证明原执行已退出，并区分原工作已放行与前一步已结束、追加页已记录且下一步尚未放行。待确认的追加页沿原 Call 补确认。工作已开始的事实始终保留。

Room 重查当前授权和原业务结果，按顺序提供已确认请求及本次已发布的回复。复用原线程或在确认原历史缺失后换代时，均用独立调用交付续办材料，沿原 Work 只完成剩余步骤。材料上限 128 KiB。若原操作未结清、证据不符、发布结果未知，或授权和输入已经变化，停止按旧材料放行。缺少协商的旧操作保留原恢复规则。验证范围见[测试指南](testing.zh.md#agent-输入工作续办)。

### Codex 成员与协作 Worker

[正式适配器](../builtin/agents/codex/preflight.go)的 `CheckedRuntime.Factory` 继续绑定 Assignment 和协作 CLI。文本私信通过 `CheckedRuntime.RoomMemberFactory` 注册 `send`、`history_list`、`history_read`，与 Worker 共用 [RunPage](../builtin/agents/codex/page.go)。设备须有明确的成员用途授权和 `room-text/v1` 能力。成员按轮预留与协作共用的名额，发布和历史授权仍由 Room 核验。

Server 为主动选择只读查询的新私信协商 `room-read/v1`，在文本工具上增加 `tools_list`、`tools_skill`、`tools_run`。工具集随会话冻结，账号授权由 Server 在查询、交付和重放时核验。停用账号后，原生线程仍可见通用工具名。旧文本私信不升级，正式输入和历史范围保持不变。

**普通成员的执行权限。** 使用新版 TeamX Worker 时，`room-text/v1` 和 `room-read/v1` 都只通过受管工具办理任务。[适配器](../builtin/agents/codex/factory.go)在直接交付和主动读取时都禁用 Shell 等原生工具，新建和恢复线程均核对只读沙箱。工作放行后，[工作回合](../builtin/agents/codex/server.go)仍使用只读权限和空执行环境，只接通本轮获准的工具。Code Mode 的 `exec` 可调用这些工具。需要修改文件、运行脚本或测试时，选择[代码协作 Worker](scion.zh.md)。设备预检和协作任务保留各自的命令权限。

权限限制由设备端执行。隔离实测覆盖 macOS arm64 上的 Codex 0.179.0。接手旧可写线程时，模型仍可能看到 `apply_patch`，但调用时会因没有执行环境而失败。其他版本沿用相同限制，线程权限不符时停止。升级或回退前先暂停相关新派发，由原实例核对在途操作、退出和业务回执。结果未知时保留原记录，避免重复执行。

[选助理建房](conversations.zh.md)支持在一个普通房间中使用内置 DSH、远程 Codex 和 Claude Code。来源私信只供创建时校验和用户导航，恢复时使用房间自己保存的配置。每个成员独立绑定 Runner、Session、输入游标和工作区。同设备成员共享执行名额，各自使用房间角色和 `room-text/v1` 工具。需要等待同伴时可静默结束本轮，收到新发言后再处理。关房后按冻结成员身份、设备、代际和原请求核对回执。

同设备多实例沿用一份设备授权和并发上限。成员和协作任务各自保存设备与实例 ID。新派发按实例核对预检、模型和推理偏好，恢复和退出核对沿用原实例、操作和请求摘要。未命名的旧绑定只能使用原单实例路径。安装、登录指纹和私有目录均留在设备。

只读 Room 时，每轮先确认一页起始输入。原范围还有未读时继续调度，末页才允许工作。

[Codex 运行中输入](testing.zh.md#agent-输入工作续办)限双方协商的 0.179.0 普通文本私信。历史工具返回或发送被拒时，Worker 查询当前执行可见的更新位置。若仅有一条新增普通人类文本，Worker 定向提醒当前工作步骤收尾，再在原线程单独调用 `inbox_read`。追加页经原生完整结果核验和 Room 确认后才可继续工作。两页属于同一 Work，共用回合预算。未出现检查时机、提醒未获确认、接收步骤正常结束但未读取时，消息继续未读。交接后缺证保留原调用，已经开始的工作不适用首次放行前的恢复路径。

同一次 TeamX 执行可以包含多个 Codex 原生回合。[追加读取](../builtin/agents/codex/page.go)等工作回合正常结束后才开始。读取期间关闭业务工具回调，独立核对接收证明并确认消费后再放行工作。验证时分别统计原生回合、TeamX 执行和正式消费。

若 Server 已确认末页且设备回执证明工作尚未放行，沿原代际和原调用复核原生正文，无需再读新页。[Codex 单页换代](testing.zh.md#agent-输入工作续办)仅限已协商的普通文本私信。单条沿用 4 KiB 的预览限制，完整接手材料上限为 128 KiB。原会话首轮只确认了完整一页、工作明确未放行且没有新的人类输入时，可手动换代，或在轮数到限时自动换代。另一种自动换代须先由绑定原调用的复用确认历史文件确实缺失、没有替代记录，并在启动进程前结清。

[设备](../builtin/agents/codex/recovery.go)核对原退出、账号、安装、配置、工作区、角色、工具和原页检查点。文件仍在时还须核对线程、历史摘要与正文。新线程使用独立 Call 接收同一 Work 的完整请求，放行前再次核对当前授权、暂停、停止与新增输入。旧设备和没有新证据的旧记录仍需原线程。历史损坏、不可读或无法核实原操作时保留证据，阻塞续办。发布结果未知时先按原消息 ID、作者、正文和回复目标核对 Room 记录。撤权后仅允许通过独立可信渠道核对原操作的退出证明。

新建普通文本线程同时注册独立的 Inbox 工具命名空间，以支持同一线程下次切换到主动读取。只有接收阶段可调用这些工具。已创建且没有注册依据的旧线程沿用原页面。主动读取时核对工具名、原生调用 ID、流参数与完整结果。直接交付时以只读权限注入正文。两者都在取消订阅后从隔离目录独立读取[原生会话记录](../builtin/agents/codex/injection.go)，再由 Room 确认消费。末页确认后再次检查账号、权限和原生证据，才允许工作。输入证明缺失时保留原调用，禁止换接收方式重投。工作一经放行，恢复只能核对原操作。已发布、进程已退出和设备已有退出回执需分别验证。

**长页限制。** 0.179.0 的原生记录可保留完整工具结果，而后续模型请求和重开会话后的请求都可能省略中间内容，包括用户撤回。Room 页上限不能用作工具输出的安全预算。转义膨胀的单条私信在首次读取和运行中追加时都已复现中段缺失。相同的五条消息在私信中可直接交付全文，在群聊中主动读取时可能缺失撤回。

**版本与恢复。** 新建成员会话沿用安装和账号预检，不固定 CLI 版本。首次处理真实页面时验证注入、取消订阅和历史读取能力，不额外启动探测回合。每页都核对文件头中的线程和 CLI 版本是否匹配本代际，再验证原调用和完整正文。格式无法识别或证明不完整时不确认该页。恢复已有会话仍核对原 CLI、配套程序的摘要和版本。安装变化后需恢复原安装，或在旧操作结清后显式新建会话。

### Claude Code 文本成员

[设备适配器](../builtin/agents/claude/)通过命名实例提供文本私信与房间成员。[配置](installation.zh.md#配置-claude-code-文本成员)和凭据留在 Worker。直接交付时接收进程仅连接本机固定回执端点，禁用工具。主动读取时接收进程只挂载 Inbox MCP，核对原生工具调用、参数与完整结果。进程退出后，从原生 JSONL 检查会话、版本、目录、父链、消息 UUID 和各页完整正文，再请 Room 确认原 Call。末页确认后重新核对授权，另起进程恢复同一会话。转发工作请求到 OpenCSG 前检查实际请求中的模型、工具、各页正文与当前授权。

2.1.132 的主动读取可能在实时事件中回显完整结果，原生主链却只留下长正文的文件引用。转义膨胀的单条私信、运行中追加及群聊多条同页均已复现。缺少完整页时保持待确认，不能据此开始或继续工作。

工作进程只挂载成员 MCP。每次调用对应当前工作消息之后唯一匹配的原生 `tool_use`。公开发言依赖 Room 的 `send` 回执。模型末尾文本保留在设备上。常规成员没有仓库、协作工具、平台写入或通知入口。未结清操作沿原设备、实例、成员、代际和请求摘要核对。

**[运行中输入](../builtin/agents/claude/work.go)。** Claude Code 2.1.132 普通文本私信在双方协商后，可在历史查询返回或发送被拒时发现一条新的用户消息。Worker 在本地结束当前工作步骤，等进程和工具回调退出，在同一原生会话另起受限 Inbox 进程。提醒只有流和位置。完成 `inbox_read`、核对原生调用和完整结果、按追加页 Call 确认并重查授权后才继续工作。全程共用一次 TeamX 执行、Work、设备名额和超时。无工具步骤、错过最后检查或接收进程正常结束但未读时，保留未读交给后续调度。发送前仍检查新输入。

**放行后中断。** 原工作已开始的事实保存在设备检查点中。追加页接收后、下一步骤放行前中断，按原调用核对接收。复用时，Claude 可能在未收到结果的 `send` 后生成合成消息。[历史校验](../builtin/agents/claude/history.go)只在保存的发送记录与本次续办材料之间识别该分支。是否已发布由 Room 核对，结果不明时阻塞。明确缺失原生历史时沿用同一 Work 的换代规则。

**确认后、放行前中断。** 默认在原线程重证原 Call 和正文。达到会话轮数上限时，等工作就绪再评估换代。若复用时设备明确核实原生 JSONL 缺失，且本次尝试在启动进程前已结清，也可在退避后自动换代。超时、断线、历史损坏、配置不符或缺少退出回执都不能触发这条接手路径。

接手限新线程首次收到并已完整确认的一页普通人类文本私信。主动读取和直接交付均可。换代准入和实际派发时，按原 Work 的全部位置核对 Room 回执、消息身份、顺序及正文摘要。多条消息不受四条预览限制，完整接手材料上限为 128 KiB。单条仍沿用 4 KiB 的准入条件。原回合、原页和两端退出回执必须证明工作尚未放行。原设备、实例、模型、角色及当前授权须匹配。自动换代还需双方协商支持复用时核对上次退出。只支持手动接手的旧设备保留原路径，旧记录不补推资格。

新会话用独立 Call 核验同一 Work 的已确认请求和进度，沿用本轮 History 入口，不重复消费。复用失败和新会话接手各计一次续办。重启和等待设备名额不重置次数。出现新的人类输入、缺少证据或已有未决结果时停止接手。

同机混合房间的验证范围包括设备名额、确认和退出回执丢失后的恢复。跨机配对、安装升级、长时间断线和真实平台调用需要另行验证。独立配置目录和禁用原生工具也不能证明操作系统级隔离。

## 准备 DSH 与配置

[internal/agent/dsh](../internal/agent/dsh/) 管理一个本地 DSH 进程、一个 ACP v1 Session 和独占状态目录，不依赖 Room，也不内置回合队列。[Room 薄适配](../internal/room/dsh.go)负责角色、当前工具身份、懒启动、恢复选择及私有活动展示。

用户先完整安装经验证版本的 DSH，再将其可执行程序路径填入 TeamX；DSH 的 Node、依赖包、profile 模板和运行时资源须完整保留，无需安装 DSH 源码仓库。还需模型网络和凭据，以及受支持的进程观察能力。当前进程治理支持 macOS/Linux。组件不安装或升级 DSH，调用方负责选择并验证实际安装版本。

在服务配置（默认 `~/.teamx/config.toml`，项目内使用 `.teamx/config.toml`）中配置 DSH 安装，格式见[示例](../.teamx/config.example.toml)。模型在「设置 → 模型」维护，团队成员仅保存默认／固定选择，变更生效与旧配置恢复见[模型变更与迁移](reference/model-delivery.zh.md)，成员配置见[团队配置](../.teamx/teams/README.md)：

| 字段 | 含义 |
| --- | --- |
| `runtime.dsh.binary_path` | 已安装的 `dsh` 可执行程序绝对路径，可用 `command -v dsh` 查找 |
| `runtime.dsh.binary_args` | 可选；普通 DSH 安装省略。开发时用 Node 启动才需要填写 CLI JS 的绝对路径 |
| `runtime.dsh.artifact` | 可省略；高级用法可标注构建来源和版本，显式提供时两个字段均须填写 |
| `models` | 网页验证后保存的集中列表和默认引用；不包含密钥值 |

组件追加 ACP profile 参数，启动不经过 shell，不展开 `~`、变量或命令。工作目录需存在；配置中的路径须指向本机安装。非模型服务环境仍由 `config.toml` 的 `[env]` 补充未设置变量，不自动加载 `.env`。模型密钥存入私有托管目录，按 Session 绑定注入，无需用户填写变量名或 export。旧自定义变量仅由一次迁移与旧 Session 恢复解释。

本地基于源码构建也可以模拟用户安装，但构建后还需将完整运行时部署到独立目录。仅指向仓库内的 `lib/bin.js`、使用 `pnpm link`，或复制一个 JS 文件，都不能验证脱离仓库运行。联网环境可在 DSH 仓库构建后部署 CLI：

```sh
pnpm install --frozen-lockfile
pnpm run build
pnpm --filter @deepseek-ai/dsh deploy --legacy --prod \
  --config.allow-unused-patches=true /absolute/path/dsh-install
/absolute/path/dsh-install/lib/bin.js --version
```

部署后的 `lib/bin.js` 本身是带 Node shebang 的可执行入口，可以作为 `binary_path`，也可以通过安装目录的 `dsh` 启动器调用；服务的 `PATH` 须包含兼容的 Node。安装验证应从独立工作目录执行，确认依赖链接均落在安装目录内，并验证 ACP 建会话、关闭与恢复。npm 发布验证还需使用实际 tarball 在新目录安装，上述本地部署不能代替发布包验收。

仓库中的团队模板不包含本机路径，使用全局默认 runtime。普通安装的 `runtime.dsh` 只需 `binary_path`：

```json
{
  "binary_path": "/absolute/path/to/dsh"
}
```

省略 `artifact` 时，TeamX 用相同启动入口执行 `--version` 自动读取安装版本，并从 ACP `initialize.agentInfo` 读取运行时身份。当前 DSH 的 ACP 版本属于适配层，与 CLI 安装版本不同，因此两者分别核对。这些信息与可执行文件摘要、启动参数及配置一起记录在私有 Session 的 `backend.json`。恢复时先核对本地配置和正常关闭证据，再于发送 `session/resume` 前核对安装版本及 ACP 运行时身份；不匹配即停止，不自动新建或重放。显式 `artifact` 标注仍可用于固定构建，由调用方保证实际产物匹配，TeamX 继续核对标注、可执行文件摘要及 ACP 身份。DSH 安装和角色继续沿用既有归属；模型通过集中列表在线应用，当前执行结束后才切换 Backend，Session 保留自己的实际快照。

Linux SRT 部署在服务启动时完整校验共享依赖并验证宿主沙箱能力，同一服务进程中的空间和 Agent 复用结果；升级后保留的旧运行时在首次空间激活前分别验证一次。运行时文件、目录及其父目录必须对服务账号不可写且不由该账号拥有，以防通过修改权限或替换目录绕过已验证内容。发布程序、宿主辅助程序及系统库的更新应停服进行，重启后重新校验。

受管格式 2 将固定程序和宿主库分开记录。仅库内容更新，而物理 release、固定程序／supervisor、发行版／glibc 基线、库物理路径集合及有效权限保持一致时，会话按原关闭证据恢复原 ID／generation；完整摘要记录当前库内容，兼容摘要用于统一核验。新 generation 从当前进程已核验的模型执行投影取得身份，不重新调用模型。当前代码不再转换旧受管描述、加载旧摘要映射或自动补齐旧收据；未迁移身份需要通过保留的过渡版本在隔离原路径环境维护。已准备收据保留原 probe 事实，并继续核验其与执行投影的固定关联。

历史完整启动前身份失败仍在当前检查、原关闭／pending 授权、调度意图与动作结果均通过后继续原目标，不轮换或重放旧 prompt。这属于恢复安全边界，不依赖旧身份映射；pending 只表示尚未首次创建会话。自定义配置继续严格固定依赖。恢复旧备份前按内容拒绝未迁移可执行引用，操作说明见[Linux 部署说明](linux-deployment.zh.md)。新字段可能被旧版本严格解析拒绝，回滚须使用支持这些字段的版本或一致备份；数据备份不会还原宿主库。

已配置的 DSH 启动入口会在服务启动时预先查询 CLI 版本；旧运行时在空间激活时查询。仅位于已验证依赖中的启动入口复用成功的版本结果，失败及未结清的查询不缓存。每个 Session 仍独立初始化沙箱、完成 ACP 握手，并检查空间身份、目录、端点及恢复兼容性；原生 DSH 保持原有检查方式。

`deepseek-messages` 使用 DSH 的 DeepSeek Messages 适配；`openai-completions` 需要模型基础地址。模型选择核对 ACP 实际提供的配置及回执，不静默换模型。API 和字段定义见 [options.go](../internal/agent/dsh/options.go)，用户配置统一参照[团队模板](../.teamx/teams/README.md)。

兼容网关拒绝 `developer` 消息角色时，在模型表单的「高级设置 → 接口兼容性」选择「不支持 developer（使用 system）」。三态分别为适配器默认、显式 false、显式 true，仅适用于 `openai-completions`。它独立于推理强度，不关闭推理，也不清除 DeepSeek 的 `thinkingFormat`。验证使用所选值，通过后相关成员在当前回合结束后切换；不直接修改旧 Session 的配置或指纹。

模型条目的 `input_modalities` 可选，缺省保持文本流程。显式值只接受不重复的 `text`、`image`，且须包含 `text`；图片仅支持 `openai-completions`。例如已确认部署支持图片的模型可设 `input_modalities = ["text", "image"]`。该字段由成员的默认／固定引用解析到各自的 Session 运行快照，生成配置仅在精确模型条目声明 `input`，不扩大整个网关的能力。TeamX 在 ACP `initialize` 前写入模型配置；显式启用图片而握手未返回 `promptCapabilities.image = true` 时，建会话失败，不降级为文本。未设置该字段的原有配置与恢复指纹不变；改变模型或模态仍须使用受控 Session 生命周期，不修改旧恢复证据强行续接。

Room 图片继续在当前固定回合范围内只读准备；Inbox 改由正式 HTTP MCP `inbox_read` 返回保存正文、业务引用与标准图片块，不再通过 prompt 前预览供给。成员自动配置 `teamx` MCP，默认读取带图；纯文本模型及缺图逐项说明。每轮预算仍为扫描 25 条通知、4 张图片、单图 2 MiB、原图累计 4 MiB、单图 16777216 像素、准备时间 30 秒，分页和重试不刷新预算，完整 MCP 响应另限 8 MiB。图片进入 DSH 后通过其既有附件机制保存，不能理解为全程不落盘。MCP 完整输出后确认输入消费，后续业务失败不回退。默认切换、有限停滞恢复与显式 CLI 回退见[收件箱说明](inbox.zh.md)。验证 MCP 时还要检查实际工具调用、完整返回和消费确认。

真实验收使用实际安装的 DSH，并在私有报告中记录启动路径、参数、CLI 版本及启动程序摘要。Session 的 `backend.json` 另行记录 ACP 运行时身份和恢复所需配置。更换安装产物后需重新验证能力。

## Session 契约

`Open` 只接受新状态目录，完成 ACP 握手、建会话、模型配置和后端引用提交。`Resume` 只恢复满足条件的原 Session。`Run` 保留文本包装入口；`RunPrompt` 接受有序的 `[]dsh.ContentBlock` 文本／图片块，图片 `Data` 是原始字节，由组件转为 ACP base64。`SupportsImages` 同时检查显式模型声明与握手能力。每次执行一个回合，并发调用返回 busy。`Close` 停止接纳、取消并结清资源，可重复等待。

组件累计文本输入默认最多 1 MiB、原始图片累计最多 4 MiB，二者独立计量且可收紧。图片接受 PNG、JPEG、GIF、WebP，校验非空数据、MIME 和实际文件签名；不接受 URL。完整 JSON-RPC 帧在 base64 扩展及文本转义后检查，最多 8 MiB，包含 Session 和请求标识。输入校验或帧超限发生于发送前，不禁用健康会话；组件拒绝整次无效输入，不自动裁图或重放。Room 负责下载、像素检查、每图和每轮预算及确定性裁减。

单回合默认上限为 15 分钟，按模型与工具执行的总耗时计算。服务通过 `server.dsh_turn_timeout = "30m"` 或 `--dsh-turn-timeout 30m` 调整，重启后同时适用于已有房间和新房间；它不进入角色与模型的恢复指纹。手动取消立即发出取消请求，后续协议和进程结清仍使用独立期限。

用户点击 Stop 只停止当前执行，保留成员启用状态；先持久化用户停止意图，再发送取消请求。确认执行结清后，Room 记录“用户已停止当前执行”事件；停止结果无法确认时记录“用户要求停止当前执行（结果未确认）”。共享 Room 会注明成员名称；该事件不成为待处理输入、不唤醒 Agent，但在普通 Room 预览和历史中可见。停止结果在事件发布前持久保存，发布中断后按同一身份和结果补投，不重复生成；服务中断后只有停止意图而缺少结果时，按“结果未确认”记录。底部执行提示在取消期间显示“正在停止…”，确认结清后收起；停止未确认时保留反馈供用户核查。用户停止的回合不自动恢复，后续新输入仍可处理；其他取消可经过现有结清、动作结果和协作意图检查自动恢复。旧记录不补填停止来源，也不增加专门的停止事件上下文注入或消息／通知关联。

只有匹配当前 prompt ID 的完整终态才结束回合。`end_turn` 表示模型正常结束，不证明业务目标成功；预算耗尽、拒绝、取消和协议失败分别记录，不自动续跑。普通文本和诊断保持私有，向 Room 发言必须显式调用 CLI。

ACP 持续读循环不执行策略回调；写入串行且有期限，反向请求 worker 有界。额外权限请求默认取消；自定义策略只能选择此次原始选项，并须遵守 context。凭据在公开错误与诊断中脱敏，DSH 自身历史仍属于私有数据。

## Session 额度与等待

成员需要打开 Session 时，先申请服务、用户和 Space 共享的额度，再扣减回合预算并绑定输入。任一额度已满，成员会归还执行槽，保留未读输入和原工作进度。成员活动页显示命中的限制和当前用量。相应额度释放后，调度器重新检查成员启用状态、权限和待处理输入。暂停成员不会自动启用。

已有 Session 可以继续处理新回合。只有申请额度受阻时，TeamX 才会尝试回收同一用户、同一 Space 内空闲最久的普通本地 DSH 助手。每次只选一个候选，由所属成员复核输入、工作进度、外部操作和 Session 身份。协作 Lead、Worker、Codex、启用电脑操作的成员及未接入统一输入的旧房间不参与回收。没有安全候选时继续等待。

候选成员完成检查后会再次核对是否空闲。等待者暂停、退出或额度已释放时，尚未开始的回收会取消。关闭期间收到的消息保留到结清后再调度，原执行及关联资源结清后才释放额度。

关闭前，成员将原 Session 的恢复要求写入调度记录，服务重启后仍保留。新消息到达时按原 Session 恢复，保留上下文和回合计数。关闭证据不完整或恢复失败时暂停并显示错误，避免自动改用空白会话。已经达到正常轮换阈值的成员仍遵循原轮换规则。

排查时可按日志中的 `room` 和 `member` 关联事件。`waiting for Session capacity` 记录额度范围和用量，`Session capacity acquired` 记录成功取得额度前的总等待时间。`idle Session nominated`、`idle Session skipped` 和 `idle Session close` 分别记录候选的空闲时间、跳过原因和关闭结果。`reclaimed Session resume` 记录恢复是否成功及耗时。

旧版本可能在首轮因额度不足而留下失败记录。只有首次申请被明确拒绝、原工作和调度记录一致、尚未交付输入且没有后端执行痕迹时，才允许沿用原工作继续。保留原失败回合和已用预算。证据不全或结清结果未知时仍需核对。

## 取消、关闭与资源归属

```mermaid
flowchart LR
  R[运行回合] --> C[发送取消]
  C --> T[等待协议终态]
  T --> W[确认工具及 worker 退出]
  W --> F[释放名额或关闭 Session]
```

取消调用返回或进程退出请求发出，都不足以释放责任。组件需确认协议读取、worker、已观察工具及归属进程树结清；不能按裸 PID 杀进程或让新 Session 与不明旧执行重叠。

协议 EOF、部分写入、未知响应、超限或不可信终态会停用会话并报告结果可能不确定，不重放 prompt。关闭超时后后台仍持有清理责任与目录锁，后续可再次等待。服务 Ctrl-C / SIGTERM 先停止新接纳并冻结所有 Room 的调度，再在统一期限内并行结清各房间管理操作、成员、工具、通知查询和存储；一个失败不跳过其他房间。失败按完整房间身份记录，未结清继续保留运行归属和根目录锁，不能把超时当作正常退出。

## 正常恢复与显式轮换

| 动作 | 前提与结果 |
| --- | --- |
| 原 Session 恢复 | 有可靠正常关闭证据；产物、角色、模型、工作区及落盘配置匹配；DSH 支持 resume；保持原 SessionID 与私有记忆 |
| 显式轮换 | 确认旧执行全部停止后切换持久代际；新 Session 懒创建，旧目录保留；私有上下文不迁移 |
| 重新开始讨论 | 全队结清和轮换后清空公共历史；工作文件及预算保留 |

受管服务按各房间的持久协作意图恢复，界面是否查看不参与判断；已全部暂停且已结清的房间按需打开。重复打开健康实例不更换 Session 或续额。恢复时更新当前 CLI 身份；恢复失败不静默新建。遗留 running 回合记为 interrupted 并暂停，正常恢复资格不意味着自动重放旧回合。失败会话可在执行结清后显式重置，但结清证明不等于原会话正常恢复许可。

手动轮换由服务生命周期准入统一协调，先冻结执行受理并取消／等待平台调用，再确认旧资源结清。`rotation.json` 保存固定操作 ID、from/to、`base_used` 和 `prepared → old_closed → completed` 阶段；`collaboration.json` 同次保存代际与起始计数。文件逐个原子替换，启动按已确认阶段对账，不重新分配目标。完成后按最新协作意图等待正常输入，用户暂停始终有效。查询／继续命令见[运行手册](../internal/room/README.zh.md#回合预算与轮换)。

新建或正常恢复 Session 后，首个普通业务回合会提供只读恢复材料，包括本轮固定快照内最近最多 20 条 Room 消息、最多 25 项未完成事项摘要，以及已保存未知动作的数量和查询入口。总计最多 32 KiB，并受现有提示文本／帧限制；预算不足会整项省略并说明未覆盖范围，可选 Room 预览超时会降级，必要业务记录损坏或身份不符则阻断回合。准备过程不确认已读、不消费 Inbox、不关联回答、不推进事项，也不调用远端解析。模型仍须按需查回原通知、回答和动作回执；已确认动作不重复执行，未知结果必须核实。重要进度应写入现有事项或 Workspace 任务文件，旧私有思路不保证恢复。首次供给仅在提示执行成功后完成；失败不自动重试，正常重启可重新供给。

[同一 Work 续办](inbox.zh.md#回看保留历史与-session-恢复)时，DSH 使用该 Work 的已确认输入、当前 History 入口和相关业务进度，替代通用恢复材料。新会话的请求预览覆盖历次执行已确认的人类消息，包括后续更正，仍受条数与字节限制。未读的人类输入要从 Inbox 正式读取。旧执行已退出且业务结果可核对时，符合原换代条件的工作可以由新会话接手。已成功操作不重复，未登记写入需在原目标核对。

DSH 成员的累计受理次数在单房间与受管模式都持久保存，Room／Inbox 共用；失败和取消计数，未受理撤销。使用 `server.session_max_turns`／`--session-max-turns` 设置每会话阈值，默认 16，必须大于 0。达到阈值后只在下一批正常输入前自动轮换，不因累计次数暂停或要求人工续额；没有输入便休眠。受管房间保存创建时阈值，服务默认值只影响新房间，单房间使用启动配置。旧配置名称明确报错；既有房间加载时按版本一次转换，未知旧基线要求先换代，保留累计次数和最新暂停意图。不满足自动恢复条件时，保留原工作和阻塞原因。

状态目录含锁、启动记录、`backend.json`、独立 DSH home/agents 及私有历史；Room 在 `session.json` 引用具体代际。`settled.json` 可独立证明旧进程已退出，供显式重置或自动换代核对，在再次启动前消费，不授予原会话恢复权。

macOS 上，默认本地执行器在发布会话引用时记录设备标识摘要和本次系统启动标识。异常关机后，只有取得目录锁、核实同一设备且系统启动标识已变化，才能据此确认旧本地进程已退出。该证明仅用于重置检查，原会话仍须正常关闭才能续接。缺少标识的旧记录、自定义执行器和其他系统沿用原检查。外部动作结果、远程资源和协作租约仍分别核对。

当前不支持宿主崩溃后的自动进程接管、私有记忆自动摘要迁移或按上下文用量轮换。命令见[运行手册](../internal/room/README.zh.md#回合预算与轮换)。

## 真实验收

真实测试默认跳过。设置 `TEAMX_DSH_BINARY_PATH` 为已安装的 DSH 启动程序路径；省略时从测试进程的 `PATH` 查找 `dsh`。普通安装不需要额外参数；用 Node 启动时，将 `TEAMX_DSH_BINARY_PATH` 设为 Node 路径，并用 JSON 字符串数组 `TEAMX_DSH_BINARY_ARGS` 提供 CLI JS 的绝对路径，参数直接传给进程，不经 shell：

```sh
export TEAMX_DSH_BINARY_PATH=/absolute/path/to/dsh
# Node 启动方式：
# export TEAMX_DSH_BINARY_PATH=/absolute/path/to/node
# export TEAMX_DSH_BINARY_ARGS='["/absolute/path/to/dsh/lib/bin.js"]'
```

再设置 `MODEL_BASE_URL`、`MODEL_ID`、`TEAMX_DSH_API_KEY_ENV` 及该变量指定的模型密钥。也可用 `TEAMX_DSH_ENV_FILE` 显式读取凭据，此时通过 `PATH` 中的 Node 解析 dotenv；直接提供密钥时不需要这个解析步骤。测试按实际安装产物记录证据，Session 自动识别 CLI 版本及 ACP 身份，并继续核对原会话恢复条件。生产服务仍不自动读取 `.env`。输出与失败处理要求见[验证说明](../internal/room/README.zh.md#验证入口)。

选择下表一项，将开关置为 1，并设置尚不存在的绝对 `TEAMX_DSH_OUTPUT`：

```sh
TEAMX_DSH_REAL=1 TEAMX_DSH_OUTPUT=/absolute/new-session-evidence \
  go test -tags=e2e ./internal/agent/dsh -run '^TestRealDSHSession$' -count=1 -v -timeout 10m
```

| 开关 | 测试入口 | 范围 |
| --- | --- | --- |
| `TEAMX_DSH_REAL` | `internal/agent/dsh: TestRealDSHSession` | Session 角色、记忆、工具、取消与关闭 |
| `TEAMX_DSH_IMAGE_REAL` | `internal/agent/dsh: TestRealDSHImage` | I1 独立图片的随机数字短码与布局识别、正常关闭；另设 `TEAMX_DSH_IMAGE_RESUME=1` 可附加恢复后读图检查 |
| `TEAMX_GITLAB_IMAGE_REAL` | `internal/room: TestRealGitLabImageMaterials`（`-tags e2e`） | 真实私有 GitLab 图片的 Room／Inbox 材料与纯文本降级；另设 `TEAMX_GITLAB_IMAGE_MODEL=1` 验证真实模型，详见[手册](gitlab-image-acceptance.zh.md) |
| `TEAMX_ROTATION_REAL` | `internal/room: TestAutomaticRotationReal`（`-tags e2e`） | 小阈值跨两次自动轮换、正常重启计数；设置 `TEAMX_ROTATION_BROWSER=1`，出现 browser-ready.json 后从仓库根目录运行 `node internal/room/testdata/session_auto_rotation_browser.cjs ABS_OUTPUT`（需已安装 Playwright／Chromium） |
| `TEAMX_GITLAB_IMAGE_COVERAGE` | `internal/room: TestRealGitLabImageCoverage`（`-tags e2e`） | 两图、缺图、截断及预算的真实下载；不涉及模型 |
| `TEAMX_GITLAB_IMAGE_BROWSER` | `internal/room: TestRealGitLabImagePreview`（`-tags e2e`） | 隔离页面和 Room／Inbox 图片地址；浏览器须另行核对并保存截图 |
| `TEAMX_DSH_ROOM_REAL` | `internal/room: TestRealDSHRoom` | 生产 CLI 单成员协作 |
| `TEAMX_DSH_COLLAB_REAL` | `internal/room: TestRealDSHCollaboration` | 多成员、失败隔离及原会话恢复 |
| `TEAMX_DSH_ROTATION_REAL` | `internal/room: TestRealDSHRotation` | 显式轮换及新旧 Session 隔离 |
| `TEAMX_DSH_SHUTDOWN_REAL` | `internal/room: TestRealDSHShutdownRecovery` | 工具运行时 Ctrl-C、进程结清及原 Session 恢复 |

受管房间使用 [TestRealDSHManagedRooms](../internal/room/activation_real_test.go)，传入 `-teamx-management-real-output ABS_NEW_DIR`、`-teamx-management-env-file ABS_ENV_FILE`、`-teamx-management-base-url MODEL_URL`。该入口覆盖双房间真实工具并行、后台公共消息、原 Session／预算保留、后续调度及全部房间退出结清。这些测试会调用真实模型，不在普通检查中启用。

图片入口使用同样的安装、网关、密钥和新输出目录变量，`MODEL_ID` 选择实际模型（I1 使用 `qwen3.8-flash`）。测试从随机数字生成纯像素 PNG，答案不进入 prompt，且要求模型不使用工具并准确返回短码和两处图形布局。报告记录安装摘要、精确路由、ACP 能力、图片数量／字节数和实际回答；不保存 base64 或凭据。该独立入口不访问 GitLab；Room／Inbox 图片链路使用上表的 GitLab 入口分别验收。I4 将此验收入口的模型输出预算调整为 8192，覆盖真实路由的思考与回答；短码识别仍严格核对，误读不会进入恢复检查。

模型角色兼容验收入口使用当前 TOML 的完整模型参数和 DSH 安装，在新隔离 Session 中发送一条无工具请求；loopback 观察器只记录实际消息角色、模型、推理参数和状态，并转发至原 HTTPS 网关，不记录认证头或 prompt。它不重置现有 Room，也不测试业务动作或图片识别：

```sh
TEAMX_DSH_COMPAT_REAL=1 \
TEAMX_DSH_COMPAT_CONFIG=/absolute/config.toml \
TEAMX_DSH_ENV_FILE=/absolute/private/.env \
TEAMX_DSH_OUTPUT=/absolute/new-compat-evidence \
go test -tags e2e ./internal/room -run '^TestRealDSHModelCompatibility$' -count=1 -v -timeout 5m
```

要求配置包含显式 `supports_developer_role = false` 及推理档位。检查实际请求有 `system`、没有 `developer`，原模型与 `reasoning_effort` 保留，真实 HTTP 200、正确回答、无工具调用及正常关闭；429 或其他故障保留失败报告，不自动重试。

2026-11-05 已用当前 `.teamx/config.toml` 的 `qwen3.8-flash`、`reasoning_effort = "low"`、`max_tokens = 32768`、图片模态及 `compat.supports_developer_role = false` 完成该入口。使用配置中的本地 Node／DSH JS 安装，单次真实请求的角色为 `system,user,user,user`，无 `developer`，推理参数保持 `low`，网关返回 HTTP 200，模型精确回答 `TEAMX_COMPAT_OK`，无工具调用、正常终态与关闭。报告保留在本机私有 `.local/developer-role-compat-real-01/report.json`。这验证角色兼容，不替代图片像素识别或旧失败 Room 的恢复验收。

## 轮换与时间验证

这些入口使用真实 DSH／模型，只操作隔离数据；输出目录必须是尚不存在的绝对路径，凭据沿用环境、配置 `[env]` 或显式的 `TEAMX_DSH_ENV_FILE`。从仓库根目录选择一个场景运行，不使用现有业务目录。

| 场景 | 测试名（`internal/room`，`-tags=e2e`） | 必需开关及配置 |
| --- | --- | --- |
| 接手材料与正常恢复 | `TestDSHRecoveryContextReal` | `TEAMX_RECOVERY_DSH_REAL=1`、`TEAMX_RECOVERY_CONFIG`、`TEAMX_DSH_OUTPUT`；平台动作使用本地 contract 接收器 |
| 自动轮换 | `TestAutomaticRotationReal` | `TEAMX_ROTATION_REAL=1`、`TEAMX_ROTATION_CONFIG`、`TEAMX_DSH_OUTPUT`；可另设 `TEAMX_ROTATION_BROWSER=1` |
| 时间换算与恢复 | `TestDSHTimeRealModel` | `TEAMX_TIME_DSH_REAL=1`、`TEAMX_TIME_CONFIG`、`TEAMX_DSH_OUTPUT` |

配置路径均使用绝对路径。例如：

```sh
TEAMX_TIME_DSH_REAL=1 TEAMX_TIME_CONFIG="$PWD/.teamx/config.toml" \
TEAMX_DSH_ENV_FILE="$PWD/.env" TEAMX_DSH_OUTPUT=/absolute/new-time-evidence \
go test -tags=e2e ./internal/room -run '^TestDSHTimeRealModel$' -count=1 -timeout=8m -v
```

已有真实验证覆盖手动轮换后的接手、自动轮换跨两个阈值周期、正常服务重启，以及实际浏览器的发送与暂停。时间样本覆盖时区切换、明确偏移、无时区材料和同 Session 正常恢复；样本正确不保证模型每次换算都正确。修改时区只在下一正常回合提供新约定，不主动启动模型。

按上下文用量轮换、宿主崩溃接管、失败自动重试及费用预算仍未交付。文件锁只能协调遵守相同协议的写入者；外部编辑器在最终检查与替换之间写入时仍可能被覆盖。相关实现边界和回归须继续保留，不能用正常重启或受控时间样本替代这些验证。

## 私信定时任务

日历支持一次性、每天和每周指定星期的任务。每条私信独立保存安排和执行记录，即使使用同名 Agent 或同一角色也互不合并。公共调度器与会话 CalendarActor 负责到期、恢复及可靠投递，执行继续经过既有 Agent 回合；Member 的暂停、输入结清、Session 和关停门禁都保持生效。

Agent 使用 `calendar_update` 创建或修改安排；服务固定保存实际时区、日期筛选和漏跑策略。已有任务修改携带原版本，只替换明确提供的业务字段。`calendar_list` 默认包含待完善、暂停和远期任务；`calendar_get` 按需读取历史、冻结定义和报告正文。领取本次执行使用 `calendar_claim`，`calendar_finish` 是报告的唯一公开发布入口；普通模型输出不代表公开报告。`publishing` 表示服务继续发布原报告，无需另发或持续轮询，终态以公开消息回执核验。

重复规则按固定时区的本地日期推进，省略开始日期时从提交后的首个有效候选开始。修改显示时区不会移动已有任务；重复规则遇到 DST 空缺跳过、重复时刻只取第一次。日期筛选区分每天、周一至周五、中国大陆法定工作日（含补班）；离线年度数据覆盖不足时阻塞，不按星期兜底。跳过单次使用规则时区的 `local_date`，不顺延。

切换私信或关闭浏览器不影响后台处理。正常重启服务会恢复所有已有日历，不依赖页面选中了哪条私信，也不自动启用已暂停的 Agent 或任务。停机或休眠后仅补最近一次且到期不超过一小时的执行，较早周期保存漏跑范围；暂停恢复不补暂停期间的安排。单次完成不会结束整个重复任务，失败和未知结果不会自动重做；取消只作用于原领取回合。

周视图、手机按日列表和任务管理读取已提交投影，实际执行覆盖同身份预览，范围分页完整读取后展示。保存后使用既有 SSE 更新，编辑草稿不会被后台刷新覆盖。Agent 保存任务后可用 `[查看日历](#calendar/task/<task_id>)` 链接真实回执中的任务；链接只打开当前私信安排。任务操作方法见[会话指南](conversations.zh.md#私信日历与定时任务)。
