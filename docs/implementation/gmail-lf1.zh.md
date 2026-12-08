# Gmail 标签发现 LF1

日期：2026-12-08。范围为 [Gmail 方案第 12 节](../GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md#12-通知标签过滤lf1lf2lf3alf3b-已实施)的 LF1：只读标签目录查询已实施，并取得受控与真实个人账号证据。本记录只覆盖 LF1；后续过滤／保存／升级已在 [LF2 记录](gmail-lf2.zh.md)单独验收，后续设置入口见 [LF3a 记录](gmail-lf3a.zh.md)，后续对话选择卡片见 [LF3b 记录](gmail-lf3b.zh.md)。

## 正常入口与合同

```text
POST /v1/platform/gmail/gmail-labels
POST /v1/platforms/member/gmail-labels
teamx platforms gmail-labels --platform-id ID --platform-version V [--query NAME]
```

人类入口使用原 QueryIdentity、确切连接 ID／版本；可带原 Room 和通知目标，交由原 owner 校验。成员入口使用原 member envelope 和当前成员身份，CLI 自动取得绑定上下文。无需启用邮件工具或通知，不创建 Selection、订阅或持久标签缓存。

返回 `{platform_id, platform_version, account, labels:[{id,name,type}], complete:true}`。包含系统和自定义标签，保留原生 ID／名称。`query` 是本地、不区分大小写的名称包含搜索；先验证整个目录，再筛选。不接受非空 `page_token`，CLI 不提供分页参数。完整响应最多 4 MiB；超限报错，不截断为成功。

## 实际接点

- `internal/platform/gmail/labels.go`：唯一远端形状为 `GET users/me/labels?fields=labels(id,name,type)`，不读取邮件、profile、计数或正文。复用已有原生 GET 的限额、取消、有限退避和错误分类。最多 10,000 个标签；ID 最多 256 字节、名称和查询最多 1,024 字节，校验 UTF-8、控制字符、非空必需字段、类型和重复 ID。空数组有效；省略／null、错误类型、未知投影字段和损坏 JSON 失败。
- `internal/app/builtinplatforms/gmail/label_queries.go`：Gmail 自有 Queries／DTO／CLI／本地搜索；AccountHTTP 仅接纳精确 `labels` 路径、固定 fields、空自定义 headers 和固定读取上限，不能传入任意 origin、userId、方法或邮件请求。
- `Definition` 供真实 `builtin/platforms/gmail.Extension()` 装配；公开 `Declaration()` 同步供应 Queries 和 AccountHTTP。公开账号投影没有通知 Source，其引导限定为账号／只读工具并显式关闭首次通知，避免携带不受支持的 notifications setup 声明。完整 builtin 保留原通知能力。
- `sourceAccountRead` 与邮件工具复用 `withAdmittedAccountRead`：原准入、Call、短期租约、私有刷新 writer 和结果结清保持不变；拒绝 token 后最多再刷新并重读一次，总调用上下文上限 30 秒。旧 GitLab 的 OAuthAccess 路径保持原规则；没有复制刷新器。
- 查询声明增加可选 `HumanReadDiagnostics`，Gmail 显式启用，公开投影原样传递。新 Gmail human／member 路由均可返回脱敏的原生读取诊断；旧 GitLab human 路由保留其既有错误合同。401／403／配额／限流／无效目录不解释为空结果；取消／超时沿原读取错误投影。
- 同步平台 Summary、setup／notification／tool 指引及连接／查询 help，说明标签发现、邮件 search 和通知开关各自独立。本批没有标签选择 UI 或过滤配置能力。

## 验证

原生和贡献组件覆盖固定 GET／fields、私密凭据租约、结构及字段校验、上限、完整目录后搜索、非法请求在网络前拒绝、空列表、401／403／scope／配额／429、取消和过期 deadline。不会因未匹配搜索而隐藏目录其余部分的损坏数据。

Room 本地集成覆盖 human HTTP、member HTTP 和 CLI；工具关闭且没有通知订阅时仍可查询。覆盖旧平台版本、错误调用者、未知字段和分页拒绝，过期 token 的预刷新、首次 401 后单次恢复和持续 401 的停止。核对稳定连接／授权代次不因普通刷新改变、无 Selection／通知副作用。慢 transport 在账号版本变化、取消、超时和实际 manager shutdown 后均不泄露目录，并等待物理读取结清。静态组合覆盖空集合、无 Gmail 的旧三平台、Gmail-only、公开账号声明及全组合；离线 help 和未选 Gmail 的路由／命令缺失检查通过。

主要复跑入口：

```sh
go test ./internal/platform/gmail ./internal/app/builtinplatforms/gmail \
  ./internal/app/platforms ./internal/app/extensions ./internal/architecture \
  ./builtin/platforms/... ./internal/delivery
go test -race -tags=integration ./internal/room \
  -run 'TestGmailLabels|TestGmailUnauthorized|TestAccountQuery|TestNativeAuthorization|TestGitLab.*OAuth' \
  -count=1 -timeout=5m
go vet ./internal/platform/gmail ./internal/app/builtinplatforms/gmail \
  ./internal/app/platforms ./internal/app/extensions ./internal/room ./platform/account
go build -o .local/acceptance/gmail-lf1-20261208/teamx ./cmd/teamx
```

本批没有新增 Web 资源或改变资源清单；组合声明检查与真实开发程序构建分别验证。没有重复执行完整交付／浏览器矩阵，不将其记为新产物安装验收。

## 真实账号证据与限制

在已有 `.local/acceptance/gmail-g1a-20261203/real-2` 隔离验收树上，经原目录锁重开正常 manager、已核验账号及原成员。`TestRealGmailLabels` 只允许固定 labels GET 和必要的一次原 token 刷新；真实人类 HTTP 和成员 CLI 均取得完整的 **28 个标签**，共 **2 次 labels GET、1 次 token refresh**。未读取邮件、未远端写入、未重新登录；未复制凭据或重启日常服务。

脱敏计数收据：`.local/acceptance/gmail-lf1-20261208/real-labels.json`。不保存标签名／ID、邮箱、Google sub 或 token。

直接执行 `go test -tags=e2e ./internal/room -run '^TestRealGmailLabels$'` 被仓库既有 e2e 编译错误阻断：`member_notifications_real_test.go` 的 Lark Config 类型与当前 member Config 不兼容，`platform_notification_selection_real_test.go` 引用已不存在的 `platformMemberView.GitLab` 等。没有修改这些旧测试。

本次用临时 Go overlay **仅将新标签真实用例的 build tag 改为 integration**，沿 `-tags=integration` 单独编入并执行相同用例，真实 Google／HTTP／CLI 全部通过。正式源码仍保持 e2e 标签和显式环境开关；这不表示整个 e2e 构建已恢复。复现方式：将该文件复制到本地证据目录，仅替换首行标签，通过 `{"Replace":{"源文件绝对路径":"副本绝对路径"}}` 指定 overlay，再运行：

```sh
TEAMX_GMAIL_LABELS_ROOT="$PWD/.local/acceptance/gmail-g1a-20261203/real-2" \
TEAMX_GMAIL_LABELS_REPORT="$PWD/.local/acceptance/gmail-lf1-20261208/real-labels.json" \
go test -tags=integration \
  -overlay=.local/acceptance/gmail-lf1-20261208/labels-overlay.json \
  ./internal/room -run '^TestRealGmailLabels$' -count=1 -timeout=2m -v
```

以上仅证明标签发现和所列公共读取回归；不补记原 G2 的自然新邮件 history 验收，不宣称通知过滤、双入口浏览器、真实模型接续、多账号、Linux 多用户或发布完成。
