# 通知技术参考

本文维护通知视图、Agent 跟进协议、采集算法和接口。设置与日常处理见[平台通知与跟进](../notifications.zh.md)。

## 通知配置接口

对话中，当前成员已核实准确平台 ID 后，可一步切换飞书或 GitLab 通知：

```sh
"$TEAMX_CLI" platforms member notifications --platform-id ID --source-seq SEQ --enabled true
```

关闭使用 `false`。首次纯开启与手动设置采用同一默认；已有配置仅改变总开关，保留来源、范围、筛选、间隔、已锁定起点和采集进度。无配置关闭和已正确应用的同状态请求返回 `completed/preserved`，不创建订阅或增加配置版本。已有配置未选择来源时，开启会提示先选择来源；GitLab applying、pending/errors 或 unknown 沿原回执和设置恢复，不借开关重放。

显式来源修改仍只启用请求的来源；总开关与来源组合时，显式 `--enabled false` 决定最终暂停。单来源启用若会唤醒另一休眠来源，仍需明确两个来源的选择。这类定制继续要求完整的 `--platform-version V --notification-version N --operation-id OP_ID`（N 显式为 0 表示未配置），不能与短入口混用。

纯开关无需先 get/status 或生成操作 ID。服务端以本次受理状态冻结完整输入与目标配置，并按准确成员、平台和原 human seq 派生稳定 ID；重复提交恢复原回执，同来源反向开关冲突，unknown 不再执行。冻结后账号、成员、配置或订阅变化会停止应用，不刷新版本重试。历史回执不表示当前仍开启。可选查询 `platforms member get --platform-id ID` 返回当前版本；显式 `--platform-version V` 仍严格检查版本，显式 0 拒绝。

群／项目选择界面沿用 `platforms selection`：Agent 先读取平台 Skill、按原消息恢复已有选择并核对账号，直接创建 `--kind groups` 或 GitLab `--kind projects` 的组件。搜索、分页和选择由组件处理；创建后核对回执和结果订阅即结束本轮。仅请求展示卡片不授权更改订阅；提交后仍按原意图、最新消息、配置版本和原回执判断是否执行复杂修改，再确认准确结果版本，迟到事件不重复保存。

这段导航来自公共 Session 指导，保存的旧助理角色和自定义角色同样能收到，不覆盖角色文件。指导文本参与 DSH 配置指纹；新 Session 直接使用，存量 Session 沿既有配置检查及受控轮换生效。提示需轮换时，等待当前回合结清后使用 Session 轮换入口，再恢复运行；不要手改旧指纹／历史或重建整个对话。Room 历史、通知配置及原操作回执保留。

GitLab 配置保存在房间的 `gitlab-notifications.json`，以平台＋目标区分记录，各自版本独立于采集器进度。`GET /v1/platform/gitlab/notifications` 携带 `platform_id` 和 `target_mode=inbox&agent_id=...&membership_id=...`，返回该范围的统一配置及两类运行状态；`POST /v1/platform/gitlab/notifications/configure` 提交 `{platform_id, version, config}`，由 `config.target` 固定范围；`POST /v1/platform/gitlab/notifications/sync` 提交 `{platform_id, version, target}`，均携带房间身份、服务 epoch 和 human caller。汇总 GET 返回记录集合，不按平台 ID 任取一条。公共 `interval_seconds` 是两类采集器唯一的可接收时周期配置，`backfill_seconds`／`backfill_start` 是互斥的相对／绝对接收起点；首次开启任一类型前解析为固定 `backfill_start` 并持久保存，响应的 `backfill_locked` 表示不可再修改起点，后续请求需沿用返回配置；`events`／`todos` 不重复公共字段，不提供分支、忽略操作者、待办项目范围或后台周期字段。采集器快照仅保留已应用配置、独立身份、进度和冻结投递路径；GitLab 的分渠道写配置和同步接口始终拒绝请求，统一使用上述公共入口。

## 图片材料

GitLab 收件箱通知中的评论按 Markdown 展示；原始存储及 Agent 输入继续保留转义和提及隔离。项目图片附件支持 `/uploads/<secret>/<filename>`、同实例的项目附件地址，以及 `{width=900 height=536}` 尺寸语法。图片接近可视区域时，浏览器请求 TeamX 的 `/v1/platform/attachments`；后端核对房间、成员、已保存的收件箱条目、订阅和当前连接账号，再使用该平台的 OAuth 授权调用 GitLab 附件 API。令牌不发送到浏览器；TeamX 页面下载仅暂存在内存，不新增落盘或持久缓存；每张最多 20 MiB，支持 PNG、JPEG、GIF、WebP。HTML、SVG 和外部站点图片不内嵌。附件 API 需要 GitLab 17.4 或以上；权限不足、附件删除或连接失效时显示加载失败入口。

Agent 在有效回合正式读取对应通知时获取图片材料。只有显式声明图片模态且 ACP 握手支持图片的 Session 才接收图片字节；纯文本模式不下载，并提示图片未读。正文沿用原有限制，实际截断时显示“正文已截断，内容可能不完整”；只识别已保存文字中的完整图片引用，不补读完整评论或截断之外的图片。每轮扫描／图片数量／字节／像素／时间均有预算，缺失与超限会明确告知模型，不保证下一轮自动补齐。

材料准备不推进 Room 已读、Inbox 消费或 matters 状态，不授予工具操作权限。TeamX 只在有界内存中准备；提交后的图片由 DSH 按私有 Session 附件机制持久保存，因此不能将页面不缓存理解为整条模型链路不落盘。模型配置、可重复验收命令及当前边界见[图片验收手册](../gitlab-image-acceptance.zh.md)。

## Agent 读取与跟进

每个成员的 Session 首次运行、恢复或轮换后，会在 turn 上下文收到当前 human 对应的平台账号映射，包含平台实例、可用的账号名、租户和原生用户 ID。固定说明使用英文，账号名称保留平台原文。映射来自该成员关联的已核验连接：私有通知订阅、已授权读取的共享通知及工具绑定。暂停通知或禁用工具保留身份对应关系；换号、解绑、订阅退役或身份核验失效后，下一轮提供最新完整映射，空映射也显式替换旧内容。账号列表未变化时不重复提供；模型执行失败后下一轮重新提供。此过程只读取本地状态，不额外查询平台，也不改变通知正文、消费或操作授权。

飞书复用下面的 Inbox、稳定引用及跟进入口。读取已投递正文、建立稳定引用和跟进记录使用采集时保存的消息／会话／根消息／话题原生身份，不要求成员绑定 `lark`，也不再次查询飞书。来源返回 `evidence_source=notification`，表示依据通知快照建立关联，不表示已核实当前远端内容或获得读取权限；回复缺少根消息时保留 `partial`，不从正文或父消息猜测归组。

需要最新内容或额外前后文时，成员才需独立绑定 `lark` 读取能力，再运行 `teamx tools run ENTRY read --object ref_... --target ref_...` 重读原消息（ENTRY 为原账号已绑定的准确工具入口，未知时从 `tools list` 取得），或加 `--scope context` 读取前后各 5 分钟、每页最多 25 条的上下文；每次仍核对当前账号、连接、成员和目标。返回 `next` 时，用 `--cursor NEXT` 并保留同一 ENTRY、object、target 和 scope 续页；不完整但没有 `next` 表示截断或失败，不能反复请求同一页。附件保持未读取，此读取不授予飞书写权限。旧根 `teamx lark read` 已移除。

已启用成员的 Room／Inbox 输入共用回合队列、Session 和预算，每回合固定最多 25 条通知。暂停或预算耗尽仍可接收，不启动模型。读取确认表示输入已交付，与业务完成、评论成功和 Todo 完成分别记录。

```sh
"$TEAMX_CLI" inbox read --limit 25
"$TEAMX_CLI" matters list --limit 25
"$TEAMX_CLI" matters list --object REF --cursor CURSOR
"$TEAMX_CLI" matters read --object REF --unit UNIT --turn CURRENT_TURN
"$TEAMX_CLI" matters sources --object REF --after SEQ --limit 25
"$TEAMX_CLI" matters source --seq SEQ --source SRC
"$TEAMX_CLI" matters --help
"$TEAMX_CLI" matters read --help
```

`inbox read` 返回通知业务视图、系统解析的来源／目标引用和去重对象摘要；可靠保存关联后才输出，完整输出后才确认。`--peek` 不确认消费。相同对象复用一个对象单元，发现讨论不批量建立待办；确需独立处理时才用 `matters ensure --seq SEQ --target REF --turn TURN` 从已核实原生讨论建立子单元。引用由系统生成，不接受语义事项 ID。旧 enrich/relate、拆分归并和手工身份报告入口已移除。

人类 Inbox 预览与 Agent `inbox read` 共用相同的 `entries[]` 通知结构。`item` 提供平台、渠道、消息时间、正文、发送者、会话、接收账号、结构化 `mentions`、附件引用，以及截断／变更状态；`source` 提供稳定引用、来源版本及解析状态／原因。原生身份保留 namespace，来源会话租户与接收账号租户分别保存。`reply_to/root_id/thread_id` 是原始来源关系，工具仍以已核实的 object／target 引用为准。订阅、路由、投递／去重键与存储版本不进入默认通知视图。页面仅将同一数据渲染为标签、姓名和中文详情，不再解析文字头或输出整包来源 JSON。

新通知在平台适配器生成时保存有界的结构化内容快照，原始 `notification.Item` 继续承担投递与来源证据职责；快照不改变旧投递回执的去重身份。历史通知没有完整快照时返回 `structured=false`，保留原文或已知服务端信封信息，缺失的提及等身份不从用户正文猜测。`truncated`／`metadata_truncated` 明确表示正文／元数据不完整，附件引用的 `not_read` 不是图片已理解。正文截断以 `truncated` 为程序判断依据，同时在正文保留一次“正文已截断，内容可能不完整”。GitLab／Gmail 沿用已有提示；飞书结构化快照生成时预留提示空间，原始保存通知的重读提示继续保留。旧快照或二次预算裁剪仅有标记时，公共读取投影补齐文字，已有提示保持原样；人类预览与 Agent 正式读取共用此投影，不改写旧存储或投递摘要，不从省略号推断截断。Inbox 不在正文外及来源详情重复截断文案，元数据不完整提示也归入正文区域。正文下方统一展示有可靠 URL 的原文链接：Gmail 打开原邮件，GitLab 打开原内容（只有项目 URL 时明确打开项目）；项目／MR 上下文与飞书群名保留在标题旁。飞书当前通知没有原消息 URL 时不构造跳转入口。人类预览只读取已保存的解析结果，尚未解析时为 `not_checked`，不触发远程查询或消费；Agent 的固定批次、分页和完整输出后确认流程照旧。

Agent 的 `matters read`／`inbox read` 将绑定的 `room_id`、`room_instance`、`agent_id`、`membership_id` 在顶层保留一次，省略 `unit`／`target` 或每条 Inbox entry 的重复身份及存储 schema `version`。完整问答／指令关系与全部动作业务记录保留；重复的内部快照通过 Agent --detail 入口补读，纯访问准入数据不对 Agent 披露，原生定位仍可从 source 读取。CLI 输出省略 `batch.receipt`，Agent 的 `read --json` 省略 `read_receipt`／`expires_at` 和内部 Room 存储 revision；分页水位与完整性字段保留。内部 HTTP 仍向 CLI 提供收据，输出成功后才确认；确认失败错误保留 receipt 和 turn／through，表示消费未确认或不确定。除共用通知视图的 Inbox 预览外，其他 human 管理读取保持原结构。

GitLab Events／Todos 的采集和投递由通知源连接通过内置 API 完成，不依赖 `teamx-gitlab`、glab 或接收成员的工具绑定。GitLab 建立跟进引用时仍需远端解析：系统通过当前成员已启用并选择的 GitLab 绑定直接读取 API，不自动借用订阅或其他成员账号。来源原生对象身份与讨论映射分层：对象已核实但讨论无权限、分页未完成或缺少映射时显示 `partial`，可使用对象引用，不能据此回复讨论。安全原因保留失败步骤与 HTTP 状态，并区分权限、账号不符、原生身份冲突、响应无效及分页不完整。解析和两类 MR 动作均已内部化，不需要工具二进制或 Workspace。按引用执行仍使用当前成员绑定，核验账号、项目、MR 和原生线程；受限写入每次只发送一次，讨论失败不降级。Room 保留授权、意图和回执，取消后仍保存原账号的已知写入结果，未知结果继续阻止另建请求补发。

普通重读、刷新和重启继续复用保存结果。失败来源可在当前有效 Agent 回合显式执行 `matters resolve --seq SEQ --source SOURCE_REF --turn TURN` 重新解析（准确参数见 `matters resolve --help`）；保留原 seq、source_ref、投递和 Inbox 消费状态，不重新投递、不重复建项。再次失败通过 `LastAttempt` 保留历史已核实身份。当前索引使用 v3，跟进记录使用 followups schema。

飞书的 `matters resolve` 同样只从原始已保存通知重建关联，可用于恢复旧的 `binding_unavailable` 来源，不需要成员读取绑定，不触发远端查询。已确认消费的通知也可在有效回合逐条恢复；查看或刷新不会批量重解析。需要确认远端最新状态时使用 `tools run ENTRY read`。

真实来源核验和原目录恢复应分别确认，隔离副本的通过结果不代表日常目录已经恢复。重新解析须在有效 Agent 回合中执行，不能手改快照绕过准入。Issues REST 返回 Work Item 网页路径不会改变原生对象身份；独立评论也不会因此变成讨论回复目标。

失败来源在消费后仍出现在活跃列表，使用只读 `source_ref`；按需 `matters resolve --seq SEQ --source SRC --turn TURN` 显式重新解析。普通读取、恢复和新回合不自动轮询。目标已核实而后续查询失败时保留身份和失败原因，不能把部分／权限失败当成不存在。原生正文仍通过已配置工具按需读取，尚未登记通用 ReadTarget 正文分页。

`matters list` 默认返回活跃摘要，可用 `--include-completed` 读历史。每页最多 25 项／128 KiB，来源有独立分页；对象计数由对象及讨论单元派生。列表可选增补 `object_label`（带命名空间的已核实原生别名，如 `MergeRequest gitlab:rest:iid:42`）和 `object_url`（已核实对象 URL）；从保存的解析证据读取，不增加远端查询，不从来源 URL 猜测。原 `target_label`、稳定引用和所有定位字段保留；对象 URL 不表示讨论回复目标，缺少别名或 URL 时分别省略，不把 REST ID 当 IID。详情返回 `unit`（unit_version、状态、进展、问答、单次指令和全部动作）、规范 `target`，及按目标层级／原生类型过滤的 `registered_actions`（输入和重试合同）；实际绑定与权限仍在执行时核验。超限明确分页或拒绝，不裁剪未完成条件。Session 轮换后用相同入口恢复，权威记录不依赖私有上下文。

更新使用 `matters update --change JSON`：

```json
{"object_ref":"ref_…","unit_ref":"unit_…","unit_version":1,"turn_number":1,"status":"waiting_followup","summary":"已回复用法问题","next":"等待对方确认","evidence":"准确动作回执及远端结果"}
```

`matters update/notify/reply/instruct/instruction-status` 和 `policy update` 也支持 `--change-file PATH`；`actions execute` 支持 `--request-file PATH`。文件内容就是原内联参数的 JSON，不增加 HTTP envelope。`-` 表示 stdin，与对应的内联参数互斥（即使显式传入空字符串）；文件读取或 JSON 解析失败不会发送请求。三种输入沿用相同 JSON 解码、服务端请求体及业务字段大小限制，不增加动作重试。

```sh
"$TEAMX_CLI" matters update --change-file progress.json
"$TEAMX_CLI" actions execute --request-file action.json
"$TEAMX_CLI" matters update --change-file - <<'JSON'
{"object_ref":"ref_…","unit_ref":"unit_…","unit_version":1,"turn_number":1,"status":"in_progress","summary":"核实含引号的正文：\"准确内容\"\n下一行"}
JSON
```

示例引用和版本须替换为当前已核实值。引号包围的 heredoc 分隔符保留正文中的 `$`、反引号和反斜杠；stdin 仍须提供合法 JSON（字符串换行写为 `\n`）。

Agent 单元与摘要统一返回 unit_ref／unit_version（未解析摘要返回 source_ref／source_version）。跟进写操作返回 unit_ref、unit_version、status、changed、reused、requires_read 回执；changed 包含本次实际进展／问题答复／指令／动作变化，requires_read=true 时必须重读完整业务视图，不能把旧快照直接换版本继续判断。状态为 pending、in_progress、waiting_user、waiting_followup、completed、archived、unknown；等待和未知必须有下一步，完成必须有证据。未答问题、有效待落实指令或未知动作阻止办结。

`inbox read` 每条 entries[].source 直接带来源引用、解析结论与对象／目标引用，不再输出独立 sources 数组；各事件的正文、作者、归属、时间与序号分别保留。`matters read` 默认保留完整问答、撤销／落实指令及全部动作的准确目标、账号、正文、时间和结果，包括已完成和未知动作。重复执行快照由同参数加 `--detail` 补读；details 标明未包含的内容。source_page 是独立分页，沿 next_after 用 `matters sources` 续读直到 complete，再用 `matters source --seq SEQ --source SRC` 读取完整核实原生定位／别名、消息映射、账号和失败原因。内部访问准入快照不对 Agent 披露，原生值未知时不猜测。

## Room 问答与规则

### 已保存通知的历史回查

History MCP 复用通知的原生归组、保存正文、来源证据和材料适配。`history_list` 包含仍有可见保留记录的私有／共享流，`history_read` 可直接复用 Inbox 或恢复材料里的 `stream_ref`，即使通知已消费、已合法跳过或没有事项关联。目录不查询正文或事项，历史读取也不补采远端讨论、不新建来源关联。首次请求和 cursor 续页示例见 [Inbox 手册](../inbox.zh.md#回看保留历史与-session-恢复)。

本地正文阅读无需启用平台工具或 Workspace；需要远端下载图片时，仍核验当前成员自己的账号和绑定，不能借用采集账号。共享正文继续核验当前有效 Grant 与冻结接收集合，撤权后缓存及旧 cursor 都不再供给。图片成功返回实际 MCP image 块；预算、权限或远端失败逐张给出原因。History 不替代 `matters read` 的已有问答、进度及动作回执，也不把旧通知升级为当前授权。

### 问答与规则写入

规则覆盖且事实充分时直接办理，缺少关键决定时先完成独立工作，再用 `matters notify --change JSON` 保存准确单元、原生 message_refs、问题 text 和 proposed `{operation,body 或 constraints}`。问题保存后才公开发送，正文 @ 当前 Room 操作者；回执 question 表示已保存，publication=published 与 send_receipt 表示公开发送已确认；unconfirmed 表示未确认发送，published_link_pending 表示发送确认但本地关联待恢复，均沿用原问题与 ID 核对同一问题和 Room 回执，不重复提问。

用户正常回复即可。`matters read` 自动关联真实 human 的显式 reply_to；无引用但上下文明确时用 `matters reply --change JSON` 提交准确 question_ref、source_seq 和 basis，服务端复制真实原文。歧义只澄清关联，不默认使用最后一个问题。即时动作可直接引用答复，跨回合才用 `matters instruct` 保存准确单次指令，`instruction-status` 使用 instruction_ref／instruction_version 记录落实或真实用户撤销。一次答复不成为长期许可，也无需到 UI 再填写决定。

`policy read` 恢复缺失的有效规则正文；运行时每回合供给 policy_token、revision 和 current_turn，完整 effective 出现时替换旧集合（包括空集合），未出现时沿用该 token 正文。

`policy update --change JSON` 接受 `{type,id,version,source_seq,turn_number,basis,body?,proposal_seq?}`：

- `save`：保存明确长期 human 指令，建立／修改生效的长期规则；完整 body 为 `{text,expires_at?}`。
- `suggest`：同样提交完整 body，习惯推测只保存未生效建议；按需 `policy publish --id ID --version VERSION --turn TURN` 公开准确建议。
- `confirm`：只提交准确已保存版本、proposal_seq 和真实 human 答复，不接受 body；服务端恢复原建议，不能顺带修改正文或有效期。本次任务的同意不能激活长期规则。
- `revoke`：只提交准确已保存版本和新的真实 human 来源，不接受 body／proposal_seq；服务端保留原正文与有效期。

revision 仅是服务端存储／读取信息，规则写入不接受该字段（包括 0／null）。version 是准确规则记录的观察版本（新记录为 0，可省略）；其他规则的修改不会使其失效，同规则变化必须重新核对，不能自动刷新版本提交。turn_number 使用 current_turn。所有长期要求统一保存，适用情况、表达习惯、负责人知识、处理要求、授权和例外都写在自然语言 text 中；不再提交 kind、scope、scope_from 或 actions／conditions／exceptions，包含 null 的旧字段也会拒绝。Agent 不提交 source_text，服务端读取真实消息与作者；basis 单独保留 Agent 的理解，不能把推测写成用户原话。完整字段见 `policy update --help`。

例如“AgenticHub 产品负责人是 huayi”和“AgenticHub 的这类报错，优先建议找 hongwei 和 luojun”可以同时保存：问产品负责人时回答 huayi，问此类报错找谁时建议 hongwei 和 luojun。负责人知识、回复风格或“优先找谁”本身不能确定允许外发消息。明确的持续回复授权且条件满足时直接办理；涉及交付时间等例外则先询问。Agent 对照当前任务和所有有效限制判断，不自行增加项目限制，也不把没有项目限制当成任意平台／账号／对象上的许可。冲突无法消解或歧义影响本次目标、权限、结果时，仅暂停受影响操作；独立工作和明确规则仍可先保存。

“有效”只表示规则进入 Agent 上下文，具体操作取决于正文含义和可用能力。authority.type=rule 的 reason 应解释哪项正文允许本次操作、前提和例外为何满足；服务端核对规则归属、版本、生效状态、有效期和 token，保存准确快照及解释，并核验实际绑定、账号与准确目标。程序不再保证动作符合自然语言业务适用范围或授权，工具启用、可访问目标也不代表业务授权。

正常维护使用 Room 对话，无需在 UI 再确认同一要求。明确“记住”“以后”的持续意图可直接保存、纠正或撤销；推测习惯仅为建议，一次性任务和同意不自动成为长期规则。保存回执成功后才报告已记住；修改／撤销刷新 token，保存未知先恢复核对。规则只属于当前 Room／Membership；保存不启动监听、轮询或调度。

```sh
"$TEAMX_CLI" policy update --change-file - <<'JSON'
{"type":"save","id":"agentichub-error-routing","revision":0,"source_seq":8,"turn_number":1,"basis":"用户明确要求长期记住，上下文指向 AgenticHub 报错处理约定","body":{"text":"AgenticHub 的这类报错，优先建议找 hongwei 和 luojun。"}}
JSON
```

示例序号、版本、回合和 ID 须替换为实际观察值。管理页保留正文、可选有效期、状态、来源与修订、编辑和撤销，无类型和平台范围表单。

`policy.json` 文件版本保持为 1，不兼容旧数据。启用前由用户停止旧进程，清理旧 policy、嵌入旧规则快照的事项／动作数据及旧 Session 上下文，再从干净数据启动；实现不会自动删除运行数据。

Agent `policy update` 在原 effective、revision、current_turn、policy_token 外增补 `record`：实际持久保存的准确 ID、version、status、text、有效期和真实来源，包括 suggested/revoked。默认投影将相同 human 原文保留一次，另存 Agent 解释、reply_to／时间和建议确认关系；完整历史证据可通过 `policy read --id ID --detail` 补读。有效视图始终完整替换，包括空集合；本版更新回执也保留完整 effective，避免依赖调用端缓存。新建议可直接用 `record.id`／`record.version` 调用 publish，无需额外读取；重复请求返回原请求保存的记录，同时返回当前策略上下文，因此 record 可能不是当前版本，也不代表仍生效。保存失败或结果未知不返回成功记录；当前非生效版本仍可用 `policy read --id ID` 恢复。管理读取保留原结构，管理更新在原视图上增加准确 record 和 policy_token；Agent 回合供给、read、update 和 policy_changed 使用同一有效规则投影，token 仍按内部权威正文计算。

`matters --help`、`policy --help` 等入口提供命令目录，各子命令用 `--help` 查看用途、参数、返回重点、示例与约束。错误保留原 code／HTTP 状态，增加安全 message，可附 field、expected_version、actual_version 和 hint；版本冲突须重读并重新判断，不会自动替换版本或重试写入。

成员「长期规则」视图默认展示规则正文与状态，支持查看、修改和撤销。Agent 用于持续办理的「跟进记录」默认收起，展开才读取，核查时再逐条查看处理进展、相关通知和动作回执；原始通知和技术信息继续按需展开。待处理表示 Agent 尚未办结，需要用户答复的问题明确标注「待你答复」。Room 消息支持就地回复；UI 不作为正常办理的前置批准步骤，查看记录不会启动 Agent、确认消费或重新解析来源。

## 按引用执行

```json
{"object_ref":"ref_…","unit_ref":"unit_…","unit_version":3,"turn_number":1,"id":"stable-attempt-1","policy_token":"current-token","authority":{"type":"human_reply","room_seq":42,"question_ref":"question_…","reason":"该真实答复覆盖本次准确动作"},"operation":"discussion.reply","input":{"body":"准确回复正文"}}
```

使用一次 `actions execute --request JSON`。authority 类型三选一：`rule {type,id,version,reason}`、`instruction {type,id,version,reason,constraints?}`、`human_reply {type,room_seq,reason,question_ref?,message_refs?,constraints?}`。target_ref 由已校验的单元唯一恢复，execute 不再接受该字段；对象／讨论层级和账号仍严格校验。服务端恢复目标和账号，核对问题／消息范围、当前 token、工具绑定与实际能力，先保存意图再调用适配器。不接受 Agent 提交原生项目／MR／讨论 ID。

目前登记 MR `object.comment`（普通评论）和 `discussion.reply`（已核实讨论），复用 Inbox 来源建立的跟进；无来源任务不伪造通知序号。讨论回复不降级普通评论。普通评论暂时故障最多两次服务端尝试，讨论回复一次；响应丢失可能重复。回执保存实际目标／账号、结果原生 ID、attempts 和 possible_duplicate。policy_changed 返回完整有效视图，需要重新判断，不能只替换 token。

同 ID／内容读取已有回执；unknown 不因换 ID、回合、Session 或重启而自动补发。只读核实远端并报告，无关工作可以继续，依赖未知结果的业务不能办结。重要结果使用稳定 ID 的 send 公开并将依据写入单元，常规结果保留私有。未适配能力继续按真实授权使用 tools run，不继承评论重试策略。

## schema 切换

业务只读写 `agents/<membership>/followups/`。旧 main 事项、语义关系图、独立决定和旧动作模型及其读取／消费分支已删除；不扫描、迁移或接续旧记录。目录索引仅支持 v3，不接受旧归属／激活字段。请使用新数据目录并重新创建 Room；旧目录由用户自行处置，服务不自动删除。当前 schema 缺失、未知版本、身份冲突及保存结果未知仍明确拒绝，不能通过补建空记录掩盖损坏。

## 公共运行与可靠投递

[notification.Manager](../../internal/platform/notification/manager.go) 管理任务、加载、原子保存与投递，[Source / State / Runner](../../internal/platform/notification/source.go)提供来源 codec、具体进度与单步查询。来源状态保存在：

```text
<room>/notifications/<provider>.<channel>.<subscription_id>.json
```

公共 envelope 是 `{provider, channel, schema, state}`。启动严格核对 schema、文件名、房间与订阅身份，缺失文件不默认开启；旧通知路径和原格式不再兼容。查询资源独立于成员目录，由服务拥有。

```mermaid
flowchart LR
  Q[单页平台查询] --> S[观察记录 + 收件箱 + 分页检查点原子保存]
  S --> I[指定 Membership 的 Inbox 条目与回执持久提交]
  I --> A[确认并移出来源待投递缓冲]
```

远端页处理成功必须先保存，再推进下一页或缓存。成员 Inbox 提交后、来源确认前崩溃时，稳定投递 ID 与成员回执用于重试去重。接收目标由房间实例、Agent 和 Membership 固定。运行实例暂不可接收时，来源保留积压，待目标可用后重试。

公共来源键是 provider + channel + subscription ID；来源 item key 按不透明字符串处理。通知保存对象、操作者、变化、原因和来源链接。人类可从 Inbox 条目的「来源详情」打开准确的订阅设置；同一外部账号的其他成员订阅有独立身份。旧会话直投配置和积压不参与恢复，也不自动分配给成员。

## Events：快查与完整窗口

最新页固定读取 20 条，整页检查，不因遇到已知 ID 或最大 ID 提前结束；去重键是实例 + 项目数字 ID + 事件 ID。未支持类型保留身份和跳过原因，不虚构分支、对象或 SHA。

启动、重连、实例打开和定时检查会触发完整补查。窗口从水位向前重叠 5 分钟且不早于基线，终点固定；Go 适配向外扩展 UTC 日期后按精确 `[start,end)` 本地过滤。只有最后一页提交成功才能推进完整水位。offset 页码不是稳定游标，失败、重启或长时间挂起后从第一页重扫；不能只看最新页证明追平。

ETag 仅用于已验证支持条件请求的快速页，缓存与页面同次落盘，首次任务检查使用无条件请求；`304` 不推进完整水位，也不取消补查。没有 ETag 时继续普通查询。

算法见 [events_poll.go](../../internal/platform/gitlab/events_poll.go)、[events.go](../../internal/platform/gitlab/events.go)。重叠窗口只能覆盖有限延迟，不保证任意迟到活动或固定投递时延。水位落后超过 24 小时标记 `retention_unverified`，并非推断平台的真实保留期限。

## Todos：个人身份与双状态扫描

连接身份绑定实际解析凭据、generation、credential version 和私有指纹，用户名不能代替稳定 user ID。普通轮询只读取 pending 和 done 各自的第一页，每页 20 项，按接收起点与已观察记录过滤；只更新 `last_check`，不把首页检查视为完整追平。每 5 分钟触发完整补扫，分别从第一页遍历 pending 和 done，每页最多 100 项，两种状态全部完成才更新 `last_full`。REST API 没有时间过滤，完整补扫仍需遍历账号全部待办；不能将待办 ID 当游标，也不能按创建时间或已知 ID 提前结束。首页之外的待办由补扫发现，不承诺按普通检查间隔全部送达。

重启、显式同步、请求失败和长时间挂起会重新扫描，保留已有观察与收件箱。待办去重键为实例 + 接收 user ID + todo ID，同一条 pending → done → pending 仍只投递一次；同对象的 Events 与 Todos 保留独立回执，分别按自己的路由投递。

片段预算耗尽保留检查点并标记 `scan_incomplete`，不假报完整成功。不可用对象、未知类型和过滤项保留跳过原因；修改过滤不回放已观察项。实现见 [todos_poll.go](../../internal/platform/gitlab/todos_poll.go)、[todos_state.go](../../internal/platform/gitlab/todos_state.go)。

## 退避、容量与身份变更

每订阅串行查询，网络期间不占目录锁。每次请求及结果提交前重新检查房间、订阅版本、连接和范围，丢弃迟到结果。默认扫描片段为 20 页、16 MiB、30 秒；每订阅最多 100000 观察记录、10000 待投递项、64 MiB 快照，达到上限暂停，不驱逐去重记录或静默丢页。

故障指数退避并遵守服务端等待下限；手动同步、开关和重启不能绕过 Retry-After。401/403 暂停后需显式操作恢复。同账号换凭据需结清旧查询并重新核验；换连接/实例/账号，以及 Events 换项目时，退役旧订阅并建立新 ID 和基线，旧收件箱不转移到新身份。

停用先持久保存新版本，再取消并等待查询。关闭、删房和服务退出均需结清任务，超时保留所有权，迟到结果不得重新创建房间。工具停用不关闭通知，通知停用不撤销工具。

## 接口与验证

通知管理仍使用 `GET /v1/platform/notifications`、`POST /v1/platform/notifications/configure`、`/sync`。human Inbox 预览使用 `/v1/member/inbox`，固定快照，不消费、不触发模型。

业务接口沿用完整 ServiceInfo／Caller；Agent 仅访问自身 Membership，human 管理读取显式选择 agent_id／membership_id：

| 路径（POST） | 请求及结果 |
| --- | --- |
| `/v1/inbox/read`、`/confirm` | 原始事件＋来源／去重摘要；确认携带 turn_number／read_receipt |
| `/v1/matters/list`、`/read`、`/sources`、`/source` | followup 包含 object_ref、unit_ref、cursor、include_completed、seq／source_ref；limit／after 在外层。read 返回 unit／target，Agent 读带 turn_number 自动关联回复 |
| `/v1/matters/update`、`/instruction-status` | 分别使用 progress、instruction_status；后者以 instruction_ref／instruction_version 定位，返回业务变化回执 |
| `/v1/matters/resolve`、`/ensure` | followup 指定准确来源或已核实讨论；Agent 当前回合限定 |
| `/v1/matters/notify`、`/reply`、`/instruct` | 分别使用 question、followup_reply、instruction；均携带准确单元合同 |
| `/v1/policy/read`、`/update`、`/publish` | Agent update 的 conversation_policy 使用 type 分支合同；human update 使用 policy 管理合同；publish 使用 followup.id／version 与外层 turn_number |
| `/v1/actions/execute` | action_request 使用引用动作合同，账号、目标与结果由服务端核验 |

旧事项图和 decisions 生产接口已移除。业务响应禁止缓存，所有修改检查成员归属、回合和预期版本。Store 继续原子保存和结果未知写入冻结。定向验证：`go test -race ./internal/room -run '^TestReferenceEntry|^TestReferenceConversation|^TestReferenceAction' -count=1 -timeout=3m`；前端使用 `node --test internal/web/tests/web*_test.mjs`。

当前已有非 GitLab 贯通及新协议的独立真实验收夹具；MR 普通评论曾通过一次已授权写入，真实讨论、DSH 全闭环和实际浏览器仍未通过。旧合同的真实 GitLab／DSH 结果不能代替当前合同验证，也不能用旧命令补发。测试分层及执行要求见[测试说明](../testing.zh.md)。

## 飞书消息读取与展示

本人消息是进展上下文（`context_only`），不会因读取而自动创建待办，也不能通过长期规则对本人消息自动回复；明确的真人指令仍可授权具体回复。Agent 应结合上下文更新已有跟进，提醒前重读相关会话；已回复不等于业务完成，覆盖不完整也不等于尚未回复。飞书来源本身不授予 Room 操作权限。

预览和 Agent 读取时会核对本 Room 当前成员的持久化动作回执，以账号、会话和完整原生消息 ID 匹配「Agent 代发」，不依赖正文或姓名。回执晚于消息时，后续读取可补充代发标记；发送结果未知且没有消息 ID 时只提示存在不确定代发，不推断该条是谁发送。无论回执是否已保存，本人消息都按进展上下文处理。其他 Room 或外部工具代发而本 Room 无回执的消息仍显示为本人消息，不据此宣称由真人手动发送。

新通知与 `tools run ENTRY read` 会将文本、富文本中的 @ 提及展开为姓名和飞书原生 ID；ID 匹配当前读取账号时标注「当前接收账号」，`@所有人` 单独显示。身份来自消息自身的提及信息，无需额外通讯录权限；信息不足时保留「身份未解析」，不会按同名猜测。升级前已保存的通知正文不会自动改写，可以在绑定读取能力后重读原消息。

富文本按飞书原始行组织，同一行中的提及、空格和文字保持行内排列，仅在原始行之间换行。已保存的旧通知没有保留原始行结构，不会按正文猜测并合并历史换行；绑定 `lark` 读取能力后重读原消息可使用新的解析方式。

通知正文及 `tools run ENTRY read` 保留简短的发送者说明：本人显示「姓名（我）」，姓名不可用时显示「我」；他人显示姓名和一份原生 ID，以区分同名用户。本人姓名复用同一连接已验证的账号信息，无需额外通讯录权限；他人姓名通过飞书的[获取用户姓名接口](https://open.feishu.cn/document/server-docs/contact-v3/user/basic_batch)查询，需要 `contact:user.basic_profile:readonly`。查询按原生 ID 去重、每批最多 10 人，每页最多 5 批，合计限时 3 秒；无法取得姓名时保留「飞书用户」和 ID。

为减少 Agent 上下文中的重复信息，正文不重复结构化来源已有的会话 ID、本人 ID，也不展开 `sender_type`、`tenant_key`；完整原始发送者结构仍保存在通知来源中。网页会将身份移至消息标题，完整来源放入默认折叠的「来源详情」；上一版已保存的冗长通知也适用网页精简展示。已有通知正文不会自动改写，Agent 重读原消息时使用精简后的内容。姓名和显示信息不代表 Room 成员身份或操作授权。

助手在有效回合中读取 Inbox，使用通知里已保存的原生身份建立引用和更新跟进；读取已收到的正文和开展跟进无需绑定成员 `lark` 工具，也不会再次查询原消息。来源的 `evidence_source=notification` 表示采集时快照，不代表当前远端状态已核实。需要补充前后文或重读最新内容时，再为成员绑定 `lark` 并使用 `tools run ENTRY read`；该读取仍独立核对当前连接与账号权限。旧的 `binding_unavailable` 来源可在有效回合通过 `matters resolve` 从原通知恢复，不重投递或改变消费状态。
