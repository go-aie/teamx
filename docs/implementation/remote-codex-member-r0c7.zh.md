# R0c.7 · 跨轮复用的退出验证

2026-12-22，基线 `821df79a` 加本轮工作树，macOS arm64，Codex 0.179.0，`gpt-6.1-sol`。仅使用隔离目录和测试 Room。

**放弃跨轮复用。** 实测模型回合结束后，工作命令可以在独立进程组继续执行。当前成员适配器没有覆盖所有工具进程的独立退出证明。按[方案第 5 节](../REMOTE-CODEX-MEMBER-PLAN.zh.md#5-开发顺序与退出条件)保留单页进程、两次账号读取和跨轮原线程恢复。没有引入进程池或空闲授权。R0c.8 沿用这个选择。

## 真实命令验证

用现有 `probeWorker`、工作权限和真实模型启动有时间上限的命令。要求模型在终端返回会话后立即回答。通过隔离目录中的 PID 文件和系统进程表独立观察子进程。下表前三类观察来自临时诊断，最后一项由[保留的实测用例](../../builtin/agents/codex/member_settlement_e2e_test.go)覆盖。

| 操作 | 结果 |
| --- | --- |
| 普通后台短命令与长终端 | 一次重定向的 20 秒 sleep 在退订时已退出。另一次前台 sleep 45 使用短等待返回，回合完成时仍存活，清理后退出 |
| shell 启动 sleep 45 并等待，直接关闭 app-server | 回合结束时 app-server 与命令分属不同进程组。适配器确认原组已退出后，shell 已由 PID 1 接管，子进程仍在。最后一次观察两者存活时，进程年龄为 24 秒。之后两者均消失 |
| 同一 shell 任务，清理终端、列举、读线程、退订 | 两次均从 1 个终端变为 0，线程 idle，退订成功，探针子进程消失。两次退订后 app-server 主进程 RSS 分别为 120864、123344 KiB，另有同组辅助进程。一次额外检查未取得有效 osPid。列表和清理响应无法逐一核对命令后代 |
| 修复后用 RunPage 接收、确认并执行同一任务 | 真实回合正常结束，探针子进程已退出。命令缺少匹配退出事件，返回 ErrPending，关闭组件后原代际仍拒绝恢复和重置。全程 24.11 秒 |

这组故障实验没有把未结清进程交给下一轮。未进入三组跨轮计时，间隔追问、空闲超时和回收后的跨轮对照均未实施。没有跨轮提速结论。退订瞬间的 RSS 也不能代表长期空闲内存。

## 单页路径的修正与限制

- [原生事件处理](../../builtin/agents/codex/server.go)按当前线程、回合和命令 ID 跟踪成员命令。活动截断或关闭简要活动不会丢失跟踪。非零退出码也能证明命令结束。正常回合结束时尚有未结命令，尝试清理后台终端，保留待核对状态。
- [RunPage](../../builtin/agents/codex/page.go)保留原有 Active 检查点。[设备](../../cmd/teamx-worker/execute.go)沿用 ErrPending 到 ErrUnsettled 的处理，原操作没有完成回执，[连接器](../../internal/collaboration/workerlink/work.go)不发送 finish。协作 Assignment 的命令策略未变。
- 只覆盖已观察到的原生命令。命令退出码无法证明所有派生进程均退出。取消、崩溃或传输中断可能阻止清理，命令开始事件本身丢失也可能造成漏判。缺少证据时没有自动补结清能力。R0c.9 要继续验证原操作补证、撤权和残留工具，不能靠重投或删除回执恢复。

## 同机 WorkerLink 功能复验

调用[现有驱动](../../scripts/remote-codex-member.py)的 run，使用 baseline 任务、combined 路径和一组七字符代号，通过 check_baseline、check_trial。三轮各启动一个 app-server，跨轮复用 0 次。每轮只发布一次，原生输入、游标和 finish 均通过核对。计时单位为毫秒，后面三列从提交起算。

| 任务 | 启动 | 第一次账号读取 | 第二次账号读取 | send 到达 | 正式发布 | 结清 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 首问 | 73.162 | 3595.641 | 4.053 | 17818 | 17872 | 20749 |
| 连续追问 | 32.754 | 3284.915 | 10.609 | 11635 | 11669 | 14046 |
| 执行一次 printf 71 | 34.662 | 8219.286 | 2.033 | 21417 | 21448 | 23455 |

本轮与编译、测试存在时间重叠。未单独采集这三轮的系统进程表。没有跨机、日常服务或全仓验收。

## 回归

Codex、WorkerLink、teamx-worker 普通及 e2e 标签测试、e2e 标签静态检查和架构测试通过。定向 race 覆盖旧回合发言拒绝、取消到执行器退出期间保留最后名额、退出后恢复容量、凭据变化、成员代际、撤权、未结回执和进程组退出。容量测试在现有 Proxy 上执行，成员与协作共享调度仍属 R1。

```sh
go test ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./internal/architecture
go test -race -tags=e2e ./builtin/agents/codex ./internal/collaboration/workerlink/server ./cmd/teamx-worker -run 'Test(MemberCommandExit|MemberToolAdmission|ExecuteCancellation|RemoteCodexMemberGrant|MemberReplyAuthorization|PendingAfterReplacementAndRestart|RecoverOnlyJoinedTurn|CancellationJoinsGroup|ExitedParentDoesNotSettleTools|PendingWorkRechecksIdentity|InjectedPageRecovery|PauseAfterPageConfirmation|WorkerActivity)$'
# 真实模型，使用临时工作目录
TEAMX_R0C7_PROBE=1 go test -tags=e2e ./builtin/agents/codex -run '^TestMemberTurnSettlement$' -count=1 -v
```
