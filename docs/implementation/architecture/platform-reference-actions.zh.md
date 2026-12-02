# P2r.2c.2：平台引用、动作与 Workspace 适配

## 开工合同

| 项 | 本批边界 |
| --- | --- |
| 完整入口 | `actions resolve/execute`、Followup 来源解析／执行、飞书成员工具授权与 self evidence；Workspace apply／ensure／私有 Git helper；HTTP、CLI 与 Agent 共用原入口 |
| 旧 → 新 | Room 固定 reference maps、原生 action client／图片上传和 Workspace 准备 → Catalog 所选 ReferenceApplication／WorkspaceApplication；平台声明原生规则，Room 只提供准确账号及受限读、lease、图片、文件 writer 和执行回调 |
| owner／资源 | Room 保留 member／binding／account admission、Call、OAuth flight／lease、最终 dispatch、动作账本、图片发布／pin 和 Workspace writer；适配持有一个已准入操作，网络和物理退出等待均在锁外；写后保留已知结果，unknown 不重放 |
| 格式／错误 | 不改变 CLI／HTTP／Agent 或磁盘 schema；严格 input 校验及原生错误在平台适配解释；缺所选能力拒绝，不能回退默认全集或另一平台 |
| 验收／停止点 | 飞书文字／图文／self／grants，GitLab Issue／MR／discussion／图片，GitLab／Scion Workspace 与取消／撤权；补所选适配消费和缺能力反例。Scion 没有 ReferenceCapabilities，明确拒绝。下载与原生附件属 2c.3，离线 codec 与八组合联合出口属 2d |

## 实施与验证

本批实现如下，验证结果见后文。

日期：2026-12-02；基线为 `b06056f` 加既有工作树（包含 2b）。

`Definition.ReferenceApplication` 声明 native access、输入／locator 校验、来源解析、动作绑定、可选 grants／self evidence／Inbox 分类。注册只遍历所选声明；静态 Catalog 不启动进程、不读取凭据。飞书使用已选账号运行实例的同一个 ClientFactory；GitLab 经原 OAuth lease 获取单次凭据，API、评论／讨论及上传协议归本平台。Scion 未声明 ReferenceCapabilities 或 ReferenceApplication，解析／动作准确拒绝。

Room 的公共 reference host 固定成员、账号及 receiver，保存原 ActionAuthorization revision，保持原 Call 和锁外准备／锁内最终重查。取消后仍等待实际 native 调用返回，准备失败也释放原 Call。平台不能写 binding／grant、动作账本或 Workspace；原 ActionSession、ImageLease、dispatch check、幂等、unknown 及晚到结果协议保持。GitLab 写后不因 lease 版本变化抹掉已知结果；图片请求保持同一绝对 deadline。飞书 permission 与 grants 的纯值／规则复用 `larkauth`，配置 writer、冻结回执和能力观察的唯一 owner 保持。

飞书通知来源的本地解析／保存证据验证归本平台；Store 经所选 ReferenceCapabilities 验证保存 envelope，缺解释能力拒绝。Inbox self／人员会话分类仍使用原订阅账号，包括 retired source 和跨 Room 的同账号不可变证据；原状态 owner、读后账号／版本／fingerprint 重查保持。

`Definition.Workspace` 声明 GitLab／Scion 的原生 Verify、Prepare、Execute 和 repository factory。GitLab 资源／binding、作者读取、askpass、托管网络参数及 scope 留本平台；Scion 固定程序／依赖、私有 credentials snapshot、whoami、仓库／分支验证和 clone 环境留本平台。Room 保持路径检查、文件 writer、目录／克隆 marker、操作 ID、有效配置和 Session 提交；Scion 执行沿原 Call／PID 结清，GitLab 本地操作仍不刷新 grant。nil 环境沿原宿主继承语义，非 nil 环境严格使用服务捕获值。多用户部署的 managed_repository 禁用门保持。

本批删除 Room 的原生 action／reference 实现和固定分派，保留测试内的历史入口桥接；没有第二份客户端、凭据缓存、token flight、账号结论或关闭 owner。Workspace 的纯本地格式校验仍使用既有 backend codec；下载、图片定位／附件适配属 2c.3，保存内容剩余 codec 与联合依赖出口属 2d。

## 验证边界

新增边界用例：

- `TestSelectedReferenceApplicationsOwnNativeBindingAndSettleFailedPreparation`：飞书／GitLab 消费准确已选账号及原 runtime；移除旧飞书客户端别名仍能准备，所选 Bind 拒绝后 Call 结清，缺实现不回退。
- `TestSelectedReferenceRegistrationsAndScionUnsupported`：空选择、单飞书、单 GitLab、单 Scion 仅注册适用入口；Scion 不误获动作能力。
- `TestSelectedWorkspaceApplicationsRetainAccountCallsAndMissingCapabilityProtection`：GitLab／Scion Verify／Execute 消费所选声明，原账号／runtime、锁外验证及 Call 结清保持；缺能力不改变有效 Workspace。
- `TestSelectedLarkActionGrantPlanDoesNotFallBack`：原 binding 配置 owner 消费所选 grants 规则；拒绝或缺规则不产生提交证据。
- Catalog 声明隔离／完整性、locator 准入前校验和架构导入保护，防止共享包或 Room 的本调用族重新引入 native 实现。

已通过：平台应用、原生平台包、Workspace 与架构检查，以及本阶段相关 Room 组件（63.844s）；本批相关集成（190.893s）、定向 race（42.951s）及飞书／GitLab 两个 Agent 请求／输出合同样本（24.641s）。默认 `cmd/teamx` 构建通过；`go list -deps ./internal/app/platforms` 不含三平台 native runtime 或 builtin 工厂。

集成发现并修复了普通目录 Workspace 的默认 access 回调、GitLab 严格字段诊断顺序及 Scion nil 环境继承语义；相关回归已通过。完整 Room 组件首次在 240s 总上限触发时仍在推进 Input upgrade 用例，没有断言失败；600s 独立重跑发现原独立 reference fixture 未提供 Catalog 时的空指针；注册入口已按空选择处理，保留直接注入的能力且不构造默认执行器。修复后的独立能力／所选适配／Workspace 定向组件与架构检查通过。完整 Room 再次在 600s 总上限超时，仍有 Computer、引用等并行用例运行，不能记为完整套件通过；不据此认定任何用例永久阻塞或断言失败。本阶段的引用／Followup／动作／grants／工具准备／Workspace 组件独立复验通过（63.844s）。

复验命令：

```sh
go test ./internal/app/... ./internal/platform/... ./internal/workspace/... ./internal/architecture
go test ./internal/room -run 'Test(Reference|Followup|Action|LarkTool|ToolPreparation|SelectedReference|SelectedWorkspace|SelectedLarkActionGrant|Workspace)' -count=1 -timeout=300s
# 完整套件本轮在 600s 超时，不能记为通过：
go test ./internal/room -count=1 -timeout=600s
go test -tags=integration ./internal/room -run 'Test(SelectedReference|SelectedWorkspace|SelectedLarkActionGrant|LarkReply|LarkSend|LarkToolConfiguration|LarkNotificationResolution|LarkNotificationRecovers|LarkSelfConversationSharedAccountSourceAndInboxRecovery|LarkHistoricalConversation|ReferenceInternal|GitlabImages|GitlabImageReceipt|RoomActionImagesManaged|ScionWorkspace|OAuthBusinessReferences|OAuthBusinessWorkspace|OAuthLocalWorkspace|PlatformEntryBuiltinAction|PlatformEntryBuiltinSlow)' -count=1 -timeout=240s
go test -race -tags=integration ./internal/room -run 'Test(SelectedReference|SelectedWorkspace|SelectedLarkActionGrant|GitlabImagesFinalDispatchAndDeadline|GitlabImagesRevocationStopsRemainingRequests|LarkReply.*(Unknown|Revocation)|LarkToolConfigurationRechecksAfterRemotePreparation|ScionWorkspaceCloneCancelSettles|PlatformEntryBuiltinSlowReaderRevocationSettles|ReferenceInternal.*)' -count=1 -timeout=240s
go test -tags=integration ./internal/room -run 'Test(GitlabImageAgentContractEvidence|LarkActionAgentContract)$' -count=1 -timeout=90s
go build -o /tmp/teamx-p2r2c2-teamx ./cmd/teamx
```

不修改前端、Agent 指引、CLI／HTTP／Agent 请求、正式输入及消费协议；没有磁盘 schema 变化，无需迁移。本地 fixture／TLS／CLI 集成与真实飞书／GitLab／Scion 平台、模型和浏览器验收分别计数；本批不新增真实平台／模型／浏览器验收声明。

## 停止点

三平台 P2r.2c.2 的适用调用族已实施，按上述定向证据结案，完整 Room 超时限制单列；2c.3、2d、八种真实公开产品入口联合依赖及 P5 尚待后续。不部署、不迁移日常数据、不执行远端业务写入。
