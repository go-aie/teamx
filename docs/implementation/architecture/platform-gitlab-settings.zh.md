# GitLab 前端设置切片（P5b.2b）

2026-12-02，在 HEAD `71776d4` 加既有 P5b.3a／P5b.2a 及其他工作树改动上完成。范围为[主方案](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md)第 8.5、9.6 节的 GitLab 连接／通知设置前端边界；保留其他工作树内容，未提交或部署。

## 实现与保留责任

- `features/gitlab-settings.mjs` 接入已有 `platform-contributions.mjs` 静态装配，按当前 Catalog 能力快照及 Space 部署许可挂载。`application.mjs` 不再直接构造或挂载 GitLab 连接；空快照、未选及不允许的平台均不挂载 GitLab 设置节点，不查询其原生接口。
- `gitlab-settings-dom.mjs` 持有服务应用选择、应用复用、账号、应用配置和 events／todos 通知表单。共享 HTML 只保留原位置的挂载槽，连接网格、导航和共享 Attention 继续使用原布局。
- `gitlab-connection.mjs` 接收原公共模块中的字段重置、显示、Secret 清理和确认按钮定位。原 OAuth 应用复用／修改、权限选择、账号切换、授权恢复和持久操作协议保持；共享 `gitlab-application-form.mjs` 继续供设置和会话卡片使用。
- `gitlab-notifications.mjs` 收拢项目搜索／分页、events 和 todos 的字段、筛选、校验、诊断、配置／同步及 DOM 事件。原 Workspace 仍保存共用配置草稿和观察版本，两个频道各自保留订阅身份、进度、错误、pending／applying；复用原通知读取、写入门槛、目标、草稿和冲突协调，不建立新状态机。
- `styles/gitlab.css` 持有 GitLab 专属账号／应用／通知／卡片和消息头像规则。项目／仓库选择器以及名字含 `gitlab-events-actions`／`gitlab-events-records` 的布局同时服务 Scion／飞书，继续属于共享样式，未按品牌删除。Workspace、成员平台行、接入流程与公共通知协议中的平台分派保持原责任。

## 挂载与清理

相同选择的重复读取不重复注册事件。平台移除或安装／服务身份变化时，卸载清空未提交 Secret、授权链接和过期视图，关闭对应连接／通知页面，解除共享日期输入注册并关闭其活动选择器；重新挂载创建新节点。

项目查询清理防抖计时器及 AbortController，并以读取代次、Workspace、账号版本和原通知作用域挡住晚回包。关闭选择器、通知详情或切换导航也停止查询。晚到的应用发现、授权或配置响应不能填入新挂载的表单；卸载不发送取消／退出／配置，不重放业务写入。原未结写入门槛持续到原请求结束，持久配置及服务端未结操作不由本地视图清理修改。

## 验证

请求均使用受控夹具，没有调用真实 GitLab、飞书、Scion 或模型，也没有操作日常业务数据。

| 验证 | 结果与范围 |
| --- | --- |
| 定向 Web 回归 | 620 项通过：GitLab OAuth／设置、成员通知／平台、接入、平台可用性／选择／刷新、Scion、飞书、时区、实际应用与读状态；包括原 events／todos 独立状态、共用配置、草稿观察版本／冲突及作用域隔离样本 |
| 新增生命周期样本 | 14 项通过：默认全集／仅 GitLab／排除／空选择、不允许挂载、重复协调、Secret 清空、发现晚回包、项目读取 abort／晚回包、关闭读取、跨服务身份、未结配置不重发、日期选择器卸载／重挂、移除另一平台时保留当前 Attention 控件 |
| GitLab Chromium 实际页面 | 桌面 1440×900／手机 390×844 × 默认全集／仅 GitLab／排除 GitLab 六组通过。真实 DOM／CSS／模块，覆盖 OAuth 应用编辑、Secret、权限、events／todos、项目选择、成员切换草稿恢复、共享 Attention 和运行中卸载／重挂；排除组无专属 DOM／请求，未出现 pageerror 或业务写入 |
| 已迁 Scion 页面 | 既有桌面／手机 × 默认／仅 Scion／排除 Scion 六组通过，包含账号／PAT、仓库、共享日期及卸载／重挂 |
| 聊天与 Inbox | 既有平台消息 Chromium 桌面／手机 × selected／disabled／unselected 六组通过：图片、安全渲染、历史回退与原节点状态保持 |
| 实际 embed 与资源规则 | `go test ./internal/web -count=1` 及 `cd build && go test ./recipe -run 'Resource\|WebEmbed' -count=1` 通过。显式清单增加三个模块和一份样式，默认共 125 个资源，沿原生成命令同步 `embed.go`，实际传递 JS／CSS 引用闭合 |

可重跑入口：

```sh
node --test internal/web/tests/web_gitlab_settings_test.mjs internal/web/tests/web_gitlab_oauth_test.mjs internal/web/tests/web_member_notifications_test.mjs
node internal/web/tests/gitlab_settings_browser.mjs .local/acceptance/p5b2b-browser
node internal/web/tests/scion_settings_browser.mjs .local/acceptance/p5b2b-scion-browser
node internal/web/tests/platform_messages_browser.mjs .local/acceptance/p5b2b-messages-browser
```

命令、日志与汇总位于 `.local/acceptance/p5b2b-20261202/`；浏览器报告和截图在上述三个浏览器输出目录。实际检查了手机连接表单和桌面／手机通知页。首次组件回归发现缺节点的旧断言及平台切换隐藏状态，已修正；浏览器夹具的 HTTP／SSE 身份及异步界面等待已对齐，最终六组通过。没有扩大到全仓或全量 Web 回归，既有 Scion 记录中的全量导航测试限制未由本批结案。

## 停止点

P5b.2b 完成，Scion 切片保持；飞书前端及共享接点结案留给 P5b.2c。此时不能声明 P5b.2 整体完成。

默认 JS／CSS／embed 仍包含全部平台资源，本批未实施资源字节排除、隔离资源变换、裁剪归档、安装、签名或发行。完整资源生成和安装／旧数据联合出口分别留给 P5b.3b／4。
