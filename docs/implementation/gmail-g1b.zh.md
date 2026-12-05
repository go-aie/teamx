# Gmail：个人只读工具

状态：**G1b 已实施并通过个人本机、单账号验收。** 对应 [Gmail 方案 G1b](../GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md#103-g1b个人只读工具)。通知、写入、Linux 多用户和正式交付不在本阶段。

## 使用与限制

通过 `teamx tools list` 找到当前成员绑定的确切 Gmail entry，然后按需读取 `teamx tools skill ENTRY` 或 `teamx tools run ENTRY --help`：

```sh
teamx tools run ENTRY search --query 'in:inbox' --limit 25 --json
teamx tools run ENTRY search --query 'in:inbox' --limit 25 --cursor NEXT --json
teamx tools run ENTRY message read --id MESSAGE_ID --json
teamx tools run ENTRY thread read --id THREAD_ID --limit 25 --json
teamx tools run ENTRY thread read --id THREAD_ID --limit 25 --cursor NEXT --json
```

搜索先返回邮件／会话 ID、估算数量和分页信息，不自动读取正文。默认每页 25、最多 100 项；空页有 `next` 时仍可继续。单封／会话返回所选邮件头、时间、标签、摘要及规范化正文。沿现有对话显示结果，Agent 指引要求展示可读内容、账号及不完整原因，不直接堆放游标或声称全量邮箱。原 `inbox metadata --limit 3` 命令继续保留。

每个原生响应最多 4 MiB、结构化输出最多 1 MiB、每封正文最多 256 KiB。正文优先采用可用 HTML 转换出的 Markdown（`body_format=text/markdown`），HTML 不可用或没有可读内容时回退到 `text/plain`；支持 base64url、multipart 和已知字符集，嵌套 `multipart/related` 同样参与选择。转换保留标题、段落、列表层级、强调、代码、表格列关系及命名 HTTP(S) 链接，链接目标保留在 Markdown 地址中，不再展开为正文长 URL。外部文本转义，隐藏内容、空链接、图标／logo／头像和追踪像素不进入正文；其他图片只保留有意义的替代文字。混合 MIME 中的纯文本片段转义后合并，防止被解释成 Markdown。正文及引用读取截断保持链接、转义和代码结构完整。不保存 HTML／CSS、不执行 HTML 或加载远程图片。附件仅描述，不下载。未知编码、正文非内联、MIME 深度／节点限制、HTML 解析失败（`invalid_html`）及正文截断返回明确 `reasons`；没有 `next` 的正文截断不能续读。过大原生会话返回 `too_large`，可缩小搜索、按单封 ID 读取。

搜索游标封装 Google page token；会话游标绑定有序消息及内容快照，不伪造 Google 会话分页。两者均使用进程私有密钥封装，绑定账号、授权代次、Room／成员、平台版本、查询／ID 和页大小；15 分钟或服务重启后失效。`cursor_expired_or_mismatch` 要求从原查询重读；`snapshot_changed` 要求去掉旧游标重读会话。估算数量不代表精确总数或跨搜索页的固定邮箱快照。

首批继续限制为一个个人 Google 账号；使用 G1a 同一连接／授权／刷新 owner，没有工具专用 token。401 经原 owner 最多刷新重试一次，403 区分权限、scope、管理员策略和配额；429／可重试 5xx 有界退避，较长 Retry-After 返回调用者等待。错误不触发自动登录、换号或修改工具开关。成员停用、换成员、关闭、慢请求和晚输出保留原 Call 的取消、复查与结清。

## 只读引用

邮件正文结果带有账号限定的 `target` 候选；Gmail mailbox 的 Google sub、原生 message ID、thread ID 与邮件头 RFC Message-ID 不混用。通过原 `teamx actions resolve --tool ENTRY --request JSON` 提交 `provider: gmail` 和候选，可核验并保存只读引用，不需要先配置通知。随后使用：

```sh
teamx tools run ENTRY read --object OBJECT_REF --target TARGET_REF --scope content --json
```

共享层只补账号读取变体的宿主接点和可选 Followup 能力；原引用提交、成员准入及保存引用读取仍由既有 owner 执行。Gmail 没有注册任何写 action。邮件内容、邮件头、摘要和附件名都是外部材料，不形成权限。

## 验收

证据根：`.local/acceptance/gmail-g1b-20261203/`。真实部分复用 G1a 隔离实例的正常授权与成员绑定；没有复制凭据、直接造绑定、改动日常服务或部署。

| 层次 | 结果与边界 |
| --- | --- |
| 原生受控 HTTP／MIME | 搜索空页带 token、续页、查询／limit／账号／grant／Room／成员及重启／篡改游标拒绝；会话分页、内容变化、过大响应；plain／HTML／multipart／字符集、附件不下载、编码失败、正文截断及 JSON 输出上限；401／403／404／429／503、取消和 Retry-After |
| 宿主与引用 | 正常卡片连接后从精确 entry 经 HTTP CLI 发现 Skill／搜索／正文，核验只读引用；401 成功刷新及持续失败仅重试一次，不改变稳定绑定；未知字段在网络请求前拒绝。复用 G1a 慢读取消／晚结果与关闭结清回归 |
| 真实 Gmail | 用户明确批准指定账号及范围：INBOX 两页，每页 1 封；读取其中 1 封及所属会话。同账号、正文一致，单封正文 6889 字节；本次会话 1 封，单封／会话均完整。8 次相关 REST GET 实测均 200；没有附件、通知或写入 |
| 真实 DSH／模型 | 独立重开，仅通过 CLI 发现 entry、按需 Skill／帮助，并说明搜索、正文、分页和授权／游标恢复；`GMAIL_READ_GUIDE_OK`。没有增加邮箱读取。模型回复保存在私有 `real/agent-response.txt` |
| 浏览器 | `real/browser-report.json`：桌面 1440px／移动视口 390px 的真实 Chromium，设置／原卡片恢复、无脚本错误／横向溢出通过。移动视口模拟不代表实体手机 |
| 回归 | 核心包及 race、Room Gmail／NativeAuthorization race、GitLab 授权／业务引用及 Lark 引用定向回归通过；Web 1090 项组件通过；app／公开 SDK／内置组合测试通过；定向 vet 通过 |
| 开发候选 | Gmail 单独选择的 Darwin ARM64 core、selected/v1 已构建，构建配方定向回归通过；默认平台组合不变。不是 G4 归档、安装或升级验收 |

真实读取入口为带 `e2e` 标签的 `TestRealGmailPersonalReadTools`，必须提供原 G1a 数据根、独立报告目录及 `TEAMX_GMAIL_READ_CONSENT=inbox-two-pages-one-message-and-thread`。后续 UI／模型验证使用 `TEAMX_GMAIL_READ_REUSE_RECEIPT=1`，只复用成功收据，不重新读取邮件。模型配置使用 `TEAMX_INPUT_COMPARISON_CONFIG`，正文授权范围不能从 G0 元数据授权推导。

本地 CLI 身份／origin 接线、模型配置缺失和浏览器等待失败收据保留，未计为 Google 功能通过。实际数据读取只执行了约定的一次；后续模型／浏览器检查都复用成功收据。移动端从会话列表进入当前会话后再操作卡片。

真实正文内容未写入报告或普通 Room 消息；收据仅保存数量、完整性和正文长度。后续重开报告曾覆盖原 HTTP 数组，8 次 200 依据首轮报告的当次读取观察，未通过重复读邮箱补造收据；验收入口现将首次读取收据独立保存，并分离后续重开 HTTP 记录。
