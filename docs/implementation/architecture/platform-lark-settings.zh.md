# 飞书前端与共享装配结案（P5b.2c）

2026-12-02，在既有 P5b.3a／2a／2b 及其他工作树改动上实施，最终验证时 HEAD 为 `5abdb53`。范围为[主方案](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md)第 8.5、9.6 节的飞书连接／通知前端边界及三平台共享挂载收尾。保留其他工作树内容，本批未提交或部署。

## 实现与责任

- `features/lark-settings.mjs` 与既有 GitLab／Scion 设置一起经 `platform-contributions.mjs` 装配，读取同一 Catalog 能力快照、Space 部署许可和服务身份。`application.mjs` 不再直接构造或挂载飞书连接；平台未选、空选择或部署不允许时不挂载其专属节点，不发起飞书原生请求。三平台使用各自设置贡献，不引入第二个 registry 或选择状态。
- `lark-settings-dom.mjs` 持有应用／账号、引导配置、CLI 修复、登录二维码、权限、通知范围、私聊／群聊选择和诊断表单。共享 HTML 仅在原位置保留挂载槽，布局与原控件 ID 保持。
- `lark-connection.mjs` 接收原公共模块中的字段初始化、必填／错误标记和 profile 校验；保留原应用配置、登录／退出、账号权限、共享连接影响确认及持久授权恢复。连接 writer、授权操作及通知恢复仍由原服务端 owner 处理。
- `lark-notifications.mjs` 接收原 `notifications.mjs` 中飞书配置、聊天目录／搜索／分页、已选名称补查、私聊／群聊筛选、表单事件、保存／同步和诊断。仍读写原 Workspace view，复用共享目标身份、草稿与版本冲突、通知写入门槛、日期／时区及读写协调；不新增通知状态机。
- 共享 `connections.mjs`／`notifications.mjs`／`onboarding.mjs` 通过可选的平台方法协调字段及事件，不直接访问飞书表单节点。连接列表、成员平台、接入、通知总开关及保存草稿等公共流程保留原平台分派责任；共享作用域失效会停止飞书聊天读取。
- `styles/lark.css` 持有飞书聊天选择、通知、账号／权限／二维码及消息头像的专属规则。模型、GitLab、Scion、接入也使用的 `connection-account-actions`、`connection-inline-panel`、`connection-advanced`、`connection-setup` 及通知布局继续共享。品牌字符串不作为删除依据。

## 挂载、恢复与清理

相同能力／身份的重复观察不重复注册事件。平台移除或服务身份变化时，关闭对应编辑视图与通知详情，清空授权链接／二维码及应用命令，解绑表单和 document 事件、释放日期输入并关闭其活动选择器；重新挂载使用新节点。共享 Attention 仅在位于该平台槽内时移回共享位置，其他平台的控件不受移除影响。

卸载中止 discovery、权限、授权状态、聊天搜索及已选名称读取，清理权限刷新计时器和搜索防抖。disposed 标记、原 formVersion、Workspace／服务身份、通知作用域和读取代次共同阻止晚回包填入新表单。

本地卸载不发送取消、退出或配置，不重放业务写入。原持久授权引用保留；页面重新加载仍按原安装／用户／服务身份核对原操作。未结登录和通知配置保留原发送／写入门槛直到原请求结束，晚回包不会填入重新挂载的视图；卸载不能被当作服务端结清。原恢复、冲突后显式刷新及结果未确认不重发的规则继续生效。

## 验证

所有请求使用受控夹具，没有调用真实平台或模型，没有修改日常业务数据。

| 验证 | 结果与范围 |
| --- | --- |
| 完整 Web 回归 | 1076 项全部通过，包括三平台授权／通知／接入、聊天／Inbox、历史回退、作用域、导航、日期时区及共享应用入口 |
| 飞书最终定向回归 | 103 项通过：原 85 项飞书行为加 18 项装配／生命周期样本；最后补强事件解绑后复验通过 |
| 新增装配／生命周期 | 八种平台集合、部署禁用、重复协调、授权链接与文档事件清理、discovery／权限／状态与聊天／名称的 abort／晚回包、日期选择器卸载／重挂、跨服务身份、未结登录／配置不取消不重发 |
| 飞书实际 Chromium 页面 | 桌面 1440×900／手机 390×844 × 默认全集／仅飞书／排除飞书六组通过；真实 DOM／CSS／模块，覆盖应用／账号、群聊搜索、已选标签、草稿恢复、Attention、运行中卸载／重挂及排除组无专属 DOM／请求，无 pageerror 或业务写入 |
| 已迁平台页面 | GitLab 与 Scion 各自桌面／手机 × 默认／单平台／排除六组通过，原 OAuth／Secret／PAT、项目／仓库和通知设置保持 |
| 聊天与 Inbox | 桌面／手机 × selected／disabled／unselected 六组通过，安全渲染、图片、历史回退及节点状态保持 |
| 实际 embed／资源规则 | `go test ./internal/web -count=1` 与 build module 的 `go test ./recipe -run 'Resource\|WebEmbed' -count=1` 通过；显式全集清单新增三个模块和一份样式，默认 129 个资源，生成的 `embed.go` 与清单一致，传递资源引用闭合 |

可重跑入口：

```sh
node --test --test-concurrency=4 internal/web/tests/*_test.mjs
node --test internal/web/tests/web_lark_settings_test.mjs internal/web/tests/web_lark_notifications_test.mjs
node internal/web/tests/lark_settings_browser.mjs .local/acceptance/p5b2c-browser
node internal/web/tests/gitlab_settings_browser.mjs .local/acceptance/p5b2c-gitlab-browser
node internal/web/tests/scion_settings_browser.mjs .local/acceptance/p5b2c-scion-browser
node internal/web/tests/platform_messages_browser.mjs .local/acceptance/p5b2c-messages-browser
```

日志位于 `.local/acceptance/p5b2c-20261202/`，浏览器报告／截图位于上述四个浏览器输出目录。实际检查了飞书手机通知页及桌面连接页。首轮发现共享接入直接访问未挂载按钮、测试夹具缺平台选择／安装身份，以及手机返回入口与现有导航不符，均已修正并复验；中间一次宽回归出现同时修改中的导航断言失败，最终完整回归已通过。没有执行全仓、真实后端／平台或安装验收。

## 停止点

P5b.2a／2b 保持，P5b.2c 完成，三平台前端职责与选择装配的 **P5b.2 整体闭合**。

默认 import／CSS／embed 仍包含全集，当前结论不包含资源字节排除。下一步为 P5b.3b，继续使用已有隔离资源机制生成所选前端／embed 并验证八组合；裁剪归档、安装及旧数据联合出口留给 P5b.4。本批没有制作裁剪包、签名、发行、部署或迁移业务数据。
