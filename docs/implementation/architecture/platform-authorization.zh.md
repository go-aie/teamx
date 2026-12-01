# P2r.2a.3：三平台连接与授权

日期：2026-12-01。基于已有 2a.1、2a.2 与 2c.1 工作树；本批保留其他未提交修改。

## 开工设计门槛

| 项目 | 实施边界 |
| --- | --- |
| 完整操作与入口 | 飞书设置／会话连接的 setup、登录、补权、退出和取消后观察；GitLab 设置／会话 OAuth、PKCE、应用导入、所有权核验、刷新、撤销、候选清理，以及部署服务应用目录／管理 CLI／回调；Scion 设置登录、退出、凭据与共享 profile 影响集 |
| 旧 → 新调用与类型 | 原 ClientFactory、Scion Login／Logout、GitLab OwnedApplications 和 OAuth 结果解释改由所选 Connection 能力调用；服务应用目录构造由所选声明提供。平台合同独立于原生运行包，旧导出类型使用同一值定义，删除相应固定原生调用 |
| owner、锁与资源 | Room 保留 auth session、账号／应用版本、唯一 grant writer、token flight／lease、Calls、通知恢复及 Workspace owner；原生等待在原锁外，返回仍走原身份／版本复查。控制面保留唯一应用 Catalog、Use 与关闭结清，不向 Space／Agent 暴露服务 Secret |
| 格式与错误 | 保留 JSON、操作 ID、source_seq、Cookie／PKCE、unknown、取消和重启冻结回执；纯 Go 类型归属变化无需迁移。缺所选授权能力在原生调用及持久副作用前拒绝，不用默认全集兜底 |
| 最小验收与停止点 | 复用三平台授权、影响集、应用轮换、共享刷新、撤销 unknown、取消／退出等待、连接恢复和重启用例；补所选调用与缺能力反例、控制面选入／排除和合同依赖检查。只闭合 2a.3，不进入 2b／2c.2／2d／P5，不部署或修改日常数据 |

## 实施与验证

本批在 `62d0f87` 加已有 2a.2 工作树上完成；三平台均接入本阶段边界，2a 成果组闭合。

| 实际检查 | 结果与边界 |
| --- | --- |
| `go test ./internal/platform/lark ./internal/platform/scion ./internal/platform/gitlab ./internal/platform/gitlaboauth ./internal/platform/registry ./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/architecture` | 通过；复用原生 CLI、OAuth HTTP、应用 Catalog、registry 与架构合同测试 |
| Room integration：`TestLark(AuthHTTP\|Login\|Logout\|Setup\|Authorization)`、`TestScion(Auth\|Logout)`、`TestGitLab(Auth\|Setup)`、`TestOAuth`、`TestServiceGitLab`、`TestHostedGitLab`、`TestServiceUpgrade.*GitLab` | 通过，39.524 秒；原影响集、账号／版本重查、取消物理结清、应用替换与轮换、共享账号跨 Space、撤销 unknown、重启冻结和通知恢复保持 |
| Room integration：PlatformConnect、LarkAuthorization、GitLab 导入所有权／个人 Space 回调、服务管理 CLI、新边界及旧操作 JSON | 通过，31.475 秒；CLI／会话／HTTP 消费与所选驱动贯通；导入的成功和拒绝分支均断言调用所选 GitLab 驱动 |
| Room integration＋race：所选授权／控制面、GitLab 导入／取消／重启、飞书授权版本变化／setup 取消、服务应用刷新轮换、共享刷新／refresh_unknown、Scion 退出等待／凭据保留 | 通过，15.083 秒；只覆盖本批改动接缝，没有扩大为全 Room／全仓 race |
| `go test ./internal/room ./internal/architecture -run '^(TestSelected.*Authorization\|TestSelectedGitLabControlPlane\|TestAuthorizationConsumers)' -count=1` | 通过；飞书不依赖旧客户端别名，Scion 使用准确私有根／程序，缺授权能力不创建 session／Call 或改写原凭据证据，控制面声明不进行 I/O |
| `go test -run '^$' ./cmd/teamx ./boot ./builtin/platforms/...` | 通过；默认公开入口编译，不代表八种组合构建 |
| `go list -deps ./internal/app/platforms ./internal/platform/larkauth ./internal/platform/scionauth ./internal/platform/gitlabauth` | 不包含三平台原生运行包、内置平台适配或 gitlaboauth；授权消费者的固定原生 import 另由 `TestAuthorizationConsumersDoNotImportNativeProviders` 检查 |
| 回调门槛收尾：GitLab 个人 Space 回调、托管应用路由／重启、未选控制面／回调 | 通过，3.931 秒；共享回调按平台选入判定，不误要求个人 OAuth 具有托管应用目录 |
| `git diff --check` | 通过 |

新边界测试位于 `platform_selected_authorization_test.go`、`platform_selected_authorization_integration_test.go` 和 `internal/architecture/platform_authorization_test.go`。既有导入应用用例增加所选驱动观察，低层 setup 超时用例显式绑定与正常接纳相同的 driver；不以伪造成功代替原生／HTTP 协议验证。

## 实现与保留责任

- 飞书 `ConnectionRuntime` 增加原 `ClientFactory.ConfigureApplication／Login／Logout` 的窄方法。原 auth session 固定接纳时的 driver；设置 setup、已有 profile 登录／退出和会话补权共用它，setup 到 login 沿同一对象交接。取消后的已落地凭据观察也走此 driver 的 Verify／CheckPermissions。账号队列、配置／profile gate、取消后进程等待和通知恢复均未复制。
- Scion 的 Login／Logout 经所选 Accounts 调用原生实现；原 DataRoot、冻结程序／环境、PAT 释放、profile 分配和凭据删除保持。核心仍先核对完整共享 profile 影响集并撤销准入，再等待 Calls／通知物理结清；超时不删除凭据。个人 native 与受限宿主 wrapper／native 选择沿原程序能力。
- GitLab Accounts 负责授权 URL／PKCE 编码、导入应用所有权和原生 scope 解释；会话固定所选 driver。交换／刷新／撤销继续使用所选 Source 返回的原 Use，应用 guard、共享 token flight／lease、grant writer、候选清理和 unknown 结清仍只有一份。原生 OAuth 结果／错误及 API 响应定义移到纯合同，不经 Room 的固定原生调用兜底；未新增刷新器或额外逐请求核验。
- `Definition.OAuthApplications` 只贡献原服务应用 Catalog 的 Open 和管理 CLI 默认值 Prepare。Catalog 校验和静态工厂不读凭据；原控制面在启动时传入 Load／Save／OtherGrant，继续持有应用状态、Use 和关闭等待。`ForSpace` 仍只给 Space 原 Source，服务 Secret 保留在控制面。未选 GitLab 不初始化此目录；管理 CLI／本机管理 HTTP 和帮助随所选能力，共享回调按平台选入门槛拒绝未选平台。服务升级保留检查改用相同纯快照类型，原文件权限、属主和前后内容比较保持。
- `larkauth`、`scionauth`、`gitlabauth` 仅持平台值与纯校验；服务应用值／Catalog 合同沿已有 registry OAuth 合同归属。原生包的旧 Go 导出为同一定义的类型别名，供尚未迁出的通知／动作等消费者继续使用，不引入第二套序列化或运行时双读。所有 JSON 字段、profile／grant 身份、操作 schema、冻结回执及 HTTP 成功合同不变，无需转换旧数据。

## 收益与停止点

本批删除授权族对 ClientFactory／Scion Login／Logout／GitLab OwnedApplications 的固定调用，以及 Space 服务／管理 CLI／升级保留检查对 gitlaboauth 实现的导入。新增的三个窄授权合同复用原所选运行对象，应用控制合同复用原持久 owner；没有新 Actor、账号缓存、凭据副本、订阅状态或统一授权状态机。

仅声明三平台 2a.3 和 2a 成果组完成。原 `m.larkClients` 仍服务通知／动作／附件等后续消费者，不在本批提前删除；其他平台原生引用也按 2b／其余 2c／2d 原调用族继续迁出。整个 P2r.2、八种公开产品组合的联合依赖出口和 P5 资源／安装包裁剪尚未完成。

验证使用隔离根、受控 CLI／HTTP 和故障夹具；没有新增真实平台账号、真实模型、浏览器或 Linux 安装包验收。没有执行远端业务写入、日常数据迁移或部署。
