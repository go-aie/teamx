# Scion 协作 C3a：串并行派发

日期：2026-12-09。对应[协作方案](../SCION-MULTI-AGENT-COLLABORATION-PLAN.zh.md) C3a。在 C2c 的原生任务接口、持久控制、Assignment、成员事务和恢复路径上接入服务派发。本记录区分确定性服务验证与真实 Hub／模型验收；本轮没有升级日常服务。

## 入口与配置

沿用 `/v1/collaboration/control` 和 `teamx collaboration control --room ROOM --revision N --id STABLE_ID --input FILE|-`。`revision` 来自同一控制记录，初始为 1；重试使用原 ID、参数和 revision。已有明确启动授权的操作者可以启用派发，无需逐项启动后续任务。

- `{"action":"dispatch","preset":"developer"}`：启用该 Room 的原生 ready 派发，preset 必须属于创建时冻结的 worker 角色。保留暂停、单项停止和结束意愿，不能借此解除控制。
- `{"action":"pause_dispatch"}`：只暂停后续认领，已有执行与续租继续。
- `{"action":"set_parallel","max_parallel_workers":2}`：派发暂停后调整并发，范围 1—31；未调整时使用创建时的值，默认 3。降低上限不取消已有 Assignment，提高后仍须通过 ready、认领、成员容量及原执行准入。
- `continue_dispatch` 恢复派发；`pause`、`continue`、`stop_task`、`continue_task`、`end` 沿用 C2c 控制。整体继续不清除单项停止；单项显式继续后，新 Assignment 使用新身份。

这些控制仍属操作者入口。worker 不持有原生认领句柄，也不能通过参数改变角色、上限、范围或人的停止意愿。CLI 帮助和 Agent guide 已同步。协作 read 投影增加最近派发检查时间与错误；观察错误不等于任务完成。

## 调度与准确交接

每个已装配执行或显式启用派发的 Room 只有一个维护循环，定期刷新间隔为 10 秒；交付收尾和控制会唤醒一次有界检查。循环之间不重叠，关闭由 manager 取消并等待。任务图按固定根及 256 项上界读取，使用所选平台的完整范围和原生 ready 顺序；不建立第二份 DAG 或可编辑任务状态。准备、等待、停止清理、认领未知和原生交接均占名额。

认领前沿原 C2b 持久意图执行；ready 不代表已获执行权。服务在原 Assignment 保存句柄并重验范围、依赖及准入后，才发布唯一的 assignment_ready。明确认领冲突可继续处理独立候选；同一未变化的任务事实不会每轮生成新尝试；同一事实下明确冲突后退避一分钟，原生事实更新则重新核验，也避免仓库级 WIP 限制解除后永久搁置。未知结果保留原身份及责任，继续使用 C2c 的只读对账入口，不能换 ID 探测。

后置任务只接受真实 completed 前置。版本来自最近已核验的本地交付，或原生已完成任务的准确 commit 检查点，并重新通过所选任务接口核对可取得性。缺失版本、reopen、not-planned、待 Review、结果未知、版本冲突或不完整观察不产生安全就绪结论。某项缺少依赖版本会显示受阻，但不阻挡同轮其他独立候选。交接正文和执行记录保存准确 TaskRef／commit；不使用 HEAD、其他 worker 的本地路径或回合 idle 作为前置依据。

例如 B／C 并行且 D 仅依赖 B：B 的原生完成及准确交付满足条件后，待其名额合法结清即可启动 D，不等待 C；调低至 1 时则等待未结清数量降到上限以下。空 ready 不宣告整体成功。

## 原执行与成员事务

同一 Room 复用原 Store、Room Actor、TurnScheduler、MemberAgent、Backend／Session 和输入 owner。新增 Assignment 的 Workspace 只准备其独立目录；在线 roster 通过原 Room Actor 提交，保存事务的 Before／After 与失败恢复依据。归档前结清对应 worker 的 Session、工具、WorkContinuation 和原生责任；不再为了增减一个成员关闭其他成员的服务。

额外成员使用冻结的独立运行配置，恢复后仍按自己的 Assignment 准入。服务结清按准确 Membership 取消并等待其平台调用，不取消同伴工具或其他 Assignment 的续租。共享范围刷新由 Room 循环负责，各 Assignment 独立核对私有认领；续租循环不等待范围刷新或模型回合。

重启从原 journal 恢复全部活动 Assignment，保持原身份、handoff Seq、输入消费证据及准确版本。恢复后的业务准入保持关闭，显式继续才沿原恢复门禁执行；已保存的派发配置和上限不会丢失。单项停止、暂停、未知结果与成员事务失败不能被 ready 覆盖。

## 验证边界

`TestDispatchNativeOrderAndAdmission`、`TestDispatchDependencyVersionsFailClosed` 核对原生顺序、依赖状态与准确版本。`TestCollaborationDispatch*` 经选中任务贡献、账号 Call、真实 Store／Room／成员／调度／Backend factory 与 Workspace 准备验证串并行；任务源和模型组件是确定性替身，不计真实 Hub／DSH 模型验收。

重点包括两项同时在途，B 完成后 D 在 C 仍运行时启动，准确交付版本、新身份、并发调低／调高、认领冲突不热循环、停止未结清不补位、持久单项停止和双 Assignment 暂停重启。C2b／C2c 原认领、续租、交付、归档及恢复用例继续回归。测试中发现并修复管理锁与执行锁的顺序问题、在线续办记录读取缺少 Store 锁、持久暂停与已核验续办能力混用，以及动态 roster 的提交失败窗口；失败结清继续保留原续租 owner，输入 owner 全部退出后才释放归档名额；首次失败记录不作为通过证据。

复验命令：

```sh
go test -race ./internal/app/collaboration ./internal/room \
  -run '^(TestDispatch|TestExecution|TestCollaboration(Dispatch|Execution|Recovery|Members))' \
  -count=1 -timeout=4m
go test ./internal/app/collaboration/... ./internal/app/platforms ./internal/app/builtinplatforms/scion \
  ./internal/platform/scion ./internal/workspace/scion ./internal/architecture \
  ./extension ./internal/app/extensions -count=1
(cd build && go test ./recipe -count=1)
node scripts/check-packaging.mjs
```

最终定向 race、模块／平台／架构、recipe 与 packaging 检查通过。另以 `-run '^(TestDispatch|TestExecution|TestCollaboration)' -timeout=5m` 执行当前共享工作区的协作组合 race：应用包约 4.28 秒、Room 包约 200.45 秒通过，包含 C3b 及现有界面宿主测试；最终派发子集再验约 26.55 秒通过。问答发布与后台提交竞争处复用现有 `callRoomWrite`：保持原 ID／正文，仅对明确未提交的 Busy 有界重试；丢响应与 unknown 不重发。对应问题／人工答复用例额外连续三次 race 通过。

真实 Hub／模型的多任务并行、人工问答组合、浏览器、多用户 Linux 编码、发行归档和日常服务升级不包含在本轮确定性证据中。C0b 的原生语义与 C2c 的隔离真实编码证据仍分别有效，不能代替 C3／C4／C5 的组合验收。
