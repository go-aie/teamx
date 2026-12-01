# 所选平台读取与普通工具执行

日期：2026-12-01。基线为 `3499ae7` 加既有工作树（包含 P2r.2a.1 三平台账号绑定）。范围对应主方案第 6.4.4 节 **P2r.2c.1**。

## 操作与边界

| 设计项 | 本批落实 |
| --- | --- |
| 完整入口 | `tools run <准确账号入口>`：飞书 `read`／`docs fetch`、GitLab／Scion 普通进程工具；保留飞书 messages／message／target HTTP 读取；GitLab 项目和 Scion 仓库候选的 HTTP／成员 CLI／选择卡片共用原查询 owner |
| 旧 → 新调用 | `builtinToolHost.Read／FetchDocument` → 通用保存目标／文档读取 owner → 所选 `ConnectionRuntime.Reads`；普通进程 → 所选 `Tool.Process`；GitLab API／项目和 Scion 仓库解析 → 所选连接对象的窄原生读取合同 |
| 固定输入 | 原成员、工具入口、PlatformID、账号／profile、版本及受信任 Space 根／程序环境；普通进程参数仍须经平台规则校验，help 只接收程序元数据，访问账号和 Values 为空 |
| 平台责任 | GitLab wrapper／glab 依赖、受限宿主 API-only 环境与 API／项目协议；Scion 程序／依赖、参数目的地、私有凭据准备和原生错误分类；飞书原客户端读取、原生错误／文档诊断及失效分类 |
| 核心责任 | 原绑定／成员准入、账号及版本重查、Call 登记、OAuth flight／lease、输出／物理退出／撤权等待；保存目标及正式输入、连接失效 writer 均不转移 |
| 资源与锁 | 工厂及 Bind 不访问远端；读取和 `Process.Prepare` 在锁外运行。飞书复用 2a.1 的同一个 ClientFactory，Scion 仍在原受管进程私有目录内准备凭据；没有新增服务、刷新器或状态缓存 |
| 缺能力与兼容 | 缺少所选读取／进程实现时拒绝，无默认全集或其他 Provider 兜底；CLI、HTTP JSON、保存记录和 cursor 格式保持，旧样本沿原读取路径验证，无需数据迁移 |
| 独立排除 | 引用／目标解析、grants、受管动作／图片上传和 Workspace 平台规则归 2c.2；原生附件下载归 2c.3；选择草稿与授权流程归 2a.2／2a.3，通知配置／worker 归 2b，离线 codec 和联合依赖出口归 2d |

## 实现

`platforms.Tool.Process` 提供三个实际消费的回调：程序描述、参数／help 判定，以及已准入进程准备。`ProcessRequest` 只携带单次调用的环境和账号快照，不传 manager、Store、writer 或可变注册表。Catalog 复制并检查这些回调；普通平台进程缺适配时直接拒绝，独立无账号工具保持原机制。

Room 的 `toolDefinitions`／`prepareToolLocked` 不再枚举 GitLab／Scion 原生规则。原 `tool.Process.Run` 继续过滤环境、管理临时目录、执行／取消／物理结清，HTTP handler 仍在最后一帧输出后释放 Call 和 OAuth lease。普通 CLI 没有新增托管动作回执或自动重试。

`ConnectionRuntime.Program` 承接原程序查询入口；`platformProgram` 不再按平台构造程序。GitLab／Scion 的具体实现继续复用 2a.1 的程序规则，并保留已准入进程的程序／依赖快照。

`ConnectionRuntime.Reads` 只提供实际需要的保存目标、文档和读取诊断。飞书的原生消息读取通过所选连接对象调用；文档／保存目标通过绑定到同一对象的函数调用，不再借用 Room 的 `larkClients` 别名。别名仍被尚未迁移的授权、通知、动作及附件消费者使用，不能提前删除。

通用读取 owner 仍加载原保存目标、固定成员／账号、限制读取范围并在返回前检查版本。原目标页线格式归 `platformtools.TargetPage`；平台解释内容，公共层不重写保存正文、正式输入或消费位置。飞书原生诊断由所属适配转换为 JSON 读取错误，HTTP 层保留原状态码、scope 和补权提示；动作诊断维持原协议。

GitLab `gitlabAccountRead` 在取得原 OAuth lease 前确认所选读取实现，依旧在完整响应读取后释放 lease，并丢弃授权／应用版本变化后的结果。项目查询的原生校验、列表和准确 ID 读取交给该实现；项目候选草稿／确认与 Followup／action resolver 仍由所属后续批次处理。

Scion 仓库读取通过所选原生实现解析；其原执行 owner 继续登记 Call、限制输出、检查目标／版本和等待退出。普通工具及仓库查询共用平台拥有的凭据准备规则。共享通知执行入口的这部分原生准备随消费者接入，订阅配置、worker、pending 和收件确认没有迁移。

## 验证

新增边界用例覆盖以下实际消费者，不以目录注册替代运行验证：

- `TestSelectedOrdinaryProcessAdapters`：GitLab／Scion 的参数与进程准备接入所选贡献、准确账号／Space、help 空访问账号、输出结清，以及撤去适配后的拒绝。
- `TestSelectedDocumentReaderAndMissingCapability`、`TestSelectedSavedTargetReaderAndMissingCapability`：飞书真实工具 HTTP／CLI 消费所选读取；移除旧客户端别名仍可读取，缺回调不回退；核对锁外调用、准确账号和读取限制。
- `TestSelectedGitLabReadRuntimeUsesOriginalLease`：项目解析与 API 均走所选对象，使用原准确 OAuth lease，缺对象拒绝且 Call 结清。
- `TestSelectedScionRepositoryReader`：仓库查询走所选对象并携带原 owner／profile／账号／版本，缺对象拒绝。
- `TestSelectedProcessAdapterIsStaticAndIsolated`：Catalog 不执行回调、快照不互相污染、不提供未选平台适配，缺必要回调拒绝注册。

应用目录、三个平台应用适配、通用工具进程及架构边界测试，以及 Room 相关账号／程序用例通过。受影响 integration 回归覆盖飞书消息、文档、保存目标与诊断、准确入口和慢输出撤权，GitLab CLI duplex／help、项目查询撤权及 OAuth 应用轮换等待，Scion 程序替换／私有凭据、Call 生命周期、仓库查询与迟到结果；新增边界和相关撤权／输出用例另做 race 检查。

代表复验命令：

```sh
go test ./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/platform/tool ./internal/architecture -count=1
go test -tags=integration ./internal/room -run 'TestSelected(OrdinaryProcessAdapters|DocumentReaderAndMissingCapability|SavedTargetReaderAndMissingCapability|GitLabReadRuntimeUsesOriginalLease|ScionRepositoryReader)$' -count=1 -timeout=90s
go test -race -tags=integration ./internal/room -run 'Test(Selected(OrdinaryProcessAdapters|DocumentReaderAndMissingCapability|SavedTargetReaderAndMissingCapability|GitLabReadRuntimeUsesOriginalLease|ScionRepositoryReader)|PlatformEntryBuiltinSlowReaderRevocationSettles|LarkDocumentToolRejectsUnboundMembersAndRevokesInFlightRead|GitLabProjectPickerDiscardsRevokedAccount|ScionNotificationCancelSettlesPrivateCredentials)$' -count=1 -timeout=180s
```

本批不更改前端、Agent 指引／参数／正式材料协议或原生账号／凭据格式，未新增真实平台／模型／浏览器验收声明，也未部署、迁移日常数据或执行远端业务写入。

## 停止点

三平台的 **P2r.2c.1 完成**。2c.2／2c.3、2a.2／2a.3、2b／2d 及八种公开产品组合的联合依赖检查仍未完成；Room 的其他平台原生依赖和 `larkClients` 剩余消费者留在其明确所属批次。此结果不表示 P2r.2 完成，也不表示 Go、前端资源或发行包已裁剪。
