# Gmail 平台通知与工具接入方案

状态：**G1a、G1b 已实施并通过个人本机、单账号验收；G2 已实施，受控通知闭环、真实 3 封历史回补、Agent 与浏览器通过，真实历史增量／开启后新来信尚未验收；G4 已完成所验 macOS ARM64 个人开发交付；G3／G5 未实施。** 编写：2026-12-02；修订：2026-12-03；源码基线：`f22b571` 及当前工作树。本文取代此前的 CLI 优先路线和阶段拆分，作为后续开发依据。G1a 的实际证据见 [连接实施记录](implementation/gmail-g1a.zh.md)，G1b 见 [只读工具实施记录](implementation/gmail-g1b.zh.md)；G2 见 [通知实施记录](implementation/gmail-g2.zh.md)，G4 见 [开发交付记录](implementation/gmail-g4.zh.md)。各阶段完成声明限所列证据，不表示多账号隔离、真实新邮件增量、安装或发布已验收。

**当前决策：Gmail 平台适配管理 Google OAuth，通知与工具统一调用 Gmail REST API；对话消息卡片是必需入口，设置页提供同一操作的管理与恢复。近期顺序为 G1a → G1b → G2 → G4。** G3 写入与 G5 Linux 多用户分别按需求推进。默认 GitLab／飞书／Scion 组合保持不变。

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
