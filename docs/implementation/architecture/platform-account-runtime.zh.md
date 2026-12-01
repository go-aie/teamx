# 所选账号核验与运行绑定：飞书切片

日期：2026-12-01。对应[方案第 6.4.2 节的 P2r.2a.1](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md#642-2a三平台账号选择与连接授权)，实施基线为 `3499ae7` 加既有工作树。本记录只证明 2a.1（飞书）的原验证。后续 [Scion／GitLab 切片](platform-account-runtime-scion-gitlab.zh.md)已补齐，2a.1 整批闭合；其对共同绑定的调整及定向飞书复验见该记录，不把本记录的历史测试扩大为整个 P2r.2／P5 的完成证据。

## 实际调用与资源归属

| 位置 | 本次职责 |
| --- | --- |
| `platforms.Connection.Bind`／`ConnectionRuntime` | 内部所选声明提供纯绑定；目录构造不调用 Bind。运行合同仅有启动配置和账号核验，不传 manager、Store、凭据或可变权限表 |
| `app/builtinplatforms/lark/connections.go` | 创建 Space 独有的原生客户端工厂及账号队列，保留原节流参数；程序选择、临时根和私有存储配置由该实现负责。Bind 不进行 I/O，`Start` 在原启动位置调用原生 `WithExecutable`／`WithTemporaryRoot`／`WithStorage` |
| `room.initPlatform` | 按所选 Connection 绑定运行对象，registry 的 VerifyProfile 委托其 VerifyIdentity；不再按飞书名称构造核验闭包。Scion 后续也接入所选能力束 |
| `SpaceRuntime.serveManager`／`startPlatformConnections` | 在原恢复／请求之前启动所选连接依赖；部署侧移除固定飞书客户端工厂。核心继续决定 Space 隔离策略及安全目录检查／持久创建 |
| `platform_lark_auth.go`／`platform_lark_accounts.go` | discover、Verify、CheckPermissions 消费同一所选账号运行合同，原生请求与结果类型仍归飞书；无绑定明确拒绝，不回退全局客户端 |
| `checkReusedLarkConnection` | 同一运行对象核验固定账号，原 operation、成员／目标、连接版本／代际重查和回执提交保持 |

剩余选择、长授权、读取、通知及动作消费者继续使用 `m.larkClients`，它仅引用所选运行对象的同一个原生工厂。启动配置后重新连接该引用，不创建另一份客户端、账号队列、权限结论或凭据缓存；后续批次迁移最后一个消费者时再删除此引用。此处不宣称 Room 已排除飞书依赖。

个人 macOS 仍使用原生 Keychain／原 profile 程序，安装模式使用服务所选程序，新 Space／受限宿主继续使用私有配置和临时根。显式覆盖、安装目录优先级、缺可选 CLI 到调用时再报告，以及冻结环境的 nil／空值含义保持。未选飞书不查询其程序或创建 `platform-cli/lark`；共用 `platform-tmp` 仍可由其他受限工具使用。

## 核验、持久化与结清

核验请求继续传入已接纳的 origin、CLIProfile 和固定账号观察，原生实现负责身份／权限规则。核心保留 registry 的 BeginVerification／CompleteVerification、连接 writer、凭据代际、权限观察表、通知恢复及 UI 更新，不迁移持久操作和原授权 session。

短核验、发现和权限查询登记原 Calls，锁外等待原生结果。发现／权限的 Call 保留到 HTTP 返回路径结束；连接复用继续保留原 operation Call。连接核验原生查询返回后，在原核心锁内结清查询 Call，再按原顺序取消／等待旧账号读取并提交核验结果；自身不会进入该等待集合。取消和关闭后的晚到成功不写回连接；版本变更仍由原 ticket／快照重查拒绝，取消信号不替代原生完成回执。

权限观察继续只有 `larkPermissionChecks` 一份。成功且版本匹配时沿 `applyLarkAccountCheckLocked` 恢复同账号、同 profile 的凭据暂停订阅；不改变订阅身份、查询进度、成员工具配置或消费。原通知配置失败、身份不匹配和复用连接的权限不足处理保持。

本批不改变磁盘 JSON、HTTP／CLI 请求和成功响应、Skill、Agent 提示词或材料输入，不需要数据转换。

## 验证

| 检查 | 结果 |
| --- | --- |
| `go test ./internal/app/platforms ./internal/app/builtinplatforms/lark ./internal/architecture` | 通过；覆盖静态目录不绑定、绑定不查询程序、冻结环境、启动不执行 CLI 及共同合同不回引 Provider |
| Room 定向 integration | 通过；`LarkAccountCheck*`、`LarkPermissionCheck*`、`LarkAuthHTTP*`、`LarkLoginHolds*`、`LarkAuthorization*`、`PlatformConnect*`、`ManagedLark*`、程序选择与部署选择，43.693 秒 |
| Room 新边界与恢复 integration＋race | 通过；所选声明的实际账号／发现／权限消费、准确 scope、锁外调用、取消后等待、晚到成功丢弃、连接版本复查、无绑定拒绝、连接复用确实经过所选检查、共享账号通知恢复及受管程序升级，10.353 秒 |
| 最终账号／授权入口回归 | 新绑定／版本／缺能力用例及 `LarkAuthHTTP*`、`LarkAuthorization*`、`PlatformConnect*` integration 通过，34.585 秒；包含最后的长授权原生资源缺失保护 |
| 默认入口编译 | `go test -run '^$' ./cmd/teamx ./boot ./builtin/platforms/...` 通过；仅编译，不计真实运行验收 |
| 共享核验与 Space 回归 | `SelectedAccountVerificationRechecks*`、`Scion*`、`Platform.*(Profile\|Verif\|Connection)`、`DeploymentSelection*`、`SpaceRuntime*` 通过，8.468 秒 |

沙箱限制了 Go 缓存及集成测试的本地端口；相应检查在允许这些资源后通过。没有用沙箱失败计作业务失败，也未修改测试准入规则。

本轮使用隔离根、受控原生 CLI／HTTP 和故障夹具，没有连接真实飞书、运行真实模型／浏览器、执行远端业务写入、改变日常服务、部署或迁移数据。原生协议和账号存储机制复用原实现；此证据不替代真实 Linux 安装组合的专项验收，不声明全 Room／全仓业务测试通过。

## 停止点与交接

2a.1（飞书）已完成：飞书账号核验与运行依赖接通，飞书固定部署构造和程序选择旁路已删除，原唯一 owner 和通知恢复保持。后续 Scion／GitLab 切片已完成，共同绑定现为可选启动／核验及原生能力束；下一步接续三平台 2c.1。飞书文档／消息／保存目标读取继续在 2c.1 迁移到同一对象，其余批次逐平台按方案验收。没有预建完整账号管理 API、通用授权状态机、第二份 registry 或 Gordis 服务容器。
