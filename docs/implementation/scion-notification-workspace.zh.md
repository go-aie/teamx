# Scion 通知首次接入时关联工作仓库

对话仓库选择卡片和「成员 → 平台 → Scion → 通知详情」在会话首次接入 Scion 通知、尚无工作仓库且全体成员使用默认目录时，默认勾选「同时设为工作仓库」，用户可以取消。单聊为助理准备工作副本，群聊为全体成员准备独立副本。已有仓库、指定目录、已接入 Scion 通知或已有待处理关联时不再提供新选项。

勾选结果由人类提交，独立持久化为当前空间的仓库关联意图。Agent 不能通过选择草稿设置或修改该选项。仓库选择本身不保存通知；后台在同成员、同账号、同仓库的通知实际保存且当前执行结束后，复用既有 Workspace 校验、操作记录、克隆、Session 切换和恢复流程。仓库类型为 Scion，连接沿用原选择，使用核实后的默认分支；首次关联保留旧普通目录及文件。

通知与工作仓库分别展示结果。校验失败保留通知，可单独重试工作仓库；已进入 Workspace 操作的失败仍须遵守原现场检查与重试规则，不自动清理 `.clone-pending` 或重放克隆。关联意图和操作 ID 经刷新、重启保留，完成后的轮询不会再次初始化；暂停通知不解除仓库。延迟执行前重新核对工作区版本、成员集合、连接及原生仓库身份，发生变化时停止关联，交由用户核对当前仓库设置。

旧通知和旧选择没有该意图，不自动关联，也不需要迁移；工具授权保持独立。未扩展多项目通知或逐成员仓库模型。

验证命令：

```sh
go test -race -tags=integration ./internal/room \
  -run 'TestScion(Notification|RepositorySelection|Member|Workspace)|TestPlatformSelection' \
  -count=1 -timeout=3m
node --test internal/web/tests/web_scion_notifications_test.mjs \
  internal/web/tests/web_platform_selection_test.mjs \
  internal/web/tests/web_member_platforms_test.mjs \
  internal/web/tests/web_member_notifications_test.mjs \
  internal/web/tests/web_platform_connect_test.mjs
TEAMX_SELECTION_BROWSER=1 go test -tags=e2e ./internal/room \
  -run '^TestScion(NotificationWorkspaceBrowser|RepositorySelectionBrowser)$' \
  -count=1 -v -timeout=2m
```

后端覆盖全成员副本、旧文件保留、校验失败后的独立重试和重启恢复、无勾选时不关联、拒绝 Agent 伪造勾选及工作区变化后的拒绝覆盖。前端回归覆盖默认选中、取消后刷新保留、群聊说明和独立状态／重试。Chromium 验证对话卡片、手动详情、桌面／手机、刷新恢复及手动保存后的实际 Workspace 完成；Scion CLI 和模型组件使用隔离 fixture，没有配置正式通知、访问真实 Scion 服务或部署。
