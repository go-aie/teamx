# R0c.6 · 正式 Codex 适配器与设备退出验证

2026-12-22，基于本地 main `922035cc` 及当日工作树。两项优化已进入普通 Go 构建。已预检的运行时通过 [MemberFactory](../../builtin/agents/codex/preflight.go) 显式选择组合路径。现有协作 Worker、默认后端和日常服务保持原状。[远程成员调度](../../internal/collaboration/workerlink/member_disabled.go)仍限隔离验收。

## 正式实现

- [RunPage](../../builtin/agents/codex/page.go) 统一管理接收、确认、工作与进程退出。成员在同一页内复用一个 app-server，保留两次账号读取、两次线程权限核对和发布前的凭据检查。Assignment 仍使用独立接收回合与协作 CLI。
- [原生证明](../../builtin/agents/codex/injection.go)只接受 0.179.0 的隔离会话。只读注入前保存调用、正文摘要和分页状态。取消订阅后核对唯一原生文件、线程、调用、角色和完整单条文本。Room 确认消费后，非末页直接返回。末页恢复工作权限后再次核对原生记录，保存放行标记，再执行工作。
- 注入响应丢失时，其他调用不能覆盖待核对页。按原调用恢复时直接从原生历史取回正文，请 Room 依据原页重新确认，不再读取新页或再次注入。工作已放行时只提供核对能力，重复请求返回 `ErrWorkReleased`。原生文件缺失、压缩、记录不完整或版本不符时停止，不切换接收方式重投。
- 删除原来的实验执行入口。[计时夹具](../../builtin/agents/codex/member_e2e.go)只负责选择对照方式、采集计时与核对结果。[Room 恢复测试](../../internal/room/remote_codex_baseline_test.go)直接使用正式工厂，无需计时钩子。

## 同机 WorkerLink 对照

macOS arm64，Codex 0.179.0，模型 `gpt-6.1-sol`。Room 和设备分别运行在独立进程。每组使用相同的随机代号，原路径与组合路径各开新会话，分别完成首问、追问和执行一次 `printf 71` 后发布。三组依次由原路径、组合路径、原路径先执行。计时口径为消息提交到 Room 正式发布，包含工具调用和服务端持久化。

[18 轮数据](remote-codex-member-r0c6.csv)全部答对，无漏发、重发或额外命令。每页由三个进程减至一个，保留两次账号读取。追问第二次账号读取中位数由 2.894 秒降到 1.875 毫秒。

| 任务 | 原路径三次发布耗时（秒） | 组合路径三次发布耗时（秒） | 中位数变化（秒） | 降幅 |
| --- | --- | --- | --- | ---: |
| 首问 | 18.257、24.423、18.170 | 16.376、14.205、15.456 | 18.257 → 15.456 | 15.3% |
| 追问 | 16.545、21.618、16.157 | 9.236、9.253、9.651 | 16.545 → 9.253 | 44.1% |
| 命令 | 21.861、21.227、20.663 | 11.305、13.939、12.088 | 21.227 → 12.088 | 43.1% |

计时采集期间也在编译和运行隔离故障测试。数据来自整合后的首批二进制，随后将接收、核对和工作拆为独立方法，补充原调用一致性检查。最终构建另做功能复验。样本量每种任务每条路径各三次，本轮没有重复跨机计时。[R0c.5 跨机数据](remote-codex-member-r0c5.zh.md)来自此前的实验版本。

## 故障与恢复

| 场景 | 观察结果 |
| --- | --- |
| 两端重开 | 确认前取消、确认响应丢失、确认后取消、发布后取消、拒绝重放。全程原页读取一次，三次幂等确认，游标只前进一次，只发布一次 |
| 已有本地退出回执 | 在发送 finish 前杀死设备进程。重新连接后按原操作补交，原消息保持唯一，名额恢复 |
| 尚无本地退出回执 | 原生进程组已退出，设备在保存退出回执前被杀死。重连检查原操作仍未完成，Room 已发布的消息和游标保留，设备没有再次执行，名额保持占用 |
| 传输与分页 | 在 page、proof、send 成功后分别中断响应，检查相同请求与响应。重启后继续同一线程。21 条消息分两页，首页零发布，末页发布一次。交付前取消保留原游标 |
| 账号与权限 | 真实 app-server 只读、工作、只读三次切换。隔离登录副本被移除、换账号或过期均阻止工作。断网后无发言。401 由模拟 RPC 覆盖 |
| 原生历史 | 真实压缩后拒绝原生证明。普通构建覆盖错误版本、损坏、重复、回滚、响应丢失、非末页恢复和确认后正文被替换 |

**仍待解决。** 缺少设备退出回执时还不能自动结清。此次强制退出选择原生进程组已结束的时点，未模拟整机掉电或残留工具。撤权后的退出证明和安全释放仍需验证。未撤销真实模型账号。升级和压缩后的迁移尚未实现，删除完整历史行后仍合法的文件也无法仅靠当前格式识别所有截断。

## 复验步骤

真实模型测试仅在隔离设备和临时 Room 中运行。两种 crash 场景只终止驱动自己启动的测试设备。其余故障探针见 [R0c.5](remote-codex-member-r0c5.zh.md)。

```sh
go test ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./internal/architecture
d=$(mktemp -d)
go test -tags=e2e -c -o "$d/room.test" ./internal/room
go test -tags=e2e -c -o "$d/worker.test" ./cmd/teamx-worker
TEAMX_R0C5_PROBE=1 "$d/room.test" -test.run '^TestRemoteCodexTrialRecovery$' -test.v
for suite in paired crash-before-receipt crash boundary
do
  TEAMX_R0C4_MODE=combined python3 scripts/remote-codex-member.py --suite "$suite" \
    --worker "$d/worker.test" --server "$d/room.test"
done
```

## 回归范围

Codex、WorkerLink、teamx-worker 的普通与 e2e 标签测试、架构测试和 30 个定向 race 测试通过。最终构建的原路径短问、组合路径的两种强制退出、分页与传输故障、无计时恢复均通过。macOS arm64 本机构建与 Linux amd64 交叉编译通过。

Codex、WorkerLink 和 teamx-worker 的 e2e 标签静态检查通过。Room 的普通静态检查通过，带 e2e 标签的静态检查报告 7 处已有的 `Author` 结构体字面量未指定字段名，涉及 5 个本轮未改动的测试文件。未运行全仓回归、浏览器或日常服务验收。

Room 包普通测试全量运行在 10 分钟时超时，不能判定整包通过。超时前 [TestCollaborationMembersMissingSourceAndAdmission](../../internal/room/collaboration_test.go#L201) 期望缺少任务来源时返回 409，实际返回 403（身份不匹配）。在同一工作树用 Go overlay 还原整合前的 Codex 普通构建源码，单测复现相同结果。超时时正在执行的跨平台引用测试单独复跑通过。本次未改动协作创建逻辑或测试预期。
