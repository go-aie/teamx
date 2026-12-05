# Gmail：个人通知与持久 Inbox

状态：**G2 已实施，受控闭环、真实历史回补、真实 Agent 和浏览器验收通过；真实历史增量／开启后新来信未验收。**基线 `f22b571b2ac26724bb509b382cb1ad9321eeafd8` 与现有 G1a／G1b 工作树；初始 diff 及依赖见 `.local/acceptance/gmail-g2-20261203/`。不修改既有服务，不发送邮件。

| 归属 | 已有合同 | G2 增量 | 验证入口 |
| --- | --- | --- | --- |
| Gmail native | REST／MIME、Google 主体 | 严格 Config／State／历史分页／扫描／有界去重／恢复、Input codec | Gmail 组件测试 |
| 所选 Gmail 工厂 | Connection／只读工具／引用 | Source、NotificationApplication、消息投影与通知指引 | 工厂及正常成员配置测试 |
| 原 Room owner | OAuth 使用租约、通知准入／StepHost／持久提交／Inbox ack | 所选账号通知读取变体，接入时分别保存工具／通知结果 | Room 正常 HTTP 接入、重开、取消与 race |
| 原 Web 配置与展示 | 成员列表、轮询设置、消息贡献、操作观察 | 起点／诊断、Gmail 消息贡献，卡片准确结果 | Web 组件及浏览器 |

历史与恢复遵循 [Google history.list](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users.history/list) 和[同步合同](https://developers.google.com/workspace/gmail/api/guides/sync)。真实平台／Agent／浏览器证据与受控结果分别记录；缺失实际自然来信不能声明真实新邮件链路通过。G3 写入、G4 正式交付、G5 多用户不包含。

## 已实施行为

- Gmail `messages` Source 使用同一账号及 OAuth 租约／刷新 owner。公共层增加所选 `NotificationRead`、精确订阅版本及只读 `Progress` 投影；固定 Google endpoint、读取形状、scope、历史及 MIME 规则均留在 Gmail。没有第二份 token 存储、刷新 writer 或任意 URL 入口。
- 初次配置固定 baseline，先保存 H0 与扫描时间上界，再逐页保存列表／详情／pending，随后从 H0 读取 `messagesAdded`。history ID 为字符串；同一历史分页保持固定起点，处理完页面全部候选后才提交 continuation，末页才推进锚点。每步最多一个 Gmail 读取；401 的授权刷新／重试沿原账号 owner。
- 新邮件按原生 message ID、邮箱主体分别去重；同 thread 多封分别收件、按 thread 分组。处理时排除非 INBOX、Spam／Trash／Draft、起点前邮件及仅标签变化。单封 404 保存不可读计数；超过响应上限时分步降为 metadata，并明确正文不完整。正文沿 G1b MIME 规范化，保存受限文本，不下载附件、不执行 HTML。
- 原 Inbox／Input Repository 持久收件后才确认来源；确认丢失可重投，不重复收件。保留源账号限定的只读目标及保存引用；读取不写 Gmail UNREAD。
- 历史／分页失效保存 gap 并从可证明去重边界重扫，先取恢复锚点再扫描，随后继续历史。去重有数量／字节上限，容量背压不推进候选；现有服务过期策略是唯一允许丢弃的边界，活动扫描固定去重下界。诊断保留恢复范围、未覆盖旧区间、权限、重试及容量。
- 起点首次可选，保存后固定；默认从现在开始，周期默认 60 秒、允许 30–3600 秒。暂停保留进度／pending；同账号重新授权更新绑定证据并恢复原已开启通知，关闭意图不自动改动。换号／换成员不能接管旧目标。锁外读取、读后检查、取消和关闭等待沿原 owner。
- 新的卡片接入默认分别启用当前成员工具与通知；`--notifications=false` 仅开工具，`--only-platform` 仅连接账号。`--notify` 仍只表示操作结果通知。两项使用独立成员 operation ID／回执，部分失败显示准确结果。旧 G1 操作保留旧含义，重开／开页／重授权不新增订阅或重开关闭开关。
- 原成员平台列表提供起点／周期／开关／同步／诊断，复用系统日期控件与观察调度。消息与表单文案归 Gmail 静态贡献；默认平台组合不变，Gmail 专属资源可排除。Gmail 工厂随其他完整内置平台使用现有 opaque composition；公开账号读取声明保留其工具用途。

## 验收与限制

2026-12-05 正文可读性优化：正文沿共享 Gmail MIME 读取优先采用 HTML 转换的 Markdown，纯文本为回退。保留标题、段落、列表、强调和命名链接；不加载远程图片，不保存 HTML 预览。通知仍取最多 8 KiB 正文并保持引用后最多 12 KiB 的预算，使用现有安全 Markdown 渲染器展示转换结果，避免重复转义使链接失效；纯文本通知继续原有字面引用。链接、代码和转义不会在截断位置被拆开，保留明确截断提示。发件人／主题展示字段使用受限纯文本，格式转义仅用于消息正文。Inbox 标题显示“发件人名称 · 邮件主题”，不展示原生 `messageAdded`；正文预览隐藏生成器已有的 Gmail／主题及发件人两行。完整发件人地址保留在来源详情中，未知格式和缺少结构化字段的历史正文保持原样；该规整仅属于前端展示贡献，不修改保存通知或 Agent 输入。通过公共原文操作区展示带下划线的“在 Gmail 打开原邮件 ↗”；正文截断提示仅保留在正文中一次，外侧与来源详情不再重复，`truncated` 标记及 Agent 正文中的已有提示继续保留；仅在账号及有效 RFC Message-ID 齐备时构造带 `authuser` 提示的 `rfc822msgid` 搜索入口，不将 API hex ID 冒充网页永久链接，也不将搜索结果当作原生引用证据。搜索操作见 [Gmail 官方说明](https://support.google.com/mail/answer/7190?hl=en)。既有保存通知不重写、不自动回读邮箱；优化用于后续采集。存储 codec／Agent 输入继续沿用现有文字合同。

本次定向验证覆盖 HTML 优先／纯文本回退、混合 MIME 字面保留、恶意标签／URL、超长正文与链接／代码截断、文字／展示字段隔离、通知 codec 往返，以及 Web 成员通知和 Gmail 入口；Go 转换与 Web 渲染共享 newsletter fixture，校验命名链接、正文格式及远程资源不加载。没有新增真实邮箱读取；原 G2 真实验收范围仍以以下收据为准。

证据根 `.local/acceptance/gmail-g2-20261203/`，真实部分复用 G1a 原隔离目录及正常授权，没有复制凭据或改动日常服务。

| 层次 | 证据 |
| --- | --- |
| Gmail 组件 | 多页初扫／历史、固定大整数串 H0、锚点前后及扫描中来信、空页、重复新增／原始变更数组与标签变化、非 INBOX、单封 404、历史／分页失效、暂停／恢复、容量、保存失败重读、metadata 降级、严格 State／codec、过期边界与来源结清证明 |
| 正常产品入口 | 卡片授权后分别经原成员 writer 创建工具／通知；真实保存树中由 Runner → pending → 原持久 Inbox → Acknowledge；同 thread 两封独立收件、确认丢失重投不重复、保存引用读取、初始化扫描的 HTTP 诊断、暂停后独立 manager 重开、恢复原 baseline／cursor、旧版本写入拒绝 |
| 生命周期／回归 | 关闭等待忽略取消的慢读取，晚响应不能提交 H0；Gmail／原授权路径及所选通知扩展、GitLab OAuth／引用、Lark 引用有定向普通、integration、race 回归；所选工厂／公开账号 API／组合回归及 vet 通过 |
| Web | 全部 1082 项组件通过；Gmail 起点复用系统时间 owner、保存锁定、恢复诊断；共用配置协调器覆盖晚响应、切换、丢回执及旧版本编辑 |
| 真实 Gmail | 用户本轮明确允许原账号从 **2026-12-03 19:00 Asia/Shanghai** 起最多 3 封；自然来信的 3 次 full 读取、profile、列表及一次原 owner 刷新均 200，3 封进入指定成员持久 Inbox，来源 pending 确认清空。达到上限后暂停，未发送邮件、未修改已读状态 |
| 真实范围边界 | 初扫未读完时达到 3 封上限，未继续历史查询；真实历史增量／开启后新到信未验收。首次读取收据单独保存为 `real/observation-report.json`；后续重开只读已保存材料，不能覆盖首次 HTTP 证据或扩大邮箱授权 |
| 真实 Agent | `real-agent-final.log`：真实 DSH／已配置模型经原 Inbox MCP 成功读取实际保存的 Gmail 通知，一次 `inbox_read`，结果含 Gmail 来源及正文；说明不完整与已读状态边界，`GMAIL_SAVED_NOTIFICATION_OK`。遵循原 G1 隔离 Room 的 legacy Inbox 合同，没有伪造通知或为验收升级 Room。后续 Google 请求为零 |
| 真实 Chromium | `real/browser-report.json`：1440px／390px 真实页面显示固定 19:00 起点、暂停／恢复、保存通知；无脚本错误、无横向溢出。390px 是模拟移动视口，不是实体手机 |
| 实际交付 | 资源闭包／静态选择与旧默认组合定向检查通过；G4 归档、安装、升级、部署或发布未实施 |

首轮真实 Agent 测试遗漏 Inbox MCP，模型达到 turn 限额，未计通过；之后补接原 MCP 时的测试初始化失败也保留收据。它们没有触发新增 Google 邮件读取或写入，不能作为平台失败或 Agent 成功的证据。最终以正常初始化的原 legacy Inbox MCP 重验通过；工具结果及最终答复的聚合检查确认实际取得 Gmail 材料、说明不完整及已读边界。正文不写入公开收据。

## 复验入口

```sh
go test ./internal/platform/gmail ./internal/app/builtinplatforms/gmail ./internal/app/platforms
go test -race ./internal/room -run '^(TestGmail|TestNativeAuthorization)' -timeout=3m
go test -tags=integration ./internal/room \
  -run '^(TestGmail|TestNativeAuthorization|TestNotificationExtension|TestGitLab.*(OAuth|Reference)|TestLark.*Reference)' -timeout=4m
node --test internal/web/tests/web*_test.mjs
go -C build test ./recipe -run 'Resource|Gmail|Composition'
```

真实入口为 `-tags=e2e` 的 `TestRealGmailPersonalNotifications`。初次必须给出原 G1a `TEAMX_GMAIL_NOTIFICATION_ROOT`、全新绝对报告目录 `TEAMX_GMAIL_NOTIFICATION_REPORT`、确切 RFC3339 `TEAMX_GMAIL_NOTIFICATION_START` 及 `TEAMX_GMAIL_NOTIFICATION_CONSENT=same-account-since-start-at-most-three`。实际读取硬限 3 封。重开用 `TEAMX_GMAIL_NOTIFICATION_REUSE=1`，传输拒绝新增 Gmail 读取；Agent 可另设 `TEAMX_GMAIL_NOTIFICATION_AGENT=1` 及已有模型配置 `TEAMX_INPUT_COMPARISON_CONFIG`，浏览器等待用 `TEAMX_GMAIL_NOTIFICATION_BROWSER=1`。这些开关不构成新的账号／正文授权。

所验范围限个人本机、单账号；Pub/Sub、附件下载、G3 写入、G4 正式交付和 G5 Linux 多用户未包含。真实新邮件增量缺项明确保留，不用历史回补冒充。
