# TeamX 插件架构

判断一个成员能否使用某项能力，要依次查三件事。**构建入口编入了什么？部署启用了什么？当前 Space 和成员获得了哪些授权？** 例如，standard 默认编入 GitLab。要在多用户部署使用管理员维护的 GitLab OAuth 应用，还要启用部署级应用、配置应用、完成账号授权并绑定成员工具。登录 TeamX 用本地账号还是 OpenCSG，由另一条路径决定。

## 从配方到成员

下图以常规多 Room 服务为例。Go 入口选择平台、外部扩展、路由、登录和个人网关。「固定依赖」表示即使入口选择为空，公共启动路径仍会编入这些实现。服务根据运行参数决定何时创建实例。

```text
产品声明 → 默认选择或显式 Recipe → Gordis Build 生成 main
    ├─ supply + 依赖锁 + 已选平台 → 随包依赖、宿主依赖、辅助程序与清单
    └─ service_targets → 生成交付策略 → 服务安装和升级核验
入口额外选择
    ├─ 源码 cmd/teamx（四平台）、旧外部入口、v1 生成入口
    │   └─ extension.Compose → boot.Run（补入原有本地登录、OpenCSG 登录与个人网关）
    └─ v2 生成入口 → extension.Compose（平台、工具、路由和所选应用能力）
    ↓ 共用启动路径
boot/selected.Run（使用组合内的平台、路由和部署目录，固定导入 Computer）
    ├─ extensions check → 静态扩展声明、实际应用能力 ID
    └─ room.Application.Run（平台、路由、部署能力目录）
        ├─ service、init/doctor、access → 按部署配置核对选择
        └─ serve → runServerOnce
            ├─ config.toml → [profile] 展开或 [deployment] 解码 → 统一部署配置
            ├─ resolveLogin → 身份源、准入、登录操作、网关策略
            ├─ bindLogin → 部署级登录客户端和可选 Hub 客户端
            ├─ 安装登记 + 物理 release → 核对执行描述 → native 或 SRT
            └─ serverAccess → spaceServer
                └─ SpaceRuntime（按 Owner 和 Space 绑定）
                    └─ roomManager
                        ├─ 平台连接、工具、通知 ← 所选 Catalog
                        └─ Room → 成员 → Agent Backend（固定依赖 DSH、Codex）
                                          └─ DSH 模型请求 ← 所选路由
```

1. **决定入口。** 打包器从[产品选择](../scripts/package-profiles.mjs)取默认值，显式配方由 [recipe.Normalize](../build/recipe/recipe.go) 规范化。[生成器](../build/recipe/generate.go)核对 Gordis Build 解析的包，只为所选条目生成导入和 `Extension()` 调用。开发时直接运行 [cmd/teamx](../cmd/teamx/main.go) 则使用[四平台集合](../builtin/platforms/catalog.go)，不经过生成器。
2. **组合声明。** [extension.Compose](../extension/extension.go) 调用[内部组合逻辑](../internal/app/extensions/compose.go)，校验重名、平台贡献和路由唯一性。[应用入口](../builtin/application/)每个只贡献一种类型化操作。[贡献校验](../internal/app/extensions/application.go)核对保留短名、实现和单例约束。个人网关要求相同提供方的登录。外部作者可声明账号、工具和通知来源，不能凭名称接管登录或凭据处理。
3. **进入服务。** [兼容入口](../boot/run.go)为历史调用方补入原有供应。显式选择直接使用[共用入口](../boot/selected/run.go)，空目录也原样传入。共用入口处理私有重执行和 `extensions check`，其余命令交给 [Application.Run](../internal/room/cli.go)。[启动路径](../internal/room/serve.go) 将平台目录交给 `serviceConfig`，路由和部署级客户端交给 [spaceFactories](../internal/room/deployment.go)。
4. **绑定到 Space。** [spaceServer](../internal/room/space_server.go) 管理目录和运行实例。[newSpaceRuntime](../internal/room/space_runtime.go) 按 Owner 和 Space 绑定执行环境，沿用部署提供的路由。[运行装配](../internal/room/space_runtime_serve.go)把目录交给管理器，启动所选连接和通知，恢复 Room。关闭时由管理器结清所属服务，重新打开会创建新的运行实例和 epoch。

## 产品、配方与历史安装

[产品声明](../build/recipe/platform-delivery.json)给出各产品的默认平台、路由、资源变体、供应集合和服务目标。`model_routing_entries` 将受信路由 ID 映射到 Go 入口。`supply` 引用[依赖锁](../packaging/dependencies.lock.json)的 `profiles`，其中记录可供应的依赖。下表只列出 Node、DSH 以外的随包依赖。四种当前产品都使用 `selected/v1`。

| 入口 | 平台 | OpenCSG Auto | 额外随包依赖 |
| --- | --- | --- | --- |
| core | 无 | 无 | 无 |
| standard | GitLab、飞书 | 无 | glab、lark-cli |
| opencsg | GitLab、飞书、Scion | 有 | glab、lark-cli、scn |
| full | GitLab、飞书、Scion、Gmail | 有 | glab、lark-cli、scn、Git |
| 历史默认 standard | GitLab、飞书、Scion | 无 | glab、lark-cli、scn |

[交付计划](../scripts/package-profiles.mjs)保留供应集合中的基础依赖，按所选平台筛选 CLI。未随包供应的所选 CLI 由宿主提供，Go 辅助程序始终按平台归属构建。例如将 standard 的平台改为 GitLab 和 Scion 后，会带 glab、scn 及两个辅助程序。若使用 core 供应，则只带这两个辅助程序，宿主提供两个 CLI。[资源清单](../internal/web/resources.json)和[随包文件](../packaging/bundle-files.json)分别决定 Web 资源和团队模板。

[生成脚本](../scripts/generate-delivery-policy.mjs)给独立构建模块提供[供应名称与目标](../build/recipe/supply.json)，给运行时提供[静态交付策略](../internal/delivery/policy.json)。[归档核验](../internal/delivery/manifest.go)从内置策略和组合重新计算计划，对照清单和实际文件。设置 `service_targets` 只允许列表内目标安装，空列表关闭服务安装。standard 和 opencsg 沿用四个原生打包目标，只有 Linux amd64 附带 SRT，模型交付验收标记仍限 Linux amd64 和 macOS arm64。适用目标与实际验收范围分开记录。

安装器的 `--profile` 选择发行产品，服务读取 `config.toml` 中的 `[profile]` 或旧 `[deployment]`。新增产品不会自动获得[正式发布](../scripts/package-release.mjs)、[在线升级](../internal/room/service_release.go)或[旧版本迁移](../internal/room/service_composition.go)资格。正式发布仅含 core 和 standard，联网新装默认 standard。已有 standard、opencsg 默认组合可按原产品查询升级，发行缺包时使用精确离线归档。**OpenCSG 登录、Hub 取个人 Key、Auto 路由和 Scion 是四项独立能力。** 满足多用户运行条件时，standard 可用 OpenCSG 登录，opencsg 也可用本地账号。

- 打包未传配方时使用产品默认值。显式[旧配方](../build/recipes/default.json)省略 `platforms` 时仍选历史三平台，省略 `resource_variant` 时沿用 `legacy-full/v1`。[空平台配方](../build/recipes/minimal.json)的 `"platforms": []` 保持为空。要同时裁剪嵌入资源，应显式选择 `selected/v1`，见[构建与打包约定](../build/README.zh.md)。
- 产品默认值和显式配方都可指定 `application_plugins`。省略沿用原供应和组合 v1。显式列表使用组合 v2，`[]` 只保留个人访问，平台和 Auto 仍各自选择。`application_plugin_entries` 把类型 ID 映射到保留短名，Go 入口按 ID 在 `builtin/application/` 下定位。
- 组合 ID 取决于版本化的组合结构、排序后的入口、固定基础和资源变体，v2 另含排序后的应用能力 ID。显式列出全部能力也有独立的升级身份。[旧清单缺少组合](../internal/delivery/products_test.go)时仍按历史默认组合解释。`composition.default` 标记历史约定，判断当前产品默认值用 `IsProductDefault`。
- [普通升级](../internal/room/service_composition.go)要求同产品、同组合。定向迁移要求安装登记和当前清单都明确记录历史 standard 组合。目标程序用自己的目录[只读检查已有 Space](../internal/room/service_platform_preflight.go)，包括暂停和归档的 Space。旧连接或成员授权仍需 Scion 时，迁往新 standard 会被拒绝。操作与[恢复](../internal/room/service_backup.go)见[旧 standard 的定向迁移与回退](linux-deployment.zh.md#旧-standard-的定向迁移与回退)。

## 从现有 TOML 跟到登录和执行

[严格解码](../internal/room/config.go)按节是否出现区分输入。两节同时存在即拒绝，旧配置直接进入原部署类型。新配置先按声明顺序[展开 Bundle](../internal/room/application_profile.go)，再追加显式实例。`personal` 和 `managed` 各贡献一个 `id = "users"` 的 `teamx/users/personal` 或 `teamx/users/managed`，也可直接写等价的 `[[profile.instances]]`。空列表不补默认值。部署内 ID 唯一，每项能力至多选一次，必须有用户体系。托管用户必须选一种登录，个人用户不接受托管登录或网关。实例 ID 只用于配置。

两种输入共享策略校验、[登录选择](../internal/room/deployment_login.go)和身份源检查。缺少实现时按原字段报错。安装 v2 包时，[目标程序](../internal/room/service_cli.go)也会只读核对配置，避免用安装 CLI 的能力代替目标程序的能力。服务在 Home 锁内核对已有身份后才刷新资源、登记身份和恢复会话。配置不能改变编入的平台、路由或业务授权。完整对照见[安装指南](installation.zh.md#应用配置与旧格式对照)。

以下是三个独立新业务根的首次安装配置片段。使用 `--deployment-config` 时，文件需为私有的 0600 普通文件。个人示例可独立使用。两个多用户示例各自在文件开头加上下面的 HTTPS 代理设置，实际部署要替换域名、身份和凭据引用。完整步骤见 [Linux 部署](linux-deployment.zh.md#4-首次配置与安装)。

```toml
[server]
listen = "127.0.0.1:8088"
access_mode = "proxy"
public_base_url = "https://assistant.example.com"
trusted_proxies = ["127.0.0.1"]
```

### 个人使用

```toml
[profile]
version = 1
bundles = ["personal"]
```

常规启动未指定部署模式时走个人路径。显式传入[首次安装文件](../internal/room/service_initial_config.go)则必须选择用户体系。使用新 Home 时，[prepareFirstAccess](../internal/room/first_access.go) 先记录操作者，再准备访问凭据，中断后沿用同一身份。[newServerAccess](../internal/room/server_access.go) 调用 [registerPersonalSpace](../internal/room/space_identity.go) 登记或恢复用户和默认 Space。个人执行默认使用 native，也可在满足条件时选 SRT。访问方式见[首次使用与访问](installation.zh.md#首次使用与访问)。

### 多用户，本地账号

[仅本地登录配方](../build/recipes/local.json)保留 standard 的 GitLab、飞书和随包程序，指定 `"application_plugins": ["teamx/auth/local"]`。该入口的依赖图和 SDK 编译输入都排除了 OpenCSG 登录及网关实现。使用这个包时，在上面的代理配置后加入以下内容。多用户服务仍要求 Linux amd64 开发包和 SRT。

```toml
[profile]
version = 1
bundles = ["managed"]

[[profile.instances]]
id = "login"
plugin = "teamx/auth/local"
```

[准入检查](../internal/room/hosted_users.go)拒绝外部认证参数。[部署选择](../internal/app/deployment/catalog.go)只为本地账号选中密码校验操作，开放本地账号管理和 Web 管理员入口。管理员通过[管理 CLI](../internal/room/user_management_cli.go) 或独立的 [Web 管理员](../internal/room/web_admin.go)预建账号。[loginLocal](../internal/room/local_accounts.go) 按本地账号状态检查令牌或调用 `VerifyLocalPassword` 校验密码，签发固定期限的浏览器会话。账号来源绑定安装 ID，Web 管理会话没有业务 Space 访问权。详见[内置账号与本机管理](linux-deployment.zh.md#内置账号与本机管理)。

### 多用户，OpenCSG 登录

```toml
[profile]
version = 1
bundles = ["managed"]

[[profile.instances]]
id = "login"
plugin = "teamx/auth/opencsg"
[profile.instances.config]
issuer = "https://iam.opencsg.com"
client_id = "REPLACE_WITH_CLIENT_ID"
client_secret_file = "/srv/teamx/client-secret"
allowed_subjects = ["REPLACE_WITH_VERIFIED_SUBJECT"]
```

[resolveLogin](../internal/room/deployment_login.go) 校验准入和会话期限，再由 [OpenCSG 适配器](../builtin/application/auth/opencsg/extension.go)校验客户端参数，去掉 issuer 末尾的斜杠得到身份源。原始 issuer 仍用于[会话绑定](../internal/room/access_sessions.go)。登录按钮使用实现提供的显示名。管理员可以查询和停用外部用户，本地账号的创建、删除、密码重置和 Web 管理员入口保持关闭。

- [首次安装预检](../internal/room/service_initial_config.go)和启动调用 `bindLogin`，按需检查私有文件，调用所选工厂。启动时每项客户端只创建一次，首次访问后重读配置仍复用已经核对的选择。[openHostedLogin](../internal/room/space_server.go) 复用客户端恢复会话。
- [init 和 doctor](../internal/room/bundle.go)、[访问管理](../internal/room/user_management_cli.go)、[升级检查](../internal/room/service_cli.go)和 [SRT 恢复预检](../internal/room/service_execution_preflight.go)可以静态核对选择和已登记的身份源，无需打开 IAM Secret。缺少所选登录实现或 Hub 不兼容时，拒绝该配置。普通 Space 读取自身模型配置不会重新装配部署。

仅编入 `teamx/auth/opencsg` 时可用上例，网关协议实现会被排除。要启用个人 Key 获取，还需编入 `teamx/model-gateway/opencsg` 并追加网关实例，按需配置公开模型提示。只预填时仅保留下面的 `[profile.model]`。启用前先核对 [IAM 与 Hub 兼容条件](opencsg-login.zh.md)。

```toml
[[profile.instances]]
id = "gateway"
plugin = "teamx/model-gateway/opencsg"
[profile.instances.config]
hub_origin = "https://hub.opencsg.com"

[profile.model]
base_url = "https://ai.space.opencsg.com/v1"
model_id = "deepseek-v4.1-flash-1017"
```

两种多用户配置都要求 **Linux、开发构建、通过检查的 SRT 和登录验证**。安装 SRT 服务还要求 amd64 和普通服务账号。种子文件不接收执行节。[安装器](../internal/room/service_execution.go)依据 `--execution`、`--srt-endpoint` 和物理 release 生成私有描述文件。只有旧格式回写 `deployment.execution`。使用 Profile 的服务由注册和物理 release 绑定，禁止手填 `profile.execution`。独立启动可显式指定该节。[升级](../internal/room/service_cli.go)在停服前和切换前调用目标程序核对 Profile，[恢复预检](../internal/room/service_execution_preflight.go)按备份记录的版本读取暂存 Home 的描述。启动时 [checkManagedExecution](../internal/room/server_layout.go) 核对安装绑定，[selectAgentExecution](../internal/room/agent_execution.go) 检查业务根、隔离环境和回调端点。多用户缺少 SRT 会停止启动。个人和多用户的业务根不能通过修改模式互换。

## 核心模块与插件的职责

| 能力与契约 | 实现与选择入口 | 状态和生命周期归属 |
| --- | --- | --- |
| 构建与交付 · [Recipe](../build/recipe/recipe.go) | 产品默认值或显式的 `platforms`、`tools`、`model_routing`、`application_plugins`、资源变体 | 构建器记录组合和编译输入，打包器按 `supply` 和平台归属生成清单，[交付模块](../internal/delivery/delivery.go)按投影核对供应及服务目标，[服务管理](../internal/room/service_manager.go)核对登记、切换和恢复 release |
| 静态扩展 · [Extension → Composition](../internal/app/extensions/compose.go) | 平台工厂、外部声明、至多一个路由插件及[部署能力目录](../internal/app/deployment/catalog.go) | 组合只保存已校验的声明，不读取凭据或启动进程。入口持有组合，业务模块管理运行资源 |
| 平台、工具与通知 · [Catalog](../internal/app/platforms/catalog.go) | [内置平台](../builtin/platforms/)及[外部扩展](extensions.zh.md)。部署级 GitLab 应用另看 `profile.gitlab.enabled` | [部署应用目录](../internal/room/application_catalogs.go)按 Owner 和 Space 提供应用来源。[Registry](../internal/platform/registry/)管理连接和授权，Room 管理[成员绑定](../internal/room/tools.go)，管理器负责[连接](../internal/room/platform_connection_runtime.go)与通知的启动和关闭 |
| 应用 Profile · [配置展开](../internal/room/application_profile.go) | 版本 1 的 Bundle、用户、登录和可选网关实例，共用部署策略 | 启动快照持有选择，服务登记持有执行授权，每个物理 release 保留独立描述。配置展开不读凭据或启用平台 |
| 部署与 Space · [spaceFactories](../internal/room/deployment.go) | [启动配置](../internal/room/config.go)给出模式、访问和资源策略。个人从默认 Space 启动，多用户从已发布的目录启动 | `serverAccess` 管访问身份，`spaceServer` 管目录、路由和运行实例，[SpaceRuntime](../internal/room/space_runtime.go)管理单个业务根，[Room](room-architecture.zh.md)保存消息、成员和执行事实 |
| 个人与本地登录 · [serverAccess](../internal/room/server_access.go) | 个人访问设置或多用户 `teamx/auth/local`，[本地入口](../builtin/application/auth/local/extension.go)绑定 Room 密码校验函数。关闭绑定后 Room 仍含本地账号代码 | 个人登记由 `registerPersonalSpace` 恢复。本地账号由 `hostedUsers` 管理，[浏览器会话](../internal/room/access_sessions.go)由宿主保存和撤销 |
| 外部登录 · [Provider、RenewableProvider](../internal/authn/authn.go) | [Login](../builtin/application/auth/opencsg/extension.go) 提供身份源、显示名和 [OIDC 工厂](../internal/authn/opencsg/oidc.go)。协议实现负责身份验证与令牌刷新 | 宿主管理登录尝试、准入、账号、会话和撤销。持续登录所需的授权材料由[会话续期模块](../internal/room/access_session_renewal.go)持久化和恢复 |
| 模型预填与个人 Key · [GatewaySource](../internal/app/deployment/catalog.go) | 多用户 `[profile.model]` 提供公开提示。[Gateway](../builtin/application/model-gateway/opencsg/extension.go) 提供可信目标、模型兼容参数和 Key 格式检查。匹配的登录另配 `hub_origin` 时，适配器构造 [Hub 客户端](../internal/authn/opencsg/gateway/oauth_gateway.go) | `hostedUsers` 按用户保存网关 Key。[modelService](../internal/room/model_service.go) 管理 Space 模型目录、凭据引用和验证回执，[modelController](../internal/room/model_management.go) 恢复未完成的变更 |
| 模型路由 · [modelrouting.Plugin](../internal/modelrouting/plugin.go) | 配方选 [opencsg-auto](../builtin/modelrouting/opencsg/extension.go)。插件声明预设名称、说明、连接目标、可选档位及初选档位，模型条目保存 `auto_profile` | [DSH](../internal/agent/dsh/routing.go) 校验目标、档位和执行凭据。Space 保存模型选择和验证结果，路由插件不发放 Key |
| Agent 与执行环境 · [agent.Factory](../internal/room/agent_assembly.go)、[agent.ExecutionFactory](../internal/room/agent_execution.go) | Room 固定依赖 DSH 和 Codex 工厂，成员按运行配置绑定后端。部署选 native 或 SRT，Space 不能覆盖隔离要求 | 宿主管理成员、调度和恢复，后端负责原生 Session 操作。离线维护按成员代际选择工厂，详见 [Agent 运行时](agent-runtime.zh.md) |
| Computer · [ManagedProvider](../builtin/computer/register.go) | boot/selected 固定导入并注册 AIO，初始化只登记工厂。实际使用受 [Computer 配置](../internal/room/computer_config.go)和[部署策略](../internal/room/host_tools.go)限制 | Space 创建[连接控制器](../internal/room/computer_connection.go)，凭据独立存放，随所属服务关闭。多用户禁用 Computer |

### 从 GitLab 声明追到成员工具

[gitlab.Extension](../builtin/platforms/gitlab/extension.go) 提供[平台定义](../internal/app/builtinplatforms/gitlab/definition.go)，其中包含 OAuth 应用管理能力。多用户启动时，`openApplicationCatalogs` 只遍历已选定义。启用 `profile.gitlab.enabled` 后，宿主才为[应用管理实现](../internal/app/builtinplatforms/gitlab/application_control.go)提供读写 `gitlab-applications.json` 的操作。未编入 GitLab 时，单改这个字段无法添加平台。

`spaceServer.assemble` 用 `ForSpace(OwnerUserID, SpaceID)` 限定应用来源。用户完成账号连接后，[changeToolBindingLocked](../internal/room/tools.go) 还会核对成员身份、平台类型和连接版本，保存绑定时记录连接代际。通知订阅有自己的配置，详见[平台架构](platform-architecture.zh.md)。

### 一次外部登录如何变成可恢复的 Space

以上面的 OpenCSG 配置为例，沿可续期会话路径查看三个独立的写入点。用户可以已登录，同时还没有运行中的 Space。

1. **登记用户。** [externalLogin](../internal/room/external_login.go) 核对浏览器登录尝试，调用 `CompleteGrant` 验证外部身份。[admitRenewable](../internal/room/access_session_renewal.go) 把身份交给 [hostedUsers.reserve](../internal/room/hosted_users.go)。后者检查准入、来源和账号状态，按 provider、authority、subject 识别用户，首次登记把用户和预留的默认 Space 写入 `users.json`。
2. **提交会话。** `accessSessionRenewal.install` 将会话写入 `auth/browser-sessions.json`，宿主复核授权后才发 Cookie。续期时先持久化轮换后的授权材料，再复核远端身份。撤销后，旧的并发续期结果不能恢复授权。
3. **发布 Space。** Owner 首次进入时，[enterSpace](../internal/room/hosted_users.go) 复核当前会话、账号版本、Owner 和目录。`publishDefaultSpaceLocked` 检查资源和目录冲突，成功写入 `spaces.json` 后才启动实例。本地账号也复用这条发布路径。
4. **重启恢复。** `registerHostedUsers` 校验安装和已保存的身份源。[openSpaceServer](../internal/room/space_server.go) 校验已发布目录，`openHostedLogin` 恢复匹配的会话。仅有预留记录的 Space 不会启动。已有账号的 issuer 改变会触发来源冲突，仅改变 client ID 则使旧[会话绑定](../internal/room/access_sessions.go)失效。

### 预填、取 Key 和路由分别何时生效

- **预填和复用。** [defaultModelSource](../internal/room/model_defaults.go) 读取公开提示。登录来源和[可信目标](../internal/opencsg/target.go)同时匹配时才读取 Owner 已保存的 Key。[地址匹配](../internal/modelrouting/plugin.go)允许多一个末尾斜杠。保留网关实现但去掉 `hub_origin` 后仍可复用匹配的 Key。未编入网关时不自动复用该 Key。多用户将模型从该网关改到其他目标时，[保存检查](../internal/room/model_management.go)要求替换密钥。缺少可信目标定义时，修改地址也必须提供新密钥。
- **首次获取。** [首次设置](opencsg-login.zh.md#首次配置模型)缺少 Key 且网关可用时，`prepareGateway` 按 Owner 合并并发请求，借助当前会话向 Hub 查询。返回后再核对 Space、设置状态和会话，才保存到用户私有目录。登录和续期本身不取 Key，也不调用模型。
- **选择路由预设。** [Room](../internal/room/model_http.go) 通过 `/v1/setup` 和 `/v1/models` 的 `model_routing` 返回公开声明。[共享表单](../internal/web/assets/model-form.mjs)在首次配置和添加模型时将预设放在「模型 ID」旁。只有主动选择预设才会填入连接目标和初选档位，手动输入仍按连接信息匹配档位选项。未装配路由时省略该字段，界面不按产品名或登录方式推断能力。
- **执行路由。** [Auto 适配器](../builtin/modelrouting/opencsg/extension.go)和个人网关共用可信地址常量，各自独立装配。只有指定 `auto_profile` 才触发路由要求。[错误提示](../internal/room/model_diagnostics.go)使用当前路由声明的目标。缺插件或协议、网关、模型 ID、档位不匹配时，[CheckRouting](../internal/agent/dsh/routing.go) 拒绝验证或执行。未指定档位的普通模型仍走原有路径。

## 如何放置和验证新差异

- 同一实现只换数值，用类型化参数。协议或行为不同，先找现有能力接口和工厂。多处反复一起选择的一组实现才考虑提取命名组合（Bundle）。只影响供应或发布渠道的差异留在产品声明和交付策略中。
- 每项事实只交给一个模块写入和恢复。身份、授权、交付、幂等和结清沿用原业务模块。插件实例名不能充当安装、用户或授权身份。运行时 Agent 只使用已授权入口，无需选发行版、抄写装配参数或推断权限。
- 纯声明无需生命周期。只有真实资源反复出现依赖排序、启动回滚或释放协调时，才评估 Gordis Scope。优先显式传递小接口，避免新增全局注册表、服务定位器或在业务代码中按插件名分支。

| 要证明的行为 | 核对方法 |
| --- | --- |
| 声明可见，空选择保持为空 | 对实际入口运行 `teamx extensions check`，检查扩展、工具和通知。对照[空选择和组合测试](testing.zh.md#平台组合验证)，确认未选能力不出现在指引中 |
| 换参数、换实现、缺实现 | 比较[安装配置](../internal/room/service_initial_config_test.go)和[登录分派](../internal/room/local_accounts_test.go)，检查不同身份来源和拒绝条件。用[路由测试](../internal/room/model_routing_test.go)验证缺插件时拒绝指定档位 |
| 运行可用，旧数据可恢复 | 用真实服务检查账号、成员绑定、调用和关闭。重启后核对[身份与会话](../internal/room/opencsg_auth_test.go)、[Owner 隔离](../internal/room/opencsg_models_test.go)和已发布 Space。迁移另验目标预检、备份与回退 |
| 实现已从产物排除 | 分别用 `go list -deps` 检查 `./boot`、`./boot/selected` 和 `./internal/room` 的依赖，再检查实际生成入口的编译输入、二进制、嵌入资源、指引、模板和随包程序。静态声明缺项不能单独证明裁剪 |

只选 Auto、显式不选平台的配方见[产品默认值与交付](../build/README.zh.md#产品默认值与交付)。实包核对可参考[产品组合与构建验收](opencsg-auto-routing-transport.zh.md#c1-产品组合与构建验收)和[迁移与回退](opencsg-auto-routing-transport.zh.md#c4-旧-standard-定向迁移与回退)。复核变更时按[测试指南](testing.zh.md)区分组件结果、真实 Agent 工作流和实际部署。
