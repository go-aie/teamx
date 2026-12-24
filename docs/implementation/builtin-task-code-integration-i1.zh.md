# 内置任务自动集成 I1 派生与冻结

2026-12-22，基线 `821df79a` 加本次工作区改动。[方案](../BUILTIN-TASK-CODE-INTEGRATION-PLAN.zh.md)的 I1 已接通预览、确认、创建和恢复。多终点计划现在可确认并派发原任务，**派生步骤的就绪、责任和交付仍待 I2**。请勿据此开放多终点生产执行。

## 实现

- [CodeScope](../../internal/app/localtasks/integration.go)消费任务库按 ID 排序的完整快照。复用唯一终点。多个终点且未指定时，在执行视图末尾追加 `/integration`，直接依赖所有终点。斜杠不能出现在用户任务 ID 中，根仍为 `/set`。不修改任务包、历史、原任务结果或普通任务容量。
- [Room 预览](../../internal/room/collaboration_tasks.go)和[启动卡](../../internal/room/collaboration_startup.go)复用现有覆盖检查。显式选择只核对原图，缺失时指出遗漏，客户端不能用内部 ID 指定新卡。保存前和确认时复核版本、占用和身份。确认时校验原卡范围、选择和授权，旧卡缺少最终任务时拒绝启动。原操作回执仍按原输入恢复。
- 沿用 Definition 的 Tasks、Integration 和 CodePolicy 中的版本与摘要。[恢复](../../internal/room/runtime_assembly.go)从绑定 Room 的原包重建执行图，核对完整任务列表、最终身份及覆盖。未新增持久化字段、调度器或 CLI 参数。原生平台沿用各自的任务图与选择方式。

## 验收

| 检查 | 结果 |
|---|---|
| [任务库](../../internal/app/localtasks/execution_test.go) | 单任务与 255 项单终点复用原任务。254 项、32 终点完整派生。33 终点或 255 项多终点拒绝，不返回截断图 |
| [受控 Room](../../internal/room/collaboration_builtin_test.go) | 三项计划含一条依赖和一个独立任务，派生两个直接前置。显式漏项、客户端指定内部 ID、确认时替换、缺少集成节点的旧卡均未启动。重复确认复用原执行。两版 ZIP 逐字节一致，版本、摘要和原任务数不变。首项归档后重启并恢复相同范围，缺失冻结节点被拒 |
| 既有路径 | 原唯一终点用例覆盖旧版本失效、占用和绑定写入中断、原请求重试、材料恢复及最终交付。任务库和架构包、协作图及 Room 定向回归、定向 race 均通过 |
| Chromium | 内置任务示例的启动、旧卡、导航和平台启动卡三项既有用例通过。平台和运行时使用受控夹具，多终点专用界面留给 I3 |
| P2.4f 样本 | 读取五组 v1–v3 的原始 ID 与依赖，合成正文并倒序建包。15 份通过 CodeScope 与 CheckCodeIntegration，13 份派生，第三组 v2、v3 复用 release。各版任务数和 ZIP 字节不变。未重跑模型对话 |

重启测试早期在成员已准备、执行记录尚不可用时收到 `collaboration_prepared_execution_unavailable`。改在运行中暂停时，一次后端回合未结清，一次暂停冲突。最终复用现有暂停派发、首项交付归档和重开路径，连续两次通过，再经定向回归和 race 核对。未放宽恢复条件，未证明任意运行中断都能自动续办。

本机证据在 `.local/i1/`，包括 `restart.log`、`restart2.log`、`restart3.log`、`room.log`、`race.log`、`browser.log` 和 `replay.go`、`replay.log`。本次未将真实 Scion 与 Room 联合运行，未部署。

```sh
go test -count=1 ./internal/app/localtasks ./internal/architecture
go test -race -count=1 ./internal/app/localtasks ./internal/room \
  -run 'Test(CodeScopeLimits|FrozenScope|BuiltinDerivedIntegration|BuiltinCollaborationRoom|TaskPlanTurnDefaults)$'
NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_COLLABORATION_UI_BROWSER=1 TEAMX_TASK_SETS_BROWSER=1 \
  go test -count=1 -tags=e2e ./internal/room -run '^Test(CollaborationStartup(Card|GuidanceAndNavigation)|BuiltinStartup)Browser$'
go run .local/i1/replay.go < .local/p24f/real/graphs.json
```
