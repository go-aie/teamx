# 三平台选择与候选查询

本记录对应 P2r.2a.2，基于 `62d0f87` 加既有工作树；复用已完成的账号绑定和读取合同。三平台选择调用族已完成，验收边界见文末。

| 设计项 | 本批约定 |
| --- | --- |
| 完整操作与入口 | selection CLI、Agent／Human HTTP、交互卡片的 account／groups／projects／repositories，覆盖开始、草稿、候选、提交、取消、重读及结果发布；长连接授权与通知配置留后续批次 |
| 旧 → 新 | Room 固定 selectionHandler → 所选 Definition.Selection；原生输入／草稿／结果校验、分页与核验归各自 builtinplatforms；同一 ConnectionRuntime 绑定查询；Room 保留操作头部及已有 JSON 字段 |
| DTO 与格式 | 原生 Repository／EventsFilter／Project／Chat 不再出现在共用 Go 结构；保存为原字段 JSON，由所属平台严格解码（拒绝未知字段和畸形证据），不定义统一原生对象模型。schema=1、扁平字段、旧空 provider 的飞书读取含义保持，无需数据迁移 |
| owner 与锁 | 原 Store／registry／Calls、OAuth lease、草稿版本、source_seq 与唯一冻结回执仍归核心。锁外查询，返回后重查准确账号、成员、草稿版本；Workspace 预留沿原 owner，不随选择开启订阅 |
| 资源 | 飞书使用同一所选客户端；GitLab 受限 GET 保持原 token lease／返回结清；Scion 使用原受管进程、私有凭据和输出结清。保留原生访问桥，后续所属通知／授权批次继续迁移，不复制资源或凭据缓存 |
| 最小验收与停止点 | 复用三平台选择、JSON 旧样本、并发／晚到／取消／重启和 Workspace 测试，补所选能力、严格 native codec 与无默认回退；受影响浏览器样本独立记录。只声明 2a.2，不声明 2a／P2r.2 或产品裁剪完成 |


## 实现与职责

- `internal/app/platforms/selections.go` 保留原 wire 字段、严格 JSON 解码及选择声明；Catalog 检查完整性并复制声明。`Definition.Selection` 只声明能力，`BindSelectionQuery` 连接本 Space 已有的 `ConnectionRuntime.Native`，不启动资源。没有所选能力／运行绑定时拒绝，不使用默认产品或其他平台。
- `internal/app/builtinplatforms/{lark,gitlab,scion}/selections.go` 持有本平台输入、草稿、结果 codec、原生分页和提交核验。飞书群与 topic 核验、GitLab 项目 ID／path 与过滤器、Scion 仓库创建证据均沿原实现。结果摘要也随所选声明，不再由公共 summary switch 枚举。
- `Connection.ValidMemberAccount` 只解释本平台账号／profile 要求；`platformMemberAccountLocked` 仍执行准确成员、连接与版本准入。该合同同时服务已有成员配置，独立于是否提供选择 UI，不新增网络核验。
- Room 的 `platform_selection_handlers.go` 仅编排准入、Call、锁外查询、锁内重查与冻结提交。删除原 `platform_selection_lark.go`／`gitlab.go`／`scion.go` 的固定处理器；原生结果在严格校验后提交，query 不接收 manager／Store／任意提交回调。
- `platform_oauth.go` 的受限 GET 桥保留原 OAuth lease 获取／结清；`platform_notification_scion.go` 的进程桥固定 owner、target 和准确账号，复用既有凭据准备／输出／取消等待。它们是原资源 owner 的访问口，尚未完成的授权／通知边界仍归 2a.3／2b，不以本次选择完成宣称这些原生依赖已移除。
- Scion Workspace 的预留、保存证据核对与后续等待仍位于 `scion_notification_workspace.go`，沿原 version 与人工选择门槛，不因提交选择开启订阅。CLI 参数、卡片和 HTTP 路径保持；原生值只改变 Go 表达，磁盘 schema=1 保持，不运行迁移。

## 验证

以下均为本次当前工作树的定向验证；测试使用隔离数据根与模拟平台数据：

| 验证 | 结果与覆盖 |
| --- | --- |
| `go test ./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/architecture ./builtin/platforms/... -count=1 -timeout=120s` | 通过；Catalog 复制／完整性、原生字段严格解码及传递依赖边界；新增选择消费者不能回引原生 Provider 的源码边界检查另已通过 |
| `go test -tags=integration ./internal/room -run 'Test(PlatformSelection\|DefaultAssistant.*(Selection\|Onboarding)\|GitLabProjectSelection\|GitLabAccountSelection\|ScionRepositorySelection\|ScionRepositoryCandidates\|ScionMemberAccountSelection\|ScionNotificationWorkspace\|PlatformOperation\|PlatformMember\|LarkChatPicker\|UnselectedConnectionRuntimeDoesNotAcquireLarkResources)' -count=1 -timeout=180s` | 通过；三平台选择、成员配置与 Workspace 定向集成，包含旧 JSON、source_seq、草稿版本变化、并发提交／取消、冻结结果、重启与结果投递 |
| 定向 `go test -race -tags=integration ./internal/room` | 通过；所选适配／缺能力拒绝、飞书读后草稿变化、GitLab 并发赢家／取消、Scion 仓库重建／候选版本变化、Workspace 人工选择门槛、旧 JSON 与 Agent 取消后重读 |
| `TEAMX_SELECTION_BROWSER=1 TEAMX_CONNECT_BROWSER=1 go test -tags=e2e ./internal/room -run '^(TestPlatformSelectionConversationBrowser\|TestGitLabProjectSelectionConversationBrowser\|TestScionRepositorySelectionBrowser)$' -count=1 -timeout=180s` | 通过；三个真实 Chromium／TeamX HTTP 样本，平台数据和后续模型行为由 fixture 模拟 |
| `git diff --check` | 通过；本次未执行暂存或提交，原工作树的其他改动保留 |

新增反例证明：三平台的实际 candidates HTTP 消费所选查询，准确账号／版本与搜索页参数不丢失、查询时不持 manager 锁；移除运行绑定或能力后拒绝且保存文件逐字节不变、Call 无泄漏。补充 race 样本确认取消不会提前释放 Call，物理查询返回后丢弃晚到结果并结清。原生 filter／repository／project／chat 的未知字段和畸形值不能通过所属 codec。

只完成 **P2r.2a.2（三平台）**。没有执行真实远端业务写入、日常数据迁移、部署、真实模型或真实平台验收；没有以本次验证替代整个 Room／全仓测试。三平台 2a.3、2b、2c.2／2c.3、历史与八种平台集合联合出口及 P5 仍按原计划推进。
