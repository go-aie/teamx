# Gmail 标签对话卡片与双入口 LF3b

日期：2026-12-08。范围为 Gmail 方案第 12 节的 LF3b：复用 LF3a 编辑器，在原 Selection／interaction 时间线上创建、编辑、恢复、确认和取消标签选择，再由原成员通知命令保存配置。界面与保存接续已实施；真实模型、Google 及自然来信证据分别记录，不将任一受控检查当作全部真实门槛。

## 产品行为与归属

`gmail_notification_labels` 卡片显示账号、接收成员、包含／排除选择、分类／状态／自定义标签、名称搜索、刷新、清空和快捷排除。复用 `gmail-label-filter.mjs`，不建立另一份过滤规则、全局目录缓存或跨入口草稿。保存草稿通过原 selection update；未保存的本地改动与已持久草稿有准确说明，SSE 刷新保留 dirty 草稿，版本冲突要求显式载入。关闭或打开设置不等于取消。

“确认并保存”只提交固定版本的人类选择，不直接写订阅。卡片先显示“选择已提交，正在保存通知设置”；成员暂停、结果已读、acknowledge 或 continuation handled 均不作为通知保存证据。仅关联的原成员配置回执 `completed` 且 `applied/preserved` 时显示“通知设置已保存”。失败、版本冲突、unknown 和尚未执行分别展示；unknown 不自动重放。完整设置定位原 Gmail 账号及原成员，并保留对话返回路径。

已有订阅保留启用／暂停、周期和固定起点；首次配置才由服务器固定起点。设置先保存会使旧卡片接续失败，卡片先保存同样使旧设置请求被拒绝；保留旧选择供核对，不刷新冻结版本、不自动合并。通过原 source seq／operation ID 恢复；重新选择新的通知配置需明确的新请求，或在完整设置中核对最新版本。

## 原生载荷、持久格式与回执关联

- `SelectionInput.context` 上限 8 KiB，`SelectionDraft.native` 上限 16 KiB；整个请求仍为 32 KiB。Gmail 原生 DTO version 1 严格校验 SourceID、预期订阅 ID／版本、确切 Config v2 基础配置及过滤值。基础配置的过滤器为空，原已选过滤器单独放入初始 native 草稿；开关等意图不可由人类标签草稿改变。
- 原选择记录 schema 1 保持历史形状；含新上下文的选择记录为 schema 2。schema 1 不接受新增原生字段，旧 GitLab／Lark／Scion 贡献均明确拒绝不属于自己的载荷。旧版本遇到新记录不能忽略未知格式。没有改 Source schema、OAuth 格式或通知配置版本。
- Gmail 贡献负责纯解析、摘要和标签查询，候选复用 LF1 的受限 reader、账号租约和 Call。选择提交只核对原生结构与本地 ID，不增加远端存在性检查。通用 Selection 不查询通知状态，也不写通知配置。
- C3a 后，Agent 可用 `platforms member notifications --from-selection PICK_ID --result-version 1 --source-seq SEQ`；CLI 从原冻结结果生成下面的完整请求，不再由 Agent 手拼应用配置 JSON。实现及后续验证见 [C3a 记录](platform-configuration-cli-c3a.zh.md)。
- 接续通过原 `platforms member notifications` 完整配置模式，附 `--selection-operation-id`／`--selection-result-version`。配置操作 ID 由原选择 ID／结果版本稳定派生，并投影为 `selection.application.operation_id`。重复请求先读原回执；不能换一个 ID 再应用。
- `NotificationApplication.SelectionConfig` 是 Gmail 所属的纯结果适配：确认过滤值合入冻结的基础配置。原成员 owner 核对同一 Space 下的成员、账号、原人类 source／actor、选择 ID／结果版本、完整配置和预期订阅 ID／版本。最终仍调用原 `configureSelectedNotification`，没有新执行器、应用任务或重试器。
- 带选择引用的成员配置回执使用 schema 6，原 schema 1–5 不改写。回执必须能反查原不可变选择、同一来源及确切配置；原 schema 5 通知解码和历史 v1 Config 语义保持。卡片读取此原回执的只读投影，没有独立应用状态文件。
- 明确未提交配置的旧版本冲突记入原失败回执；持久结果不确定时沿原 unknown 记录保留，重开或 status 均不重放。新可选声明与载荷受所选能力和严格解码检查约束。

Agent 的 Gmail selection Skill、setup／notification／tool 指引、连接／标签查询 help 和通用原生载荷 help 已同步。指引要求先观察原成员配置、创建可点击卡片、正式读取 user_selection、恢复原回执、使用冻结版本保存并核对实际结果；不额外索取同内容确认，不让人类输入 labelId。

## 验证入口

```sh
node --test internal/web/tests/web*_test.mjs
go test ./internal/platform/gmail ./internal/app/builtinplatforms/... \
  ./internal/app/platforms ./internal/web ./internal/architecture
go test -race -tags=integration ./internal/room \
  -run 'GmailSelection|GmailLabels|PlatformSelection|GitLab.*Selection|Scion.*Selection' \
  -count=1 -timeout=4m
go vet ./internal/app/builtinplatforms/gmail ./internal/app/platforms ./internal/room
TEAMX_GMAIL_SELECTION_BROWSER=1 \
TEAMX_GMAIL_SELECTION_OUTPUT="$PWD/.local/acceptance/gmail-lf3b-20261208/browser" \
  go test -tags=integration ./internal/room \
  -run '^TestGmailLabelSelectionConversationBrowser$' -count=1 -timeout=2m -v
```

组件／Room 覆盖原生严格字段和大小限制、旧平台拒绝、schema 能力、正常 HTTP／CLI、暂停／首次配置、固定基线、重复确认／配置回执、两入口两种并发次序、伪造配置／结果／成员／操作 ID／source 拒绝，以及完成回执落盘前后失败后的 unknown／重开不重放。浏览器从真实 TeamX 访问中间件进入生产页面，Google 仅受控 metadata：键盘选择、草稿保存、重载恢复、打开同成员设置并返回、确认、pending 到真实成员回执、桌面／手机宽度与截图分别验证。

测试夹具为浏览器复用授权时，必须先绑定同一 Space 再完成原 OAuth；不能在授权后用新 Space 访问旧凭据。组件 HTTP 夹具也沿当前 fixture manager 的 Space 上下文，生产所有者核验保持不变。

## 实际结果与未验边界

本地证据根：`.local/acceptance/gmail-lf3b-20261208/`。前端全量、原生／平台／Web／架构、定向 race 集成与实际浏览器结果见相应日志和报告。实际结果：

- 前端全量 1138 项通过；平台／Web／架构组件、旧平台 Selection 定向回归及 race 集成通过。浏览器 `browser-final` 使用真实后端与访问中间件，桌面／手机截图已目视核对。
- 真实 DSH／ACP 模型创建卡片后，经 Chromium 人类确认；模型从正式输入读取 user_selection、查询原选择／原成员回执、保存配置并核对。`model-final/report.json` 已确认最终源码上的创建、应用、正式输入结清均通过。Google 在这项检查中仅为受控 metadata，与真实账号证据分开。
- 真实 Gmail：`real-3/report.json` 记录 3 封近 7 天邮件，一封进入原成员 Inbox，两封被新增标签规则过滤。后续复用此历史收据，没有重复读取这三封。`real-4/report.json` 记录同账号真实目录、桌面／手机卡片、草稿保存重开、关联成员回执、暂停及重开通过。
- 自然来信观察约 10 分钟，完成 10 次真实 history 查询，新增邮件详情读取为 0；没有观察到新邮件，因此真实 messageAdded 到成员 Inbox 的门槛仍未验收。报告中的自然成员 Inbox 分组还含 user_selection 事件，不代表新邮件。没有发送测试邮件来补充事件。
- 最终原生回执验证同时核对实际保存配置与原确认过滤；首次起点只允许服务器补入，不能换过滤器或改其他字段。独立 `real-reopen-final.log` 重新打开上述真实保存树并验证 schema 2 选择和 schema 6 引用，明确禁止任何网络调用。
- 所选资源以 Gmail-only、原三平台（无 Gmail）及全四平台三组合定向验证；新增卡片与共用模块由 Gmail 资源清单拥有。`resource_matrix.py` 原 mask 7 曾错误地把原三平台派生 JS 与当前四平台开发源码比较；改为核对声明的派生摘要，其余输入仍与原源码比较，不放宽实际 binary／HTTP／浏览器检查。最终三个组合均通过，证据在 `resources-gmail-final`、`resources-without-gmail-final` 和 `resources-all-final`。

真实验收复跑需显式设置 `TEAMX_GMAIL_FILTER_ROOT`、新的 `TEAMX_GMAIL_FILTER_OUTPUT` 及 `TEAMX_GMAIL_FILTER_CONSENT=three-recent-and-one-new-readonly`，执行 `TestRealGmailLabelSelectionAndBoundedNotifications`；已有样本收据恢复时通过 `TEAMX_GMAIL_FILTER_REUSE_REPORT` 指定原报告，不增加历史样本读取。真实模型使用 `TEAMX_GMAIL_SELECTION_MODEL_CONFIG`／全新 `TEAMX_GMAIL_SELECTION_MODEL_OUTPUT` 执行 `TestGmailLabelSelectionRealDSHContinuation`。这些用例默认跳过，不向 Google 自动发送邮件。


全套 Room 并未宣称通过：一次无筛选宽跑已出现与四平台默认组合不符的三个旧断言（`TestSharedCapacityAndHelpAreEffectiveCapabilities`、`TestUnifiedUnusedProviderDoesNotExpandBaseInformation`、`TestInputStorageUsesStaticSourceAssembly`），随后停止宽跑，定向验证受影响路径。历史 `-tags=e2e` 全包仍因旧测试引用已移除的 `platformMemberView.GitLab` 及 Lark Config 类型不兼容而不能编译；本批 opt-in 验收同时归入 integration，直接编入相同用例，不把单项通过说成全套 e2e 修复。

日常服务未停止、升级或重启。真实 Gmail 仅使用原隔离验收树和已授权账号；旧 schema 1 Gmail 来源通过原离线 upgrade 转为 schema 2，保留原 journal／备份，没有手改 JSON 或复制凭据。不发送测试邮件，不修改 Gmail 标签或已读状态。G3 写入、G5 多用户及正式发布仍为独立范围。
