# 对话交互卡片

2026-11-28。对应[统一呈现与平台解耦方案](../CONVERSATION-INTERACTION-CARDS-REFACTOR-PLAN.zh.md)的 K1／K2／K3。K3 后端职责整理已实施，定向 race 与 Chromium 通过；整体本地回归仍有未通过项，真实平台／模型专项门槛单列。

飞书连接／补权／账号／群、GitLab 连接／账号／项目、Scion 账号／仓库均显示为原 Agent 的独立交互消息。原 human `source_seq` 仍是授权依据；卡片没有虚构 Seq，不发送新消息、不改变已读或创建模型输入。一个请求的连接、账号和对象选择分别保留各自记录。

K1 在连接视图增加 `created_at`、`source_author`，选择视图增加同名原操作人；这些元数据来自持久操作，当时仅增补 HTTP 页面视图。引导文字的可选持久字段见下文。前端在一个边界规范化，明确支持的平台／kind；未知交互只显示不可操作提示，缺少元数据时提示刷新，不猜测历史身份或时间。

`conversation` 只接收行 ID、Agent 身份、原 source Seq、创建时间和保存的引导文字。`application` 装配普通时间线变化回调；消息模块不再调用卡片模块。按创建时间保留纳秒精度，相同时间按稳定 ID 排序；普通消息继续按 Seq。来源不在当前连续历史页时，只展示创建时间落入窗口的操作。清空后不恢复旧 source 的卡片；授权返回仍补读连续历史范围并定位原操作。

刷新、完整消息对账和历史补载复用活控件；旧日期分隔线先清理，保留本次“新消息”分隔线，防止重新排列时连带摘下正在输入的卡片；私信自动打开成员详情时保留正在编辑的对话控件焦点。阅读位置可以用真实消息或稳定交互行作为锚点。作用域包含 Space、安装、operator、Room/service 身份；命令结果和不确定结果经既有 `supersede("interactions")`／`observe("interactions")` 核对，迟到观察不能覆盖新结果。原 Agent 移除或替换后仍允许原人类取消等待中的选择，禁止继续提交或授权，不转交新成员。同版本视图仍更新 continuation 和授权资料；观察失败撤下活授权入口并保留回执与草稿。沿用原单一 SSE。

完成、取消、过期和失败卡片默认收起为准确摘要，可展开只读详情；unknown 保留待核对含义。摘要保留本次账号／实例、项目路径、群或仓库信息，完整细节和原授权检查说明收进详情；接续只显示独立短提示。选择成功不表示通知／工具已开启。已有 Scion 工作仓库进度和安全重试属于独立业务回执，仍保留在选择结果下方，不重新开放选择表单。

新 Room 结果事件仅包含平台、步骤及真实结果，核验后的群数量可以进入摘要；不公开私有账号、群名、项目路径、仓库名或凭据。首次发布沿用原保存动作冻结 `RoomSummary`；已冻结旧摘要在升级、回执丢失和重试时原样使用，event ID、digest、Seq 和受众不变。旧 Inbox 路径仍只交付原结构化结果，取消／过期不增加唤醒。

本记录更新了[Scion 对话配置](scion-conversation-configuration.zh.md)中“仅 Scion 独立、不收起”的呈现描述，以及[平台选择](platform-notification-selection.zh.md)的当前入口；历史真实平台／模型证据保持原范围。平台指南同步独立卡片、原操作恢复、文字仅编辑草稿和用户最终确认的边界。

## 操作自带引导文字

选择卡片的 `platforms selection start`，以及连接／补权的 `platforms connect start|authorize`，统一支持 `--message TEXT`。Agent 用一句简短 Markdown 说明当前步骤和下一步，与原操作一起创建；页面在同一 Agent 消息框内先显示文字，再显示表单，共用头像和名称。Scion 的账号／PAT 登录与仓库选择各自保存自己的引导，GitLab、飞书沿用同一公共规则。Agent 不再另行 `send` 重复的卡片说明；实际配置完成后的结果仍通过普通消息报告。

`message` 是操作和创建请求的可选顶层字段，上限沿用 Room 文本的 16 KiB，空白文字拒绝。文字与创建参数一样不可修改，同 ID 重试必须保留原文，变化返回冲突；status、草稿编辑、人类提交、取消及通知策略请求不能改写引导。文字不进入选择草稿、授权参数或结果事件摘要，现有原 Human `source_seq`、成员身份校验与单一路径接续保持不变。凭据和临时授权链接继续只出现在受保护控件中，不能放进引导。

操作文件直接持久化这段文字，创建时不额外写入 `RoomMessage`，也不增加 Seq、模型输入、已读或提醒事件。页面使用原 Markdown 渲染器，按原创建时间在聊天流中展示；对账保留原卡片 DOM、输入与焦点，完成后卡片按原规则收起，文字保留。刷新／重启从同一操作恢复，无需再匹配文字消息。纯文本消息历史／导出本轮不扩展。

旧操作缺少 `message` 时读作空文字，并保持原来的独立卡片；沿用现有 schema，不需要历史数据迁移，也不猜测或合并旧的 Agent 说明。以下 K1–K3 历史记录中的“磁盘字段不变”和“文字独立发送”只描述当时范围。

```sh
teamx platforms selection start --provider scion --kind account \
  --operation-id PICK_ID --source-seq HUMAN_SEQ \
  --message "请先登录 Scion，完成后我会继续帮你选择仓库。" --notify inbox
```

本轮验证：前端全量 980 项、嵌入资源／模块图及平台 Skill 检查通过；平台连接／选择／操作、GitLab、Scion、飞书补权及接续的定向 integration race 通过（84.2 秒）。新覆盖包括三平台 CLI 携带文字、同 ID 重试／文字冲突、非创建请求拒绝改写、HTTP 页面视图、取消终态与服务重启恢复、旧记录缺字段，以及创建不增加聊天消息。共享 Agent 指引与平台 workflow 的有效内容检查包含新规则。

Chromium＋真实 TeamX HTTP／CLI，使用隔离模拟平台，验证飞书授权、GitLab OAuth、Scion 登录／重新登录和账号→仓库两步；引导 Markdown 与表单共用消息框，1440／390／320 宽度、重载恢复、原控件／焦点和 PAT 清空检查通过，页面错误为 0。截图在 `.local/interaction-guidance/`；未部署，未使用真实平台授权或真实模型验证。复现入口：

```sh
node --test internal/web/tests/web*_test.mjs
NODE_PATH="$PWD/packaging/verifier/node_modules" \
TEAMX_CONNECT_BROWSER=1 TEAMX_SELECTION_BROWSER=1 \
go test -tags=e2e ./internal/room \
  -run '^(TestPlatformConnectConversationBrowser|TestGitLabConnectConversationBrowser|TestScionAccountSelectionLoginBrowser|TestScionRepositorySelectionBrowser)$' \
  -count=1 -v -timeout=6m
```

## 前端职责与新增卡片

K2 将 `platform-interactions.mjs` 收缩为操作快照、身份／版本约束、既有观察入口和时间线宿主的协调器。`application.mjs` 显式汇总 `(provider, operationType, kind, factory)` 注册项；重复键拒绝装配，未知键只显示不可操作提示。空 provider 的旧选择仅在 `interaction-view.mjs` 规范化为飞书。

`features/interaction-cards/` 中，`lark.mjs`、`gitlab.mjs`、`scion.mjs` 分别拥有授权、字段、候选转换、分页含义、准确选择和摘要事实；不互相导入。`connection.mjs` 和 `selection.mjs` 保留共同生命周期、稳定 DOM、dirty/base version、提交及只读回执。`controls.mjs` 提供小型 DOM 控件；`shell.mjs`／`results.mjs` 共用折叠、接续和结果文案，平台解释对象证据。没有新增 SSE、持久库或表单 schema。

GitLab 设置持有精确操作 ID、Room／Membership／source、观察版本、实例和服务身份的授权上下文；与聊天共用 `gitlab-authorization.mjs`，先通过现有 `interactions` 资源核对原操作，再绑定准确应用发起授权。版本或身份变化阻止继续；迟到返回不导航新视图。设置不再读取卡片缓存或构造临时卡片。关闭／重新打开仍使用原操作。

Scion 设置与卡片共用 `scion-authorization.mjs` 的 PAT 入口校验、登录请求、确定拒绝判定和原会话状态读取。启动响应不确定时只读同一 session ID，不重发 PAT。设置继续提示手动保存；卡片独立编排自动保存、核验和原选择重查。卡片销毁释放专属观察引用及密码，切作用域或迟到回调不再推进旧编辑器；销毁不请求取消业务。普通刷新复用活节点，pagehide 清空密码。

新增卡片时，在自身模块实现工厂并在 `application.mjs` 增加唯一注册项即可，现有平台模块、协调器和时间线不增加分支：

```js
const create = op => {
  const element = env.document.createElement("section");
  return {
    element,
    update(view) { /* 更新原节点；平台业务来自 view.data */ },
    dispose() { /* 释放观察、敏感输入和回调，不取消业务 */ },
  };
};
// 从 cardFactories(context) 的返回值加入：
[provider, "connect", kind, create]
```

工厂通过装配闭包接收 `env`、`runtime`、`actions` 和 `scope`。`scope.generation/current` 隔离异步返回；busy/error 仍归协调器；写后通过 `actions.reconcile()` 调用原 `supersede/observe("interactions")`。`refresh`、`clearSensitive`、`focus` 是按需生命周期钩子；新授权资源在原装配调度器注册，不另起轮询。共享选择编辑器的适配仅用于已有明确选择业务；新业务可直接实现上述三项接口。原连接／选择 HTTP、CLI、human-only submit 和磁盘字段不变。

轻量扩展测试仅在测试中注册额外进度卡片，和真实飞书实现共存，覆盖稳定更新、同版本 continuation、未知 kind 替换、作用域清理和销毁；不注册到产品。平台指南同步独立卡片、只读完成详情、原操作恢复及文字只编辑草稿的提交边界。

## 后端职责与原操作约束

K3 保留既有 schema、结构体字段、HTTP／CLI 参数、持久目录和 `ResultRef`。没有新增 DTO 层或迁移程序；兼容依靠原格式不变与旧记录读回／往返验证。

`platform_selection_handlers.go` 仅装配现有选择契约的三个处理器；`platform_selection.go` 保留权限、原操作接纳、HTTP 动作和通知策略。`platform_selection_lark.go`、`platform_selection_gitlab.go`、`platform_selection_scion.go` 各自负责输入／草稿／业务回执校验、查询与分页、远端对象证据。飞书群与消息范围、GitLab 项目 ID／路径和事件筛选、Scion 仓库创建证据与 Workspace 选择均保留。未知平台拒绝处理，空 provider 的旧记录仅在共同读取边界恢复为飞书。

`platform_selection_lifecycle.go` 共用当前身份／版本重查和终态提交。远端请求释放 manager 锁，返回后重读原操作；候选读取拒绝期间改动的草稿、取消、过期、成员或账号变化，提交可返回同版本并发胜出的已完成回执。公共提交统一设置 `ResultActor`、`ResultVersion`、`SubmittedVersion` 和 `ResultAt`，保存成功才唤醒既有交付；GitLab 项目提交因此补齐了原先遗漏的人类操作人。Agent 主动取消不写入不受原 schema／事件协议支持的 Agent `ResultActor`，沿用系统事件语义；取消回执可再次读取，仍不唤醒后续配置。账号选择继续共用准确连接与核验服务；公共账号准入从 GitLab 文件移入 `platform_member_accounts.go`，规则不变。

`platform_connect.go` 保留原 ID／source 的幂等接纳、状态读取、取消栅栏和明确分派；飞书的原生授权、补权、复用连接、checkpoint、settlement 和单一连接提交路径移入 `platform_connect_lark.go`，GitLab 的应用绑定、浏览器 OAuth、投影与取消留在自身文件。平台字段校验随业务归位。取消等待原生调用结束时重新读取原操作，保留结清期间已记录的应用／授权效果；重复取消返回原终态，不回写旧快照。

平台结果摘要归对应连接／选择文件，`platform_operation_summary.go` 仅保留分派与共用结果措辞。`operationContinuationLocked`／`deliverOperationResultLocked`、摘要冻结、旧通用摘要恢复、事件 ID／digest、单一路径交付和消费门禁保持原实现。没有更改 OAuth／PAT 协议、增加授权动作、重放写入或开放禁用平台。

新增固定 schema 1 JSON 夹具覆盖飞书／GitLab 连接、飞书账号／多群、GitLab 项目／多种筛选、Scion 仓库创建证据／Workspace 及对应旧通知回执，检查省略的 provider／ResultActor、完整字段和稳定引用。新增行为回归覆盖飞书候选读取期间改草稿、GitLab 提交／取消竞争与重复回执，以及连接取消结清期间产生的原生效果；沿用现有重启、unknown、身份、禁用平台、Space 与双输入路径测试。

## 验证

定向入口：

```sh
node --test internal/web/tests/web*_test.mjs

go test -race -tags=integration ./internal/room \
  -run 'TestPlatform(Connect|Selection|Operation)|TestGitLabConnect|TestGitLab(Project|Account)Selection|TestScion(Repository|Account)|TestUnified(ConnectionCancellation|OperationEvent)|TestSelectionSubmitPublishesRoomEvent|TestRoomClearProtectsAnEvent' \
  -count=1 -timeout=8m

NODE_PATH="$PWD/packaging/verifier/node_modules" \
TEAMX_CONNECT_BROWSER=1 TEAMX_SELECTION_BROWSER=1 \
go test -tags=e2e ./internal/room \
  -run '^(TestPlatformConnectConversationBrowser|TestDefaultAssistantPlatformConnectionBrowser|TestPlatformConnectSamePageConversationBrowser|TestGitLabConnectConversationBrowser|TestDefaultAssistantGitLabConnectConversationBrowser|TestGitLabConnectFirstApplicationConversationBrowser|TestGitLabConnectSamePageConversationBrowser|TestGitLabProjectSelectionConversationBrowser|TestPlatformSelectionConversationBrowser|TestDefaultAssistantPlatformOnboardingBrowser|TestScionAccountSelectionLoginBrowser|TestScionRepositorySelectionBrowser|TestScionNewSpaceAccountLoginBrowser|TestLarkAuthorizationAndMemberRepairBrowser)$' \
  -count=1 -v -timeout=6m
```

浏览器运行实际 Chromium、TeamX 服务与隔离平台夹具，检查 1440／390／320 宽度、两步骤、设置返回、同页授权恢复、焦点／输入法及折叠锚点；不代表真实远端授权、真实模型或实体手机验收。本次不改正式订阅、不执行远端业务写入、不部署。K3 的本地结果见下文；真实平台／模型复验仍是独立门槛。

K1 历史验证：前端全量 969 项、嵌入资源／模块图检查及定向 race（70.2 秒）通过。方案建议的更宽范围 race 曾有一项 `TestScionNotificationWorkspaceExplicitSaveRetryKeepsChoice` 失败：工作区另一路 Scion 间隔调整已将合法下限改为 3 秒，旧用例仍把 3 秒当成非法值；本阶段未改动该平台规则或测试。定向 Chromium 路径逐组复跑通过：飞书连接／补权／账号／群、GitLab 连接／首次应用配置／账号／项目、Scion 登录／重新登录／账号与仓库两步骤／新 Space；包含原浏览器同页返回、1440／390／320 宽度、只读展开、跨标签页折叠锚点，以及完整对账时 PAT 节点／输入法焦点保持。浏览器夹具同步原 Space 访问中间件、绑定执行令牌和当前成员详情入口；请求统计兼容 Space 路径前缀，像素断言等待消息动画结束，授权弹窗等待准确页面内容后再关闭，避免把初始 about:blank 当成授权页已加载。

K2 验证（2026-11-28）：前端全量 **977 项通过，无 skip**；包含额外卡片注册／共存／销毁、重复键拒绝、GitLab 版本／Membership／operator／服务身份变化与迟到授权回执，以及 Scion 编辑器销毁后的迟到 session 结果不触发保存或重复写入。`go test ./internal/web` 的嵌入资源与真实模块引用检查通过；上列定向 integration race 通过（63.0 秒），使用指南／独立 CLI／准确账号入口的定向 integration 通过（9.5 秒）。

K2 最终 Chromium **14 组顶层场景全部通过，无 skip**（130.9 秒）：飞书连接／补权／账号／群，GitLab 连接／首次应用配置／设置关闭重开／账号／项目／同页授权恢复，Scion 登录／重新登录／账号和仓库两步骤／新 Space，包含桌面与 390／320 宽度、PAT 节点与输入法焦点保持、折叠锚点及单一 SSE。使用实际 Chromium 与 TeamX HTTP／CLI、隔离平台夹具；此次未执行真实远端 OAuth／PAT、真实模型或实体手机验收，不能据此宣称正式服务验收。K2 时点 K3 后端职责拆分尚未实施；本阶段没有提交、push 或部署。

## 后端整理验证（2026-11-28）

- 最终定向 `go test -race -tags=integration ./internal/room`：**184 项（含子用例）通过，无 fail／skip**，135.8 秒。覆盖连接／选择／摘要、旧 JSON 与通知回执、账号与对象核验、并发提交／取消、unknown／重启、原生结清效果、两条输入交付路径和清空保护。该正则、构建标签及范围见上方命令；扩大范围和全仓失败另列，不能以本项通过代替。
- 前端全量 **977 项通过，无 skip**；最终 `go vet ./...` 与 `git diff --check` 通过。
- 最终 Chromium **14 组顶层场景全部通过，无 skip**，199.4 秒。沿用上述真实 Chromium＋TeamX HTTP／CLI＋隔离平台夹具入口，覆盖普通 Room／默认助理、三平台账号／群／项目／仓库、飞书补权、设置返回、同页 OAuth、Scion 登录／重新登录／新 Space、1440／390／320 宽度、焦点／输入法、原位收起和单 SSE。真实远端 OAuth／PAT、真实模型、Linux 托管执行和实体手机未复验。

扩大范围的 `make test-race TEST_PACKAGES=./internal/room`（包含平台成员、Scion 通知／Space、UI 更新）未通过，297.4 秒：`TestScionNotificationWorkspaceExplicitSaveRetryKeepsChoice` 仍将 3 秒当成非法间隔，实际工作区规则已允许 3 秒；这是 K1 记录过的同一旧用例。本次未修改间隔规则或该测试。

整体 `make test-integration TEST_FLAGS=-json` 与 `make test-race TEST_FLAGS=-json` 已执行，结果另列如下，不能据此宣称全仓通过：

- `TestBuiltinCatalogAndDeferredRuntimeBinding` 仍预期 Scion 仅提供工具，当前目录已声明 `workitems` 通知源；目录实现和该测试均与 HEAD 相同，本次未修改。
- `TestCancelEndpointBindsOperatorMemberAndExecution` 仍断言旧“用户要求停止”文案，实际为已有的“用户已停止”；本次未改该停止流程或测试。
- 全量 integration 中 `TestDiscussionRestartSettlesWholeTeamBeforeClearing` 出现“team not resumed or budget renewed”；单独复跑亦失败（2.6 秒）。本次未修改协作重启流程或该测试，尚未将该失败归因于 K3。
- `TestAccessLoginAssetsLoadBeforeLogin` 读取登录页依赖的 `/ui/icons.mjs` 收到 401；本次未修改登录页、资源准入或该测试。
- `TestRealCLIRecoveryFailureNeverPublishesReadiness` 报“server identity binding missing”，`TestRealCLIRestartRestoresMembersSessionsAndToolIdentity` 报“recovery readiness EOF”，`TestCLIFixtureSessions` 报“serve readiness EOF”，`TestCLIFixtureWorkflow` 报“missing serve readiness”；本次未修改这些独立 CLI 恢复流程或夹具。
- `TestWorkspaceSharedPlatformReuseFailureAndLateProjectCheck` 在首次 Workspace 操作等待结清时超时；本次未修改 Workspace 接入流程，未将其归因于 K3。
- `TestInputToolsMinimalContract` 报“guide leak filter”；本次未修改其输入工具指南。
- 后续工作区新增的平台身份上下文测试 `TestPlatformIdentitySupplyChangesFailureAndSessionRebuild` 报“invalid snapshot: inconsistent turn boundaries”，`TestPlatformHumanIdentitiesBoundAccountsAndDisabledTools` 报“invalid room request”。这些文件和对应身份上下文实现并非本次 K3 改动；过程中曾短暂因类型／方法尚未齐全而编译失败，定义齐全后当前工作区 `go vet ./...` 与上述 GitLab 三次 race 复验通过。
- race 补跑中 `TestDSHMaterialsTimeoutDegradesButCancellationAndInvalidTurnAbort` 的 timeout 缺失材料状态断言不符，`TestFixtureDemoAndReport` 报“serve readiness EOF”；本次未修改图像材料或 Demo 启动流程。
- 补跑曾在 `TestGitLabConnectCallbackAutomaticallyContinuesThroughOrdinaryInbox` 的 Inbox 确认阶段收到 `ErrBusy`；它在定向 race 和单独三次 race 中已通过。测试原先直接确认，未处理既有异步 warmup／checkpoint 的提交准入。现复用既有 `consumeConnectTestInbox`（只对明确 busy 拒绝作有界重试，始终使用原 batch receipt），保留单事件、原操作、实际消费及无需新增聊天的断言；生产交付／消费实现不变。修正后在当前工作区连续三次 race 全部通过（4.8 秒）；首次广范围失败仍保留记录。

全量 integration／race 的 Room 包均触及默认 8 分钟总时限，分别完成 438 项／454 项顶层测试后终止；已按测试约定将补跑的包级时限设为 20 分钟，仅选择尚未结案的顶层用例，保留首次失败结果，不重跑已结案项，也未改变任何单项用例的时限或断言。integration 补跑再次触及 20 分钟时限（1200.5 秒）：已结案 1249 个顶层用例，2574 个用例／子用例通过、8 项失败、9 项显式跳过；该次编译快照与首段 438 项合计结案 1687／1851 个顶层用例，另 164 项未结案。未完成项不能记作通过。race 补跑也触及 20 分钟时限（1201.3 秒）：结案 1101 个顶层用例，2372 个用例／子用例通过、9 项失败、8 项显式跳过；该次快照与首段 454 项合计结案 1555／1854 个顶层用例，另 299 项未结案。该快照含过程中新增的独立平台身份上下文测试，与 integration 快照的顶层总数不同。两种全量路径都没有完整跑完，不宣称全仓回归通过。

本轮不修改正式订阅、平台凭据或真实远端业务数据；未提交、push 或部署。K3 的代码与定向本地证据已完成，整体本地失败和以上真实专项门槛仍需分别处理，不将旧 Inbox／统一 Room Event 的组件验证描述成正式服务已切换或真实 Agent 已接续。
