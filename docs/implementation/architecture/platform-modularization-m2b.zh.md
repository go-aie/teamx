# M2b：GitLab 完整平台边界

状态：**已实施，本地阶段出口通过**。日期：2026-12-04。基线：`6b4dce0afe28156b06344cda28918a34930947cc` 加开工工作树。对应[模块化方案 M2b](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。保留已有 M1／M2a、测试改造及其他未提交工作；本次没有提交或部署。

GitLab 的授权会话、应用来源规则、连接规划、耦合通知、成员补丁、历史格式转换、Workspace 规则、动作投影与界面适配已归所选应用。空组合和飞书＋Scion 组合不再依赖 GitLab 的实现、授权合同或纯值包；实际二进制没有旧 Room／registry 原生处理符号。`selected/v1` 产物同时排除 GitLab 资源。

## 职责与原 owner

| 调用族 | GitLab 所有的职责 | 核心保留的权威 |
| --- | --- | --- |
| setup、应用选择与登录规划 | `setup.go`、`login.go`、`login_validation.go`：原生 DTO、scope、callback 兼容性、个人 import／托管 Source 规则和影响账号 | 原 human／epoch／busy／closing、onboarding 与引用确认；仅向规划传递所属 Provider 的元数据，access／refresh token 留原凭据 owner |
| 浏览器授权与 callback | `authorization.go`：Space 私有会话表、state、PKCE、浏览器 cookie、一次性交换、原生阶段与完成页 | `platform_browser_grant.go`：原始 caller／operation／账号与引用版本、Source／Use、grant writer、取消／实际 Done；公共 callback 表只定位原 Provider 和 Space，不持有 PKCE 或协议状态 |
| 连接操作与 CLI | `connection_application.go`：原生输入、origin、应用发现、复用、恢复匹配、账号观察、原生参数和帮助 | 原 Connect 记录、稳定输入、SourceSeq、版本提交、结果投递和 unknown 回执；原生只返回候选，不接管 Store |
| 凭据与刷新 | `OAuthAccess`、`AccountHTTP`、精确项目核验；原生 scope、refresh outcome 和 Source schema | 原 `oauthFlights`／`oauthLeases`／Call。Gmail 保留独立原生授权协议，并继续复用同一公共协调机制 |
| registry 原生规则 | `oauth_schema.go` 与原生 scope helper：历史空 Provider 的解释、应用形状、登录 scope、账号冲突、应用归属、撤权后的 scope 和旧凭据迁移资格 | registry 保留原快照、版本与期望引用检查、凭据／cleanup 原子更新和唯一保存；没有新的 token cache 或 grant writer。缺所选历史 codec 时拒绝打开 |
| 部署托管应用管理 | `application_control.go`：固定命令／路径、严格请求 DTO、参数解析和原生准备；原 `gitlaboauth` 目录实现 | 原部署本机 admin token 门、应用锁、Space 只读 grant inventory、私有 snapshot writer、Source／Use drain。Space 声明不能取得部署管理权限 |
| events／todos 期望配置 | `notification_group.go`、`notification_channel.go`：原生配置、来源开关、项目／账号匹配、默认值、历史 baseline 和结果解释 | 原 Room 中一份期望设置、同一次版本接受、配置 applying fence、两个 collector 的原写入与结清；不会拆成两个独立设置 writer |
| 成员配置与历史升级 | 原生成员补丁、过滤器严格解码、项目 DTO、原生 CLI 参数；`notification_group_upgrade.go` 解释历史 settings schema | 成员／账号／绑定版本准入、原操作回执、共享目标、备份和升级 journal；已接受版本在后续 collector 应用失败时仍保留，unknown 不重放 |
| Workspace、动作及共享 Inbox | 原生 Workspace normalization、项目核验、环境清理、askpass／Git 适配；动作目标／回执投影；events 声明 `SharedProjectInput` | 绑定仓库始终由所选适配器解释，公共 Git 仅处理未绑定仓库；原 Workspace 操作、Call、目录与 Session；原动作账本／策略与 unknown 恢复；原 InboxActor、Grant、消费／确认、source release 和回收 |
| UI 与资源 | GitLab 模块持有表单／授权状态、通知字段解释、请求、草稿、DOM 和销毁；模板按所选组合生成静态 imports | 公共 connections／members／notifications／onboarding／Workspace 协调声明与公共账号／目标字段，不解析 GitLab events／todos 或维护 GitLab Provider 分支 |

`NotificationGroup` 是原 events／todos 共同设置事务的静态贡献，当前只接纳这一份耦合家族；独立通知源继续走已有 Settings。它没有定义所有平台共用的登录状态机、动态请求语言或通用表单 schema。

## 锁、提交、取消与旧状态

- 网络交换、HTTP、项目核验和物理等待在原 manager 门外执行；重新入门后复查原账号、成员、operation、引用和配置版本。原生 mutex 不跨宿主回调或网络调用。
- grant 提交仍经 `Source.Begin`／`Use.Commit`、原 owner fence 和 registry writer；原生会话的 Done 在最终回执及 Source.Use 释放完成后关闭。取消意图不等于物理结束，shutdown 继续由原公共 owner 结清。
- callback 只由所选声明取得专门访问类别，原部署边界先定位并校验 Space。Provider＋state 分离路由；错 Provider、已取消 runtime、错浏览器／owner／epoch 不能交换。未选路径不取得 callback 的访问豁免。
- 原 wire 字段、`omitempty`、个人／托管来源、scope 与已有 credential／application／receipt 格式保留。公共 envelope 中的原生值以 JSON 保存，由所选原生 codec 严格解释；过滤器的未知字段仍拒绝。没有在运行时兼容未知格式或重写旧授权。
- 离线升级只装配静态声明和 codecs。旧 settings、source snapshot、平台引用仍沿原 whole-set preflight、备份及 journal 提交；原账号／执行 binder 不运行。缺声明时在恢复写入前拒绝已有 settings 或输入。
- 原 schema、token、共享用户、应用来源、完成／unknown 回执、旧通知 baseline 和项目回执均有重开／恢复回归；测试夹具的原生视图适配只在 `_test.go` 中存在。

## 删除与边界约束

删除了生产中的 `platform_gitlab_auth.go`、`platform_gitlab_authorization_runtime.go`、`platform_gitlab_callback.go`、`platform_gitlab_setup.go`、`platform_gitlab_accounts.go`、`platform_gitlab_applications.go`、`platform_connect_gitlab.go`、`platform_gitlab_notifications.go`、`platform_member_gitlab.go`、`platform_gitlab_reads.go`、`gitlab_service_applications.go`、`gitlab_service_applications_cli.go` 和 `service_gitlab.go`。原 `platform_notification_config.go`／`platform_notification_todos.go` 中的公共准入与写入合并进公共 channel owner，原生算法留应用。

架构测试扫描全部 Room 生产 Go imports，禁止 GitLab 原生包及其子包。`m1-residuals.json` 仅允许后续 M2c 的飞书残留；GitLab 的 settings／types／auth 不再享有“纯值包”例外。矩阵还检查实际核心符号、所选原生符号、CLI 原生参数及固定 API 路径，防止仅靠改名或运行时隐藏通过。

部署 TOML 字段、既有 journal／receipt 的 JSON key 等兼容 envelope 仍由原外层保留；它们不装配原生实现，也不取得执行能力。

## 验收

本次最终证据目录：`/tmp/teamx-m2b-completion.w5W2yA`。以下均为本地隔离测试，没有使用真实平台账号或改动日常服务。

| 验证 | 结果 |
| --- | --- |
| `internal/app/...`、registry、GitLab 原生／OAuth 包及 architecture 全套单测 | 通过；日志 `final-all-unit.log`、最终变更包的 `checked-unit.log` |
| Room 扩大集成回归 | 322 个顶层测试、592 个含子用例的通过结果；280.008s；日志 `accepted-integration.jsonl` |
| 授权／callback／连接、撤权、已接受配置、共享 Inbox 恢复与新增隔离用例的 race 回归 | 通过；28.912s；日志 `final-race.log` |
| Workspace／托管动作最终补验 | 203 个通过结果；共享 Workspace 原测试另连续单独通过 10 次（102.102s）；日志 `checked-workspace-actions.jsonl`、`workspace-shared-repeat.log`；并行时间预算现象见下 |
| 前端生产模块测试 | 1,082 项通过；日志 `web-tests-final.log` |
| 四种公共入口的实际依赖、符号、CLI／API 与隔离 startup／shutdown | 全部通过；`checked-matrix-{none,gitlab,without,default}/result.json` |
| 相同四种 `selected/v1` 实际资源、SDK 输入、HTTP 字节、桌面／手机浏览器及包输入接纳 | 全部通过；`checked-resources-{none,gitlab,without,default}/summary.json` |

| 组合 | 原生边界 | `selected/v1` 资源与浏览器 | 嵌入资源数 |
| --- | --- | --- | --- |
| 空组合 | 通过；GitLab 依赖／原生符号缺席 | 通过 | 101 |
| GitLab 单选 | 通过；原生授权、通知、应用目录、Workspace 与动作符号存在 | 通过 | 111 |
| 飞书＋Scion，排除 GitLab | 通过；GitLab 依赖／原生符号缺席 | 通过 | 120 |
| 原默认 GitLab＋飞书＋Scion | 通过 | 通过 | 130 |

资源验收使用既有构建器生成相同候选，核对资源实际嵌入字节及服务响应；省略的原生资源 URL 为 404。模板之外不改写业务 Go，保存 SDK／compiler 输入摘要及候选摘要；同一候选也通过 `package.mjs --offline --accept-only`。这里只是包输入接纳，没有发行、安装或升级生产服务。

Room 回归的命令范围为 `Test(GitLab|ServiceGitLab|MemberNotifications|MemberPlatform|PlatformOnboarding|SharedInbox|Events|Todos|Workspace|Platform.*Upgrade|Selected|PlatformCall|OAuth|Source|Notification|SavedCoupled|AuthorizationCallbackRoutes)`，显式跳过下述既有飞书断言；两个环境条件未满足的用例 `TestNotificationExtensionBrowser`、`TestWorkspaceDirectoryMountedPath` 自行跳过。前者的资源／浏览器覆盖另由四组合实际资源验收提供。

## 验证边界与剩余工作

不声称 `go test ./...` 全绿：本次仍复现 `internal/platform/TestCapabilityImportBoundaries` 的既有 `lark → larkauth → tool` 依赖失败；扩大 Room 首轮另复现 `TestSelectedLarkLegacyMessagesAndMissingCapability` 将缺 reader 的既有 request 错误断言成 conflict。相应飞书生产文件及该断言未改动，最终阶段回归明确跳过后者。M2b 的代码和阶段出口并未因这些结果停止在半途。

最终 Workspace／动作补验与产物构建并行时，`TestWorkspaceSharedPlatformReuseFailureAndLateProjectCheck` 曾在原 15 秒等待上限到期；其余 203 个用例结果通过。随后保持原等待上限单独连续复跑该测试 10 次，全部通过（102.102s），没有修改生产结清逻辑或放宽该等待。该并行时间预算现象仍保留在证据中，不据此宣称全量测试稳定通过。

真实 OAuth 账号／应用操作、真实模型／DSH，以及 Linux 部署升级和线上联合验收没有运行。本次的“已实施”指 M2b 本地模块边界与上述阶段出口；后续 M2c—M4／G 的剩余平台和发行验收仍按原方案推进。
