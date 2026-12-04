# M3.2：贡献接点与合同收口

状态：**已完成 M3.2 本地阶段出口**。日期：2026-12-04。对应[模块化方案 M3.2](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。开工基线 HEAD `338b8d2427167fbda3fbd91be5a71fa318a6c6f8` 加现有工作树；保留 M3.1、测试拆分及其他既有未提交改动。本批不提交、不部署，不修改日常服务。

## 实际消费者与边界

- 唯一 Catalog 按完整 `SourceID` 查找通知关联 Workspace；按 Provider 的选择／旧记录入口只接受唯一来源。Catalog 允许两个不同 Provider 的同型贡献同时选入，各自仍须满足目录、路由及 codec 合同。
- `notification_workspace.go` 从通知 Key、选择输入、保存来源或冻结账号传递上下文，沿原 intent、连接通知 worker、Workspace operation 和 writer 推进。新 intent 写入 `source`；无该字段的旧 intent 按冻结账号 Provider 解析，读取不改写文件。目录保持 `<provider>-workspace-intents`，不建立第二份操作持久目录或 Room Workspace。
- 工作区响应新增按 provider/channel 的 `notification_workspace_offers`；原 `scion_workspace_offer` 是有界兼容投影。初次选择、首次通知、人类选择、冻结账号／仓库证据、预提交失败、独立重试和已有操作的结果观察保持；跨来源复用操作 ID 拒绝。
- 前端 profile／repository 接点在原静态模板装配所选贡献，由表单、保存连接及当前通知来源定位。共同控制器处理原主体／草稿／请求和晚结果；Scion 的 DOM 和草稿销毁仅清理自身资源。未引入动态 UI 加载、任意 schema 或新的全局 registry。
- 内部受控 `testdata/repository-platform` 将第二仓库来源与 Scion 同时选入。它复用公开账号示例，使用自身严格的仓库配置／证据及实际本地目录适配器，不继承 `LegacyMember`。正常 CLI／HTTP Selection、通知配置、后台 Workspace 初始化和原路径重试均实际消费该声明；不同 Room 中的两个来源可在同一运行时工作，各成员目录保持原归属。

外部作者另经原 `testdata/account-platform/acceptance.py --contracts-only` 导出同一公开 Go 源码至独立 module。生产 Room 消费者通过私有 overlay／modfile 绑定外部声明，正常成员工具／通知、持久输入、原操作 ID／unknown、缺 codec、重开及取消结清不依赖 internal 导入。没有为测试提前公开 Workspace 或附件合同。

## 新增合同、删除路径与保留限制

新增内容仅为 Catalog 的来源查询／所选来源枚举、intent 的来源字段、来源化 offer 投影和固定前端角色协调。Provider 唯一解析服务于原选择输入及无来源的旧记录；来源字段与冻结账号 Provider 必须一致。公开 `platform/account` 合同没有新增 Workspace、Host、writer 或锁。

删除无参 `notificationWorkspaceApplication()`／`notificationWorkspaceSource()` 的第一份匹配选择，替换 `profile:lark`／`repository:scion` 固定转接及仅通知当前表单的列表接线。原生配置继续由所选 codec 严格解释，保留原 JSON 字段；没有复制生产 DTO、授权状态机或提交 owner。

保留的支持范围：

1. 一个 Room 仍只有一个 Workspace；多个可选贡献提供来源选择，各 Provider 只支持一个通知关联 Workspace 来源。目录／重试路径遵循原声明规则。
2. GitLab 的耦合设置、飞书范围通知／profile 历史协议、Scion schema 4 成员及旧键／路径、Gmail 独立来源各自保持。现有单一耦合设置 owner 与单一私有 askpass 适配器继续明确拒绝第二份，不宣称任意同型家族均可并存。
3. Workspace／附件仍是内部合同；附件既有按 Provider 定位路径由实际已选 GitLab／飞书消费者回归，没有为假想平台重建模型。
4. 受控仓库原生层读的是受控账号证据，写入并核验每个成员的真实目录标记；不将其报告为实际远端 VCS、真实平台账号或 ACP／DSH 验收。

作者指南、Scion selection Skill、CLI help 和受控配方示例同步说明精确 Provider／Source、原 ID 及独立 Workspace 重试。

## 验收入口与证据

本批私有日志位于 `.local/acceptance/platform-modularization-m32-work`；独立作者与实际资源门使用新的独立目录。失败及重跑回执保留，不覆盖前一次输出。

```sh
python3 testdata/account-platform/acceptance.py --contracts-only \
  --output .local/acceptance/platform-modularization-m32-author-final
python3 testdata/account-platform/acceptance.py --contributions-only \
  --output .local/acceptance/platform-modularization-m32-resources-final
# 本轮保留首次浏览器失败后，对同一冻结候选完成复验：
python3 testdata/account-platform/acceptance.py --contributions-only --resume \
  --output .local/acceptance/platform-modularization-m32-resources-final

go test ./internal/architecture ./extension ./platform/... ./internal/app/...
go test -tags integration ./internal/room \
  -run '^Test(ScionNotificationWorkspace|ScionRepositorySelection|PlatformContributions|SelectedWorkspaceApplications|SelectedAttachments|PlatformCallRevocation|SpaceRuntimeShutdownTimeout|SavedLarkUnknownAction)' \
  -count=1 -timeout=180s
go test -race -tags integration ./internal/room \
  -run '^Test(PlatformContributions|ScionNotificationWorkspace|SelectedWorkspaceApplications|SelectedAttachments)' \
  -count=1 -timeout=180s
go -C build test ./...
node --test internal/web/tests/web*_test.mjs
node scripts/generate-delivery-policy.mjs --check
node scripts/check-packaging.mjs
```

资源门复用既有 SDK／平台矩阵执行器，冻结受控源码，只在外层静态装配及资源清单中加入第二贡献；分别构建双选、Scion 单选、第二来源单选和空集合四个 `selected/v1` 候选。每个候选进行 SDK Build／Verify、实际传递依赖、未 strip 符号、embed 字节／HTTP 缺席、API／CLI、实际获取资源的桌面／手机 Chromium 检查；配方与摘要关联到各自候选。该代表集不是 M3.3 的四平台 16 组合。

最终结果：

- `platform-modularization-m32-author-final/actual-access.json`：外部作者正常入口与桌面／手机浏览器通过（测试执行 45.932s）；`race-access.json` 相应调用／owner 场景通过（28.995s）。包括实际 HTTP／进程、成员工具／通知、持久输入、原 ID、unknown、缺 codec、账号／成员变化和重开。
- `platform-modularization-m32-resources-final/summary.json`：双选／原来源单选／第二来源单选／空集合四个实际候选全部通过，含实际依赖、原生专属符号、API／CLI、HTTP 资源缺席及桌面／手机浏览器。双选浏览器实际切换两种连接表单／通知面板，并经正常 HTTP 保存第二来源配置；所有命令／SDK 输入与候选摘要保留。
- `paired-r8.log`：第二仓库的正常 CLI／HTTP 选择、冻结证据、人类选择、等待通知、后台成员目录初始化、同运行时原 Scion 消费者、旧 intent 重开及独立重试通过（8.455s）。原 ID 的重试不重复通知写入，不跨来源读取目录。
- `room-normal-final.log`：Selection／Connect／Member／保存状态及指导文本相关普通 Room 分组通过（51.627s）。`room-integration-final.log` 的 Scion 选择／Workspace、第二贡献、实际附件／Workspace 访问、撤权、unknown 与关闭超时分组通过（77.428s）；`room-race.log` 的第二贡献、Scion Workspace、附件／Workspace 调用分组通过（39.512s）。
- `unit-final.log`：architecture、Extension、公开平台和应用包通过；`build-tests.log` 的 Build module 通过（recipe 49.579s）；`web-final.log` 的 1083 个 Web 测试全部通过。交付策略生成检查、packaging inventory 和 `git diff --check` 通过；根 `go.mod`／`go.sum` 无变更。
- `input-sha256.json`／`completion.json` 关联最终输入及证据；最终生产源码与冻结资源候选所用的 874 个适用 Go／JS 输入逐字一致。受控静态模板、清单、embed 与配方变化单独由 SDK／资源门记录，不冒充日常产品组合。

失败与修正：早期新夹具误用 Selection action／版本、使用了不存在的成员 stop 路径、把全局 busy 注入到通知配置之前；均按现有入口修正。一次 Workspace 的 `cleanup_failed` 来自测试的人类消息启动了合成 ACP turn；改为经正常成员 pause 后执行平台消费者，没有删除或放宽结清围栏。资源夹具补齐原生成规则要求的专属 CSS，并修正 test-only factory 的错误常量；原生逻辑没有为此扩大能力。第一轮前端回归暴露授权恢复和来源定位时序，以及补充浏览器仍处于设置弹层的问题；前者修正生产接线，后者按正常返回流程修正夹具。失败回执及成功重跑全部保留；`--resume` 只复验同一冻结候选、使用新的 smoke 根，未刷新候选实现或覆盖早期失败。

本批不声称完整 Room 套件、真实账号／模型、归档安装或 Linux 服务通过；M3.2L Linux 差异、M3.3 联合冻结、M4 默认产品交付与 G 仍独立。
