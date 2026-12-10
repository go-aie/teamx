# P3.8b：正式入口与三线联调收口

日期：2026-12-10。对应[主方案 P3.8b](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md)。本轮已完成该步骤，接通 P3.8a 选定的受限组合：同主体准确单目标 land 凭据、评审期间持续维护原 claim。关闭无成功证据时仍 unknown，原关闭请求的自动恢复继续后置。

后续状态（2026-12-11）：[P4 综合验收](scion-collaboration-code-acceptance-p4.zh.md)已在同一固定官方后端与最终 macOS arm64 归档收口；下文保留 P3.8b 当时的证据范围，日常服务未更新。

## 实施范围

- UI 的 preview／create／prepare-lead 和认证会话 CLI 的 plan／launch 共用原入口。plan 的连接选项返回当前 `space_id` 与账号版本，调用方能构造准确绑定；任务、代码和评审仍分别解析。缺项返回完整报告，不降级成普通协作。
- 新创建记录冻结 `CodePolicy`，使用 Room 配置 v4／Definition v2，并清空旧 Definition 的账号字段。旧格式没有获得新策略权限。普通协作保留原任务分支语义。
- 原创建、Workspace 和控制 owner 串起启动。先读取实际最终目标 head，把唯一 Epic 分支的原意图／基线／账号指纹保存到原 control，再沿 Workspace 的 Repository.Prepare 创建。重复或不确定请求只 InspectPreparation；不能接管同名分支。Epic 和 Lead 准备未确认时不派发。
- 成员准备、执行、派发和恢复从冻结的新绑定读取各自账号；成员工具取代码仓库绑定，任务调用仍取任务绑定。初始 clone 的目录观察不再冒充代码 Baseline；原 Runner 在准确准备后冻结 Baseline。新策略默认操作范围为 `code-workflow`。
- 移除旧阶段对新 Room 格式的统一运行拒绝，继续由公共 NewRunner 检查完整宿主能力。复用 P3.8a 的 Account Call／Workspace 桥、私有责任记录、共享合入协调、维护循环、FinishReceipt 和本地结清。
- 同步 CLI help、内置角色、agent-guide、usage／platforms Skill 和 Scion 指导。详情说明持续续租／评审期间禁写，未证实的关闭保留原请求并等待人工核对，不重放、不重认领、不解锁依赖。已接入的代码协作详情不再使用连接级“未解析”报告误示整个流程未接通。

没有增加第二套任务来源、执行器、完成账本、后台续租循环、模式选择器或通用凭据 broker。

## 实际组合与真实联调

使用[P3.8a 的固定官方 CLI／Core／Hub](scion-collaboration-code-retained-claim-p38a.zh.md#固定组合及隔离边界)，二进制及源码归档 hash 保持一致：CLI 0.1.33、Core 0.1.35，Hub 来自固定官方源码 `c1af3615f334d232774c0e9e45cd5004da2aef39a813ca68a9f074b763f605433d`。本机 macOS arm64，独立回环端口、PostgreSQL 数据、CA、账号凭据和合成仓库。没有修改公共 Hub、现场仓库规则或日常服务。

通过 `scripts/scion-retained-claim-fixture.py` 启动同一组合；本轮私有运行目录为 `.local/scion-p38b-runtime02/`，包含 `config.json`、`provenance.json` 及真实用例证据。CA 注入仅存在于测试夹具，实际 CLI、账号快照、Call、Workspace 和业务接口均保留产品校验。

`TestCodeEntryRetainedClaimRealHub` 使用认证 CLI 入口和真实 Hub，不注入代码步骤、任务／评审／完成回执，不从中间阶段拼装 Runner 记录。模型动作由确定性测试代码代行，真实模型留 P4：

1. 从原会话人类消息出发，读取 plan 选项取得 Space 身份，解析完整代码策略；原 ID launch 创建 Room／Workspace／Epic／Lead 并启用派发，重试返回同一 Room。
2. 第一项任务经原成员准备和公共 Runner 准确准备、实际提交、受管发布、原生 Review、完整绑定交付、Lead 具名独立副本核验与 submit。
3. 正式返工沿原 Assignment／Membership／claim／Review；实际修改后更新同一 Review，旧结论不能提交新交付。重新独立核验、交接和接受当前作者版本。
4. 用准确 Epic 目标凭据合入，再从独立 clone 核对实际结果；以原 claim 正式关闭任务并本地结清。合入本身不报任务完成。
5. 下游最终任务只在上述完成门禁通过后派发；准备回执绑定前项准确实际合入版本，工作树确实含返工后的文件。最终 Review 面向原授权目标，独立核验作者及真实最终合入结果后正式完成。容器 Epic Issue 保持 open。
6. 实际人类 UI 投影确认两项任务完成和最终目标结果。关闭、重建 manager／service 后读取原成功回执，合入／关闭计数保持各两次，没有重放写入。

两项安全门槛仅引用上述同一固定组合的 P3.8a 证据，并由本轮实际准备／返工／目标合入／结果核验／原 claim 收尾进一步串接。其他 Hub／Core、公共 Hub 和其他部署组合没有因此获得验收结论；历史公共 Hub 缺字段的观察也没有被改写为当前已升级。Review readiness 缺失时不允许 merge，队列结果缺证据时保持 unknown。

## 失败与恢复边界

`TestCodeEntryEpicUnknownRecoveryAndHumanControls` 通过所选 Catalog、原 HTTP／Workspace／控制记录验证：Epic 未确认时拒绝派发；伪造调用方不能触发准备；发送后无回执时保存 unknown，重复请求只读核对原基线／分支／指纹，不再 Prepare。人工暂停保留，显式继续后才沿原意图确认并准备 Lead。完成的准备不重复 I/O。

关闭响应丢失／成功回执保存失败的真实封闭、成功持久化后的生命周期核对和原 Runner 依赖门禁，除引用 P3.8a 证据外，本轮也在同一运行目录重新执行官方队列／到期／重启和五场景真实适配用例，均通过；前端补验人工处理说明及窄屏布局。没有把人工确认转换为成功，也没有宣称关闭缺证据能自动恢复。暂停／停止、过期责任／接管、reopen、未知写入、共享目标和新旧流程隔离由相关组件／race 回归验证。

保留失败轮次：首轮夹具误传 CLI 目录、使用不存在的 `--seed`、测试 CA 没有覆盖全部原调用、私有临时根权限／canonical path 不符、测试调用使用 manager 而非成员 service epoch，以及返工缺少原 acceptance 引用。均修正夹具后重验，未放宽产品校验。真实联调还暴露并修复了生产 Workspace 对旧 Definition 账号字段的读取、运行时对新格式的旧拒绝，以及新策略默认操作范围仍为普通发布的问题。浏览器新增检查曾在窄屏点击隐藏的桌面返回键，并等待详情中不会更新的隐藏列表节点；已改为正确导航和等待实际回执正文。

当前工作区包含其他在途修改，没有冻结发行候选。一次编译遇到其他在途 source-end 文件尚未装配完的暂态错误；保留失败日志，后续按当前完整工作区重验，不改写为本轮业务协议失败。

## 验证与采用

| 检查 | 结果 |
| --- | --- |
| 正式入口真实链＋服务重建，`go test -race -tags=e2e ./internal/room -run '^TestCodeEntryRetainedClaimRealHub$' -count=1 -v -timeout=5m` | 66.236s，通过；模型由确定性夹具代行，原生代码／任务／评审步骤均真实 |
| 原生准确目标队列／到期／后台／重启，`TestNativeRestrictedQueueRestartRealHub` | 8.433s，通过 |
| 应用真实正常收尾、land 丢响应、排队丢响应、close 丢响应／保存丢失及原 Runner，`TestRetainedClaimManagedAdapterRealHub` | 28.864s，通过 |
| `go test -race ./internal/app/collaboration/... ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/architecture -count=1 -timeout=12m` | 协作核心 296.253s；CodeAPI／TaskAPI、Catalog、Scion 两层适配和架构均通过 |
| 原入口／格式／Epic unknown／人工控制／指导的最后定向 race，`-run '^(TestCodeEntry\|TestCodeAssembly\|TestCodePolicy\|TestCollaborationLeadPreparation\|TestUsageSkill)'` | 60.532s，通过 |
| `node --test internal/web/tests/*_test.mjs` | 1,193 项通过 |
| `TEAMX_COLLABORATION_UI_BROWSER=1 go test ./internal/room -run '^TestCollaborationCodeUIBrowser$' -count=1 -v -timeout=4m` | 17.923s，通过桌面、400／390px 窄屏和待人工核对说明；展示使用公共响应夹具，不是 P4 真实模型／UI 闭环 |
| 本轮 Go 格式、tracked diff／新增 Markdown 空白检查 | 通过 |

Room 较大范围 race：`go test -race ./internal/room -run '^(TestCode|TestCollaboration|TestScion|TestUsageSkill|TestWorkspaceCollaboration)' -count=1 -timeout=12m` 运行 552.826s，唯一失败为 `TestCodeMergeHTTPCLIAndLegacyIsolation` 仍断言旧 help 中“Scion native merge remains unsupported”。其余所选用例通过，没有 race 报告。已将该断言更新为准确目标凭据及缺关闭成功证据保持 unknown 的当前说明；失败用例单独执行 `go test -race ./internal/room -run '^TestCodeMergeHTTPCLIAndLegacyIsolation$' -count=1 -v -timeout=2m`，6.795s 通过，日志 `/tmp/teamx-p38b-merge-help-final.log`。没有为一条文案断言重跑无改动的整组。

最后正式入口证据：`.local/scion-p38b-runtime02/entry-evidence-1796915673844939000/result.json`，包含真实 UI 投影、两个最终公共执行回执及合入／关闭各两次的计数。补充探针为 `evidence-1796915784949371000/`、`adapter-evidence-1796915794587452000/`。`settled.json` 确认 Core／Hub 子进程退出、独立 PostgreSQL 已停止、credentials 已移除；实际文件及数据库 PID 也已核对。未清理其他运行目录／日常服务。

原始日志：`/tmp/teamx-p38b-{entry-real-final,native-real,adapter-real,backend-race,room-race,final-entry-race,web,browser03}.log`；失败轮次保留 `entry-real01`—`entry-real17` 与 `browser`／`browser02`，大范围的旧 help 断言失败也保留于 `room-race`。重新验证：先使用 P3.8a 所列启动器和准确二进制／源码创建全新隔离目录，再显式指定 `TEAMX_SCION_TEST_ISOLATED_CONFIG=/absolute/new-fixture/config.json` 执行对应 `-tags=e2e` 命令；普通测试没有此 opt-in 会跳过真实写入。

P4 的非 Scion 解耦收口、真实模型／浏览器完整业务旅程、同一冻结归档和实际部署组合尚未完成。本轮未构建、部署或重启 Mac／Linux 日常服务，不能把测试进程当作日常服务采用新构建。未提交或推送。
