# M3.3：联合验收与接口冻结

状态：**已完成 M3 联合出口**。日期：2026-12-04。对应[模块化方案 M3.3](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。开工 HEAD `338b8d2427167fbda3fbd91be5a71fa318a6c6f8` 加已有工作树；保留 M3.1／M3.2／M3.2L、测试拆分和其他未提交内容。本批没有提交、发布或操作日常服务。生产实现沿用前序最终输入，本批修改验收模式、架构规则和文档。

## 冻结的能力与 owner

| 接点 | 冻结合同及实际消费者 |
| --- | --- |
| 静态装配 | `extension.Compose` → Extension 转换 → 唯一 Catalog → `boot.Run`／Space 绑定；空组合不补回默认。Compose／check／help 不解析程序、不取得账号、目录或 worker。公开薄别名可用，作者源码不导入 internal |
| 普通账号查询 | 公开 `account.AccountQueries`／`QueryAccess`，搜索和分页返回候选；实际 HTTP／CLI 使用所选 `Runtime.AccountHTTP`／`Process`。独立 module 通过正常连接／授权、HTTP、成员 CLI 真正访问本地 HTTPS 和受限子进程，不声明无关 Selection／通知 |
| 授权及凭据 | 原生 Authorization、Source／Use、ProfileAuthorization 等保留真实协议差异；原 Registry／grant writer、oauthFlights／leases、Call 和 Space 私有凭据为唯一 authority。部署管理权限不随平台能力、浏览器会话或 Agent 凭据开放 |
| 工具、通知与持久输入 | 公开账号／Tool／Source／Input codec，原成员／通知／Inbox owner 做准入、版本核对、投递与确认；原 ID 回执、unknown／pending 不重放，来源在持久收件完成后才 acknowledge |
| 同型来源与 Workspace | 内部 Catalog 按完整 SourceID 定位，Provider 仅作唯一来源解析；原 Selection、notification Workspace intent、后台 Workspace operation／writer 实际消费。第二仓库与 Scion 同选，原生仓库证据、成员目录及独立重试不混用 |
| 附件和前端 | Workspace／附件保持内部合同；附件按 Provider 取已选能力。前端固定 profile／repository 接点按 Provider／Source 选贡献，资源静态 import／embed／HTTP 同步排除；没有动态加载或第二个全局 registry |
| 生命周期 | 取消先发信号，底层 HTTP body、进程及私有凭据清理实际返回后 Call／lease 才结清；发布前复查成员、账号与版本。关闭超时保留原 manager／computer／锁，结清后才能以新运行代际重开 |

冻结的是本方案已验证的能力形状和边界，不承诺任意第三方热插拔或永久不变的全部 Go 符号。公开作者指南及源码示例见[扩展说明](../../extensions.zh.md)、[账号 fixture](../../../testdata/account-platform/README.md)；内部第二消费者见[仓库 fixture](../../../testdata/repository-platform/README.md)。M4 消费这些合同，不夹带新一轮账号、授权或 owner 重构。

## 错误、wire 与存储

- 保持现有严格请求 envelope、路由、CLI flag、schema／ResultVersion、稳定 ID、成员身份、账号／配置版本和输出上限。原 POST-only 所选路由对 GET 返回 405，未选专属路由为 404；通用请求仍按原业务 owner 拒绝，不回退其他 Provider／账号。
- 保持原公共错误投影：身份 `identity`／403、版本 `conflict`／409、忙 `busy`／409、无效请求 `request`／400、schema 切换 `schema_switch_required`／409、关闭 `closing`／503；原生 permission、CLI 不可用和输出超限仍经原 adapter／安全错误投影。未选能力与部署禁用、成员未授权是不同的拒绝条件；不把内部 error 字符串当成新协议。
- 保留不同授权协议的取消、提交和物理完成顺序；不新增授权／凭据／任务持久 owner，不合并不同通知状态机。unknown／pending 继续读取原 ID、保留恢复句柄，不因应答丢失重写或重新执行。
- 历史连接／成员回执、通知状态和 JSONL 输入保持原 wire。缺 codec／能力时明确拒绝必要打开或执行，离线可读的完成回执继续可读，拒绝路径不删除或改写旧树。恢复选入兼容能力后仍可重开。
- 新 Workspace intent 的 `source` 与冻结账号 Provider 一致；无该字段的旧 intent 按冻结账号唯一推导，读取不改写。原 `<provider>-workspace-intents` 目录、原操作 ID／重试路径和一个 Room 一个 Workspace 的归属保持。`notification_workspace_offers` 是按来源投影，旧 `scion_workspace_offer` 仅作兼容。

保留范围：每个 Provider 一个通知关联 Workspace 来源；耦合通知设置与私有 askpass 各为原单一 owner，第二份仍明确拒绝。飞书范围通知／历史 profile、Scion schema 4／旧键、GitLab 耦合设置和 Gmail 独立来源保留原语义。共享部署不提供仓库 Workspace offer／apply；Gmail Desktop 授权仍限个人本地。Gordis 可选运行时适配 G、core 默认产品及归档安装 M4 均未实施。

## 本批规则与删除路径复核

原平台程序矩阵增加互斥 `--all-combinations`，显式覆盖四平台的 16 个唯一集合；省略参数仍为原八组合，`--platforms` 空参数仍只检查空集合。每格保留独立 module、未 strip 程序、真实 go list／nm／入口回执和输入摘要；跨格及结束时再次检查共享生产输入，不能凭退出码或脚本名推断覆盖数。

原资源矩阵增加互斥 `--representatives`，验证空、四个单选、原三平台和四平台七个 SDK 候选，保留程序和资源派生目录。每格沿原 Build／Verify、实际 embed 输入、HTTP／CLI／指导正文、桌面／手机浏览器和 `package --accept-only`，不另造矩阵或归档器。

architecture 对 boot、Extension、公开平台合同、Room、公共 Catalog／转换／Registry 的生产闭包统一禁止四个平台的具体实现、原生值／settings／OAuth 包。平台 factory／原生包也不能反引其他 Provider 或聚合选择。所选原生值仍检查纯度，纯度不构成未选产品的豁免。M1 residual allowlist 的三个列表继续为空，矩阵显式拒绝重新放宽。

生产残留按职责复核：`deploymentApplicationEnabled` 的 GitLab 开关属于可信部署配置；旧 `profileManagedProgram("lark")`／`platformEnabled("scion")` 和 `scion_workspace_offer` 是有界旧 wire 投影；Space reset 的 Lark 路径是历史 Space 私有存储清理合同。这些不包含平台原生算法、scope、错误解释或运行调度。前序已删除的 `Selection.ExecuteSource`、`NotificationProcess`、无参 Workspace 第一份匹配及无消费者包装未恢复，没有新旧并行实现。

## 复验入口

每项 OUTPUT 为全新私有目录；所有命令使用同一生产输入。完整回执在 `.local/acceptance/platform-modularization-m33/`。

```sh
python3 testdata/platform-matrix/acceptance.py --teamx-root . \
  --all-combinations --output OUTPUT_MATRIX
python3 build/resource_matrix.py --representatives --output OUTPUT_RESOURCES
python3 testdata/account-platform/acceptance.py --contracts-only --output OUTPUT_AUTHOR
python3 testdata/account-platform/acceptance.py --contributions-only --output OUTPUT_SECOND

go test ./internal/architecture
go test ./extension ./platform/... ./internal/app/...
go -C build test ./...
node --test internal/web/tests/web*_test.mjs
node scripts/generate-delivery-policy.mjs --check
node scripts/check-packaging.mjs

go test -tags integration ./internal/room \
  -run '^Test(PlatformMatrix|Saved.*(Platform|Lark|GitLab|Scion)|PlatformConnect|PlatformMemberCurrent|PlatformCallRevocation|PlatformContributions|ScionNotificationWorkspace|ScionRepositorySelection|Selected|PublicAccountQuery|NativeAuthorization|Gmail|SpaceRuntimeShutdownTimeout)' \
  -v -count=1 -timeout=300s
go test ./internal/room -run '^Test(Saved|InputUpgradeUsesSelectedCodec)' \
  -v -count=1 -timeout=120s
go test -race -tags integration ./internal/room \
  -run '^Test(PlatformContributions|PlatformCallRevocation|SpaceRuntimeShutdownTimeout|Saved.*|SelectedWorkspaceApplications|SelectedAttachments|GmailNotificationClosing|NativeAuthorization.*(Cancel|Refresh|Slow|Save)|PlatformConnectCancelledLateSuccess)' \
  -count=1 -timeout=240s
```

## 最终证据与覆盖

| 证据 | 结果与实际范围 |
| --- | --- |
| `matrix/result.json` | `smoke-passed`，expected／unique 均为 16；全部独立 module 构建、依赖／原生符号及 HTTP／CLI／无原生执行通过 |
| `resources/summary.json` | 七个 SDK Build／Verify、所选输入／字节／HTTP、指导正文、桌面／手机浏览器及同一候选的打包输入接纳通过；嵌入资源数为空 102、GitLab 112、飞书 110、Scion 113、Gmail 107、原三平台 131、四平台 136 |
| `author/actual-access.json`／`race-access.json` | 独立 module 的 25 个顶层正常入口／浏览器用例通过（测试执行 47.341s），相同作者／生命周期分组 race 通过（41.892s）；包含实际 HTTPS、子进程及独立候选 CLI、两账号、正常工具／通知、持久输入、原 ID／unknown、撤权／晚结果／清理与重开 |
| `contributions/summary.json` | 第二仓库＋Scion、各自单选、空集合四个独立 SDK／资源／桌面及手机浏览器代表通过；同期 Room 分组验证 Selection、原通知 Workspace worker、旧 intent／独立重试 |
| `stateful.log` | 110 个顶层用例通过，232.670s；原三平台组合 populated recovery、连接／授权、成员配置、原回执、输入、附件／Workspace、Gmail、撤权和关闭超时。未设置候选环境的独立 CLI 用例在此跳过，该用例已在上面的独立作者门实际通过 |
| `saved-state.log`／`lifecycle-race.log` | 七个补充旧树／codec／回执保护用例通过（5.115s）；原 ID／unknown、同型来源、撤权／Call、关闭超时、授权／慢读等 race 分组通过（46.870s） |
| `architecture-final.log`、`contracts.json`／`sdk.json`／`web.json` 等 | 最终架构规则、公开／应用合同、SDK 全套、1,083 项 Web、生成策略检查和 packaging 检查均通过 |

本轮所有正式程序／资源／作者／业务门均首次通过，没有放宽超时、删除断言或修改生产准入。私有来源核对的初次集合检查发现 M3.2L 的 qualified 子集不含 CSS／HTML；随后补用同阶段完整快照逐项比对，保留说明并完成核对，不忽略这些文件。前序阶段的失败和 e2e 编译漂移保留原时间范围，本轮没有据定向通过声称全仓全绿。

Linux 关联在本轮重新逐字核对，结果保存为 `linux-association.json`：891 个 SDK 原始输入与最终生产输入一致，M3.2L 的 2,134 个合格源码／测试／配置输入中只变更两份矩阵 Python 和 architecture 测试；完整快照另核对 CSS／HTML 等输入及新增文件集合。相关 Linux 测试、生产接线、Go 依赖、资源和 SRT 输入均未变，不重复无关部署矩阵。

关联的 Linux 候选 SHA-256 为 `6100499a5a4a157e2221f89846d16c536bbbad5cf6f74af9dec1e71b94303a57`，组合为 GitLab＋飞书＋Scion／standard／selected-v1／linux-amd64，SDK `v0.0.0-20261202100700-2752aefedf05`。`remote/attempt-4/summary.json`、实际 hosted／SRT 和 lifecycle 回执、原 SDK input-audit 的文件摘要与候选、测试程序、query-helper、运行依赖摘要一起冻结；见 [M3.2L 记录](platform-modularization-m32l.zh.md)。本轮保留这个实际 Linux 证据，不把本机候选或新打包当成 Linux 重跑。

最终 `completion.json`／`source-inputs.json` 关联本轮生产及公开／内部合同输入、实际候选、SDK／配方／记录、全部检查与 Linux 收据。后续如改变生产合同或运行输入，复验受影响项并重新关联，不能沿用已失去来源对应的通过收据。

本轮范围为代码、受控组件／浏览器、实际开发候选和生产打包输入接纳，以及来源一致的实际 Linux／SRT 差异证据。没有制作／安装新归档，没有验证真实平台账号、新远端业务、模型 turn、签名或正式发布；完整 Room／e2e 套件也不在通过声明内。M3 完成，下一阶段为 M4 的默认产品与实际归档安装／升级／备份恢复。
