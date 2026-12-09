# Scion 协作 C4b：多任务产品界面

日期：2026-12-09。对应[协作方案](../SCION-MULTI-AGENT-COLLABORATION-PLAN.zh.md) C4b，复用 C3a 派发、C3b 原问题／答复及 C4a 辅助面板。这里的确定性模型与任务来源用于验证产品接线；真实 Hub／模型组合、日常服务采用及 Linux 编码仍按 C5 分别验收。

后续交互调整：默认不再要求团队／角色，改为通用负责人和按任务创建的 worker；任务链接、简化入口和对话式发起见[实施记录](scion-collaboration-onboarding.zh.md)。下文保留原阶段证据范围，不将旧快照的真实／确定性结果计为新交互验收。

## 使用与状态

从普通 Room／私信的“协作开发”入口粘贴任务链接并核对原生任务范围，选择最终交付检查任务；默认采用通用负责人和 worker，并按依赖自动开始任务。无需选择已有团队／职业角色；自定义团队仅在“更多设置”中显式选用。Workspace 准备完成后通过原 control owner 显式启用派发；也可选择“先执行一项任务”。创建或派发响应丢失时，原意图、参数与 revision 保存在浏览器，继续原创建，不新建另一批成员。

协作 Room 的“任务与协作”沿用原辅助区，提供任务／成员视图和“待你答复”“受阻／待核对”筛选。任务行显示原生依赖等待、执行阶段、待评审及原生完成；统计完成数只取原生任务事实，未结清 Assignment 与回合活动另列。成员使用角色、任务和执行次数区分；历史执行折叠保留，选择历史仍回到原 Assignment、贡献者与交付。详情可查看原要求、原生状态、实际采用的准确依赖版本、业务进展、原执行活动与记录。

主对话顶部的“待你答复”来自已公开的原问题，不是 Inbox 未读数；点击直接打开原任务。详情给出原问题、作者／任务和原消息引用，人的答复走原 `collaboration reply`，保存真实作者及 reply_to，再由原 owner 定向返回旧 worker 与 Lead。Lead 暂停不影响保存答复。相同答复响应丢失仍重试原请求；新草稿不会覆盖或取代旧意图。业务答复不授予工具权限，受阻／无审批能力时展示原执行活动入口，不添加虚假的批准按钮。

任务草稿按 Room、Assignment／未安排任务及目标隔离；切换任务、活动、手机往返和重连保留草稿。原 worker 结束后保留旧目标及草稿，必须明确选择负责人；未安排的任务可明确向 Lead 定向补充，不自动创建执行者。消息只在相关任务详情显示，读取状态来自原 Seq 与输入确认；同伴交接也可在被引用的原目标 Assignment 详情查看。

“暂停派发”只阻止新任务；“更多控制”保留协作暂停／继续／结束及并发调整。并发调整必须先暂停派发，展示当前值和未结清数，降低上限不停止在途任务。停止单项显示等待结清，收到原归档依据后才显示已归档。所有写入沿原稳定操作 ID 与 revision；结果待确认时只能核对原参数，不把新控制或新发送误当作旧请求重试。

最终交付展示原生完成范围、最终集成任务的准确分支／版本、验证引用、技术接收及未验项。整体成功还要求来源新鲜、全部范围完整、原生任务完成、无待评审／未答复／未知执行、执行已结清，以及集成交付存在已核验版本和验证记录。版本存在性、执行者报告与实际独立验证分别说明；目标分支合入／部署不由任务分支发布推断。负责人正常回合负责发布一次可追溯的公共最终摘要，guide 同步说明所需依据；不增加自动摘要队列。

## 数据与更新

`collaboration view` 增加所选适配贡献的任务层级／依赖、来源时间、陈旧状态及原问题投影。任务快照由现有服务派发循环取得，多个浏览器读同一快照，页面关闭仍维护。每轮完成经原 UI updates 发布 collaboration 失效；前端仍用原资源调度器读取，不增加浏览器任务轮询或 Scion SSE。任务快照不完整、超出当前 10 秒刷新周期加 45 秒请求预算或维护失败时显示延迟，不能据此标整体成功。

已进入协作 Room 时，即使面板关闭，也读取轻量人类投影以维护待答复入口；不拉取聊天全量正文或启动模型。详情正文继续来自原 Room 消息及问题快照，不建立第二份问题、消费游标或任务树。尚无运行循环的 Room 进入时可作一次范围核对；运行中不因打开面板发起另一轮来源查询。

任务切换及写入后的新 revision 尚未读取完成时，操作控件保持不可用。受管成员事务暂时关闭聊天读取后，目录恢复可读会唤醒原消息／成员读取器，最终摘要可自动出现。本次并发验收还修复共享输入首次打开读取 Store 身份时的锁缺口，沿用 inputOwners → Store 的既有锁顺序。

投影继续由服务端过滤原生认领句柄、fencing token、凭据和运行配置；QuestionRef／Assignment／原 Seq 用于关联原事实。跨 Room／任务迟到响应有代际保护。普通 Room、私信、平台通知及原授权 owner 保持原入口。

## 验证与边界

`TestCollaborationUIMultiProjection` 核对共享来源快照、陈旧状态、原依赖，以及未安排任务对 Lead 的精确目标／范围／去重回执。`TestCollaborationUIMultiBrowser` 使用实际 Chromium、HTTP、Store、Room、MemberAgent、Backend 工厂、Workspace 与原 Runner；模型和原生任务能力为受控组件。

浏览器覆盖创建／派发回执丢失、两项并行及后置集成、问题答复与重试、暂停的 Lead、多任务草稿／目标、迟到响应、100 次不进入公共聊天的业务进展、10 个创建／历史执行身份、持久并发调整、停止结清及旧目标、手机与键盘答复、断线重进、准确依赖／交付版本，以及待评审／未知／陈旧／未验项不显示整体成功的投影对照。对照注入与真实 Runner 过渡分别记录，不能混称真实平台状态。

本地证据目录为 `.local/c4b-ui-evidence/`，包括桌面、手机、停止结清、最终交付及主对话摘要截图。`multi-report.json` 保存同次运行的 Room／TaskRef／Assignment／原问题、准确交付及公开问题／答复／摘要计数，关联实际页面与服务端原事实。

| 验收项 | 本轮确定性浏览器／原 owner 证据 |
| --- | --- |
| U1 发起 | C4a 原创建重试；C4b 默认自动派发、丢失 dispatch 回执后复用原意图 |
| U2 串并行 | 两个不同 worker；集成等待 #2／#3，交接后展示两者准确版本 |
| U3 降噪 | 100 次真实 checkpoint 提交不增加公共消息；至少 10 个原执行身份与折叠历史 |
| U4 补充 | 两任务独立草稿、固定目标、迟到 view 响应、归档后显式选择 Lead；相关任务记录隔离 |
| U5 答复 | 原问题来源／引用、Lead 暂停、键盘答复、答复响应丢失后原 ID 重试，公开问题／答复各一条 |
| U6 权限 | 真实受阻原因及原活动入口，无虚假的批准按钮；后端权限／拒绝组合沿 C3b owner 回归 |
| U7 控制 | 并发调低仍保留两个在途执行；停止有实际结清等待，归档后才允许显式重新安排 |
| U8 恢复 | 离线、重载、手机重新进入保留原答复和草稿；服务重启对账沿 C2c／C3 原测试另核 |
| U9 交付 | 原 Runner 交付／技术接收／native complete；可追溯公共摘要只一条；待评审、未知、陈旧及未验项四种投影分别阻止成功展示 |
| U10 手机／键盘 | 390px 无横向溢出，任务／活动往返，原问题两步定位与保存答复；键盘有可用名称与焦点 |

U3 的实际输入范围和无关 worker 唤醒由 C1／C3 的输入与调度证据承担，本轮新增的是浏览器降噪和关联校验；不将 UI 隐藏计作真实模型输入隔离。U9 公共摘要由受控 Lead 组件经原 Room 发布，仅验证产品发布与自动更新链路，不计真实 Lead 模型验收。

浏览器显式启用，跳过不计验收：

```sh
TEAMX_COLLABORATION_UI_BROWSER=1 \
TEAMX_COLLABORATION_SCREENSHOTS_DIR="$PWD/.local/c4b-ui-evidence" \
go test -race ./internal/room -run '^TestCollaborationUI' -count=1 -timeout=6m

go test -race ./internal/room \
  -run '^(TestCollaboration(Dispatch|Coordination)|TestUIUpdate)' -count=1 -timeout=5m
go test ./internal/app/collaboration/... ./internal/architecture -count=1
node --test internal/web/tests/web_app_test.mjs internal/web/tests/web_auxiliary_test.mjs \
  internal/web/tests/web_navigation_test.mjs internal/web/tests/web_update_connection_test.mjs
(cd build && go test ./recipe -count=1)
node scripts/check-packaging.mjs
```

以上 C4a／C4b 浏览器、投影与订阅隔离测试已通过 race；相关 C3 派发／协调、共享输入及成员输入退役 race 也通过。267 项所列前端回归、协作 owner／架构测试、recipe 与 packaging inventory 检查通过。`multi-report.json` 本轮记录 11 个 Assignment、100 次 checkpoint，公开问题／答复／最终摘要分别为 1／1／1。

实际 core 与 Scion 单选 selected/v1 资源候选验证通过：`.local/c4b-final-core/summary.json`、`.local/c4b-final-scion/summary.json`。沿既有 SDK/build/verify 路径核对实际 Go／embed 编译输入、HTTP 字节、guidance 与依赖供应；9 个本轮生产文件与冻结源 `.local/c4b-resource-source/` 的字节一致。未新增团队或浏览器资源文件，沿用原 resources.json／embed 归属；这不是发行归档或 Linux 验收。

早期验收保留失败记录：旧 revision 的提前可点击窗口、成员事务恢复后消息读取器未唤醒、共享输入身份读取 data race 已修复，再取得最终通过证据。浏览器夹具还修正了回执身份、同步等待及路由处理器关闭时的结清；受控状态注入逐项等待自身结果，避免用上一对照的页面代替当前断言。最终日志与输入 SHA-256 清单保存在本地证据目录。

没有升级日常服务、访问生产任务、合入分支或部署。
