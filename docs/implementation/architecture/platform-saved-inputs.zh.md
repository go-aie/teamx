# P2r.2d.1：codec 装配与普通离线读取

## 开工合同

| 项 | 本批边界 |
| --- | --- |
| 完整入口 | `openStoreWithCatalog` 的普通打开与服务启动；三平台个人输入的 Inbox／History／来源投影；GitLab 项目共享 Inbox 的打开、接收、目录、正文及重放；同链保存目标与动作回执 |
| 旧 → 新 | 删除共享输入直接构造 `gitlab.InputCapability()` 的旁路，改用 Store 所选 `Notifications.Input`；打开 Store 时，在原恢复／清理之前以同一 Repository 解码器只读预检保存内容及未结动作能力 |
| owner／锁／资源 | Store 继续持有原目录锁；Repository 保留分区、校验和、receipt、消费及恢复规则；共享 InboxActor、成员输入 owner 和 writer 保持。预检不绑定运行 Host、不启动 runner／账号／CLI，不创建持久输入根 |
| 版本／格式／错误 | 三平台仍使用各自既有 codec／schema；不改变正文、身份、Seq、来源引用、共享 grant、消费位置或冻结回执。缺 codec／不支持 schema 返回原版本错误并补充来源定位；unknown 动作缺操作能力则拒绝，成功回执和保存目标仍可本地读取 |
| 验收／停止点 | 四来源保存样本、所选工厂消费、缺能力不改文件、正式输入与 History、共享独立消费／重放、原升级与恢复定向回归。必要格式转换属 2d.2，八种真实公开产品入口联合依赖出口及 P5 不属本批 |

## 实施

日期：2026-12-02；基线为 `eba6b68` 加既有工作树。保留并行的测试分类／方案文档等变更。

个人输入继续通过 `notificationAdaptersFor(nil, catalog)` 取得未绑定的静态 Source，再由同一 Catalog 的 InputCapability 装配 codec；Source 的 Decode、平台 Project 和保存目标解释仍由所选声明提供。没有新增 codec 目录或默认全集回退，也没有修改 Source API。

共享项目 Inbox 在打开时取得已选 GitLab events 输入能力；仓库和不可变视图保留同一能力引用。接收编码、保存记录解码、目录 label 及正式正文上下文均消费该能力，移除 `shared_inbox.go`／`shared_input_reader.go` 对 GitLab 原生包的导入。不选择 GitLab 时，未配置的共享 Inbox 保持不存在；新建共享 Inbox 或打开已有共享内容明确拒绝。

`inputstream.CheckRepository`／`CheckSharedRepository` 复用正常 Repository 的格式、身份、分区描述、记录与原生证据、容量预留、消费和 coordinator 校验，以只读模式执行。该模式跳过未发布片段清理、reclaim 落盘、容量写回及确认恢复；通过后，实际打开仍沿原 owner 完成恢复。没有第二套文件解析或恢复协议。

Store 在原目录锁内、`cleanRoomLog` 和附件回收之前执行该预检，覆盖现存 agents／inboxes（含退役成员和仅有容量预留的情况）及共享根。任何后续分区缺 codec 或不兼容，之前的分区也不会先被清理。孤立共享目录、缺发布根及不支持的共享 Inbox 不按空数据初始化。原目录锁文件仍按既有机制取得和保留。

保存动作继续由原 `checkReferenceRoom`／ledger reader 校验。`unknown` 记录还要求 Catalog 中存在该 Provider／operation 的执行能力；检查只确认能力存在，不授予凭据、重试或发送权限，也不改变原恢复 gate。已成功／未应用回执及其保存目标保持纯本地可读，不因平台缺失重新执行。Scion 尚无受管动作，无新增能力或格式。

三平台现有 JSON 与 codec schema 自然复用，本批无需数据转换；既有旧输入／通知升级工具及 journal 不重写，日常数据未迁移。2d.2 的必要性仍由各批的实际格式障碍判断。

## 验证

新增 `TestSaved*` 及保存内容消费者导入边界。离线 Catalog 的运行绑定和 `NewRunner` 均设为失败哨兵；测试按正常生产 codec 写入 GitLab events／todos、飞书 messages 和 Scion workitems。Scion 样本由原 Source 使用本地原生响应生成。测试保存正式读取／消费证明后重开，校对业务内容和只读 History；缺能力／不兼容拒绝及普通离线打开前后比较保存树的文件字节。

共享样本覆盖已保存正式回执、另一成员的独立读取、所选 codec 编解码和自定义 label 的目录／正文消费，以及相同 delivery 重放不重复。动作样本覆盖 unknown 缺 Provider／operation 拒绝、选回能力后原样打开和成功回执在空选择下读取，不发送远端业务请求。

| 检查 | 结果与边界 |
| --- | --- |
| 新增 `TestSaved*` | 通过，3.771 秒；四来源离线重开、正式消费／History、缺 codec／不兼容 schema、共享所选投影／独立消费／重放、unknown 及成功动作回执 |
| 原共享／History／升级／回执定向回归（含新增测试） | 通过，15.990 秒；既有输入升级各发布中断点、unknown gate、通知升级失败边界、飞书离线升级、共享回执恢复与 History 消费隔离 |
| 定向 race | 通过，10.147 秒；新增保存链、共享双成员与回执恢复、History 恢复、缺 codec 后升级恢复与 unknown gate |
| `internal/inputstream` 完整组件 | 通过，62.761 秒；正常分区、消费、共享、容量、回收与恢复回归 |
| app／platform／architecture 组件 | app 与其余平台包、architecture 通过；`internal/platform` 仍因下述已有边界失败，整个命令未通过。新增消费者导入边界另单独通过，0.323 秒 |
| 主程序／e2e 编译 | `go build` 及 `go test -tags=e2e ./internal/room -run '^$'` 通过；没有执行真实平台／模型／浏览器验收 |

复验命令：

```sh
go test ./internal/room -run '^TestSaved' -count=1 -timeout=90s
go test ./internal/room -parallel=2 -run '^(TestSaved.*|TestSharedInbox(TwoMembersReadAndIndependentProgress|HandoffRevocationAndReceiptRecovery|SettledReplayAndMemberPreview)|TestHistory(ConsumedSkippedPendingAndNoMatters|RecoveryPreviewAndFormalDelivery|SharedGrantRevocationRejoinAndFrozenRecipients)|TestInputUpgrade(ResumesEveryPublicationBoundary|KeepsUnknownActionGate|UsesSelectedCodecAndCanResumeAfterMissingCapability)|TestLarkNotificationsOfflineUpgradePreservesEvidenceAndIsRepeatable|TestNotificationsUpgradeFailureBoundaries|TestCapabilityBasisSupportsIndependentProviderOperationAndTarget|TestActionsLegacyReceiptAndSchemaPreflight)$' -count=1 -timeout=180s
go test -race ./internal/room -parallel=2 -run '^(TestSaved.*|TestSharedInboxTwoMembersReadAndIndependentProgress|TestSharedInboxHandoffRevocationAndReceiptRecovery|TestHistoryRecoveryPreviewAndFormalDelivery|TestInputUpgradeUsesSelectedCodecAndCanResumeAfterMissingCapability|TestInputUpgradeKeepsUnknownActionGate)$' -count=1 -timeout=180s
go test ./internal/architecture -run '^TestSavedInputConsumersDoNotImportNativePlatforms$' -count=1 -timeout=60s
go list -deps ./internal/app/platforms
go build -o /tmp/teamx-p2r2d1-teamx ./cmd/teamx
go test -tags=e2e ./internal/room -run '^$' -timeout=60s
```

`go list -deps ./internal/app/platforms` 未带入具体 Provider 实现；这只是公共目录包边界，不是八种公开产品入口依赖出口。

扩大检查的限制与修正：

- `go test ./internal/app/... ./internal/platform/... ./internal/architecture -count=1 -timeout=240s` 复现已有 `TestCapabilityImportBoundaries` 失败：`lark → larkauth → tool`，入口仍为既有 `internal/platform/larkauth/tool_grants.go`。没有修改该文件或放宽断言，其他包结果按各自实际输出记录。
- `go test ./internal/room ./internal/inputstream -count=1 -timeout=300s` 中 inputstream 通过，Room 包累计到 300 秒超时。当时正在执行 `TestInputAttentionMemberConflictIsolationAndLocalSave`，大量 parallel 用例尚待执行；不能据此认定单个用例卡死或宣称全包通过。随后以受影响调用族完成上述定向回归，没有重跑或扩大到无关验收。
- 首轮完整 Room 检查发现旧自定义 `contract/memo.save` 测试只注入临时执行器，重开时替换为默认 Catalog；新缺能力检查正确拒绝 unknown。夹具现显式声明该 Provider，并在重开时保留原 Catalog，定向回归通过。生产没有新增测试平台回退。
- 补正式消费时，飞书样本最初未保存 group 类型且没有关系证明，原准入规则拒绝读取；样本补齐生产已有的 group 字段后通过，没有绕过准入或替换平台 Admission。

## 停止点

本记录只交付 P2r.2d.1 的三平台适用保存链；2d.2、八种公开入口联合依赖出口和 P5 分别验收，不声明 P2r.2 或安装包裁剪完成。没有部署、迁移日常数据或执行远端业务写入；本批不改变 UI／Agent 指引，不新增真实平台、模型或浏览器验收结论。
