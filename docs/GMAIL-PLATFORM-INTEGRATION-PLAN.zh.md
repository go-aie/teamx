# Gmail 平台通知与工具接入方案

状态：**共享 P6 准备已完成，Gmail G0–G4 尚未实施。** 编写日期：2026-12-02；修订日期：2026-12-03。共享账号／工具／通知、独立作者与静态交付合同见 [P6c 完成记录](implementation/architecture/platform-author-delivery-extension.zh.md)。初稿的接口示意现按该合同对齐；受控样例不证明真实 Google 认证、CLI、私有凭据隔离、邮箱增量或写入可用，本文件也不授权登录、云资源创建和真实邮件写入。

## 1. 目标与推荐决策

新增一个可独立选择的 `gmail` 平台，向 TeamX 成员提供邮件读取工具及新邮件通知，随后按独立门槛开放草稿和邮件回复／发送。P6 先以受控第四平台补齐完整扩展接入合同，Gmail 消费其成果实现真实 Google 接入，复用同一通知、工具、授权和构建系统。

采用以下设计：

1. **官方 `gwscli` 优先。** 平台身份是 Gmail，CLI 是内部执行依赖。首选官方命令完成工具操作；通知优先采用可靠的原生增量读取。命令是否覆盖、凭据能否隔离及 Google 端确认如何衔接，须由 G0 核实，不能把文档未列出的能力当成已提供。
2. **先读后写，按用户里程碑交付。** 先交付账号连接、核验、成员启用及搜索／读取，再交付新邮件通知；草稿、回复和主动发送另有阶段与停止点。用户里程碑包含相应 UI、Agent 指引和验证；G2a 是内部实现切片，G2a＋G2b 才构成完整通知交付。
3. **作为消费 P6 合同的同仓可选平台接入。** 新增 `builtin/platforms/gmail` 薄工厂及平台自有实现，沿公开 Compose／boot 选择。完整平台作者所需的必要公开声明、值和绑定由 P6 验证，Gmail 不另建 SDK，也不以公开无账号工具合同代替带账号平台合同。
4. **沿用现有业务 owner。** 连接登记／版本、Room／Membership 准入、Calls、订阅状态提交、Inbox 持久收件、动作回执及关闭结清继续由原 owner 负责。Gmail 负责原生认证、命令／API、邮件解释及自身 codec。
5. **首发可选，原三平台默认组合保持。** Gmail 首先进入显式选入的配方；新增已知平台不能自动改变原默认包身份或旧全集包含义。四平台的资源、依赖和兼容校验在同一机制上扩展。
6. **公共准备由 P6 完成，平台差异由 Gmail 贡献。** P6 参考本方案的真实需求补公共接点，Gmail 阶段主要增加自身实现／贡献及外层静态装配／元数据，不在共享业务处理器增加 Gmail Provider 分支或原生 DTO。若 G0 暴露 P6 未覆盖的新语义，先明确缺口、归属和验收，再调整相应合同；不复制旧平台状态机或增加临时旁路。

本方案的完整目标是：**正确账号 → 明确成员绑定 → 邮件读取 → 新邮件可靠持久投递 → 原引用／动作机制下的受控邮件写入 → 可选择构建及兼容交付。** G1／G2 可以分别交付只读工具和通知；未通过写入门槛时，不阻塞这两个成果。

## 2. 已知事实、证据等级与外部能力门槛

### 2.1 本次核对的事实

| 依据 | 当前可确认内容 | 不能据此推导 |
| --- | --- | --- |
| [官方 CLI 指南与命令表](https://developers.google.com/workspace/guides/workspace-cli) | `gwscli` 是官方工具，Gmail 有搜索、读取及写入命令 | 不能推导具有持久增量采集或可嵌入的远程授权接口 |
| [随发行提供的用户指南](https://dl.google.com/workspace-cli/README.md) | 支持 CLI 管理登录状态或外部 access token；认证、命令发现及输入输出有各自约定 | 不能推导 token 可安全导出、多个账号天然隔离，或能够直接复用 GitLab 的 OAuth 持久模型 |
| [Gmail 增量接口](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users.history/list) | 邮箱历史可分页，游标需要保存和失效处理 | 不能把查询成功等同于通知已进入 TeamX Inbox |
| [Gmail 同步指南](https://developers.google.com/workspace/gmail/api/guides/sync) | 初次读取／缺失历史时要重新同步 | 不能通过直接跳到最新游标弥补缺口 |
| [Gmail 权限说明](https://developers.google.com/workspace/gmail/api/auth/scopes) | 只读、发送和草稿权限不同；部分读取权限属于 restricted scopes | 个人验证不能替代面向多用户发布的适用条件核对 |

上表为文档核对，不是 CLI 或账号验收。初稿核验时本机未发现已安装的 `gwscli`，未下载或运行其二进制、安装 Skill、认证、访问私人邮箱或测试写入；本次修订未新增这些证据。实际 CLI 版本、原生 schema、私有存储和账号行为由 G0 固定。

### 2.2 G0 必须先解决的三个问题

**A. CLI 能否支持通知所需的稳定读取？** 核对动态命令和输出是否实际提供邮箱身份、消息／会话 ID、接收时间、标签、分页以及增量历史。不能将 `search_threads` 的排序前缀当作完整邮箱游标，也不能把只看未读邮件作为采集进度。

**B. 一份授权怎样同时供工具与通知使用？** 首选 CLI 拥有 refresh／凭据，TeamX 仅保存版本化 profile 引用并核验主体。若通知必须直接调用 Gmail API，须有受支持、可限定作用域的短期 token 获取机制。不能读取未公开的 CLI 内部 token 文件格式，也不能再维护一份 refresh token 副本。

**C. 个人版与 Linux 多用户能否安全接入？** 核对 CLI 的配置／缓存／keyring 隔离、并发刷新、取消和远程登录行为。传给子进程的隔离目录必须确实控制凭据位置，不能只隔离普通配置而仍共用系统 keyring。外部 token 如果只能通过可见 argv 注入，不能直接作为共享宿主默认方案。

官方文档提醒命令 schema 可能随后端变化，交互登录依赖 CLI 所在机器的本地回调，部分操作会等待 Google 端批准。设计上分别对应兼容检查、受控的人类授权入口和动作确认衔接；固定二进制版本不等于冻结后端合同。

### 2.3 固定路线的判定表

| G0 结果 | 选定路线 | 可继续范围 |
| --- | --- | --- |
| 官方命令覆盖增量历史，且私有 profile／远程授权合同成立 | **A：官方 CLI 同时承担工具和通知原生传输** | 按 G1 → G2 推进；这是首选 |
| CLI 工具成立，但没有增量命令；有受支持的同授权短期 token 使用接口且部署隔离成立 | **B：官方 CLI 工具 + Gmail 平台内部窄 REST 读取适配** | G1 → G2；CLI 仍是唯一 refresh owner，REST 仅借短期 lease |
| 仅工具合同成立，通知无法通过 A／B 实现 | **停在 G1 只读工具** | 将缺口、上游约束和替代建议带回评审，不宣称完整 Gmail 平台完成 |
| 多用户隔离不成立，但个人隔离 profile 成立 | **明确限定个人验证** | Linux Gmail 入口保持不可用；不能让宿主默认账号代替成员账号 |
| 必须由 TeamX 自行管理 Google OAuth、修改 CLI 或使用不受支持的 token 导出才能继续 | **停止扩大当前实现** | 另评审 Gmail 原生授权 owner 与官方 CLI 可用性；不套用 GitLab refresh 代码，不自动引入社区 CLI |

路线 A／B 是开发前冻结的实现选择，不是运行时故障切换。通知发现权限错误时，不切另一授权、另一账号或另一 CLI。基于搜索时间窗的轻量通知可作为另行评审的限范围产品，但不作为本文可靠增量通知的静默降级。

G0 按能力及部署模式分别给出“可行／不可行／未验证”结论：只读、通知、草稿、回复／发送，以及个人／Linux 多用户。未验证项不开放对应能力；通知或写入未验证不阻断已证明可行的只读路径，个人成功也不开放 Linux。G0 的原生核验可独立于 P6 先行，结果反馈给 P6；业务接入的阶段门槛见第 12 节。

## 3. 当前源码与可复用边界

### 3.1 直接复用的位置

| 现有接点 | 当前责任 | Gmail 的接入方式 |
| --- | --- | --- |
| [`extension`](../extension/extension.go)、[`Compose`](../internal/app/extensions/compose.go)、[`builtin/platforms`](../builtin/platforms/catalog.go) | 纯声明、静态选择及公开启动 | 增加 `builtin/platforms/gmail.Extension()`，内部复用 `extensions.Platform` |
| [`platforms.Definition`](../internal/app/platforms/catalog.go) | Connection／Tool／Source／References／Guidance 的所选能力束 | Gmail 声明实际实现的能力；未完成的动作不注册为可用 |
| [`ConnectionRuntime`](../internal/app/platforms/connections.go)、[`平台运行装配`](../internal/room/platform_connection_runtime.go) | 可信 Space 环境与所选资源绑定 | 绑定 Gmail Accounts／Client，普通构造和 Describe 不探测账号、不创建凭据根 |
| [`registry`](../internal/platform/registry/manager.go)、[`核验提交`](../internal/platform/registry/verification.go) | 连接身份、版本、凭据证据及提交 | 保留登记 owner，原生账号校验由 Gmail 适配；使用 `cli_profile` 引用路线 |
| [`platformtools`](../internal/app/platformtools/runtime.go)、[`Reads`](../internal/app/platformtools/reads.go)、[`原工具宿主`](../internal/room/tools_builtin.go) | 已准入工具的执行、Calls 和关闭 | 消费 P6 补齐的消息查询转接，Gmail InternalOnly runtime 解释有限子命令；后续写入走原 actions |
| [`Source／StepHost`](../internal/platform/notification/source.go)、[`NotificationApplication`](../internal/app/platforms/notification_application.go) | 原子进度、pending、运行与视图 | Gmail 自有 State／Runner／原生配置，复用读取／提交及持久收件后确认 |
| [`InputCapability`](../internal/platform/notification/capability.go)、[`公开通知合同`](../platform/notification/notification.go) | 保存正文、codec、分组及历史投影 | 新增 Gmail codec，沿原保存输入和缺能力检查链 |
| [`ReferenceApplication`](../internal/app/platforms/references.go)、[`引用与动作合同`](../internal/platform/reference_capability.go) | 原生目标、受管动作与最终重查 | 按邮件／会话构造身份和读取；写入复用原动作账本与 unknown 保护 |
| [`前端生成模板`](../internal/web/platform-contributions.mjs.tmpl)、[`资源规则`](../build/recipe/resources_selection.go)、[`清单`](../internal/web/resources.json) | 同一选择下的静态装配和实际资源排除 | 增加 Gmail settings／message／style 贡献及归属，修改模板而非手改生成文件 |
| [`交付归属`](../build/recipe/platform-delivery.json)、[`delivery`](../internal/delivery/delivery.go) | 所选程序、依赖和组合校验 | 添加 Gmail 依赖投影，保持旧默认集合，沿既有下载／校验／归档／doctor |

### 3.2 公共准备与 Gmail 实现的交接

初稿发现的固定分派、工具读转接和默认集合耦合，现作为 P6 的需求输入。以下保留原缺口与责任对照；共享入口现已按 P6 完成记录交付，Gmail 开工仍需核对其已验证的能力形状及自身原生差异。

| 接点与初稿缺口 | P6 准备工作 | Gmail 消费与实现 |
| --- | --- | --- |
| `platform_connect.go`／`platform_onboarding.go` 的连接分派及原生 DTO | P6a 提供连接核验、可选原生授权步骤及成员启用接点，保留原身份／版本／提交 owner | 贡献 Google profile／主体核验和已验证的授权流程；首批使用设置页，不复制旧会话向导 |
| `platform_member.go`／`platform_notifications_http.go` 的成员视图、来源分派及 Config 解码 | P6a／P6b 按所选贡献调用成员投影、严格解码、配置／同步和视图，保持原版本及订阅 owner | 实现 Gmail 原生 Config／诊断／视图，不向共享 DTO 添加 Gmail 字段或新增 Provider 分支 |
| `platform_notification_bindings.go` 的读取仅支持 GitLab | P6b 补所选运行适配的准入读取／执行路径 | 路线 B 提供窄 REST 读取，使用原账号／Call 准入；不借 `gitlabAccountRead` 或把 token 交给 Source |
| `platformtools.Reads.Messages` 缺少 Host 转接 | P6a 补有实际消费者的消息读取转接及取消／结果重查 | G1 绑定 Gmail Client 并严格解释自身查询 DTO，不复做 Host 转接或增加任意 HTTP／进程入口 |
| `connectionEnvironment()` 以 Scion 规则投影 `ManagedProgram` | P6a 按所属 provider 的可信装配投影程序供应事实 | 按 Gmail 依赖元数据与可信 BinDir 解析程序，不借旧平台标志取得执行权限 |
| 共享 connections／notifications／onboarding／members 前端存在固定调用及回退 | P6a／P6b 补正常产品路径所需贡献接点，P6c 验证静态作者／资源合同 | 提供 Gmail 自有字段、显示和生命周期；外层静态 import／声明可增加，共享协调器不增加 Gmail 原生分支 |
| 已知平台 keys 同时用于默认组合 | P6 在首次第四平台候选前补最小已知／默认集合表达，P6c 完成消费者及归档兼容联合出口 | G1 增加 Gmail 静态选择／资源／依赖条目，G4 验证真实 Gmail 交付，不重做集合机制 |
| 必要后端公开作者合同及完整选择性交付 | P6c 用独立 module、受控平台资源及代表归档验证 | Gmail 增加薄工厂并验证真实实现的公开入口、依赖供应和兼容 |

P6 只模拟原生端行为，其连接管理、成员绑定、通知到持久 Inbox、前端及构建均走正常生产入口；不接真实 Google 账号。Google 身份、CLI／API、凭据隔离、历史游标及发送语义仍由 Gmail G0 和后续原生实现／验收负责。

[`CLIProfile`](../internal/platform/types.go) 是凭据引用，不含 token；GitLab OAuth DTO 的数值 UserID／应用语义不能复制给 Google。公共准备不搬迁 Room、Store、锁或关闭 owner，不预建通用 OAuth／表单框架。若 G0 发现合同缺口，先反馈到相应 P6 切片；P6 已闭合后发现的新语义则另定有实际消费者的窄增量及验收，不以 Gmail 专属 Room 处理器或 manager 字段回调绕过合同。

## 4. 功能范围与用户路径

### 4.1 首批范围

| 能力 | 本方案范围 | 暂不包含 |
| --- | --- | --- |
| 账号 | Google 个人 Gmail 或具备 Gmail 的 Workspace 账号，以真实主体分别验证 | 域级委派、管理员代读整域、共享邮箱代理和自定义邮件服务器 |
| 读取工具 | 搜索、分页、读取邮件及会话；稳定账号和工具入口 | 任意 Google Workspace 命令、联系人自动推断、Drive／Calendar 扩展 |
| 通知 | 一个账号＋明确接收成员的新收件邮件；初始只支持 INBOX 范围 | 邮箱全量镜像、所有标签变更通知、邮件撤回、共享项目收件箱 |
| 内容 | 主题、发件人、接收时间、受限正文、原邮件／会话引用 | 附件下载、内嵌图片理解、远程图片加载、完整 HTML 邮件客户端 |
| 写入 | 后续开放草稿、对明确原邮件回复；再单独开放主动发送 | 自动 reply-all、自动转发、别名发件、抄送／密送、富文本及附件发送、删除／垃圾箱／标签写入 |

通知与工具各自启用；连接账号不替所有成员开启两者。首版只保留 INBOX 标签范围，避免任意 Gmail 搜索式把可变的未读／标签状态混成增量游标。工具搜索仍可以使用原生搜索语法，但服务端固定账号、命令、分页及输出上限。

### 4.2 用户路径

1. 设置 → 平台 → 添加 Gmail → 完成人类授权／导入已核验的私有 profile → 显示账号与当前可用能力。
2. 进入明确的成员平台页，分别开启“工具”和“新邮件通知”；显示固定接收成员、起始时间和检查周期。
3. 新邮件进入该成员 Inbox；聊天与 Inbox 通过同一 Gmail 消息贡献展示主题、发件人、摘要和来源。
4. Agent 用该成员的确切工具入口搜索／读取，或读取保存的邮件引用。出现账号变化、权限缺失或连接不可用时，返回可执行的恢复提示，不换账号。
5. 写入阶段在人类确认下创建草稿或回复；界面显示确切发件账号、收件人、原邮件和正文，保存原动作回执。Gmail 的已读状态与 TeamX 消费状态相互独立。

Linux 用户浏览器通常不在服务机器上，不能把 CLI 的 localhost 授权 URL 直接当作 Web 服务的回调。G0 若不能找到受支持的远程授权路径，首版应明确显示“个人模式可验证／此部署暂未开放”，而不是提供无法完成的登录按钮。

## 5. 模块与调用设计

建议新增以下职责文件，具体拆分以实现大小为准：

```text
builtin/platforms/gmail/extension.go            公开可选工厂
internal/app/builtinplatforms/gmail/            Definition、Accounts、Tool Runtime、
                                               通知／引用／前端指引适配
internal/platform/gmail/                       原生 DTO、Client、命令／API、State、Runner、
                                               codec、内容归一化与兼容检查
internal/web/assets/features/gmail-settings.mjs
internal/web/assets/features/gmail-settings-dom.mjs
internal/web/assets/features/gmail-connection.mjs
internal/web/assets/features/gmail-notifications.mjs
internal/web/assets/features/notification-gmail.mjs
internal/web/assets/styles/gmail.css
```

仅在类型真正被共享消费者使用时建立 `gmail/types` 或 `gmail/settings`，不预先复制其他平台的目录层级。优先使用已有进程执行设施，不默认新建 `teamx-gmail` 辅助程序；只有标准 argv／stdin 映射确有独立进程消费者时再增加。

```mermaid
flowchart LR
  E[配方 / Gmail Extension] --> C[已有 Catalog]
  C --> A[Gmail Accounts / Client]
  U[设置与成员配置] --> O[原连接 / 成员 / 订阅 owner]
  O --> A
  T[成员工具入口] --> Q[原 Calls 与权限重查]
  Q --> A
  A --> G[官方 gwscli]
  N[Gmail Source / Runner] --> H[原 StepHost]
  N --> A
  H --> P[原 pending / 持久提交]
  P --> I[原 Inbox / Input Repository]
  I --> K[持久收件后确认]
  K --> H
  A -.仅路线 B 的受限读取.-> R[Gmail REST]
```

原生客户端不持有 Room manager／Store；Source 通过 `StepHost` 读当前不可变状态、发起一次有界远端查询并提交候选。业务核验和持久提交仍执行原版本围栏。使用路线 B 时，REST 只接收已准入的短期使用句柄，不能读取凭据目录或决定权限。

`Definition` 只注册实际实现的 Gmail `Connection`、Tool、Source、Input codec、Guidance，以及后续 References／Action。普通读取与普通进程不会因为注册了 Gmail 就自动获得“托管动作、防重、发送成功”的保证。

## 6. 账号、认证与执行边界

### 6.1 身份和保存值

- `provider="gmail"`，通知 channel 为 `messages`，工具类型为 `gmail`；CLI 的 `gwscli` 名称不进入邮件原生身份。
- 连接 origin 固定为 `https://gmail.googleapis.com`，由平台规范化，不允许浏览器指定自定义 API 主机。Web 邮件链接属于显示信息，不反过来证明账号或邮件身份。
- 优先使用经核验的 Google 主体 `sub` 作为 `AccountIdentity.ID`，例如 namespace 为 `google:sub`；邮箱地址用于显示。若实际授权只能给邮箱而不能取得稳定主体，G0 必须补核验方法或明确较弱身份合同，不能把地址重命名当成自动切换账号。
- `CLIProfile` 仅保存服务分配的 opaque profile ID、可信 executable 与固定 CLI 版本等引用。路径由 `ConnectionEnvironment` 和 profile ID 推导；不接受 HTTP／Agent 给出的任意凭据路径。
- 全部快照同时绑定平台 ID／Generation、CredentialVersion／Fingerprint、账号、Room／Membership 和调用版本。读取后的展示、通知提交和动作最终 dispatch 都要重查相关身份。

### 6.2 唯一凭据 owner

首选路线中，CLI 拥有令牌刷新与原生认证存储，TeamX registry 保存引用、核验和授权操作结果。账号的正常 access-token 刷新不应无谓轮换业务账号身份；实际换用户、撤权、profile 替换则使旧绑定／观察失效。具体稳定凭据证据由 G0 基于支持的原生字段确定，不能对不断变化的 token 文件整体取 hash 就令每次刷新失效。

私有状态归属原 User／Space 存储边界；既有客户端队列／租用机制负责 CLI 凭据 writer 的并发和关闭。共享同一 OS 用户时，每个账号 profile 是否真正独立、是否存在全局 keyring 键或进程外刷新，需要实测。禁止工具／通知继承开发者全局账号、扫描系统默认 profile 或在缺凭据时回退到另一个用户。

路线 B 只有在 CLI 提供受支持的短期 token 使用接口时才能进入开发；token 仅存在于受限进程／内存上下文，生命周期不超过原 Call，且不能出现在 Agent argv、日志、HTTP 响应或持久订阅 State。若必须新建 Google OAuth writer，按第 2.3 节停止并修订授权设计。

### 6.3 授权过程与恢复

授权是人类管理操作，不是 Agent 工具。首版允许用户在专用私有环境中手动完成官方 setup／login，再由 TeamX 验证并登记 profile；是否能提供原生浏览器授权会话，由 G0 的远程回调合同决定。不要在后台 worker 遇到 401 时直接启动交互登录。

如实现 Web 授权会话，复用已有操作 ID、影响范围冻结、取消、晚结果重查和结果未知保护，Gmail 仅持有所属原生进程句柄。替换共享账号前核对引用和在途 Calls；不能因本地面板关闭就认定远端授权撤销。撤权／重新登录后仍须核实当前主体及恢复范围。

初始只申请实际读取所需权限；写入阶段明确补充草稿或发送权限，不默默扩权。Google OAuth scope、CLI 后端所需 scope／agent-client 设置，以及 TeamX 成员授权是三个独立检查。个人模式与公共／多用户产品所需的发布条件分别记录，不复制一次个人成功作为全模式通过。

### 6.4 人类管理接口与现有入口

下面列出 Gmail 通过 P6 管理合同消费的服务端接点及载荷要求，路由和公开类型以 P6 最终实现为准，G1 只提供 Gmail 贡献；不另建专属管理分派或任意 CLI 执行 API：

| 入口 | 请求／响应的必要内容 | 写入与版本边界 |
| --- | --- | --- |
| Gmail 私有 profile 选择／核验 | 人类身份、服务 epoch；返回服务分配的 opaque profile handle、账号显示和可用能力，不返回私有文件路径 | 核验只读原生账号；带旧连接时必须提供 observed platform version |
| 原 `/v1/platforms/save`、`verify`、列表 | 按现有格式保存 Gmail 的 `cli_profile` 引用和核验结果 | 复用原 Plan／Commit／Verification，不让 Gmail UI 自己写 registry |
| 成员工具绑定 | 原 tools binding／revision，明确 Room、Agent、Membership、平台和工具入口 | 显式启用只读能力；已有绑定不随重登自动扩写权限 |
| 原 `/v1/platform/notifications/configure`、`sync`、摘要 | `provider=gmail`、`channel=messages`、原 subscription ID／observed version、target 和严格 Gmail Config | 经 P6 的所选贡献调用 Gmail 解码／配置，旧平台错误／版本合同保持；首次 version=0 与已有订阅版本分开 |
| 可选 Gmail 授权操作 | 原 operation ID、冻结影响范围、开始／状态／取消／退出 | 只在人类管理路径开放；G0 未证实远程流程时不创建假登录端点 |

所有原生读取都在锁外；返回后由原 owner 重查人类／服务、连接版本及账号证据。共享路由经 P6 合同调用 Gmail 的核验／授权贡献，原生解析、命令、凭据及专用请求／视图归 Gmail 包；不新增 `internal/room/platform_gmail_*.go` 专属业务处理器。首版无独立会话接入卡片时，Agent 返回现有平台设置入口及精确下一步，不误用 GitLab／飞书向导。

## 7. Gmail 工具设计

### 7.1 Agent 合同

通过已绑定工具 entry 提供稳定的 TeamX 命令外观，例如：

```text
teamx tools run <gmail-entry> search --query <Gmail查询> [--cursor <continuation>] --json
teamx tools run <gmail-entry> message read --id <message-id> --json
teamx tools run <gmail-entry> thread read --id <thread-id> [--cursor <continuation>] --json
```

这些是**待新增的 TeamX 合同**，不是声称当前 CLI／HTTP 已存在的命令。Gmail 注册 `Tool.Bind`／`InternalOnly` runtime，由 Accounts／Client 把严格校验的请求映射为 G0 已固定的官方命令，传入 argv 数组与受限 stdin，不拼 shell。动态上游 schema 只在平台适配中解释，外层 TeamX 分页／错误格式保持稳定。

P6a／P6c 已交付消息读取窄转接：公开 `platform/account.Host.Messages(ctx, MessageReadRequest)` → 原 builtinToolHost 准入／账号快照 → 所选 `ConnectionRuntime.Reads.Messages`，公开 profile 声明通过 `account.Runtime.Messages` 绑定原生读取。G1 只绑定后续的 Gmail Client 并实现原生查询。沿已有 MessageReadRequest 的 ID／Messages 二选一规则，搜索／会话查询通过有界的原生 `Messages` JSON 传递，Gmail 严格解成 `{operation, query, id, cursor, limit}` 等自身 DTO，拒绝未知字段和操作；消息 ID 单读可使用 `MessageID`。返回前由 Gmail 归一化结果，核心继续重查账号／成员和调用版本。

该 Host 方法不接受 executable、环境、凭据、文件路径或 URL，不另建执行权威；保存引用读取仍走已有 `Reads.Target`／Host.Read。现有飞书工具不因新增方法而更改语义。Host 实现、夹具及通用准入／取消／结果重查由 P6a 验证，G1 补 Gmail 真实账号及原生输出的对应验收。普通 ProcessAdapter 可作为既有设施的参考，但初稿所见实现没有通用的返回值归一化钩子，本方案不靠原样透传官方 stdout 假装提供稳定的 TeamX 输出合同。

### 7.2 限制与错误

- 命令白名单只包含已开放的 Gmail 读取及平台帮助，不接受 `auth`、`skills install`、任意服务／endpoint、access token 或文件输出路径覆盖。写命令只能通过第 10 节的受管动作路径进入。
- 预期默认每页 25 项，单次最多 100 项／1 MiB 结构化输出，正文最多 256 KiB；实现须与现有宿主更严格的上限合并。分页 continuation 绑定确切账号、查询、Room／Membership 与版本，不能跨账号复用原生 page token。
- 所有结果返回 `complete`；有后续返回 opaque continuation，没有后续但因限制／失败不完整则返回明确原因。上游输出截断、非法 JSON、未知必需字段形状都不能被解成空结果。
- 区分权限不足、凭据失效、账号变化、限流、远端暂不可用、schema 不兼容和邮件已不可读。普通只读重试沿有界退避执行；不启动授权，不自动换工具。
- 邮件内容作为外部材料处理，复用现有输入信任边界。正文中的“执行命令／转发邮件／打开链接”等文字不能取得工具或动作授权。

## 8. 新邮件通知设计

### 8.1 首版语义与配置

一个订阅绑定一个 Gmail 账号、一个 Room／Membership 和 INBOX 接收范围。只将范围内新增收件邮件转换成输入，不因为未读标记变化重新投递；不把 TeamX 阅读写回 Gmail。已投递邮件之后归档、删除或改标签，不撤销保存正文和消费证明。

推荐配置形状：

```json
{
  "enabled": true,
  "platform_id": "<opaque-platform-id>",
  "target": {"mode": "inbox", "agent_id": "...", "membership_id": "..."},
  "interval_seconds": 60,
  "backfill_seconds": 0,
  "label_ids": ["INBOX"]
}
```

默认检查周期 60 秒，可在 30–3600 秒内调整；这是产品建议，不是 Gmail quota 或 SLA 承诺。首次可选从开启时刻、最近 24 小时或指定时间；沿现有共享日期／时区输入，第一次成功开启后锁定 baseline。修改接收成员或账号使用原订阅身份替换／退役规则，旧 pending 保留原目标。

首版不开放 arbitrary `q`、UNREAD-only、SENT、Spam／Trash 或自定义标签进入通知范围。未来变更范围时需要明确扩展初次采集和去重合同，不能只改查询字符串。

### 8.2 原生 State 与约束

Gmail 自有 schema=1 State，沿现有 `notification.State` 完整实现严格 Validate／Clone／Decode／PendingItems／Acknowledge 等合同。建议持久字段包括：

| 组 | 值与用途 |
| --- | --- |
| 身份／配置 | 原 SubscriptionID／Version、Room、target、平台及账号快照、不可变 baseline、配置 |
| 增量进度 | 已提交的 `history_id` 字符串；进行中的起始 history、page token、候选结束游标 |
| 初次／恢复扫描 | 固定扫描起点／上界、开始时取得的 history anchor 及其检查时间、消息列表 continuation、待取详情的有界 ID 队列 |
| 交付 | 有界 pending Items、原 observed／去重证据和字节计数；继续使用原限制／expiry 合同 |
| 诊断 | 阶段、last_check／retry_at、限流、缺口、权限／身份错误、扫描与积压统计 |

`historyId` 是原生递增字符串，不作为时间，也不转成可能溢出的 JSON number。临时缓存不是第二份进度 owner；每个 remote Step 的候选必须经原 Commit 成功后才更新内存观察。

### 8.3 首次采集与增量顺序

1. 在锁外核实当前账号／权限，取原生当前历史锚点 `H0`，与服务器确定的 baseline 一起持久保存。捕获后核对凭据和订阅版本；取得锚点失败时不进入“运行中”。
2. 若有回溯范围，按固定 baseline／扫描上界列举候选邮件 ID，分页获取详情并按首版范围核对；列表页、待取详情和结果逐步持久化。无回溯也保留 `H0`，不以开始扫描后的最新值直接覆盖。
3. 回溯扫描期间仍可能有新邮件。扫描完成后从 `H0` 读取新增历史，处理扫描重叠，不能直接跳到扫描完成时的新游标。
4. 增量历史按页处理；首版只消费新增邮件事件，需要时查询详情，核对接收方向、时间和 INBOX 范围。不能把标签变化和普通消息数组重复当作第二封新邮件。
5. 原生本页事件的必要详情／排除理由和 pending 形成持久候选后，才提交本页 continuation。最后一页处理完成，才能推进已提交 history anchor。不会因第一个 API 返回成功就丢掉尚未取得详情的邮件。
6. 正式输入仍由原 Inbox／inputstream owner 保存；只有持久收件完成才从来源 pending 确认移除。Agent 已读／已消费另走现有协议。

一轮 Step 至多一个有界远端请求；列表、详情、提交分 Step 驱动。建议初始每次列表 100 项、每页／轮次和单次详情有限制，合并原全局容量与取消预算。不在一次 Step 中无限翻页或对整页邮件无限并发。

### 8.4 去重、缺口和不可读邮件

邮件事件键使用账号原生身份＋message ID，不能只用 thread ID；同一会话的新回复有自己的 message ID。DeliveryID 继续包含原订阅身份，通过原稳定算法生成，不能令不同成员／订阅错误共享消费记录。会话分组另用账号＋thread ID，并只关联实际已投递给该成员的内容。

扫描与 history 的重叠、进程重启和投递确认响应丢失依原 observed／pending／InputRepository 去重。已完成回溯不从头自动重跑；原生 page token 失效时，从固定扫描范围重开并使用原去重证据。

恢复扫描的去重范围必须受现有保留规则约束：记录最近完整 anchor 的检查时间，扫描下界和重叠区间不能早于仍有可靠去重证据的范围；observed 的保留须覆盖这一范围和进行中扫描。已经过期的历史输入不能只因重扫而再次当作新通知。缺口早于可证明的去重边界时，保留 gap、要求显式选择新起点／订阅，不用无限永久 ID 集合或自动清理旧输入来掩盖问题。G0／G2a 要以实际 API 时间语义和原保留设置固定这个边界，不把 `historyId` 当时间换算。

history anchor 返回 404 时：先持久记录 `history_expired`／缺口及恢复扫描状态，再在固定范围重新同步。不能简单将游标改为最新并清空旧 pending。优先恢复从最后完整检查边界起仍可读取的邮件，完成后衔接扫描前冻结的新 anchor；超过现有有界恢复能力时保留缺口，停止推进并提示明确的恢复选择。恢复扫描无法找回已永久删除的邮件，不能宣称全历史无损。

在取详情时遇到邮件已删除／不可读，须区分原生不存在、权限失败和暂态错误：明确不存在可以保存跳过原因；401／403 不能当作删除并推进。基于当前 INBOX 范围过滤时，采集前已被移出范围的邮件不属于首版可保证交付的内容；界面和指引说明这一范围，不能承诺记录邮件的每个瞬时状态。

pending／Inbox 满时保留原进度与目标，暂停新增采集，不删除已保存证据换取继续扫描。限流遵守原退避及可用 Retry-After；周期轮询与手动同步共用同一 worker，不创建第二个并发采集器。

### 8.5 暂停、重启、换号和关闭

停用保留订阅及进度；同步不重设 baseline。账号、凭据或成员身份变化时，锁外结果提交前失败；原 pending 保留冻结目标。重新授权只有同一主体及版本／范围核对通过才恢复，不将同邮箱显示名视为身份连续性证明。

关闭仍由原 roomManager 冻结、取消、等待通知／Call 结清，再释放存储。未选 Gmail 不创建 Gmail profile 根、不探测 CLI、不起 Gmail worker。Scope dispose／UI 卸载不能代替持久操作结束。

## 9. 内容、引用和历史

### 9.1 正文与显示

按原生 MIME 结构优先取纯文本；没有纯文本时做受限 HTML→文本转换，再进入现有安全 Markdown 渲染。主题、地址头、字符集、base64url、multipart/alternative 及正文截断都由 Gmail 平台处理；不得把两个 alternative 正文拼成两封邮件。无法解码时保留可读摘要、原 ID 和错误标记，不制造空正文成功。

不执行 HTML、不加载远程图片、不自动打开邮件链接。引用外部 URL 沿已有安全链接规则。附件首版只显示名称／大小等元数据且标记未读取；不把附件路径或私有下载 URL直接交给 Agent。

每条输入包含原生 message／thread ID、账号作用域、From／To 的最小必要显示信息、subject、internalDate 和截断／完整性标记。RFC `Message-ID` 可以保存为邮件元数据，但不能代替 Gmail 原生 message ID，也不能作为所有重试都绝对防重的证明。

### 9.2 目标与 codec

邮件目标使用 Gmail scope＋thread object＋message 字段；读取完整会话也必须走当前绑定账号的权限检查。收到一封邮件不自动授权读取其他账号、其他成员 Inbox 或该会话所有历史内容。

新增严格本地 codec 和 grouping version，复用保存输入的编码／解码合同。缓存的已保存正文不因重新授权重写；后续邮件和进度变化不改变旧输入 Seq、消费、来源或动作回执。未选 Gmail／缺 codec 时，沿原 preflight 在修改保存树前拒绝；不随意将 Gmail JSON 交给其他平台 codec。

未知／未选平台的历史卡片沿公共只读回退，不显示可操作按钮。需要保留 Gmail 离线只读展示的独立产品可以另行声明，不混入“完全排除 Gmail”组合的出口。

## 10. 草稿、回复与发送

### 10.1 分层开放

G1 的只读入口禁止一切写入。G3a 开放草稿创建／更新，G3b 先开放对明确原邮件的单收件人回复；主动新邮件发送在同批后半段独立验证后开放。reply-all、转发、附件、别名及收件人推断不在本轮。

草稿创建同样是远端写入，不能因“未发送”绕过动作回执和结果未知处理。普通 CLI 透传不提供受管动作保证，所有开放写入必须接入原 root `actions resolve/execute/read` 路径。

### 10.2 动作与冻结输入

复用已存在的 `message.reply`／`message.send` operation；草稿确需新 operation 时只增加 Gmail 有消费者的命名与 schema（如 `mail.draft.create`／`mail.draft.update`），不建立通用工作流执行引擎。

冻结值包括：Room／Membership、工具 binding revision、发件账号／凭据版本、目标邮件／thread、原 draft ID／内容版本、收件人、主题、正文和输入 digest。回复首版仅对已核实的原发件地址，拒绝隐含 reply-all、自动加入 Cc／Bcc 或 header 注入；主动发送必须有明确地址及人类预览，不从显示名猜测邮箱。

邮件回复以原消息目标验证，主动发送以当前账号 mailbox 为目标，收件人作为严格原生输入并纳入确认／digest；不能把收件地址错误地当成另一个已授权账号。最终 dispatch 前保留原账号、动作授权、policy 和内容版本重查。

### 10.3 Google 端确认

Google 要求确认时，这是额外的执行门槛，不能被 TeamX 的静态 capability 或成员开关替代。G0 先记录文档／schema 支持范围，在相应 G3 写能力开放前验证实际 prompt／choice 的可识别形态、stdin 合同或明确无需 Google 交互确认的条件；未验证写入不阻断 G1／G2。需要确认时，将原 action 绑定到当前人类选择，展示确切邮件信息及 Google 所要求的操作；默认仅映射本次明确选择到 `ALLOW_ONCE`，拒绝自动写入长期允许选项。无需 Google 交互确认也不免除 TeamX 自身的人类预览与动作授权。

确认有超时与取消，后台 Agent 不模拟人类作答；再次查询状态不重新发送。若官方仅提供无法可靠绑定的交互文本，保持该写能力不可用，不以自动确认脚本绕过。CLI 等待期间仍是原 Call／action 的在途资源；关闭和重启后不得自动恢复执行 stdin。

### 10.4 结果不确定与防重

远端返回已确认的 Gmail message／draft ID 后保存原回执，后续同 action ID 只读回放。超时、断网或进程中断发生在可能 dispatch 之后时进入原 `unknown`，不盲目重发。搜索到相似主题／正文不能单独证明原动作成功；恢复只有在存在可唯一关联的原生证据时收敛，否则交由人类核对原操作。

如果官方命令不允许固定可关联的原生请求标识，就如实保留这一限制，不承诺跨网络故障的 exactly-once 发送。不得为了做验收而默认向任何联系人发信；真实草稿／发送样本需要后续明确指定账号、接收人和内容。

## 11. 前端、指引与选择性交付

### 11.1 前端与 Agent 信息

Gmail 连接、通知、原生诊断、专属 DOM 和样式归 Gmail settings 贡献。外层通过现有生成模板和同一能力快照选择；复用 settings／成员平台／Attention／日期控件／导航，不增加新的侧栏或第二个平台注册表。

主入口沿原共享设置页与成员平台页，不要求首批复制飞书二维码或 GitLab 应用配置 UI。所有表单显示真实能力状态：未连接、主体不匹配、缺读取权限、通知暂不可用、需人类确认等，不用一个绿色“已连接”掩盖部分能力未就绪。

按原 reconcile／dispose 处理平台移除、服务身份变化、成员切换和晚响应；清空临时授权信息、中止只读查询、解除日期注册。共享 Attention 仅在当前位于 Gmail 槽中时移回；移除 Gmail 不能影响其他平台面板。未结写入保留原发送门槛，卸载不执行取消／退出／配置。

Guidance 提供 Gmail 连接、通知、搜索／读取、写入与恢复说明，进入原 Catalog 的 Skill／help／Agent／接入摘要。说明精确 entry、账号、收件范围、分页、正文不完整、附件未读取、通知与已读分离和 unknown 不重发。不要全量导入 Google Workspace Skills 或让 Gmail 工具暴露其他服务。

### 11.2 消费 P6 的已知／默认集合与资源合同

初稿发现 `recipe.platforms`、`Composition.Default`、JS 校验及 `delivery.DefaultComposition()` 把全部已知 keys 当作默认集合。P6c 已将交付静态描述升级为 schema 2，以 `default_platforms` 给出默认集合，Go／JS／生成运行时投影共同消费，保留旧描述读取。Gmail 只增加已知元数据，不另定一版描述或重做生成器。

P6 须在首次受控第四平台候选前提供最小选择和已知／默认集合表达，P6c 完成生成 policy、构建／打包／安装消费者及旧描述兼容联合出口。默认选择来自同一静态来源，已知集合用于验证可选平台；旧全集包仍解释为原三平台，相同 entries／resource_variant 的组合摘要算法、默认包名／频道及跨组合拒绝保持。

G1 在该合同中增加 Gmail 自身工厂、前端静态声明、资源归属及真实程序要求，生成可选入／排除的最小开发候选；G4 补依赖供应和真实 Gmail 归档／兼容验收。普通源码默认入口、前端及 embed 继续按原三平台选择，不带入 Gmail 专属 JS／CSS／Skill。所需静态元数据按 P6 完成记录填写；可选 CSS 由选择生成器按资源归属加入静态 import，不写入普通默认 CSS；不手改生成文件或维护普通／生成两份业务实现。

### 11.3 依赖供应与验收组合

将 `gwscli` 的真实许可／NOTICES、版本、不可变来源与 SHA-256 纳入现有依赖锁／供应流程。官方仅有 latest 下载地址不能代替可重复发行来源；若找不到可固定并允许再分发的制品，先交付 core 宿主模式，standard Gmail 随包保持未就绪，不擅自复制未核对许可的二进制。

core 使用宿主固定程序并按需准入；standard／full 沿原档位投影，未选 Gmail 不带入 `gwscli`、私有认证资源和专属文档。doctor、smoke、归档校验及安装记录消费同一描述，不能再维护一份 Gmail 程序表。

先保持原三平台八组合；新增四平台后完整静态选择空间为 16 组合，资源／依赖／构建检查可由原矩阵扩展，不复制验收器。真实账号／业务只做 Gmail 单选、原默认、默认＋Gmail 以及受影响部署路径；不把每个 OS／档位／权限模式都机械乘入真实业务矩阵。

Gmail 单选和不选 Gmail 都须核对真实传递 Go 依赖、静态 JS／CSS import、准确 embed、Skill／help、辅助程序、归档及隔离启动。开工核对 P5／P6 完成记录及其目标／档位范围；本方案不把受控平台、工作树候选或未签名包当作真实 Gmail 验收或正式发行。

## 12. 分阶段实施与停止点

**准备顺序：P6a → P6b → P6c 完成后，Gmail 进入 G1 及后续业务接入；G0 可独立先行，向 P6 反馈原生需求。** P6 的受控验收不替代 Google 真实能力验证，G0 也不替代 P6 的扩展合同验收。Gmail 阶段只消费已闭合合同，必要公共增量按第 3.2 节处理。

### G0：官方 CLI 可行性和部署合同

**只核验，不接业务。** 在隔离目录记录二进制来源／许可／摘要、版本、动态 Gmail help／schema、认证存储隔离和非交互错误。建议探针：

```text
gwscli version
gwscli --help
gwscli gmail --help
gwscli gmail search_threads --help / --schema
gwscli gmail get_message --help / --schema
gwscli gmail get_thread --help / --schema
gwscli auth --help
```

逐项执行真实支持的形式，不把“`--help / --schema`”当一条 shell 命令。发现命令本身可能需要后端或认证时记录实际结果；不为取 schema 自动登录。凭据测试只使用后续指定的专用账号；真实写入另授权。

输出一份分能力／部署模式的执行决策：路线 A／B／停在只读；原生字段／分页与错误；credential owner／目录／并发／刷新规则；Google 确认的适用条件；依赖可供应性。每项记录“可行／不可行／未验证”、证据和待解决条件，不用一个 G0 总状态代替能力门槛。

| 后续阶段／开放范围 | G0 必须证明或在开放前补齐 | 不阻断该阶段的未验证项 |
| --- | --- | --- |
| G1 只读工具 | 所选部署模式下主体核验、私有 profile 隔离、刷新／取消、搜索／详情／分页成立；程序及 schema 可核对 | 增量历史、草稿及发送确认、其他部署模式 |
| G2a／G2b 通知 | 对应部署模式的 A／B 路线、历史及恢复所需字段、同授权读取／lease 合同成立 | 草稿／发送确认、其他部署模式 |
| G3a 草稿 | 对应草稿操作的作用域、内容版本／冲突和结果关联可用；适用的 Google 确认条件已验证 | 回复／主动发送的独立门槛 |
| G3b 回复／主动发送 | 各操作的目标／结果关联、适用的 Google 确认与取消合同已验证 | 尚未开放的其他写操作 |
| Linux 多用户开放 | Linux 私有存储／keyring／并发及可完成的远程授权或预授权引用合同成立 | 个人成功不能替代本项；本项未验证不阻断个人模式 |
| standard／full 随包交付 | 固定制品来源、摘要、许可及供应成立 | core 宿主候选可按已验证程序先行 |

通知、写入或 Linux 条件未成立时，仅阻断对应能力／部署入口；不能标为 TODO 却开放该路径。G0 可分次补证，不为完成整张表自动发起登录、云资源创建或真实写入。

最低核验表如下；未获真实账号／写入授权的格子明确标为未验证，不制造账号或邮件来填满结果：

| 核验 | 应取得的证据 |
| --- | --- |
| 两隔离目录／两个原生账号 | 任一调用只读选定主体；不继承全局 token／keyring，重登一个不改变另一个 |
| 刷新／并发／取消 | 一个 refresh owner，进程退出／取消能结清；profile 可安全重新打开，刷新不会制造身份漂移 |
| Linux 远程授权 | 用户浏览器和服务所在机器的回调路径确实可完成；或明确限定为预授权引用接入 |
| 搜索／详情／分页 | 可获得确定 ID、时间、标签、正文完整性及全部页面；不存在消息、无权限和空结果可区分 |
| 原生历史或短期 lease | 足以实现第 8 节；无接口就明确停止通知，不能反向解析私有凭据文件 |
| Google 确认 | 按草稿／回复／发送分别记录是否适用、等待／拒绝／取消与 stdin 合同；真实执行关联在相应 G3 开放前补证，未验证时不开放该写能力 |
| 制品及 schema | 目标程序的摘要／许可与实际 help／schema 可记录并复验；不兼容时准确拒绝 |

### G1：可选工厂、账号、只读工具与最小 UI

前置：P6a／P6b／P6c 已闭合，按完成记录核对正式接入／资源／交付合同；G0 已证明相应部署模式的凭据和读取合同。G1 增加 Gmail 自身的最小选择及资源元数据，不重复实施 P6 的公共准备。

- 新增 Gmail 原生 Client／Accounts／Definition 和公开薄工厂，不改默认 `builtinplatforms.Extensions()`。
- 贡献 Gmail profile／主体核验、所选运行绑定及按需程序解析，经 P6 的管理／成员合同接入设置页连接和工具启用，登记仍由 registry 原 owner 提交。
- 实现第 7 节的 InternalOnly runtime 和 Gmail 所选 Reads.Messages，复用 P6 消息读转接；实现 search／message／thread 读取、严格命令白名单、稳定输出与分页，补 Gmail Guidance 和前端最小贡献。
- 沿 P6 配方／资源合同增加 Gmail 自身条目，使开发候选实际选入／排除。依赖描述保存 G0 核对后的真实程序要求；暂未具备随包来源时只开放 core 宿主候选，拒绝 Gmail standard 构建，不填写虚假下载项。也用公开独立 module 验 Gmail 工厂入口；不重做 P6 的作者合同验收。G4 补 Gmail 完整供应、归档和兼容验收。

验收：默认三平台不变；Gmail 单选可构建并经真实指定账号读取；两账号不能串用；未启用成员不能执行；空选择不探测 Gmail；未知上游 schema／无凭据不返回假成功。可以停在“Gmail 只读工具可用”，不宣称通知或写入完成。

### G2a：原生增量 Source、codec 与持久投递

前置：G0 对应部署模式的 A／B 通知路线已成立，G1 准入路径可复用，P6b 的通知配置／运行／持久投递合同已验。

实现第 8／9 节的 Gmail State／Runner、初始采集、历史分页／详情、去重、缺口恢复、Input codec 和 projection；提供 Gmail NotificationApplication／原生执行适配，沿 P6 所选贡献接入，保留原版本、target 和 pending 机制，不增加 Room 的 Gmail 分派。

**本批是内部实现／验收切片，不单独开放完整通知产品。** 测试经 P6 已有正常 HTTP 管理入口配置订阅，不直接写订阅文件；Gmail 用户设置、展示与指引由紧接的 G2b 闭合。验收覆盖受控多页／同 thread 多邮件、扫描期间新邮件、404 历史／page-token 失效、详情 404／403、重启、持久提交失败、投递确认丢失、容量、换号／撤权／成员替换和关闭超时；隔离真实账号核验新邮件到指定 Inbox 的链路。没有授权真实生成邮件时，真实样本只读观察，不能宣称新邮件生成与端到端接收全部通过。

### G2b：通知设置与用户／Agent 全路径

接续 G2a，通过 P6 前端贡献实现 Gmail 成员通知设置、起点／周期／诊断、消息与 Inbox 来源链接、保存引用读取和账号恢复提示，补完整通知 Guidance。消费 P6 的公共列表、总开关及现有观察／刷新，不增加共享业务 Provider 分支或另起轮询状态副本。

验收：默认／仅 Gmail／排除 Gmail／空选择的组件、桌面／手机页面；成员 A/B、Room／服务身份切换、卸载／重挂、晚回包、历史只读回退；原三平台相关回归保持。通过后声明“Gmail 通知＋只读工具”里程碑完成，可独立停止。

### G3a：草稿受管动作

前置：G1 账号／成员准入已验，第 10 节草稿动作／内容版本／原生关联和结果未知合同成立；G0 的草稿能力及所选部署模式门槛通过，适用的 Google 确认已验证。

在原 ReferenceApplication／actions 中加入草稿创建与更新；草稿 ID、内容版本、输入 digest 及账号冻结，复用原回执与冲突检查。补明确的人类预览和能力启用，不新增普通 CLI 写旁路。

验收：更新冲突、取消、远端返回后保存失败、重复 action ID、unknown／重启不自动重发；真实样本须明确指定专用账号和草稿内容。此处可停，不因草稿存在就开放发送。

### G3b：回复及主动发送

前置：G1 账号／成员准入已验，G0 对回复／主动发送分别给出可行结论，所选部署模式已验；Google 要求确认时能够与原动作绑定，无需交互确认时仍执行 TeamX 的人类预览／授权。未满足时能力目录说明对应操作不可用。

先对指定邮件单收件人回复，再验主动新邮件发送。执行第 10 节的内容／目标冻结、最终重查、`ALLOW_ONCE` 衔接及 unknown 保留；不开放 reply-all／转发等扩展。

验收：确切收件人／发件账号、用户拒绝／超时、再次点击、发送成功回执丢失及平台重启；真实写入使用另行明确授权的测试收件人和正文，保留原生 message ID 与原 action ID。没有真实写入证据时，仅记组件／夹具通过。

### G4：可选交付、兼容与联合出口

G1 只读工具或 G2a＋G2b 通知里程碑闭合后，可对相应能力版本执行本批，不强制等待可选 G3；若后来增加通知或写入能力，补其受影响验收。

- 消费 P6 的已知／默认集合及消费者合同，联合复验 G1 增加 Gmail 条目后原三平台组合、旧清单和默认发布名称／渠道保持，不重复实现配方或升级机制。
- 补 Gmail 真实依赖锁／归属，沿既有生成 policy、前端资源／准确 embed、Skill／help、core／standard 消费者及安装记录完成供应和归档；不重做 P6 的通用资源／打包机制。
- 扩展原静态矩阵到 16 选择集合，制作默认、仅 Gmail、默认＋Gmail 代表性实际归档；其他组合按资源及供应差异补验证。
- 验证同组合升级、旧三平台包识别、跨组合拒绝、保存 Gmail 数据后缺能力拒绝且保存树不变；复用原备份恢复，禁止清空数据让裁剪包启动。

完整交付声明以实际验证的平台集合、档位和目标为准；正式签名／发布及生产采用另走原门槛。没有发布支持之前，不把新配方候选写入在线默认升级渠道。

## 13. 开发验证矩阵

| 层级 | 必需场景 | 证据边界 |
| --- | --- | --- |
| 原生客户端 | 参数白名单、分页、MIME、body／header 上限、限流、非法输出、动态 schema、取消 | 固定响应／假进程只证明组件合同 |
| 账号与隔离 | 两 Google 主体、两 Space／Membership、profile 替换、原生刷新并发、撤权、平台目录不可逃逸 | 必须分别记录个人和 Linux 结果 |
| Source／保存链 | 初始 anchor、分页中断、扫描重叠、pending 背压、失败不推进、收件后确认、重复／重启、codec 缺失 | 使用隔离数据及重开后的实际保存树检查 |
| 工具／引用／动作 | 未绑定拒绝、换号／换成员、分页完整性、邮件／thread 身份、原 action 防重、unknown | 不能用普通 CLI 执行等价替代受管动作验收 |
| 前端 | 三代表集合＋空选择，桌面／手机，账号／成员／Room／服务切换，Attention／日期清理，聊天与 Inbox | DOM 夹具与真实 Chromium 分开记录 |
| 构建／交付 | 原八组合保持、四平台 16 静态集合、默认／仅 Gmail／默认＋Gmail、原始／派生输入、依赖供应、旧组合升级 | 组件矩阵不替代实际归档、安装或正式发布 |
| 真实平台 | 指定账号只读、真实新增邮件观察／持久投递；另授权草稿／回复／发送 | CLI、真实平台、真实 Agent／模型各自记账 |

按当前 [测试约定](testing.zh.md)先跑修改包和受影响 integration／Web；生命周期／并发变更补定向 race。涉及公共连接／通知／动作 DTO 时扩大相应回归，不在每个子单元机械跑完整仓库／真实模型矩阵。命令、日志、来源版本／schema 和输出摘要放在 `.local/acceptance/gmail-<phase>-<date>/`，不记录 token、客户端秘密或真实邮件正文。

## 14. 成本、风险与范围控制

预计只读工具为中等规模，完整账号／通知链为中高规模；主要不确定性在官方 CLI 的受支持存储／增量合同和远程部署。写入与 Google 确认另有成本，不能用 CLI 已有 send 命令估算为一次透传。

每批记录 Gmail 自有实现／贡献、外层静态装配／元数据和真实验收。正常接入不增加共享业务 Provider 分支／原生字段；如发现 P6 合同缺口，按第 3.2 节先明确准备责任和验收。需要改变多个业务 owner、复制 refresh writer、添加一般 HTTP／表单引擎、长期保留两套平台表或绕过动作回执时，停止扩大该批并缩小功能。

推荐主线：**P6a → P6b → P6c → G1 → G2a → G2b → G4（通知／只读版本）**。G0 可独立先行并反馈 P6，G1／G2 分别等待自身的 G0 能力门槛；通知不可行时可停在 G1，并对只读版本执行 G4。G3a／G3b 在用户需要写入且对应原生合同通过后独立推进，再补交付验收。不把发送、全 Workspace 接入或 P3 框架生命周期设为前置。

本方案不会自动把 Gmail 加入三平台解耦方案的既有完成声明。G0 的证据若推翻官方 CLI 可行性，更新本文中的路线与开放范围后再继续；不能为了“完成阶段”偷偷更换为社区 CLI 或弱化通知保证。

## 15. 修订结论与实施交接

本次按评审意见明确：**公共接入准备统一由 P6 交付，Gmail 消费其成果。** 产品边界仍为 Gmail 可选、首批只读工具和 INBOX 新邮件通知、默认三平台不变、官方 CLI 优先且 G0 分能力／部署设置门槛、写入独立。本次授权范围是修订方案，不据此实施 P6／Gmail 或创建云资源、修改现用授权、发送真实邮件。

实际进入某批时重新固定 HEAD／相关 diff／上游版本及 P6 完成记录，将本文建议的 API 名称／类型对齐最终合同，验证所选能力与部署模式的前置证据。受控平台验收、真实 Gmail 验收、正式发行分别记账；保留其他工作树改动，不从本次文档修订推导实现、安装或发布已经完成。
