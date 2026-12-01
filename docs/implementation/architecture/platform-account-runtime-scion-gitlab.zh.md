# P2r.2a.1：Scion 与 GitLab 账号运行绑定

日期：2026-12-01。基于当前工作树既有飞书切片，范围按方案第 6.4.2、6.4.6 节。

## 开工设计门槛

| 项目 | 本次实现边界 |
| --- | --- |
| 完整操作与入口 | Scion 设置 HTTP discover、CLI／HTTP connection verify 和连接复用的 whoami；程序选择及私有数据根接所选声明。GitLab 原应用发现、已有 grant 解析／有效性观察、连接复用及 token lease 的 Source／Use 访问接所选实现；不新增逐请求远端核验 |
| 旧 → 新调用 | 删除 initPlatform 的 Scion 固定核验分支；Scion.VerifyProfile／Discover 与程序描述由 builtinplatforms/scion 负责。GitLab 原 Personal／Disabled 选择与 registry 账号解释移到 builtinplatforms/gitlab；Source／Use 合同放 registry，原原生实现继续提供 OAuth 操作 |
| 共同接缝 | Connection.Bind 保持纯绑定，ConnectionRuntime 改为可选启动／profile 核验与平台原生能力束；GitLab 不实现 CLIProfile，Scion 不创建空客户端。核心只传冻结的程序环境、数据根及原应用 Source／快照读取合同 |
| owner、锁、资源 | registry 与 User／Space grant writer、token flight／lease、应用 Use、账号恢复和 Calls 保持唯一。程序和凭据沿原规则；短查询锁外执行，返回按原版本／取消复查；长授权、退出和 refresh 的协议不重写 |
| 版本、格式、错误 | 不改变磁盘 JSON、HTTP 成功响应、profile／grant 证据或账号权限。缺所选绑定明确拒绝，不回退默认全集。程序缺失仍到调用时报告；保留个人 native 与安装 wrapper／native 对的差异 |
| 最小验收与停止点 | 所选声明实际消费、准确根／应用／账号、版本变化／取消／缺能力反例；复用 Scion program/auth/Space 与 GitLab connect/OAuth/service 现有用例，并定向复验飞书。仅 2a.1；不实施 2a.2／2a.3／2c.1，不部署或改变日常数据 |

## 验证记录

| 检查 | 实际结果 |
| --- | --- |
| `go test ./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/platform/gitlaboauth ./internal/platform/registry ./internal/platform/tool ./internal/architecture` | 通过；共同合同无 Provider 回引，原 OAuth Source／Use 和程序依赖用例保持 |
| Room integration：所选账号、Scion program／auth／logout、GitLab connect／OAuth／service、部署选择及 SpaceRuntime | 通过，42.428 秒；含准确根／profile／应用／grant、取消后物理结清、晚到结果／版本拒绝、缺绑定、原程序升级和原通知恢复 |
| Room integration：`LarkAccountCheck*`、`LarkPermissionCheck*`、`LarkAuthHTTP*`、`LarkLoginHolds*`、`LarkAuthorization*`、`PlatformConnect*`、`ManagedLark*` | 通过，58.164 秒；复验受共同能力束调整影响的飞书入口 |
| Room integration＋race：所选账号、GitLab 连接复用／共享刷新／旧 grant 拒绝／服务应用轮换、Scion 退出与程序升级、GitLab release 切换 | 通过，15.244 秒；覆盖本批实际改变的共同与平台接缝 |
| `go test -run '^$' ./cmd/teamx ./boot ./builtin/platforms/...` | 通过；只证明默认入口编译，不扩大为组合或真实平台验收 |

额外的 `go test ./internal/room -count=1` 在默认 10 分钟上限超时（600.492 秒），不能声明全 Room 默认层通过。该轮在实施中间快照启动；超时堆栈可见 MCP Inbox 持久化 fsync 和等待并行槽的用例，未单凭堆栈判定根因，也没有提高超时、削弱耐久性或扩大修改范围。随后单独复验堆栈中的 `TestMCPInboxCachedOutputRejectsRetiredAuthority` 通过（1.828 秒），不将此补跑当作全量通过或根因证明。最终变更的相关 integration／race 结果以上表为准。

新边界用例见 `platform_selected_accounts_test.go`；原 GitLab 连接复用用例另断言账号观察实际经过所选能力。程序来源测试的轻量 manager 现在显式完成绑定，未通过默认工厂兜底掩盖缺能力。

## 实现与保留责任

- `ConnectionRuntime` 是可选 `Start`、profile 核验及平台原生能力束。`Bind` 不查询程序、凭据或远端；只有需要启动资源的飞书提供 Start，继续使用同一个原生工厂和账号队列。Scion／GitLab 只有无状态的账号适配，没有空服务或第二份缓存。
- Scion 的 `Accounts.Program` 保留个人 profile native、受限／安装模式 wrapper 和 native 依赖对，以及冻结环境的 nil／空值差异；`VerifyIdentity`／`Discover` 取得原 Space DataRoot，不创建另一套凭据目录。核心的 registry ticket、版本复查、Calls、auth session 和订阅恢复保持；登录／退出原生驱动仍属 2a.3。
- GitLab 的 `Accounts` 接入原应用供应 Source、当前应用版本观察、已有 grant 解析、连接复用和程序选择。`registry.OAuthApplicationSource`／`OAuthApplicationUse` 是不回引 GitLab 的类型合同；`gitlaboauth` 继续实现原个人／服务应用、交换、刷新和撤销。返回的 Use 仍是原对象，唯一 flight／lease／grant writer 不变；没有增加每次工具调用的远端身份核验。
- 所选平台缺少账号能力时拒绝取用，GitLab 不回退个人 Source，Scion 不回退固定原生构造。共享程序依赖准备移到原 `tool` 包，两平台复用；已接纳进程仍保留物理 release／native 路径直至结清。

HTTP 成功数据、磁盘 JSON、profile 与 grant 证据、Agent 指引和提示词保持原合同，无需旧数据转换。设置／CLI／卡片和后台对已有账号的访问沿原 owner，不新增统一授权状态机。

## 后续边界

本次只闭合 2a.1；2a.2 选择、2a.3 长授权／应用控制面／原生刷新解释、2b 通知、2c.1 普通执行／读取及其他 2c、2d、P5 均按原方案继续。程序准备的共同消费者已改用所选绑定，不表示这些调用族的全部原生参数、业务解释和依赖已迁完。Room／默认产品仍含具体 Provider，八种平台集合和资源裁剪不在本次完成声明内。

验证只使用隔离根、受控 CLI／HTTP 与故障夹具，没有真实平台账号、真实模型、浏览器、Linux 安装包、远端业务写入、日常数据迁移或部署的验收证据。
