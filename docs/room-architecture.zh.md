# Room 架构

Room 保存共享事实，成员保存私有执行状态。成员通过 `Room → MemberAgent → Backend / Session` 执行，具体后端见 [Agent 运行时](agent-runtime.zh.md)，Actorx 提供 Actor、请求及生命周期基础；`cmd/teamx` 是 CLI 入口。

任务协作复用这条执行链；Lead／worker、依赖派发、代码交付及执行责任的完整流程见 [Collaboration 架构与流程](collaboration-architecture.zh.md)。

## 模块与身份

| 层 | 主要职责 | 代码入口 |
| --- | --- | --- |
| 管理目录 | 团队创建、房间索引、独立实例的打开、恢复、删除及配置操作 | [management.go](../internal/room/management.go)、[runtimes.go](../internal/room/runtimes.go) |
| Room Actor | 消息序号、成员关系、读取页、游标及通知元数据 | [room.go](../internal/room/room.go) |
| 共享 Inbox Actor | 共享项目正文、冻结接收集合、Grant、持久页保护与回收 | [shared_inbox.go](../internal/room/shared_inbox.go) |
| 成员输入 Actor | 私有 Inbox 正文、按流消费、执行额度、正式页及维护；发布轻量状态 | [member_input.go](../internal/room/member_input.go) |
| 成员 Actor | 合并通知、申请名额、调用 Session、记录累计次数与会话基线 | [member.go](../internal/room/member.go) |
| 调度 Actor | 按串行／并发模式授予名额、申请去重、撤销与结清 | [app/agents/turn_scheduler.go](../internal/app/agents/turn_scheduler.go) |
| HTTP / CLI | 校验调用身份，提供用户与 Agent 的读写入口 | [service.go](../internal/room/service.go)、[cli.go](../internal/room/cli.go) |

持久身份定义在 [identity](../internal/identity/identity.go)，是 RoomID + RoomInstance、AgentID + MembershipID；ServiceEpoch 在重新组装服务时变化。操作者预览不消费成员未读；Agent 工具绑定完整成员身份，不能自行切房或管理成员。这是可信本机协议，不是多租户认证系统。

## 私信与默认实例

`is_direct` 是创建时固定的会话属性，贯通创建选择、冻结配置、快照和目录，不加入 Room／成员身份。普通 Room 通过 `team_id` 创建，私信通过内置 `agent_role_id` 创建；二者互斥，运行时不从成员数量推断类型。旧文件缺字段按普通 Room 读取，不扫描迁移。

私信必须恰好一个 Agent，不能添加第二个、移除或替换唯一成员；加载与恢复同时核对目录、配置、快照类型及冻结成员身份，矛盾或零成员状态明确报错。角色、模型、Membership 和工作目录在创建时冻结，相同创建 ID 的重试保留原选择及身份。

默认助理的创建预留与 `rooms.json` 中的 `default_assistant` 记录在同一次提交关联，再复用普通私信初始化。首次启用意图先于 ready 保存；完成后的恢复遵守原暂停、失败与 Session 规则，不以名字查找、接管同名私信或重复创建替代实例。

默认实例按完整 RoomIdentity 禁止删除。旧版本的 deleting／deleted 记录仍可读取，未结清删除仅显式继续；恢复已删除实例时先核对原引用并保存 pending 意图，再创建全新独立身份。提交不确定时遵守 Store 写入锁定，不能换请求或身份绕过。操作入口见[会话接口参考](reference/conversations.zh.md#管理接口)。

## 消息与读取

消息按单调 Seq 提交，发送以完整发送身份和 ClientMessageID 去重。相同 ID、相同内容返回原结果，内容不同则冲突。发送响应丢失后应核对历史，保留原 ID、身份和内容。

受管 Agent 从回合目录或 `inbox_list` 选择逻辑流，再用 `inbox_read` 读取 Room 或保存的平台通知；工具只接受 stream_ref 和可选 limit，执行身份由服务绑定。Room 公共正文与成员消费独立，平台按成员、分区及逻辑流推进；跨流读取不互相确认。

MemberInputActor 固定页和预算，持久保存准备结果及输出交接。HTTP／stdout 写出后仍等待匹配的持久 Session 结果证明；平台检查点和同页证明提交后才结清，Room 页通过 Room Actor 的原生 ConfirmInput 保存唯一游标和证明，再由成员协调器结清。目录、历史预览和人类阅读统计均不消费 Agent 输入。正常入口与参数见 [Agent 收件箱](inbox.zh.md)。

Room 原生页及管理 CLI 保留固定快照、每页最多 100 条／1MiB、临时读取证明及过期检查。统一工具中 Room 默认页为 20 条；成员的正式范围和结果另有持久协调证据。读取期间新增消息留待后续输入。自己的发言不增加自己的未读，新成员不把加入前历史算作未读。

Room 通过有界通知批次发送未读数量、版本等元数据，失败可重试；消息提交成功与通知成功分别处理。成员校验身份和版本并合并通知，不累加重复数量。同批未读不会在成员沉默后反复触发回合。

## 回合、名额与轮换

调度模式在创建房间时冻结：默认 `serial` 在整个 Room 同时授予一个执行名额；`parallel` 允许不同成员同时执行，每个成员仍最多持有一个名额，Room／Inbox 输入共用该限制。已有房间不随团队模板改变模式，配置方法见[团队配置](../.teamx/teams/README.md)。

串行模式按有效申请到达顺序授予名额，不按角色固定顺序。等待者继续处理通知和控制消息，`waiting=true`、`active=false`，不增加受理次数；获名额后再次核对成员资格和最新输入。当前持有者结清后，有新输入则重新排队。

名额覆盖懒打开 Session、整个模型回合、工具和取消结清。暂停、移除、轮换会撤销排队申请；取消未结清时仍保持 active 并持有名额。服务退出先停止授予，再结清成员和调度器。队列不持久化。

DSH 默认每会话受理 16 回合，由 `server.session_max_turns`／`--session-max-turns` 设置，受管房间保存创建时阈值。Room／Inbox 共用累计 Used，失败和取消计数，任务未受理不计数；会话次数由 Used 与 SessionStartUsed 的差值推导。达到阈值后只在下一批正常输入前请求服务协调器换代，不申请模型执行名额，不要求人工续额；无输入不轮换，用户暂停始终有效。

自动与手动轮换共用生命周期准入及三阶段持久协议，实际换代同步更新会话基线，累计次数不清零。旧配置与调度快照按版本可靠转换；未知旧基线保持为空，在新输入前先轮换，损坏状态阻断执行。失败、取消、未结清和提交不确定仍受原异常恢复约束。金额、上下文容量及公共发言条数不由会话回合阈值控制。

## 中断工作续办

[成员调度](../internal/room/work_continuation_scheduling.go)分别判断输入是否已交付、工作是否已结束、原执行是否已退出。例如，成员确认最后一页后遇到模型故障，输入游标已经推进，原工作仍可触发调度。每名接入统一输入的成员最多有一份待续办工作。`WorkID` 跨回合和 Session 代际保持不变，每次尝试有自己的执行身份。

- **调度待续办工作**时，成员优先检查原工作，即使没有新未读也可申请正常执行名额。续办沿用已确认的页和保留的上下文，不回退游标，不制造新消息。
- **恢复执行**前，核对成员启用意愿、原回合、输入交付证明、后端结清及外部动作结果。凭据或授权变化仍由原业务模块核验。结果未知时保留原操作供核对，不自动重放调用。
- **结束工作**时，正常完成或明确拒绝以已保存的回合终态为准。暂停保留工作。空闲时停止须匹配 `WorkID` 和观察到的版本，等待原执行和输入交接结清。迟到的停止请求不能取消后续工作。

[远程文本成员](agent-runtime.zh.md#普通文本成员的输入)在交接前按本轮事实确定交付方式。已交接的页绑定原 Call、正文和接收方式，确认应答丢失时只核对原页。设备断线、能力消失或证明不完整时，保留原操作，禁止改用另一方式重发。选流中断还需核对订阅、账号、原 Work 的读取范围及已确认页。遇到新的人类更正要先正式读取，旧回复目标不再有效。未确认退出时不归还执行名额。

Work 只从已结清且具备所需回执的页提取证据。来源的同页证明确认游标已经提交，可用于结清原页。工作能否脱离原线程续办，还取决于具体实例支持的能力和原操作的退出依据。工作开始后收到的追加页即使已经确认，也不能沿首次放行前的路径重派。

远程成员确认末页后，如果服务中断丢失了回合终态，单凭设备退出和已读位置无法判断工作是否放行，调度器会阻止重派。已明确记录放行前退出时，[Claude Code 和 Codex 私信](agent-runtime.zh.md#普通文本成员的输入)优先复用原线程。首次放行前的单页换代限双方已协商、原会话首轮已完整确认一页的普通文本私信。轮数到限或设备证实复用时缺少原生历史，调度器才会为符合条件的工作自动轮换。轮换前和派发前都要核对接手条件。原设备与服务端分别核对上次操作、请求摘要及具体退出原因，再替换各自的退出记录。

工作已放行时，[普通文本私信的中断续办](../internal/room/remote_member_work.go)需要单独协商。Room 按原操作、请求摘要和退出证明核实进度，先结清已交接的追加页，核对原目标上的发布结果，再决定是否可以继续。复用原会话或明确缺失后换代，都沿同一 Work 只做剩余步骤。新 Call 证明本次收到续办材料，原输入不再消费。工作放行状态或业务结果无法核实时保留阻塞。

每次中断后，前三次自动续办分别至少等待 15 秒、1 分钟和 5 分钟。达到上限后保留材料，显式重试可重新获得续办次数。服务重启保留次数和下次可尝试时间。

模型配置验证通过且完成会话轮换后，已启用成员可以续办原任务。对于已耗尽自动重试次数的任务，只有旧会话已结清、[原代次的后端](../agent/recovery.go)证实同一成员的末轮没有工具调用且模型拒绝与原失败相符时，才补一次机会。模型拒绝不能代替输入接收证明。重启不会重复补发。执行前仍核对输入交付和外部操作结果，用户暂停或停止始终优先。

输入页的保护与释放见[存储架构](storage-architecture.zh.md#续办期间的正文保护)，用户操作见[中断处理](conversations.zh.md#消息已读但处理被中断)，验证见[续办测试](testing.zh.md#agent-输入工作续办)。

## 房间生命周期

创建先持久保存选择和创建身份，再写入冻结的团队、角色、资源、runtime 与 Workspace 配置。相同创建 ID 的重试不能改变选择；`ready` 表示目录创建完成，打开实例是单独步骤，页面在创建确认后衔接打开。

管理器以完整 `RoomIdentity` 管理独立实例及操作槽。打开目标房间不停止其他房间，普通请求按 `RoomID + RoomInstance + ServiceEpoch` 路由，找不到实例不会隐式打开或改写身份。Room 打开、恢复和删除的长任务在全局目录锁外执行，同房间的打开、Workspace 应用、重启讨论和删除串行。共享连接变更仍结清实际引用该连接的所有调用。

管理器在目录或操作槽安装后发布 `roomsCatalogSnapshot`，深拷贝可变的时间指针、默认助理记录及团队成员视图，并保留不可变的名称映射和 ServiceInfo。`GET /v1/rooms` 不取得 manager 锁；每次请求在锁外从已提交的 `room.json`、Room 日志、`room-config.json` 及人类读取回执组装摘要，再编码响应。摘要核对完整 RoomIdentity，runtime 信息保留发布时的 ServiceEpoch，不把迟到读取安装进后来实例。此路径不创建 runtime、不修改消费进度，也不持有 Room Store 的持久化锁。

正文或配置故障只使对应条目的 `summary_status` 变为 `unavailable`，人类统计故障通过独立的 `human_read.status` 表达，不制造零未读或全局 busy。时区与版本读取 settings 的已提交投影；Store 的关闭和提交不确定状态通过独立健康锁读取。目录及 settings 的投影先安装再发 SSE 失效信号，正文和回执仍在提交后通知，observer 不扫描目录。来源订阅由每 Room 的 NotificationActor 串行受理，私有输入及成员消费由 MemberInputActor 串行受理，共享正文由 InboxActor 串行受理。来源保存、目标收件和有限维护在 manager 锁外等待；目录及成员状态 Inspect 读取已提交投影，不触发维护。服务层边界见 [Server 架构](server.zh.md#页面更新与连接)。

页面选择保存在各标签页的 `sessionStorage`，不写服务级选择；草稿、引用、未确认请求和私有活动按房间隔离。后台目录更新及迟到响应不能覆盖当前视图。`/v1/rooms/open` 以 `open_id` 去重，提供独立查询回执；旧 `/activate` 已移除。

启动逐房间核查归属、操作、协作意图和 Session 证据；已启用房间无需被页面查看即可恢复，暂停且已结清的房间按需打开。中断和证据不足的回合不会自动重放，一个房间失败只阻断自身。退出先冻结所有实例的新执行，再用统一期限并行结清服务、工具、通知查询及生命周期 worker；未结清保留归属与根目录锁。

私信恢复失败时，点击列表仍可通过管理器读取已提交的历史，页面提供「重试打开」。只读查看不会启动 Agent。上次停机错误如果与已经完成模型轮换的私信成员原失败完全对应，管理器会重新检查是否可以恢复该私信。其他停机错误仍需人工核对。

重新开始讨论先暂停并结清全队，逐个轮换私有 Session，成功后清空公共历史；保留文件、成员和累计次数。跨成员无原子回滚，批次进度写入 `discussion-restart.json`；失败或中断后阻止自动恢复，须核查后显式重试。

删除先保存 `deleting`，取消通知与工具并验证当前及历史 Session 全部结清，再持久进入 `removing` 并删除房间目录。操作由服务持有，不随 HTTP 断开取消；房间从目录消失才表示完成。失败和重启不自动续删。重命名仅更新索引显示名，使用原名称检查冲突，不改变房间身份、创建收据或 Session。

## 存储与失败边界

```text
data/                                # 配置文件旁的数据目录
  rooms.json                         # 目录、运行归属、打开与退出回执、管理操作
  platform-connections.json          # 全局连接及私有凭据记录，0600
  credentials/                       # Workspace 的房间归属凭据
  rooms/<room-id>/
    room-config.json                 # 冻结配置和生效 Workspace
    room.json                        # Room 日志发布根、成员、游标及同页证明
    room-input/records/              # 公共消息与交互事件 JSONL 段
    shared-inboxes/project/          # 共享正文、Grant、回执和持久页保护
    input-upgrade.json               # 自动输入升级进度（发生升级时）
    input-upgrade/<id>/              # 转换备份、清单及未完成的 staging
    inboxes/<membership-id>/         # 私有平台分区、正文段及消费检查点
    tool-bindings.json               # 成员工具与连接引用
    discussion-restart.json          # 重新开始批次
    agents/<membership-id>/          # agent/session 状态、代际引用及 collaboration.json
    resources/                       # 创建时冻结资源
    workspaces/<membership-id>/      # 默认工作目录
    notifications/                   # 来源订阅、待投递和来源确认
```

Room 原生时间线与私有、共享 Inbox 复用 `internal/inputstream` 的段操作、发布范围和确认原语。Room Actor 仍独占成员、消息和事件、公共顺序、清空及唯一 `ReadThrough`；Store 在受控提交任务中准备正文段，再以 `room.json` 原子发布。纯确认不写正文，清空先结清原生页、持久正式页及待消费定向事件，再发布保留后缀及成员有效起点；发布后清理中断在重开时恢复。共同内核不改变 Room 的消息、回复、事件 ID 或成员身份。

旧输入自动升级在独占目录后、来源和服务准入前完成，已分段格式直接重用。升级中断沿原进度恢复，损坏或不确定事实保留并拒绝新写入。发布、尾部恢复、保护和备份合同集中见[存储架构](storage-architecture.zh.md#room-原生发布清空与恢复)。

共享项目 Inbox 的正文与成员消费分别由 InboxActor、MemberInputActor 持久提交，通过固定页保护和同页证明衔接；Grant 撤权先停止新交付，结清后才移除成员 owner。共享 owner 随 Room service 加载并在释放 Store 前 quiesce，通知来源继续保留自己的生命周期。配置及交接见 [Agent 收件箱](inbox.zh.md#配置共享项目收件箱)和[存储架构](storage-architecture.zh.md#共享正文成员交付与释放)。

私有 Inbox 使用按 Inbox／成员分组的普通 Go 能力，正文和消费目前由同一个成员输入 owner 写入。成员先固定目标候选，在变更槽之外取得通知 owner 的来源释放三态；回收时重验来源 activation、健康及本地证明。来源确认与周期任务进入同一成员维护操作，状态查询只读已提交投影。维护每批最多 128 条，批次之间给业务请求执行机会；预览先 pin 正文段。来源解析和图片准备在变更槽之外，发布投影后才通知 SSE。

Store 为每个 Membership 保留唯一 owner 地址，service 正常入口复用；移除先结清执行再 quiesce、Stop/Wait 输入 owner，Store 释放目录锁前结清全部输入任务。Session 轮换撤销旧执行身份，保留正文及按流检查点。超时保留所有权，提交不确定时重开核实。通知 owner 的关闭还要结清在途目标收件、来源确认和已受理保存；删除在这些工作完成后才移除文件。完整持久路径、四组内核职责及恢复协议见[存储架构](storage-architecture.zh.md)。

各快照使用同目录临时文件、文件同步、原子替换和目录同步；目录 0700、文件 0600。跨文件没有事务，管理操作必须记录进度。替换结果不确定时冻结 Store 写入，结清并重新打开后核对磁盘，不能同进程绕过。

启动独占目录并严格校验版本、字段和身份；损坏数据不替换为空房间，孤立文件不复活已移除成员。受管房间要求完整 runtime、Workspace 和正版本；旧运行时及 Workspace 迁移命令已移除。

默认上限为 32 成员、10000 消息、单条 16 KiB、历史正文合计 64 MiB；满载拒绝新增，保留历史。正常退出和私有会话恢复见 [Agent 运行时](agent-runtime.zh.md)，管理接口与日常操作见[运行手册](../internal/room/README.zh.md)。
