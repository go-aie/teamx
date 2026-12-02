# P2r.2e.4：八组合联合复验与结案

日期：2026-12-02；基线为 `eba6b6886fd5498fa5f8d2ea7e46335871f0848d` 加既有工作树，包含 2d 与 2e.1–2e.3。**八组公开入口和适用业务联合证据均已通过，P2r.2 闭合。** 初次扫描的失败保留在[历史记录](platform-matrix.zh.md)，不以最终结果覆盖当时证据。后续为 P5a／P5b。

## 本批改动与责任

本批只增加联合验收、调整测试夹具和更新记录，没有新增生产框架、运行分派、持久格式或迁移。账号、Call／OAuth lease、通知状态、输入 writer、消费／回执、动作 unknown 和关闭结清沿用原 owner。

`testManagerWithCatalog` 允许夹具从初次打开就显式选择目录。原 `eventLiveService` 未传目录，会经测试默认值装配全集；现改为传递 manager 的实际目录，新组合测试同时断言 manager 与 Room Store 使用同一 Catalog。既有全集测试继续由原包装函数显式选择全集。

新增 [`platform_matrix_integration_test.go`](../../../internal/room/platform_matrix_integration_test.go)：

| 用例 | 可验证的事实 |
| --- | --- |
| `TestPlatformMatrixStartupResourceIsolation` | 八组均使用实际所选账号绑定与 Start；未选平台配置非法相对程序覆盖，启动仍成功。记录 Bind／Start／Program 与 Source runner，所选工厂只绑定一次，空账号不启动 worker；未选平台程序请求拒绝，没有对应私有目录或执行 Call。共有 `platform-tmp` 仍服务其他工具，不按平台专有目录裁掉 |
| `TestPlatformMatrixPopulatedRecovery` | 七个非空组合分别保存所选账号和启用订阅，关闭原 manager 后重新装配；账号文件字节及订阅 Metadata 保持。所选 Sources 接同一账号原生实例，恢复各自实际 worker，每来源投递一个持久输入且没有跨来源重复；重开的精确工具入口可读 help，Stop 后 Call 均结清。Room 服务始终使用同一所选 Catalog |
| `TestSavedLarkUnknownActionRequiresSelectedCapability` | 经原授权及动作账本产生飞书 unknown；缺 Provider／message.reply 能力时普通 Store 打开拒绝，整个保存树字节不变；选回能力后可纯离线打开及读取原目标，没有重发。补齐既有 GitLab unknown 样本，Scion 无受管动作，不新增虚构能力 |

有状态组合使用隔离的真实 Store／通知 Manager／Room actor 与原读取、准入和交付链；不启动模型。飞书与 Scion 执行本地协议夹具，GitLab 使用本地 query fetcher，工具进程使用夹具程序。这里的“实际 worker”指 TeamX 原通知 worker，不代表连接真实平台。

## 公开入口矩阵

复用 [`acceptance.py`](../../../testdata/platform-matrix/acceptance.py)，每组独立 module，只导入公开 Compose／boot 及所选平台入口。本轮未放宽原依赖分类或纯包闭包门槛。

| 选入平台 | 排除项依赖门槛 | 构建／声明／help／新根启动／Room 打开／发现／退出 | 内部受控资源隔离 | 有状态恢复 |
| --- | --- | --- | --- | --- |
| GitLab＋飞书＋Scion | 通过，无排除项 | 通过 | 通过 | 四来源通过 |
| 无平台 | 通过，三平台实现均排除 | 通过 | 通过，无专用 worker | 不适用，旧数据拒绝另验 |
| 仅 GitLab | 通过 | 通过 | 通过 | events／todos 通过 |
| 仅飞书 | 通过 | 通过 | 通过 | messages 通过 |
| 仅 Scion | 通过 | 通过 | 通过 | workitems 通过 |
| GitLab＋飞书 | 通过 | 通过 | 通过 | 三来源通过 |
| GitLab＋Scion | 通过 | 通过 | 通过 | 三来源通过 |
| 飞书＋Scion | 通过 | 通过 | 通过 | 两来源通过 |

公开入口均没有未选 builtin／应用适配、原生运行、OAuth 或 Scion Workspace 后端回引；每个 binary 的 SHA、依赖图、入口代码及运行路径留在本地证据。选中的普通服务仍保留 DSH／文件存储基础。

## 复用并复验的业务证据

同一次定向回归执行既有 `TestSelected*`／`TestUnselected*`：账号完整授权及原 lease、所选读取／普通进程、通知配置／诊断、引用动作／Workspace、附件预览与 Agent 材料，以及缺能力拒绝。补跑 `TestPlatformSelectionConsumesSelectedAdaptersWithoutFallback`，确认选择与候选没有借用其他平台。

`TestSaved*` 复验三平台四来源的正式消费后离线打开、只读 History、缺 codec／不兼容 schema 拒绝，以及共享输入的 codec／独立消费／回执；全部拒绝均比较保存文件字节。GitLab 与新增飞书 unknown 样本分别要求原 Provider／operation，已完成动作仍可离线读取。保存正文、身份、Seq、消费和冻结回执没有转换。共享 Inbox／History 恢复用例进一步覆盖重放和成员消费隔离。

通知生命周期定向用例覆盖飞书取消／关闭超时、GitLab events／todos 独立取消与关闭保锁、Scion 凭据恢复及取消清理。对应 race 覆盖新组合、保存链、原账号／lease 及迟到读取与上述结清。已有独立平台的详细状态机验证不再按八组机械重复。

## 验证结果与证据

宿主为 `go1.27.1 darwin/arm64`，个人模式公开入口；内部资源隔离另使用受限工具作用域。最终结果：

| 检查 | 结果 | 本地证据 |
| --- | --- | --- |
| 八种公开 Compose／boot 入口 | 八组全部通过 | `.local/acceptance/platform-matrix-2e4/result.json` |
| 定向业务回归 | 57 项顶层／含子用例 111 项通过，79.503 秒 | `.local/acceptance/platform-matrix-2e4-business-final.jsonl` |
| 定向 race | 19 项顶层／含子用例 48 项通过，46.820 秒 | `.local/acceptance/platform-matrix-2e4-race-final.jsonl` |
| architecture／Catalog 组件 | 通过，分别 4.814／0.394 秒 | `go test ./internal/architecture ./internal/app/platforms -count=1 -timeout=90s` |
| 汇总／证据摘要 | 八组 binary SHA、测试清单及日志 SHA | `.local/acceptance/platform-matrix-2e4-summary.json` |

核心复验命令见[验收器说明](../../../testdata/platform-matrix/README.md)。完整业务筛选为：

```sh
go test -tags=integration ./internal/room -parallel=2 -run '^Test(PlatformMatrix.*|Saved.*|Selected.*|Unselected.*|PlatformSelectionConsumesSelectedAdaptersWithoutFallback|SharedInbox(TwoMembersReadAndIndependentProgress|HandoffRevocationAndReceiptRecovery|SettledReplayAndMemberPreview)|History(ConsumedSkippedPendingAndNoMatters|RecoveryPreviewAndFormalDelivery|SharedGrantRevocationRejoinAndFrozenRecipients)|Messages(DisableTimeoutKeepsDurableVersionAndWaitsForSearchSettlement|ShutdownRetainsStoreUntilSearchSettlementAndSupportsRetry)|ScionNotification(CredentialRecovery|CancelSettlesPrivateCredentials)|TodosAndEventsOperationsCancelOnlyTheirOwnChannel|GitLabEventsShutdownRetainsLockUntilQuerySettlement)$' -count=1 -timeout=240s
go test -race -tags=integration ./internal/room -parallel=2 -run '^Test(PlatformMatrix.*|Saved.*|SelectedAccountVerification.*|SelectedScionVerificationRejectsLateResults|SelectedGitLabReadRuntimeUsesOriginalLease|SelectedLark(ChatQueryUsesFixedAudienceAndRejectsLateResult|LegacyMessagesAndMissingCapability)|Messages(DisableTimeoutKeepsDurableVersionAndWaitsForSearchSettlement|ShutdownRetainsStoreUntilSearchSettlementAndSupportsRetry)|ScionNotificationCancelSettlesPrivateCredentials|TodosAndEventsOperationsCancelOnlyTheirOwnChannel|GitLabEventsShutdownRetainsLockUntilQuerySettlement)$' -count=1 -timeout=240s
```

首轮新增测试的问题均为夹具问题：受限飞书临时目录需要物理路径；组合工具清单必须包含所有所选平台；Scion fixture 的 help 不应要求凭据；飞书 standalone action 的保存目标须用原 action target reader。最终版本修正这些夹具，并重跑上述完整定向业务与 race，未改生产错误、权限或恢复规则。

## 结案与边界

P2r.2 的八组合代码依赖、入口、适用业务及缺能力保护已闭合。内部 Bind／Start／Program 观察、非法覆盖及资源路径检查证明所选装配边界；公开 binary 的 CLI 哨兵只证明没有执行，不能据此声称跟踪了所有 `stat`／`LookPath` 系统调用，两类证据分别保留。

本轮没有执行真实平台／模型／浏览器验收，也没有运行全仓／完整 Room 回归。原各批真实业务证据只按其原范围复用，不把 fixture 结果当成新的真实平台验收。部署、日常数据迁移及远端业务写入未执行。

P5a 仍负责 Gordis Build／配方生成及发行解析，P5b 仍负责资源字节、辅助程序、许可证、归档和安装；本轮不声明已交付裁剪安装包。P3／P4b 继续按独立路线推进。
