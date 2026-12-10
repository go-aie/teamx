# 删除后查询、防重放与组合验收 P3

日期：2026-12-11。范围：[生命周期方案](../COLLABORATION-CONVERSATION-LIFECYCLE-PLAN.zh.md)的 P3，接续 [P1](collaboration-conversation-end-p1.zh.md)／[P2](collaboration-conversation-delete-p2.zh.md)。代码已实施，最终组合结果见下表；不以组件通过代替真实平台或部署验收。

## 查询与旧 launch

`launch-status --id` 仍使用原 launch ID，`--source-seq` 仍使用启动消息。来源当前成员、execution credential、service epoch、完整来源身份及启动人类消息可见性继续使用原验证。最小 catalog 记录须具有相符的原作者；人工删除没有该证据时不向来源开放查询。

已进入 deleting 的目标优先从原 catalog 删除记录投影 closing／removing、原 end 引用和实际删除 owner；不再要求可能已移除的目标配置／control。`deleted_at` 持久提交后才返回 `status=deleted` 和 `deletion.deleted=true`，没有 Room 导航对象。删除前仍从原 control 回执投影 end pending 或“已结束，删除未提交”，不保存第二份状态。

来源序号查询合并现有目标与删除记录，按完整 RoomIdentity 去重，保留 20 条边界、多匹配和截断警告。连续查询不写文件或 mtime、不创建目标 runtime、不恢复 end／删除，也不访问平台。没有有效凭据的缺失目标仍无法核实。

来源 launch 在 code-policy 预检之前检查删除关联；人工 create 在 code-policy 预检和原 create receipt／最终 catalog 准入处复用同一检查。旧 ID 即使更名、改变参数或删除后重启，也不能新建目录、Workspace、工具绑定或认领。可验证的原来源得到原删除结果及 `outcome=not_applied`；其他来源只得到拒绝，不披露目标。该检查仅作用于当前 Space 的原 launch ID，新人类启动消息和新 ID 仍走原准入。

CLI 按需帮助、Agent guide 和 usage 同步查询、原 ID／首次 revision、明确重试、同名澄清及删除后无失效导航语义。没有增加生命周期文件、管理面板、后台监控或删除后自动聊天推送。

本次代码的主帮助与 Agent 指引已加入来源 `collaboration delete`。它依赖同一原作者的新明确删除指令，先读取当前 control revision，仍通过 P2 原 end／delete owner 执行；只结束不构成删除授权，不需要为清晰授权再补笼统确认。未部署到日常服务。

## 验证入口

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaborationSourceEnd|TestCollaborationSourceDelete|TestCollaborationDeletedLaunch|TestCollaborationDeletionCatalog|TestCollaborationDeletionLaunch|TestManagedDeletion|TestCollaborationRecovery|TestCollaborationLaunchStatus|TestCollaborationLaunchIntent|TestCollaborationDispatch|TestCollaborationMembers|TestCollaborationRefresh'
make test-integration TEST_PACKAGES='./internal/app/collaboration/... ./internal/architecture ./internal/platform/tool'
node --test internal/web/tests/web_app_test.mjs \
  internal/web/tests/web_confirmation_test.mjs internal/web/tests/web_collaboration_navigation_test.mjs
NODE_PATH="$PWD/packaging/verifier/node_modules" \
TEAMX_COLLABORATION_DELETION_BROWSER=1 go test -tags=e2e ./internal/room \
  -run '^TestCollaborationDeletionBrowser$' -count=1 -v -timeout=4m
make test-e2e-check TEST_PACKAGES=./internal/room
go vet ./internal/room
make test-race TEST_TIMEOUT=25m
```

真实模型入口 `TestCollaborationLifecycleRealDSH` 使用 `e2e` 标签，显式提供绝对路径 `TEAMX_COLLABORATION_LIFECYCLE_MODEL_CONFIG` 和尚不存在的 `TEAMX_COLLABORATION_LIFECYCLE_OUTPUT`。覆盖能力询问、明确结束、明确删除、同名目标澄清和原未知 end 不被接管；同时检查认证 HTTP、control／catalog／目录、原生模拟器调用和来源消息。平台响应受控，不能称为真实 Hub 验收。指定 `TEAMX_TEST_CLI` 和 `TEAMX_COLLABORATION_LIFECYCLE_RELEASE` 可核验解压包中的准确 CLI 与 DSH，报告保存程序摘要。

真实平台入口 `TestCollaborationLifecycleRealPlatform` 使用 `e2e,collaboration_real` 标签及 `TEAMX_COLLABORATION_LIFECYCLE_PLATFORM=1`；复用既有 `TEAMX_SCION_ORIGIN`／`REPO`／`SUBJECT`、原生／平台程序、私有凭据及新的 `TEAMX_DSH_OUTPUT` 合同。仅创建隔离 Epic／Task／任务分支，通过原 Runner 取得实际认领。暂停仍保留认领，来源删除后直接查询真实 Task，确认 claim／submission 为空、Task 仍 open，并核对释放早于租约到期。worker backend 受控，不称为真实编码／评审／合入。测试清理仅关闭已核实无责任的隔离任务；保留隔离分支和私有原始证据。

Chromium 使用同一隔离服务的两个标签页，验证桌面及 390px 手机视口的永久确认、结束等待、最终移除、另一标签页草稿清理、重载后无旧入口及来源保留。不是实体手机验收。迟到响应、普通删除、外部目录／符号链接及历史 Session 保留原回归。

## 本轮证据

日志、程序摘要、截图与 JSON 报告保留在忽略的 `.local/lifecycle-p3-*`，不提交身份、平台句柄或凭据。Mac 包及 Linux 包从独立 Git 工作树快照构建；快照的 commit 仅标识验收源码，不是主仓库新增提交。源码文件摘要可与当前工作区对照。

| 层级 | 结果与边界 |
| --- | --- |
| Room 定向 race | 通过，260.267 秒；来源结束／删除、查询、防重放、catalog、重启、成员／派发和普通删除 |
| 双 Space／两来源 | 独立定向 race 通过；加入双 catalog 同 ID 并发查询后的最终复验 5.618 秒；外来 credential／来源无权读取 |
| app／architecture／tool | collaboration、codeapi、taskapi、architecture 通过；tool 的 `TestPlatformSkillScenarioCoverage` 仍因共享资源含 Scion 内容失败，P2 已记录，本次未修改该共享平台资源 |
| Web | 252 项通过，无跳过 |
| Chromium | 桌面／手机视口双标签页及实际 sessionStorage 草稿清理通过，26.524 秒，无页面错误 |
| 真实 DSH／模型 | 源码 CLI 五种场景通过，105.976 秒；冻结包内 CLI／DSH 的五种场景通过，98.494 秒；平台受控 |
| 真实 Scion | 隔离暂停→来源删除通过，58.020 秒；实际认领释放，Task 保持 open，最终删除凭据比暂停认领到期早约 294 秒 |
| Mac standard 包 | 冻结源码完整打包／解压／首次启动／恢复／关闭冒烟通过，258.30 秒 |
| 最终指引包 | 第二份冻结快照仅补 CLI／指引、测试与记录；运行／删除 owner 与完整冒烟基线一致。最终 standard 包 quick 验证通过，107.99 秒；去掉内部删除特许指令、按正式 Agent guide 的五项真实模型复验通过，70.659 秒 |
| Linux standard 包／隔离安装 | 原生 linux-amd64 完整打包冒烟通过，204.62 秒；独立容器实际安装／SRT 运行门槛及普通 UID 999 下 34 组生命周期／权限／Space／删除测试通过；容器已移除，现有服务 PID／启动时间／程序路径／unit 摘要前后一致 |
| e2e 编译／vet | 通过；编译不计真实执行 |
| 全仓 race | 未通过：DSH 清理超时及平台指引问题，详见下文。DSH 原失败项独立 race 复跑通过，1.472 秒。全仓 collaboration／codeapi／taskapi 等已通过；记录失败后停止尚未完成的广泛 Room 测试，不能称为全仓或完整 Room race 通过。P3 定向 Room race 独立通过 |

全仓 Room 输出在包退出时才完整汇出，额外发现 `TestDefaultAssistantSkillWithoutPlatformBinding`（平台完整指引超过 64 KiB）、`TestPlatformCapabilitiesSharedByUIAgentListAndUsage/full`（预期三个 provider，当前有四个）、`TestSelectedProviderConfigurationResources`（Lark 配置资源混入 Scion）。它们与 tool 的 `TestPlatformSkillScenarioCoverage` 同属本次未修改的平台组成／共享资源；不是 lifecycle 指引超限。超限发生在 `Catalog.ReadPlatformSkill`，该读取仅组合 `skills/platforms/*.md` 与 provider Setup，不读取本次修改的 usage Skill 或 Agent guide。保留原限制与平台准入，没有扩大输出上限或修改其他工作的资源。

上述三组 Room 平台指引测试独立 race 复跑仍失败，原日志见 `.local/lifecycle-p3-platform-guidance-recheck.log`；它们未计入通过清单。P3 的正式 CLI 帮助与 usage 资源测试独立通过，18.742 秒。

第一轮真实模型中，能力询问没有通过 send 发布回复，同名澄清额外读取了 plan；均没有结束／删除副作用，但不计通过。补全已有生命周期帮助与验收角色指令中的只读目标发现／send 要求后，五项复验通过，原失败日志保留。首次真实平台夹具缺少 CLI endpoint，以及误用 Room service epoch 代替 manager epoch，均在原生写入前被原权限层拒绝；修正夹具身份后通过，没有放宽生产验证。

首次直接从活动工作区打包时，构建期间源码变化，被原候选身份校验拒绝；随后使用冻结快照重建并通过。未跳过校验或替换已接受二进制。

双标签页最终加严断言时，夹具最初误查 localStorage，未找到实际保存在 sessionStorage 的草稿而超时；改为先证实草稿持久存在、删除后检查清除，再复跑通过。生产草稿逻辑未修改。Linux 原 SSH 传输在远端工作完成后没有退出；另一路读取完成回执、安装／测试日志、容器不存在及原服务状态后关闭了本地残留连接，不能把该 SSH 退出码作为 Linux 测试通过依据。

Linux 本轮真实模型／真实 Hub 写入未重跑；其原生包与隔离安装、权限／来源 owner、Space 隔离和普通删除差异独立验证，Mac 的模型与平台证据不外推为 Linux 的真实模型／平台通过。没有新增 code-policy 的评审／合入准入或越过它的 pending／unknown 门槛。

Mac 与 Linux 日常服务均未升级。Linux 只使用独立构建目录、端口／数据及容器，前后核对现有 systemd 服务；不会把当前主仓库 HEAD 的部署脚本用于发布这份未提交工作区。
