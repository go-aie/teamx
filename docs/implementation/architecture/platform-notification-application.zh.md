# P2r.2b：三平台通知应用

## 开工设计与边界

| 项目 | 本批设计 |
| --- | --- |
| 完整操作与入口 | 飞书 messages、GitLab events/todos、Scion workitems；Settings HTTP、成员 CLI/卡片/onboarding、后台加载与凭据恢复、查询到 pending/正式收件/确认、诊断与 UI 更新。复用原 notification.Manager。 |
| 旧 → 新 | 移除 Room 的固定 SourceBindings map；所选 Source 声明绑定同一账号运行实例及窄执行端口。原生配置、状态转换、查询 scope、恢复及诊断解释归所属平台；核心只消费固定观察和经平台验证的候选。配置 DTO 与原生运行实现分包，旧 JSON 不变。 |
| owner、锁与资源 | 原 Room/成员/订阅 writer、GitLab 统一配置 writer、Calls/OAuth lease、Workspace writer 及 shutdown 保持；Account/States 仍在原短锁内，网络/进程和等待在锁外。返回后重查原账号/版本，pending 保存后正式收件成功才 Acknowledge。 |
| 格式与错误 | 保持来源 ID/schema、原 JSON 字段/null/省略、不可变开始时间、独立进度与 pending；不建订阅镜像。未选能力拒绝，不落入其他平台；历史缺 codec 保护独立保留。 |
| 验收与停止点 | 复用三平台通知、配置应答丢失、撤权/恢复、版本/迟到、重启去重及收件失败测试；补所选工厂实际消费与缺能力反例。默认产品可用；2c.2/2c.3/2d、八种完整依赖出口及 P5 不计入本批。 |

日期：2026-12-02。基于 `b06056f` 加既有工作树；其他测试拆分和文档改动保留。

## 实际实现

- `platforms.Source.Application` 声明本来源的配置候选、成员范围、恢复、同步和纯诊断投影；`BindExecution` 将原 Source.Bind 与同一个所选账号运行实例、窄 Read/Execute 端口组合。删除 Room 的固定四来源绑定 map 和原 `platform_notification_gitlab.go` 原生适配。公共目录不导入任何 Provider 的运行包或 settings 包，单个平台工厂也不传递依赖另外两个平台。
- 各自 `internal/platform/{lark,gitlab,scion}/settings` 保存原配置、过滤器、范围 patch、绑定证据与公开诊断值和纯校验。原生包用类型别名及普通函数委托保持内部消费者；原 JSON 字段、schema、null/省略、目标和回填起点不变，不执行迁移。Subscription 是一次固定观察，含原 opaque State 和配置准入所需的少量派生字段；它没有存储或调度权，提交前由 `NotificationNative` 还原原生 State，磁盘仍只有原 Source codec 格式。
- 飞书 Reader 使用所选 `ConnectionRuntime` 的同一 ClientFactory，权限/profile 队列不复制，通知不再读取 `m.larkClients` 别名。范围编辑、首次默认、schema 差异、配置/退役、同账号恢复和搜索/旧目录诊断归飞书实现；核心保留成员接纳、绑定重查、保存、等待和不可变回填起点。
- GitLab events/todos 都由所属工厂绑定原 Go HTTP fetcher。核心的 Read 端口只为 GitLab 准入，复用原准确账号/OAuth Use/Calls 与读后检查；原 events 项目路径与状态转换、todos 绑定比较、scope 和 credential stamp、恢复与诊断归平台。统一 desired config 文件和配置 writer 保留在核心，只有选入 GitLab 才加载该配置；两个来源的独立进度/pending、共同开始时间、配置版本 gate 和撤权等待不合并。
- Scion 仓库证据读取、Configure、恢复、诊断和原生错误解释由所选实现提供。原受管进程仍在锁外运行，沿同一账号/程序/私有凭据、输出限制、Call 和取消后物理结清。通知视图中的 Workspace link 由原 Workspace owner 补入，Source 不能写 Workspace。原生 permission_denied 通过 NotificationCode 合同保留 HTTP 403。
- UI 更新通过所选 Summary 解释原生状态；来源提供轻量 Room header，维持无订阅者/其他 Room 监听时不读取 Metadata 或完整状态的快路径。公共 View 只承载平台构造的本地值，Room 的现有专用 UI 仍用各自纯诊断 DTO；未新增通用平台 UI 系统。
- 版本、pending、正式收件后的 Acknowledge、输入去重和 shutdown 的原 owner 未迁移。未选来源没有 worker、账号运行实例或配置兜底；缺成员配置能力或应用适配明确拒绝。历史缺 codec 的启动保护保持，2d 的普通离线/联合依赖出口另行验收。

## 验证记录

| 检查 | 结果与边界 |
| --- | --- |
| notification、三平台原生、所选平台工厂、Catalog 与 architecture 组件测试 | 通过；覆盖原 codec/查询算法及新目录验证、不可变声明和依赖方向 |
| Room 通知/成员/恢复 integration 定向集合 | 通过，290 个测试及子用例；范围包含 events/todos、飞书搜索、Scion、配置丢应答、版本/撤权/迟到、失败收件不确认、重启去重及关闭等待 |
| 所选能力边界 | 四来源均消费同一所选运行绑定；飞书清空旧客户端别名后仍完成实际 fixture CLI 查询；三个平台的配置/诊断、Scion 仓库读取、成员 patch、保存 codec 和缺能力拒绝有新反例 |
| `go test ./... -run '^$'` | 通过；包含默认公开入口与各包测试编译，不代替八种产品集合验收 |
| GitLab 成员配置/项目/Onboarding 补充 integration | 通过，18.092 秒；三份旧纯规则夹具显式选择 Catalog 后，原范围/过滤器/总开关断言保持 |
| 定向 `-race -parallel=2 -tags=integration` | 通过，44.986 秒；包含新边界、GitLab 配置排空、飞书禁用/关闭结清、账号恢复、Scion 退出等待及收件重启去重。Scion 取消/私有凭据用例另以 race 连续两轮通过；初轮并行执行曾触发其 1.5 秒启动等待时限 |
| 三平台 Chromium | 通过；飞书范围/五个指定群/@条件/手机布局及重载，GitLab 首次定制接入/时间校验/共同起点锁定/重载及窄屏，Scion 桌面/手机/Workspace 关联及重载。全部为本机 TeamX 与 native fixture，无真实平台写入 |
| 全仓 `go test ./... -count=1 -timeout=600s` | **没有完成整包通过。** Room 运行达到 600 秒总时限，计时结束时 `TestSpaceArchiveTimeoutKeepsOriginalOwnerAndRetry` 已运行 14 秒；不能据此将该单用例定为故障。另有未改动的 DSH `TestRuntimeInspectionRetainsFailedSpaceWithoutBlockingAnother` 短时限失败；原始 HEAD 隔离导出和当前树随后各连续五轮通过。首轮暴露的三份 GitLab 纯规则夹具已修正，并由上述补充集成复验。本批不声称全仓单元测试全绿 |
| `git diff --check` | 通过 |

初轮验证暴露的类型化 nil/原生值指针边界已修正并定向复验。旧纯规则测试现在显式选择 Catalog；原生夹具访问器留在 `_test.go`，不把默认全集带回生产。两个旧浏览器用例的服务器和入口更新为当前 Space 路由、成员平台设置及手机端返回/重入；GitLab 首次保存走当前 onboarding/apply，并观察浏览器自身取得的通知视图，不从脚本调用管理写 API。生产前端未修改。

## 停止点

本批仅覆盖 P2r.2b 的三个平台、四个来源。2c.2 引用/动作/Workspace 原生执行、2c.3 附件、2d 历史离线/必要转换、八种完整产品依赖出口及 P5 未完成。仍有这些后续调用族对原生平台包的依赖，不能将本批当作平台整体可裁剪完成。

验收使用隔离数据根、本机 CLI/HTTP/存储故障夹具和 Chromium。没有修改 Agent 提示词或正式材料语义，没有使用真实平台账号/模型作新验收，没有迁移日常数据、部署或执行远端业务写入。


关键复验入口：

```sh
go test ./internal/platform/notification ./internal/platform/lark ./internal/platform/gitlab ./internal/platform/scion ./internal/app/builtinplatforms/... ./internal/app/platforms ./internal/architecture -count=1
go test -tags=integration ./internal/room -run 'Test(Selected.*Notification|UnselectedNotifications|GitLabMember|GitLabProject|PlatformOnboarding|Onboarding)' -count=1
TEAMX_RECEPTION_BROWSER=1 TEAMX_LARK_SCOPE_BROWSER=1 TEAMX_SELECTION_BROWSER=1 go test -tags=e2e ./internal/room -run '^(TestNotificationReceptionBrowser|TestLarkSearchSettingsBrowser|TestScionNotificationWorkspaceBrowser)$' -count=1
```

通知 owner/失效与结清用例还包括 `TestGitLabUnifiedChangeDrainsOldQueryAndRejectsConcurrentSave`、`TestMessagesDisableTimeoutKeepsDurableVersionAndWaitsForSearchSettlement`、`TestMessagesShutdownRetainsStoreUntilSearchSettlementAndSupportsRetry`、`TestScionNotificationCancelSettlesPrivateCredentials`、`TestLarkAccountChecksRecoverSharedProfileSubscriptions` 和 `TestPlatformNotificationInboxReloadDeduplicationAndContinuation`；它们与所选能力反例组成上述 race 集合。
