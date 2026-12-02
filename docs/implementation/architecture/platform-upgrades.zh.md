# P2r.2d.2：旧升级路径的依赖退场与兼容验收

## 开工合同

| 项 | 本批边界 |
| --- | --- |
| 完整入口 | `notifications upgrade`／`upgrade-lark` 的公开 Catalog 传递、旧飞书 journal 恢复、通知整批升级及已选输入升级 |
| 旧 → 新 | 旧通知转换不再固定导入 GitLab／飞书原生包；飞书历史 schema 解释由所选 Source 的纯本地升级贡献提供，GitLab 配置恢复复用所选 Application 的严格订阅投影 |
| owner／锁／资源 | 原 Store 目录锁、整批预检、备份、snapshot writer、journal、unknown 写入围栏及重启恢复继续持有提交权；离线入口只装配静态账号校验、来源 codec 和本地解释，不绑定账号或通知运行能力 |
| 格式／错误 | 不新增 schema，不转换当前三平台数据。保留原身份、版本、进度、历史起点、冻结路由、收件与动作回执；缺来源、旧 codec 或必要订阅解释时，在写备份／候选前拒绝 |
| 独立出口 | 旧样本、所选能力消费、缺能力文件不变、原升级失败边界／中断恢复与重跑、三平台不变格式读取、升级消费者导入边界；八种公开产品组合仍独立验收 |

日期：2026-12-02；基线为 `eba6b68` 加既有工作树（包含 P2r.2d.1）。本批保留已有测试分类、保存链及其他文档变更。

## 实施与三平台格式结论

`platforms.Source.Upgrade` 是现有离线转换的内部可选贡献，不是新的迁移执行器。Catalog 验证完整性并复制声明；飞书实现负责允许的源／目标版本、schema 1 的分类转换、schema 3 到搜索 schema 的转换及严格目标解码。原 journal 名称仍按目标基线选择。核心继续校验来源、订阅身份、路径、容量和接收者，并持有完整备份与提交事务。历史 schema-1 → schema-2 journal 的确定性复验也使用同一所选解释，不能用全集工厂补齐。

GitLab 旧设置 schema 2／3 到现有 schema 的转换、跨文件身份核对和备份仍在原核心 owner；原生 events／todos 类型断言改用所选 `NotificationApplication.Inspect` 产生的既有只读订阅观察，继续核对共同目标、间隔、历史起点和账号代际。配置存在但缺所选解释时，即使没有来源文件，也不跳过配置或生成空替代数据。

`initOfflinePlatform` 复用静态连接描述和原 Registry，通知来源只构造未绑定 codec；不调用 `Connection.Bind`、`BindExecution`、`Source.Bind` 或 `NewRunner`。Registry 的账号文件、身份和 profile 校验保持，不复制凭据或 writer。在线装配保持原运行工厂。

恢复前还检查另一历史 journal：缺失原目标能力时不能改选 journal 后忽略未完成事务。接续旧飞书 journal 之前，对整个根执行只读计划预检，避免先提交飞书部分，再发现同根其他平台能力缺失。

| 平台／保存链 | 本轮是否需要新格式转换 | 复用的旧样本与验证 |
| --- | --- | --- |
| 飞书 | 无新增转换。既有 schema 1／2／3 → 搜索基线的显式离线升级保留；旧 Source 仅供转换，运行仍使用搜索 Source | 原分类升级、schema-3 搜索升级、中断事务、完整恢复与重复执行；新增仅选飞书的纯离线能力／缺旧 codec 恢复用例 |
| GitLab events／todos、设置与共享输入 | 无新增转换。两来源 schema 3、当前设置及输入 codec 保持；已有旧设置升级保留 | 原 schema-2 设置、分平台旧来源、独立进度与共同历史起点、失败边界；新增仅选 GitLab 的纯离线订阅解释／备份／重跑用例；共享输入证据见 2d.1 |
| Scion workitems | 无需转换。来源 schema 1、原配置／Binding JSON 与输入 codec 保持；未增建迁移 | 2d.1 四来源保存样本中的原生 Scion 收件、正式消费、离线重开与 History、缺能力不改文件；本轮定向复验 |
| 通用输入与保存操作 | 无新增转换；原 input upgrade 的备份、发布阶段与 journal 保持 | 原发布中断点、缺所选 codec 后恢复、unknown 操作 gate，结合 2d.1 已保存成功／unknown 回执证据 |

这些结论只表示本轮抽离没有引入新的磁盘格式。确有旧数据时仍使用原显式升级及其恢复协议；本批没有迁移日常数据。

## 验证

新增测试以隔离根和受控本地响应运行；账号工厂、运行绑定和 runner 设为失败哨兵。缺能力及重复执行前后比较完整保存树字节，恢复保留原备份、订阅身份、进度与回执。

| 检查 | 结果与边界 |
| --- | --- |
| app Catalog／飞书装配／architecture 组件 | 通过，分别 0.416／0.626／4.624 秒；包含新增升级消费者导入边界 |
| 通知升级、选入能力与输入／保存链定向回归 | 通过，46.263 秒；显式使用 integration 标签，包含原通知失败边界、飞书旧／搜索升级事务、仅选平台的纯离线与缺能力恢复、原 input upgrade 发布中断点／unknown gate、四来源保存样本 |
| 定向 race | 通过，26.752 秒；覆盖所选平台离线升级、缺旧 codec 后恢复、旧飞书／搜索 journal 恢复及缺输入 codec 后恢复 |
| 主程序构建 | `go build -o /tmp/teamx-p2r2d2-teamx ./cmd/teamx` 通过 |
| 公共目录依赖 | `go list -deps ./internal/app/platforms` 不含原生平台／builtin 实现；只证明目录包边界，不是八组合产品出口 |

复验命令：

```sh
go test ./internal/app/platforms ./internal/app/builtinplatforms/lark ./internal/architecture -count=1 -timeout=120s
go test -tags=integration ./internal/room -run '^(TestSelected(LarkNotificationUpgradeOfflineAndRecovery|GitLabNotificationUpgradeOffline)|TestLarkNotifications.*Upgrade.*|TestNotificationsUpgrade.*|TestLarkSearchUpgrade.*|TestInputUpgrade(ResumesEveryPublicationBoundary|KeepsUnknownActionGate|UsesSelectedCodecAndCanResumeAfterMissingCapability)|TestSavedPlatformInputsOfflineAndMissingCodec)$' -count=1 -timeout=180s
go test -race -tags=integration ./internal/room -parallel=2 -run '^(TestSelected(LarkNotificationUpgradeOfflineAndRecovery|GitLabNotificationUpgradeOffline)|TestLarkNotificationsUpgradeInterruptedCommitRecoveryAndConflict|TestLarkSearchUpgradeTransactionRecovery|TestInputUpgradeUsesSelectedCodecAndCanResumeAfterMissingCapability)$' -count=1 -timeout=180s
go build -o /tmp/teamx-p2r2d2-teamx ./cmd/teamx
```

新增用例的首轮完整组合夹具含另一平台账号，仅选飞书时 Registry 按原规则拒绝；改用现有纯飞书夹具后通过，没有放宽账号校验。旧 Lark journal 故障夹具原先未声明 Catalog，现显式选择原能力；生产没有默认全集兜底。没有执行完整 Room／全仓测试、真实平台／模型／浏览器或安装包验收。

## 停止点

本批完成 P2r.2d.2 的必要收尾，不新增格式迁移。八种公开 Compose／boot 产品入口的实际依赖、注册和隔离启动仍未验收；其他调用族遗留的原生回引归其原责任批次，不以本批包内检查代替联合出口，不声明 P2r.2 或 P5 完成。没有部署、日常数据迁移或远端业务写入；本批不修改 UI／Agent 输入合同。
