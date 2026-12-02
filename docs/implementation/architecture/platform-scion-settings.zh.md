# Scion 前端设置切片

对应[选择性构建方案](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md)的 **P5b.2a，已完成**。基于 `71776d4` 加既有 P5b.3a 和其他工作树改动；本批只迁移 Scion 连接／通知前端，下一步为 P5b.2b GitLab 切片。

## 装配与归属

- `features/scion-settings-dom.mjs` 持有原连接和 Issue 通知表单，`index.html` 仅保留两个共享挂载位置。表单内容保持原字段、文案、可访问性标识与事件入口；使用源码内固定 HTML，不解析平台返回的 HTML。
- `features/scion-settings.mjs` 在既有 `platform-contributions.mjs` 静态装配点贡献设置；`application.mjs` 不再直接构造 Scion 连接，`notifications.mjs` 不再导入、构造或挂载 Scion 通知实现。没有新增能力 registry、动态加载器或表单 DSL。
- 复用 `/v1/ui` 和平台读取的 `platform_guidance`，仅当 Scion 编入、`allowed` 且当前 Space 允许时挂载。连接类型选项消费同一快照，未选 Scion 不构造表单、不绑定事件、不查询 Scion。`allowed` 仍是部署准入，不代表账号已验证或操作已授权。
- `scion-connection.mjs` 接回实例默认值／建议、账号字段重置、PAT 链接／清空、原生 profile 保存检查及清理。原登录、发现、退出、影响确认、共享连接保存和接入协议继续复用，不新增授权或保存 owner。
- `styles/scion.css` 收拢 Scion 账号、PAT、卡片与历史消息头像专属规则。`style.css` 仍是默认全集静态样式入口。
- 通知仍由原 Workspace 保存草稿、来源和写入版本；成员行、共享 Attention、弹窗导航和通知读写协调器保留。`gitlab-project-*` 名称的仓库选择样式同时服务 GitLab 项目与 Scion 仓库，属于共享 `member-details.css`，单选 Scion 仍需保留；账户摘要、按钮、通知布局、日期控件也是共享资源。共享模块中的平台分派与 Workspace 类型分支不在此批重构。

## 生命周期

- 挂载随能力快照协调，重复读取相同选择不会重复绑定。Scion 被移除或安装／服务身份变化时卸载表单、实例 datalist 和共享输入监听，清空 PAT 及过期的授权视图，关闭 Scion 编辑页；重新挂载使用新的节点。
- 日期输入向原 Settings 的时区／时间输入和共享日期选择器借用注册，卸载时解除注册并关闭活动选择器。共享时区遍历不再固定访问 Scion 节点，无平台 DOM 也可读取设置。
- 仓库搜索在通知详情关闭、导航失效或设置卸载时清理防抖、AbortController 和只读回填代次；即使传输未及时响应 abort，旧结果也不能填入新节点。原成员／连接版本与 Workspace 作用域检查保留。
- 卸载保留共享 Attention 节点，继续使用原弹窗关闭及返回协议。页面挂起或能力变化不重放登录／退出／配置，不把本地视图清理当作取消服务端未结操作。

## 验证

所有平台请求均为受控夹具，没有访问真实平台、模型或日常数据。

| 检查 | 结果与范围 |
| --- | --- |
| 定向 Web 回归 | 385 项通过：Scion 登录／通知／设置、平台可用性、GitLab OAuth、飞书通知、接入／卡片、消息展示、选择／刷新、成员平台和时区 |
| 新增生命周期样本 | 默认全集、仅 Scion、排除 Scion、空选择；移除／恢复、PAT 清空、仓库读取 abort／晚回包、同平台集合跨服务身份清理通过；既有成员与运行 epoch 切换样本保持 |
| Chromium 实际页面 | 桌面 1440×900／手机 390×844 × 默认／仅 Scion／排除 Scion 六组通过。真实 DOM、CSS 和模块图，覆盖连接账号／PAT、Issue 仓库搜索／选择、共享日期选择器、运行中卸载／重挂；排除组无 Scion DOM 或专属请求，无登录／退出／配置写入，未发生 pageerror |
| 既有消息浏览器样本 | `platform_messages_browser.mjs` 的桌面／手机 × selected／disabled／unselected 六组通过，聊天与 Inbox 的图片、历史回退、安全渲染和原节点状态保持 |
| 实际 embed | `go test ./internal/web -count=1` 通过，服务及传递 JS／CSS 引用闭合；显式清单增加两个模块和一份样式，共 121 个资源，已用原生成命令同步 `embed.go` |
| 隔离资源规则 | `cd build && go test ./recipe -run 'Resource\|WebEmbed' -count=1` 通过，默认清单／旧通配符／生成物一致、路径和原／派生漂移保护保持 |

可重跑入口：

```sh
node --test internal/web/tests/web_scion_settings_test.mjs internal/web/tests/web_scion_auth_test.mjs internal/web/tests/web_scion_notifications_test.mjs
node internal/web/tests/scion_settings_browser.mjs .local/acceptance/p5b2a-browser
```

浏览器报告及截图在 `.local/acceptance/p5b2a-browser/`；本轮命令日志与摘要在 `.local/acceptance/p5b2a-20261202/`。截图检查包括手机连接表单和桌面通知设置，没有新增视觉设计。

全量 Web 回归也执行过：最近一次为 1017 项中的 1016 项通过，剩余 `web_browser_test.mjs` 的 `browser Back closes a transient surface; Forward never recreates a write or form` 失败。执行期间工作树中的导航实现及测试正有其他修改（`browser-navigation.mjs`／`web_navigation_test.mjs` 等），此项不属于本批，保留其改动与失败日志，不能据此宣称全量通过。首次全量运行另暴露测试适配中的能力默认补值问题，已撤销全局补值，让旧账号夹具显式提供能力快照；未知／空快照仍按真实生产行为处理。新增代码中的一次仓库读取代次误用在定向测试中发现并已修正。

## 停止点

只声明 Scion 前端切片完成。GitLab／飞书仍静态构造并有混合 DOM／事件，留给 P5b.2b／2c。卡片和消息展示继续复用原贡献；本批没有补做其真实平台验收。

资源清单与 embed 仍为默认全集，Scion 未挂载不代表其 JS／CSS 字节已排除。没有新增运行时 FS、构建变换、裁剪归档、安装、签名、部署或业务迁移；P5b.3b／4 的物理资源及安装联合出口未完成。
