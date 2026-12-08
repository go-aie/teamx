# Gmail 通知设置与标签编辑 LF3a

日期：2026-12-08。范围为 [Gmail 方案第 12 节](../GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md#12-通知标签过滤lf1lf2lf3alf3b-已实施)的 LF3a：设置详情和后续卡片可复用的值编辑组件。设置入口已实施；后续对话标签卡片、Selection 原生载荷及接续回执见 [LF3b 记录](gmail-lf3b.zh.md)。

## 设置路径与保存

在当前成员 Inbox 的 Gmail 通知详情中，展开“收件箱新邮件”及“邮件筛选”。标签按分类、状态、自定义分组；名称搜索、包含／排除多选、清空过滤、显式刷新及“排除推广和社交”快捷操作均可点击。已选项始终展示，不因搜索隐藏而删除；只有用户选择后才改变草稿。默认摘要为“全部收件箱新邮件”，不默认排除类别。

搜索框按 Enter 只保留本地搜索，不触发表单保存。首次展开通过 LF1 的 `POST /v1/platform/gmail/gmail-labels` 读取一次完整目录。搜索在本地完成；SSE 状态观察不重查目录。单组候选超过 100 个时明确显示数量并提示搜索，搜索仍覆盖完整目录；包含／排除各最多选择 100 个，另一组已选 ID 不可重复选择。系统标签限制与 LF2 保持一致。标签名使用文本节点，不执行 HTML。

完整目录缺少已选 ID 时显示“标签不可用：ID”，保留且允许移除；排除 ID 缺失时提示“排除标签已失效，相关邮件可能被接收，请检查规则”。加载／失败／不完整结果均只表示本次无法核验，不据此认定删除。重命名继续沿同一 ID 显示最新名称，刷新不覆盖草稿，不修改订阅。没有自定义标签、无搜索匹配、权限／配额失败分别显示。

保存复用公共 `POST /v1/platform/notifications/configure` 和 LF2 的 Config v2，携带原订阅 ID／观察版本。保留启用／暂停意图、周期和已有固定起点；首次配置才使用原起点逻辑。列表失败或加载中仍可暂停、改周期、保存原选择。保存失败保留草稿，丢失响应不自动重放；观察到订阅版本变化时禁用旧表单并要求重开。累计诊断准确显示“累计因标签过滤跳过 N 封”。

## 接点与生命周期

- `gmail-label-filter.mjs` 只接收标签目录、过滤值和编辑事件，提供显示／搜索／分组／多选和摘要；无查询身份、request、保存或全局状态。后续卡片可复用该组件，不提前创建通用表单或跨入口草稿库。
- `gmail-notifications.mjs` 管理本页展开加载、目录状态和编辑值，沿 presentation 返回独立 `filterElement`。`update` 尊重表单 dirty 状态，不覆盖草稿；dispose 后不接收晚结果。
- `notification-polling.mjs` 供应受限账号查询函数及当前平台版本／作用域存活判定，构造原 human／Room／target 身份，核对响应的确切平台 ID／版本；底层请求、AbortController、service epoch、写入和观察继续归公共协调器。关闭详情会中止读，成员／Room／账号版本／服务代次变化后结果不得回填。
- 公共禁用逻辑尊重组件声明的 `data-unavailable`，不会因 SSE 重绘重新启用正在加载、互斥或达到数量上限的控件；与其他 polling 消费者共同回归。没有公共 Gmail 分支。
- `resources.json` 将新增模块归属 Gmail，沿原生成器更新 embed；平台 Summary、setup／notification／tool Skill、连接和标签 CLI help 指向设置入口，并明确对话标签卡片尚不可用。无新后端、授权 scope、持久字段或升级格式。

## 验证与证据边界

检查命令：

```sh
node --test internal/web/tests/web*_test.mjs
node internal/web/tests/gmail_label_filter_browser.mjs \
  .local/acceptance/gmail-lf3a-20261208/browser-final2
go test ./internal/platform/gmail ./internal/app/builtinplatforms/gmail \
  ./internal/web ./internal/architecture
go test -race -tags=integration ./internal/room \
  -run 'GmailLabels|GmailLabelFilterHTTPAndMemberCLILifecycle' \
  -count=1 -timeout=5m
(cd build && GOWORK=off go test ./recipe)
go vet ./internal/app/builtinplatforms/gmail ./internal/web
go build -o .local/acceptance/gmail-lf3a-20261208/teamx ./cmd/teamx
python3 build/resource_matrix.py --platforms gmail \
  --output .local/acceptance/gmail-lf3a-20261208/resources-gmail-final2
python3 build/resource_matrix.py --platforms \
  --output .local/acceptance/gmail-lf3a-20261208/resources-empty
```

前端全量回归通过（全量 1129 项及最终定向 28 项，见本地 `frontend-tests.log` 与 `final-targeted-tests.log`）；原生／贡献／Web／架构测试、Room race 集成、构建 recipe、vet 与开发程序构建通过。

新增设置测试沿正常应用入口覆盖首次配置、已有过滤器搜索／选择／快捷操作／清空、保存重开、暂停保留、列表刷新和 SSE 不覆盖草稿、无自定义／无匹配、失效 ID、权限／配额／不完整目录、保存失败、并发冲突、100 个上限及成员／Room／账号版本／服务变化后的晚响应。既有其他平台设置及 Gmail 起点／暂停／周期保留回归通过。

Chromium 使用生产页面／模块／样式与受控 HTTP API，验证 1440×1000 桌面及 390×844 手机视口：搜索后保留已选、Space 操作多选及焦点恢复、快捷排除、普通 HTTP 保存并重开、失效排除提示、清空保存；长名称、字面 HTML、页面和控件无横向溢出。截图已目视核对，报告与截图在 `.local/acceptance/gmail-lf3a-20261208/browser-final2`。这属于受控浏览器证据；真实后端 writer 与保存树重开另由上述 Room race 集成验证，不将模拟 API 当作真实 Google。

新增模块在 Gmail-only 的实际所选程序／HTTP／浏览器资源中可用，在空平台构建中缺席；所选资源脚本完成构建、核验及资源回归，报告保存在上述各自目录。未重复完整归档发行矩阵。

没有停止、升级或重启日常服务，没有重新授权、读取真实邮件、发送测试邮件或改 Google 标签。真实标签目录证据沿用 LF1；LF2 记录中的真实匹配／不匹配来信、自然新增 history 到成员 Inbox 及真实账号过滤后重启仍未补验。对话卡片、真实模型接续、双入口并发、Linux 多用户及正式发布不在本批完成声明中。
