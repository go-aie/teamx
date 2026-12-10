# 平台配置 CLI 与 Agent 指引统一方案

状态：C1、L1a、L2a、L1b、L2b 已实施，L3 隔离组合验收通过；验证及边界分别见 [C1 实施记录](implementation/platform-configuration-cli-c1.zh.md)、[L1a 实施记录](implementation/collaboration-verification-diagnostics.zh.md)、[L2a 实施记录](implementation/collaboration-launch-status.zh.md)、[L1b 实施记录](implementation/collaboration-repository-preflight.zh.md)、[L2b 实施记录](implementation/collaboration-launch-intent.zh.md)和 [L3 验收记录](implementation/collaboration-launch-acceptance.zh.md)。C1 的一项既有回归失败及 L2a 扩大 race 中一项未稳定复现的清理失败分别保留在实施记录，其余单元尚未实施。本文不授权修改运行配置、恢复失败操作或部署服务。

基准：2026-12-10 工作区，HEAD `9898235` 加当时已有改动。设计依据是当前成员配置、选择卡片、平台贡献和回执代码；实施前须复核相关文件，保留其他工作区改动。

补充范围（2026-12-10）：第 12 节记录 Epic 协作发起失败的进一步定位，并规定必要的仓库前置诊断、帮助、阶段结果与恢复改进。原平台配置主线保持不变，协作补充分单元实施。

评审收紧（2026-12-10）：帮助层保持轻量；新选择入口只规范化输入；schema 7 只在统一存储边界处理，旧业务路径不识别新格式；协作状态查询从原恢复函数拆出纯读取。诊断与协作恢复改进可以先交付，不以新回执格式为前提。

## 1. 结论与范围

推荐在现有配置流程上收拢操作合同：**总开关、应用已确认的选择、直接编辑分别有清楚的入参；CLI 帮助与平台指引从同一命令声明取得语法和示例；服务端继续负责身份、观察版本、回执和最终写入。**

本次解决的是 Agent 选择操作、组合参数及恢复结果的负担。保留平台业务差异，不建设统一表单语言、通用工作流引擎或新的配置执行器。

必须交付：

1. 对当前 Scion 参数混用给出具体错误，修正通用帮助和平台指引中的适用范围。
2. 为已确认的配置选择提供简短提交方式，由服务端解析选择结果，减少重复抄写平台、原生对象和操作 ID。
3. 帮助、参数组合检查和可执行示例使用同一份命令声明；领域规则继续由平台实现校验。
4. 飞书、GitLab、Scion、已选择编入的 Gmail 分别接入适合自己的路径，覆盖组合、恢复和真实 Agent 行为。
5. 修复 Epic 协作发起中“业务前置失败被误报为参数错误”和“部分创建后被当作未执行”的问题，补齐来源 Agent 可用的原结果查询；详见第 12 节。

不包含：更改通知采集范围和默认偏好、自动初始化远端仓库、重写账号登录、通知／工具跨步骤事务、自动确认选择、重写既有 Workspace 执行器、批量迁移运行数据。工具首次设置继续沿用现有完整命令；本次统一其帮助和诊断，不额外设计另一套工具接入协议。第 12 节只调整协作的前置检查顺序、诊断及原操作恢复，不扩展任务分支发布、merge 或部署授权。

### 1.1 复杂度上限与不变的核心链路

本方案按以下边界评审实现；违反其中一项应缩小设计或停止该单元，不能以“统一接口”为由扩展核心：

| 边界 | 允许的增量 | 不引入的机制 |
| --- | --- | --- |
| 帮助与命令 | 原参数注册、少量固定用法、示例和适用范围 | 通用条件表达式、权限规则语言、全 CLI schema 框架 |
| 选择应用 | 解释确认结果并生成原成员请求 | 第二套配置 writer、四种载荷各自的执行／恢复流程 |
| 回执格式 | 统一读写边界解码新信封、校验选择证据 | 在各旧业务分支中追加 `schema == 7` 或 `from_selection` 判断 |
| 协作查询 | 读取已有 create、Workspace、control 记录并投影 | 查询时初始化／继续创建、远端探测或后台执行 |
| 协作预检／去重 | 有界只读预检、原创建锁内复查同来源意图 | 新协调器、去重服务、全局 Epic 唯一约束 |

继续使用同一 `configurePlatformMember`、原平台配置转换和 writer、Call／lease、来源约束及未知提交保护；不改 Inbox 正式交付／消费／acknowledge、Room 调度、MemberAgent、Session 结清和任务 claim／续租／释放 owner。选择应用仍不自动 acknowledge，也不顺带开启工具或初始化 Workspace。

## 2. 当前问题及源码证据

### 2.1 已核实的故障

新私信首次接入 Scion 时，账号可用，仓库选择已完成。Agent 随后提交的命令同时包含：

```text
--enabled true
--scion-repository <selected-repository>
--scion-object-type issue
--scion-backfill-start <RFC3339>
--selection-operation-id <selection-id>
--selection-result-version 1
```

前一组属于 Scion 的成员通知补丁；后一组属于已有完整原生配置结果的绑定路径。当前 `validPlatformMemberInput` 对带 `selection` 的请求要求 `notification` 存在且 `enabled` 为空，因此该组合在进入配置保存前即被拒绝。

这解释了当时的状态：工具独立启用成功，通知未创建，勾选的工作仓库关联停在 `waiting_notification`。新建私信本身没有初始化异常；第一次配置需要经过仓库选择，暴露了参数合同混用问题。

这是确定性的请求错误，不能据此推断 Scion 服务不可用。Agent 给出的“疑似写入接口问题、稍后再试”缺少依据。现有记录支持定位这次错误，不构成修复或所有接入场景已验收的证据。

### 2.2 已存在、应继续复用的实现

下列路径相对于仓库根目录。

| 位置 | 当前职责／事实 | 本方案使用方式 |
| --- | --- | --- |
| `internal/room/platform_member_cli.go` | 一个 FlagSet 聚合已选平台字段；通过参数是否出现判断短开关／完整模式；通用帮助同时介绍原生结果绑定 | 收拢三类用法及参数互斥，保留现有命令前缀 |
| `internal/room/platform_member_current.go` | 总开关使用 `observe_current`，服务端生成稳定操作 ID；HTTP 校验区分未出现与显式零值 | 保持总开关语义，不要求先读配置或补版本 |
| `internal/room/platform_member.go` | `configurePlatformMember` 共用来源、准确成员／账号、回执、准备与最终写入 | 唯一成员配置执行入口 |
| `internal/room/platform_member_store.go` | 成员入参与 schema 1–6 回执校验，保留各类配置载荷 | 扩展新提交的耐久证据，保留旧记录读取 |
| `internal/room/platform_selection_application.go` | 已有确定性 `selectionApplicationID`、应用状态投影及完整原生选择结果校验 | 复用 ID 与查询机制，扩展能力分派 |
| `internal/room/platform_selection.go` | 选择保存原 human 来源、成员、平台版本、不可变结果；支持 schema 1／2 | 继续只保存选择，不把卡片提交变成配置写入 |
| `internal/app/platforms/{selections,notification_application,notification_group,notification_ranges}.go` | 平台声明选择、原生配置转换、聚合或范围配置能力 | 小范围补充配置命令及选择转换贡献 |
| `internal/app/platforms/guidance.go` | Catalog 组合公共规则与选中平台的任务指引，有 64 KiB 上限 | 增加按平台读取，复用现有资源通道 |
| `internal/app/builtinplatforms/*/guidance/` | 各平台配置流程与业务规则 | 保留平台原生规则，移除重复维护的命令语法 |
| `internal/app/builtinplatforms/gmail/label_selection.go` | Gmail 卡片已经冻结原订阅 ID、版本和 base config；Agent 目前手工构造完整配置再提交 | 首先消除这部分机械拼装，保留冻结前提 |
| `internal/room/notification_workspace.go` | 人类勾选的独立仓库关联意图，在匹配通知保存后接续 | 原样复用其等待、失败及重试边界 |

### 2.3 当前平台并非同一种选择结果

| 平台／选择 | 当前结果包含什么 | 当前配置权威 |
| --- | --- | --- |
| Scion 仓库 | 仓库名称、创建身份及人类 Workspace 勾选；没有完整通知快照 | `LegacyMember` 的仓库补丁及原订阅 writer |
| 飞书群 | 已选群及读取证据、消息模式；没有完整通知快照 | `RangeNotification` 的现有成员配置 |
| GitLab 项目 | 项目 ID／路径及事件过滤；没有完整通知快照 | `NotificationGroup` 的 Events／Todos 聚合配置 |
| Gmail 邮件筛选 | 冻结 context、订阅 ID／版本、base config 与可编辑筛选 | `SelectionConfig`、`MemberConfig` 及现有独立来源 writer |
| 各平台账号 | 准确账号选择或安全登录结果 | 后续按原请求分别配置工具和通知，不能直接当作通知范围 |

当前只有 Gmail 的这类原生选择声明 `ResultOperation="member"` 并提供通知 `SelectionConfig`。Scion 的 Workspace contribution 中也有同名 `SelectionConfig`，其职责是仓库关联，不等同于通知选择应用能力。不能仅凭函数名或存在选择卡片就开放结果绑定参数。

## 3. 统一后的操作合同

所有示例均为拟议接口；`teamx` 在 Agent 中表示 `"$TEAMX_CLI"`。占位符来自已验证结果和真实 human 消息，不得自行猜测。新增入口完成前，现有合法命令继续有效。

### 3.1 总开关：保持现状

```sh
teamx platforms member notifications --platform-id ID --source-seq SEQ --enabled true
teamx platforms member tool --platform-id ID --source-seq SEQ --enabled false
```

服务端观察当前准确目标，派生原操作 ID，保留既有来源、范围、基线和工具 grants。总开关不接受选择引用、范围补丁、观察版本或自行生成的操作 ID。缺少首次必需配置时返回明确缺项，不猜仓库、不尝试其他账号。

### 3.2 应用已确认的选择：新增简短用法

继续使用同一 `member notifications` 命令，新增显式的 `--from-selection` 模式：

```sh
# Scion：仓库从选择结果解析；通知版本来自此前对准确成员的观察。
teamx platforms member notifications \
  --from-selection PICK_ID --result-version V --source-seq SEQ \
  --notification-version 0 --enabled true \
  --scion-backfill-start 2026-12-10T00:00:00+08:00

# Gmail：完整配置和观察版本已冻结在卡片中，无需抄写 JSON 或版本。
teamx platforms member notifications \
  --from-selection PICK_ID --result-version V --source-seq SEQ
```

同一语义：在原请求授权下，把该不可变选择结果用于本成员的通知配置。差异只来自结果是否已经包含完整配置，以及原请求还有哪些明确的业务选项。

参数规则：

| 参数 | 处理 |
| --- | --- |
| `from-selection`、`result-version`、`source-seq` | 必填，绑定准确结果与原 human 来源；保留显式结果版本，防止把草稿版本当作结果版本 |
| `platform-id`、`platform-version` | 从原选择恢复，本模式禁止调用者重复覆盖 |
| `operation-id` | 由现有 `selectionApplicationID(PICK_ID,V)` 生成，禁止自选 |
| `notification-version` | 对 Scion／飞书／GitLab 的部分结果必填，显式 0 表示未配置；对已冻结的 Gmail 结果禁止重复提供 |
| 选中的仓库、群 ID、项目 ID／路径、完整配置 JSON | 从保存结果恢复，禁止重复提供或替换 |
| `enabled`、初次接收时间等业务选项 | 由该平台、该选择 kind 的能力声明列出；未声明即拒绝。完整配置结果不接受覆盖 |
| Workspace 勾选 | 只读取现有 human 保存的关联意图；本命令不新增开关，不接受 Agent 伪造 |

不新增 `selection apply` 写命令，避免把选择服务变成第二个配置 owner。`selection status` 继续查询选择及关联操作；`selection acknowledge` 继续只确认结果已处理。

### 3.3 直接编辑：保留必要的观察前提

用户给出准确仓库、项目或会话且不需要卡片时，保留现有完整用法：

```sh
teamx platforms member notifications \
  --platform-id ID --platform-version V \
  --notification-version N --operation-id STEP_ID --source-seq SEQ \
  --enabled true --scion-repository OWNER/REPO --scion-object-type issue
```

这一路径继续使用原类型化参数或独立来源配置 JSON。完整替换和范围编辑必须保护准确订阅的观察版本；不以“少传参数”为由让服务端自动取最新版本并覆盖旧观察。

本期仅对选择结果能够唯一确定的值自动解析。直接编辑的业务操作 ID 仍由调用者稳定提供；不设计任意补丁的自动 ID 推导或隐式 CLI 缓存。

### 3.4 用法选择及兼容参数

CLI 在构造 HTTP 前明确区分 `switch`、`from_selection`、`edit`。不再仅靠“出现一个版本字段就是完整模式”解释所有新入参。已有短／完整命令的判断保持兼容，但进入共同的模式检查函数。

旧 `--selection-operation-id`／`--selection-result-version` 只作为当前合法完整原生配置协议的兼容入口；帮助标明其限制，不作为常规接入示例。禁止把它们与 Scion 仓库补丁、飞书范围参数或 GitLab 项目参数混用，也禁止与 `--from-selection` 并用。

## 4. 帮助、指引和校验的共同来源

### 4.1 贡献位置及最小声明

参数名称、类型和基本帮助继续由 `ConfigureFlags`、`ConfigureMemberFlags` 等现有收集器注册到 FlagSet，保留这一份语法来源。Catalog 只在已有贡献旁补足支持的用法、provider／selection kind、参数分组和示例 argv，不另建字段定义表或全局 provider 能力表。

轻量声明只承担两类新增消费者：按平台／用法筛选帮助，以及把同一示例插入指引并交给真实 parser 校验。参数详情从实际注册结果读取；示例引用未注册字段、重复参数归属或未支持用法时明确失败。工具和协作帮助复用这些有限的表示／渲染函数，不要求它们进入平台通知的贡献模型。

模式互斥与必要字段用少量明确的无 I/O 校验函数表达，不设计任意条件表达式。CLI 校验命令参数的出现情况；HTTP 独立解码 DTO 并执行同一语义的请求形状检查，保留显式 null／0 的区别。可以共用规范化后的固定模式和值类型，但 HTTP 不依赖 FlagSet、命令参数名或 Markdown 正文才具备正确性。

“同源”限定为语法、适用范围和可执行示例同源。权限、平台默认、业务类型、观察版本、恢复约束继续由现有 typed codec／validator 和 owner 负责；指引中的这些说明仍是经评审的任务正文，不尝试从参数元数据生成全部业务流程。已有合法命令不需要为了换帮助系统而重写 parser。

### 4.2 两类帮助

```sh
teamx platforms member notifications --help
teamx platforms member notifications --provider scion --help
teamx platforms skill --provider scion --topic configuration
```

以上按平台过滤能力为新增设计：

1. 无 provider 的帮助先展示三种用法、必需公共字段和按平台读取方式，不默认打印所有平台参数。
2. 指定 provider 的帮助展示公共字段及该平台支持的参数、合法组合与一个主要示例。
3. `platforms skill` 增加 provider 过滤，组合公共边界、所选任务和所选平台正文。任务正文足以完成对应操作，不要求先读完整多平台指引。
4. `--provider` 在成员配置命令中仅用于帮助投影；实际写入仍由准确平台或选择记录决定 provider。写命令携带该帮助参数时明确拒绝，避免引入第二个路由来源。
5. 本地帮助不读取凭据或访问平台；未编入的 provider 明确不可用。服务端 Skill 沿用现有部署禁用理由和资源上限，不建议对不可用模块继续登录。

完整帮助仍可通过明确的全部参数入口查看，例如 `--help-all`；需要同步验证 Go FlagSet 对帮助参数位置的处理，不能让 `--help` 提前返回导致过滤失效。

### 4.3 指引如何维护

公共指引说明选择哪种用法、原来源、恢复与结果含义；平台正文说明业务前置条件、默认值、范围和固有限制。命令示例通过声明渲染或受同一 argv 合同校验，不能在 CLI 字符串和 Markdown 中各手写一份不同语法。

保留“接入”统一用户意图：复用／连接准确账号，按请求分别完成通知和工具；明确“只连接”“不要通知”等约束优先。配置完成反馈通过 `send` 发布，逐项报告实际结果。帮助不要求用户理解 schema、内部 ID 推导或协议模式名称。

## 5. 选择应用如何进入现有配置流程

### 5.1 请求与转换边界

在现有 `/v1/platforms/member/notifications` 增加互斥请求分支，概念形状如下；字段名在实施时与现有 DTO 对齐：

```json
{
  "source_seq": 12,
  "selection_application": {
    "operation_id": "<selection-id>",
    "result_version": 1,
    "notification_version": 0,
    "options": {"enabled": true, "scion": {"backfill_start": "<RFC3339>"}}
  }
}
```

身份由原 CLI 绑定上下文附加。此分支禁止同时提供普通 `input`、客户端配置 `operation_id` 和 `observe_current`。`notification_version` 必须能区分未提供和显式 0；`options` 使用严格、有限的平台 codec，不能成为任意 JSON 合并入口。

复用 `platform_selection_application.go` 增加解析逻辑，并由各平台提供纯转换：

- host 负责读选择、校验来源／成员、恢复准确账号和派生配置操作 ID。
- 平台负责把确认值和允许的业务选项转为原成员补丁或完整配置；转换不做 I/O、不持久化、不持有 manager。
- host 将转换结果交给 `configurePlatformMember` 的共同配置路径，保留原远程读取、Call、lease、准备和最终复查。
- 平台转换不得返回另一个账号、接收目标、操作 ID 或来源；公共层覆盖并校验这些控制字段。

Gmail 复用既有 `SelectionConfig`／`ValidSelectionReceipt`；其他平台复用现有补丁和配置构造。不要为了公共入口把 GitLab 改造成独立来源配置，或把 Scion 先迁移到 Gmail 的完整 JSON 合同。

实现时只补足已有平台贡献缺少的选择到成员入参投影，并声明适用 kind 和观察来源（`explicit`／`frozen`）。优先复用 `ValidResult`、原业务选项 codec、`MemberPatch`／`MemberConfig`、`SelectionConfig` 和配置内容校验；不能为每个平台再增加一整套能力注册、选项校验、配置构造和回执执行接口。

Range、Group、Repository、完整独立来源只描述原业务路径已有的载荷，不成为四套新的选择应用流程。投影输出规范化的原成员请求和必要来源证据；已有成员 view／reserve／apply 继续按原能力分派。公共层不新增 provider 名称判断，不迁移平台配置所有权，也不另存“选择应用配置”。

`explicit` 投影不能自行填最新观察版本；`frozen` 投影必须使用原 context 的订阅身份和版本。Scion 投影携带选中仓库的创建身份，最终原生读取必须同时核对名称和该身份，防止同名仓库删除重建后被当作原选择。其他平台继续使用原项目／群读取证据与最终核验规则。新入口的来源证据只在接纳／回执边界绑定和检查，不要求底层 writer 理解选择卡片。

### 5.2 执行顺序

1. 校验请求形状和当前绑定身份，读取准确选择结果；只接纳 `completed` 且准确 `result_version`，结果必须由原 human 提交。
2. 检查原成员、Room instance、source seq／作者和账号归属。账号选择 kind、取消、过期或尚未完成的结果不能用于通知应用。
3. 派生稳定操作 ID，优先查原成员回执。同结果和同业务输入返回原记录；输入改变返回操作冲突。恢复时不先用当前订阅版本否决原回执。
4. 尚无回执时，依据适配器检查原观察前提。部分结果使用显式通知版本；完整结果使用原 context 的订阅 ID、版本和配置。已有选择的平台版本过期或账号 generation／凭据变化按现有合同拒绝，不能刷新后重发。
5. 纯转换生成原补丁，进入共同准入、准备和保存。未知提交防重放记录先于配置副作用持久化；相对接收时间在原配置接纳点冻结，重试不重新计算。
6. 远程核验后及最终保存前复查准确目标、账号／凭据、原订阅身份及观察版本，保留采集游标、积压和基线。
7. 返回原成员操作回执；通知保存后，现有 Workspace 关联机制再按人类意图接续。选择 acknowledge 和通知保存保持独立。

来源检查仍不能解析任意后续自然语言撤回。Agent 必须核对原请求及最新 human 意图；显式新字段或一个选择完成事件本身不构成配置授权。

### 5.3 版本处理的有意保留

本期不新增配置快照服务，也不修改所有选择卡片的持久格式来保存通知版本。

- Scion／飞书／GitLab：需要修改已观察的通知范围时，Agent 保留一次 `member get` 得到的准确版本，并随 `--from-selection` 提交。创建卡片前已观察过且仍保留的值可以复用，不能只因发生冲突就刷新。未观察时读取一次当前配置，并核对它是否仍符合原意图；不自动推断不存在。
- Gmail：继续使用已有卡片 context 的观察值；应用时禁止重新读最新配置拼接。完整设置与卡片任一侧保存，都应使另一侧的旧草稿冲突。
- 0 表示准确观察到未配置；读失败、空响应或未提供字段都不等于 0。
- 初次保存的“从现在开始”由原配置 owner 在接纳时冻结；显式午夜按用户时区转换。日期、时区属于业务含义，不能机械省略。

若未来确有需要让部分选择也携带冻结快照，应另行设计既有选择记录的扩展及升级。本方案不把它作为简化入口的隐含前提。

## 6. 平台适配合同

| 平台 | `from-selection` 转换与允许选项 | 必须保留的边界 |
| --- | --- | --- |
| Scion 仓库 | 从结果取准确仓库及创建身份；允许显式启用、首次接收时间及合法间隔；Issue 类型由唯一支持值确定 | 初次需要明确仓库；已有仓库／类型／起点不可替换；仍验证原生仓库身份；Workspace 只沿人类勾选接续 |
| 飞书群 | 从结果取群与消息模式；允许原有添加／替换语义的明确选择；生成现有 Range 补丁 | 替换必须明确表达；已有群时未明确添加还是替换应返回缺项；保留私聊设置、未请求的群及本人／全员提及规则 |
| GitLab 项目 | 从结果取项目 ID／路径及事件过滤，生成 Events 的原有补丁 | Todos 与 Events 继续共用 desired version／应用状态；只启用 Events 不得顺带唤醒暂停的 Todos；项目更换仍遵循现有准入 |
| Gmail 筛选 | 从冻结 base config 与 native draft 得到完整配置，不接受覆盖选项 | 保留暂停意图、include／exclude、基线及 subscription ID；未选择模块不暴露 Gmail 资源 |
| 账号选择 | 不开放通知应用 | 先根据原请求决定通知／工具下一步；不能将账号选择当作接收范围 |

飞书的添加／替换是业务选项，适配器应使用明确枚举，例如 `--group-update add|replace`，映射到既有 add-chat 或完整群列表补丁。首次配置无已选群可按明确开启群通知处理；已有配置缺少操作含义时返回 `missing_field`，不让 Agent 猜。其他平台不接受此参数。

GitLab 若原选择未指定过滤，保留原 workflow 的默认／保留语义；不能因结果为空而清除已存过滤。对纯卡片选择请求，各平台都只确认选择，不调用配置应用。

新能力只声明实际支持的 selection kind。未实现某平台适配时，按平台帮助明确显示暂用完整编辑路径，不伪装已统一；最终整体验收须覆盖表内四个平台。

## 7. 回执、幂等与兼容

### 7.1 一个结果对应一个配置操作

沿用 `selectionApplicationID` 的既有域和算法，保持已存在 Gmail 应用 ID 不变。选择 ID＋准确结果版本决定操作身份，业务补丁用于冲突比较，不通过更换参数或新 ID 绕过原操作。

比较输入时保存规范化的原业务选项及显式观察值；服务端补入的账号执行快照、最终配置和冻结后的相对起点不作为新的调用输入。集合顺序规范化使用原平台规则，省略和显式清空仍须区分。同结果重试先读取回执，不能因重新展开默认值或重新计算时间而得到另一份输入。

`selection status` 的 `application` 是既有成员回执的投影，不新增应用状态文件。扩展其能力判断到支持的 provider／kind；它可以给出可用模式和仍需的业务／观察字段，但不能提前执行或宣称选择完成等于配置成功。

第一次使用新入口前，检查同来源是否已有旧完整命令保存的通知步骤。已有步骤不得另建操作重复应用；提供准确旧回执和当前状态供核对。现有 source fence 与选择关联冲突检查不能被新模式跳过。

### 7.2 持久化合同

**硬约束：不为了支持新入口，在所有旧路径中不断增加特殊分支。** 存储格式变化集中在成员操作的统一读写边界，旧业务流程不识别 schema 7。

旧 schema 1–6 的磁盘结构、严格校验和合法请求继续有效，不自动转换或迁移。Gmail 新简短入口可以直接规范化为现有 schema 6 请求和回执，不为形式一致包一层新格式。Scion／飞书／GitLab 直接编辑仍产生原格式，只有需要新增选择关联证据的新入口进入下述格式评审。

#### 7.2.1 新格式只封装来源证据与原成员操作

推荐把 schema 7 定义为同一 `platform-member/<operation-id>.json` 文件中的版本化信封：

```text
schema: 7
selection_application: 原选择引用、规范化业务选项及显式观察前提
operation: 满足原 schema 1／4 合同的完整成员操作
```

内层复用现有 `platformMemberOperation` 及其原输入、原生配置、Project／Chats 等证据和 result；只允许这些平台正常通知步骤本来使用的 schema 1／4，不允许递归信封、工具步骤或任意其他 schema。外层校验选择结果与内层原操作的身份、source、确定性 ID、业务选项及原生证据一致。

外层明确使用新 schema；内层是实际满足旧合同的载荷，并非临时篡改版本号来绕过旧验证。新证据不塞入旧 `Input.Selection`，也不改变 schema 6 的完整原生结果绑定含义。Scion 的仓库创建身份由来源证据与原仓库核验对照。

内层 operation 包含的账号、human Source、配置和结果仍是本次原操作的耐久事实；外层只补足解释选择应用所必需的信息，不复制一份权威通知设置。底层订阅／desired settings 仍由原 writer 保存。

#### 7.2.2 只在统一读写边界分派格式

在 `platform_member_store.go` 的读写入口附近增加 schema 7 专用 codec。读入后交给业务代码的仍是原成员操作，附带只供接纳／回执边界使用的来源元数据；磁盘版本不作为业务执行条件。

| 位置 | 必要职责 | 禁止扩展 |
| --- | --- | --- |
| 统一读取 | 检查磁盘版本；1–6 进入原严格验证；7 解码信封并分别验证内层和关联证据 | 读取时迁移、重新生成配置、查询远端或重放 |
| 新入口接纳 | 规范化原请求；在通用操作构造点绑定服务端核验的选择来源，之后随同一操作保留 | 让每个平台 writer 自行处理 origin／schema |
| 统一保存 | 验证原操作；来源元数据存在且合法时编码 7，否则使用原格式；同一路径只保存一次 | 先保存旧回执再追加来源，或另建选择应用状态文件 |
| 状态／应用投影 | 从统一读取结果取得准确选择关联和原 result | 为每个平台、每个旧 schema 再实现查询／恢复 |

`validPlatformMemberInput`、原平台 MemberConfig／patch 校验、reserve／apply、各平台通知 writer 和 Workspace 接续中不增加 `Schema == 7` 判断。原 legacy 校验 helper 不扩写成覆盖全部新语义的分支树。需要复用的部分只提取为有真实新旧消费者的纯校验函数，不顺带清理所有历史格式。

来源元数据只由新接纳边界设置一次，在 unknown 预留、应用、完成／失败回执和重启读取中都必须保留；业务 result 更新不能丢掉信封信息。同一 ID 已保存为 schema 7 后，保存边界必须拒绝来源丢失或被替换的更新，不能因元数据为空就降级写回 schema 1／4。原输入、规范化选项与冻结后的执行值按第 7.1 节分开比较，不让重试生成第二份意图。

#### 7.2.3 独立门槛与退出条件

这是一项中偏高复杂度的格式变更，不能混在修帮助或空仓库诊断中顺带交付。先以一个 Scion 隔离场景完成 codec 和原链路复用，再接飞书／GitLab；保留 128 KiB 文件上限及现有原子保存、clone 和空间归属检查，不通过放大限制掩盖重复载荷。

门槛是：旧 1–6 样本读取／保存行为不变；新信封的接纳、unknown、完成／失败、响应丢失和重启均通过；去掉来源、修改选项、篡改内层身份／版本、嵌套信封均拒绝；没有新增 writer、状态 owner 或散落于旧路径的版本特判。

若实现仍需要在多个旧配置分支追加 schema／入口判断，应暂停 C3b 的该部分并收缩转换边界，不能以“兼容需要”为由继续堆条件。此前已交付的诊断、帮助、协作查询和 Gmail 简短入口独立有效。

### 7.3 恢复与升级

- `unknown` 或应答丢失：查询原操作；不得生成新 ID、更新观察版本、重新冻结起点或再次调用 writer。
- 已完成回执：重复请求返回原结果，即使后来用户又改过通知；原回执不能解释为当前状态。
- 明确在接纳前失败且未产生回执：返回 `outcome=not_applied`。修正语法必须先核对原结果和实际配置，不将普通业务冲突自动转为重试。
- 配置或回执保存结果不确定：保持现有未知／提交不确定保护，不把它降为未执行。
- schema 7 写入后旧二进制不能假定可以回退读取。发布前记录格式边界，按现有停止服务、备份／恢复流程升级；不开发隐式降级转换。
- 已完成的旧选择可在观察前提明确、无既有应用步骤且账号／成员仍有效时用于新入口。已有 Gmail 冻结 context 继续原样使用；旧选择缺少任何必需证据时明确拒绝，不补造历史快照。
- 新 CLI 连接旧服务时，新增请求被拒绝后应报告服务能力不匹配，不自动降级成去掉选择引用的写入。新服务继续支持旧合法 CLI。验收同时检查打包 CLI、服务和动态 Skill 的版本组合，不能只运行源码内的 CLI 函数。
- 已冻结 Session 中的旧指引不触发本期强制重建；兼容入口与具体错误应足以引导读取当前平台主题。会话迁移或重启继续遵循既有结清规则，不作为帮助更新的附带操作。

## 8. 具体诊断及恢复指引

复用 `requestDiagnostic`、`invalidField`、`configurationNotApplied` 和 CLI 错误格式。CLI 能判断的形状错误在请求前返回；HTTP 必须独立检查同一模式规则，不能依赖调用者一定经过 CLI。

| 情况 | 预期反馈及行为 |
| --- | --- |
| Scion 补丁混入旧选择绑定参数 | `invalid_combination`，指出参数名及其仅适用于完整原生配置；给出 Scion 正确入口，不访问远端、不落记录 |
| `from-selection` 同时带 platform／operation ID | `invalid_combination`，说明由原结果解析或派生 |
| 部分结果未提供通知版本 | `missing_field`，指出需要保留准确 `member get` 的观察值，显式 0 才表示未配置 |
| Gmail 完整结果带新版本或覆盖字段 | 拒绝覆盖，使用原冻结 context |
| 账号选择或未支持 kind | `unsupported_operation`，说明该结果只完成选择，列出实际后续方式 |
| 等待／取消／过期或结果版本错误 | 明确相应状态，不能进入配置，也不建议循环重试 |
| 原设置已变化 | 沿用准确 `version_conflict`／subscription identity 冲突，停止并核对最新意图 |
| 未知回执 | 原 operation ID 与只读查询提示，禁止自动重放 |
| 通知已保存、Workspace 失败 | 分别报告结果；只引导既有 Workspace 重试，不再次开启通知 |

复用现有诊断字段表达上述 reason；若需扩展结构，仅增加稳定的模式／参数原因字段，不新建平行错误模型。`next_action` 只提供允许的动作和条件，不输出可绕过原观察的“换 ID 重试”命令。

不得用一次 `invalid room request` 推断平台宕机；已知参数问题应准确报告“本地配置请求无效，尚未保存”。接纳后未知与确认未执行必须在所有 CLI 包装层保持区分。

## 9. 实施阶段与完成门槛

推荐先完成当前故障闭环，再推进接口简化。阶段编号保留，但下面列出的子阶段才是可独立实施和验收的单元；不把父阶段整体当成一次实施授权。

第一段主线：

```text
C1 参数诊断与即时指引
→ L1a 仓库错误原因及角色／缺参诊断
→ L2a 原 launch 纯查询及部分结果
→ L1b 仓库预检前移
→ L2b 同来源跨 ID 防重复
→ L3 协作链路验收
```

第二段主线：

```text
C2 轻量帮助同源
→ C3a Gmail 简短入口（原 schema 6）
→ C3b.1 新信封隔离＋Scion 最小业务闭环
→ C3b.2a 飞书投影
→ C3b.2b GitLab 投影
→ C4 组合、模型、真实平台与升级验收
```

**C1、L1a、L2a、L1b、L2b 的实施与 L3 验证边界见文首记录；下一推荐单元为 C2。** 这些修复不需要 schema 7，已提供准确诊断、原结果查询、仓库预检及同来源跨 ID 防重复；L3 的隔离集成、浏览器及同模型正常库／空库各三次真实 DSH 已通过，真实平台与产物升级仍分别归 C4b／C4c。逐操作帮助、TaskRef／stdin 示例随对应修复先更新，不等待 C2 的帮助渲染整理。`plan.launch_input` 单列为 L4 便利投影，不作为第一段主线或 L3 的前置条件。

| 阶段 | 交付 | 主要落点 | 完成门槛 |
| --- | --- | --- | --- |
| C1 请求诊断与即时指引修正 | 明确当前旧参数适用范围；拒绝已知混用；准确区分未执行和未知 | `platform_member_cli.go`、`platform_member_store.go`、`request_diagnostics.go`、公共／Scion 配置正文 | 原故障组合在 CLI／HTTP 均得到具体错误；合法旧请求仍通过；无新增配置或远端读取 |
| C2 轻量帮助同源及按平台读取 | 复用原参数收集器，补充用法分组／示例、provider 过滤及任务正文整理 | `internal/app/platforms`、各平台原贡献、skill 读取及 CLI 帮助 | 示例经真实 parser 验证；无新通用参数／权限框架；未选资源不回补；完整指引无截断 |
| C3a 简短入口与 Gmail 原协议复用 | 新请求形状规范化为原完整请求；复用确定性 ID、冻结 context 和 schema 6 | `platform_selection_application.go`、CLI／请求形状边界、Gmail 原贡献 | Agent 不再拼配置 JSON；旧 Gmail 和短开关／直接编辑保持行为；不写 schema 7 |
| C3b.1 新信封隔离与 Scion 验证 | 按第 7.2 节在统一读写边界实现 schema 7，Scion 选择投影复用原成员流程 | `platform_member_store.go` 附近的 codec、新接纳／关联边界、Scion 原贡献 | 新旧格式、unknown／重启和身份校验通过；旧业务路径没有 schema 7 特判；原 writer／Workspace 接续保持 |
| C3b.2a 飞书投影 | 群添加／替换到原成员请求的映射，复用已验证信封 | lark selection／range 贡献及选择关联边界 | 不复制执行／恢复流程；保留私聊、未请求群、消息模式、基线和采集进度 |
| C3b.2b GitLab 投影 | 项目／事件过滤到原成员请求的映射，复用已验证信封 | gitlab selection／group 贡献及选择关联边界 | 保留聚合 desired version、collector 应用状态和独立进度；不唤醒暂停 Todos |
| C4 完整链路与兼容验收 | 组合、同模型真实 DSH、隔离平台及升级检查，按下列验收轨道分别报告 | 既有 fixture／browser／real 测试、打包产物和实施记录 | 第 10 节及各验收轨道通过；正式部署另行授权，不用部署结果替代验收 |

推荐顺序与技术依赖分开：

- L2a 不依赖 L1b，纯查询可在创建顺序改变前独立交付；L1b、L2b 分别验证，不合成一个“创建优化”大改动。协作各单元的详细出口见第 12.8 节。
- C2 可以提前准备，但不是故障修复的框架前置；不提前发布尚不可用的新命令示例。
- C3a 利用已有 schema 6 验证简短入口，不是当前 Scion／Epic 故障修复的依赖。
- C3b.1 的 codec 与 Scion 闭环保持在同一实施单元，用实际业务证明格式隔离；不拆出没有消费者的独立 codec 阶段。通过后才接其他平台。
- C3b.2a 与 C3b.2b 都依赖 C3b.1，彼此没有技术依赖；建议逐个平台推进，默认先飞书后 GitLab。一个平台未完成不撤销另一平台已通过的验收，也不能因此宣称四个平台全部完成。

每个实施单元均包含自己的代码、必要指引、组件／集成回归、兼容及恢复验证。某单元未通过不得将其改动混入已验收前序版本；不能等到 L3／C4 才首次检查版本、权限、重复执行或重启恢复。

C4 是最终组合门槛，分别记录以下证据，不相互替代：

| 验收轨道 | 检查范围 | 完成含义 |
| --- | --- | --- |
| C4a 组合与真实模型 | 选定平台组合、浏览器、同模型 DSH 使用合同及共用回归 | 新旧入口在同一交付候选中正确工作；已有阶段证据与候选一致时可以复用 |
| C4b 真实平台隔离验证 | 准确账号、只读原生事实、隔离配置及必要接收结果 | 平台真实链路验证通过；不改变正式订阅或执行未授权远端业务写入 |
| C4c 升级兼容 | 打包 CLI／服务组合、旧回执、新信封及中断／重启恢复 | 候选产物兼容性与恢复通过；不是已经升级日常服务 |

正式部署是验收之后的独立交付动作，需明确授权；未部署可以报告对应验收完成，不能报告已上线。C4 某轨道缺少证据时保留待验状态，不将其他轨道通过扩大为全部完成。

各阶段只修改必要消费点；若新增公开贡献类型，沿现有 public Compose／叶子包边界转换，独立 module 不得导入 `internal`。Catalog clone、组合校验和选择编译矩阵在引入字段的同阶段补齐。

## 10. 验收设计

### 10.1 合同与集成

使用现有隔离配置及模拟提供方，至少覆盖：

1. **原故障**：Scion typed patch 与旧选择绑定参数混用，CLI 不发业务 HTTP，直接 HTTP 同样拒绝；错误含具体原因。
2. **合法路径**：原短开关、完整编辑和旧 Gmail 原生绑定保持行为；同类型多个账号、Room instance／Membership 隔离不变。
3. **新入口**：选择结果恢复账号和对象；不允许覆盖；source seq／作者／human result／结果版本不匹配均拒绝。
4. **观察保护**：0 与未提供区分；部分结果旧版本被拒；Gmail 完整设置与卡片两种先后保存都拒绝覆盖；远程准备中变化再次被拒。
5. **防重放**：同结果同输入只应用一次；改变选项不换操作 ID；成功后用户再改设置，重试仍只返回旧回执；unknown／应答丢失／重启不再次写入。
6. **旧操作恢复**：同来源已由旧完整命令应用时，新入口不会另建一笔写入；返回可核对的旧回执或明确冲突。
7. **Scion 业务**：准确嵌套仓库与创建身份；仅 open Issue 新建通知；非法起点拒绝；相对起点重试固定；通知、工具和 Workspace 结果独立。
8. **飞书业务**：添加／替换含义明确；保留原私聊、未请求群、消息模式和采集进度；账号／群目录变化不错误放行。
9. **GitLab 业务**：Events／Todos 共同 desired version 和 pending／errors 保留；单分支修改不唤醒另一分支；不将 desired 保存等同 collector 已生效。
10. **Gmail 业务**：include／exclude、暂停状态、接收起点、已处理和 pending 进度保持；配置 JSON 由服务端构造且与原结果等价。
11. **格式与资源**：schema 1–6 读取／保存沿原合同；schema 7 信封／原内层操作分别校验，覆盖重启、载荷互斥、字段限长、缺证据和递归信封拒绝；Catalog clone／外部 module／未选平台资源不泄漏。
12. **原链路复用**：以相同原生配置比较合法直接编辑与新选择入口的实际 writer 调用、账号 Call、版本检查、订阅／desired settings、采集进度及 Workspace 接续。除选择关联证据和确定性 ID 外，业务效果一致；来源元数据经 unknown 预留、结果更新和重启后仍可核对，原业务函数无需识别存储版本。
13. **回归边界**：旧直接编辑和纯开关不因新能力缺失而要求选择引用、不产生 schema 7；Gmail 简短入口仍沿 schema 6；新选择应用失败不改变选择 acknowledge、工具绑定、Inbox 消费或 Session／任务结清状态。

优先扩展既有 `platform_member_current_test.go`、`platform_member_scion*_test.go`、`platform_selection*_test.go`、`platform_gmail_selection_integration_test.go`、`scion_notification_workspace_integration_test.go`、`guidance_selection_integration_test.go`。测试应证明写入、回执和身份行为，不能只断言帮助出现某句话。

同源示例测试将类型占位符替换为合法 fixture 值，经真正的 CLI parser 和隔离 HTTP 服务执行，断言最终配置与回执；同时覆盖示例的冲突组合。Markdown 渲染／示例校验不需要运行 shell，不执行用户文本。

### 10.2 浏览器和 Agent 行为

- 复用现有选择卡片浏览器测试，覆盖默认助理、新私信、群聊准确负责成员，桌面／手机、刷新、重复提交和中断恢复。
- Scion 完整场景：仓库选择 → 通知应用 → 独立工具结果 → 人类勾选的工作仓库接续；取消勾选不初始化；Workspace 失败不回滚通知。
- Gmail 覆盖卡片与完整设置互相使旧观察失效；飞书／GitLab 验证实际保存范围和原有状态，而非只看模型答复。
- 每个支持平台以相同模型、提示配置和初始 fixture 做新旧路径对照，每个正常场景至少 3 次独立运行；异常场景覆盖混用、版本冲突、取消和应答丢失。记录实际命令、失败原因、业务查询和配置请求数。
- 硬门槛：新正常路径不出现参数试错；选择应用无需 Agent 生成配置操作 ID、抄写所选对象或拼完整配置 JSON；一次配置提交后得到真实回执。必要的正式输入读取、选卡和结果查询不计为参数试错。
- 不以输出更短作为完成条件；必须同时证明语义、信息和恢复能力未丢失。任何样本失败须保留并解释，修复后重跑受影响组。

真实 DSH＋模拟平台只能证明模型使用合同，不能代替真实平台接收或凭据验收。真实平台验收另用隔离配置／凭据副本，限定本地设置与远端只读，不更改正式订阅；Linux 场景沿用隔离测试实例，保留既有服务。

### 10.3 建议验证命令

以下为实施后的验证入口，不表示本次已经执行。实际 TestRun 随新增测试精确调整；先跑阶段相关集合，通过后无新问题不重复扩大测试。

```sh
make test TEST_PACKAGES='./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/platform/tool ./internal/architecture'

make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestPlatformMember|TestScionMember|TestPlatformSelection|TestScionRepositorySelection|TestGitLabProjectSelection|TestGmailSelection|TestScionNotificationWorkspace|TestSelectedGuidance'

node --test internal/web/tests/web_platform_selection_test.mjs \
  internal/web/tests/web_platform_connect_test.mjs \
  internal/web/tests/web_platform_onboarding_test.mjs \
  internal/web/tests/web_member_platforms_test.mjs \
  internal/web/tests/web_scion_notifications_test.mjs \
  internal/web/tests/web_gmail_label_selection_test.mjs

make test-e2e-check TEST_PACKAGES=./internal/room
```

浏览器和真实 DSH 使用各现有 opt-in 测试及独立新输出目录，例如 `TestScionRepositorySelectionBrowser`、`TestScionMemberRealConversation`、`TestGmailLabelSelectionRealDSHContinuation`。公开 Compose 的外部 module 验证沿用 `TestExternalModuleLocalToolThroughPublicStartup` 及现有平台组合测试；不能将编译通过报告成真实链路通过。

## 11. 与已有方案的关系及评估要点

- [平台配置简化方案](PLATFORM-CONFIGURATION-SIMPLIFICATION-PLAN.zh.md)确定平台、成员通知／工具和接入体验；本文收拢 Agent 的命令合同，不重新定义这些对象。
- [配置变更意图与并发协调方案](CONFIGURATION-INTENT-AND-CONCURRENCY-PLAN.zh.md)确定准确目标观察、幂等和未知结果边界；本文保留其合同，不用服务端取最新值替代旧观察。
- [Agent CLI 简化方案](AGENT-CLI-SIMPLIFICATION-PLAN.zh.md)覆盖其他办理／输入输出；本文以平台配置为主，第 12 节限定补充协作发起的同类问题，避免扩展为全 CLI 重构。
- [平台指引贡献记录](implementation/architecture/platform-guidance.zh.md)已有 Catalog、任务正文和资源组合；在其上增量实现帮助及示例同源。
- [Scion 对话配置](implementation/scion-conversation-configuration.zh.md)与[工作仓库关联](implementation/scion-notification-workspace.zh.md)的业务规则继续有效，实施后同步更新其中的操作示例和验收边界。
- [协作主方案](SCION-MULTI-AGENT-COLLABORATION-PLAN.zh.md)及[对话式发起记录](implementation/scion-collaboration-onboarding.zh.md)确定原创建／Workspace／dispatch owner；第 12 节在这些边界上补充，实施时同步其恢复与帮助说明。

评估时重点确认三项取舍：

1. 保留 `member notifications` 一个配置入口，以显式用法区分操作，不增加新的选择写入服务。
2. 只自动恢复能够从不可变结果确定的值；部分结果保留必要的订阅观察版本，暂不引入新快照机制。
3. 分阶段保留合法旧协议和历史回执；最终让四个平台的常规接入都使用明确且经过验证的帮助、指引和选择应用合同。

实现审查以第 1.1 节为复杂度上限：优先维护既有 owner，只在输入规范化、统一读写和只读投影边界增加必要能力。schema 7 若不能保持旧业务路径不感知新格式，就不应进入后续平台适配；诊断、轻量帮助和协作结果查询仍可独立交付。

通过标准是 Agent 能按一套明确规则完成任务、得到真实结果并正确恢复，而开发者仍可在各平台原有实现中维护必要差异。

## 12. Epic 协作发起：进一步定位与必要补充

### 12.1 已确认的直接原因

这次协作失败与通知配置错误共享“帮助不足、错误过于笼统”的问题，但直接原因不同：**所选仓库目前没有任何分支，无法提供协作 Workspace 所需的初始 changeset。** 账号和任务读取可用，默认分支名为 `main` 并不证明该分支已经存在。

本次使用原平台绑定的 `teamx-scion`／scn 0.1.33，在临时私有目录复制所选实例的凭据并隔离环境，仅执行原生只读查询。没有登录、创建提交、初始化仓库、创建新协作或修改正式配置；核对了受管凭据文件的内容哈希前后相同。可公开的结果如下，不记录私有凭据、完整响应或运行标识：

| 只读核验 | 实际结果 | 结论 |
| --- | --- | --- |
| `--version` | `scn 0.1.33`，退出 0 | 固定版本可用 |
| `--json whoami <selected-instance>` | 退出 0，原账号一致 | 所选凭据和身份可用 |
| `--json repo info <selected-repository>` | 退出 0，仓库身份一致，默认分支 `main`，未归档／删除 | Workspace 原调用可读取仓库元数据 |
| 显式 `--repo` 的同一 `repo info` | 同样成功 | 本次不是缺少该全局参数导致的仓库读取失败 |
| `--json --repo <selected-repository> branch ls` | 退出 0，`scion.cli.branches/v1`，`branches: []` | 当前没有可供验证和克隆的分支基线 |

这里报告的是本次实时只读观察；事故时没有保留原生验证输出，不能声称逐字还原了当时的响应。不过，下面的确定性代码路径、实际部分创建状态与此次同条件查询相互吻合，已足以解释当前阻塞。若实施前仓库已初始化，应重新观察，不把“空仓库”永久写死在配置里。

代码路径：

1. `collaborationConversation("launch")` 先调用 `createCollaboration`，保存新 Room 和协作定义。
2. 随后 `prepareWorkspacePlatform` 调用 Scion Workspace `Verify`。
3. `internal/platform/scion/repository.go::VerifyRepository` 读取元数据和分支；没有匹配且带有效 `c1...` changeset 的分支就返回失败。这项保护符合实际执行必须有准确基线的要求。
4. `internal/app/builtinplatforms/scion/workspace.go::workspaceApplication().Verify` 将所有验证失败直接转换为 `h.Request`，丢失空仓库、缺分支、身份、权限和传输原因。
5. `writeAPIError` 对普通包装错误只输出已知 sentinel 的固定消息，因此即使上层包装了 `verify collaboration Workspace`，CLI 最终仍只看到 `request: invalid room request`。

本次还运行了既有定向测试：

```sh
go test ./internal/platform/scion \
  -run '^TestRepositoryCanonicalBranchEvidence/(empty|valid|missing)$' -count=1 -v
```

三个子用例通过，证明当前验证器确实拒绝空分支／缺分支。它们不是修复后的验收，也不表示已执行 Workspace 克隆或协作任务。

### 12.2 实际副作用与错误解读

本地 catalog 和协作定义中已有两间与原来源、原 human 消息和该 Epic 关联的 Room：一间来自原 launch ID，另一间来自 Agent 后续换 ID 的探测。

两间 Room 都已保存协作定义、负责人身份及普通工作目录；Assignment 数量均为 0，没有仓库 Workspace 操作记录，也没有 dispatch control 记录。因此应报告“协作房间已创建，仓库验证阻塞，任务尚未派发”，不能报告“未创建任何协作或工作区”。没有仓库工作副本与没有普通目录也应区分。

另外两条错误不是根因：

- `overview` 只允许目标协作 Room 的负责人。原来源私信没有 `c.Collaboration`，会直接返回 `ErrIdentity`，并显示通用的 `snapshot identity mismatch`。这不能证明存储或运行快照损坏。
- `/v1/collaboration/control` 不在 Agent execution credential 的允许路由中，直接调用被拒属于权限边界。正常 `launch` 从耐久 human 消息恢复操作者，并在内部接续 control owner，不要求给来源 Agent 开放通用 dispatch 管理权限。

修复不能通过放宽 overview 身份检查、开放 human-only control，或重建 Session／修改成员快照来绕过。来源 Agent 需要的是查询原 launch 结果的有限能力。

### 12.3 修复一：保留验证原因，明确空仓库的处理边界

在原 `VerifyRepository` 及 Workspace adapter 之间保留可分类的验证结果，沿现有 `requestDiagnostic`／平台 Diagnostic／`apiError` 传递可信的静态原因。建议使用以下有限原因，并在必要时为现有诊断对象增加可空 `reason`、`stage`，不要增加平行错误服务：

| 原因 | 分类要求与恢复提示 |
| --- | --- |
| `repository_empty` | 只有成功、完整的分支查询确实为空时使用；提示需要先建立可用基线，不建议反复重发 launch |
| `branch_not_found` | 查询完整但不存在目标分支；显示允许公开的目标分支并要求核对，不自动选另一分支 |
| `branch_without_changeset` | 目标分支存在但没有有效基线；不能伪造、取空 head 或当作普通成功 |
| `repository_identity_changed` | 名称／账号实例／仓库身份不一致；停止并核对原范围 |
| 已有身份／权限原因 | 沿原语义返回，不能统一包装成请求参数错误 |
| 超时、取消、CLI 不可用、读取失败 | 保留已知类别；原生输出不足以区分时保持“读取失败”，不猜空库或权限不足 |

参数语法错误继续 HTTP 400；已核实的仓库／分支前置不满足使用 HTTP 409，并通过 `reason` 区分具体原因；调用者身份／角色错误沿原 HTTP 403 边界。`errors.Is` 的因果链保留，但本次业务前置失败不能再被适配器降成 `ErrRequest`。不改写旧持久化失败记录，新增映射只作用于新执行及新查询响应。

不向用户或模型透传任意 stderr、凭据路径或未经清理的远端正文。只把可信字段、原生结构化 reason 和经过验证的分支／仓库标签带入诊断。现有 `preparationExitError` 的退出码可以用于分类，但单一退出码不能区分所有业务原因；需要结构化输出时，在原有受限 runner 中显式保留有界、严格解码的错误信封，不能改成全量回显 stderr。

空仓库是当前协作的前置条件缺失。本期保持阻断；不得把 `branches: []` 当成允许克隆、把 `main` 字符串当成已有 changeset，或让每个 worker 自行创建相互无关的初始历史。

需要初始化时，先向用户准确解释需要何种基线；原请求已明确授权初始化的，可沿既有原生工具及其权限处理。原请求没有覆盖建立／发布基线的，不擅自写入默认分支。自动初始化、首提交内容及其审查／发布策略是独立能力，不作为本次诊断修复的隐含工作。

### 12.4 修复二：在创建前核对仓库前置，创建后仍保留最终检查

新的 launch 顺序调整为：

```text
校验原 human 来源、当前成员及输入
→ 查找原创建／Workspace／control 回执
→ 尚未创建时，核对任务范围和仓库可用基线
→ 复查原观察及并发创建，创建原关联 Room
→ 原 Workspace owner 准备并最终复核
→ 原 control owner 接续 dispatch
```

具体边界：

1. 复用现有账号解析、Call、凭据隔离和 Scion 仓库验证，提取能在来源 Room 下运行的只读检查。`prepareWorkspacePlatform` 当前还依赖目标 Room，不能为复用它先造一个临时 Room。
2. 预检返回所验证的仓库／分支／基线事实，不获取 claim、不克隆、不创建成员、不写远端。原 Workspace 的验证和结清不删除，防止预检后发生变化仍被放行。
3. 对新请求的已知空仓库，创建前返回 `stage=repository_preflight`、`reason=repository_empty`、`outcome=not_applied`；本次请求不能留下新 Room 或 Workspace 操作。
4. 对原 ID 已有 Room 的恢复，先返回／继续原结果；不能因新的预检失败把已有 Room 误报为没有创建。若确认没有 Workspace 副作用，可以报告前置阻塞；已有未知准备责任时仍须原 owner 对账。
5. `plan` 共享这项有界只读检查，分别返回任务范围和仓库 readiness。读取 Epic 成功不能概括为“全部准备完成”。失败时保留已核实的任务事实与准确 blocker。
6. 不向一般平台通知配置增加仓库基线前提。空库仍可保存通知、使用不依赖工作副本的远端工具；此检查只约束需要准确代码基线的 Workspace／协作执行。

预检与原 Workspace 最终校验共用原生读取／判定函数，但执行时点和 owner 保持明确。所有远程 I/O 在管理锁外，通过原账号 Call 结清；加锁只负责读取前提和复查结果。允许预检与最终接纳各做一次必要读取，不以合并成缓存、增加后台探测或删除最终验证来减少调用次数。此调整只作用于协作发起，不改普通 Room 的 Workspace 状态机。

### 12.5 修复三：返回阶段结果，并提供来源会话的只读恢复入口

继续复用 `rooms.json` 的 create 归属、`managedCollaboration.Request/Definition.Source`、Workspace 操作和 control receipt，不增加 launch journal、后台 launch 执行器或独立轮询状态文件。

必须先拆分纯查询与可继续创建的恢复函数：当前 `collaborationCreateReceipt` 内部调用 `createPreparedRoom`；后者在 Room 尚未 ready 时会初始化并保存状态，因此不能直接复用于 `launch-status`。建议提取只读取／核对原 index entry 与冻结请求的 helper，由原恢复函数和新查询共同使用。创建接续仍留在原 launch 路径，状态查询不调用 `createPreparedRoom`、`initialize`、`startWorkspaceApply` 或 control 写操作，也不为了读取而启动 Room runtime。

为来源 Agent 增加只读命令，建议：

```sh
teamx collaboration launch-status --id LAUNCH_ID
# ID 丢失时，按当前来源会话的原 human 消息查关联结果。
teamx collaboration launch-status --source-seq SEQ
```

这与 `overview`、Assignment 的 `status` 作用不同：

| 入口 | 允许的调用者及用途 |
| --- | --- |
| `plan`／`launch` | 原来源 Agent，分别准备或按明确请求发起 |
| `launch-status` | 当前来源 Room 的有效非 worker 成员；验证原消息访问权和作者，仅读关联结果 |
| `overview` | 目标协作负责人，读取该协作的固定范围和任务／交付概览 |
| `status --assignment ID` | 依照原权限读取准确 Assignment，不接受 launch ID 冒充 Assignment |
| `control` | 原 human 管理边界，来源 Agent 不因此获得控制任意 Room 的权限 |

来源查询只投影原 launch ID、原 source seq、关联 Room、Workspace 操作引用、dispatch 状态及已知 blocker。不能返回其他 Room 的定向正文、成员私有 Session、凭据或 claim handle；身份不能由 Agent 提供另一个 Membership 绕过。历史记录证据不足时明确拒绝扩大读取范围。

阶段是上述耐久状态的只读投影，例如 `room_created`、`workspace_running`、`workspace_failed`、`dispatch_enabled`、`dispatch_paused`、`ended`。没有 Workspace 记录但已有 Room 时只能判断 `workspace_not_reserved`，不能凭空推断其失败原因；需要远端新事实时显式调用 `plan`，只读 status 不访问平台或改变状态。

launch 的成功和错误响应都应保留可核实结果，至少包含：

- 原 launch ID、失败／等待阶段和已知静态原因。
- 已创建的 Room 及已有 Workspace／control 操作引用。
- 哪些效果已确认发生、哪些未开始、哪些尚不确定。
- 原结果的只读查询方式和允许继续的条件。

若 Room 已创建而 Workspace 失败，可使用现有错误响应附加的 `outcome=partial` 与安全结果字段；不得经通用包装层改写成 `not_applied`。结构字段增量扩展现有 API envelope，CLI 保留这些字段，不能只打印第一行 `request`。新的阶段结果不改变原 Workspace 的 pending／settlement 合同。

`overview` 的非负责人调用应返回 `reason=not_collaboration_lead` 及静态说明；`status` 缺 Assignment 则指出缺少 `--assignment`。帮助应提示来源会话使用 `launch-status`，不能引导修复一个尚未证明损坏的快照。

### 12.6 修复四：原 ID 恢复及跨 ID 防重复

现有 `collaborationCreateReceipt` 按 create ID 和不可变请求恢复原 Room，其恢复行为保留；阶段查询只复用第 12.5 节拆出的纯读取部分。不得仅因某次返回通用错误就生成新 launch ID。

还需补充同来源防重复：在创建前和远程准备后加锁复查，以当前 Space、原来源 Room instance、human source seq、准确平台和任务根定位已受理的启动意图。同一条请求换 ID 时，返回已有 launch／Room 引用及操作冲突，不创建第二间房；不将不同 name、默认值展开差异或“探测”标记当成新的业务授权。

去重只扫描和核对当前 Space 已有的原创建记录，在原创建锁及初始化记录保存边界内覆盖并发；不新增去重文件、后台协调器或持久唯一索引。不能把约束扩大成“同一个 Epic 永远只允许一个协作”，也不能仅以 root 相同就否决来自另一条明确 human 请求的合法启动。

同 ID 改了原 integration、范围或其他业务输入仍按原合同冲突；不能暗中把不同请求合并执行。后续人类明确要求另起协作时使用新的原始消息作为新意图，仍保留准确任务和操作范围校验。

历史已有多个候选时，`launch-status --source-seq` 返回有限的候选摘要和重复警示，不任选第一间、不自动合并或删除。当前这两间部分创建的房间，本次只记录；实施后须先核对任务认领、执行／Workspace 责任和保留哪一间，再沿现有管理流程处置，不能为“清理探测记录”直接删目录。

### 12.7 优化协作帮助和准备结果，停止让模型猜 TaskRef

`runCollaborationCLI` 目前有根帮助正文，但子命令 FlagSet 未设置对应 `Usage`；`launch --help` 主要输出 flags，不能提供完整输入结构。根帮助中的 `TASK_REF` 又未展开字段。实际轨迹中 Agent 因而尝试大量字段组合、扫描二进制 strings，并把 `--input` 的 JSON 字符串当成文件路径。

必要调整：

1. `plan`、`launch`、`launch-status`、`overview`、Assignment `status` 分别提供按操作／角色的帮助；公共 Agent guide、usage skill、`cli_help_views.go` 和实际 CLI 从同一操作描述取得语法／示例。这里复用第 4 节有限命令声明原则，不把协作业务塞进平台通知补丁元数据。
2. 明确 `--input FILE|-` 只接受文件或 stdin。提供可直接运行的 stdin 示例，不增加第二种内联 JSON 解释规则。
3. 文档和帮助展开完整 TaskRef；provider-specific 路径规则来自原 TaskSource，不由 Room 猜测。

```json
{
  "provider": "scion",
  "instance": "https://scion.example",
  "scope": "owner/repository",
  "native_id": "2"
}
```

4. `plan` 沿用已有 `task_url` 解析能力。规范化 root 和完整 TaskRef／stdin 示例已足以支持当前修复；额外的 integration 引用投影、结构化 `launch_input` 及有限 `required_fields` 归入独立便利项 L4，不阻塞 L3。实施 L4 时，调用者复用已确认的值；还缺业务选择时不能返回含占位字符串的“可提交输入”，多个候选不得自动取一个。
5. 只返回 JSON 输入结构，不返回待执行的 shell 命令。`launch_input` 是本次观察的便利投影，不是授权 token、原子快照或免复查凭证；仍需最新 human 意图及原 launch 准入。
6. 不让来源 Agent 使用 lead-only 的 `overview` 或 human-only 的 `control` 诊断是否创建成功；不把 Assignment ID、launch ID、Room ID 当作可互换标识。

本期不要求 `launch` 直接接受任务 URL，不新增持久 plan token，也不把预览、创建、Workspace 和 dispatch 合成跨存储事务。先使用现有 plan 的规范结果和明确的原 launch 请求。

### 12.8 补充实施单元、验证与退出标准

第 9 节统一规定推荐主线：**C1 → L1a → L2a → L1b → L2b → L3** 先闭合当前故障，随后推进 C2、选择入口及 C4。以下子阶段替代原来过粗的 L1／L2 实施行。L1a／L2a 不依赖仓库预检前移；全部协作修复都不依赖 schema 7。

| 单元 | 必要改动与边界 | 主要代码落点 | 退出条件 |
| --- | --- | --- | --- |
| L1a 验证原因与角色诊断 | 保留仓库／分支验证原因，准确解释 overview／Assignment 缺参；补足实际可用命令的 TaskRef／stdin 帮助。暂不改变创建顺序 | `internal/platform/scion/repository.go`、Scion `workspace.go`、既有诊断映射、`collaboration_cli.go`、公共 guide／usage | 空库、缺分支、身份／权限、读取失败可区分；不改原 writer 或创建状态机；不承诺此阶段已经避免部分创建 |
| L2a 原 launch 纯查询及部分结果 | 分离纯读取与可继续创建的恢复函数；提供来源 `launch-status` 和已有阶段结果。暂不增加跨 ID 去重 | `collaboration.go`、`collaboration_conversation.go`、`collaboration_cli.go`、`server_access.go`、原状态读取 | 可核对已创建 Room／Workspace／control；查询无写入、runtime 启动或远程 I/O；原恢复、权限与未知结果保护保持 |
| L1b 仓库预检前移 | 共享有界只读仓库检查，在新建前校验基线，plan 返回 readiness；保留创建后的最终校验 | `workspace_platforms.go`、Scion 原验证贡献、`collaboration_conversation.go`、plan／preview | 已知空库不新建 Room／Workspace／claim；预检后变化仍被拒；原部分创建通过 L2a 可准确查询 |
| L2b 同来源跨 ID 防重复 | 在原创建锁内复查同来源意图，不增加协调器、不设全局 Epic 唯一约束 | `collaboration.go` 的原创建／回执边界及来源查询 | 同消息并发换 ID 不增加第二间房；新 human 消息的合法启动不误拦；旧多候选不自动合并／删除 |
| L3 协作链路验收 | 组合已经交付的诊断、帮助、查询、预检和去重，验证正常库／空库／中断恢复；此阶段不再承载新产品功能 | 原集成、浏览器及真实 DSH fixture、实施记录 | 当前故障闭环独立通过；Agent 无 schema 猜测或角色误用；原协作执行及结清不回归；不需要 schema 7 或 L4 |
| L4 plan 输入便利投影（独立体验项） | 按第 12.7 节补充 `launch_input`、明确 integration 引用和 `required_fields`；保持原接纳与复查 | 原 plan／preview 输出、CLI 帮助和平台 TaskSource 投影 | 输出可经真实 parser 复用；缺项和多候选明确；无授权／快照 token 或新增写入 owner |

每个开发子阶段都携带自身的组件／集成回归、必要指引和恢复验证。帮助只展示已可用能力；`launch-status` 随 L2a 实现展示，不在 L1a 提前推荐不存在的入口。L1a 可先准确报告前置失败，L2a 可独立提供原结果查询，它们均不必等后续创建优化。

L3 使用隔离集成／浏览器和真实 DSH＋模拟平台验证协作使用合同；真实平台和产物升级证据分别进入 C4b／C4c，不将模型通过当成后两者通过。全方案必需主线完成要求 L3 及 C4a／C4b／C4c 各自通过；L4 独立评估和交付，不作为当前故障修复、L3 或全方案主线完成的隐含前置。

必须增加的验收：

- 仓库默认分支名非空但完整分支列表为空：`plan` 报基线缺失，首次 `launch` 不创建 Room／Workspace／claim；不会自动写初始提交。
- 有分支但目标缺失、无有效 changeset、错误 schema、账号变化、权限拒绝、超时及取消：准确分类；输出受限且不泄露凭据／原始 stderr；不将读取失败当成空库。
- 预检后仓库或账号发生变化：原最终检查拒绝；若 Room 已保存，响应和 `launch-status` 保留实际部分结果。
- 已有旧部分 Room、同 ID 重试、响应丢失、并发换 ID、重启、多个历史候选：只查询／恢复原意图或明确冲突；不会增加第二间房、不自动清理旧目录。
- 原 Room 处于初始化中或失败状态时，反复调用 `launch-status`，确认 catalog、配置、目录、Workspace／control 记录均未被写入，未启动 runtime 或原生进程；随后明确恢复原 launch 时，仍能由原创建 owner 正常接续。
- 同原消息并发换 ID 只能保留一个已受理创建；来自新明确 human 消息的同根合法启动仍按原权限和准入处理，不被错误的全局 Epic 去重阻止。
- 原 paused／ended control 在重试中不被撤销，仍由现有 Workspace、成员、claim 和 settlement owner 负责。
- 来源私信调用 overview：返回角色原因；来源可读自己的 launch 状态，但不能读无关协作／定向内容或直接 control。worker 权限仍按原合同拒绝。
- `launch --help` 的完整 JSON／stdin 示例经实际 CLI parser 和带 execution credential 的隔离 HTTP 验证；故意用内联 JSON 文件名得到明确输入方式提示。
- 模拟平台下重复完整场景：空库 → 正确报告 → 测试外显式建立可用基线 → 复用同一被接纳意图继续；不得让 fixture 自动初始化掩盖产品边界。对创建前未接纳与创建后已有 Room 两种情况分别断言。
- 真实 DSH 用同一模型独立执行正常库与空库场景各至少 3 次；不得出现修改 payload 盲试、换 ID 探测、扫描二进制、发送 `probe` 消息或把权限拒绝解释成快照损坏。

优先扩展 `repository_test.go`、`workspace_scion_integration_test.go`、`collaboration_conversation_test.go`、`collaboration_defaults_test.go`、`collaboration_tool_admission_test.go` 及原浏览器／真实 DSH fixture。组件测试证明分类和副作用，真实只读查询证明当前仓库事实；两者不能替代修复后的隔离 launch／恢复验收。

本节不授权当前账号的仓库初始化、两间历史 Room 清理、协作恢复或日常服务升级。完成设计评估后，按明确选择的单元实施。
