# P2r.2c.3：原生图片与附件适配

## 开工合同

| 项 | 本批边界 |
| --- | --- |
| 完整入口 | `/v1/platform/attachments` 的聊天／Inbox 预览、Room prompt 材料、正式 Inbox／inputs／history 图片材料及重放检查；Room 本地图片沿既有实现 |
| 旧 → 新 | `notification_images.go` 固定平台解释、`platform_attachments.go` 原生状态断言／下载 → Catalog 所选 `Attachments` 的 Discover／Match／Account／Download；飞书使用原账号 runtime 的 ClientFactory，GitLab 使用原 OAuth lease |
| owner／锁／资源 | Room 保留保存来源匹配、准确成员／账号、Call、OAuth flight／lease、预算、pin、下载后及交付前重查和消费；纯解析／账号检查同步在原门内，网络与实际退出等待在锁外；平台无 Store、manager 或 writer |
| 格式／错误 | 保持 HTTP path、SourceRef、历史 JSON、图片顺序／去重身份和错误语义；手动预览可读保存的普通附件引用，模型仅接受图片语法；缺能力／未知平台拒绝且不转交其他平台 |
| 验收／停止点 | 复用平台原生图片解析、关系核验、下载和 Room 权限／预算／撤权回归；补所选能力真实消费、缺能力、Scion 不适用和架构导入反例。2d、八组合公开产品依赖出口与 P5 不属本批 |

## 实施与验证

日期：2026-12-02；基线为 `b06056f` 加既有工作树（包含 2b／2c.2）。

`Definition.Attachments` 提供纯 Discover／Match、原生订阅账号核验和 Download。Catalog 验证完整合同并复制声明；构造不查询账号、创建客户端或访问凭据。飞书／GitLab 各自装配，Scion 未声明原生附件能力。空选择、未选平台、Scion 和未知 provider 不取得其他平台的附件实现。

Room 先定位已保存的消息／Inbox／history 内容，按来源 provider 查询所选能力，再验证图片引用及读者范围、取得准确账号并注册原 Call。下载在锁外运行，返回后仍重查来源、账号、凭据及执行中的 turn，prompt／正式材料交付前继续复查。原图片预算、去重、pin、正式输入回执和消费 owner 保持。纯发现也经 Store 的所选 Catalog；聊天、Inbox、旧 MCP Inbox、正式 inputs、history 和 Room prompt 共用同一平台解释。

飞书复用已选 ConnectionRuntime 的同一 ClientFactory，删除下载对 Room 临时客户端别名的依赖；该别名仍供尚未迁出的旧聊天选择／UI 消费者使用，本批不扩大其职责。原 Client.Image 继续核验准确账号、消息／会话与 image key 的实时关系、限制文件大小／像素，并在 CLI 实际退出后清理私有临时目录。GitLab 保留原项目／账号匹配、上传引用等价路径和普通预览／模型图片语法的区别；通过原 OAuth Acquire／release 下载，原 lease、凭据更新及关闭结清规则保持。没有第二份客户端、token flight、账号或权限状态。

HTTP path、保存 JSON／SourceRef、图片位置及去重身份保持，无需数据迁移；没有修改前端、Agent 指引、动作上传或用户交互。

## 验证

新增所选能力消费和失败结清测试；清空飞书旧客户端别名后，实际 fixture CLI 仍完成预览和 Agent 材料下载。移除附件能力后拒绝新的下载，已准备的材料也不能通过最终重查。Catalog 覆盖全部八种声明集合的附件有无及 Scion／未知平台不误路由；这只是本能力的装配证据，不替代 2d 的八种公开产品依赖联合出口。新增架构检查保护所有图片材料消费者不再导入三平台原生实现；`go list -deps ./internal/app/platforms` 没有原生平台包。

| 检查 | 结果与边界 |
| --- | --- |
| Catalog／架构定向 | 通过；静态构造、声明隔离、八种附件选择、Scion／未知 provider 拒绝以及消费者导入边界 |
| app／platform／architecture 组件 | 明确跳过下述既有 `TestCapabilityImportBoundaries` 后通过，其余断言保持 |
| 新增所选附件 integration | 通过，9.711 秒；预览、Agent 材料、所选 runtime、缺能力及失败结清 |
| 附件／材料定向 integration | 通过，43.800 秒；预览／模型、账号／turn／版本、预算、取消／撤权、history／正式读取／本地图片与保存夹具回归 |
| 定向 race | 修正夹具后通过，16.946 秒；所选下载、凭据替换等待、晚到结果、订阅替换、飞书取消、提交前撤权和历史账号 |
| 主程序／e2e 编译 | `go build ./cmd/teamx` 及 `go test -tags=e2e ./internal/room -run '^$'` 通过；未执行真实浏览器／平台／模型验收 |

复验命令：

```sh
# 原始命令包含下述已知边界失败；明确排除该用例后的组件结果：
go test ./internal/app/... ./internal/platform/... ./internal/architecture -skip '^TestCapabilityImportBoundaries$' -count=1 -timeout=240s
go test -tags=integration ./internal/room -parallel=2 -run '^(TestSelectedAttachment.*|TestPlatformAttachment.*|TestModelAttachment.*|TestAttachmentSubscriptionReplacementCancelsAndWaits|TestLarkInboxImagePreviewAndModelPrompt|TestLarkImageSourceScopeAndBudgets|TestLarkImageLifecycleCancellation|TestDSHMaterials.*|TestHistoryMaterials.*|TestHistoryMCP.*|TestUnifiedRoomFormalImages.*|TestRoomAttachmentMaterials.*|TestInputMigrationFixturePreservesDeliveryAndRoomFacts)$' -count=1 -timeout=240s
go test -race -tags=integration ./internal/room -parallel=2 -run '^(TestSelectedAttachment.*|TestModelAttachmentCredentialRotationJoinsBeforeReplacement|TestModelAttachmentLateTurnResultAndPreparedEvidenceAreRejected|TestAttachmentSubscriptionReplacementCancelsAndWaits|TestLarkImageLifecycleCancellation|TestDSHMaterialsFinalCheckRejectsRevocationBeforePrompt|TestHistoryMaterialsUseExistingDownloaderAndMemberAccount)$' -count=1 -timeout=180s
go build -o /tmp/teamx-p2r2c3-teamx ./cmd/teamx
go test -tags=e2e ./internal/room -run '^$'
```

较广检查的限制分别记录：

- 原始组件命令中的 `TestCapabilityImportBoundaries` 失败，路径为已有 `lark → larkauth → tool`；引入依赖的是开工前已存在的 `internal/platform/larkauth/tool_grants.go`，本批没有修改该文件或放宽架构断言。明确跳过这一已知边界用例后，`internal/app/...`、`internal/platform/...` 和 `internal/architecture` 全部通过。
- 初轮 Room 选择表达式 `TestLarkImage` 同时纳入受管发送／独立进程恢复。发送用例等待 `upload-ready`、恢复用例等待 `blocked` 超时，整个命令在 240 秒超时；多项附件测试当时尚在等待执行，不能记作通过，也不据此认定故障原因。随后以准确调用族重新验证，未改动发送／恢复实现。
- 新增 GitLab 材料夹具初轮遗漏 `bindPlatformReferences`，只能预览，service 未挂平台下载服务；修正后 integration／race 均通过。第一轮 race 使用修正前已启动编译的夹具，结果同样失败，不记为通过；修正后的通过结果见表。生产代码不为测试增加默认平台回退。

## 停止点

P2r.2c.3 的飞书／GitLab 适用链已实施并通过上述定向验证，Scion 原生附件能力不适用；2d、八种公开产品入口依赖联合出口和 P5 仍待后续。本批不声明全仓测试全绿或真实平台／模型／浏览器验收；未部署、迁移日常数据或执行远端业务写入。
