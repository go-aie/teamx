# P2.3：协作代码能力装配与回归汇合

日期：2026-12-10。对应[方案 P2.3](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#113-p2建立安全接入点)。基线 HEAD `beea69f86220c48f830e077bebf64c3076cb3f66` 加已有工作区，包含独立验收的 [P2.1](scion-collaboration-lifecycle-p21.zh.md) 与 [P2.2](scion-collaboration-code-policy.zh.md)，保留其他在途修改。验证期间 HEAD 更新为 `6d096a2a08dc55b8185f1e6d175fb230ed921a6c`（独立 UI 提交），未将该提交或其他 UI 在途修改计入本项成果。

**P2.3 已完成，装配与回归汇合通过。** 本项汇合正常装配、已具备的只读能力、缺能力拒绝与新旧格式边界。P3 才接准确准备和受管写步骤；P2.3 不开放完整策略。Scion 目标保护、安全收尾仍分别未通过，没有重探远端合同、升级 CLI 或操作现场 Epic。

## 正常装配与已有能力

新增贡献附着于既有平台 Definition／Catalog，不增 registry、后台执行器或来源 fallback。TaskSource 可提供中性的 Authority 工厂和安全收尾合同声明；独立 CodeRepositorySource 提供 Workspace 映射与后续 Repository 工厂；CodeReviewSource 提供来源映射校验与后续 Reviews 工厂、合入策略和目标保护声明。Catalog 构造检查声明完整性，返回分离副本；构造和发现不运行程序、不读凭据、不绑定账号。

Scion 当前仅接入可用部分：

| 能力 | 原 owner 和实际接入 | 保留的关闭边界 |
| --- | --- | --- |
| 任务事实 | 独立 TaskBinding，原 readQueryAccount／Account Call 内构造 TaskFacts 并读取有界、完整 scope | 不把旧 TaskClaims 当作新 Authority；新评审维护与安全完成仍未装配 |
| 仓库就绪 | Scion 适配把 RepositoryBinding 映射为原 Workspace source／binding；沿 normalize、目录能力检查、账号解析、固定程序及私有凭据核验读取仓库分支与准确版本 | clone/check 的基础能力不冒充准确分支准备、发布或包含性；不创建目录／分支 |
| 评审绑定 | ReviewBinding 独立解析账号版本，由 Scion 校验 instance／repository／原生 review 空间映射 | 这里只确认绑定身份，没有读取具体 Review／批准／检查，不声明原生目标保护已通过 |

Room 不再从 Root.scope 为新策略猜代码仓库。原协作仍使用原包装入口；包装内的 Workspace 核验 owner 被复用。每类绑定分别检查 Space、平台 ID、平台版本及来源 identity；只有所选 Catalog 中的贡献可用，未选 Scion 时不调用其程序或凭据。当前没有生产本地任务／评审来源；纯 Space 来源和跨来源合同可通过核心接口在测试中注入，不伪造平台账号注册为生产能力。

耗时读取在 manager.mu 外运行，沿原调用注册、超时、取消、账号完成 fence 与物理结清链路。不保留已经结束的 SelectionAccess，也不把各来源统一改成一个账号。某来源失败仍单独返回对应来源状态及必需能力缺项，其余独立来源可以继续观察。整个预检是只读观察，不能给稍后的写操作授权。

## Runner、步骤与投影边界

ExecutionHost 增加可选 CodeServices，分别接收 TaskFacts、Authority、Repository、Reviews 和准确 Bindings，复用 P1 冻结的小接口。核心不导入平台 Catalog、Scion、Workspace、凭据或 Session。CodeServices 从实际接口是否存在计算能力，不通过虚构 ExpiresAt 兼容旧租约；后续方法必须由原宿主的 Call 外观执行。

新策略进入旧 Runner 时仍拒绝。即使注入所有原生接口，缺少 P3 的持久步骤也不能开启 ManagedWrites；接口声明不运行模型或调用 native 写入。原业务完成、责任维护、归档条件保持 P2.1 的独立判定。

原 plan／preview／launch／create 共享装配预检。CodePreflight 保留 summary／missing，补充：

- sources：task、repository、review 各自 resolved／blocked 和有界错误原因；任务事实与仓库读取带 observed_at，仓库带独立 RepositoryRef 下的准确 head。评审 resolved 仅表示绑定校验成功，不表示评审通过。
- steps：prepare、publish、review、verify_author、merge、verify_result、complete；available 表示固定完整流程的步骤能否执行，本阶段均为 false，不等于原生 CLI 是否有类似命令。

已核验的绑定不再统一显示 unresolved，但未接入的受管动作仍列缺项。目标保护、安全收尾始终分别报告；plan 是成功返回的只读报告，launch 返回 HTTP 409、code_policy_unsupported、outcome=not_applied 和同一报告，CLI 保留完整 code_preflight。即使基础读取成功，也不会创建 Room／Workspace／成员、认领或执行远端分支写入。

## 新旧格式与普通 Room

新增外层 Room config v4，配合 Definition v2／CodePolicy v1；仅支持新元数据的准确读取、校验及拒绝执行，生产 launch 不生成 v4 记录。Request／Definition 的策略必须完全一致，账号引用从 TaskBinding 核对；旧账号字段仍留空，使旧构建忽略新字段后也无法执行新 Definition。旧构建还会在外层版本检查拒绝 v4。

快照身份与 input log 沿既有 collaboration Room v2；配置 v4 没有创建另一套 Room／成员格式。普通 Room 格式及旧 collaboration config v3 语义不变。v4 缺策略、策略藏入 v3、请求／定义策略不符均拒绝；恢复／运行时装配在进入旧成员／Runner 链路前拒绝未接通的新策略，不自动迁移或赋予旧记录合入权限。

## 验证

覆盖 Catalog 选择与副本隔离、Scion 显式仓库映射、真实本地 Account Call／固定 CLI／Workspace 只读核验、三类绑定独立版本拒绝与跨 Space 拒绝、全部缺项和两项原生门槛、无 clone／分支写／创建回执、CodeServices 不能启用旧 Runner、新格式与旧配置保真，以及原计划／启动／评审交付／恢复和普通 Room。

验证结果：

- `go test ./internal/app/collaboration/... ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/architecture -count=1 -timeout=3m`：通过。
- `go test -race ./internal/app/collaboration/... ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/architecture -count=1 -timeout=3m`：通过。
- `go test ./internal/room -run 'TestCodeAssembly|TestCodePolicy' -count=1 -timeout=3m`：通过。
- `go test -race -tags=integration ./internal/room -run '^(TestCode|TestCollaborationPlanRepositoryReadinessAndLaunchPreflight|TestCollaborationLaunchIntent|TestCollaborationLaunchStatus|TestCollaborationExecutionReviewAndWorkerAuthority|TestCollaborationConversation|TestPrepared|TestRuntimeRecovery|TestDirectConversation|TestRoomWithoutDirectFields|TestDefaultAssistantInitialEnableAndPauseSurviveRestart)' -count=1 -timeout=8m`：整组重跑通过（82.923s）。
- 最后补强任务 scope 与代码仓库不同的读取用例，并同步 CLI 帮助后，`go test -race ./internal/room -run '^(TestCodeAssembly|TestCollaborationStdinHelpExamplesThroughAuthenticatedCLI)' -count=1 -timeout=3m`：通过（17.586s）；独立仓库读取单项亦通过。
- 本项 Go 文件 `gofmt -l` 与 `git diff --check`：通过。

首次 Room 整组 race 运行失败（77.730s）：新增 scionCodeInput 测试夹具替换 m.config.access 时漏加 manager 锁，与源成员读取平台指导发生数据竞争。已在夹具中沿原 manager 锁写入，随后重跑完整原命令通过；没有把单项通过替代失败整组的复验。

测试使用真实本地 HTTP／CLI／Workspace／账号调用链路和受控原生响应，未执行真实 Hub／DSH／浏览器、真实 Git、发行归档或部署验收。P1.2 的原生合同证据和未通过门槛保持不变。

下一步 P3.1：在原执行 owner 内实现锁外准确准备、持久意图／回执、Baseline 冻结、取消／续租竞态及恢复；本项没有预先实现这些业务动作。Mac 和 Linux 日常服务均未采用本次修改，未提交或部署。
