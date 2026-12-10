# 协作房间安全删除 P2

日期：2026-12-11。范围：[生命周期方案](../COLLABORATION-CONVERSATION-LIFECYCLE-PLAN.zh.md)的 P2。完整来源删除公开使用仍须通过 P3 的删除后查询、旧 launch 防重放和真实组合验收。

后续已接续 [P3](collaboration-conversation-lifecycle-p3.zh.md)，删除后查询、防重放、来源删除指引和分层组合验收以该记录为准；下文保留 P2 时点的范围和结果。

## 两个入口，共用原 owner

已认证人工 UI 的永久删除与内部验证用 `POST /v1/collaboration/source-delete` 共用包内衔接。后者沿 P1 的当前 execution credential／来源成员／消息可见性，核验同一启动作者的新删除消息、原 launch 和完整 RoomIdentity。CLI `collaboration delete` 接受与 source-end 相同的正文和绑定规则；本阶段仅提供标明 P2 内部验证的按命令帮助，主帮助／Agent 指引不宣传来源删除已经可用。

正常协作先向原 control 提交 end。该回执附最小删除后续意图；End、Pending、Done、责任释放和成员退役仍由原 control／Runner／成员事务负责。结束期间 catalog 保持 ready，不先占用删除 runtime slot。原 runtime 增加 end 运行中的互斥／等待信号，用于排除重复终止、UI 运行观察及 shutdown 等待；它不阻止原 restore／retire 使用已有 slot，也不成为持久生命周期状态。

原 end 与已进入的 dispatcher iteration 串行；新成员准备仍受原 Ended／Pending 门槛保护。已有不相关 pending control 不被删除接管，返回其操作引用和 not_applied。已完成的 end 直接复用并附删除意图，不新增一个 end。已有删除意图的新来源 ID 只返回原规范操作；同 ID 改正文／revision／action／目标拒绝。

end 正式完成后，在 manager.mu 内重新检查准确身份、runtime／Workspace／成员事务、原 end 回执和 archived／CanArchive 证据，才把最小记录与 deleting/closing 一次提交，交给原 runDeletion。没有 deleting 的通用 busy／ready 绕过。

删除 owner 取消并 join dispatcher 与独立 scope 查询，继续沿原授权、平台请求、通知、service close、当前及历史 Session 结清、removing 授权及目录清理。legacy closing 协作额外核对原 journal 的残留责任；不以普通 Close 或 Session 文件清理推断 claim 已释放。已经持久 removing 的部分目录恢复仍沿原规则，不重新初始化 Room。

## Catalog 证据与容量

`rooms.json` schema 从 3 升为 4。读取时仅转换 index 版本并初始化空集合，在原校验／保存边界持久化；保留 rooms、owned_rooms、opens、shutdowns、Workspace 操作和默认助理。不会为转换启动 runtime，也不保证旧二进制可降级写入。

`CollaborationDeletions` 按完整目标保存最小来源／launch、启动消息与可验证作者、真实 operator、删除 ID／摘要／授权引用、原 end 回执引用和最终 deleted_at。不保存消息正文、任务列表、执行状态、Session 或第二套删除阶段。没有启动作者证据的人工删除仍成立，但不向来源开放权限；创建中的人工清理只使用已有初始化证据。

进入 deleting 时保存记录，目录移除后在同一次 saveIndex 中移除目标 entry 并写 deleted_at。最终提交失败仍保留旧 deleting/removing 和未完成记录；重启不会自动重放。显式来源重试使用当前 credential 与原消息／ID／正文／首次 revision，读取原 catalog 关联，无需目标 config 或目录仍完整。目标目录缺失本身不是成功证据。

命名上限为 4096 条、单条 8 KiB，仍受原 catalog 64 MiB 上限约束。所有有未完成删除的 catalog 写入均预留每条 128 字节最终提交空间；已受理删除不因其他 catalog 增长失去完成凭据的空间。不自动淘汰、不保存无界重试历史。容量不足时 end 仍可完成，返回“协作已结束，删除未受理”，保留原历史和后续意图供显式重试。copyIndex 深复制记录及授权，普通 catalog 修改不会丢失或污染凭据。

## 原 UI 的衔接与重试

永久确认说明先结束并结清责任、保留最小凭据以及远端对象／外部目录边界。结束前段展示“正在结束协作”，进入原删除后展示 closing／removing；失败分别显示结束待处理、已结束但删除未受理、原删除失败。重开页面后从原 control 投影删除意图，原条目可继续打开删除对话框并显式重试。原默认助理保护、普通 Room 文案、背景执行、目录消失确认、草稿清理和可访问名称保留。

## 验证入口与证据边界

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaborationSourceDelete|TestCollaborationDeletionCatalog|TestCollaborationRecovery|TestCollaborationLaunchStatus|TestCollaborationDispatch|TestCollaborationMembers|TestCollaborationRefresh|TestManagedDeletion'
make test-race TEST_PACKAGES=./internal/room TEST_RUN=TestCollaborationSourceEnd
make test TEST_PACKAGES='./internal/app/collaboration/... ./internal/architecture ./internal/platform/tool'
node --test internal/web/tests/web_app_test.mjs \
  internal/web/tests/web_confirmation_test.mjs \
  internal/web/tests/web_collaboration_navigation_test.mjs
make test-e2e-check TEST_PACKAGES=./internal/room

NODE_PATH="$PWD/packaging/verifier/node_modules" \
TEAMX_COLLABORATION_DELETION_BROWSER=1 \
go test -tags=e2e ./internal/room -run '^TestCollaborationDeletionBrowser$' -count=1 -v -timeout=4m
```

来源和恢复夹具走生产 CLI／execution credential／HTTP／Room／MemberAgent／Runner／catalog／Session 与原生子进程；模型和 Hub 响应受控，不访问真实平台。覆盖拒绝伪造来源／旧身份／错误 revision／目标，原 ID 与改正文冲突，断开继续，暂停责任显式释放，结束不嵌套删除 slot，dispatcher／scope join，容量不足保留 end，原 pending end 重启，最终 catalog 失败后部分目录显式恢复，以及普通 Room 的历史 Session／符号链接／其他 Room 回归。

新增前端测试覆盖两段进度、最小凭据说明及已结束／删除未受理的重开重试；Chromium 通过实际隔离 HTTP 检查桌面及 390px 手机视口的确认、结束等待、最终删除和来源保留。手机视口不是实体手机验收。

最终运行结果见下表，未运行／失败项不计为通过。

| 检查 | 本轮结果 |
| --- | --- |
| P2 来源、catalog、普通删除 race | 21 组及子场景通过，约 48 秒；dispatcher／scope join 与受理中重试补查通过 |
| P1 来源结束及 P2 最终权限／重启 race | 通过，约 82 秒；含 submitted／暂停、unknown 和原 end 恢复 |
| collaboration／architecture／tool 核心 | codeapi／taskapi／architecture 通过；较宽入口有两项失败，见下方 |
| Web 三文件 | 252 项通过，无跳过 |
| Chromium 桌面／手机视口 | 1440px 与 390px 通过，约 19 秒；无页面错误 |
| e2e 编译、Room vet、diff 检查 | 通过；编译不计为真实模型／平台验收 |

较宽 Room race 的 recovery／launch-status／dispatch／members／refresh／普通删除分组没有报错；同轮两个新增夹具先后暴露未等待后端启动、把活跃执行维护文件也计入“拒绝请求不写入”的问题。修正为等待实际 worker 后端及只核对原 control／catalog 后，上表 P2 全组与 P1／权限／重启复验通过。未因此放宽 Session 结清门槛。

较宽核心入口失败于 `TestCodePreparationPauseCancelsRecoveryInspection`（`code_outcome_unknown`）和已有 `TestPlatformSkillScenarioCoverage`（共享指引混入 Scion 内容）。前者原测试未改，隔离重跑通过；后者仍未通过，本轮未修改该共享平台指引。没有把该次入口报告为全仓核心通过。

Chromium 首轮测试的解除等待请求缺少原访问层要求的 Origin，被拒绝，随后超时；补齐夹具 Origin 并断言 204 后，桌面／手机复跑通过。生产访问保护保持原规则。

本阶段未实现 launch-status 删除后投影、旧 launch 防重放或完整 P3 原对话／跨标签页／真实模型／真实平台／打包组合。不发布完整来源删除能力。Mac 与 Linux 日常服务均未升级；未操作日常 Room 或平台责任。
