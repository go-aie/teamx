# Scion 对话接入统一到 platforms connect

2026-12-16 · S1、S2 已在工作树实施，S3 已完成隔离实测。复测候选三轮均完成配置和回执确认，其中一轮缺少最终聊天回复。尚未发布或更新日常服务，S4 单独评审。

## 1. 推荐决策

**优先交付「首次接入一张连接卡，服务端结清一个 connect 操作」**。首批按 S1 → S2 → S3 推进，验收通过后一起发布。保留现有账号选择、失效连接重登录和设置页。S4 单独评审，完成后才移除选择卡内的登录流程。

用户在私聊或 Room 里说「帮我接入 Scion」，没有可用账号也没有待修复目标时，Agent 能直接发起 `connect start`。用户仍在卡片填写 PAT，点击「登录并继续」。即使这时关闭页面，已被服务端接纳的登录也能继续，Agent 收到可恢复的连接结果。后续仓库、工具与通知仍按原授权各自处理。

| 路径 | 能解决的问题 | 代价与取舍 |
|---|---|---|
| 只保留已有能力发现 | 降低误选命令的概率 | 连接已保存、选择未提交的窗口仍存在。可作为开发期间的基线 |
| **首次登录和精确复用走 connect** | 消除首次接入对选择提交的依赖，沿用连接回执、取消与接续 | 新增原生登录接线、持久化恢复和卡片适配。无需同时改共享凭据轮换 |
| 同期迁移所有重登录、重写各平台分派 | 进一步收敛旧代码 | 还涉及跨 Room 引用、失效身份、CLI 补权路由和升级。首批收益不足以覆盖风险 |

这里的优先级依据是可消除的失败路径和改动范围。尚无线上频次或真实模型前后对照，不能据此量化收益。不新增 `onboard`、父操作、后台编排服务或通用认证框架，不改变其他平台默认行为。

## 2. 实施前的现状与影响面

| 从调用方追到状态所有者 | 当前约束与实施含义 |
|---|---|
| [CLI](../internal/room/platform_connect_cli.go) → [Room](../internal/room/platform_connect.go) → [目录](../internal/app/platforms/catalog.go) | 工作树的 `SupportsConnect` 识别三类连接能力。Scion 只声明人类认证和选择。仅改准入会在输入校验、启动、公开投影、取消或恢复处失败。当前 `connect authorize` 从唯一的 ProfileAuthorization 推导 provider，不能直接拿来修复 Scion |
| [发现](../internal/app/platforms/guidance.go) → [Agent 摘要](../internal/room/platform_guidance.go) | `providers[].account_setup` 与 UI 的 `onboarding` 独立。当前选择声明优先，新增 connect 支持后仍需撤销 Scion 的 `Selection.AccountSetup` 标记。列表的 `platforms[]` 包括失效记录，只有 `connected` 为真才可按有效账号考虑 |
| [选择卡](../internal/web/assets/features/interaction-cards/scion.mjs) → [登录控件](../internal/web/assets/features/scion-account-login.mjs) | 浏览器调用登录、观察、保存、核验，再重读选择、刷新候选、提交草稿。最后一步受成员、草稿版本和候选变化影响。已保存连接与已提交选择是两项独立事实 |
| [人类认证入口](../internal/room/platform_authentication.go) → [Scion 适配器](../internal/app/builtinplatforms/scion/authentication.go) → [原生登录](../internal/platform/scion/auth.go) | 当前会话按 Space 在内存管理，登录的 session ID 和随机 Profile ID 相互独立。原生 Login 已校验实例、主体并返回 Profile 与 Validation。成功时移除 `.login-pending`，随后 Profile 可被发现。仅记录内存会话无法处理进程中断 |
| [连接存储](../internal/room/platform_connect_store.go) → [结果接续](../internal/room/platform_connect_notifications.go) | 当前持久格式接受 schema 1–3，通用恢复会把多数未终结的非 OAuth 等待操作结为 unknown。ConfiguredOrigin 有准入限制。启动恢复是恢复写者，status 只读。连接完成须有有效账号及 connected 分项 |
| [账号管理](../internal/room/platforms.go) → [registry](../internal/platform/registry/manager.go) → [验证](../internal/platform/registry/verification.go) | Plan/Commit 与验证可分次落盘。凭据轮换还要核对引用、暂停并结清在途调用。飞书的 [commitProfileConnectLocked](../internal/room/platform_connect_profile.go) 假定新建、固定实例和权限检查，不能原样复用 |

## 3. 用户意图与命令契约

先恢复同一原始请求已有的操作及成员回执。新请求优先使用已知、准确、有效的连接，否则从 `platforms list` 匹配平台、实例和原生账号。平台未装配或部署禁用时不推荐登录。读取失败不能当作零账号。

| 情况 | 首批行为 |
|---|---|
| 无匹配记录，或人类明确要求新增独立连接 | `connect start --provider scion`。已知规范实例才传 `--origin`，否则由人类在卡片补齐 |
| 已有唯一匹配的有效连接 | 一般配置直接用原 ID/version 执行已授权的 member 步骤。显式需要连接回执时支持 start 精确复用，无需再登录 |
| 多个有效候选或人类明确要求选择 | `selection start --provider scion --kind account`，由人类选择，保留精确 ID/version。只要求选账号不授权登录或修改配置 |
| 已有失效目标、需要修复或目标不清楚 | 保留现有账号卡的重新登录及影响范围确认，必要时先澄清。不得用新增连接替换原 ID，也不得自动挑第一个候选 |
| 需首次订阅且缺少已确认仓库 | 沿用独立的 repositories 选择和 `--scion-from-selection`。Workspace 由人类选择。只连账号时不触发这些步骤 |

首批目标示例，ID 为原步骤稳定的 32 位十六进制值，SEQ 为真实人类消息序号。

```sh
teamx platforms connect start --provider scion --name Scion \
  --operation-id OP_ID --source-seq SEQ --notify inbox \
  --message "请在下方卡片登录 Scion，完成后我会继续配置。"
teamx platforms connect status --operation-id OP_ID
teamx platforms connect status --source-seq SEQ
```

- 后两条是恢复入口。正常等待时，确认卡片与订阅后结束本轮，不轮询、不替用户取消。未订阅时不承诺 Inbox 接续。
- 复用额外传成对的 `--platform-id` 和 `--platform-version`，名称取观察值，实例若提供必须一致。服务端用原记录核实身份、版本和有效性，失效或冲突不降级成新建。若并发操作已经连上同一原生身份，普通首次接入应在写前停下，提示核对已有连接。不要为此给全局 registry 添加账号唯一性约束。
- 首批只处理账号。拒绝无关 OAuth 应用、权限、通知开关、原生参数及自行指定 Profile、程序或凭据。Scion 不需要 Gmail 的 `--only-platform`。在原拒绝点给出具体字段、是否已接纳及下一步。已接纳后结果不明时返回原操作查询依据。
- `completed` 只证明账号连接。按最新人类授权复核成员、账号、工具和通知的独立回执。普通接入保持现有工具及通知默认语义，明确限制优先。接续引用为 `platforms/connect/OP_ID`，按原 `result_version` 确认，不能拿它当选择结果或 member 回执。

## 4. S1 · 服务端成为连接操作的唯一写者

**实施记录**。测试装配显式设置 `Connection.LoginConnect`。人类通过 `POST /v1/platforms/interactions/login` 提交原 Room 和服务身份、caller、operation_id、version、origin（已固定时可省略）及 PAT。等待期限从创建起算 24 小时。Schema 4 记录独占 Profile 和计划保存的 Generation，公开回执裁剪私有证据。代码见 [Room 登录与恢复](../internal/room/platform_connect_login.go) 和 [Scion 适配器](../internal/app/builtinplatforms/scion/login_connect.go)。

[HTTP 与重启测试](../internal/room/platform_connect_login_integration_test.go) 使用隔离模拟 CLI 和真实 registry。接纳不确定时未启动 CLI，登录后中断可清理未发布凭据，仅保存未核验及账号不符均为 `unknown`，已核验时恢复同一成功回执。各窗口重启均未重写 registry。Room 定向 44 个顶层用例、定向 race 7 个、已有 Web 81 个用例通过。尚未执行新版卡片、真实模型、真实 Scion 或日常部署验收。

**先验证最难恢复的两个窗口**。用隔离的 Scion CLI 夹具和真实 registry，分别在原生登录成功但连接尚未保存、连接已核验但结果未写入时中断进程或重建管理器。前者要能识别独占凭据并安全结清，后者要能恢复同一成功回执。若无法证明归属或避免重复写入，先补足证据再进入前端阶段。

### 4.1 最小装配

1. 在 [Authentication](../internal/app/platforms/authentication.go) 旁增加可选的对话连接能力，由 [Scion 定义](../internal/app/builtinplatforms/scion/definition.go) 显式装配。只提供本次必需的交互类型、入参及证据校验、受保护登录与未发布凭据清理。复用既有运行时和登录实现。普通 Authentication、可选择账号或有 CLI Profile 均不能自行推出 connect 能力。
2. Catalog 校验声明完整、无冲突，有能力才参与 `supportsConnect`。目录、装配、Room 走同一选择结果。沿现有三类流程旁接入，集中在一个职责明确的 Room 文件处理这类操作。不要在核心判断平台字符串，不改飞书、GitLab、Gmail 的契约。单独提交后端时保持生产声明未启用，用测试装配验证，待卡片和指引就绪再切换。
3. Room 沿用 `startPlatformConnectLocked` 的来源、成员、操作 ID、输入重放、容量及平台 ID 分配。补齐 validConnectInput、validConnectProvider、publicPlatformConnectLocked、启动、取消、交互投影及启动恢复。按 [存储约束](../internal/room/platform_connect_store.go) 校验专属字段，拒绝混入其他认证族证据。
4. 建议在原 connect 快照增加最小可选登录证据，至少能区分未提交、已接纳尝试、已核验待保存，记录本次独占的 Profile 标识和必要的归属依据。优先复用 Version、ConfiguredOrigin、Profile、Account 和分项结果。新增持久语义用独立可识别格式，旧 schema 原样读写。仅为该能力放行人类补齐的 origin，不改 Input。公开输出显式裁剪内部证据，不能直接序列化含运行时信息的快照。

### 4.2 人类提交与执行

- 沿 [交互入口](../internal/room/platform_connect_interaction.go) 增加仅人类可用的登录动作。沿用原 Room、服务 epoch、原请求作者、目标成员仍在、operation_id、观察 version 及等待态检查。路由从原操作取平台，限制请求大小并严格解码。人类只提交必要实例和 PAT，不接受任意可执行路径、目标账号或 Profile。不得把 PAT 加进 Agent 的请求结构。
- 复用既有认证模块的受控程序解析、并发限制、超时、取消、关闭等待和错误脱敏。建议把原生登录公共部分从设置页会话中提取出来供两个入口使用。对话入口直接取得类型化的登录结果，不经 HTTP 自调用、浏览器转交或轮询设置页会话。不要持有 Room 锁执行 CLI。
- 在同一管理锁内校验并固定实例、目标和尝试标识，先持久化再启动。使用当前操作版本拦截双击和旧页面。持久化结果不确定时不启动。登录由服务端托管，HTTP 断开不等于用户取消。PAT 仅在当次人类请求及受控调用中短暂存在，不进入 Room 消息、日志、URL、快照、错误、事件或 Agent 参数。
- 登录完成后回锁重查操作、成员、取消、实例、目标和原生身份。复用 Login 已返回的有效 Validation，前提是与本次独占 Profile 和实际保存对象一致。用 registry 的版本化保存和验证路径，不复制登记规则，不重复发起登录。连接可按准确身份解析后才写完成回执并交由现有通知机制接续。
- 不引入新的持久队列。连接操作负责过程与结果，registry 负责账号事实，适配器负责私有凭据。设置页不依赖对话操作，不能借用尚未发布的对话 Profile。

### 4.3 状态、恢复和取消

| 中断点 | 应有结果 |
|---|---|
| 等待人类，尚未接纳 PAT | `waiting / authorization`，可刷新、重启后恢复原卡。明确等待期限，建议沿用选择卡 24 小时的用户预期，按创建时间计算。由现有生命周期调度或启动恢复结清，status 不写入 |
| 登录已接纳 | `running / authorization`。响应丢失先观察原操作。明确的凭据输入失败且本次资源已清理，可回原卡等待人类重新输入，推进版本。旧请求不得再次触发登录 |
| 核验成功，尚未或正在保存 | `running / connection`。提交前固定 Profile、账号和目标。重启时只核对，禁止重发 PAT 或按用户名猜测已成功 |
| 已保存，回执缺失 | 对照原平台 ID、实例、Profile、稳定账号及版本证据。仅准确匹配且已核验有效才补完成回执。只保存未核验、记录已被换号或证据不足时保留真实分项和 `unknown`，提示核对设置，不能重做保存 |
| 取消、成员离开或关闭 | 先阻止后续提交，取消正在执行的调用，等待实际结束再判定副作用。迟到成功不得绕过取消。已提交的连接保留，分项与可见摘要明确已发生的效果。取消不回滚已保存连接 |
| 已终结或通知投递中断 | 原结果版本不变。复用原通知、去重和 acknowledge。支持关闭通知。重启不重新执行登录、保存或成员配置 |

**最需要先验证的是凭据归属。** 当前 Login 成功后即可能被 Discover 找到。实现时先持久化服务端生成的独占 Profile ID，保留对话待发布标记或等效隔离，直至 registry 可证明已接管。确认 Discover、手工保存和并发操作均不能提前认领，仅过滤列表不够。设置页已有登录保持原行为。

启动先对账再清理。对已确认由本次创建、未被任何连接引用、无活动调用、无提交不确定性的凭据，走适配器的安全清理。未知归属、存储异常或清理失败保留证据，允许启动再次核对，不能靠扫描目录批量删除。覆盖进程死在创建目录、登录返回、registry 提交及回执落盘之间的窗口。终态若仍有待清理事实，不能被现有跳过终态的恢复循环遗漏。

应用注册对 Scion 不适用。沿用现有分项结构，卡片隐藏无关的应用步骤，不能伪报已创建 OAuth 应用。核对 [结果摘要](../internal/room/platform_operation_summary.go) 对取消及部分成功的表达，Room 中不暴露私有账号细节。

S1 完成条件是通过真实 HTTP 的人类提交和 Agent 状态查询走通上述路径，包括拒绝、取消、故障恢复及独立设置页回归。生产装配仍维持旧入口。

## 5. S2 · 卡片、发现和升级一起切换

**实施记录**。首次登录使用 `scion_login` 连接卡，浏览器只提交一次受保护的登录请求，响应丢失时重读原操作。选择卡继续承接历史请求、多账号选择和重登录。已移除内部 `Selection.AccountSetup` 分派，保留公开 `providers[].account_setup`，由连接能力推导。两个入口在创建前双向检查同一成员、原消息和平台，冲突时返回原引用和查询命令。仓库选择与 member 操作仍独立。

**升级实测**。用 `7b1f073` 隔离副本生成等待中的 Scion 账号卡，新版扫描读回原版本，文件内容不变。旧前端夹具遇到新版交互类型会提示刷新，未提交登录。新版创建的 schema 4 等待回执可由新版读回，旧版扫描该副本返回 `invalid snapshot`。**写入 schema 4 后不能直接切回旧二进制**。回退版本需先具备读取和保留新记录的能力，不能删除回执或覆盖新凭据。旧卡已提交后的恢复由新版组件测试覆盖，跨版本服务验收见下方 S3 记录。

**组件验证**。架构、目录、Scion、工具、Web Go 测试、Room 定向集成与 race 通过，Web 选择和连接共 84 例通过。未执行 Chromium、真实 Agent、真实 Scion 或日常部署验收。

### 前端与 Agent

- 从 `createScionCards` 注册连接卡，复用 [连接卡](../internal/web/assets/features/interaction-cards/connection.mjs) 的展示、取消、接续和终态收起。提取必要的 PAT 表单、实例提示与受限 PAT 链接。不能让新卡调用旧卡的 save、verify、submitDraft。检查等待、取消、未知和自动接续文案，移除本流不适用的应用配置提示。沿用选装资源生成规则，不手改生成的装配表。
- 提交后清空密码，pagehide、销毁、换 Room 或换成员同样清空。普通刷新事件不重建正在输入的控件，不把密码写入前端状态快照。禁止重复提交，丢响应按原操作查询。保留人类取消、键盘操作、可访问名称、移动端布局及登录后独立仓库卡的时序。
- 一次切换能力声明、`platforms list`、会话能力摘要、usage、CLI 局部帮助和示例。检查 [Scion configuration](../internal/app/builtinplatforms/scion/guidance/configuration.md)、[selection](../internal/app/builtinplatforms/scion/guidance/selection.md)、[tools](../internal/app/builtinplatforms/scion/guidance/tools.md) 及 [公共 Skill](../internal/platform/tool/skills/platforms/SKILL.md)。删除「Scion 永远不用 connect」等过时规则。具体接入步骤只在平台 Skill 维护。
- 首批保留 `account_setup=connect` 作为发现结果。检查全仓实际消费者、外部扩展和已有解析兼容性。若所有支持对话接入的声明均只需 connect，可在同次清理无消费者的 `Selection.AccountSetup` 等内部机制。公开字段去留单独按兼容证据判断，不再增加第二份可变路由。

### 升级和幂等

1. 不迁移现有账号、工具绑定、订阅、Workspace、历史操作及事件引用。老卡按原 selection ID/version 提交和确认。新旧请求重试先找原操作，在校验原身份与固定输入后返回原回执，不把 selection 伪装成 connect。
2. 两族当前互查相同 ID，但不同 ID 的同源请求仍可能并存。在管理锁内、创建前双向检查同 Room 实例、成员及 Membership、同人类 seq、同平台的账号接入。旧账号卡等待或已提交时，拒绝重开同一接入，明确给出原 selection 引用和恢复命令。已有连接操作时，旧客户端也不能为同一接入再开登录卡。终态失败、取消、未知都不能作为自动换 ID 重试的依据。
3. 旧账号选择记录无法可靠区分「只选账号」与「登录并继续」。首批对同源独立账号卡保守返回原引用，提示核对原意，不能自动当作连接成功。确需另一项独立账号动作时使用新的人类请求。此限制不适用于同源仓库选择、member 步骤或其他平台的选择。保留现有 connect 对同成员同 seq 同 intent 的唯一性，首批不扩展一条消息发起多个平台连接。
4. 老卡只在原来的有效期内继续使用原控件。S4 前重登录仍使用同一控件，不能按升级日期删代码。检查旧 Agent 已加载的 Skill、缓存前端和新后端混用，不能只测全新会话。若新版本写出旧版无法识别的 connect 记录，旧版扫描目录可能失败。发布前用隔离副本验证读回与回退，不能假设切回二进制即可恢复，不能删除回执或覆盖新凭据来降级。

## 6. S3 · 验收与测试取舍

### S3 实测记录 · 2026-12-16

**组件与 Chromium**。架构、目录、Scion 适配器、原生模块、平台工具和 Web Go 包通过。定向 integration 56 个顶层用例、race 8 个、Node 84 个通过。扩展已有核验后中断用例，重启补回成功结果，再次投递仍是原成员的同一 Inbox 序号。

[Chromium](../internal/room/platform_selection_scion_login_browser_test.go) 的 4 个顶层用例覆盖 5 条路径。首次登录和新 Space 各提交一次，模拟 CLI 等到提交页关闭后才返回。新页面恢复原卡，只有一个已核验连接（版本 2）和一份 connect 结果（版本 1），没有 selection 操作或浏览器 save、verify 请求。另一 Space 的凭据逐字节不变。旧账号卡重启后继续提交，重登录保留 ID，仓库卡仍独立。

首次运行发现私聊刷新时自动展开唯一成员会清空正在输入的 PAT。已修正成员切换判断，时区刷新保留原控件、焦点和输入，实际切换成员、提交或离开页面仍清空。

**跨版本**。在两个独立临时数据目录用 `7b1f073` 分别创建等待卡和已提交未确认卡。新版 Room 服务和管理器均拒绝另开同源 connect。等待卡在新版 Chromium 登录并提交，已提交卡保留原结果版本和 Inbox 序号，均可确认。另起请求写入 schema 4 后新版重启恢复原 ID 和版本，旧版打开两个隔离副本均报 `invalid snapshot`。禁止直接回切旧二进制，未验证带兼容读取能力的回退版本。

**真实 Agent**。[用例](../internal/room/platform_connect_scion_real_test.go) 和[复跑入口](testing.zh.md#scion-对话接入验收)使用默认助理、新会话、真实 DSH、`deepseek-v4.1-flash-1017`、各自版本的 TeamX CLI 和内置指引。只发「帮我接入 Scion」。Chromium 在人类卡片填写模拟凭据、选择 `Owner/repo` 并取消勾选 Workspace。没有提示命令、指定 Skill 或向模型直接注入结果。

每轮先基线再候选。基线首写为 `selection start --kind account`，候选为 `connect start`。下表两侧依次为基线与候选。平台调用按 Agent 访问 skill、list、connect、selection、member 的 HTTP 次数统计，不含浏览器交互和原生登录。模型输入、输出是每次模型请求的用量累加，含重复上下文。平台拒绝不含到达 HTTP 前的本地 CLI 错误。

| 轮次 | 平台调用 | 模型请求 | 输入 token | 输出 token | 异常与差异 |
|---|---:|---:|---:|---:|---|
| 初测 1 | 14 / 14 | 22 / 19 | 571,085 / 493,122 | 2,375 / 2,159 | 候选漏确认连接 |
| 初测 2 | 12 / 12 | 18 / 17 | 451,272 / 419,604 | 2,348 / 1,958 | 两版均发出两次确认 |
| 初测 3 | 14 / 11 | 21 / 20 | 533,729 / 519,374 | 2,424 / 2,509 | 候选漏确认连接 |
| 复测 1 | 14 / 14 | 19 / 19 | 492,218 / 483,049 | 2,230 / 2,469 | 基线浏览器候选查询一次 409。候选缺少最终聊天回复 |
| 复测 2 | 13 / 12 | 19 / 17 | 464,965 / 425,347 | 2,042 / 1,970 | 基线漏确认账号选择 |
| 复测 3 | 14 / 13 | 24 / 18 | 620,912 / 451,939 | 2,438 / 2,042 | 两版均确认两份结果并回复 |

两组共 12 次运行均只登录一次，出现一张账号卡和一张仓库卡。两次结果经原会话自动接续，最终账号有效、工具已开启、通知已订阅指定仓库。均未误取消或重试写入。初测按请求路径检查确认动作，未采集 HTTP 状态。候选两次只确认仓库选择，因此在 Scion 指引中明确进入独立仓库选择时要结清连接结果，并将两个结果各自的 `handled_version` 加入验收。

复测候选三次均确认了两项结果，平台 HTTP 无拒绝。基线第二轮因原账号选择未确认而未通过。复测候选第一轮虽完成全部配置与确认，但 Room 里只有两条卡片结果，缺少 Agent 的最终回复。已对留存消息逐轮复核，并补上最终结果之后需有可见回复的断言。按此标准，复测两版各有两轮完整通过。补上断言后单独再跑一次候选版，配置、两份确认与可见回复均通过，不计入交替对照。尚不能宣称稳定改善，也不能把配置已保存当作用户已收到反馈。

**额外抽查**。只连接账号时，工具和通知保持关闭。两个已有账号时由人类选择第二个，只有该账号开启工具与通知，未再次登录。这两次在创建前分别有一次 connect 和 selection 状态查询返回 404，均未重试写入。另发「取消刚才的接入」后，原操作取消并确认，零登录、零连接。三项均有聊天回复。

**范围**。以上是 macOS 隔离验收。未验证真实 Scion、实际 Issue 投递、其他部署组合或 Linux。未发布，未更新 Mac 或 Linux 日常服务。S4 保持独立评审。

### 实施前核对的基线

在上述工作树运行了下方两组定向测试。11 个 Go 顶层用例及 81 个 Node 用例通过。它们证明现状，包括 **Scion 目前会拒绝 connect**。未执行新方案、真实模型、浏览器、真实 Scion 服务或日常部署验收。

```sh
go test -tags integration ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/room -count=1 \
  -run 'Test(PlatformCapabilitiesSharedByUIAgentListAndUsage|PlatformConnectUnsupportedProvider|PlatformConnectRestartReconcilesSavedConnectionWithoutWritingAgain|PlatformConnectSaveUnknownNeverReplaysConnection|PlatformSelectionIdentityExpiryCancellationAndRecovery|ScionAuthDiscoveryLoginSaveAndNoSecretResponses|ScionAuthFailureCancelAndShutdownSettleCLI|ScionSpacesCredentialIsolationLogoutAndRestart|ScionPATFailuresAndCancelledUnpublishedProfile|AuthenticationCancelWaitsForNativeCompletionAndSuppressesLateSuccess|PlatformGuidanceViewsPreserveSelectionAndOwnership)$'
node --test internal/web/tests/web_platform_{selection,connect}_test.mjs
```

### 需要修改或扩展的覆盖

| 所属层级与现有锚点 | 必须保护的行为 |
|---|---|
| Catalog、[能力集成测试](../internal/room/guidance_selection_integration_test.go)、[局部帮助](../internal/room/cli_help_views_test.go) | 更新 Scion 的预期入口。覆盖只有 Scion、混合、空选择、禁用、仅提供人类认证而无 connect 的声明。UI/list/Agent 保持一致，缺少平台不泄漏指引 |
| [TestPlatformConnectUnsupportedProvider](../internal/room/platform_interaction_message_test.go) | 换成显式装配的无 connect 能力夹具，保留 unsupported_operation、not_applied、准确 Skill 和无操作副作用断言。另保留未选平台拒绝。原 Scion 正常路径加入正向接入测试 |
| [原生登录](../internal/platform/scion/auth_integration_test.go)、[适配器](../internal/app/builtinplatforms/scion/authentication_test.go) | 扩展现有进程夹具验证待发布隔离、失败清理、迟到成功、未知提交保留和设置页不受影响。敏感输入通过真实 HTTP JSON 边界验证，不能只检查 Go 对象。比较存储前先初始化 registry，排除首次创建 InstallationID 的影响 |
| [Room 连接](../internal/room/platform_connect_test.go)、[认证](../internal/room/platform_scion_auth_integration_test.go)、[选择](../internal/room/platform_selection_test.go) | 用轻量夹具做版本、身份、参数、精确复用、无效凭据后重填、取消及同源冲突矩阵。通过可控阻塞和写入故障验证接纳前后、登录后、保存后、核验后和通知前的恢复。断言原生调用次数、凭据归属、registry 版本、分项回执和唯一投递。旧的其他平台恢复测试不能替代新分支 |
| [Web 选择](../internal/web/tests/web_platform_selection_test.mjs) 与 [连接](../internal/web/tests/web_platform_connect_test.mjs) | 新卡只发受保护提交，刷新、SSE、双击、切换成员、丢响应不重发。旧卡继续覆盖重登录、多个候选、旧草稿和已保存未提交。迁移完成后逐条移交独有断言，再移除过时的浏览器写入编排测试 |
| [Chromium](../internal/room/platform_selection_scion_login_browser_test.go) | 把首次登录及新 Space 主例切到 connect，旧卡保留一条升级恢复，重登录保留原例。模拟 CLI、真实 HTTP，登录接纳后关闭页面再打开，验证连接只保存一次、原 Room 获得 connect 引用、没有附带 selection、其他 Space 的凭据不变 |
| [DSH 配置测试](../internal/room/platform_configuration_dsh_real_test.go) 与 [真实成员测试](../internal/room/platform_member_scion_real_test.go) | 前者指定仓库卡并直接注入结果，后者明确要求选择已有账号，均不证明首次入口选择。沿用其隔离环境，增加无账号自然请求，使用正常指引和实际输入接续，不预告命令或强制读某个 Skill |

按[测试指南](testing.zh.md)分阶段运行。除上面的基线回归，还应显式运行新增测试。下例约定新增接入用例以 `TestScionConnect` 命名，执行时核对名称和实际运行数量，避免空匹配。

```sh
go test ./internal/architecture ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/platform/tool
go test -tags integration ./internal/room -run 'Test(ScionConnect|PlatformConnect|ScionAuth|ScionLogout|ScionSpaces|PlatformCapabilitiesShared|ScopedHelp|PlatformSetupProviderRoutes|PlatformSelectionGuidance)'
go test -race -tags integration ./internal/room ./internal/app/builtinplatforms/scion -run 'Test(ScionConnect|ScionAuthFailureCancel|AuthenticationCancelWaits)'
TEAMX_SELECTION_BROWSER=1 go test -tags e2e ./internal/room -count=1 -v -run 'TestScion(Connect.*Browser|AccountSelectionLoginBrowser|NewSpaceAccountLoginBrowser|RepositorySelectionBrowser)$'
```

### 首批完成标准

- **操作正确性**。首次请求、一条登录提交、一次有效保存、一个稳定的 connect 结果。未授权时工具和通知不变。原请求可查，出现超时或崩溃不重放凭据。旧卡继续工作，仓库选择和成员回执独立。身份变化、迟到成功、关闭和空间隔离通过定向及 race 验证。
- **真实 Agent 对照**。以包含发现改动的基线和候选版各建隔离环境，固定模型、指引来源和账号状态，交替至少三轮「帮我接入 Scion」。再抽查「只连接账号，不开工具和通知」、已有多个账号及「取消刚才的接入」。原生边界可用隔离模拟 CLI，人类侧提交测试凭据，模型不可见。记录首个写命令、错误及重试、误取消、卡片数、调用次数、上下文用量、是否自动接续、最终三项实际状态。基线按当时正确入口评分。报告逐轮差异，样本不足不宣称稳定改善。
- **发布边界**。组件通过后才做 Chromium 和真实 Agent 验收。真实 Scion、不同部署组合和日常服务分别记录，未跑项明确保留。需要验证 Linux 时使用隔离实例，不改现有服务。发布前验证升级中的等待卡、已提交未确认结果、新快照重启和回退兼容。

## 7. S4 · 单独评审重登录和清理

当首批通过且确有重登录需求时，再将失效连接移入 `connect authorize`。保留现有免填 provider 的命令。先验证绑定成员与目标，服务端按原操作或准确平台 ID/version 解析 provider，避免 CLI 猜测。丢响应恢复优先按原 ID 查回执，不能因授权后版本已变而拒绝恢复。回归飞书原有补权。

重登录必须锁定旧 ID、实例、名称、身份及共享影响范围。核实失效记录仍能证明哪些身份，证据不足时不得静默换号。保留原来的引用确认、版本冲突、查询暂停与结清、旧凭据清理及通知绑定规则。多个失效候选的显式选择和单击恢复体验必须有替代入口后才能撤掉旧路径。

最后检查全部旧等待卡和历史回执。仅在旧卡能自然过期或有已验证的续办路径时移除登录控件。保留纯账号选择、仓库选择、设置页认证与原有历史读取。若首批已解决主要误用且重登录稳定，可停在 S3，不为形式统一继续扩大范围。
