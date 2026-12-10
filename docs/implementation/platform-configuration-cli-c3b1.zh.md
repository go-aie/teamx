# Scion 仓库选择 CLI 薄入口 C3b.1

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 C3b.1。按本次明确选择实施，基于已有 C2／C3a 及其他工作区改动；C2 已通过的三个 Scion 样本保持原结论，不将它们描述为失败或以此宣称调用次数下降。

## 使用与边界

确认 Scion 仓库卡片后，授权配置通知的原请求可使用：

```sh
teamx platforms member notifications \
  --scion-from-selection PICK_ID --result-version RESULT_VERSION \
  --source-seq ORIGINAL_HUMAN_SEQ --notification-version N --enabled true
```

保留准确 `member get` 的通知版本 `N`，明确提供 `0` 才表示未配置；不能缺省、自动更新或在冲突后猜测新值。CLI 读取原不可变选择，核对成员／Room instance、原 human 来源、确认者、状态、结果版本及平台证据，通过 Scion 贡献只提取原仓库补丁。账号和平台版本取自卡片，操作 ID 复用 `selectionApplicationID`。不从当前配置重新拼装，不默认换账号或仓库。

`--scion-from-selection` 与 Gmail 的 `--from-selection` 分开，保留两者不同的观察和业务合同。新命令可携带原 `--enabled`、`--scion-object-type`、`--scion-interval-seconds`、`--scion-backfill-seconds` 或 `--scion-backfill-start`，不允许同时传两种起点。不能覆盖账号、平台版本、仓库或操作 ID，也不能混入旧选择绑定、Gmail 配置、飞书范围或 GitLab 字段。形状错误在读取环境和发 HTTP 前拒绝；平台规则继续经原 validator 检查。

实际 HTTP 仍是原成员通知完整请求，包含原显式通知版本和 Scion 仓库补丁，不携带新的选择字段。schema 1–6、原 writer、账号 Call／lease、来源 fence 和未知提交保护不变。Scion 的原嵌套仓库读取与当前创建身份校验保留；没有新增“选择时创建身份与最终保存严格绑定”的服务端合同，也没有 Gmail 式 `selection status.application` 投影。

每次调用都生成同一原请求。原服务端在读取当前设置、解析相对起点和调用 writer 之前，先按原 ID／成员／来源／输入检查原回执；相同输入返回历史 completed／failed／unknown，改变选项则冲突。相对起点只由原 owner 在首次接纳时冻结。应答丢失或 unknown 后先按错误中的 operation ID／原 source seq 查询，不能修改选项、刷新版本或换 ID 绕过。已有旧完整命令保存同来源时，新入口得到带旧回执 ID 的明确冲突，不另建写入。

CLI 不 acknowledge 选择、不开启工具、不消费 Inbox；人类 Workspace 勾选继续由原通知保存及 Workspace owner 接续，结果独立报告。原完整命令和纯开关保持可用。

## 帮助与验证

Scion 的 provider 帮助、configuration 正文和 selection 工作流已更新；新示例沿用 `MemberExample` 声明，经真实 parser／隔离 HTTP／原 writer 验证。仅编入 Scion 原仓库选择转换时注册参数；其他 provider 帮助不显示它。新增回调位于原内部 `LegacyMember` 贡献，clone 沿原值复制；未扩展公开 module API 或建立通用选择应用框架。

平台 Catalog、全部内置平台、architecture、guidance 和 extension 的默认测试通过。

```sh
make test TEST_PACKAGES='./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/architecture ./guidance ./extension'

make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestScionSelectionShortCLI|TestPlatformMember|TestGmailSelection|TestScionRepositorySelection|TestScionNotificationWorkspace|TestSelectedGuidance|TestSelectedProvider|TestTaskGuidance'
```

扩大 race 集合的本阶段检查通过，包括新旧命令逐字段 HTTP 等价、原回执、显式 0、设置先保存后的旧观察冲突、旧完整命令同来源冲突及旧回执 ID、成功后另改设置再恢复历史回执、改变选项冲突、网络应答丢失、落盘 unknown／重开恢复、相对起点固定、错误来源／确认者／成员／Room instance、未确认／过期／取消、错误 kind／仓库证据，以及原工具与人类 Workspace 关联的独立失败。帮助过滤、参数出现与未编入适配器、Gmail 新旧路径及同源示例一并验证。

该扩大集合仍有一项当前工作区检查失败：`TestScionRepositorySelectionReadableWithoutAdminAndPermissionFailure/true` 收到 HTTP 500，原断言要求权限拒绝为 HTTP 403；单独重跑同样失败。它发生在原仓库选择 submit 路径，本次未修改该测试及原权限映射，也没有放宽断言。当前同时存在 Workspace／进程执行相关工作区改动；这里记录观察，不将本阶段的通过扩大为整个工作区回归通过。

```sh
go test -tags=integration ./internal/room \
  -run '^TestScionRepositorySelectionReadableWithoutAdminAndPermissionFailure$/true$' -count=1 -v
```

新入口、全部同源示例、Workspace 独立失败与 CLI 互斥检查的定向 race 集合通过（23.985 秒）。provider／任务帮助回归、`go vet` 及 `git diff --check` 通过。

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestScionSelectionShortCLI|TestPlatformMemberDeclaredExamplesThroughParserAndWriter|TestPlatformMemberScionSelectionPreservesWorkspaceFailure|TestPlatformMemberFromSelection'
```

包含 Gmail 的一次定向集合还遇到原恢复测试的 continuation 整体相等断言失败，独立 race 连跑三次通过（13.899 秒）。该投影的投递 state／seq 可由正式异步投递推进；断言已改为检查不可变选择、通知模式与 handled version 不变，继续限制 CLI 可访问路由并拒绝 acknowledge 写入，不再把正常投递推进当作 CLI 改写选择。修订后该测试 race 通过（6.493 秒）。生产消费、投递和 acknowledge 实现未改动。

真实模型沿用 `TestPlatformConfigurationScionRealDSH`：同一模型分别执行三个独立的初次接入／人类提交仓库卡片／续办场景，生产 CLI、认证 HTTP、原 schema 4 配置与工具回执，平台事实为模拟 Scion 进程。模型通过实际指引选择新入口；夹具断言续办用了 `--scion-from-selection`、通知和工具各提交一次、配置真实保存、卡片 acknowledge 完成，Workspace 保持原活跃 turn 下的等待状态。该夹具不提供正式输入 MCP，原消息和结果引用由驱动直接提供，不能将它说成完整 Inbox 调度／消费或浏览器验收。

```sh
TEAMX_PLATFORM_CONFIGURATION_MODEL_CONFIG=/absolute/config.toml \
TEAMX_PLATFORM_CONFIGURATION_OUTPUT=/absolute/new-output \
go test -tags=e2e ./internal/room \
  -run '^TestPlatformConfigurationScionRealDSH$' -count=1 -timeout=12m -v
```

首轮私有材料在 `.local/platform-configuration-c3b1-model-20261210-01/`：2／3 通过（32.70／38.62 秒），第一例在查询帮助时把整条示例与 `RESULT_VERSION` 等占位符带入命令并追加 `--help`，真实 parser 拒绝，按参数试错判失败（17.09 秒）。Scion configuration 正文已补充“帮助命令单独运行、提交前替换占位符”；没有放宽 parser，也没有删除失败材料。修订后整组三例重新验证。

第二轮 `.local/platform-configuration-c3b1-model-20261210-02/` 仍为 2／3 通过（37.83／38.65 秒）；第三例（37.49 秒）在卡片确认前使用旧完整命令试开通知，原服务明确要求先选择仓库并拒绝；确认后虽正确使用新入口保存，仍因先前失败请求和两次通知提交判整例失败。指引进一步明确缺仓库／卡片等待时不得提交短开关或完整启用命令，先完成工具及卡片并结束 turn；保留原服务准入与拒绝语义，再次重跑整组三例。

最终 `.local/platform-configuration-c3b1-model-20261210-03/` 同一 `deepseek-v4.1-flash-1017` 三个独立样本全部通过（总测试 126.49 秒）：

| 样本 | 用时 | 通知提交 | 工具提交 | 结果 |
| --- | --- | --- | --- | --- |
| 1 | 35.69 秒 | 1 | 1 | 新入口、原配置、acknowledge 与 Workspace 等待通过 |
| 2 | 38.76 秒 | 1 | 1 | 同上 |
| 3 | 43.56 秒 | 1 | 1 | 同上 |

三例均未发生配置 HTTP 失败或参数试错。首两轮失败保留，不与最终通过样本合并计算。这里证明的是受控平台下真实模型按最终指引完成已交付入口，不宣称原完整命令必然失败、查询次数下降或真实平台／打包验收完成。

## 阶段范围

本阶段消除确认后的仓库、账号及稳定 ID 抄写；通知观察版本和接收起点等业务决策仍显式保留。受控平台／真实模型不能替代 C4b 的真实平台接收或 C4c 的打包组合恢复验证。没有部署日常服务、修改正式订阅、恢复历史失败操作或初始化远端仓库。
