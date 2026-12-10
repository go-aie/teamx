# 飞书群选择 CLI 薄入口 C3b.2a

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 C3b.2a；基于已有 C2、C3a、C3b.1 和其他工作区改动，按本次明确选择实施。

## 使用与边界

人类确认飞书群卡片，且原请求授权后续通知配置时，可使用：

```sh
teamx platforms member notifications \
  --lark-from-selection PICK_ID --result-version RESULT_VERSION \
  --source-seq ORIGINAL_HUMAN_SEQ --notification-version N \
  --lark-selection-mode add
```

`--lark-selection-mode` 必须明确为 `add` 或 `replace`。`add` 添加已选群，保留未选群；`replace` 生成原 `groups.scope=specified` 和完整列表补丁，要求人类明确授权完整替换，且卡片包含跨页在内的完整目标列表。未勾选不构成移除授权；意图不明确时先澄清，不能由 CLI 猜测。已有全群范围不能通过 `add` 暗改成指定群；原 owner 继续返回冲突。

`N` 来自准确成员通知的原观察，显式 `0` 才表示未配置；缺失或读取失败不等于 0，冲突后不能自动刷新。CLI 共用原选择读取，检查原 Room instance、成员、human 来源、确认者、完成状态、结果版本及平台证据；飞书贡献负责把非空群选择转换成原范围补丁。账号／平台版本、群列表、卡片明确选择的消息模式从不可变结果取得，操作 ID 复用 `selectionApplicationID`。

卡片省略消息模式时保留原模式／提及条件；明确选择时沿原规则应用。新命令允许原 `--enabled`、`--group-enabled`、`--group-at-me`、`--group-at-all`、`--private-enabled`，其余编辑继续使用完整命令。添加群原本会启用群接收；替换本身不会开启暂停的群分支，需要时显式提供 `--group-enabled true`。私聊默认保留；原请求要求“只接收这些群”等整体独占接收时，仍需 `--private-enabled false`。总开关、暂停分支和首次接收起点继续由原 owner 判定，不隐式唤醒未请求来源。

不允许覆盖账号／平台版本／群／操作 ID／卡片消息模式，不混用其他范围 ID、私聊范围、Gmail 完整配置、Scion、GitLab 或旧选择绑定参数。互斥、必需参数、明确添加／替换及添加与停用群的矛盾在读取环境／HTTP 前拒绝。账号选择、空选择、私聊或错配的群证据、未完成／取消／过期结果均不能应用。

## 原链路与恢复

HTTP 仍提交原 `/v1/platforms/member/notifications` 完整请求：显式通知观察版本、账号／平台版本、稳定操作 ID、原来源及范围补丁。服务端收到的请求与对应完整命令逐字段相同；仍生成原 schema 1 回执，不包含 CLI 选择字段。不增加服务端分支、持久字段、格式版本或另一套 writer；原账号 Call／lease、来源 fence、远程会话验证及最终观察复查保持。

重试稳定重建同一原请求，服务端先核对原回执，再决定是否准备或写入。相同输入恢复 completed／failed／unknown；改变选项或添加／替换意图按原输入比较冲突。旧完整命令已占用同来源时，短入口返回包含旧回执 ID 的来源冲突，不绕过已有操作。历史回执恢复不会覆盖后来另行保存的设置。

应答丢失时错误保留原操作 ID／来源；先查原成员操作，不能换 ID、改选项或刷新观察重放。完成回执落盘失败导致的 unknown 继续由原 owner 保护；重开后恢复原记录，保留订阅身份、版本和基线。CLI 不消费 Inbox、不 acknowledge 选择、不开工具或 Workspace；选择后续处理与工具结果独立。

本入口保持原直接编辑路径的服务端保障，不新增 Gmail 式持久选择绑定或 `selection status.application`。人类授权及最新意图仍需按原工作流核对；稳定 ID 本身不是授权证明。

## 帮助与验证

飞书 configuration／selection 正文已更新；provider 帮助与任务正文从同一 `MemberExample` 声明取得新示例，经真实 parser、隔离 HTTP 和原 writer 验证。只有编入原飞书范围转换贡献时注册新参数，其他 provider 的帮助不显示它；帮助读取无环境／凭据／网络访问，参数位置不影响过滤。

平台 Catalog、内置平台、architecture、guidance 和 extension 默认测试通过：

```sh
make test TEST_PACKAGES='./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/architecture ./guidance ./extension'
```

新入口及相关帮助／同源示例的定向 race 集合通过（24.615 秒）：

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestLarkSelectionShortCLI|TestPlatformMemberDeclaredExamplesThroughParserAndWriter|TestPlatformMemberProviderHelp|TestPlatformMemberFromSelection|TestScionSelectionShortCLIShape|TestScionSelectionShortCLIHelp'
```

覆盖新旧命令逐字段 HTTP 等价及回执等价、显式观察 0、参数缺失与覆盖的无 I/O 拒绝、未选群／私聊保留、完整替换、全群切换到指定群、暂停群不被唤醒、整体独占的显式私聊停用、卡片消息模式与提及条件、轮询间隔／接收起点／订阅身份及私聊采集游标保留；另覆盖旧观察、旧完整命令同来源冲突、改变选项冲突、错误 kind／群证据／成员／来源／确认者、丢失应答、落盘 unknown／重开恢复，以及恢复历史回执不覆盖后来设置。路由检查禁止附带 acknowledge／工具等写入。

首轮扩大集合发现新增说明使完整多平台指引超过原 64 KiB 上限，`TestTaskGuidanceKeepsRecoveryAndReuseContracts` 及完整资源读取回归失败。已压缩本次新增正文的重复说明，保留原流程与资源上限；最终完整组合为 65,092 字节（上限 65,536），未扩大限制或删除原平台规则。

修订后扩大 race 集合通过（95.399 秒），包含全部成员配置、各平台选择、Gmail／Scion 新旧薄入口、provider／任务指引及资源组合读取；平台 Catalog 和飞书默认测试亦重新通过。

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestLarkSelectionShortCLI|TestPlatformMember|TestPlatformSelection|TestGmailSelection|TestScionSelectionShortCLI|TestSelectedGuidance|TestSelectedProvider|TestTaskGuidance'

make test TEST_PACKAGES='./internal/app/platforms ./internal/app/builtinplatforms/lark'
```

`git diff --check` 通过。完整集成构建的 `go vet` 报告未改动文件中的既有 unkeyed struct literal 告警：飞书 `read_routes.go` 的三处 `ToolReadRoute`，以及 `platform_lark_image_send_integration_test.go`、`room_action_images_integration_test.go`、`room_attachment_materials_integration_test.go` 和 `room_attachments_integration_test.go` 中的六处 `Author`。未顺带修改这些文件；关闭这一类检查后的其余 vet 分析通过，不能据此声称完整 vet 零告警。

```sh
go vet -tags=integration -composites=false \
  ./internal/room ./internal/app/platforms ./internal/app/builtinplatforms/lark
```

## 阶段范围

本阶段验证使用隔离持久状态及模拟飞书进程，不修改正式账号或通知配置，不部署日常服务。真实模型、真实飞书接收和打包升级组合验收分别留在 C4 的对应轨道；既有 Scion 模型证据不作为本飞书入口的模型验收结果。
