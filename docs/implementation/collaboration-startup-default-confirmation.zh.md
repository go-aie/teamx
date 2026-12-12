# 协作默认启动确认

新协作默认使用原「开始协作开发」卡片。用户可以核对或调整交付方式、子任务合入方式、最终目标分支、最终集成和验证任务及并行数量，再点击「开始协作」或「取消」。等待或取消不创建协作 Room、Workspace 或 claim。

后端 `collaboration launch` 在没有已受理启动记录时默认准备卡片。工具输入新增布尔参数 `start_immediately`，仅原人类请求明确要求“按默认设置直接开始”等即时启动时由 Agent 传 true；省略或 false 均展示卡片。它属于会话请求，不加入持久交付策略，也不赋予最终合入或部署权限。`confirm_start=true` 仍优先要求确认；即时启动无法唯一确定最终任务时继续使用卡片。

已经保存的启动卡片优先于即时启动参数；取消、换 ID 或直接 create 均不能绕过原卡片。准备卡片前及保存前也检查同源已受理启动，防止给已有结果创建第二张卡片。已创建的历史协作沿用原初始化、Workspace、Lead 和 dispatch owner，不因新的默认规则增加确认或重置人工暂停。确认动作继续使用原卡片和版本，执行流程及前端卡片复用现有实现。

CLI help、Agent guide、usage/platforms/Scion 指引及用户说明同步上述规则。Agent 在启动输入 JSON 的 `message` 中提供简短引导，与原卡片组成同一条回复；收到 `awaiting_confirmation` 后直接结束源回合，不再发送提示、文字确认或轮询。引导持久化与导航修正见[启动卡片引导与跳转](collaboration-startup-guidance.zh.md)。收到 `dispatch_enabled` 后仍立即发送原房间链接。

## 验证

后端覆盖默认最简请求、完整参数、省略或显式 false、强制确认、账号选择后仍待启动确认、即时启动、歧义任务、待确认或已取消的防绕过、原卡片确认后恢复及暂停、历史启动恢复。执行／预检测试显式选择即时启动，继续核对原权限、仓库及代码能力门禁。

浏览器验收从真实认证 CLI 的默认启动请求建立卡片，再在真实 Manager HTTP 上检查桌面及 390px 布局、选择、拒绝、原 ID／版本重试、刷新恢复及取消。平台事实使用隔离合成 Scion，不执行真实 Hub 业务写入。

已通过：前端定向 28 项；工具、架构和 Web 资源检查；真实 Chromium 默认／明确 auto／旧卡片三组（31.160s）；Room e2e 标签编译。复验入口：

```sh
node --test internal/web/tests/web_collaboration_startup_test.mjs internal/web/tests/web_collaboration_presentation_test.mjs
make test TEST_PACKAGES='./internal/platform/tool ./internal/architecture ./internal/web'
TEAMX_COLLABORATION_UI_BROWSER=1 make test-integration TEST_PACKAGES=./internal/room TEST_RUN='^TestCollaborationStartupCardBrowser$'
make test-e2e-check TEST_PACKAGES=./internal/room
```

最终扩大 Room race 回归通过，涵盖启动／取消／历史恢复、账号选择、代码门禁、实际帮助示例和 Agent 指引。确认测试使用原 Manager epoch；合入模式测试夹具在管理锁内替换平台目录，避免与已有源 Agent 的指引读取并发。完整日志保存在本机 `/tmp/teamx-default-startup-final-race.log`。此前一轮因磁盘空间不足未完成编译；经格式、时间、inode 和进程占用核验，仅清理了 51 份超过一天、可重建的 Go 编译缓存归档，约 7.096 GiB，随后重跑通过。

```sh
go test -race -tags=integration ./internal/room \
  -run 'TestCollaboration(Launch|Conversation|DefaultCodePolicy|Startup|PlanRepository|EmptyRepository|LeadLaunch|DeletedLaunch|MergeMode|StdinHelp)|TestCodePolicyConversation|TestCodeEntrySelected|TestScopedHelp|TestUsageSkill' \
  -count=1 -timeout=8m
```

本轮未执行真实模型／真实平台端到端或安装升级验收。不升级 macOS 或 Linux 日常服务，不迁移已有 Room 或 Session。前端卡片和后端执行流程未重做；已有 Session 通过当前 CLI help 读取新规则，冻结的历史提示词不被改写。
