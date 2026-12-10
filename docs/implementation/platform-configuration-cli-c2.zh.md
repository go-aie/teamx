# 平台配置 CLI：轻量帮助、同源示例与使用验证

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 C2，基于当前工作区，保留既有协作、执行与文档改动。

## 已交付行为

成员配置帮助继续从原 `ConfigureFlags`／`ConfigureMemberFlags` 注册结果取得名称、类型和说明。普通帮助展示公共字段、总开关与完整编辑；`--provider PROVIDER --help` 展示公共字段、该平台字段与主要合法示例（置于参数列表前），`--help-all` 显示全部已注册参数。原生配置及选择绑定字段仅在对应能力存在时展示；Scion 仓库帮助不推荐完整原生配置绑定。帮助不访问环境、凭据、身份接口或平台，未编入的 provider 明确拒绝。

成员配置命令显式注册帮助参数，因此 `--help --provider scion` 与 `--provider scion --help` 的结果相同。写命令即使传入空的 `--provider=` 也在请求前拒绝：provider 仍来自原准确账号，没有第二个写入路由来源。各原参数收集器单独注册后归入原 FlagSet，重复参数归属返回错误。

公开 `guidance.Platform.MemberExamples` 只声明既有成员命令的 action、说明和 argv。CLI 帮助和 Catalog 任务正文共用同一渲染；主要 Scion、飞书、GitLab 配置正文移除重复手写的成员命令。Catalog 深复制示例及 argv，拒绝未支持的 action／畸形声明；测试替换合法 fixture 占位符后，通过真实 CLI parser、隔离 HTTP 与原 writer 验证全部九个通知／工具示例及原回执重试，不执行 Markdown 或用户文本。

`platforms skill --provider PROVIDER --topic configuration` 组合一次公共边界、接入／配置、工具、选择与恢复正文，以及该平台的原任务和同源示例。其他 topic 与完整 Skill 同样支持 provider 过滤。没有先读完整多平台指引的要求；部署禁用时只返回原不可用原因，不追加该平台登录、配置步骤或示例。原成员准入、未选模块隔离、未知 topic 拒绝和 64 KiB 输出上限保持。

公共 Agent guide、usage Skill、平台帮助和选择正文同步读取入口。实际模型发现 selection 命令默认输出 JSON，但不接受其他命令的 `--json`；provider 过滤也不能类推到 `platforms list`。现已在共用正文和帮助中明确适用范围，保持现有 parser。工具帮助把首次完整设置置于已有绑定恢复之前；Scion 正文明确 provider 名不是 connection ID、首次设置条件、各步骤独立 ID 和完成后不重复恢复。

本阶段没有 `--from-selection`、新 HTTP 写分支、请求／回执 schema、writer 或持久状态。Gmail 仍使用原完整 JSON／schema 6 绑定；其他平台仍使用原完整补丁。通知、工具、Workspace 和 acknowledge 的结果保持独立。

## 验证

已通过平台 Catalog、全部内置平台、tool、architecture、guidance、extension 包测试；外部 module 的 `TestExternalModuleLocalToolThroughPublicStartup` 通过。九个主要示例实际保存配置／工具，并以相同输入恢复同一回执；Scion 混入旧选择绑定、未知参数和重复参数归属均在 I/O 前拒绝。资源集成测试覆盖全组合、去掉飞书、空组合、provider／topic 过滤、部署禁用与错误成员。

扩大 race 回归通过（89.095 秒），沿用 C1 明确排除的既有 `TestScionRepositorySelectionReadableWithoutAdminAndPermissionFailure`；覆盖成员配置、原总开关、原 Gmail 选择绑定、选择、通知／Workspace、诊断与指引。最后新增／修改的帮助、示例及资源集合另行 race 复验通过（9.017 秒）。最终加入 Workspace 前置失败保持用例后的定向 race 再次通过（10.025 秒），另一次含原 Workspace 集合的回归通过（20.505 秒）。既有失败单项本轮复核仍为期待 403、实际 500（2.503 秒），没有把它当成本次帮助改动导致的新失败或已修复。e2e 标签编译及 `git diff --check` 通过。

```sh
make test TEST_PACKAGES='./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/platform/tool ./internal/architecture ./guidance ./extension'

make test-race TEST_PACKAGES=./internal/room \
  TEST_FLAGS='-skip=^TestScionRepositorySelectionReadableWithoutAdminAndPermissionFailure' \
  TEST_RUN='TestPlatformMember|TestScionMember|TestGmailSelection|TestPlatformSelection|TestScionRepositorySelection|TestScionNotificationWorkspace|TestSelectedGuidance|TestSelectedProvider|TestTaskGuidance|TestAPIDiagnostics|TestAgentCommandHelp'

go test -tags=integration ./boot \
  -run '^TestExternalModuleLocalToolThroughPublicStartup$' -count=1

make test-e2e-check TEST_PACKAGES=./internal/room
```

## Scion 真实模型调用

`TestPlatformConfigurationScionRealDSH` 使用同一个配置模型，执行三次独立初始 fixture。每次从原 human 接入请求开始，由模型读取实际指引、复用准确账号、创建仓库卡片及配置工具；测试驱动扮演人类，选择仓库并勾选关联 Workspace，再把准确结果引用提供给新的 DSH Session。模型必须查询原结果、保存通知、核对原结果、acknowledge，并以 `send` 发布实际结果。每例只允许一次通知写入和一次工具写入；参数试错、替换账号／来源、缺少真实配置或未处理结果均不通过。

夹具持有实际 MemberAgent 的受控运行 turn，模拟生产中模型仍在执行的状态；核对通知保存后，原 Workspace owner 持久关联同一订阅且维持 `pending`，不在活动 turn 中切换服务。该模型测试在这一步结束；实际初始化／克隆与服务切换仍由原组件测试及后续 C4 验收覆盖。DSH／ACP、生产 CLI、execution credential、HTTP、原配置／回执及 Workspace owner 都实际运行；Scion 身份、仓库及分支来自模拟原生子进程，没有真实平台业务写入。原 human 输入及 continuation 由驱动直接提供，本测试不证明正式输入消费、自动唤醒或调度器恢复。

复验需要可读取的 runtime／models 配置和全新输出目录，不修改源配置：

```sh
TEAMX_PLATFORM_CONFIGURATION_MODEL_CONFIG=/absolute/config.toml \
TEAMX_PLATFORM_CONFIGURATION_OUTPUT=/absolute/new-output \
go test -tags=e2e ./internal/room \
  -run '^TestPlatformConfigurationScionRealDSH$' -count=1 -timeout=18m -v
```

输出保存各例 `create.json`、`continue.json`、`report.json` 和私有 Session 材料；报告包含模型、命令轨迹对应的 HTTP 请求／状态、请求计数、真实成员配置、Workspace 和公开反馈。

最终三例全部通过（110.72 秒），模型统一为 `deepseek-v4.1-flash-1017`，私有证据在本地 `.local/platform-configuration-c2-model-20261210-07/`。逐例核对公开反馈，均区分通知／工具已保存与工作仓库尚未克隆。

| 独立样本 | 平台列表 | member get／status | selection start／status／ack | Skill 读取 | 通知／工具提交 | 合计 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 2 | 3／1 | 1／2／1 | 3 | 1／1 | 15 |
| 2 | 2 | 3／1 | 1／2／1 | 2 | 1／1 | 14 |
| 3 | 2 | 2／0 | 1／2／1 | 2 | 1／1 | 12 |

合计只计模型发出的 `/v1/platforms/` HTTP 请求，不含离线帮助、执行身份读取、测试驱动的人类提交、`send` 和断言查询。每例的两阶段命令轨迹均保留，无参数试错或新 ID 盲写。读取准确来源、选择结果和当前设置是必要观察，不当作重复拼装。

前六轮失败及调试材料保留在本地同前缀 `-01/` 至 `-06/`，没有覆盖：

- 第一轮夹具未说明输入桥边界，模型探测了本地 Session 状态；后续明确驱动直接提供完整 human／结果引用。
- 第二轮暴露 selection `--json` 误用。后续样本还暴露 provider 名误当 connection ID、`--enable` 拼写猜测和首次工具设置误用短恢复；通过帮助顺序、前置示例和适用范围正文修正后重新验证整组三例。
- 第三／四轮外部 DSH 没有对应的活动成员 turn，Workspace 正常认为空闲并切换服务，旧身份失效。随后使用受控活动 MemberAgent 核对等待边界。
- 第五轮尝试把纯受控成员 Session 扩大为 Workspace 完整切换证明，因缺少原 DSH 正常关闭证据而得到 `cleanup_failed`。该夹具不能提供这种结清证明，因此最终模型测试只验证 turn 内的真实等待状态，保留完整切换为独立验收；没有伪造证明、放宽生产 gate 或忽略 403。另以显式分支读取失败的组件用例验证 Workspace 失败仍保留通知、工具和原意图。
- 第六轮检查器把读取 DSH 命令输出 spill 文件误判为无关文件读取；现只允许恢复该类临时输出，Session／凭据文件仍拒绝。该样本还暴露 `platforms list --provider` 猜测，已明确过滤参数的适用入口。

## 剩余负担与阶段边界

Scion 保留的手工字段是已确认仓库名、当前平台／订阅观察版本、原 source seq、各步骤稳定 ID，以及明确请求的类型／接收起点。它们都是当前合法完整命令的必要输入；没有增加选择绑定或改用最新观察绕过冲突。最终三例在保留这些字段时均无参数试错，未证明需要额外 Scion 简短入口。因此本轮不进入 C3b.1，推荐直接按已交付范围进入 C4；后续出现新的明确负担时再独立评估。

Gmail 完整 JSON 仍有机械拼装，C3a 继续是按需候选；本次只验证其帮助和既有 parser／writer，没有做 Gmail 真实模型验收。飞书与 GitLab 同样保持既有完整路径，不宣称已增加短入口。

C4 的组合／浏览器／真实平台及打包兼容验收保持独立；本轮没有修改正式订阅、恢复历史失败操作、初始化远端仓库或部署服务。
