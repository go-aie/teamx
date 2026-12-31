# Server 架构

TeamX 的执行主体是独立 Server。桌面和手机浏览器连接同一服务，复用嵌入 Go 程序的 Web 界面；Room、DSH、Workspace、模型凭据和平台连接均在服务机器上运行或保存。关闭页面只结束查看，已受理的协作与平台采集继续由 Server 管理。

本文面向理解实现与扩展系统的开发者，解释组件、身份、存储和生命周期。安装、运行与维护统一见[安装与运行](installation.zh.md)；产物构建见[打包指南](../packaging/README.zh.md)，发布流程见[正式发行指南](../packaging/releasing.zh.md)。

## 组件与职责

```mermaid
flowchart TB
  B[桌面／手机浏览器] --> H[Server HTTP 与访问认证]
  P[HTTPS 反向代理] --> H
  H --> SP[空间目录、owner 授权与路由]
  SP --> M[每空间 Room 管理、模型设置与平台连接]
  M --> R[Room 消息、调度与持久化]
  R --> D[成员私有 DSH Session]
  D --> C[TeamX CLI 与平台工具]
  C --> H
  M --> N[后台通知采集与 Inbox 投递]
  S[systemd／LaunchAgent] --> H
```

| 组件 | 职责与运行位置 |
| --- | --- |
| Web Client | 登录、对话、设置和状态展示；不持有平台 token，不执行 Agent |
| Server | 认证和请求身份、多个 Room 的生命周期、模型操作、平台授权与通知后台任务 |
| Room／Session | 消息、成员、调度、取消、结清与恢复；详见 [Room 架构](room-architecture.zh.md)和 [Agent 运行时](agent-runtime.zh.md) |
| 系统服务管理器 | 启停、开机／登录启动、故障重试和日志；业务降级在 Server 中处理 |
| HTTPS 反向代理 | 远程 HTTPS 入口、证书及续期，由部署者独立配置 |

一个个人 Server 对应一个私有 home 和正式登记的唯一用户；该用户可以创建多个私有空间。每个空间拥有自己的 SpaceRuntime、Room manager、默认助理、模型、平台连接、日历和后台通知；登录及部署设置由入口统一管理。多个浏览器各自按 URL 选择空间，不改变其他页面的选择，也不会停止原空间后台任务。空间可以归档并在结清后恢复；当前不开放多账号登录或空间共享。

界面中的空间选择器可切换空间，“空间设置”负责创建、改名、归档和恢复。新空间单独设置模型及连接，不自动复制已有 Key、平台授权、会话或自定义模板。GitLab 与可选 Computer 可按空间使用；新空间暂不开放飞书和 Scion 的 CLI 授权，原默认空间能力保留。个人部署仍沿用现有执行沙箱语义，空间路由不代表不同 Agent 之间具备操作系统读取隔离。

实例和 SpaceID 持久保存，空间 runtime epoch 在重建时更新；切换页面不会更新代际。Room、成员及 Session 继续使用各自身份与恢复合同，不能把旧请求换成新身份重发。

### 多用户版的登录与空间入口

内置账号和 OpenCSG 都先取得浏览器会话。账号目录 `users.json` 预留默认 SpaceID 和路径，只有 `spaces.json` 中登记的空间才会启动。登录、续期、读取目录和重启服务不会补建预留空间。已经发布的空间按原有状态启动或恢复。

个人首页用 `GET /v1/spaces` 核对本人目录。会话里的 `space_id` 和目录的 `default_space_id` 可能仍是预留值，此时 `spaces` 可以为空。从首页登录或点击「进入我的空间」后，页面对缺失的默认空间发起同源 `POST /v1/access/enter-space`，请求体为 `{}`。服务端从有效会话确定本人，检查归属、路径和容量，返回 `space_id` 和 `runtime_state`。并发进入沿用同一记录。已有空间保留归档、重置和启动失败等状态。

未收到响应时先核对目录。若返回 `commit_unknown`，管理员应重启服务重新读取目录，再以原 ID 核对并继续。不要另建空间替代。首次设置中的 [OpenCSG 网关凭据准备](opencsg-login.zh.md#可选的-hub-自动获取)与登录分开，读取 `GET /v1/setup` 只返回当前设置状态。

### 只读分享入口

[会话分享](conversations.zh.md#只读分享会话)使用站点根路径 `/share`。内置账号和 OpenCSG 登录后均回到独立阅读页。登录尝试只携带固定的返回目标，原链接片段在当前标签页暂存至多 5 分钟，返回时取出并清除。阅读页只向同源 `/v1/share/messages`、`/v1/share/check`、`/v1/share/tasks` 和 `/v1/share/files` 发送分享请求头，不打开原房间。切到后台时暂停请求并遮蔽会话，返回前台时先核对权限。撤销后服务端拒绝新的读取，已打开页面在下次核对时清除内容。

- 固定分享（`snapshot`）按预览截止点和所选消息读取，前台约每 30 秒核对一次权限。私信仅支持固定分享。
- 房间选择「持续更新」（`live`）后，前台约每 10 秒检查一次。例如，访客已收到 24 条消息时请求 `/v1/share/check?through=24`。若返回 `{"changed":true,"through":26}`，则通过 `/v1/share/messages?after=24&through=26` 补读。跨页时只推进 `after`，每页重新验权。序号只统计本次分享可见的发言，内部事件不会触发补读。稳定空闲时复用已核实的消息计数，无需逐次解码完整历史。
- 仅协作房间允许 `include_tasks=true`。未指定时关闭。首屏预览返回 `tasks` 和含 `task_digest` 的 `boundary`，确认时原样传回边界，服务端重新投影。固定模式核对面板内容（不计观察时间），持续模式核对任务范围、顺序与文字。只发生进展变化时，持续模式仍可确认。核对不通过时返回 409，所有者需重新预览。固定分享随授权保存整个面板，持续分享只保存任务身份、顺序和确认过的文字。任务暂缺时不启动房间或刷新平台。
- 访客打开面板时独立验权并请求 `/v1/share/tasks`。固定面板成功获取一次后只复核授权。持续面板在前台打开期间，每次检查通过后携带 `?known_version=<上次展示版本>`，即使消息未变也会检查任务。未变返回 204，变化返回整个面板。收起后暂停任务请求。消息与任务的观察时间可能不同。
- 任务读取复用本地协作记录和最近一次任务观察。重启后尚无观察时，固定面板仍可读，持续面板保留已确认的文字并标明进展暂不可用。若任务投影失败，任务接口返回 503 和 `share_tasks_unavailable`，阅读页仍可补读消息。撤销或换链会同时终止原链接的消息、任务和文件读取。
- 同一来源空间最多同时处理 4 个分享读取请求，超出时返回 429 和 `too_many_readers`。任务读取遇到限流时仍可阅读消息，面板保持打开会在下一轮重试。多人同时刷新时，进展可能延迟一个或多个检查周期。
- 访客在消息的 `links` 中取得已确认的展示信息，按需以 `GET /v1/share/files?id=<file_id>` 读取。每次请求同时校验本站登录与 `X-TeamX-Share`，只接受当前授权内的文件编号，读取副本并核对大小、内容摘要后再次验权。成功返回附件，未授权或已失效返回 404，副本缺失或损坏返回 503 和 `share_file_unavailable`。消息仍可阅读。
- 所有者的首屏 `preview` 在可见普通成员发言中查找工作区链接。超出 8 MiB 扫描预算、512 处引用、128 个候选或 2 秒扫描时间时返回 `file_scan_limit`，保留原消息和任务流程。展开清单以同一 `boundary` 和 `list_files=true` 查询元数据，选择后用 `file_ids` 传回候选编号并取得 `files_digest`。核对内容时向 `file-preview` 提交同一边界、选择和摘要，另指定 `candidate_id`。
- 创建或换链的 `apply` 重新核对 `file_ids` 和 `files_digest`。原授权有文件时还须确认 `reviewed_files=true`。选定文件变化返回 409 和 `share_files_changed`，旧授权保留。确认过的文件与消息引用位置固定，后续相同路径不会继承权限。每个空间最多同时准备两组文件。副本先落盘，再提交授权。提交结果未知时暂停读取，保留两份副本，查询 `state` 并与原 `request_id` 核对。已提交请求重试不会再复制或签发新链接。

所有者在本人空间的 `/v1/rooms/share/` 下查询和更新分享。首次 `preview` 返回可选消息的 `eligible_seqs`。固定分享的文件核对、`file-preview` 和 `apply` 使用同一份按升序排列的 `message_seqs`。省略时包含截止点内全部可分享消息，空数组只允许分享任务。服务端逐条核实可见性，仅在所选消息内计算引用、文件和访客序号。持续分享要求全选，不接受部分消息列表。

`state` 只返回状态。会话所有者可以通过 `link` 再次获取当前有效的登录分享链接。每个会话实例最多保留一个当前授权，记录随空间保存在 `conversation-shares.json`。授权记录只保存令牌摘要。新链接由空间私有密钥 `conversation-share-key.json` 和随机授权 ID 派生。旧链接或密钥丢失时仍可校验和撤销，无法再次复制。普通重启保留授权。[从备份恢复](linux-deployment.zh.md#6-升级备份与恢复)时，`service restore` 会在发布数据前移除恢复数据中的分享记录、分享密钥及交付文件副本，防止已停止的链接重新生效。

## 安装根、home 与账号 HOME

Workspace 默认位于 Room 数据目录内，也可按成员引用服务端已有目录。`server.workspace_roots` 控制可选择范围，目录浏览只允许 human 身份；实际 cwd 统一供 DSH、模型执行配置和普通平台工具使用。串行 Room 可共用完全相同的外部目录，同空间跨 Room 绑定拒绝重叠，跨空间目录占用另经统一持久登记校验。目录引用不改变外部文件的所有权与备份生命周期。配置及容器挂载见[可选择的工作目录](installation.zh.md#可选择的工作目录)，恢复与并发边界见 [Workspace 技术参考](reference/workspace.zh.md)。

常驻安装将程序版本与私有数据分开：

```text
<server-root>/
  installation.json       # 固定实例身份和目录绑定
  service.json            # 系统服务与运行账号登记
  current -> releases/<build-id>
  releases/<build-id>/    # 每版完整归档：bin、Node／DSH、资源和清单

<home>/
  config.toml
  auth/                   # 管理 token
  model-credentials/      # 托管模型 Key 及历史版本
  model-operations/       # 模型切换与恢复进度
  model-validations/
  model-migration-backup/
  teams/                  # 用户团队模板
  data/                   # Room、Session、Inbox、Workspace 等
```

home 与安装根互不重叠，受管 data 也不能放进安装根。home／data 锁防止两个 Server 同时写入，部署命令另有安装锁。具体默认路径与账号要求见[安装指南](installation.zh.md#一键安装)。

TeamX home 不等于操作系统账号的 `HOME`。服务保留部署账号真实 HOME；官方 CLI 配置、加密后端或 Keychain 属于该账号环境，不能认为备份 TeamX home 已覆盖平台凭据。服务使用固定最小环境，不加载 shell 配置，不继承终端中 export 的模型 Key 或代理；平台授权应由实际部署账号执行。

`current` 是下一次启动的版本选择器。启动时将托管 DSH 解析到真实 release 路径，再交给 Room 冻结；已有 Room／Session 继续依赖原运行时。升级保留旧版本，保证执行快照引用的依赖仍可用。归档不是单个 Go binary，而是包含 Node／DSH、工具、Web 与模板的版本闭包。

## 访问与身份边界

HTTP／CLI 边界将已验证的身份映射到现有 `Caller`；Room 内部继续按原身份、成员和生命周期规则判断请求。管理 token 对应本实例同一所有者；浏览器用 token 换取有效期 30 天的 HttpOnly 会话 Cookie；服务端将会话摘要和到期时间保存在私有文件中，正常重启恢复登录，退出、到期或 token 轮换撤销相应会话，不开放多账号管理；会话绑定正式 User，空间选择留在页面 URL 中。

DSH Session 使用绑定 Room、成员和服务代际的独立执行凭据，不继承管理 token，也不能管理 Server 或模型设置。本机免登录仍校验来源和固定 human 身份，不取消 Agent 身份检查。

`local`、`lan`、`proxy` 分别限定本机、可信局域网和规范 HTTPS 入口。远程模式强制登录，受管常驻安装在所有模式下均要求登录。代理请求须匹配规范 origin 和可信代理；内部 Agent 始终使用实际 loopback endpoint。访问模式只影响服务边界，不改变成员授权。

飞书授权由 Server 持有官方 Device Flow，浏览器只展示验证入口并查询原操作。GitLab 使用原浏览器 Cookie、state 和 PKCE 绑定回调；其他已登录设备可以查看共享结果，不能接管原授权绑定。页面关闭与显式取消分别处理，外部授权不转移到 Room 的私有模型上下文中。

## 页面更新与连接

`GET /v1/rooms` 从原子发布的不可变目录取得 Room 身份、名称、默认助理、团队及 runtime 操作状态，再在 manager 锁外读取各 Room 的已提交文件并编码响应。目录在服务启动完成前发布，创建、改名、打开、失败、busy 和删除安装新状态后更新；普通管理锁竞争不会让列表返回 409，操作中的 Room 以 `busy` 字段表达。时区及其版本从 settings 的已提交投影读取，配置写入期间仍可读上次已安装值。

消息预览、成员显示名、活动时间及按操作者隔离的人类未读统计仍来自原有已提交数据。单 Room 的正文或配置不可读时，该条目以 `summary_status: unavailable` 和 `summary_error` 表达，其他条目继续返回；人类读取回执单独以 `human_read.status` 表达可用性。Store 健康检查使用独立短锁，提交不确定时目录仍可读并带 `write_error`，已关闭的 Store 拒绝读取。通知来源保存、目标收件及成员输入维护在 manager 锁外等待，由各自 owner 结清；其他管理和 Room API 继续遵守各自的准入规则。

活跃会话页面通过同源 `GET /v1/updates` 保持一条 SSE 连接，只接收资源变化通知，再通过原有 HTTP 接口读取权威数据。没有变化时不进行周期显示读取。业务模型设置、成员详情和授权卡片共用该连接；切换 Room 或 runtime 后重新订阅。页面隐藏或离线时关闭连接，恢复后核对身份、目录和当前会话，保留草稿、消息位置和原操作 ID。

目录及 settings 的新投影先安装，再发送 SSE 失效信号。Room 正文和人类读取回执继续在提交后发信号，由下一次目录请求投影；observer 只负责通知，不执行目录扫描或回调持锁的业务所有者。

聊天补读、成员状态和配置分别调度；慢 Activity 或平台读取不会挡住消息。历史分页与完整 Activity 仍走独立 HTTP，并有各自的读取限频。断流和重复通知只触发核对，不重新发送消息、应用模型或启动授权。平台采集、Agent 执行与已受理操作由 Server 持有，不依赖浏览器是否打开。

反向代理须允许 `/v1/updates` 的长连接和逐帧刷新，关闭该路由的响应缓冲。服务发送 `X-Accel-Buffering: no`；每次写入有有限期限，等待下一帧时不受普通请求的 15 秒写超时限制。部署验收应确认 hello 与约 15 秒一次的 heartbeat 能及时到达，以及登出后旧流结束；本机直连浏览器的结果不替代实际代理链路验收。连接上限为总计 64 条、每浏览器会话 8 条，超限后页面退避恢复。

首次模型初始化的 `/access` 受限入口尚无 Room 业务服务，待核对操作仍通过 `/v1/setup` 查询；该入口不包含在会话页的空闲零读取结论中。

Room 订阅同时核对 `room_id`、`room_instance` 和 `room_service_epoch`。`hello` 和 `resync` 要求页面核对现态，`invalidate` 标记资源有变化，`heartbeat` 只维持连接。切房或重连后丢弃旧流事件和旧读取结果。事件不携带业务正文或成功回执。

[读取调度器](../internal/web/assets/updates.mjs)按资源合并通知。读取中再次变化，完成后再核对一次。普通失效的最小读取间隔分别为消息 500 ms、目录／活动／Inbox／协作 1.5 秒、平台通知 2 秒，其余资源 1 秒。通知来源的配置、积压与错误会更新摘要，扫描进度和耗时仅在诊断详情可见时读取。两类变化合并时保留摘要更新。来源轮询本身不触发整页重读，实际入箱和消费由对应模块通知。详见[多端验证](testing.zh.md#web-更新通知与自动读取)。

## 生命周期与恢复

Server 生命周期接受 context 取消，前台入口适配终端信号，常驻入口由系统服务管理器监管。正常停止先停止受理和调度，再结清 Room、工具及数据写入；浏览器生命周期不参与该过程。系统服务的有界故障重试不替代业务恢复，平台或模型降级不作为反复重启的理由。

缺少可用模型时进入 `setup_required`，只运行访问与模型设置服务，不启动 Room、平台 worker 或业务工具。网页真实验证成功后进入业务服务；已有有效模型不在每次启动时联网重验。公开 health 与端口连通只表示有限状态，认证后的状态检查才核对实例与业务恢复情况。

在线模型控制器区分配置提交与逐成员实际生效，等待活动回合结束后复用 Session rotation。服务重启后按持久化操作和执行快照恢复，不重新发起已完成轮换，也不自动重放未知结果的验证或平台动作。业务恢复继续使用原 Room、Session 与平台生命周期规则。

部署升级按“校验发布 → 停旧 → 独占数据 → 一致备份 → 切换 current → 启动与认证检查”执行。备份覆盖整个 home、全部 releases 和安装登记；失败保留备份与新选择，不自动回退 binary。恢复要求同一登记、账号和绝对路径，平台官方凭据和外部依赖另有边界。具体操作及限制见[备份与升级](installation.zh.md#备份与升级)。

### 空间重置与中断恢复

[重置此空间](installation.zh.md#重置此空间)由[空间控制面](../internal/room/space_reset.go)受理。服务核验空间归属和版本，将请求 ID、原版本和阶段保存在 `spaces.json`。同一请求沿原阶段继续，已完成请求的重试仅尝试启动新实例。

1. `stopping` 关闭该空间的业务准入，等待原执行、工具和服务结清。缺少结清证明时保留数据。
2. `cleaning` 复核登记根目录身份，按[清理范围](../internal/room/space_reset_storage.go)移除空间业务数据及私有凭据。指定的外部工作目录只解除绑定。
3. `initializing` 重新准备当前版本的初始配置与模板。启动时先识别未完成的重置，再进行模型迁移和业务加载。
4. `completed` 表示清理与初始化完成。重新开放前仍须核对用户准入和资源，空间可能挂起、启动失败或需要设置模型。

浏览器按空间和重置操作识别旧草稿与旧业务引用，服务端继续校验实例代际。故障复验见[空间重置测试](testing.zh.md#space-重置)。

## 分发与当前边界

普通用户统一通过 `install.sh` 安装常驻服务，安装后使用 `teamx service` 管理。脚本识别原生平台、下载并校验 standard 归档，内部调用现有 `teamx service install`，再建立指向 `current/bin/teamx` 的 PATH 命令入口；安装后的 CLI 可从真实程序路径找到所属安装根。脚本不实现第二套部署或生命周期逻辑，也不要求用户再次 install 或 init。

源码构建、开发用的归档前台运行与系统服务安装复用同一服务核心。部署材料随版本闭包交付；Web 由同一 Server 提供，没有单独的浏览器客户端安装包。正式发行另附固定版本与仓库的安装脚本，纳入同一资产摘要；使用已验收的同一归档，外部资格绑定归档摘要，包内 manifest 保留构建时状态。

发布时分别核对同一归档的模型变更与恢复、常驻服务和 Web 交付证据。桌面 Chromium 的手机视口只能说明布局。真实移动设备、HTTPS 代理、后台采集与限流恢复、重启及备份恢复均须单独验证。短时测试无法覆盖连续 24 小时观察。

## 代码阅读入口

| 位置 | 内容 |
| --- | --- |
| [serve.go](../internal/room/serve.go)／[server_layout.go](../internal/room/server_layout.go) | 可取消服务生命周期、home 独占、版本选择和安装身份 |
| [server_access.go](../internal/room/server_access.go)／[access_settings.go](../internal/room/access_settings.go) | 所有者认证、浏览器会话、执行凭据与访问模式 |
| [server_setup.go](../internal/room/server_setup.go) | 受限模型设置与进入业务服务 |
| [service_cli.go](../internal/room/service_cli.go)／[service_manager.go](../internal/room/service_manager.go) | 部署命令、系统服务、最小账号环境与状态核对 |
| [ui_updates.go](../internal/room/ui_updates.go)／[ui_updates_http.go](../internal/room/ui_updates_http.go)／[updates.mjs](../internal/web/assets/updates.mjs) | 有界 SSE 通知、认证与生命周期、资源读取合并和恢复 |
| [rooms_catalog.go](../internal/room/rooms_catalog.go)／[human_read_catalog.go](../internal/room/human_read_catalog.go) | 不可变目录、锁外摘要、局部不可用及操作者读取统计 |
| [service_archive.go](../internal/room/service_archive.go)／[service_backup.go](../internal/room/service_backup.go) | 归档校验、版本发布和一致备份恢复 |
| [package.mjs](../scripts/package.mjs) | 固定依赖、随包白名单与归档构建 |
| [install.sh](../packaging/install.sh)／[package-publish.mjs](../scripts/package-publish.mjs) | 单次安装引导、稳定命令入口与固定版本的正式安装器发布 |

安装、升级与恢复见[安装与运行](installation.zh.md)，发布检查见[正式发行指南](../packaging/releasing.zh.md)。

私有输入的成员 owner、日志布局、检查点和 Session 证明关系见[存储架构](storage-architecture.zh.md)。
