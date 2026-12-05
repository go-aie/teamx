# Gmail：个人卡片连接与元数据读取

状态：**G1a 已实施并通过个人本机、单账号验收。** 对应 [Gmail 方案 G1a](../GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md#102-g1a个人卡片连接与最小读取)。本文只记录 G1a；后续 G1b 的完成范围及验收见[个人只读工具](gmail-g1b.zh.md)。

## 当前行为

Gmail 是可选平台，默认 GitLab／飞书／Scion 组合不变。通过正常 `platforms connect start --provider gmail` 为原人类消息及确切成员生成接入卡片；Google 应用配置一次后，卡片直接前往 Google 授权。设置中的 Gmail 入口回到同一会话操作，不会在开页或刷新时另建授权。应用未配置时可在原卡片选择 Desktop client JSON；它是应用注册配置，不是邮箱授权，也不应让日常用户重复下载。

采用独立 `127.0.0.1` 动态端口回调、S256 PKCE 和 OIDC；核验签名、issuer、audience／azp、有效期、nonce、Google sub，以及同一 access token 下 Gmail profile 的邮箱。`sub` 作为不透明 `google:sub` 保存。首次连接默认经原成员 writer 开启元数据工具，`--only-platform` 只连接账号。重授权保留当前工具开关，以独立后续操作保存结果。

只读入口为 `teamx tools run ENTRY inbox metadata --limit 3 --json`：INBOX 一页、最多三封，仅 Subject／From／To／Date 等元数据；结果包含账号、邮箱、数量和完整性。`complete=false` 表示还有邮件，不提供后续页或伪装成全量结果。搜索、正文、会话详情、附件、通知及写入均未开放。首批仅支持一个个人 Google 账号；多用户部署及远程浏览器不接入此 Desktop 流程。

## 责任与恢复

- 所选 Connection 授权贡献只处理原生协议，原连接 owner 持有操作 ID、版本、取消与等待。临时授权 URL 仅进入人类实时视图；PKCE、nonce、token 不进入 Room 或操作快照。
- 账号读取变体接收不可变账号及一次短期凭据，沿原成员准入、Call、读后核验及输出结清；不使用假 CLI profile，不调用 GitLab 的网络客户端。
- 原 registry 保存应用和授权；配置格式升级至 v7。旧 v6 需停服后显式执行所选组合的 `platforms upgrade --rooms-dir ROOT`，保留私有备份；普通读取不自动迁移。验收使用隔离目录，没有升级现有服务。
- Google 实际 granted scopes 独立保存，允许 OIDC scope 别名及原有合并授权；请求仍限定身份与 Gmail 只读。更宽的已有 Google grant 不会开放任何 TeamX 写入能力。
- 同 credential 刷新合并；正常刷新不改变账号／绑定证据，响应不含新 refresh token 时保留原值。Google 可重复使用刷新 grant 的规则由所属 schema 声明；GitLab 原有轮换与未知结果规则保留。
- 原生读取、刷新、授权及慢输出保留取消与等待。停止本地使用不承诺撤销 Google 端授权。未提交候选及旧 token 只保留在原 registry 的手工清理证据中，不用于业务读取或自动撤权。

## 验收记录

证据根：`.local/acceptance/gmail-g1a-20261203/`，私有账号、应用材料和邮件内容不得提交。

| 层次 | 已取得证据 | 限制／待补 |
| --- | --- | --- |
| 原生协议受控测试 | 真实 loopback listener、坏 state、PKCE、签名、issuer、audience、azp、nonce、过期和邮箱验证；刷新无新 refresh token | 受控 Google HTTP／JWKS，不等于真实 Google |
| 宿主受控测试 | 正常操作／成员 writer、无 profile 读取、错账号／旧成员拒绝、取消、刷新合并及稳定证据 | 已补保存失败不供应租约、慢读取取消后等待结清、显式复用不重登、重授权保留关闭意图、未选平台拒绝及 v6 升级保持旧证据；沿原 Call 输出结清 |
| Web 组件 | 一次性应用配置、授权跳转、过期响应围栏、完成结果邮箱显示与恢复入口 | 另以 Chromium 检查桌面 1440px／手机 390px 的真实卡片：无脚本错误、无横向溢出，原授权入口可见 |
| 构建 | Gmail 单独选择的开发候选已构建；原默认组合不变；Gmail 无 CLI 供应 | 不代表 G4 归档、安装、升级或发行 |
| 真实 Google 首轮 | 人类完成 Google 授权，回调返回；后端记录 `permission_denied` | 未保存可用连接，未计读取／刷新通过；首轮诊断仅有错误码，无法区分 granted scopes 与 Gmail REST 的拒绝，失败收据保留 |
| 真实 Google 后续 | `real-2/report.json`：Google sub／邮箱核验、原成员启用、3 封 INBOX 元数据、真实协议刷新全部通过，相关 Google HTTP 均 200 | `complete=false`，没有读取正文或附件；首轮根因仍未确认，不能用后续成功覆盖 |
| 真实进程重开 | `real-2/reopen-report.json`：新测试进程重开私有快照、同账号／成员绑定有效，短期租约及真实 Gmail profile 读取通过 | 未重复读取邮件页，没有复制 token 或建立第二个刷新 owner |
| 真实 Agent／模型 | `real-2/agent-report.json`：实际 DSH／已配置模型，经正常 CLI 查询所选平台、复用确切连接、完成接入操作并发现工具帮助 | 本轮不再读取邮件，未重新 OAuth；真实 Google 的首次卡片授权由上一项独立证明 |

真实 Google 验收通过显式启用的 `TestRealGmailPersonalAuthorization` 运行。它使用实际浏览器授权、Gmail REST 和原保存／成员入口；人类消息及 Agent 成员是受控测试来源。随后独立运行真实 DSH／模型检查连接复用和工具发现，不将其写成模型完成了最初的 Google 人类授权。报告仅保存计数、权限名称和生命周期，不保存 token、Google sub、邮箱或邮件内容。

## 回归与停止点

- Gmail／registry／所选公开账号声明／Room 连接链路有受控及 race 检查；旧 GitLab 连接／刷新定向回归通过。
- Web 全部 1079 项组件回归通过；后续 Gmail 设置详情接点另做定向复验。构建配方测试及无 Gmail CLI 的交付描述检查通过。
- `go test ./...` 未整仓通过：既有 `TestCapabilityImportBoundaries` 报告 `lark → larkauth → tool`，此导入已存在于 HEAD，相关源码未在本阶段修改。全套 Room 测试达到默认 10 分钟上限，停在 `TestInputOwnerNonSnapshotUncertaintyFreezesStore/private`；该用例单独复验通过。完整日志保留，没有把定向成功改写为整仓通过。
- 验收实例已停止；未修改现有服务、未部署或发布。开发候选不是 G4 的实际归档／安装验收。默认平台组合保留原三平台。

## 设置入口补齐（2026-12-05）

“设置 → 平台 → 添加平台”现包含 Gmail；导入配置、授权和重新授权复用原 native operation 与同一张交互卡片。已保存账号沿原平台列表显示邮箱，点击后在设置中管理；移除原先常驻列表顶部的 Gmail 独立介绍。接入仍绑定当前已打开会话及明确成员；没有当前会话时提示先打开会话。

仅在用户点击“开始连接 Gmail”后，`interactions/native-start` 为该成员提交明确的人类请求，并调用原连接 owner。默认仅连接账号；选择启用成员功能时沿原工具／通知合同。请求使用固定 operation ID 和 Room `ClientMessageID`，丢失响应重试复用原人类消息和操作；恢复设置、读取进度、切换表单均不自动开始授权。设置与时间线共用卡片实例，配置文件不进入消息或浏览器持久存储。此入口没有扩展 HTTPS 回调或 Linux 多用户支持。

验证：NativeSettings 的真实 Room 持久写入、重复请求、成员／调用者／平台／部署准入与原 native 授权控制通过；定向 integration 与 race 通过。前端 1083 项组件通过；新增设置路径及读取失败恢复定向检查通过。受控 HTTP 回执下的真实 Chromium 1440px／390px 添加、配置导入、授权待办、连接列表与原卡片恢复通过，无横向溢出；不替代真实 Google 授权验收。证据位于 `.local/acceptance/gmail-settings-verified-9F0CSc/`。

## HTTPS 页面授权入口修正（2026-12-05）

个人本机服务经配置的 HTTPS 地址打开时，旧授权入口仍按内部 loopback HTTP 地址核对页面 Origin，导致配置导入成功后，点击授权返回 `403 identity`，尚未创建授权尝试。现接受原访问层校验通过、且精确匹配配置公开地址的 HTTPS Origin；继续拒绝其他域名、未受信代理和转发 Host。授权结束后的页面返回地址使用该 Origin，Google OAuth 回调仍是原本机动态端口，并非新增公网回调。浏览器仍须在运行 TeamX 的同一台电脑上完成授权。

卡片分别说明页面地址校验失败、身份变化及已有授权进行中，保留网络未知结果的人工核对，不自动重发。新增受信 HTTPS 授权与恶意 Origin 拒绝测试；Chromium 1440px／390px 从 HTTPS 页面点击后跳转到受控 Google 地址通过，没有访问真实 Google 或读取邮件。浏览器证据位于 `.local/acceptance/gmail-https-gyMxnl/`。

验证：NativeAuthorization／NativeSettings 定向 race、Gmail 贡献与 Web 包测试、1086 项 Web 组件检查及 `go build -o bin/teamx ./cmd/teamx` 通过；未重启现有服务。

## 重新授权结果与接续修正（2026-12-05）

失败后从原卡片重新授权，会生成关联的子操作。旧实现存在两个问题：关联子操作会更新父操作的 `UpdatedAt`，原结果事件仍保存最初时间，进度读取把它误判为损坏并返回 500；子操作没有继承原操作的 Agent 通知策略，成功结果仅出现在页面，没有通知原成员。两者均不代表已保存的 Gmail 账号、成员工具或邮件订阅失败。

现按稳定结果身份校验已保存事件，并校验事件时间位于操作创建与最后更新之间；不重写历史事件、投递回执或确认状态。子操作首次创建时继承父操作的通知策略，已明确关闭时仍保持关闭，只补缺失策略，保留子操作后续显式修改。重新读取原卡片可恢复“子操作已保存、策略尚未保存”的间隙，沿用同一子操作与授权尝试。已投递的历史页面事件保持原样，不自动改写目标或重放 Agent 回合。

定向测试先复现旧结果校验失败和通知策略丢失，再验证真实 Room 事件的确切目标、缺失策略恢复、子操作显式关闭、父／子进度列表读取与历史事件不变。已有成功连接不需要重新导入应用或再次授权。

验证：NativeAuthorization／NativeSettings、连接通知策略／投递与默认助理自动接续的定向 race 检查通过；`bin/teamx` 已重新构建。未重启现有服务，未改写现有事件、读取邮件或代发消息。
