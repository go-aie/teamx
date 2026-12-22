# R0b · 受管 CLI 发言原型

2026-12-22，基于本地 main `922035cc` 及当日未提交的工作树。对应[远程成员方案](../REMOTE-CODEX-MEMBER-PLAN.zh.md)第 3.5、5 节。

**建议 R1 先按 Dynamic Tools 定型，R2 保留这个入口。** 两种入口在本机均能完成文本发言。CLI 没有减少工具步骤，输出 token 较多，还要维护本地通道、来源校验和退出处理。当前没有第二个后端或真实管道任务证明这些成本值得投入。R0a 仍须独立验证正式输入、发布与恢复。

## 验证范围

- macOS 15.7.4 arm64，Go 1.27.1，原生 Codex CLI 0.179.0，`gpt-6.1-sol`，low。使用[现有受管配置](../../builtin/agents/codex/config.toml)和 macOS 受管 PATH。每次单独启动 App Server，临时 HOME、CODEX_HOME、空工作目录和新线程。接收阶段只读，工作阶段仅项目目录可写，均禁网。模型线程沿用账户、模型、权限、MCP 和特性检查，审批策略为 never。
- [原生探针](../../builtin/agents/codex/send_probe_darwin.go)与 [Room 验收](../../internal/room/remote_codex_proxy_darwin_test.go)受 `e2e && darwin` 限制。生产代码仅提取进程启动和线程工具装配，原有协作仍只注册 `collaboration`。无新配置项、Worker 命令、成员类型或用户入口，未改日常服务。
- 两种入口分别只提供 `send({text})` 或 `"$TEAMX_CLI" send --text '正文'`。宿主绑定测试成员和消息 ID，调用隔离 Room 的真实 HTTP `/v1/send`，核对持久消息、作者、MembershipID、正文、消息 ID、Room 实例及 seq。模型私有回复不进入 Room。测试用例每次只允许成功发布一次，额外调用计为失败。没有构造 Assignment。
- 测试宿主承担设备转发职责，使用已有的 Room 成员测试夹具。未接 WorkerLink、正式成员授权、原生输入页或 proof。没有验证跨机、浏览器、日常部署、长期恢复、流式 I/O 或其他操作系统。模型网络 RTT、计费与链路字节未测。

## IPC 与故障

初探时在工作目录创建 Unix socket，原生 `command/exec` worker 下用受管 Python 连接，得到 `PermissionError: [Errno 1] Operation not permitted`。保留禁网和宿主目录限制，改用本次执行的私有工作目录。Shell 仅新增代理路径，不带 Server 地址、令牌或设备密钥。

[独立代理](../../internal/room/testdata/r0b/main.go)只接受固定发言参数。请求文件保存随机关联值及正文，JSON 最多 16 KiB。两个 FIFO 分别通知和返回结果。设备持有创建时的文件描述符，用 `F_GETLK` 核对持锁 PID，并通过系统进程表验证其属于本次 App Server 进程树。工作通道按执行启停。此法依赖私有目录、可信设备和独立进程树，文件锁是协作锁，不能用来隔离共享可写目录中的恶意进程。

| 场景 | 实测 |
| --- | --- |
| 独立子进程回显 | 中文、多行、单双引号、反引号和美元符逐字一致。额外 endpoint 参数被拒绝 |
| 原生沙箱 | 工作阶段回显成功。刻意在通道开着时从 receive 调用也无法发送 |
| 另一成员、过期代际、撤权 | 两棵真实进程树在测试中拿到相同路径，非绑定进程被拒。关闭后原进程再次调用失败。重新绑定第二棵进程树后，原树仍被拒，新树可用 |
| 提交前取消 | 代理正在等待时关闭通道，子进程以 1 退出并提示结果未知，Room 无新消息，两个 FIFO 和请求文件均移除 |
| 提交后丢失响应 | 截断到代理的成功回复。子进程报告未知并退出。宿主用原请求核对，返回相同回执，改正文重放冲突，落盘只有一条消息 |

Darwin 上仅关闭 FIFO 时等待方曾耗尽 5 秒超时。关闭时主动唤醒，缺少匹配回执仍报告未知。定向 race 中两个中断用例各约 0.3 秒。这里模拟的是本地通道断开和授权收回，无设备撤权协议或跨重启操作日志。

## 两轮交替实测

每轮按表中顺序执行，任务 1 为短中文，任务 2 为多行及 Shell 特殊字符，任务 3 在第一次请求到达宿主时返回「未发送，通道暂忙。请原样重试一次。」。同一任务的用户输入和业务回执相同。每种入口均为 **6/6 成功**，每轮各 4 次调用、1 次预期失败、0 次误调用、0 条正文偏差、0 次漏发或重复发布。

| 任务 / 入口 | 步骤 | 第一轮输入 / 输出 token | 第一轮总秒 | 第二轮输入 / 输出 token | 第二轮总秒 | 第二轮工具 / 处理毫秒 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 CLI | 1 | 17626 / 79 | 20.77 | 17621 / 78 | 20.01 | 133.7 / 30.0 |
| 1 Dynamic | 1 | 17624 / 57 | 24.71 | 17453 / 61 | 25.32 | 27.1 / 24.6 |
| 2 Dynamic | 1 | 17655 / 71 | 21.56 | 17649 / 71 | 20.00 | 16.3 / 15.3 |
| 2 CLI | 1 | 17652 / 89 | 19.90 | 17653 / 101 | 19.18 | 113.8 / 18.9 |
| 3 CLI | 2 | 26721 / 179 | 24.79 | 26696 / 168 | 20.81 | 107.9 / 16.0 |
| 3 Dynamic | 2 | 26625 / 129 | 21.42 | 26601 / 123 | 22.90 | 17.8 / 14.2 |

输入为原生线程累计 token，含缓存命中。总秒从运行时检查到 App Server 退出，包括账户检查、启动、模型及私有回复。首轮部分 CLI 事件缺少原生耗时，第二轮统一按宿主收到 `item/started` 至 `item/completed` 计时。处理耗时含本地 Room HTTP 往返，已包含在工具耗时中。重试任务累加两步。CLI 工具本身较慢，整轮时间却在 6 对中有 5 对较短。模型响应、缓存命中和机器负载均有变化，不能据此认定某个入口稳定更快。

## 复验

在 macOS 的仓库根目录执行。前两组不调用模型。最后一组使用现有 Codex 登录，每次运行 6 个新线程，记录类别、计数、token 与耗时。

```sh
go test -tags=e2e ./internal/room -run '^TestRemoteCodexProxy(Echo|Settlement)$' -count=1 -v
TEAMX_R0B_SANDBOX=1 go test -race -tags=e2e ./internal/room \
  -run '^TestRemoteCodexProxy(Echo|Sandbox|Settlement)$' -count=1 -timeout=2m -v
TEAMX_R0B_MODEL=1 go test -tags=e2e ./internal/room \
  -run '^TestRemoteCodexProxyCompare$' -count=1 -timeout=12m -v
```

## 回归范围

Codex、WorkerLink、teamx-worker、架构边界的包测试，以及 Room 的 `Codex|Remote|Worker` 定向回归通过。两轮实测后，将已记录的步骤数和失败数也加入断言，复跑了非模型的定向 race 和 Codex、架构测试。未运行全仓集成。

`go vet -tags=e2e` 在 Room 的 5 个既有测试文件中报告 7 处 `Author` 未按字段名初始化，均未改动。Codex、代理及 Room 其余 vet 检查通过。
