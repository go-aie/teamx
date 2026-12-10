# 平台配置 CLI 与 Agent 指引统一方案

状态：C1、L1a、L2a、L1b、L2b 已实施，L3 隔离组合验收通过；验证及边界分别见 [C1 实施记录](implementation/platform-configuration-cli-c1.zh.md)、[L1a 实施记录](implementation/collaboration-verification-diagnostics.zh.md)、[L2a 实施记录](implementation/collaboration-launch-status.zh.md)、[L1b 实施记录](implementation/collaboration-repository-preflight.zh.md)、[L2b 实施记录](implementation/collaboration-launch-intent.zh.md)和 [L3 验收记录](implementation/collaboration-launch-acceptance.zh.md)。C1 的一项既有回归失败及 L2a 扩大 race 中一项未稳定复现的清理失败分别保留在实施记录，C2 已交付轻量帮助、provider 过滤及同源示例，同一模型三次 Scion 调用验证通过，见 [C2 实施记录](implementation/platform-configuration-cli-c2.zh.md)；C3a 已增加 Gmail CLI 薄入口，验证及边界见 [C3a 实施记录](implementation/platform-configuration-cli-c3a.zh.md)；C3b.1 已增加 Scion 仓库选择薄入口，验证及边界见 [C3b.1 实施记录](implementation/platform-configuration-cli-c3b1.zh.md)；C3b.2a 已增加飞书群选择薄入口，验证及边界见 [C3b.2a 实施记录](implementation/platform-configuration-cli-c3b2a.zh.md)；C3b.2b 已增加 GitLab 项目选择薄入口，验证及边界见 [C3b.2b 实施记录](implementation/platform-configuration-cli-c3b2b.zh.md)；C4 本机所选范围已通过：真实平台／仓库、协作产物恢复及旧冻结 Session 兼容门槛已结清；纯指引更新引发的原 Session 恢复失败已按用户授权完成最小修复，最终四平台归档和真实 DSH 复验通过。各轨道证据、首次失败及采用边界见 [C4 验收记录](implementation/platform-configuration-cli-c4.zh.md)。本文不授权修改运行配置、恢复失败操作或部署服务。

基准：2026-12-10 工作区，HEAD `9898235` 加当时已有改动。设计依据是当前成员配置、选择卡片、平台贡献和回执代码；实施前须复核相关文件，保留其他工作区改动。

补充范围（2026-12-10）：第 12 节记录 Epic 协作发起失败的进一步定位，并规定必要的仓库前置诊断、帮助、阶段结果与恢复改进。协作补充分单元实施；平台配置第二段主线按下述更新后的评审结论收紧。

评审收紧（2026-12-10，更新）：第一段故障闭环及其验收记录保持有效。第二段先交付轻量帮助并验证实际调用，再按需要增加 CLI 薄入口；不新增 HTTP 选择应用分支，不改变 schema 1–6，不强制四个平台接入同一种短命令。原 C3b.1 的 schema 7 信封设计退出本期主线；若将来证明存在无法从已有耐久记录可靠还原的信息，另行评审持久化合同，而非预定后续必做。协作状态查询继续保持纯读取。

## 1. 结论与范围

推荐在现有配置流程上收拢操作合同：**总开关和直接编辑先有清楚的入参；已证明有重复拼装负担的选择场景，再由 CLI 生成原合法请求；帮助与平台指引复用现有参数声明和经过校验的示例；服务端继续负责身份、观察版本、回执和最终写入。**

本次解决的是 Agent 选择操作、组合参数及恢复结果的负担。保留平台业务差异，不建设统一表单语言、通用工作流引擎或新的配置执行器。

必需交付及条件范围：

1. 对当前 Scion 参数混用给出具体错误，修正通用帮助和平台指引中的适用范围。
2. 整理帮助后先验证真实调用；仍有明显重复拼装负担时，按平台增加 CLI 简短提交方式，复用原接口和回执。Gmail 是优先候选，不是其他平台的技术前置。
3. 帮助与可执行示例复用现有参数声明；参数组合用少量明确检查，领域规则继续由平台实现校验，不新建条件规则框架。
4. 飞书、GitLab、Scion、已选择编入的 Gmail 保留各自合法路径；验收覆盖实际交付的帮助及入口，不要求全部新增选择应用协议。
5. 修复 Epic 协作发起中“业务前置失败被误报为参数错误”和“部分创建后被当作未执行”的问题，补齐来源 Agent 可用的原结果查询；详见第 12 节。

不包含：更改通知采集范围和默认偏好、自动初始化远端仓库、重写账号登录、通知／工具跨步骤事务、自动确认选择、重写既有 Workspace 执行器、批量迁移运行数据。工具首次设置继续沿用现有完整命令；本次统一其帮助和诊断，不额外设计另一套工具接入协议。第 12 节只调整协作的前置检查顺序、诊断及原操作恢复，不扩展任务分支发布、merge 或部署授权。

### 1.1 复杂度上限与不变的核心链路

本方案按以下边界评审实现；违反其中一项应缩小设计或停止该单元，不能以“统一接口”为由扩展核心：

| 边界 | 允许的增量 | 不引入的机制 |
| --- | --- | --- |
| 帮助与命令 | 原参数注册、少量固定用法、示例和适用范围 | 通用条件表达式、权限规则语言、全 CLI schema 框架 |
| 选择应用 | 解释确认结果并生成原成员请求 | 第二套配置 writer、四种载荷各自的执行／恢复流程 |
| 回执格式 | 复用 schema 1–6 和原回执恢复；保留 Gmail 已有选择绑定 | 新信封、新来源状态文件，或在旧业务分支追加新入口特判 |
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
| `internal/room/platform_member_cli.go` | 一个 FlagSet 聚合已选平台字段；通过参数是否出现判断短开关／完整模式；通用帮助同时介绍原生结果绑定 | 整理已有合法用法及参数互斥；按需补充 CLI 转换，保留现有命令前缀 |
| `internal/room/platform_member_current.go` | 总开关使用 `observe_current`，服务端生成稳定操作 ID；HTTP 校验区分未出现与显式零值 | 保持总开关语义，不要求先读配置或补版本 |
| `internal/room/platform_member.go` | `configurePlatformMember` 共用来源、准确成员／账号、回执、准备与最终写入 | 唯一成员配置执行入口 |
| `internal/room/platform_member_store.go` | 成员入参与 schema 1–6 回执校验，保留各类配置载荷 | 保持原请求、格式及严格校验，不为 CLI 简化新增持久字段 |
| `internal/room/platform_selection_application.go` | 已有确定性 `selectionApplicationID`、应用状态投影及完整原生选择结果校验 | Gmail 复用已有绑定；不为其他平台强制扩展状态投影 |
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

本节总开关、直接编辑与 3.2 的 Gmail 简短入口已可用；`teamx` 在 Agent 中表示 `"$TEAMX_CLI"`。占位符来自已验证结果和真实 human 消息，不得自行猜测。新增入口完成前，现有合法命令继续有效。

### 3.1 总开关：保持现状

```sh
teamx platforms member notifications --platform-id ID --source-seq SEQ --enabled true
teamx platforms member tool --platform-id ID --source-seq SEQ --enabled false
```

服务端观察当前准确目标，派生原操作 ID，保留既有来源、范围、基线和工具 grants。总开关不接受选择引用、范围补丁、观察版本或自行生成的操作 ID。缺少首次必需配置时返回明确缺项，不猜仓库、不尝试其他账号。

### 3.2 已确认选择的简短用法：按需要提供

保留 `member notifications` 为配置命令。C3a 已为 Gmail 通知标签选择提供薄入口：由 CLI 读取原选择，通过已有 `SelectionConfig` 生成原完整请求，继续携带旧协议要求的选择引用、冻结版本及确定性操作 ID。编入 Gmail 通知能力时，用法如下：

```sh
teamx platforms member notifications \
  --from-selection PICK_ID --result-version V --source-seq SEQ
```

这里的 `--from-selection` 是 CLI 便利参数，不是新增服务端请求类型。服务端接收到的仍是已有合法请求，继续执行 schema 6 的完整原生结果校验。CLI 检查不能替代该校验。

C3b.1 按本次明确选择交付 Scion 仓库选择薄入口，减少确认后账号、仓库及稳定操作 ID 的重复抄写；保留显式通知观察版本和业务选项：

```sh
teamx platforms member notifications \
  --scion-from-selection PICK_ID --result-version V --source-seq SEQ \
  --notification-version N --enabled true
```

这里的 `N` 必须来自准确 `member get` 的原观察，显式 `0` 才表示未配置；CLI 从原卡片取账号、平台版本和仓库，并复用稳定 ID 算法。不传旧选择绑定字段，服务端收到的仍是原 schema 4 仓库补丁。可携带原 Scion 类型、间隔或接收起点选项；不能同时传两种起点、覆盖仓库／账号／操作 ID。直接编辑的完整命令继续有效。

C3b.2a 按本次明确选择交付飞书群选择薄入口，添加／替换意图和原通知观察必须显式提供：

```sh
teamx platforms member notifications \
  --lark-from-selection PICK_ID --result-version V --source-seq SEQ \
  --notification-version N --lark-selection-mode add
```

`add` 保留未选群；`replace` 只用于人类明确要求的完整群范围替换，卡片必须包含跨页在内的完整目标列表。未勾选不构成移除授权，意图不明确时不能提交。CLI 从原卡片恢复账号、平台版本、群及明确选择的消息模式，派生稳定操作 ID，构造原 schema 1 范围补丁；省略的消息模式和私聊设置保留。若请求独占整体接收，还需显式 `--private-enabled false`；替换本身不会启用暂停的群分支，确需恢复时提供 `--group-enabled true`。原完整编辑仍可用。

C3b.2b 按本次明确选择交付 GitLab 项目选择薄入口：

```sh
teamx platforms member notifications \
  --gitlab-from-selection PICK_ID --result-version V --source-seq SEQ \
  --notification-version N --events-enabled true
```

CLI 从原结果恢复账号、平台版本、项目及可选事件过滤，派生稳定操作 ID，构造原 schema 1 聚合通知补丁。通知观察仍显式提供；选择本身不启用来源，示例中的 Events 启用必须来自原 human 请求。省略的过滤保留，明确空过滤表示全部活动；空项目选择拒绝，不清空已有配置。Todos、共同 desired version、collector 应用状态与独立采集进度沿原 owner 处理，原完整编辑继续可用。

新增便利参数遵守以下约束：

| 值 | 处理 |
| --- | --- |
| 选择 ID、准确结果版本、source seq | 明确提供，读取准确已完成结果；等待、取消、过期及错误来源不得继续 |
| 平台／账号／所选对象 | 仅从原结果取得可确定的值，不允许同一短命令重复覆盖；服务端仍独立校验原请求 |
| 操作 ID | 使用稳定规则，优先复用已有算法；不因冲突或未知结果换 ID。确定性 ID 本身不等于持久选择绑定 |
| 观察版本 | Gmail 使用原冻结 context；其他平台若实施短入口，仍要求原路径所需的显式观察值，0 不等于未提供 |
| 业务选项 | 只接受原路径已有且含义明确的选项；添加／替换、接收时间等不由通用层猜测 |
| 恢复 | 按原回执比较和返回，禁止重算相对起点、刷新观察或绕过未知提交保护 |

不新增 `selection apply` 写命令。Gmail 保留原 `selection status.application`；其他平台继续使用选择查询与成员操作查询，不承诺统一 application 投影。选择 acknowledge 仍不表示配置已应用。

### 3.3 直接编辑：保留必要的观察前提

用户给出准确仓库、项目或会话且不需要卡片时，保留现有完整用法：

```sh
teamx platforms member notifications \
  --platform-id ID --platform-version V \
  --notification-version N --operation-id STEP_ID --source-seq SEQ \
  --enabled true --scion-repository OWNER/REPO --scion-object-type issue
```

这一路径继续使用原类型化参数或独立来源配置 JSON。完整替换和范围编辑必须保护准确订阅的观察版本；不以“少传参数”为由让服务端自动取最新版本并覆盖旧观察。

仅在实际实施的简短入口中自动解析能由选择结果唯一确定的值。直接编辑的业务操作 ID 仍由调用者稳定提供；不设计任意补丁的自动 ID 推导或隐式 CLI 缓存。

### 3.4 用法选择及兼容参数

C2 只整理已有短开关与完整编辑，不要求重写原模式判断。某个平台实施简短入口时，仅在 CLI 参数构造边界增加明确、有限的互斥检查，转换后复用原请求；不改所有旧调用路径。

旧 `--selection-operation-id`／`--selection-result-version` 继续承担当前完整原生配置的服务端绑定合同。Gmail 薄入口仍须生成这些字段，不能在服务不兼容时删除引用降级写入。它们不适用于 Scion 仓库补丁、飞书范围或 GitLab 项目参数；新增 CLI 便利参数不能与这些底层字段混用。

帮助按实际能力显示：未实施简短入口的平台只列出现有合法用法，不为三种形式齐全而虚构能力。

## 4. 帮助、指引和校验的共同来源

### 4.1 贡献位置及最小声明

参数名称、类型和基本帮助继续由 `ConfigureFlags`、`ConfigureMemberFlags` 等现有收集器注册到 FlagSet，保留这一份语法来源。Catalog 只在已有贡献旁补足支持的用法、provider／selection kind、参数分组和示例 argv，不另建字段定义表或全局 provider 能力表。

轻量声明只承担两类新增消费者：按平台／用法筛选帮助，以及把同一示例插入指引并交给真实 parser 校验。参数详情从实际注册结果读取；示例引用未注册字段、重复参数归属或未支持用法时明确失败。工具和协作帮助复用这些有限的表示／渲染函数，不要求它们进入平台通知的贡献模型。

C2 只声明已可用的能力和示例，不提前为未选 C3 设计选择投影、业务选项或 application 元数据。某个平台不需要简短入口时，不要求补齐对应贡献字段。

模式互斥与必要字段用少量明确的无 I/O 校验函数表达，不设计任意条件表达式。CLI 校验参数出现情况，并在已实施的薄入口中转换为原请求；HTTP 沿用原 DTO 解码和独立校验，保持显式 null／0 的区别。HTTP 不接收 CLI 便利模式，也不依赖 FlagSet、命令参数名或 Markdown 正文才具备正确性。

“同源”限定为语法、适用范围和可执行示例同源。权限、平台默认、业务类型、观察版本、恢复约束继续由现有 typed codec／validator 和 owner 负责；指引中的这些说明仍是经评审的任务正文，不尝试从参数元数据生成全部业务流程。已有合法命令不需要为了换帮助系统而重写 parser。

### 4.2 两类帮助

```sh
teamx platforms member notifications --help
teamx platforms member notifications --provider scion --help
teamx platforms skill --provider scion --topic configuration
```

以上按平台过滤能力已由 C2 交付：

1. 无 provider 的帮助先展示已可用的短开关／完整编辑、必要公共字段和按平台读取方式，不默认打印所有平台参数；短选择入口仅在对应 C3 交付后加入。
2. 指定 provider 的帮助展示公共字段及该平台支持的参数、合法组合与一个主要示例。
3. `platforms skill` 增加 provider 过滤，组合公共边界、所选任务和所选平台正文。任务正文足以完成对应操作，不要求先读完整多平台指引。
4. `--provider` 在成员配置命令中仅用于帮助投影；实际写入仍由原合法请求确定 provider，CLI 薄入口只能从准确选择恢复它。写命令携带该帮助参数时明确拒绝，避免引入第二个路由来源。
5. 本地帮助不读取凭据或访问平台；未编入的 provider 明确不可用。服务端 Skill 沿用现有部署禁用理由和资源上限，不建议对不可用模块继续登录。

完整帮助仍可通过明确的全部参数入口查看，例如 `--help-all`；需要同步验证 Go FlagSet 对帮助参数位置的处理，不能让 `--help` 提前返回导致过滤失效。

### 4.3 指引如何维护

公共指引说明选择哪种用法、原来源、恢复与结果含义；平台正文说明业务前置条件、默认值、范围和固有限制。命令示例通过声明渲染或受同一 argv 合同校验，不能在 CLI 字符串和 Markdown 中各手写一份不同语法。

保留“接入”统一用户意图：复用／连接准确账号，按请求分别完成通知和工具；明确“只连接”“不要通知”等约束优先。配置完成反馈通过 `send` 发布，逐项报告实际结果。帮助不要求用户理解 schema、内部 ID 推导或协议模式名称。

## 5. 简短入口如何复用现有配置流程

### 5.1 本期转换边界

本期路径是：

```text
CLI 读取准确的已确认选择
→ 平台纯转换构造现有合法成员请求
→ 原 /v1/platforms/member/notifications
→ configurePlatformMember 与原 writer
→ 原成员操作回执
```

不新增 `selection_application` HTTP 分支，不增加配置执行器、来源状态文件或通用选择应用框架。平台转换复用已有 Catalog 能力；Gmail 使用 `SelectionConfig` 生成配置，并通过原 settings codec 编码，不在 room 包复制 Gmail 的筛选语义，也不依赖内置平台包。

CLI 负责参数形状、准确读取和请求拼装；服务端继续独立校验当前合同中的成员、来源、账号、观察版本和配置。Gmail 的选择关联仍由原服务端绑定校验保证。其他平台若增加便利转换，只承诺保留原直接编辑路径的保障，不能把客户端检查描述为新增服务端持久绑定。

只共享确有多个消费者的纯辅助函数；不提前新增跨平台的选项注册、回执验证和状态分派接口。工具首次接入及纯开关维持原流程。

### 5.2 读取、提交与恢复

1. 从原绑定上下文读取指定选择，核对 completed、准确 result version、human 结果、成员和原来源；不能以猜测的对象名替代缺失结果。
2. 使用稳定操作 ID 查原回执。存在记录时沿原输入比较与查询合同处理，不能仅凭 ID 相同就忽略新的冲突选项；不能先刷新配置版本再否决原操作。
3. 无原回执时，使用原冻结值或调用者保留的显式观察值构造原请求。不自动读取最新版本覆盖旧观察，不引入隐式 CLI 缓存。
4. 以原请求进入服务端准入、准备、unknown 预留、最终复查和保存；这些流程不识别 CLI 便利参数。
5. 超时、响应丢失或 unknown 继续查原操作。若原请求不能从已冻结输入稳定重建，或无法正确比较重试选项，该平台短入口不得交付；先收缩参数能力，再决定是否另议持久化。
6. 返回原回执。通知保存后，Workspace 关联继续由现有 owner 按 human 勾选接续；选择 acknowledge、工具结果和通知结果独立。

同来源已经通过旧完整命令保存的操作不能被新 ID 绕过。复用原成员状态查询和 source fence；候选不明确时报告冲突，不自动挑选、合并或再次写入。

### 5.3 必须保留的观察语义

- Gmail 使用原卡片 context 中的订阅身份、版本和 base config；应用时不重新读取最新配置拼接。完整设置与卡片任一侧保存，仍应使另一侧旧观察冲突。
- Scion／飞书／GitLab 保留原编辑需要的准确平台和通知观察版本；不能为缩短命令而改变观察时机或默认读取最新值。
- 显式 0 表示准确观察到未配置；缺失、读取失败及空响应均不表示 0。
- 接收起点仍由原配置 owner 按现有规则处理；同操作重试不能重新解释“现在”。日期、时区和添加／替换属于业务输入，不机械省略。

## 6. 平台范围与保障边界

| 平台／选择 | 本期默认路径 | 简化的条件与不变边界 |
| --- | --- | --- |
| Scion 仓库 | C3b.1 从原卡片生成现有仓库补丁；完整命令继续可用 | 显式保留原通知观察版本与业务选项；保留原仓库验证、通知类型／起点约束和 Workspace 勾选，不宣称新增选择创建身份的端到端绑定 |
| 飞书群 | C3b.2a 从原卡片生成原添加／替换补丁；原范围编辑保留 | 显式添加／替换与通知观察；含义不明确则停止，保留私聊、未请求群、消息模式、提及规则及采集进度 |
| GitLab 项目 | C3b.2b 从原卡片生成原项目／Events 补丁；完整编辑保留 | 保留 Events／Todos 聚合版本和应用状态，不唤醒暂停的 Todos；省略过滤保留，明确空过滤表示全部活动，空项目选择拒绝 |
| Gmail 邮件筛选 | 原完整配置及 schema 6 选择绑定 | C3a 用 CLI 消除手工 JSON 拼装；保留冻结 context、include／exclude、暂停、基线和订阅身份，不允许短入口覆盖冻结值 |
| 账号选择 | 原账号选择／登录后分别配置 | 不作为通知范围，不开放通用通知应用 |

直接编辑仍执行原生资源验证。若希望增加 Scion 所选仓库创建身份与最终保存的严格绑定，应单独说明现有路径的缺口和需要新增的证据，不能把它默认为本期薄入口已有的保障。

一个平台保持原命令不意味着未完成本期主线；退出条件是该平台实际任务能稳定执行且原业务语义保持。新增短入口只声明已实现、已验证的 kind。

## 7. 回执、幂等与持久化取舍

### 7.1 继续使用原成员回执

Gmail 保持现有 `selectionApplicationID` 算法、原选择引用、schema 6 严格校验和 application 状态。其他平台保持原格式及成员状态查询；若按需提供选择快捷参数，稳定 ID 只承担操作寻址，不自动获得 Gmail 的完整绑定语义。

业务输入继续遵循原规范化与冲突比较；集合顺序、缺省和显式清空不随帮助整理改变。查到原回执后按原合同返回，不重新展开默认值或计算时间。同来源旧步骤继续由原 source fence 保护，不允许以新入口绕过。

### 7.2 本期不升级 schema；新增持久化须先证明信息缺口

**硬约束：不为了支持新入口，在所有旧路径中不断增加特殊分支。** 本期 schema 1–6、原严格 validator 和统一原子保存保持原合同；不实现 schema 7 信封，不增加 origin 元数据管道，不把新增证据塞入旧字段或悄悄改变旧版本含义。

原 schema 7 设计试图解决的“原始选项／观察前提与执行值分离、跨重启选择关联”退出本期交付范围。它们不是删除后仍可宣称具备的保障，也不是预定未来必做的工作。若实际业务确实需要，另行评审：

1. 列明需要保存的业务事实及一个现有记录无法正确处理的恢复／校验场景。
2. 证明该事实不能从不可变选择和原操作记录唯一、可靠地推导；可推导则优先复用，不复制权威状态。
3. 比较最小成员操作扩展与信封的生命周期成本，明确来源、实际输入及结果各自的 owner；不只以 codec 隔离作为架构合理的证明。
4. 若新事实参与正确性判断，明确旧 reader 的拒绝／升级边界。新增 JSON 字段但保留旧版本号不等于没有改变持久化合同；不提供会丢掉新保障的静默降级。

评审通过前，不扩大本期接口／测试／发布门槛，也不阻塞 C2 和原协议上的薄入口。

### 7.3 恢复与版本组合

- unknown 或应答丢失：查询原操作，不换 ID、不更新观察版本、不重新冻结起点或再次调用 writer。
- 已完成回执：重复请求按原合同返回；原回执描述历史操作，不等于当前通知设置。
- 接纳前明确失败与提交结果不确定保持区分；修正参数前核对原结果和实际配置，不把业务冲突当作自动重试条件。
- 本期没有新磁盘格式迁移门槛；仍要验证打包 CLI／服务、原 schema 1–6 回执及中断／重启的兼容性。
- 新 CLI 通过原接口提交。协议或模块不匹配应明确报错，尤其不能删除 Gmail 的选择引用改成无绑定写入；服务端始终按原合法请求独立校验。
- 已冻结 Session 中的旧指引不触发强制重建；保留旧合法入口，按现有结清规则处理会话迁移，不作为帮助更新的附带操作。

## 8. 具体诊断及恢复指引

复用 `requestDiagnostic`、`invalidField`、`configurationNotApplied` 和 CLI 错误格式。CLI 能判断的形状错误在请求前返回；原 HTTP 请求仍独立检查原合同，不能依赖调用者经过 CLI。未实施的快捷方式不提前列为可用诊断或恢复命令。

| 情况 | 预期反馈及行为 |
| --- | --- |
| Scion 补丁混入旧选择绑定参数 | `invalid_combination`，指出参数名及其仅适用于完整原生配置；给出 Scion 正确入口，不访问远端、不落记录 |
| 已实施的 `from-selection` 同时带 platform／operation ID | CLI 返回 `invalid_combination`，说明由原结果解析或派生；不发送新 HTTP 模式 |
| 原编辑或已实施的部分选择入口缺少通知版本 | `missing_field`，指出需要保留准确 `member get` 的观察值，显式 0 才表示未配置 |
| Gmail 完整结果带新版本或覆盖字段 | 拒绝覆盖，使用原冻结 context |
| 账号选择或未支持 kind | `unsupported_operation`，说明该结果只完成选择，列出实际后续方式 |
| 等待／取消／过期或结果版本错误 | 明确相应状态，不能进入配置，也不建议循环重试 |
| 原设置已变化 | 沿用准确 `version_conflict`／subscription identity 冲突，停止并核对最新意图 |
| 未知回执 | 原 operation ID 与只读查询提示，禁止自动重放 |
| 通知已保存、Workspace 失败 | 分别报告结果；只引导既有 Workspace 重试，不再次开启通知 |

复用现有诊断字段表达上述 reason；若需扩展结构，仅增加稳定的模式／参数原因字段，不新建平行错误模型。`next_action` 只提供允许的动作和条件，不输出可绕过原观察的“换 ID 重试”命令。

不得用一次 `invalid room request` 推断平台宕机；已知参数问题应准确报告“本地配置请求无效，尚未保存”。接纳后未知与确认未执行必须在所有 CLI 包装层保持区分。

## 9. 实施阶段与完成门槛

第一段故障闭环的阶段编号、实现和验收记录保持不变：

```text
C1 参数诊断与即时指引
→ L1a 仓库错误原因及角色／缺参诊断
→ L2a 原 launch 纯查询及部分结果
→ L1b 仓库预检前移
→ L2b 同来源跨 ID 防重复
→ L3 协作链路验收
```

第二段调整为“必需主线＋按需分支”：

```text
C2 轻量帮助、指引同源及实际调用验证
→ 若已有路径稳定，直接进入 C4
→ 若仍有明确拼装负担，选择一个对应单元：
   C3a    Gmail CLI 薄入口（原 schema 6）
   C3b.1  Scion CLI 简化（按需，原协议）
   C3b.2a 飞书 CLI 简化（按需，原协议）
   C3b.2b GitLab CLI 简化（按需，原协议）
→ C4 实际交付范围的组合、模型、真实平台与产物兼容验收
```

这些 C3 单元互不依赖，按真实需求逐个交付，不是四项必做的串行链。C3b.1 保留编号便于对照旧文，但职责已由“新信封隔离”改为“Scion 按需 CLI 简化”，不再包含 schema 7。C3a 适合优先处理 Gmail 的机械 JSON 拼装；若当前只使用 Scion，则不必先实现 Gmail。

**C1、L1a、L2a、L1b、L2b 的实施与 L3 验证边界见文首记录；C2、C3a、C3b.1、C3b.2a、C3b.2b 已完成，C4 的组合／模型、真实平台及产物恢复三轨本机验收均已通过，首次失败、修复和验证边界见 [C4 记录](implementation/platform-configuration-cli-c4.zh.md)。** C2 同一模型三例 Scion 调用均无参数试错，通知／工具各只提交一次；本次薄入口只减少确认后账号、仓库及操作 ID 的机械抄写，不把 C2 通过样本改写为失败，也不宣称减少查询次数。验证及边界见 [C3b.1 实施记录](implementation/platform-configuration-cli-c3b1.zh.md)。飞书 C3b.2a 按本次明确选择交付，独立验证及边界见 [实施记录](implementation/platform-configuration-cli-c3b2a.zh.md)；不以 Scion 样本替代飞书验收。GitLab C3b.2b 按本次明确选择交付，验证及边界见 [实施记录](implementation/platform-configuration-cli-c3b2b.zh.md)。第一段已提供准确诊断、原结果查询、仓库预检及同来源跨 ID 防重复；L3 的隔离集成、浏览器及同模型正常库／空库各三次真实 DSH 已通过，真实平台与产物升级仍分别归 C4b／C4c。`plan.launch_input` 继续单列为 L4，不成为接口简化或 C4 的隐含前置。

| 阶段 | 交付 | 主要落点 | 完成门槛 |
| --- | --- | --- | --- |
| C1 请求诊断与即时指引修正（已实施） | 保留当前参数诊断、合法请求及结果区分 | 原 CLI、store validator、诊断及配置正文 | 见原实施记录，不因第二段重做 |
| C2 轻量帮助及使用验证（已实施） | 参数分组、合法示例、provider 过滤、任务正文整理；验证当前 Scion 接入并记录剩余负担 | 现有参数收集器、Catalog 指引及 CLI 帮助 | 示例经真实 parser 验证；无新参数框架；资源隔离和正文上限保持；真实任务结果与调用记录足以判断是否还需 C3；九个主要示例的真实 parser／writer 和回执重试、资源隔离及同模型三例 Scion 验证已通过，边界见 [实施记录](implementation/platform-configuration-cli-c2.zh.md) |
| C3a Gmail 薄入口（已实施） | CLI 读取已确认选择并生成原完整请求，复用冻结 context、确定性 ID 和原绑定 | member CLI、现有选择读取、Gmail `SelectionConfig`／settings codec | Agent 不再拼配置 JSON；HTTP 请求及 schema 6 不变；冲突、应答丢失及原回执恢复正确；无新增服务端分支；验证及边界见 [实施记录](implementation/platform-configuration-cli-c3a.zh.md) |
| C3b.1 Scion 简化（已实施） | 按明确选择减少原卡片账号／仓库／操作 ID 的重复抄写，构造原仓库补丁 | member CLI 与原 Scion 贡献；共用准确选择读取 | 原 schema／writer 不变；稳定重试、原观察与 Workspace 独立结果验证见 [实施记录](implementation/platform-configuration-cli-c3b1.zh.md)；不宣称新增持久选择绑定 |
| C3b.2a 飞书简化（已实施） | 明确添加／替换后生成原范围补丁 | member CLI 与原 lark 贡献 | 原协议、私聊、未请求群、消息模式、提及条件、采集进度及恢复验证见 [实施记录](implementation/platform-configuration-cli-c3b2a.zh.md)；无新持久选择绑定 |
| C3b.2b GitLab 简化（已实施） | 项目／过滤值到原聚合配置请求的薄转换 | member CLI 与原 gitlab 贡献 | 保留共同 desired version、collector 应用状态及独立进度；不唤醒暂停 Todos；原回执恢复及验证边界见 [实施记录](implementation/platform-configuration-cli-c3b2b.zh.md) |
| C4 实际交付范围验收（必需，已通过） | 按下列轨道验证 C2 和已选择交付的 C3；未选 C3 明确记录，不作为欠缺功能 | 既有 fixture／browser／real 测试、打包产物及实施记录 | 实际交付范围和必要共用回归通过；不以四平台都有新入口作为完成条件 |

实施约束：

- C2 不引入业务请求／回执格式变化；真实调用能稳定完成时，可以结束功能开发并进入 C4，不为凑齐阶段继续增加抽象。
- C3 每次只做一个平台的可用闭环，携带必要帮助、组件／集成、恢复及模型验证；不先拆出没有实际消费者的公共投影框架。
- C3 的进入依据是具体失败样本或明显机械拼装负担；退出依据是该负担消除且原语义不变。若需要新 HTTP 合同、持久字段或修改核心恢复流程，停止扩大该单元，按第 7.2 节另行评审。
- 实际交付哪个平台才展示哪个新用法。稳定 ID、未知提交和版本保护随单元验证，不等 C4 首次发现问题。
- 不支持某个新快捷方式不影响另一个已验收平台；不能因此报告所有平台均已增加简短入口。

C4 分别记录以下证据，不相互替代：

| 验收轨道 | 检查范围 | 完成含义 |
| --- | --- | --- |
| C4a 组合与真实模型 | 实际交付的帮助／入口、受影响平台组合、必要浏览器及共用回归；复用仍适用的第一段证据 | 候选中原路径及已实施的新入口正确工作；保持原路径的平台按帮助变化验证，不强制运行不存在的新入口 |
| C4b 真实平台隔离验证 | 准确账号、只读原生事实、受影响的隔离配置及必要接收结果；保留第一段仍待验的真实平台边界 | 真实链路验证通过；不改变正式订阅或执行未授权远端业务写入 |
| C4c 产物兼容与恢复 | 打包 CLI／服务组合、原 schema 1–6 回执及中断／重启恢复；保留第一段仍待验的产物边界 | 候选兼容性与恢复通过；没有新格式迁移门槛，也不表示已升级日常服务 |

正式部署是验收之后的独立交付动作，需明确授权。任一轨道缺少证据须保留待验，不能把 L3 或模型通过扩大为真实平台／产物通过。C3 未选择实施须记录理由，但不是全方案必需主线未完成的原因。

各单元只修改必要消费点；若确需新增公开贡献字段，沿现有 public Compose／叶子包转换，在该单元验证 Catalog clone、组合及外部 module。独立 module 不得导入 `internal`；不提前搭建通用能力注册体系。

## 10. 验收设计

### 10.1 合同与集成

使用现有隔离配置及模拟提供方，覆盖下列不变边界；涉及新入口的条目只对实际选择交付的 C3 单元执行，不以此强制实现其他平台：

1. **原故障**：Scion typed patch 与旧选择绑定参数混用，CLI 不发业务 HTTP，直接 HTTP 同样拒绝；错误含具体原因。
2. **合法路径**：原短开关、完整编辑和旧 Gmail 原生绑定保持行为；同类型多个账号、Room instance／Membership 隔离不变。
3. **已实施的新入口**：CLI 读取准确已完成结果并构造原合法请求；不允许覆盖结果确定的值；错误来源、human result 或结果版本不发配置请求。Gmail 原服务端继续独立拒绝绑定不匹配，其他平台不宣称新增同等级持久绑定。
4. **观察保护**：0 与未提供区分；部分结果旧版本被拒；Gmail 完整设置与卡片两种先后保存都拒绝覆盖；远程准备中变化再次被拒。
5. **防重放**：沿原请求输入与 ID 比较；改变选项不能换 ID 绕过冲突，不能只凭 ID 返回不相干结果；成功后再改设置，原请求重试只返回旧回执；unknown／应答丢失／重启不再次写入。
6. **旧操作恢复**：同来源已由旧完整命令应用时，新入口不会另建一笔写入；返回可核对的旧回执或明确冲突。
7. **Scion 业务**：原嵌套仓库读取与身份校验保持；仅 open Issue 新建通知；非法起点拒绝；相对起点重试固定；通知、工具和 Workspace 结果独立。不把原生身份验证等同于新增选择创建身份的端到端绑定。
8. **飞书业务**：添加／替换含义明确；保留原私聊、未请求群、消息模式和采集进度；账号／群目录变化不错误放行。
9. **GitLab 业务**：Events／Todos 共同 desired version 和 pending／errors 保留；单分支修改不唤醒另一分支；不将 desired 保存等同 collector 已生效。
10. **Gmail 业务**：include／exclude、暂停状态、接收起点、已处理和 pending 进度保持；C3a 的配置 JSON 由 CLI 复用原贡献构造，服务端按原 schema 6 独立验证与冻结选择等价。
11. **格式与资源**：schema 1–6 读取／保存沿原合同，无新字段、新信封及选择状态文件；原限长、严格校验和原子保存保持；新增贡献字段时验证 Catalog clone／外部 module／未选平台资源不泄漏。
12. **原链路复用**：对已实施的薄入口，以相同输入比较其与合法原命令生成的 HTTP 请求、实际 writer、账号 Call、版本检查、订阅／desired settings、采集进度及 Workspace 接续；业务与恢复效果一致，不新增来源元数据管道。
13. **回归边界**：旧直接编辑和纯开关不新增选择引用要求；Gmail 薄入口仍沿 schema 6；CLI 转换失败不改变选择 acknowledge、工具绑定、Inbox 消费或 Session／任务结清状态。

优先扩展既有 `platform_member_current_test.go`、`platform_member_scion*_test.go`、`platform_selection*_test.go`、`platform_gmail_selection_integration_test.go`、`scion_notification_workspace_integration_test.go`、`guidance_selection_integration_test.go`。测试应证明写入、回执和身份行为，不能只断言帮助出现某句话。

同源示例测试将类型占位符替换为合法 fixture 值，经真正的 CLI parser 和隔离 HTTP 服务执行，断言最终配置与回执；同时覆盖示例的冲突组合。Markdown 渲染／示例校验不需要运行 shell，不执行用户文本。

### 10.2 浏览器和 Agent 行为

- 复用现有选择卡片浏览器测试，覆盖默认助理、新私信、群聊准确负责成员，桌面／手机、刷新、重复提交和中断恢复。
- Scion 完整场景：仓库选择 → 通知应用 → 独立工具结果 → 人类勾选的工作仓库接续；取消勾选不初始化；Workspace 失败不回滚通知。
- Gmail 覆盖卡片与完整设置互相使旧观察失效；飞书／GitLab 验证实际保存范围和原有状态，而非只看模型答复。
- C2 先针对当前 Scion 接入做同模型、相同初始 fixture 的调用验证，正常场景至少 3 次独立运行，记录命令、失败原因、查询／配置请求数与仍需手工拼装的部分。其他平台按帮助改动做必要回归；进入某个 C3 后，再对该平台正常场景做至少 3 次新旧路径对照，异常覆盖混用、版本冲突、取消和应答丢失。已有证据仅在候选及场景仍适用时复用。
- 硬门槛：当前主场景按指引不出现参数试错，得到真实结果并保留恢复能力。已实施的 C3 还须证明其明确针对的重复拼装被消除；C3a 不再要求 Agent 拼 Gmail 配置 JSON。保持原命令的平台允许原有明确业务字段，不因未实施短入口判失败。必要输入读取、选卡和结果查询不计为参数试错。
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
3. 保留合法原协议和历史回执；四个平台有明确且经过验证的现有帮助与指引，但不要求全部新增选择入口或统一 application 状态。

实现审查以第 1.1 节为复杂度上限：帮助整理与 CLI 纯转换不扩展为核心业务或格式改造。新持久事实必须按第 7.2 节另行证明必要性；不因需要支持更多入口，就增加信封、统一状态或第二套恢复机制。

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

第 9 节统一规定推荐主线：**C1 → L1a → L2a → L1b → L2b → L3** 先闭合当前故障，随后推进 C2、按需选择的 C3 及实际交付范围的 C4。以下子阶段替代原来过粗的 L1／L2 实施行。L1a／L2a 不依赖仓库预检前移；全部协作修复都不依赖 schema 7。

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
