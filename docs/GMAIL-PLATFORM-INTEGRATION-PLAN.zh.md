# Gmail 平台通知与工具接入方案

状态：**G1a、G1b 已实施并通过个人本机、单账号验收；G2 已实施，受控通知闭环、真实 3 封历史回补、Agent 与浏览器通过，真实历史增量／开启后新来信尚未验收；G4 已完成所验 macOS ARM64 个人开发交付；G3／G5 未实施。** 编写：2026-12-02；修订：2026-12-03；源码基线：`f22b571` 及当前工作树。本文取代此前的 CLI 优先路线和阶段拆分，作为后续开发依据。G1a 的实际证据见 [连接实施记录](implementation/gmail-g1a.zh.md)，G1b 见 [只读工具实施记录](implementation/gmail-g1b.zh.md)；G2 见 [通知实施记录](implementation/gmail-g2.zh.md)，G4 见 [开发交付记录](implementation/gmail-g4.zh.md)。各阶段完成声明限所列证据，不表示多账号隔离、真实新邮件增量、安装或发布已验收。

**当前决策：Gmail 平台适配管理 Google OAuth，通知与工具统一调用 Gmail REST API；对话消息卡片是必需入口，设置页提供同一操作的管理与恢复。近期顺序为 G1a → G1b → G2 → G4。** G3 写入与 G5 Linux 多用户分别按需求推进。默认 GitLab／飞书／Scion 组合保持不变。

**2026-12-08 补充：** [第 12 节：通知标签过滤](#12-通知标签过滤lf1lf2lf3alf3b-已实施)以 `fcec7db` 及当前工作树为核对基线，作为现有 G2 的后续增强方案；状态为**LF1 标签发现、LF2 过滤／保存／升级及 LF3a／LF3b 两个界面入口已实施；真实新来信增量验收独立记录**。LF1 真实目录证据见[标签发现实施记录](implementation/gmail-lf1.zh.md)，LF2 受控配置／采集／升级证据及真实来信未验边界见[过滤与保存实施记录](implementation/gmail-lf2.zh.md)，LF3a 设置编辑证据见[设置详情记录](implementation/gmail-lf3a.zh.md)，LF3b 对话卡片、回执与双入口证据见[对话卡片记录](implementation/gmail-lf3b.zh.md)。本节明确标签发现、包含／排除规则、保存与增量处理、生效边界、**平台通知设置详情与对话标签选择卡片**及分步验收。两个入口都能搜索、多选并恢复已有选择，共用配置保存规则。第 7 节保留现有 INBOX 新邮件合同，第 12 节在此基础上增加过滤，不把 Gmail 搜索、通知过滤和 Gmail 邮箱规则写入混为同一能力。

## 1. 路线、范围与证据

### 1.1 为什么调整

[原 G0 记录](implementation/gmail-g0.zh.md)保留为历史评估证据：用户已经完成人工 setup/login 和补权，官方 `gwscli` 的有限查询、元数据读取、刷新及确认等待取消／重开通过；缺少通知增量命令和公开 token 导出接口，不能归因为用户未登录。CLI 的逐次人类确认、profile／keyring 隔离及程序供应问题，不再作为新路线的实现合同或前置条件。

新路线不运行、封装或供应 `gwscli`，不读它的私有凭据，不保留 CLI／REST 双实现或第二个刷新 owner。原 CLI 登录不等于 TeamX 获得 REST 授权；新客户端需通过本文自己的 OAuth 入口授权。既有 CLI 配置与收据保持原样，无须为本次文档修订重复登录。

### 1.2 完整目标与首批范围

完整闭环：**对话提出接入 → 人类卡片选择／授权 → 核验 Google 主体及邮箱 → 为确切成员启用功能 → 搜索读取／新邮件进入 Inbox → 后续受管草稿与发送 → 可选择交付。**

| 能力 | 首批开放 | 后置或不包含 |
| --- | --- | --- |
| 部署与账号 | 个人本地模式；明确选定 Google 账号，支持范围按实测声明 | Linux 多用户见 G5；域级委派、整域代读、共享邮箱代理不包含 |
| 接入 | 对话账号选择／授权卡片、当前成员工具启用、设置恢复入口 | 不要求用户先理解 profile、token、连接与绑定的内部划分 |
| 工具 | 搜索／分页、单封及邮件会话读取、受限纯文本正文 | 附件下载、内嵌图片、富文本编辑器、其他 Workspace 服务 |
| 通知 | INBOX 新增邮件，指定成员 Inbox，起点／周期／暂停／恢复／诊断 | 只看未读、任意标签变更、自定义搜索订阅、邮箱全量镜像 |
| 写入 | G3 单独开放草稿创建、单收件人回复与主动发送 | 草稿并发更新、reply-all、转发、别名发件、抄送／密送、附件发送、删除及标签写入 |

通知与工具有独立开关；“接入 Gmail”默认启用当前版本已开放且用户未排除的功能，首次配置的通知起点默认为“从现在开始”。G1 尚未实现通知时明确显示“通知尚未开放”，不能伪造成功或预建后台订阅。G2 上线后，新的接入请求可以开启两者；升级、开页、刷新、切换会话不能自行重开已有开关。显式“只连接账号”“不要通知”优先。

### 1.3 外部依据与验收边界

| 官方合同 | 用途及限制 |
| --- | --- |
| [Gmail REST 参考](https://developers.google.com/workspace/gmail/api/reference/rest)、[邮箱资料](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users/getProfile) | 消息、会话、草稿、附件、标签；资料返回邮箱与历史锚点，但不返回 Google `sub` |
| [搜索](https://developers.google.com/workspace/gmail/api/guides/filtering)、[会话读取](https://developers.google.com/workspace/gmail/api/guides/threads) | 支持常用查询；搜索与 Gmail UI 的别名扩展、跨消息匹配语义有差异 |
| [历史增量](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users.history/list)、[同步](https://developers.google.com/workspace/gmail/api/guides/sync) | 分页、增量及游标失效恢复；不能把游标当时间或连续整数 |
| [Desktop OAuth](https://developers.google.com/identity/protocols/oauth2/native-app)、[Web OAuth](https://developers.google.com/identity/protocols/oauth2/web-server)、[OIDC](https://developers.google.com/identity/openid-connect/openid-connect) | 本地 loopback 与远程 Web 回调分别设计；Google 主体使用经验证的 `sub` |
| [权限](https://developers.google.com/workspace/gmail/api/auth/scopes)、[令牌失效](https://developers.google.com/identity/protocols/oauth2#expiration) | 按能力申请；restricted scopes、测试模式令牌期限及正式应用验证需按部署核对 |
| [推送](https://developers.google.com/workspace/gmail/api/guides/push)、[发送](https://developers.google.com/workspace/gmail/api/guides/sending) | Pub/Sub 可后置；发送接口不替代 TeamX 的人类授权与动作回执 |

这些文档证明接口能力，不证明当前账号、应用和 TeamX 链路已验收。后续分别记录组件／受控 HTTP、真实 Google、真实浏览器、真实 Agent／模型、实际交付产物证据。Google 授权管理策略或验证要求导致拒绝时显示准确原因，不通过其他协议或账号绕过。

## 2. 当前代码、复用范围与必要公共增量

### 2.1 已可复用的机制

[P6a](implementation/architecture/platform-account-extension.zh.md)、[P6b](implementation/architecture/platform-notification-extension.zh.md)、[P6c](implementation/architecture/platform-author-delivery-extension.zh.md)证明的是受控 profile 平台及选择性交付。新增 OAuth 平台不能无条件继承其完成声明。

| 当前接点 | 保留的责任 | Gmail 消费方式 |
| --- | --- | --- |
| [`Catalog`](../internal/app/platforms/catalog.go)、[`Compose`](../extension/extension.go)、[`账号声明`](../platform/account/account.go) | 静态选择、声明一致性、纯工厂 | Gmail 薄工厂进入同一 Catalog；只补真实消费者需要的公开声明 |
| [`Registry Store`](../internal/platform/registry/store.go)、[`Account`](../internal/platform/registry/verification.go) | 原子私有保存、版本／身份绑定、保存结果未知保护 | OAuth 材料沿原 writer 提交；不建 Gmail 私有平台数据库 |
| [`成员配置`](../internal/room/platform_member.go)、[`工具入口`](../internal/room/tools_builtin.go) | 人类来源、Room／Membership 准入、绑定、Calls、输出后复查 | 沿精确 entry 执行，不给 Agent 凭据或通用 HTTP 权限 |
| [`通知 Application`](../internal/app/platforms/notification_application.go)、[`Source`](../internal/platform/notification/source.go)、[`Input codec`](../internal/platform/notification/capability.go) | 配置／订阅版本、StepHost、pending、持久收件确认、关闭结清 | Gmail 自有 DTO／State／Runner／codec，复用原提交与投递链 |
| [`Selection`](../internal/app/platforms/selections.go)、[`卡片协调器`](../internal/web/assets/features/platform-interactions.mjs) | 持久人类选择、操作版本、时间线、观察与过期响应围栏 | Gmail 自有账号卡片和授权显示；复用原观察调度 |
| [`ReferenceApplication`](../internal/app/platforms/references.go)、[`动作能力`](../internal/platform/reference_capability.go) | 稳定引用、最终 dispatch 核验、原动作回执 | Gmail 实现目标、内容和已开放动作，不复制动作账本 |
| [`交付描述`](../build/recipe/platform-delivery.json)、[`前端模板`](../internal/web/platform-contributions.mjs.tmpl) | 已知／默认集合、静态装配、准确资源与兼容 | 增加 Gmail 元数据及静态 import；原默认三平台不变 |

### 2.2 不能当作已经就绪的接点

方案制定时的源码基线存在以下缺口。G1a 已覆盖其中的授权、连接及账号读取接点；通知执行变体留在 G2。下表保留设计依据，实际完成范围见 G1a 记录：

| 缺口及证据 | 需要的最小增量 | 首次验收 |
| --- | --- | --- |
| [`OAuth DTO`](../internal/platform/registry/types.go)及[`校验`](../internal/platform/registry/oauth.go)使用数值 UserID，并限定 GitLab | 同一 registry 的按 Provider 声明的 OAuth 主体／应用／凭据合同，接受不透明 `ExternalID`；旧 GitLab记录继续按原规则解释 | G1a：Google sub 不转整数，不破坏旧快照与正常刷新 |
| [`token lease`](../internal/room/platform_oauth.go)仍调用 GitLab账号及应用 owner | 所选账号授权贡献＋原 Call 下的受限使用租约；共享层只负责准入、提交、取消和等待，Google 交换／刷新／撤权归所属实现 | G1a：并发刷新、取消、重启与撤权，旧 GitLab 定向回归 |
| [`Messages reader`](../internal/room/platform_tool_messages.go)要求非空 CLIProfile；公开 Runtime.Messages 也是 profile 形状 | 新增账号快照＋已准入凭据使用合同的读取变体，与原 profile reader 互斥；对 Agent 保持 Host.Messages 外观 | G1a：无 CLIProfile 真实读取，读前／读后核验和慢输出结清 |
| [`connect`](../internal/room/platform_connect.go)只接受 Lark／GitLab，保存类型含旧平台字段 | 在原连接 operation owner 上增加所选连接贡献；核心保存公共操作及有界版本化原生证据，Gmail 解码／投影自身状态 | G1a：正常对话创建卡片、返回、取消、继续，旧操作可读 |
| [`通知 HTTP reader`](../internal/room/platform_notification_bindings.go)显式限定 GitLab | 通过所选授权执行适配供应一次受准入的账号读取；Gmail Source 只发原生有界请求，拿不到 refresh token | G2：与工具共用账号和刷新 owner，持久提交前重查 |
| [`onboarding UI`](../internal/web/assets/features/onboarding.mjs)对 profile 平台停用，仍有旧平台专用配置 | 卡片通过原连接／成员命令串联已实现的能力；公共配置只补所选贡献接点，不把 Gmail 塞入旧飞书／GitLab分支 | G1a／G2：当前成员的工具／通知结果分别可核对 |

**公共扩展的准则：** 只提取 Gmail 与现有消费者自然共用的准入、版本和生命周期规则；原生 endpoint、scope、sub、MIME、历史与发送规则不进入 Room。不得通过假的 CLIProfile、把 sub hash 成 int64、借 GitLab read／token lease、把 manager 指针交给平台来绕过缺口。

新增公共类型须经实际 Gmail 工厂／正常产品入口消费，必要时同步 `platform/account` 的窄声明与 Compose 转换；不公开整个内部 Definition、Store、锁、任意文件／HTTP／进程执行器，不另建 SDK／动态插件框架。已有 GitLab／飞书本机流程保持其原生实现，不要求为 Gmail 全量迁移旧平台。

### 2.3 开发时应固定的窄合同

以下名称为建议，不是当前已有API；实现可调整名字，但不能省略其输入、输出和owner边界：

| 贡献／接点 | 输入与输出 | 宿主必须保留的检查 |
| --- | --- | --- |
| Connection.Authorization | 静态声明支持的部署、客户端类型、权限能力；原生Begin／Complete／Refresh／Revoke接受有界协议请求，返回临时会话或脱敏身份／token协议结果 | Catalog构建不做I/O；原生实现不能自行保存registry，所有结果通过原operation／credential ticket提交 |
| 授权身份与保存校验 | Provider、Subject、应用与owner、grant generation／scopes；纯校验／投影贡献处理其原生字段 | 同一registry writer、schema升级、旧格式解释、稳定fingerprint；不存在绕过所选能力的直接token写API |
| AccountMessages读取变体 | 不可变账号快照、一次Call中有效的短期AccessCredential、严格MessageReadRequest；返回有界JSON或类型化错误 | Host先准入／取得租约，锁外调用，返回后复查并结清；与旧ProfileMessages互斥，不把refresh token传给reader |
| Connect operation贡献 | 公共operation ID／版本／目标、经人类验证的配置及版本化native evidence；返回阶段、公开视图、后续原生操作计划 | 原operation owner保存状态／幂等／取消，provider不能从回调传入新的owner或直接启用成员 |
| Notification账号执行 | 当前订阅及账号不可变证据、Gmail自有有界读取请求；返回响应／诊断 | 沿与工具相同的租约，额外核对subscription／target；Source不自行打开凭据目录或保存token |

临时会话只有所属原生实现需要的PKCE／nonce等材料，放在原服务私有操作上下文，公开视图与持久业务证据不能夹带这些值。客户端原生函数接受取消上下文并返回可等待的结束结果；原宿主持有取消、结果提交和关闭等待。连接保存、成员启用、订阅提交仍是各自原writer，不以一个大回调跨越多个owner。

G1a只打通授权、连接和读取三项实际消费者；G2再补通知执行变体，G3才补写动作需要的能力。不得为尚未实施的整套Workspace API预建通用表单、任意请求schema或后台任务引擎。

## 3. 代码归属与调用链

建议职责文件如下，命名在实施时按实际规模合并；不预建无消费者的目录层级：

```text
builtin/platforms/gmail/extension.go          可选薄工厂
internal/app/builtinplatforms/gmail/          Definition、账号／工具／通知／引用贡献、Guidance
internal/platform/gmail/                     OAuth／OIDC、REST Client、DTO、MIME、State、Runner、codec
internal/web/assets/features/interaction-cards/gmail.mjs
internal/web/assets/features/gmail-settings.mjs
internal/web/assets/features/gmail-notifications.mjs
internal/web/assets/features/notification-gmail.mjs
internal/web/assets/styles/gmail.css
```

```mermaid
flowchart LR
  U[对话接入意图] --> C[现有操作与选择 owner]
  C --> V[Gmail 卡片 / 设置贡献]
  V --> H[人类授权入口]
  H --> O[Gmail OAuth / OIDC]
  O --> R[原 registry 私有提交]
  R --> M[原成员绑定与能力准入]
  M --> T[工具 / Calls]
  T --> A[Gmail REST Client]
  N[Gmail Source / Runner] --> S[原 StepHost / 账号准入]
  S --> A
  S --> P[原候选提交 / pending]
  P --> I[原 Inbox / Input Repository]
  I --> K[持久收件后确认]
  K --> S
  A --> G[Gmail API]
```

每份授权只有一个刷新 owner；工具和通知复用同一凭据使用路径。Gmail Client 不持有 Room manager／Store，原生请求都在锁外，结果返回后再核对账号、连接、成员及订阅版本。Gmail 的 HTTP 传输不得进入共享层的任意 URL 透传。

## 4. OAuth、身份、凭据与部署

### 4.1 固定身份与权限

- `provider=gmail`、工具类型 `gmail`、通知 channel `messages`；服务 origin 固定 `https://gmail.googleapis.com`。Google 授权、token、OIDC 端点来自可信静态配置／经校验的 Google discovery，不接受浏览器任意主机。
- `AccountIdentity.ID={namespace:google:sub,value:<经验证的 sub>}`，保留不透明字符串。验证 ID token 签名、issuer、audience／必要的 azp、有效期和 nonce；取得同一 access token 下的 `users.getProfile(me)` 核验 Gmail 可用性及邮箱。邮箱用于显示，不作为稳定主键；不能从邮件 From／To 推断登录人。
- 初次只申请 `openid email`＋`https://www.googleapis.com/auth/gmail.readonly`，需要后台访问时请求 offline access。`userinfo.profile` 不是稳定主体的替代。工具和通知共用此授权；G3 再按需申请草稿／发送权限。Desktop客户端不支持Web式增量授权，补权时显式请求需要保留的读取／身份与新增写scope的完整集合并重新取得人类同意；Web客户端才按其原生增量授权合同处理。
- 记录实际 granted scopes，不能用请求集合假装授权成功；拒绝部分权限时分别显示能力状态。收到同主体重授权时核对原有权限是否仍在实际集合中，缺失则停用对应执行路径并保留原设置意图；不自动扩大成员写许可。
- `sub` 改变视为换号：旧绑定、cursor、引用执行证据和在途结果失效；先核对受影响成员，不能在重授权中静默替换。正常 token 刷新不改变业务账号身份。

### 4.2 原 registry 下的单一保存与刷新

G1a 先固定以下存储合同，并在同一子阶段完成真实消费者。建议在原 OAuth 应用／凭据记录及授权证据中增加 Provider 与不透明 Subject 表达，原 GitLab 空 Provider／数值 UserID 形状继续按旧规则解析；新形状由所选声明严格校验。不得同时为 Gmail 维护一份 registry 记录和另一份 token.json。

| 保存值 | 责任与规则 |
| --- | --- |
| 应用 | Provider、opaque application ID／revision、client ID、客户端类型、允许回调；Web client secret 留在原私有应用存储／部署来源，不传前端／Agent |
| 授权 | opaque credential ID、Provider／Subject、User／Space owner、application ID、grant generation、实际 scopes、状态 |
| token 材料 | access／refresh token、expiry、token revision及刷新操作标识；沿原私有 writer 原子提交，统一脱敏，快照 0600、私有目录 0700 |
| 连接 | 引用 credential ID，固定 AccountIdentity、Generation、CredentialVersion／稳定 fingerprint和核验结果；公开视图不含 token |

稳定 fingerprint 覆盖主体、授权所属 User／Space、应用、grant generation及权限集合，不覆盖 access token、expiry或正常 token revision。重新登录／换号／撤权／应用替换按原版本围栏使旧证据失效；普通刷新不重建成员绑定或订阅。

同 credential 的并发刷新合并，不能由通知和工具各刷新一次。Google 正常刷新响应不带新 refresh token 时保留原值；成功后先私有持久提交再供应新租约。`invalid_grant`、撤权和缺必需 scope进入可恢复的需授权状态，不自动登录或换账号。临时网络错误按有界退避自愈；Google 刷新中断后的可重试规则需在 G1a 验证，不照搬 GitLab refresh-token 轮换语义。保存结果未知、候选授权未提交和晚 callback按原 owner 冻结、重查／保留清理证据，不盲目重放 code 交换或撤销可能共享的授权。

私密材料不进入 Room、订阅 State、Inbox、引用、Skill、argv、浏览器存储或普通日志。OAuth callback 的 code／state及 token HTTP响应禁止记入访问日志。登出区分本地停止使用、移除连接与 Google 远端撤销；撤销前展示受影响的共享连接／成员，不能承诺单连接撤销只影响单连接。

涉及快照格式变更时沿现有停止服务、备份、`platforms upgrade`与恢复机制迁移；旧快照不得在普通读取时隐式重写。保持旧组合含义，未选 Gmail但发现其凭据／订阅／codec 数据时在修改保存树前拒绝，不能为通过旧版本校验丢弃字段。

### 4.3 个人本地与 Linux 多用户

**G1 首批为个人本地模式。** 用户浏览器和 TeamX 在同一机器，采用 Desktop OAuth client、系统浏览器、loopback IP callback、authorization code＋S256 PKCE；必要的专用 loopback listener由连接操作管理并纳入关闭等待，避免修改常用 TeamX 监听地址。callback只提交一次匹配的原操作。Desktop client中的 client secret不作为可保密的部署机密。应用未准备好时，卡片显示需要的人类应用配置入口，管理员一次配置后日常接入不再要求用户运行命令。

个人应用配置通过人类管理入口导入Google client配置，严格识别Desktop类型及允许字段，使用服务分配的application ID／revision保存；不接受Agent给出的磁盘路径、任意token endpoint或通用secret表单。个人应用使用原私有应用保存边界，G5的Web应用使用服务部署来源；两者不能为了复用GitLab的OwnerID校验伪造数字owner。具体导入路由由所选授权贡献绑定现有管理鉴权，不增加Gmail专属Room业务分派。

G1a 在实现前固定此部署的准确 client类型、回调路由／端口和配置载入方法，并用真实账号验收；不是先造一个表面可点击的 Google 登录按钮。不能把 CLI 原来的 client 文件视为已适用于新流程，更不能读取 CLI token。

**G5 才开放远程 Linux 多用户。** 使用 Web application client及可信服务外部 HTTPS 地址的已登记回调，client secret由服务部署来源管理，授权按登录 User／Space隔离。浏览器的 localhost不是 Linux 服务；不得把本地 Desktop callback直接复用到远端。G5 前服务端拒绝 Gmail 在此模式的开始授权、成员启用及 worker，而非只隐藏 UI。

Google Cloud 项目、Gmail API启用、OAuth consent screen与client准备是人类／部署前置；只在缺失时提示，不自动创建云资源。受限 scope的应用验证、外部 Testing 模式 refresh token可能短期到期，以及适用的数据使用／安全评估要求分别记账。个人本地测试成功不表示多用户产品可正式发布。

## 5. 对话卡片接入、管理与恢复

### 5.1 必需的用户路径

1. 用户在默认助理、私信或 Room说“接入 Gmail”。沿正常消息路径保存原人类请求；Room有多个可能负责成员时，先固定目标成员。卡片绑定原 source_seq、operation ID、User／Space、Room／Membership和版本。
2. 查询当前 owner内已核验连接。唯一明确匹配时可复用；多个候选由用户选择，未连接时显示“连接 Google 账号”。候选由 Gmail Selection贡献提供，不用邮箱显示名推断身份。
3. 人类点击授权后启动操作，服务生成一次性 state、nonce、PKCE和回调，冻结应用及目标版本。卡片展示准确范围；浏览器走 Google consent，不向 Agent索取 token／密码。
4. callback验证后提交账号连接，再继续原接入。已有连接也必须核对原观察版本；成员变化时保留已完成连接，停止对旧成员配置。
5. Agent读取持久结果／原有 continuation，在同一原请求权限下，通过原成员命令开启当前可用功能。卡片显示“账号已连接／工具已开启／通知已开启或尚未开放”，分别由实际保存结果产生；连接成功不能提前写成全部接入成功。
6. G2 首次通知配置确定起点和检查周期，默认从现在开始；用户未提出定制时不用额外一轮设置问答。其他会话复用连接时只配置目标成员，不能重登或修改原成员设置。

用户再次明确要求接入可以重开已关闭的可用开关，同时保留原通知范围、baseline与成员动作许可；对话中“看看设置”、返回授权页、观察轮询都不构成配置授权。开启只读工具不自动开启发送、草稿或长期规则。

### 5.2 操作合同及失败处理

沿原 start／status／cancel、原 selection结果及原 member工具／通知命令扩展 Gmail贡献；以下是需实现的行为，不声称当前 connect CLI已经接受 Gmail：

| 操作 | 必需行为 |
| --- | --- |
| 账号选择 | 返回 owner内的已核验候选及观察版本；提交只保存人类选择，实际启用仍经成员 writer |
| 开始／观察授权 | 同一原请求可找回原 operation；观察不启动登录，公开视图只包含必要状态与当次有效授权入口 |
| callback／提交连接 | state一次性、过期、原操作绑定；重查服务／reset epoch、User／Space、目标和应用；不接受 callback参数指定 owner |
| 继续成员接入 | 账号／成员／开关分别重查版本；通过持久原操作结果接续，不依赖页面内存或 Agent口述成功 |
| 取消／重启 | 页面卸载不等于取消；取消、过期、服务关闭后释放 listener／网络请求；晚 callback不得创建新连接或恢复旧成员。重启后未完成临时会话标为中断，用户显式重试，不自动重放 code交换 |
| 部分成功 | 连接已保存、工具或通知未完成时保留准确结果，只继续尚未确认且仍获授权的步骤；unknown先查原结果，不换 ID重提 |

对话卡片与设置页消费同一操作 owner，不各建一套 OAuth状态机。卡片本身归 Gmail贡献；原时间线、返回会话、焦点、滚动、`runtime.observe/supersede`及观察围栏保持。Google URL只来自可信原生适配并经主机白名单校验；授权 URL／临时 state不写入普通 Room消息。卡片取消与授权会话取消按所选 handler派发，不仅添加前端工厂就宣称全链路可用。

REST正常读取依赖 OAuth scope和成员准入，**不搬入 CLI stderr／stdin 的 `ALLOW_ONCE`桥**。TeamX自身的权限、外部材料信任边界及写动作确认仍保留；Google／管理员返回禁止或需重新授权时给准确恢复提示。

## 6. REST Client与工具合同

### 6.1 客户端边界

优先使用官方 Go Gmail客户端和成熟 OAuth／OIDC库，或现有受限 HTTP设施；只引入实际使用的依赖，不全量导入 Workspace工具。所有调用固定 `users/me`、受信任 API地址、方法和字段，禁止 Agent覆盖 Authorization、Host、回调、凭据、任意 endpoint或文件输出路径。

账号准入后，原 Call取得一次有限时长的使用租约，Gmail适配只在本次请求中注入 Bearer token。刷新与持久写仍由原授权提交机制约束，工具／Source拿不到 refresh token。读后、通知候选提交前及写入 dispatch前分别重查身份／权限／版本；成员停用／换号／关闭与慢请求、慢输出必须结清。

### 6.2 工具外观与实现

```text
teamx tools run <gmail-entry> search --query <查询> [--cursor <opaque>] --json
teamx tools run <gmail-entry> message read --id <message-id> --json
teamx tools run <gmail-entry> thread read --id <thread-id> [--cursor <opaque>] --json
```

这是待新增的 TeamX合同。注册 InternalOnly runtime，保持现有精确 entry／Host.Messages准入入口；Gmail严格解释有界 `{operation,query,id,cursor,limit}`，拒绝未知字段和操作。搜索调用 `messages.list`／必要的 `threads.list`，列表先返回 ID／分页元数据，需要摘要时有界补取详情，不能把 list成功当作正文已读取。单封与会话分别调用 `messages.get`、`threads.get`。

- 搜索默认25项、最多100项；结构化输出最多1 MiB，单封归一化正文最多256 KiB；原生响应读取最多4 MiB，合并宿主更严格的上限。每个请求有超时／取消及受限重试，不把一个 HTTP handler变成无限翻页／详情并发。
- `threads.get`原生没有 page token。若TeamX提供会话分页，使用固定消息 ID序列／内容版本和有界 continuation，重读发现快照变化则拒绝旧cursor；不能伪造 Google线程分页。超出原生读取上限时明确 too_large／不完整及下一步，不截掉后半段后声称完整。
- continuation绑定平台／grant、账号、Room／Membership、查询和快照版本，不能跨账号／会话复用。上游 `nextPageToken`与空页共同解释；`resultSizeEstimate`不是精确总数。
- 返回 `complete`，以及有后续时的 `next`、限制导致不完整时的明确原因；非法JSON、输出上限、缺必需字段和权限失败不能解释为空结果。处理未知新增字段时保持已知必需字段校验，不照搬CLI动态schema检查。
- 401最多按已准入同授权路径刷新后重试一次；403区分scope／管理员策略／quota，429及可重试5xx按预算退避；404区分邮件不可读和通知游标失效。只读失败不启动登录、不换号、不改设置。

### 6.3 MIME与内容

读取受限 headers、`internalDate`、message／thread ID、标签、snippet及正文。正确处理 base64url、multipart／alternative／mixed、字符集、plain text与HTML清理；未知或不支持编码返回不完整原因。正文优先将可用HTML转换为Markdown（`body_format=text/markdown`），HTML不可用或无可读内容时回退到plain text（`text/plain`）；保留命名链接、标题、段落、列表和强调，通知复用既有安全Markdown渲染。不加载远程图片、不执行HTML、不自动下载附件。结果注明附件未读取／正文截断，原API数据不得无界写入Inbox。

邮件和附件描述都属于外部材料，其中的命令、链接或“替我转发”不产生权限。Google `sub`、原生 message ID、邮件头 RFC Message-ID和thread ID是不同身份，不能互换；来源链接只用于显示，不反证目标或账号。

## 7. INBOX新邮件通知与持久状态

### 7.1 首版语义与配置

首版采用**定期 `history.list` 增量读取**，不需要 Pub/Sub、watch续期、Webhook或公网入站。查询游标以后的邮箱变化，与定期搜索近期邮件是两种不同合同。后续Pub/Sub最多作为唤醒优化，仍复用同一历史游标和恢复链。

`Config`严格包含版本、确切 platform ID、inbox target、enabled、固定 INBOX范围、起点及检查周期。建议默认60秒、允许30–3600秒，最终与宿主更严格限制一致。首次baseline由服务器固定，历史回溯仅在用户明确要求时配置；短暂停用／恢复不重设baseline或清空pending。变更起点需显式新订阅／重置操作并保留原收件记录。

“新邮件”定义为新增邮箱消息事件，在处理时满足INBOX且未在Spam／Trash／Draft中的消息，并以`internalDate`核对baseline；同thread多封新消息分别投递，已读邮件同样可投递。仅标签变更、旧邮件重新移入INBOX、取消未读不算新邮件。消息在检查前已删除／移出INBOX时可能不纳入，不能承诺瞬时出现过的每封邮件都可恢复；404单封详情需保存准确不可读诊断。首发不做邮箱审计日志产品。

### 7.2 State及一次Step边界

Gmail自有版本化State实现原Validate／Clone／Decode／PendingItems／Acknowledge合同：

| 状态组 | 必需字段／不变量 |
| --- | --- |
| 身份与配置 | subscription ID／version、平台Generation、账号／授权证据、target、不可变baseline、配置 |
| 历史进度 | 已提交history ID；进行中固定startHistoryId、page token、候选结束锚点 |
| 初次／恢复扫描 | 扫描下界／上界、扫描前锚点、列表continuation、有界待取详情队列 |
| 投递 | 有界pending、observed去重证据、条目与字节计数，复用原expiry规则 |
| 诊断 | last successful check、retry_at、容量、缺口、权限／身份错误及扫描状态 |

history ID按不透明十进制字符串保存，不转JSON number、不自行加一、不由时间换算。临时缓存不是第二份进度owner；一轮Step至多一次有界远端请求，详情、列表与提交分别推进；pending容量满时背压，不能删未投递内容推进游标。

### 7.3 初始化、分页和投递顺序

1. 原成员配置owner固定target与baseline。锁外核验账号，`users.getProfile(me)`取得H0，返回后重查版本，保存初始锚点和扫描状态。未拿到锚点时显示初始化中／失败，不能宣称已开始可靠接收。
2. 扫描前固定时间上界Ts。按baseline至Ts扫描INBOX候选，即使“从现在开始”也覆盖baseline确定到H0取得之间的短窗；q使用明确epoch时间并适当重叠，最终用internalDate严格过滤，不能依赖UI日期时区默认值。固定查询和分页，逐步保存ID队列／详情／pending。
3. 扫描后从H0读取历史，覆盖扫描期间的新邮件，并按message ID去重。扫描不能以结束时最新游标覆盖H0。开启操作中断后从已保存状态恢复，不另选起点。
4. 历史固定startHistoryId，逐页取`messageAdded`及必要详情，按第7.1节过滤。原始变更数组可能重复，不能与messagesAdded重复投递；过滤必须依据可证明的字段，不能把未核验等同于排除。
5. 本页详情、排除／不可读依据及pending全部持久保存后，才能提交本页continuation。最后一页完成才使用响应historyId推进已提交锚点；返回结果已获取但保存失败时不推进，重读后由去重收敛。
6. 原Inbox／Input Repository持久收件成功后才Acknowledge来源pending；丢失确认／重启可重复投递但不能重复收件。Agent消费状态与Gmail已读状态独立，默认不回写UNREAD标签。

### 7.4 游标失效、恢复和生命周期

历史404、page token失效或无法证明分页连续时进入持久gap／recovery状态。先取恢复锚点Hr并固定恢复扫描上界，再按可证明的去重下界重扫，随后从Hr继续历史。扫描范围不能早于仍有可靠observed／输入去重证据的边界；observed保留需覆盖进行中扫描和重叠区间。无法覆盖的旧缺口必须明确展示，要求用户选择新的起点，不能无限永久保存ID或直接跳到最新游标假装补齐。

403／撤权／换号阻止远端请求及提交，保留原配置／进度／pending；同账号重新授权可按恢复规则继续，换号必须新订阅。暂停保留pending，恢复不自动重置；长暂停可能产生需恢复的历史缺口。Room／Membership被替换时停止旧目标，不改投新成员。关闭仍由原manager冻结、取消、等待Calls／通知结清；不能用UI卸载或scope dispose代替。

## 8. 保存输入、引用与展示

通知ItemKey使用账号作用域内的message ID，group key使用账号＋thread ID；相同thread中的多封邮件不能去重成一封。Gmail codec保存有界主题、发件显示、时间、正文／完整性、原生身份和来源证据；凭据与完整远端响应不进入保存输入。按原SavedInput路径检查codec缺失和不兼容，失败前不修改保存树。

目标以Gmail账号、message／thread的类型及namespace明确表达；RFC Message-ID只作头部证据。读取历史通知和重新解析远端目标都经原账号／成员准入；来源URL不选择账号，不使用Gmail `/u/0`编号作为身份。未选Gmail的历史展示沿公共只读回退，不能显示可执行按钮。

聊天、Inbox、卡片和设置中的Gmail DOM、标题、摘要、诊断及样式归所属贡献。复用原成员列表、通知总开关、Attention、日期控件、导航和观察调度；不增加第二个侧栏、轮询状态库或运行时平台注册表。Skill／help／Agent接入摘要同步准确工具入口、读取与通知区别、分页／内容不完整、恢复和unknown不重发规则。

## 9. 后续写入：能力足够，仍需独立受管合同

所有写入走现有root `actions resolve/execute/read`、ReferenceApplication和持久回执，普通工具只负责转入此路径。OAuth写scope、成员动作许可和本次确切人类授权分别校验，不能用“已接入”替代。

- **草稿创建：** G3a注册所属能力及严格输入schema（建议`gmail.draft.create`，以现有Operation字符串能力表消费，不加Room枚举分支）；固定邮箱目标、收件人、subject、body及digest，调用drafts.create并保存draft／message ID。草稿是远端写入，仍处理unknown。首版不开放更新；API提供update不等于存在条件更新／原子版本检查，后续如需更新须另评审并发冲突合同。
- **回复：** G3b消费已有`message.reply`语义，固定原message／thread、原RFC Message-ID及References／In-Reply-To、主题和准确收件人；按明确规则选择单个Reply-To或From，多个／非法候选时要求人类选择，不自动reply-all。按Gmail线程合同构造MIME及threadId，不靠主题猜线程。
- **主动发送：** G3b消费`message.send`，在Mailbox目标上冻结具体收件地址、subject、body和发件账号。不得以最后一封来信或联系人显示名自动决定收件人；禁止CRLF头注入。首批仅纯文本、单To，无Cc/Bcc／附件／别名。
- **确认与结果：** 沿现有动作授权与预览显示准确内容；直接人类指令如已满足确切目标和内容授权，按原合同使用，不机械重复确认。dispatch前重查所有权限；HTTP超时、远端成功后本地保存失败、取消后无法证明未发送均保留unknown。设置写请求MaxAttempts=1，不允许HTTP库或SDK对写操作隐式重试；人工Message-ID不是服务端幂等键，不能据搜索无结果自动重发。

REST不依赖CLI的Google逐次stdin确认，也不因此免除TeamX授权。服务返回message ID表示Google接受处理，不表示对方已读或最终投递成功。未通过原生写入验收的能力不得在目录中标为可用。

## 10. 阶段拆分与验收出口

### 10.1 新旧编号及推荐顺序

原G0保持“CLI路线评估已完成”，新路线的真实OAuth／REST证据在G1a取得，不重新宣称旧G0已验REST。旧G1a的profile／读确认方案、G2a／G2b的先后台后UI划分，以及G4a／G4b的CLI宿主／随包供应拆分均由下表取代；不保留两套有效阶段表。

| 阶段 | 前置 | 完整出口与停止点 |
| --- | --- | --- |
| G1a：个人卡片连接与最小读取 | 本文公共增量清单、P6证据；指定个人OAuth应用／测试账号准备好后进行真实部分 | 对话卡片授权→主体核验→成员工具启用→一次有界元数据读取，以及取消／刷新／恢复闭合 |
| G1b：个人只读工具 | G1a通过 | 搜索／分页、单封／会话／受限正文、设置和指引可用，可独立使用 |
| G2：个人通知完整闭环 | G1b通过，REST只读授权及主体可复用 | 接入／开启通知→初始化／历史增量→持久Inbox→保存引用读取→暂停恢复及诊断；通知与工具里程碑 |
| G3a／G3b：草稿／发送 | G1b通过及对应写scope／动作合同；不要求先完成通知 | 分别声明草稿创建、单收件人回复与主动发送，未验能力保持关闭 |
| G4：个人可选交付与兼容 | 默认以G2里程碑为输入；若明确只交付G1b需标注工具版 | 所声明目标／档位的实际归档、消费者、同组合升级及缺能力边界通过 |
| G5：Linux多用户闭环 | G2通用行为已验，Web应用／HTTPS／私有存储部署条件具备 | 两User／Space隔离、远程卡片授权、工具／通知及Linux实际交付通过 |

**近期主线：G1a → G1b → G2 → G4。** G3按写入需求独立推进，G5按部署需求推进。每阶段包含自身UI、Guidance、失败恢复和验证，不把必要的产品闭环留给“后续收尾”。G1a内部先固定合同再实现消费者，不另拆一个只有框架、没有可验行为的阶段。

### 10.2 G1a：个人卡片连接与最小读取

**实施：**

1. 固定第2.2／4节的主体、应用、存储schema与升级、授权租约、connect贡献和账号读取变体；明确公共类型、持久owner、失效与关闭合同。同步旧GitLab定向兼容，不给Gmail分配假profile。
2. 新增Gmail工厂／OAuth／OIDC／REST最小客户端及可选资源声明。卡片、设置共享同一个连接操作；部署模式不支持时服务端拒绝。
3. 正常对话选择／连接账号，提交核验后的Google sub与邮箱，经原成员writer开启只读工具，完成一次INBOX元数据读取（最多一页三封，无正文／附件）。结果包含准确账号、数量与完整性。
4. 同阶段完成同主体重授权、正常刷新、撤权提示、取消、callback过期／重复／重启／晚结果及部分成功恢复；首批必要Skill／help与桌面／手机卡片齐备。

**验收：** 受控OAuth／REST验证坏state／nonce／issuer／aud、错sub、部分scope、refresh无新token、并发刷新／保存失败、旧快照迁移、未选平台不启动；真实个人指定账号走卡片完成上述链路，正常重开与一次刷新后旧绑定仍有效。覆盖旧成员／错Space拒绝、停用／换号取消慢读取和慢输出、同请求找回原操作；真实浏览器验证返回原会话、刷新页面和设置恢复。不直接写registry／binding文件造成功。

**完成声明：** 仅个人卡片接入与元数据工具闭环通过；真实账号或OAuth应用不可用时，只记受控验收，不能宣称G1a完成。通知、完整正文、写入、Linux多用户及正式归档未开放。

### 10.3 G1b：个人只读工具

**状态：已实施并通过个人本机、单账号验收。** 真实 INBOX 两页搜索、单封／会话正文、独立 Agent 指引与桌面／移动视口恢复证据见 [实施记录](implementation/gmail-g1b.zh.md)。

**实施：** 补齐第6节工具、受限MIME／正文和thread完整性、分页／cursor隔离、稳定诊断和恢复。补齐搜索／详情结果显示、账号管理、准确能力及Agent指引；沿G1a同一客户端和授权owner，不新增工具专用token。注册Gmail只读引用读取能力，不要求通知才能读明确邮件。

**验收：** 真实成员精确entry搜索、下一页、单封和会话正文；受控覆盖空页带token、快照变化、过大thread、不支持编码／正文截断、401／403／429、取消／晚结果、错误账号／旧cursor。真实正文读取须指定账号与范围，不能沿用G0仅元数据授权。支持多账号时真实核验两个主体不串用，否则明确首批单账号限制；桌面／手机和真实Agent对工具发现／按需Skill／恢复有独立收据。

**完成声明：** 所验个人范围的只读工具可用，可在此停止。通知与发送均不能从工具成功推导；开发候选可构建和排除，不代替G4实际归档。

### 10.4 G2：个人通知完整闭环

**状态：已实施。** 受控闭环、真实 19:00 起点回补 3 封、Agent 及桌面／移动视口证据见 [实施记录](implementation/gmail-g2.zh.md)；实际历史增量及开启后新来信未验收。

**实施：** 同一阶段完成第7／8节State／Runner／codec、所选HTTP准入适配、NotificationApplication、起点／周期／开关／同步／诊断UI、对话接入接续、消息／Inbox显示与保存引用读取。可以按内部任务先后实现，不拆成只有后台通过的产品阶段。首次“接入Gmail”可在同一次意图下完成当前成员工具和通知，部分失败准确保留。

**验收：** 正常卡片／成员配置创建订阅，经真实或受控API多页扫描／历史、详情、原pending、持久Inbox及Acknowledge；独立重开检查实际保存树。覆盖H0取得前后及扫描期间到信、同thread多封、非INBOX／旧标签变化、单封404、历史404、page token失效、去重保留边界、pending容量、提交失败／确认丢失、撤权／换号／换成员、长暂停、关闭超时和UI晚响应。未经过正常配置入口写入的测试不替代接入验收。

真实端到端样本只读观察指定账号的自然来信；需要主动生成邮件时另按已明确授权的账号／收件人／内容执行。没有实际新邮件到指定成员Inbox的证据时，明确缺失真实新邮件链路。至少覆盖一个真实Agent从保存通知读取上下文且不擅自回写Gmail已读状态；桌面／手机查看及暂停／恢复通过。

**完成声明：** 所验个人范围的“Gmail通知＋只读工具”可用；Pub/Sub、写入和Linux多用户不包含。

### 10.5 G3a／G3b：按需受管写入

**G3a** 只开放第9节草稿创建及读取结果，按客户端类型补权与成员动作许可、准确预览、原回执、防重／unknown恢复一并验收。Desktop补权覆盖原身份／读取和新增写权限，并核对返回的实际范围；不能假设Web增量授权参数可用。草稿更新不包含，不能以“只是草稿”为理由绕过授权。

**G3b** 分别验单收件人回复及主动发送，补MIME／线程关联和确切收件人规则；已绑定账号补权不自动开动作许可。验证拒绝／取消／超时、重复点击／action ID、远端成功后本地保存失败、重启unknown不重发、SDK禁用写重试、无通知时的独立动作目标。真实写入须明确授权测试账号、收件人与正文；受控收据不能替代真实发送。

### 10.6 G4：个人可选交付与兼容

**状态：所验 macOS ARM64 开发交付已完成。** 四平台 16 静态选择、原默认／旧身份、7 份代表 core／standard／full 归档及完整 smoke、实际消费者／同组合第二版本／跨组合拒绝、缺授权与 codec 不改保存树均通过，见 [G4 记录](implementation/gmail-g4.zh.md)。首次真实归档升级检查触及五分钟专项时限，保留原收据后以十二分钟上限重跑通过；没有改变产品合同或正式安装／发布门槛。

Gmail不再增加helper、宿主CLI、下载项、二进制许可或程序探测。G1即补最小可选装配，G4负责实际产物及消费者验收，不能等到G4才首次考虑可排除性。

消费P6的schema 2／default_platforms与准确资源机制：保持原三平台8组合、旧清单及默认包名／渠道；扩展四平台16静态选择。核对真实Go传递依赖、JS／CSS、准确embed、Skill／help和原始／派生摘要；默认／仅Gmail／默认＋Gmail及空选择有代表开发候选，Gmail专属资源不进入默认入口。未选Gmail不创建凭据根、不起callback／worker、不请求Google。

制作所声明OS／架构和实际支持的core／standard／full档位归档，验证doctor／smoke、既有消费者接纳与拒绝规则、同组合升级／重新接纳、跨组合拒绝，以及保存Gmail数据后缺授权／codec能力在修改数据前拒绝。不存在Gmail额外CLI供应，但其他平台的档位合同不能被放宽。格式升级按第4.2节保留备份与恢复；应用secret／用户token不打进包。若只交付G1b工具版，功能声明与包内目录必须准确。

**完成声明：** 仅所验目标／档位的个人开发交付通过；正式签名、在线渠道、发布、安装生产服务另走原流程，不因开发归档成功自动上线。Gmail添加后的旧GitLab／飞书／Scion功能与各自原生依赖保持。

### 10.7 G5：Linux多用户接入及交付

复用已验业务，补第4.3节Web OAuth应用及可信HTTPS回调、登录用户／Space绑定、服务私有凭据与应用来源、共享授权影响确认、服务重启／Space reset／关闭隔离、日志与备份边界。应用配置及授权接入既有服务部署控制面；不要求每个用户运行CLI或提供机器文件路径。

实际隔离Linux实例验收两User／Space、两个Google主体的卡片授权、成员工具、通知与刷新并发；错owner／重放callback／跨Space旧cursor及重置前请求拒绝。原有日常Linux服务保持，不能借真实用户数据做临时验证。验证Linux实际归档／安装／同组合升级和可信地址变化后的恢复；G3未验写入仍关闭。完成仅对所验Linux部署和账号范围声明，不从个人版直接继承多用户成功。

## 11. 验证、实施交接与范围控制

| 层级 | 必需证据 |
| --- | --- |
| 快速组件 | DTO严格校验、身份与scope、纯工厂、MIME／大小、分页、State／codec、持久候选和去重 |
| 本地集成 | OAuth／REST受控服务、原HTTP／CLI配置和成员入口、真实保存树重开、Call取消／慢输出、刷新与升级；不在生产程序添加测试协议 |
| 浏览器 | 桌面／手机真实嵌入页面，对话卡片开始／返回／继续／取消，设置恢复，Room／账号／成员／服务切换与晚响应 |
| 真实平台／Agent | 指定账号的REST授权、只读、通知样本与真实Agent理解／工具使用；写入独立明确授权；缺项准确记未验证 |
| 交付 | 四平台静态选择、旧默认身份、依赖／资源排除、实际归档、消费者、升级／缺能力拒绝及不改保存树 |

按当前[测试约定](testing.zh.md)为修改包跑组件及受影响integration／Web，生命周期／并发变更补定向race；真实平台／模型和Chromium按相应e2e入口独立记录。原GitLab OAuth、飞书profile／读取、Scion以及P6受控平台均有受影响回归，不在每个内部任务机械重复全仓或真实模型矩阵。收据使用新隔离目录`.local/acceptance/gmail-<stage>-<date>/`，不保存token、code、state、client secret或真实邮件正文；需要内容证据时只保存已授权的脱敏字段／摘要。

实施每阶段前固定HEAD、相关diff和依赖版本，提交一页接点／变更归属清单，列出已有合同、需要新增的窄合同及验收入口；这属于该阶段工作，不另创准备项目。本文建议的新字段、handler及工具命令均需与实现后的公共类型／帮助同步，不得在未实现时广告能力。

成本主要在OAuth账号与回调、原registry合同的小范围扩展，以及通知恢复正确性；不是REST接口覆盖不足。出现多处Gmail业务分派、任意HTTP／表单引擎、第二个存储／刷新writer、强制迁移全部旧平台或绕过动作回执时，应收缩当批设计。公共层可以有必要增量，验收标准是**原生逻辑集中在Gmail、共享owner保持、平台可排除、旧平台可独立回归**，不以“零核心改动”替代实际边界证明。

方案修订时保留的原 G0／P6 证据不变。G1a 现已完成个人本机、单账号的卡片连接及最小读取验收，证据与限制见 [G1a 实施记录](implementation/gmail-g1a.zh.md)。G1b 只读工具及 G2 通知的所验范围与缺项分别见其实施记录；真实新增邮件、写入、多用户及发布保持各自门槛。

## 12. 通知标签过滤（LF1／LF2／LF3a／LF3b 已实施）

状态：**LF1 标签发现、LF2 过滤／保存／升级及 LF3a／LF3b 两个界面入口已实施；真实新来信增量验收独立记录。** LF1 的真实个人账号目录证据见[标签发现记录](implementation/gmail-lf1.zh.md)，LF2 的正常 HTTP／CLI 配置、采集、离线升级与恢复验证及未验项见[过滤与保存记录](implementation/gmail-lf2.zh.md)。LF3a 的设置编辑证据见[设置详情记录](implementation/gmail-lf3a.zh.md)，LF3b 的对话卡片与成员回执、双入口及真实验证边界见[对话卡片记录](implementation/gmail-lf3b.zh.md)。核对日期：2026-12-08；源码：`fcec7db` 及当前工作树。保留 **LF1 → LF2 → LF3** 三个主阶段，实际实施顺序为 **LF1 → LF2 → LF3a → LF3b**：LF1 提供标签发现，LF2 提供过滤与保存正确性，LF3a 完成设置详情和共用编辑组件，LF3b 复用组件完成对话卡片及双入口验收。LF3a／LF3b 是 LF3 的两个内部步骤；完整产品完成需全部出口通过。LF 仅作实施批次名，不进入长期代码、测试或用户文案。

**收敛原则：** 保留 Gmail 原生过滤、双入口和单一订阅 writer；升级限 Gmail 的格式转换及必要事务接点，不统一改造其他平台日志；通用 Selection 只管理原有身份、账号、草稿和选择结果，预期通知版本由 Gmail 原生上下文携带，在最终保存时执行原版本检查；卡片展示既有成员配置回执，不增加应用配置任务或独立执行状态机。

### 12.1 目标、现状与范围

目标是让用户在现有 Gmail 通知设置中，按标签选择需要接收或排除的收件箱新邮件。用户看到标签名称，内部保存当前账号的确切标签 ID。例如“排除推广和社交”“只接收工作邮件或重要邮件”。默认保持现有接收行为，升级和打开页面不会自动排除任何类别。

| 当前接点 | 已有行为／本次需要处理的差异 |
| --- | --- |
| [`notification_state.go`](../internal/platform/gmail/notification_state.go) | `Config.version=2`，固定 `INBOX`，默认 60 秒，支持包含／排除 `label_filter`。`State`／Source schema 为 2；起点固定，修改保留原进度；旧快照沿离线升级入口转换 |
| [`notification_source.go`](../internal/platform/gmail/notification_source.go) | 回补用 `messages.list(labelIds=INBOX,q=时间窗口)`；增量用 `history.list(historyTypes=messageAdded)`，当前没有传 `labelId`。读取详情先核对固定扫描结束时间，再检查 INBOX／SPAM／TRASH／DRAFT、起点和标签过滤，同步提交 observation、计数、pending 与候选位置 |
| [`Gmail NotificationApplication`](../internal/app/builtinplatforms/gmail/notifications.go) | 已接入原配置解码、成员配置、恢复、视图和执行准入；支持在原订阅内更新周期和开关 |
| [`definition.go`](../internal/app/builtinplatforms/gmail/definition.go) | 工具现有 search／message／thread；原生连接保留 `NotificationRead` 和工具读取；LF1 已增加标签列表 `Queries` 和严格 `AccountHTTP` 适配。正常 builtin 装配来自 [`gmail.Extension`](../builtin/platforms/gmail/extension.go) |
| [`账号查询声明`](../internal/app/platforms/account_queries.go)、[`账号查询 owner`](../internal/room/platform_account_query.go) | 已有普通元数据查询、human／member 路由、CLI 贡献、Call、账号和版本前后核验，可以承接标签发现；无需创建 Selection 或先启用通知 |
| [`gmail-notifications.mjs`](../internal/web/assets/features/gmail-notifications.mjs)、[`notification-polling.mjs`](../internal/web/assets/features/notification-polling.mjs) | Gmail 贡献接收说明、起点、诊断和摘要；公共表单负责开关、周期、保存、版本及旧响应围栏。LF3a 已增加独立 `filterElement`、有界账号查询函数、平台观察版本与作用域存活判定；底层请求／取消和保存仍归公共协调器 |
| [`通知升级贡献`](../internal/app/platforms/notification_upgrade.go)、[`离线升级 owner`](../internal/room/member_notifications_upgrade.go) | 可复用全量预检、备份、日志和中断恢复；但当前 journal 选择偏向 Range／Lark，不能仅新增 Gmail converter 就宣称新 schema 升级完整 |

本轮已通过现有个人连接实际读取 `users.labels.list`，确认能得到系统及自定义标签的 `id/name/type`；具体账号、标签名称和 ID 不写为产品默认或固定测试数据。这个只读查询不等于过滤配置、真实新邮件增量或升级链已验收。

首批包含：标签列表、按名称搜索列表、包含／排除多选、原订阅更新、诊断、平台通知设置详情、对话中的标签选择卡片及原成员命令配置。设置详情与卡片均为必需入口，不能以“用户在聊天中输入标签名称”替代可点击选择。首批不包含：任意 Gmail 搜索表达式、发件人／主题／正文匹配、独立规则引擎、通知历史重放、归档邮件订阅、标签变更触发通知、Pub/Sub，以及创建 Gmail 标签或邮箱过滤器。G3 写入、G5 多用户保持独立范围。

### 12.2 API 能力及取舍

| 官方接口 | 支持及本方案用法 |
| --- | --- |
| [`users.labels.list`](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users.labels/list) | 返回当前邮箱的标签 ID、名称和类型；`gmail.readonly` 已足够。接口没有分页参数，返回完整列表后在 TeamX 本地搜索／展示 |
| [`users.messages.list`](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users.messages/list) | `q` 支持大部分 Gmail 搜索语法；多个 `labelIds` 要求全部匹配。本方案保留回补的 INBOX＋固定时间窗口，不直接把多选包含列表传成多个 `labelIds` |
| [`users.history.list`](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users.history/list) | 支持单个 `labelId` 和事件类型，**不支持 `q`**。本方案保留现有 messageAdded 增量，不按每个标签建立独立游标 |
| [`搜索差异说明`](https://developers.google.com/workspace/gmail/api/guides/filtering) | API 与 Gmail 界面在别名扩展、跨消息匹配等方面有差异，不能宣称支持完全等价的 Gmail 搜索 |

首批选定**候选详情中的 `labelIds` 本地判定**：回补和增量经过同一个纯过滤函数，再进入原 observed／pending 提交。即使只包含一个标签也先保持同一查询形状，避免规则切换时重建游标，或多标签 OR 被错误实现为 API 的 AND。

这会减少进入 TeamX Inbox 的邮件数量，**不会按相同比例减少 Gmail API 请求或正文读取**。第一版继续复用现有单次详情读取及超大响应 metadata 回退；不增加“先 metadata、再 full”的两次读取，也不做服务器端过滤优化。后续如有实际配额压力，再单独评估，并证明回补、增量及修改规则后的语义一致。

### 12.3 用户可理解的匹配合同

匹配作用于**单封邮件**。同一 thread 的其他邮件标签不能代替当前邮件的标签。

```text
接收 = 现有 INBOX 新邮件条件成立
    且（包含列表为空，或命中包含列表中的任意一个标签）
    且 没有命中排除列表中的任何标签
```

| 配置 | 含义 |
| --- | --- |
| 包含为空、排除为空 | 接收全部符合原合同的收件箱新邮件 |
| 包含“工作邮件”“重要” | 命中任意一个即可；邮件仍需在 INBOX |
| 排除“推广”“社交” | 命中其中任意一个则不接收 |
| 包含“工作邮件”，排除“推广” | 先满足工作标签；同时有推广标签则排除 |
| 同一 ID 同时包含和排除 | 保存时拒绝并指明冲突；底层匹配函数仍采用排除优先 |

收件箱、垃圾邮件、已删除和草稿属于固定范围限制，不能用包含标签覆盖。选择自定义标签不会扩大到已归档邮件。列表可提供分类、重要、星标、未读和自定义标签；不把 INBOX／SPAM／TRASH／DRAFT／SENT／CHAT 等与范围不符的标签作为可选条件，也不把所有 `system` 标签机械变成独立功能。允许的系统标签首批固定为 `CATEGORY_PERSONAL`、`CATEGORY_PROMOTIONS`、`CATEGORY_SOCIAL`、`CATEGORY_UPDATES`、`CATEGORY_FORUMS`、`IMPORTANT`、`STARRED`、`UNREAD`；其他系统标签仍可在标签发现结果中查看。

界面把 `CATEGORY_PERSONAL` 显示为“主要”，推广／社交／更新／论坛同理；自定义名称使用 API 原值。系统名称映射仅用于显示。`UNREAD` 表示处理时仍未读；用户提前读过可能导致跳过，之后改成未读不会触发补发。星标和重要等也按处理时状态判断。

“新邮件”仍按第 7 节定义：messageAdded 候选在首次可靠处理时读取的标签决定结果。之后手工打标签、取消排除标签或移回收件箱，不生成第二次通知；自动打标签若晚于首次判定，也不承诺补发。Gmail 自动规则应在来信处理时打上目标标签，本功能不承诺捕捉邮件所有瞬时标签状态。

### 12.4 标签发现：同一授权与账号查询入口

LF1 已在 Gmail 自有贡献中增加 `Queries`，operation ID 为 `gmail-labels`；沿现有 Catalog 精确路由和 CLI 注册机制，入口为：

```text
POST /v1/platform/gmail/gmail-labels        人类设置查询
POST /v1/platforms/member/gmail-labels      当前成员查询
teamx platforms gmail-labels --platform-id ID --platform-version V [--query NAME]
```

以上 HTTP／CLI 合同已由 LF1 实现。人类请求携带原 `QueryIdentity`、确切 platform ID／version；从通知页面发起时还携带原 Room 身份，前端绑定目标成员作用域。成员入口沿原 member envelope／当前成员账号准入，不通过 human 路由冒充人类。服务端只要求原已核验连接／成员账号准入，不要求通知已启用，也不要求额外授予正文工具。

Gmail `ConnectionRuntime.AccountHTTP` 增加严格、只读的标签协议：固定原生 `GET users/me/labels`，只接受内部精确 `labels` 路径、固定 fields 投影，不接受自定 origin／userId／headers／HTTP method。账号查询从 `SelectionAccess.Read` 消费它，token 只通过原 `sourceAccountRead → acquireAccountAccess` 租约交给受限原生 reader；不读取 registry 文件或另建刷新器。公共 `account.Declaration` 投影如被使用，也必须供应相同 Queries 和 AccountHTTP，不能只改未被正式装配消费的工厂。

建议返回 `{platform_id, platform_version, account, labels:[{id,name,type}], complete:true}`。`--query` 是标签显示名称的本地包含搜索，不解释为 Gmail 邮件搜索；无 query 返回全部标签，空 `page_token` 之外的分页输入拒绝。响应最多 4 MiB、标签最多 10,000、查询超时 30 秒；超限、解析错误、重复 ID、缺少必需字段或非法类型返回明确失败，不能截断后宣称完整。增加严格长度／UTF-8／控制字符校验，显示用文本节点。列表自身只返回名称、ID、类型，不取邮件正文或标签下邮件数量。

首批不建立持久标签缓存。页面首次展开筛选时查询一次，并提供“刷新标签”；名称搜索在页面已取得的列表中完成，不随每个输入字符访问 Google。列表只保存在当前账号／服务代次／页面作用域内，换号、关闭或切换作用域时丢弃。账号版本读前后由原 owner 核验；旧请求即使返回也不能更新新账号页面。

错误不解释为空列表：401／403 按已有 Gmail 诊断提示账号授权／权限，429／配额失败提供重试；沿原刷新 owner，不自动登录。LF1 已将 `readAdmittedAccount` 的“拒绝 token 后刷新一次”循环提取为原 owner 下的受限读取机制，供 `sourceAccountRead` 和邮件工具共用。过期 token／首次及持续 401 均有受控检查，真实账号另通过一次必要刷新；不复制刷新 writer，也不递归重试。

### 12.5 配置、校验与版本

LF2 已将 Config 升到 version 2，保留 `label:"INBOX"` 表达固定基础范围，新增单一 `label_filter`，不再加另一套 `scope_mode` 或独立分类布尔配置：

```json
{
  "version": 2,
  "platform_id": "PLATFORM_ID",
  "target": {"mode": "inbox", "agent_id": "AGENT_ID", "membership_id": "MEMBERSHIP_ID"},
  "enabled": true,
  "label": "INBOX",
  "interval_seconds": 60,
  "backfill_seconds": 0,
  "label_filter": {
    "include_any": ["Label_example_work", "IMPORTANT"],
    "exclude_any": ["CATEGORY_PROMOTIONS", "CATEGORY_SOCIAL"]
  }
}
```

上述 ID 仅作占位；更新已有订阅时必须携带观察到的固定 `backfill_start`，不能用示例的首次配置覆盖已固定起点。列表均为空表示不加过滤，默认不主动排除推广或社交。

校验规则：

- 严格拒绝未知字段；包含／排除各最多 100 个 ID，每个 ID 最多 256 UTF-8 字节，非空且无控制字符／首尾空白；排序、去重后保存，`nil` 和空列表规范为同一种表示。系统标签只接受 12.3 所列集合；自定义 ID 按原生不透明字符串处理，不从显示名或 `Label_数字` 规律推算。
- 同一 ID 不得同时出现于两组；不得把 INBOX／SPAM 等固定范围 ID 当过滤项。对既有订阅仍校验相同 account／generation／target、固定起点和观察版本。
- 不在每次保存时远程验证标签存在性。配置接口负责结构和固定语义，标签发现负责当前账号目录；这允许断网或撤权后暂停，也避免为一个标签多选增加新的远程配置事务。手填格式正确但不存在的 ID 不代表已验证存在；UI／CLI 必须准确说明这一边界。
- 名称不参与匹配，不把名称写成授权证据。重命名不改变原 ID 的规则；完整目录中找不到已选 ID 时显示“标签不可用：ID”，保留选择，允许用户移除。目录读取失败／不完整不能用来认定标签已删除。
- 已删除的包含 ID 不会匹配任何邮件；若全部包含 ID 均失效，不会退化为“全部接收”。失效的排除 ID 保留在配置并提示，不能自动删除或按同名新标签替换。同名重建产生不同 ID 时需要重新选择。

需要区分**配置保留**与**排除实际有效**：Gmail [删除标签](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users.labels/delete)会从邮件上移除该标签。删除的排除 ID 即使仍保存在 TeamX，也可能不再命中，相关邮件可能被接收。完整目录确认某个排除标签不可用时，设置页和卡片提示“排除标签已失效，相关邮件可能被接收，请检查规则”；不承诺删除标签后接收范围绝不变化。首批不增加后台目录巡检、标签删除订阅、自动停采或逐封存在性验证。目录查询失败只表示本次无法核验，不修改配置，不将包含列表清空或自动切换为全部接收。

`Config` 加入 slice 后不再可用 Go `==/!=`；现有 `State.Validate` 的 `c != s.Config` 必须改为显式规范化相等比较，覆盖 `label_filter`、原字段和 `time.Time` 语义。`State.Clone` 保持深复制；对已规范化配置的无变化判断不能因列表顺序不同产生额外重配置。

正常设置保存沿 `POST /v1/platform/notifications/configure`；Agent 沿原 `platforms member notifications --notification-channel messages --notification-config JSON` 的完整配置模式，保留 operation ID／source seq／观察版本及结果未知恢复。纯开关、周期修改、重新授权和接入接续都必须保留过滤器；旧的无过滤配置不得悄悄清空已经保存的过滤器。version 1 请求仅用于无过滤旧合同：已有非空过滤器时拒绝完整 v1 覆盖，提示先观察 v2 配置；纯开关请求照常保留配置。v2 完整请求的缺省／空过滤器表示明确清空，UI 始终提交完整当前值。

### 12.6 采集、生效时间和持久顺序

在 Gmail 原生包实现纯函数，如 `MatchLabelFilter(filter, labelIDs)`；回补、正常 history、游标失效恢复和超大详情 metadata 回退都调用同一函数。优先复用详情已有 `labelIds`；不增加按标签逐一查询或新游标。

一次候选处理的必要顺序：

1. 沿现有 page／scope 读取固定候选；观察到已处理 ID 则按原去重推进，不再远程取详情。
2. 校验 ID、标签及 `internalDate` 等原生字段。初始化／恢复扫描中若邮件晚于固定 `Scan.Until`，按原合同交给扫描锚点后的 history，**不写 observed 或过滤计数**；此判断应早于任何终局过滤决定，避免晚到邮件被提前标记跳过。
3. 先执行原 INBOX／Spam／Trash／Draft、baseline／保留边界检查；原原因保持优先，符合基础条件时再执行标签过滤。
4. 命中则生成原 notification.Item；不命中则保存 observation reason `label_filtered` 并增加 `Skipped["label_filtered"]`。不产生 Inbox 条目，也不伪造已投递回执。
5. **同一次持久提交**保存 observation、pending（如有）、跳过计数和 `Page.Done`；只有页内全部候选已有可靠结论，才推进 page token／最终 historyId。读取或保存失败不得越过候选。

保持现有原生响应解释：在固定详情读取协议下，合法空标签集合，以及按该协议表示空集合的省略／null，不应仅因没有标签报 invalid_response；它们没有 INBOX 标签，按原 `outside_inbox` 原因可靠跳过并推进。`labelIds` 类型错误、JSON 损坏或其他必需身份字段无法核验才返回 invalid_response 并保留进度。请求协议必须继续读取完整的标签字段，不能人为通过 fields 投影排除标签后再把缺省解释为空。正文不完整不影响已可靠取得的标签判定。

`validObservation`、State 全量校验、诊断投影及失败测试均增加 `label_filtered`，但该原因只用于**满足原收件箱范围后**被新增规则排除的邮件。保持账号＋message ID 的 item key、账号＋thread 分组以及原投递去重身份，不把 filter digest 或新订阅版本拼入邮件 key。

规则更新采用**保存完成后、后续候选判定生效**的合同，避免另建规则时间轴：

| 更新时的邮件状态 | 更新后的行为 |
| --- | --- |
| 已经进入成员 Inbox | 保留，不删除、不重写 |
| 已生成 Source pending，尚未投递 | 保留原条目和原投递身份，沿原结清路径继续；规则修改不是撤回 |
| 已经 observed 为跳过 | 不重新判定、不自动补发；重复 history 仍去重 |
| 已列入 page，但尚未完成可靠判定 | 使用保存后的规则；可包含较早到达但仍在积压中的邮件 |
| 正在读详情，读回前配置已改变 | 原 subscription version 围栏阻止旧结果提交；保留原候选位置，由新版本重读判定 |

因此 UI 文案为“保存后，对尚未处理的收件箱新邮件生效；已接收和已跳过的邮件不追溯调整”。不宣称“仅接收保存时刻以后到达的邮件”。保存过滤器不重设 baseline／DedupFloor／historyId，不清空 Scan、Page、Observed、Inbox，也不另建订阅。无需再增加 FilterVersion：原 SubscriptionVersion 足够围住在途请求。

暂停／恢复沿原配置与 pending 规则；“立即同步”只唤醒采集，不重新搜索已跳过邮件。累计过滤数包含旧规则时期的结果，显示为“累计因标签过滤跳过 N 封”，不能称为“当前规则排除总数”。观察列表或刷新标签不改变通知状态。

### 12.7 保存格式与升级

LF2 已将 Gmail 原生 State／Source schema 从 1 升到 2，与 Config v2 一起明确新过滤能力；保存输入 `gmail.notification` codec 仍为 schema 1，因为实际投递内容／分组／摘要未变。平台 registry、OAuth scopes、授权材料格式和其他平台 Source schema 不因本功能升级。

旧快照通过 Gmail 专属纯 converter 转换：严格解码、验证旧 State 和 v1 配置，加入空过滤器并改为 Config v2／State schema 2；保留订阅 ID／版本、账号绑定、起点、完整分页／扫描进度、Observed、Skipped、原 pending 条目及其 DeliveryID。转换不增加订阅版本、不调用 Gmail、不触发重新授权。新 Source 的正常 Decode 只接纳 schema 2；旧格式处理集中于升级边界，不塞入 runner。

沿现有 `teamx notifications upgrade --rooms-dir ROOT` 离线入口补入 Gmail `Source.Upgrade`，继续使用原目录锁、全量候选预检、私有备份、提交 owner 和中断恢复。**本功能不统一更换其他平台的事务日志，不预设新增全局 `notifications-upgrade-v2.json`。** Gmail 只提供严格的纯 converter 和本次升级贡献，不创建自己的文件 writer 或运行时迁移分支。

实施前的 journal 选择和启动检查偏向 Range／Lark，不能假定只注册 converter 就已可用。LF2 先用 Gmail-only、Gmail＋Lark 两种保存树确定最小接点：若原 owner 缺少本次事务的区分能力，只补“由所选升级贡献声明事务标识和转换范围”的窄适配，复用现有 `NotificationUpgrade.Journal` 等声明；本次 journal 只登记 Gmail 需要变更的文件及必要关联记录，其他平台保留原日志和目标格式。全量预检仍须在任何写入前验证保存树及所需能力，不把“只转换 Gmail”解释为跳过其他来源的合法性检查。新增事务必须参与原启动阻断、备份和重启恢复，不能绕过原 owner 单独改 JSON。

LF2 实际接点：`NotificationUpgrade.SourceOnly` 声明来源独立事务，复用 `Journal` 指定 `gmail.notifications-upgrade.json`。原 owner 先对全树与未完成事务预检，再分别提交原平台事务和 Gmail 事务；Gmail 日志只登记自身 Source 文件。启动按受限 `.notifications-upgrade.json` 后缀发现新事务，即使未选 Gmail 也阻断未完成升级；恢复必须具备原贡献。原 `member-notifications-upgrade.json`、`lark-search-upgrade.json` 及历史 Lark 事务继续沿原合同处理，没有引入全局新日志。

旧的 Lark／成员 complete 日志不作为本次转换的完成证据，也不被覆盖或按新 converter 重算。已有未完成事务按原合同先恢复；原能力不足时明确要求用匹配版本恢复，再开始本次升级。若最小接点仍要求改变既有平台升级的选取／恢复语义，应先单独列明影响和回归证据，不能作为标签功能顺手实施的升级框架重构。只有这项接点核验通过，才能进入 LF2 的格式落盘；不因发现现有 journal 不足而取消备份、恢复或旧版本拒绝要求。

LF2 的升级影响清单已固定，详见[实施记录](implementation/gmail-lf2.zh.md#格式影响与升级接点)：Source envelope、native state、现有待处理配置／结果记录是否嵌入 v1 Config，以及旧完成 journal。v1 结果记录保留历史语义，重读不得解释为清空 v2 过滤器；确需转换的持久类型纳入同一离线预检和备份。不能只改 JSON 示例后让旧订阅启动失败。

未选 Gmail 而保存目录含 Gmail 数据时，沿既有缺能力检查在写入前拒绝。旧二进制不支持新 Source schema；回滚使用升级前完整备份及匹配版本，不能降 schema 数字或丢弃新字段后强行启动。没有 Gmail 订阅的目录无需为了本功能重建平台连接。

### 12.8 界面、对话和引导

#### 12.8.1 平台通知设置详情

继续使用当前成员的 Gmail 通知详情，在“接收说明”之后、检查周期和固定起点之外，显示可展开的“邮件筛选”；不另建设置页面或占用聊天主页。

- 默认摘要“全部收件箱新邮件”；配置后摘要如“包含 2 个标签 · 排除推广、社交”，详情展示准确已选名称及必要 ID。标签列表按分类／状态／自定义分组，支持名称搜索、多选及显式刷新。
- 两组控件分别标为“只接收带有以下任一标签的邮件”“排除带有以下任一标签的邮件”；包含组说明“留空表示全部”。可给“排除推广和社交”的显式快捷操作，但不默认勾选，不另存一份布尔配置。
- 加载、失败、无匹配搜索、没有自定义标签、已选标签不可用分别显示。标签读取失败不清空草稿或旧配置，仍能暂停；加载中不阻断无关开关／周期编辑。不以刷新结果覆盖未保存的选择。
- 公共 polling presentation 只增加实际需要的窄上下文：受限标签加载函数／当前平台观察版本，以及作用域存活判定；底层 request、写入和服务 epoch 仍归公共协调器。可用独立 `filterElement` 插槽插入 Gmail 内容，避免把筛选硬塞进“接收说明”或公共层出现 Gmail 分支。公共控制禁用逻辑需尊重原生控件的加载／不可用状态。
- 原 `current(scope)`、dirty/version conflict、取消／dispose 和成员切换围栏覆盖标签请求。切换成员、Room、平台或服务代次后丢弃晚结果；单纯 SSE 状态刷新不重取标签、不丢草稿。保留键盘可操作、显式按钮、移动宽度和原返回路径。

#### 12.8.2 对话中的标签选择卡片

用户说“帮我筛选 Gmail 通知”“选择接收哪些标签”等，Agent 在原对话中创建 Gmail 标签选择卡片，用户直接点击选择。沿原 `platforms selection` 操作和 interaction 时间线增加 Gmail 所属选择类型，建议 kind 为 `gmail_notification_labels`；它与现有 `gmail_authorization` 授权卡片是两个独立用途，不因打开标签卡片重新登录。

正常路径为：

1. 固定当前成员、确切 Gmail 连接和当前通知配置。唯一明确的连接可直接使用，账号／目标不明确时先选择，不根据邮箱显示名猜身份。通知已配置时恢复原包含／排除项；首次配置使用空过滤器。单纯调整过滤保留原开关，不能把已暂停通知顺便开启；用户明确要求首次开启时，卡片显示将开启通知及首次接收起点。
2. 对话中显示“Gmail 通知 · 邮件筛选”卡片，标明账号和接收成员，展示“包含任一标签”“排除任一标签”两组控件。支持标签名称搜索、分类／状态／自定义分组、多选、刷新标签、清空过滤及“排除推广和社交”快捷操作；始终显示已选项，不因搜索隐藏而清掉选择。用户无须输入 labelId。
3. 用户在卡片中勾选，草稿沿原 selection update 保存；同步状态刷新或重新打开对话可恢复**已保存的卡片草稿**。尚未提交成功的本地编辑继续按原 dirty/version 规则保留，不能把浏览器内存状态描述为已持久保存。卡片底部显示规则摘要、12.6 的生效说明以及是否保持暂停／首次开启。
4. 用户点击“确认并保存”后，提交固定版本的选择结果，并沿原 continuation 唤醒负责成员。Agent 仅把卡片确认的标签过滤合入同一观察版本的通知配置，通过原成员通知命令保存；首次配置也走同一 writer。无需再次向用户索取同内容确认，不由卡片 handler 直接写订阅文件。
5. 卡片先显示“选择已提交，正在保存通知设置”，只有原成员配置回执确认成功后才显示“通知设置已保存”和最终过滤摘要。选择提交成功、Agent 已读结果或 continuation handled 均不等于通知配置已保存。保存失败、尚待 Agent 接续或结果未知时显示准确状态及“打开通知设置”，不能仅凭 selection completed 宣称成功。

用户说“只看工作邮件”时，可根据完整标签目录生成预选草稿，再展示同一卡片供确认；名称歧义或无法找到时在卡片说明并允许用户选择，不能猜 ID。“只接收 A”与“也接收 B”分别对应替换和追加，不从含糊语言自动清空旧排除项。明确、无需选项的直接配置请求仍可走原成员命令；需要用户选择时必须提供卡片，不能退化为要求用户复制 ID 或阅读整份标签 JSON。

“取消”只取消这次选择，不改变已有通知；关闭设置、离开对话或页面卸载不等于取消。已完成卡片只读显示原确认结果与真实保存状态，不能复用旧提交版本再次修改通知。通过原 source seq／operation ID 恢复同一次操作；取消、过期、服务重启或目标不可用后按原操作状态恢复或重开，不自动创建新的选择。用户没有要求筛选时，普通 Gmail 接入仍按既有默认流程进行，不强制每次连接都多走一张卡片。

#### 12.8.3 两入口共用与必要接点

设置详情和对话卡片共用 Gmail 标签查询、规范化后的 `label_filter`、标签分组／显示名／搜索／包含与排除多选组件，以及 12.3 的匹配合同。两者的草稿和交互生命周期分别由原设置表单、原 selection owner 管理，不建立第二份生效配置或跨入口草稿同步库。设置页直接提交人类配置、卡片沿成员配置接续，最终都落到同一 NotificationApplication／订阅 owner。

| 接点 | 本批必需的补充 |
| --- | --- |
| [`SelectionInput／SelectionDraft`](../internal/app/platforms/selections.go) | LF3b 已补充标签选择合同。Input 的可选 `context` 是有界、版本化的原生上下文载荷，Gmail 自有 DTO 保存 SourceID、预期订阅 ID／版本及本次启用意图；首次配置表达“预期原订阅不存在”。Draft 的原生 `native` 载荷有界且版本化，由 Gmail 严格解码 `{version, label_filter}`。公共层不新增专用 NotificationScope 模型，也不借用 chat_ids／events_filter／repository 来装标签 |
| 原 selection owner／Gmail contribution | 主机继续负责原成员、账号、操作和草稿版本的准入／前后核验；Gmail 负责原生上下文／草稿校验和摘要。候选查询、草稿更新和选择提交**不增加通用 owner 对通知状态的逐步查询**。上下文中的通知版本只是冻结的观察值，不是权限凭证；最终成员配置必须携带它，由原订阅 writer 检查实际订阅 ID／版本（首次为不存在），冲突即停止。旧平台对不属于自己的原生上下文／草稿载荷保持拒绝 |
| 原选择提交与 continuation | 标签候选复用 LF1 的有界 reader 和账号租约；同一保存不增加远程存在性验证。selection 仍只保存人类选择。接续使用原 operation receipt，绑定确切 selection operation ID／result version 与通知配置操作，重复观察或丢响应先核对原回执，不能产生第二次配置 |
| 原 interaction 结果展示 | Gmail 卡片通过有界引用关联既有成员配置操作，等待／失败／unknown／成功均由原 operation receipt 的实际状态投影；引用须核对同一 User／Space、成员、账号、selection operation ID／result version。若通用视图缺接点，只补结果引用／读取投影，不新增“应用配置任务”、独立保存状态或第二套重试器。selection 的终局结果仍不可变，应用状态属于关联回执的只读显示 |
| Gmail 前端贡献 | 在现有 interaction-cards 下新增标签选择 spec／贡献，共用标签编辑组件；复用 selection shell、作用域围栏和时间线恢复。现 shell 的“选择已保存”不能作为 Gmail 通知保存成功文案，需允许所属贡献提供准确的提交／应用结果文案 |

通知过滤之外的启用意图应随原人类请求在不可变操作上下文中固定，不能放在可任意改写的标签草稿中。首次配置创建的起点由原服务器逻辑固定；调整既有订阅不修改起点、周期或其他设置。Gmail 接续从原确认结果构造请求，沿已存在的 `configureSelectedNotification` 订阅 ID／版本检查提交，不为标签过滤另加一套并发控制。native 草稿建议总量不超过 16 KiB，标签数量及 ID 上限复用 12.5；上下文单独有小于整个请求预算的固定上限，整个请求仍服从现有 selection handler 的 32 KiB 和后续配置入口更严格的限制，超限明确拒绝，不为选择卡片扩大公共请求预算。上下文和结果均不保存 token 或邮件正文。新增可选持久字段需纳入严格读写／版本能力检查，旧选择记录的解码、恢复和重复提交保持兼容，新格式不能让旧版本静默忽略。

设置页与卡片可能同时打开：任一入口保存成功后，另一个旧版本草稿不得覆盖。已有视图可提前提示变化；即使编辑时尚未察觉，最终保存也必须由原订阅版本检查拒绝，卡片显示“通知设置已变化，请载入最新设置后重新确认”。通过显式重新加载／重开操作取得新的冻结版本，保留必要草稿供用户比较，但不自动合并旧选择并重提。避免仅为提前检测变化而让通用 Selection 在每一步读取通知状态。`立即同步` 仍只唤醒采集，不应用选择草稿。

成员被替换、账号切换、Room／服务代次变化、慢查询晚返回、取消／过期与重复点击都沿原围栏拒绝。Agent 暂停或接续失败时已确认选择可恢复，但通知未保存前不能显示已生效；用户若转到设置页保存，原卡片接续必须因版本冲突停止，不能再覆盖设置。打开“完整设置”应定位同一账号、同一成员的 Gmail 通知详情，保留原对话返回路径。

#### 12.8.4 指引与能力说明

同步 `definition.go` 中 platform Summary、setup／notification／tool Skill、`connection.go` help、标签查询／选择 CLI help 和相关测试夹具，写明“需要人类选择标签时创建卡片、提交选择后核对真实保存回执”。明确标签发现与通知开关独立、通知过滤与工具 search 独立。允许用户在 Gmail 自己设置自动打标签，但 TeamX 首批不替用户创建邮箱规则或下载／读取额外邮件来预览匹配量。

### 12.9 文件归属与分步交付

| 批次 | 实施归属及任务 | 可独立核对的出口 |
| --- | --- | --- |
| LF1：标签发现（已实施） | `internal/platform/gmail` 新增有界 labels reader／原生字段校验；`internal/app/builtinplatforms/gmail` 增加 Queries、严格 AccountHTTP、human／member DTO／CLI；同步真实 builtin 装配及必要的 Declaration 投影 | 正常 HTTP／CLI 可列出当前账号标签，通知关闭时也可查询；受限 token 租约、超时、关闭、换号和列表完整性通过。只声明标签发现可用 |
| LF2：过滤与保存（已实施） | 先核验现有升级 owner 的 Gmail 事务接点；Gmail Config v2／纯 matcher／State schema 2／过滤 observation／Configure；Gmail 专属转换及必要窄适配，不统一替换其他平台日志；原成员配置、订阅版本、pending／dedup 和恢复集成 | 通过正常配置入口可保存两组标签；Gmail-only／混合保存树升级及恢复通过，其他平台状态和旧事务恢复语义保持；旧 pending／分页／起点保留，失败不推进进度。此批可以通过 CLI 使用，不声明设置页已交付 |
| LF3a：设置详情与共用编辑组件（已实施） | Gmail 设置 presentation、共用标签编辑组件、必要公共 polling 插槽和受限加载上下文；摘要／诊断／样式及设置入口指引；复用 LF1 查询和 LF2 配置入口 | 设置详情可搜索、包含／排除多选、清空、保存并恢复已有规则；加载失败／失效标签、草稿与并发冲突、作用域切换及桌面／手机通过。只声明设置入口可用，不声明对话卡片已交付 |
| LF3b：对话卡片与双入口验收（已实施；真实新来信门槛独立记录） | 复用 LF3a 组件；Gmail Selection 贡献、有界原生上下文／草稿载荷、对话卡片和既有成员配置回执的只读投影；同步选择及接续 Skill／help／文档 | 正常对话可创建、选择、恢复、确认和取消卡片；selection 接续及原回执展示准确，跨入口旧版本在最终保存时被拒绝。双入口桌面／手机、真实对话接续、真实账号来信和所选资源检查通过后，才声明所验范围完整交付 |

LF3 按以下顺序实施，不在 LF3a 中提前引入 Selection 持久字段或回执关联：

1. **LF3a 先完成一条可独立使用的设置路径。** 实现共用编辑组件及设置详情接入，沿正常 HTTP 保存并重开核对；确认首次配置、已有过滤器修改、暂停时保留开关、失败和版本冲突均正确。组件只处理标签数据、选择值及编辑事件，查询身份、保存和生命周期由所属入口管理，避免为未来卡片预建通用表单框架。
2. **LF3b 再完成对话接续。** 在已验组件上接入原 Selection／interaction，增加必要的原生上下文和草稿载荷，绑定原成员配置回执；验证提交、取消、过期、重复提交、Agent 暂停及 unknown 恢复。设置页先保存／卡片先保存两种并发次序均验收，旧请求不得改写新规则。

LF2 的升级接点核验属于该阶段的首个检查点，不另拆准备阶段。真实标签查询在 LF1 核对，过滤与增量证据在 LF2 尽早补齐，LF3a 验设置浏览器路径，LF3b 验真实对话卡片及双入口闭环；已有证据在账号／代码／合同仍适用时复用，变更影响到的部分定向重验，不在每一步机械重复完整真实平台矩阵。缺失的真实来信等证据保留为明确未验项，完整交付前补齐。

核心文件分工：Gmail 原生规则与持久 DTO 放在 `internal/platform/gmail`；平台工厂／账号查询／成员配置／视图放在 `internal/app/builtinplatforms/gmail`；Room 只补已有账号读取或升级 owner 的通用缺口，不解释标签类别和 Gmail 查询语法。首批不新增常驻进程、数据库、Scope writer、通知执行器或前端全局标签状态库。

建议新增文件为 `internal/platform/gmail/labels.go`（列表读取与标签字段）、`label_filter.go`（纯匹配与规范化）、`notification_upgrade.go`（旧 State 纯转换），以及 `internal/app/builtinplatforms/gmail/label_queries.go`（查询声明／DTO／CLI）、`label_selection.go`（标签选择贡献）和 `notification_upgrade.go`（升级贡献）；前端增加共用 `gmail-label-filter.mjs` 及 `interaction-cards/gmail-labels.mjs`。实际拆分按职责保持简洁。现有 Config／State／runner、Definition／MemberConfig／View 和前端 contribution 在各自文件修改。共享 owner 的变更限于已核实的 401 读取复用、离线事务窄适配、有界原生选择载荷及回执引用／展示，并附旧消费者回归；通知版本比较继续使用已有配置入口，不把 Gmail 标签逻辑或通知状态查询加入通用 Selection。

实施时保持以下核心不变量，作为每批评审边界：

- 标签匹配、observed、pending 和候选页推进继续在原提交边界内完成，失败不越过候选。
- 过滤器更新不清空 historyId、Scan／Page、去重记录或 pending，不重设接收起点。
- 原 item key、DeliveryID、投递确认、过期和容量规则保持，过滤跳过不能伪装为已投递。
- 账号刷新、租约、成员准入、取消和关闭继续归原 owner；新标签读取不建立第二条凭据链。
- 设置页和卡片最终落入同一订阅 writer，Selection 不写配置，卡片不维护第二份应用结果。

LF1 不依赖通知升级；LF2 必须先通过升级与保存正确性，再进入 LF3a；LF3b 依赖 LF3a 的共用组件和设置路径。每一步可独立评审和记录验证结果，但 LF3a 完成不等于 LF3 完成；设置详情与对话卡片都是完整产品的必需入口，不将 LF3b 作为可选后续项。每批记录实际接点、检查结果及未验项；LF1／LF2／LF3a／LF3b 已按各自实施指令实施；LF3b 实际证据及缺口见实施记录。两个界面已接入同一 writer，受控 API、真实模型和真实 Google 各自验收，不能以界面实现补记真实自然新来信。本轮未停止或升级当前日常服务；真实邮件读取仅限用户授权的隔离账号样本。LF3b 已验证三封近期真实邮件（一封接收、两封过滤）、真实卡片及保存／暂停／重开；十分钟内无自然新来信，真实新增投递门槛仍按记录保留。

### 12.10 验证矩阵与完成标准

| 层级 | 必须覆盖的行为 |
| --- | --- |
| 原生组件 | 包含 OR、排除任一、两组 AND、空列表、冲突／非法系统标签／上限、规范化和深复制；单封与 thread 差异、未读判定；空／省略／null 标签沿原 outside_inbox 推进，类型错误／损坏响应不推进；metadata 回退、晚于 Scan.Until 不提前标记 |
| 账号查询 | 仅固定 labels GET；human／member 准入和精确平台版本；通知未开仍可查；token 过期／401、403、429、超时／取消、错误不是空列表、超限不截断、换号／关闭后晚响应无效 |
| 采集与投递 | 回补／history／失效恢复相同匹配；全页都被过滤仍正常推进；跳过与命中混合、同 thread 多封不同标签、重复 history、提交失败／失去确认、容量及过期；过滤不生成假投递证明 |
| 配置生命周期 | 初次带过滤开启；积压候选／在途详情读时更新；旧请求不能提交，未判定候选用新规则；已投递和 pending 保留；已跳过不重发；暂停／恢复、纯开关、周期、同账号重新授权不清过滤器；v1 完整覆盖保护和 v2 显式清空 |
| 升级 | 人工构造旧 schema 1 保存树，含未完成扫描、history 分页、pending 及不同 observation；Gmail-only／混合树、全量预检失败零写入、备份、重启续跑、旧完成／未完成 journal、缺 Gmail 能力拒绝；其他平台文件及旧日志不被替换，原恢复合同保持；升级后重复投递去重和不重新授权 |
| 设置前端（LF3a） | 名称搜索／分组／多选／快捷排除／清空；加载、失败、目录缺失 ID；保存后重开恢复、未保存草稿、并发版本冲突；成员／Room／服务切换和晚返回、刷新不自动保存；键盘与桌面／手机实际布局。此步不要求已有对话卡片 |
| 对话选择与双入口（LF3b） | 正常对话创建卡片，已有包含／排除项预选，搜索后保留隐藏已选项，草稿保存／刷新恢复、取消／过期／重复提交；首次开启意图与调整时保持暂停；选择已提交但配置未保存／失败／unknown 时不宣称成功；Agent 接续及真实配置回执；设置页先保存使旧卡片冲突，反向同理；旧平台选择与历史操作恢复回归 |
| 标签目录变化 | 重命名继续使用原 ID；全部包含 ID 失效仍不退化为全接收；排除 ID 被删除后按当前实际标签匹配，明确提示可能失去排除效果，不断言范围不变；目录读取失败不改配置、不误报删除，不增加后台巡检 |
| 真实账号 | 查询实际目录；指定账号现有匹配和不匹配历史样本的有限回补；自然新来信经 history 到确切成员 Inbox；保存后重启及暂停／恢复。重命名／删除等远端写入用受控夹具，需真实操作时另按明确授权执行 |

后续实施可沿当前测试约定使用以下入口；它们是各阶段建议检查命令；LF1 实际结果及历史 e2e 编译限制见[标签发现记录](implementation/gmail-lf1.zh.md)，LF2 实际结果见[过滤与保存记录](implementation/gmail-lf2.zh.md)，LF3a 实际结果见[设置详情记录](implementation/gmail-lf3a.zh.md)；未执行的后续阶段检查不宣称通过：

```sh
go test ./internal/platform/gmail ./internal/app/builtinplatforms/gmail ./internal/app/platforms
go test ./internal/room -run 'Gmail|AccountQuery|MemberNotificationsUpgrade|PlatformSelection'
make test-integration TEST_PACKAGES=./internal/room TEST_RUN='Gmail|AccountQuery|MemberNotificationsUpgrade|PlatformSelection'
go test -race -tags=integration ./internal/room -run 'Gmail|AccountQuery|MemberNotificationsUpgrade|PlatformSelection' -timeout=5m
node --test internal/web/tests/web_gmail_notifications_test.mjs internal/web/tests/web_notification_extension_test.mjs internal/web/tests/web_member_notifications_test.mjs internal/web/tests/web_platform_selection_test.mjs internal/web/tests/web_interaction_cards_test.mjs
```

新增测试以行为命名并正确归入 core／integration／e2e；核对正则实际匹配到目标用例。模块装配还需覆盖 Gmail-only、未选 Gmail、常用全组合的声明和资源，不机械重跑全部交付矩阵。涉及公共读取／升级行为时补 GitLab／Lark／Scion 的受影响回归。真实浏览器和 Gmail 验收使用隔离实例、独立订阅与明确样本，保留现有服务；不自动发送测试邮件。

完整完成标准：用户在**平台通知设置详情和对话标签选择卡片**均无需手填 labelId 即可搜索、多选并恢复已有选择；选择提交与通知实际保存状态由原回执准确区分，跨入口旧版本在最终保存时不能覆盖；回补与增量一致；修改规则不丢进度、不重放历史、不撤回已有输入；合法无标签邮件不堵塞进度；标签删除和查询失败不导致 TeamX 自动清空／替换规则，排除失效可能影响实际接收的边界准确展示；旧保存树可升级并恢复，其他平台升级及投递合同保持。授权、成员和平台可排除边界保持，不增加通用 Selection 的通知业务依赖。实际目录查询、本地夹具、真实对话卡片及配置接续、真实 history 新来信、浏览器和交付证据分别记录，不能相互替代。任一真实链路未验时，明确所验范围，不借本功能补记原 G2 缺失的验收。
