# 平台消息展示贡献

2026-12-01，按 `GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md` 第 5.3、9.1.1 节完成 P2r.1c。实施基线为 `8eb9c13` 加既有工作树；仅修改前端展示及对应测试、记录。P2r.1a／1b 沿用各自验收；P2r.1 的三个展示／指引单元已闭合，Provider 运行依赖隔离和产品构建仍留 P2r.2／P5。

## 唯一装配与消费

`platform-contributions.mjs` 在既有卡片装配旁提供 `createSelectedPlatformMessages`，默认选入 `features/notification-{gitlab,lark,scion}.mjs`。重复 Provider 在创建时明确失败。`application.mjs` 注入同一个消息适配给聊天与 Inbox；消费者不再导入平台全集或判断平台名称。受信任本地产品装配可用 `platformMessageContributions` 提供另一组模块；这不是服务端下发脚本或第三方在线安装协议。

适配每次读取现有 `state.platformGuidance`，不复制 Catalog、账号／权限状态或观察调度。只读历史展示按是否选入平台决定，不按 `allowed` 过滤；新授权和提交仍由原卡片／后端策略决定。未选或没有本地模块时，保留通用标题、来源 ID、保存正文和来源详情，不自动加载原生图片或启用平台。

实际接口只服务当前消费者：

- `present(source, item, metadata)` 提供频道标题、发送者和上下文展示值；平台名称来自公开元数据，原生频道／参与者规则归平台。可选 `heading` 提供完整的 Inbox 标题（替代默认发送者与原生 action 拼接），可选 `bodyText` 提供仅供 Inbox 预览的正文；缺省沿用保存正文。可选 `openOriginal={label,url}` 提供正文下方的原文跳转，由公共 Inbox 校验 HTTP(S)／无用户凭据、统一链接样式；`context` 继续保留平台上下文，跳转文字和项目回退含义归平台。Gmail 用这两项展示“发件人名称 · 邮件主题”并隐藏重复的生成器信封行，完整地址仍在来源详情，保存记录与 Agent 输入不变。核心保留公共作者角色、容器、时间、Seq、分页和消费状态。
- `markdownOptions(info, operator, source, locator)` 提供正文规整、受限 token 和原附件代理构造。聊天传 Room Seq；Inbox 传独立 Seq、partition、agent／membership；路径、账号与授权仍由原后端核验。
- 平台提供头像缩写。公共 `avatars.mjs` 保留尺寸、身份颜色与通用回退；品牌样式单列 `styles/platform-messages.css`，当前仍由完整产品加载。

聊天的渲染依赖键纳入平台选择；切换选择时保留时间线节点，并同步重绘正文、标题和头像。Inbox 从现有读取函数提取同步条目呈现，选择变化直接重绘已保存页，不发起第二轮条目读取；保留滚动位置、详情展开状态和焦点恢复。恢复缓存页时核对同一选择事实，沿原 Room／成员／epoch 门槛接纳，旧作用域响应继续由原读取 owner 拒绝。

## 原生内容与安全边界

GitLab 模块拥有 events／todos 标题、通知引用规整、uploads URL 识别与尺寸后缀；飞书模块拥有发送者名称、群／话题排列、原生 mention 和旧 `image_key` 识别；Scion 模块提供频道标题和头像。公共 Markdown 已移除 `larkImages`、`compactLarkMentions`、`quotedMarkdown` 及 Provider 分派。

原生 token 只能给出图片或带说明的文本，不接受平台返回 HTML。公共渲染器统一转义文本／属性、限制图片尺寸及可加载的同源附件端点，继续掌握链接、图片 DOM、预览与错误反馈。mention 不改代码块、转义文本、链接标签或目标；旧图片键通过块级 token 接入，不先替换整份源码，因此代码中的图片键保持原样。普通消息仍不采用通知图片权限。

Inbox 的来源详情继续展示保存的身份、会话／目标、回复／根／话题关系、时间和附件未读取信息，并补充原始 Provider／channel／type；截断提示统一留在正文中，详情不重复提示，原文跳转置于正文下方；没有平台模块时明确提示展示适配缺失。消息类型、原生类型和公共作者角色没有合并成封闭平台枚举。原连接／选择卡片的 `(provider, operationType, kind)` 分派、旧空 Provider 兼容、取消和操作回执没有改写。

## 信息与 Agent 输入核对

初版前端测试使用合成数据验证贡献选择、正文处理及 Room #41／Inbox #7 的独立代理定位；它只能证明前端组件行为，不能直接证明真实后端三种投影的信息一致性。初版将通知投影的字段放进聊天 source，扩大了这部分证据的解释范围。本次已将组件夹具中的聊天 source 改回实际 SourceRef 形状，并用下述后端生成的同源保存样本补齐验证。

正式输入仍由 `dsh_host.go` 接入既有 input session／正式读取，材料准备仍由 `dsh_materials.go` 和原输入来源协调器处理。没有把 UI 的精简文本传入 turn，也没有新增 Agent 上下文组装器。复用并定向重跑正式读取、图文预算／重放／重开、独立 Inbox Seq 与预览不消费测试，区分 UI 展示事实、正式读取事实和图片真正读入的结果。本阶段没有修改 Go 后端、提示词、持久格式或消费协议，不以浏览器显示图片声明模型已读。

## 验证

- 前端全套 1,024 项通过，含新 Provider 经实际聊天／Inbox 入口注入、重复 Provider 拒绝、启用／禁用／未选组合、历史回退、选择变化同步重绘、保持滚动／详情、原生代码／链接／转义反例。原 Markdown、图片代理、作用域、跨 Provider 卡片和迟到响应回归一并通过。
- 真实 Chromium：桌面 1440×900、手机 390×844，分别检查启用、部署禁用和未选平台六组；采用实际 DOM、Markdown、CSS 及受控 HTTP／SSE。检查两处标题、图片实际解码、图片预览、未知类型／脚本转义、详情证据和选择更新时保留节点／展开状态；未执行平台授权或业务写入。
- 嵌入资源及定向 Go 回归通过；不声明 Room 全套、真实平台或真实模型验收。本阶段未重启日常服务。

```sh
node --test --test-concurrency=4 internal/web/tests/*_test.mjs
node internal/web/tests/platform_messages_browser.mjs .local/platform-messages-browser-20261201

go test ./internal/web ./internal/room \
  -run 'TestAssets|TestDSHMaterialsInboxPaginationAndIndependentSequenceOrder|TestNotificationPreviewLocationPreservesSourceAndDoesNotConsume|TestPlatformReadSharedTransportExactSourcesAndRecovery|TestPlatformReadImagesSharedBudgetReplayAndReopen' \
  -count=1 -timeout=120s
```

浏览器截图与报告保存在 `.local/platform-messages-browser-20261201/`。它们使用受控数据，不代表远端附件授权或真实 Agent 办理验收。

## 2026-12-01：同源保存样本的跨前后端核对

新增 `internal/room/platform_message_facts_test.go` 的 `TestPlatformMessageSavedFactsAcrossHumanAndAgentViews`，归入 `integration || e2e`。测试直接使用 GitLab 的生产通知生成器，以及飞书 SearchSource 采集器配合有界原生 API 替身；飞书每个提交边界都经过实际 codec 解码。未请求真实平台、账号或模型。

同一条生成后的通知分别进入两个现有保存路径：聊天按历史 integration 消息的真实 schema 和对应 receipt 写入 Room；Inbox 经现有 Receive 写入平台输入存储。这里只验证历史聊天兼容，不新增或恢复当前的双重通知投递。随后取得：

1. Room Actor 返回的实际 ReadPage，聊天保留原正文和 SourceRef。
2. 平台输入存储返回的历史预览页，Inbox 采用实际 notification.View。
3. 当前 `inbox_list` 目录和正式 `inbox_read` 业务结果，经过原输出确认／消费机制；同时读取 Room 流，核对 Agent 对保存聊天正文的投影。

目录提供的会话／目标上下文与正式读取结果一起核对；目录已经暴露过的上下文不要求在每页正文中重复。正式读取中的 source_ref 能重新打开相同的保存通知，原始正文、原生身份及元数据保持不变。读取前的人类预览不改变正式消费状态。

五组样本通过：

| 样本 | 核对重点 |
| --- | --- |
| GitLab 普通评论 | 作者 ID、项目／MR 目标、正文与图文、聊天／Inbox 独立定位 |
| GitLab 截断评论 | 生产生成器的实际正文边界、截断提示及正式输入标记 |
| 飞书原生富文本 | 发送者与接收账号区别、mention 准确身份、群名、回复／根／话题及图片未读取 |
| 飞书正文与元数据截断 | 两种截断标记；正文未覆盖的图片仅保留未读取附件事实，不补作模型图片输入 |
| 飞书旧记录 | 缺少原生快照时先保持准入保护；独立提供作用域准确的会话证明后正式读取，仍不补造 mention、附件或群类型 |

Go 将上述真实返回值直接序列化给 `internal/web/tests/platform_message_facts.mjs`。该脚本经实际 createApp 的聊天和 Inbox 消费入口安装消息选项，再用生产 Markdown 渲染器检查标题、正文、身份详情、截断提示与附件定位。聊天 source 不含 Inbox 的 sender／conversation 等额外字段。旧记录未知会话类型时不生成群标识，已知历史信息仍可在详情中查看；显示图片不被解释成模型已读。测试使用 DOM 替身和 API 夹具，这一项是跨语言组件集成证据，不是浏览器或真实 HTTP／远端平台验收。

本轮五组后端样本及前端对照均通过，相关前端 257 项通过；只调整测试与本记录，没有修改生产 UI、提示词、后端规则、持久格式或运行中的服务。先前 1,024 项全套及 Chromium 六组保留为初版证据，本轮不将定向回归表述为重新完成全套或真实模型验收。

```sh
go test -tags=integration ./internal/room \
  -run '^TestPlatformMessageSavedFactsAcrossHumanAndAgentViews$' \
  -count=1 -timeout=90s -v

node --test internal/web/tests/web_platform_messages_test.mjs \
  internal/web/tests/web_markdown_test.mjs internal/web/tests/web_app_test.mjs
```

本地日志：`.local/platform-message-facts-20261201/{backend.log,frontend.log}`。

## 后续边界

设置表单、连接／授权、通知配置、内部工具与历史 codec 的剩余平台知识属于 P2r.2；P2r.1c 没有迁移这些操作。静态 JS 导入、完整 embed、品牌样式仍存在，实际代码／资源排除由 P5a／P5b 证明。本阶段没有引入 Gordis Host、生成产品入口或宣称任意平台已可裁剪。


## 2026-12-05：正文截断提示与原文跳转统一

`truncated` 保留为程序判断依据；正文继续保留既有的明确提示，公共投影只为有标记但缺少提示的旧快照补齐文字，不修改存储证据。飞书结构化正文生成时预留提示空间，原始通知已有的准确入口重读提示保持不变；二次快照预算裁剪也预留提示。Inbox 正文外及来源详情不再重复正文／元数据不完整提示，元数据提示置于正文区域。Gmail 和 GitLab 使用共同的原文操作容器、链接校验及下划线样式；GitLab 保留项目／MR 上下文，只有项目地址时显示“打开项目”；飞书保留群名，当前没有原消息 URL 时不生成入口。

验证：平台通知／飞书／GitLab／Gmail Go 回归、资源及架构检查通过；真实保存生产样本经 `TestPlatformMessageSavedFactsAcrossHumanAndAgentViews` 的正式输入读取与前端对照通过，覆盖截断正文、元数据及旧快照，未访问真实平台。前端相关 292 项通过。Chromium 桌面 1440×900／手机 390×844、选入／部署禁用／未选六组通过，检查单一正文提示、原文入口文案、下划线、保留上下文及原有图片展示；截图和报告在 `.local/notification-truncation-20261205/`。未重启日常服务。
