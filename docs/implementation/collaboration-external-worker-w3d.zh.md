# W3d 单设备多实例

2026-12-17。个人服务、一个已授权仓库、一台 macOS arm64 Worker。保留内置代码协作、DSH Lead 和 `lead_review` 限制。操作入口见 [Scion 用户指南](../scion.zh.md)。

## 派发和恢复

- 服务端和 Worker 使用协议 v2。设备端通过 `--max-workers` 声明上限，默认 1。只读连接仍限 1。新卡片展示共享余量，确认不预留。支持多实例的启动会冻结该能力，旧配置和本机 Codex 不开放并发调整。
- Room 按原候选规则派发。管理器在同一把锁内核对设备和所有协作 Room 的成员日志，写入带设备及准备操作 ID 的 Assignment。准备中、已准备及结清中都计占用。重启直接读取落盘记录。批次遇到满载时继续启动已取得名额的任务。
- 准备失败时，仅在没有未结清准备进程、工作目录和未完成克隆标记时撤销预留。其余情况按原事务核对。归档前检查设备未决操作，持久释放后唤醒其他 Room。
- 一条连接逐项同步操作。每个操作独立处理领取、回调、取消和完成摘要。设备按 Assignment 隔离工作副本、线程、原生目录和回执。重连后旧操作只核对回执。调低容量不丢弃已有责任。旧单操作快照可读，旧设备根目录回执仅用于旧操作核对。

## 可复验范围

```sh
go test ./internal/architecture
go test -race ./internal/collaboration/workerlink/... ./cmd/teamx-worker
go test -race ./internal/room -run '^Test(Remote|CollaborationDispatchOverlapAndSuccessor)'
node --test internal/web/tests/web_collaboration*test.mjs
```

- 受控测试用两个 Room 的成员日志同时竞争最后一个名额。只有一方写入准备记录。重新读取日志、重复准备、降低上限、克隆未结清、清理后释放和等待方重新预留均有断言。
- HTTPS 测试在两个操作都已领取时重开快照并把上限降到 1，两个原操作都进入对账。原连接另行取消一项，另一项继续上传并完成。再次重开后分别核对回执，重复清理不影响另一项。
- macOS 真实验证需要设置 `TEAMX_CODEX_BINARY` 和 `TEAMX_CODEX_AUTH` 的绝对路径，使用固定的 Codex 0.178.0、gpt-6.1-sol。只向模型发送隔离测试任务。

```sh
export TEAMX_W3D_WORKER="$(mktemp -d)/teamx-worker"
go build -o "$TEAMX_W3D_WORKER" ./cmd/teamx-worker
go test -tags=e2e -count=1 ./internal/room -run '^TestRemoteParallelCodex$' -v -timeout 8m
```

## 实测

同一台 Mac，Go 测试服务和独立 Worker 进程使用回环 HTTPS。设备和 Room 上限均为 2。Scion 夹具提供三个无前置依赖的任务和一个依赖三者的集成任务。通过启动确认后，驱动接管派发时序，调用成员准备和归档入口，通过正式设备协议执行回合。两个实例同时进入各自的 `status` 回调后才放行。核对原生输入证明、进程工作目录、不同线程、不同私有目录和独立的 0600 登录文件，回合结束后登录副本消失。每项只能从本操作回调取得对应标记，检查各自工作区的写入结果。

首次搭建时私有目录权限和最终任务依赖声明分别被拒，修正夹具后通过（121.76 秒）。上海时间 11:07:23.314 至 11:08:08.000 两项回合重叠。11:08:01 观察到两个工作目录内的 Codex 进程。原作者在满载时沿用线程返工，11:08:31.649 结束。第二项归档后，第三项于 11:08:32.267 启动，最终两个名额均已释放。

加入归档回执清理和独立对账后复验通过（115.19 秒）。设备指纹前缀 `c013bc96`，Room 前缀 `ebe612b0`。以下均为上海时间，标识已截短。回合区间包含输入核对和工具等待。

| 任务 | 准备操作 | Assignment | 回合 | 时间区间 | 准备后余量 |
| --- | --- | --- | --- | --- | --- |
| #3 | FFGUKGIS | 893be77c | 43TOQCFP | 11:13:24.648 – 11:14:06.675 | 1 |
| #4 | KKMSOJG4 | f565a512 | LUD3L4VW | 11:13:24.647 – 11:14:04.967 | 0 |
| #3 返工 | 沿用 | 893be77c | IAGYHM6E | 11:14:06.675 – 11:14:27.637 | 0 |
| #5 | CRQH5TJF | 52aeba3a | SF7ZIZLM | 11:14:28.494 – 11:15:06.136 | 0 |

11:13:59.953 和 11:14:00.009 在两个工具调用同时等待期间，分别核对线程摘要 `8633dab9`、`f41cb974` 及互不相交的进程集合。#4 归档操作 `CZKRRMMA` 释放一个名额后才准备 #5。#3、#5 分别归档后余量恢复为 2。

本次采用受控任务源、Lead 和 CLI 应答，真实执行包括独立 Worker、Codex 模型、线程恢复和工作区写入。没有运行 Linux 网关并发、真实 Scion 发布及独立合入验收或浏览器端到端测试。未改变 [W3b.2](collaboration-external-worker-w3b-2.zh.md) 的单实例证据范围。未实施 W3e，Mac 和 Linux 日常服务均未升级。
