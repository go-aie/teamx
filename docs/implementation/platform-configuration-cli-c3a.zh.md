# Gmail 选择结果 CLI 薄入口 C3a

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 C3a，基于当前工作区实施，保留已有 C2、协作及执行改动。

## 已交付行为

编入 Gmail 通知及标签选择能力时，确认卡片后可使用：

```sh
teamx platforms member notifications \
  --from-selection PICK_ID --result-version 1 --source-seq ORIGINAL_HUMAN_SEQ
```

这三个参数必须明确提供。CLI 核对已完成状态、准确结果版本、原成员／Room instance、原 human 来源及确认者，复用 Gmail 的 `SelectionConfig`，编码其类型化配置并通过原 settings codec 检查。账号、平台版本、订阅版本、过滤器和暂停意图全部来自原冻结选择，操作 ID 沿用 `selectionApplicationID`。不读取最新配置拼接，不重新解释接收起点。

新增参数只存在于 CLI。实际提交仍是原 `/v1/platforms/member/notifications` 完整请求，包含原选择引用；schema 1–6、服务端绑定校验、writer、Call／lease、source fence 和 unknown 保护均保持原合同。未增加 HTTP 分支、回执格式、持久字段、缓存或执行器。旧完整 JSON 命令和纯开关继续可用。

`--from-selection` 不接受其他配置参数覆盖，包括显式空值／0、账号、版本、操作 ID、enabled、旧绑定参数或其他平台补丁；这些组合在读取环境／身份前拒绝。等待、取消、过期、错误来源／确认者、错误结果版本、未支持 kind、缺少原 application 绑定均不提交配置。Scion／飞书／GitLab 沿用原明确完整命令。未编入通知能力的 Gmail 账号版不显示此用法及示例。

原 selection status 的 application 投影已经查询确定性成员操作 ID；只有 `pending` 且没有回执版本时，CLI 才提交原完整请求。已有 completed／failed／unknown 时，读取原 member status，并比较成员、账号、来源、kind 和规范化原始输入后返回单个原回执。ID 相同本身不代表相同业务输入。应答丢失后继续用原 ID 查询；恢复不访问当前配置或再次调用 writer。历史回执不表示当前设置。

CLI 不 acknowledge 选择、不消费正式输入、不启用工具，也不改 Gmail 邮箱。确认结果的 acknowledge 及正式输入结清继续由原 Agent 工作流分别完成。

## 帮助与指引

Gmail 的新示例沿用 C2 的 `MemberExample` 声明，CLI provider 帮助、configuration 正文与 selection 工作流使用同一 argv 渲染。selection 第 5 步不再要求 Agent 手工合并配置 JSON、抄写冻结版本或派生应用 ID；旧完整编辑示例保留。新增参数仅在当前组合实际具有完整原生选择能力时注册；其他 provider 的过滤帮助不显示该能力。

实际 parser／writer 示例回归扩展为十个，包含 Gmail 原完整编辑、工具设置和新薄入口；账号版 Gmail 的指引仅保留其工具示例。

## 验证

平台 Catalog、全部内置平台、Gmail 原生、architecture、guidance、extension 测试通过。Room 定向 race 回归通过（62.702 秒），覆盖所有成员配置、新旧 Gmail 选择命令、设置／卡片双向旧观察冲突、帮助／组合隔离、同源示例，以及已完成／失败／unknown 回执和重开恢复。

新增集成检查记录真实 CLI HTTP 请求，确认字段与原完整请求等价；覆盖首次配置显式版本 0、现有暂停订阅、include／exclude、固定起点、旧 writer 保存后新入口恢复、配置后再次编辑再恢复历史回执、应答丢失及零次重复提交。已有落盘前／原子替换后失败的重启用例进一步核对新入口只查询原 unknown／completed 回执。未确认或被篡改的选择不进入写接口；相同 ID 下不同业务输入不返回成功。最后增加的不同输入回执检查和等待／取消／过期具体诊断分别通过定向 race 复验（2.457 秒、2.415 秒）；e2e 标签编译、vet 和 `git diff --check` 通过。

```sh
make test TEST_PACKAGES='./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/platform/gmail ./internal/architecture ./guidance ./extension'

make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestPlatformMember|TestGmailSelection|TestGmailLabelFilter|TestGmailLabelsSelected|TestSelectedGuidance|TestSelectedProvider|TestTaskGuidance'
```

首轮本地集成仅帮助裁剪夹具失败：直接删除通知源却仍保留原通知声明，不符合 Catalog 合同。已改用真实公开账号版组合验证能力隔离，随后上述 race 集合通过。实现没有放宽 Catalog 校验。

## 模型与浏览器验证

`TestGmailLabelSelectionRealDSHContinuation` 沿用真实 DSH／ACP、生产 CLI、正式 `inbox_read`、真实 HTTP／原配置回执与浏览器卡片，Google 数据为受控 metadata。续办指令只要求读取当前 Gmail 工作流并按其执行；测试断言模型实际使用 `--from-selection`，没有手工提交 `--notification-config`／旧绑定参数，通知提交恰好一次，原回执完成、选择 acknowledge 和正式输入均结清。

复验需可读取的 runtime／models 配置和全新输出目录：

```sh
TEAMX_GMAIL_SELECTION_MODEL_CONFIG=/absolute/config.toml \
TEAMX_GMAIL_SELECTION_MODEL_OUTPUT=/absolute/new-output \
go test -tags=e2e ./internal/room \
  -run '^TestGmailLabelSelectionRealDSHContinuation$' -count=1 -timeout=10m -v
```

默认验证新薄入口；对照旧完整请求时额外设置 `TEAMX_GMAIL_SELECTION_MODEL_PATH=legacy`。两条路径使用同一模型、初始暂停订阅、浏览器选择和真实服务；legacy 只是测试指令选择仍合法的旧命令，不是产品降级或另一套服务实现。

首轮私有材料保留于 `.local/platform-configuration-c3a-model-20261210-01/`：模型误把 TEAMX_CLI 当普通命令并改用系统安装版本，另生成卡片 ID，未达到原 ID 创建断言。该样本未通过。夹具创建阶段现与正式 Agent 一样提供公共指引，并明确使用继承的 `"$TEAMX_CLI"` 和原 ID；未修改产品权限或配置合同。

第二轮 `.local/platform-configuration-c3a-model-20261210-02/` 通过（35.56 秒），确认短入口、一次通知提交及正式输入结清。随后扩展新旧路径对照：`compare-20261210-short-1/`、`-short-2/` 通过，第三例把完整 `platforms/selection/PICK_ID` 资源引用误当操作 ID，虽随后纠正并保存，仍按“不得参数试错”判失败。原始材料均保留在 `.local/platform-configuration-c3a-compare-20261210-*/`。Gmail 指引已明确提取末尾 32 位 ID，修订后整组重跑；不放宽参数 parser 或把资源路径当 ID 接受。

修订指引后的新入口三例均通过；新旧对照使用同一 `deepseek-v4.1-flash-1017`，私有材料位于 `.local/platform-configuration-c3a-final-20261210-{short,legacy}-{1,2,3}/`。旧路径第二例未通过：模型把 initial_draft 的旧过滤器抄入完整 JSON，而非浏览器最终确认的 draft；拒绝后重复提交，并误诊为接口不支持选择绑定，随后去掉绑定再提交。该样本三次通知请求、错误归因和解绑尝试全部保留，不能算原确认结果保存成功。新入口不接受这种配置覆盖，也没有删除绑定的降级路径。旧路径成功样本证明原合法完整请求仍有效，失败体现旧手工拼装的模型负担，不修改原合法协议来掩盖该样本。

最终新入口 3/3 通过，旧完整命令 1/3 通过。旧路径第三例漏抄 config 内必需的 platform_id，拒绝后试探完整资源引用、重复提交，最终修正完整 JSON 后保存；acknowledge 又误带 --json。该例同样因参数试错判失败，不能用最终口头成功掩盖中间失败。两例基线失败没有促使产品放宽原校验；新入口三例直接由 CLI 生成完整请求并通过。共同入口／指引曾暴露的资源引用问题已修正，并重跑新入口整组三例。

| 独立样本 | 结果 | 平台查询 HTTP | 通知提交 HTTP |
| --- | --- | --- | --- |
| 新入口 1 | 通过 | 5 | 1 |
| 新入口 2 | 通过 | 11 | 1 |
| 新入口 3 | 通过 | 7 | 1 |
| 旧完整命令 1 | 通过 | 6 | 1 |
| 旧完整命令 2 | 失败（保留） | 11 | 3 |
| 旧完整命令 3 | 失败（保留） | 8 | 3 |

查询只计 Skill、平台列表、member get/status 和 selection status；包含 CLI 内部必要的选择读取，以及原回执不存在时的合法查询。每例另有 selection start、acknowledge 各一次；浏览器交互轮询、测试驱动的人类提交、正式输入 MCP 和 send 不计入此表。模型命令与完整请求计数保存在各例 create-result.json、continue-result.json、report.json。新入口三例分别用时 37.45／41.92／38.38 秒；旧路径三例分别为 33.54／54.71／60.59 秒。未通过例不能归入通过样本。

这里没有宣称 HTTP 查询次数下降；消除的是原九项完整请求参数中的 JSON 合并、重复账号／观察值及应用 ID 抄写。新命令只需三个定位参数，仍保留必要读取与结果恢复。

## 阶段边界

本阶段消除的是**人类确认卡片之后**的完整配置请求拼装；创建卡片前的原配置观察、冻结 context 和初始草稿保持现有合同。本地和受控模型验证不替代真实 Google 接收、正式服务调度恢复或打包 CLI／服务兼容验收。C4a／C4b／C4c 仍按方案分别完成；本轮没有变更正式订阅、恢复历史失败操作或部署服务。
