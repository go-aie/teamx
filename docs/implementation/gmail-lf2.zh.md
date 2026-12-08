# Gmail 通知过滤与保存 LF2

日期：2026-12-08。范围为 [Gmail 方案第 12 节](../GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md#12-通知标签过滤lf1lf2lf3alf3b-已实施)的 LF2：原生标签过滤、正常 HTTP／成员 CLI 保存、版本保护及旧保存树的离线转换。本批不包含界面；后续设置入口见 [LF3a 记录](gmail-lf3a.zh.md)，后续对话标签卡片见 [LF3b 记录](gmail-lf3b.zh.md)。

## 配置与采集

`Config.version=2`，固定 `label:"INBOX"`，增加 `label_filter.include_any`／`exclude_any`。包含任一、排除任一；空包含列表没有额外限制；同时命中排除标签时跳过。已读邮件同样可接收；不扩大到归档邮件，不按 thread 的其他邮件标签判断。

两组各最多 100 个 ID，每个最多 256 UTF-8 字节，拒绝空白、控制字符、重叠与固定范围系统标签；排序、去重、复制后使用。自定义 ID 不依赖 `Label_数字` 等格式。保存不联网验证标签存在性，名称不参与匹配；失效包含 ID 不会退化为全部接收，失效排除 ID 可能停止排除。

原 HTTP `POST /v1/platform/notifications/configure` 和成员命令完整配置模式共用原 writer：

```text
teamx platforms member notifications --platform-id ID --platform-version V \
  --notification-version OBSERVED --operation-id OPAQUE --source-seq HUMAN_SEQ \
  --notification-channel messages --notification-config JSON
```

先观察原成员配置。更新时复制当前完整配置及固定 `backfill_start`，仅修改所需字段，并携带原订阅观察版本。没有订阅时才使用首次起点规则。开启／暂停的短命令保持原过滤器；周期修改、同账号重新授权和原接入接续保持现有配置。规范化后的相同成员配置产生 `preserved` 回执，不另起订阅或改变版本。

v1 请求保留原无过滤合同；已有非空过滤器时拒绝完整 v1 覆盖。v2 完整请求省略或清空过滤器表示明确清空。历史 v1 配置结果回执保持原 JSON 形状；读取、重开和查询回执不会增加清空过滤的字段，也不会回放该配置。

回补、history、恢复和超大正文 metadata 回退复用同一 matcher。扫描候选晚于固定 `Scan.Until` 时先交给后续 history，不写 observed 或过滤计数。合法空／省略／null 标签按 `outside_inbox` 推进；类型错误／损坏数据保留候选并报告 `invalid_response`。满足原收件箱／起点／保留边界后，新增规则不匹配才记 `label_filtered`；API 诊断的 `Skipped.label_filtered` 是跨规则累计数。

observation、计数、pending 和 `Page.Done` 在原提交中一起保存。失败不推进候选；全页过滤仍可推进分页和 history 锚点。已接收、已跳过和 pending 均保留；未完成候选按新规则判断，在途旧版本读不能提交。邮件 key、thread 分组、原 DeliveryID 和确认去重不变。

## 格式影响与升级接点

| 持久内容 | 本次处理 |
| --- | --- |
| Gmail Source envelope／native State | schema 1 → 2；内嵌 Config 1 → 2，过滤器为空 |
| 已完成或待结清的成员配置／结果、onboarding 原生载荷 | 保留其 v1 解码及原 JSON 形状，不改写历史结果；最终配置仍受原订阅版本和 v1 覆盖保护 |
| 未完成 onboarding | 沿原升级预检拒绝，要求先用匹配版本完成或取消 |
| `gmail.notification` 保存输入 codec | 仍为 schema 1，内容与投递身份未改 |
| 平台 registry／OAuth／其他平台 Source | 不改格式，不重新授权 |
| 既有 complete／未完成升级日志 | 保留原 owner／恢复合同，不替换为 Gmail 日志 |

`internal/platform/gmail/notification_upgrade.go` 是严格、无 I/O 的旧 State converter。旧配置额外字段、损坏状态及不属于旧格式的过滤 observation 均拒绝；保留原订阅 ID／版本、账号绑定、起点、DedupFloor、扫描、页游标、Observed、Skipped、pending 和 DeliveryID。正常 Source Decode 只接纳 schema 2，runner 不承担迁移。

核验发现原 journal 选取偏向 Lark Range。窄适配为 `NotificationUpgrade.SourceOnly`：所选 Gmail 贡献沿现有 `Journal` 声明 `gmail.notifications-upgrade.json`，转换范围限定为自身 Source。Room 不解释 Gmail 标签或导入 Gmail 原生实现。

原 `teamx notifications upgrade --rooms-dir ROOT` 继续持有目录锁；任何写入前验证全树、所需能力和未完成事务。来源事务只筛选写入集，不跳过其他平台校验。原 `member-notifications-upgrade.json`、`lark-search-upgrade.json` 及历史 Lark 日志继续归原事务；Gmail 日志不登记其他平台文件。

复用私有 `.v1.bak`、原提交 writer、未知提交锁存和重启恢复。启动发现 `.notifications-upgrade.json` 未完成时阻断，即使该程序未选择 Gmail；恢复必须恢复对应来源能力。中断恢复重新核对 preimage／candidate、完整树和冻结转换结果。没有新数据库、writer、后台迁移或全局 v2 升级日志。

## 验证与范围

组件覆盖 OR／排除优先、系统限制、大小上限、规范化／深复制／时间语义、v1 覆盖保护及 v2 清空。采集夹具覆盖扫描、history、恢复、metadata 回退、同 thread 不同标签、重复候选、提交失败、全页过滤、空标签、非法响应及扫描晚到邮件。

Room 集成沿正常人类 HTTP 创建带过滤订阅；成员 CLI 修改、重复回执和无变化保存；旧 HTTP／成员 v1 覆盖拒绝、暂停保留、周期修改、同账号恢复和重开；慢详情读与规则变更并发后旧结果被围栏拒绝，新版本保留候选重新判定。历史 v1 成员结果保持原内容并能重开读取。

离线夹具从真实配置 owner／runner 产生的保存树构造前一格式，包含未完成扫描或 history 分页、两种 observation 及 pending。先在成员 Inbox 持久接收而丢弃来源确认，升级后重复投递仍只收件一次。覆盖 Gmail-only、Gmail＋Lark、原完成日志、缺失 Gmail converter／其他平台能力、其他平台损坏或已有完成日志冲突时预检零写入，以及日志发布、备份、源替换、完成标记各阶段的中断恢复。既有 GitLab／Lark 升级与恢复测试同时回归。

实际检查入口：

```sh
go test ./internal/platform/gmail ./internal/app/builtinplatforms/gmail \
  ./internal/app/platforms ./internal/app/extensions ./internal/architecture \
  ./builtin/platforms/... ./internal/delivery
go test -race -tags=integration ./internal/room \
  -run 'Gmail|AccountQuery|MemberNotification.*Upgrade|Selected.*NotificationUpgrade|NotificationsUpgrade|LarkSearchUpgrade' \
  -count=1 -timeout=5m
go vet ./internal/platform/gmail ./internal/app/builtinplatforms/gmail \
  ./internal/app/platforms ./internal/room
go build -o .local/acceptance/gmail-lf2-20261208/teamx ./cmd/teamx
node --test internal/web/tests/web_gmail_notifications_test.mjs \
  internal/web/tests/web_notification_extension_test.mjs \
  internal/web/tests/web_member_notifications_test.mjs
```

原前端完整配置通过结构复制保留服务端过滤字段，新增回归确认周期和暂停不清除 CLI 保存的过滤器。本批没有新增设置控件或资源；所选组合、架构边界及开发程序构建通过，未重复全套归档交付矩阵。

没有停止、升级或重启当前日常服务，也没有读取真实邮件、发送测试邮件或修改 Google 标签。真实目录证据沿用 LF1；有限真实匹配／不匹配样本、自然新来信 history 到成员 Inbox 及真实账号过滤后重启尚未验收，不补记原 G2 的真实增量门槛。浏览器标签编辑、真实对话卡片、模型接续、多账号和 Linux 多用户仍属后续范围。
