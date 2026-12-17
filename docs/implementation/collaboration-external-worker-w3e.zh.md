# W3e 多设备自动分配

2026-12-17。已实现多设备启动、分配、恢复和展示。**双机验收仍待完成。** 当前支持的执行组合仍为个人服务、同一授权仓库、macOS arm64、Codex 0.178.0、gpt-6.1-sol、DSH Lead 和 `lead_review`。操作入口见 [Scion 指南](../scion.zh.md)。

## 授权与派发

- 同一个 HTTPS 监听器按设备密钥指纹路由，各设备分别校验授权、会话、操作和回执。首台设备保留原授权文件，其余按指纹分开保存。调整列表顺序不会续期或覆盖已有授权。私有 Space 目录下的 `worker-revoke` 适用于全部设备，`worker-revoke-完整指纹` 只针对对应设备。服务启动和该设备发起请求时检查标记。
- 启动时只接受原卡片中的设备，保存确认后的 ID 和运行账号、主机。只对新 Assignment 选择设备。管理器持锁读取各 Room 的成员日志，按已占用数与上限的比例排序，平局按设备 ID 升序。在同一临界区持久化准备操作和设备。连接余量用于准入，成员日志决定占用。
- 执行、返工、恢复和回执清理沿用 Assignment 绑定。设备不可用时保留原责任，未选设备不会自动加入。原单设备卡片和 Room 保持可读。回退前暂停新派发，按原设备逐项结清。

## 验证范围

受控测试在同一 HTTPS 入口连接三台模拟设备。启动确认只选两台，按相反顺序提交设备。第一项按指纹顺序分配。重开授权文件时调整顺序，只重连第二台和未选设备。第一项保留原名额和回执，第二项仍可准备。重连第一台并撤销第二台授权后，未选设备即使有余量也不能接单。重复准备、重复归档及最后零占用均有断言。独立的固定数据测试覆盖不同比例、平局和满载。

```sh
go test -race ./internal/room -run '^Test(Remote|CodexStartupAdmission|Collaboration(DispatchOverlapAndSuccessor|AcceptanceTechnical|MergeModeStartup|Startup))'
go test -race ./internal/workerlink/... ./cmd/teamx-worker
go test ./internal/architecture ./internal/app/collaboration
node --test internal/web/tests/web_collaboration*test.mjs
```

Chromium 在 1280、390 和 320 像素宽度加载实际卡片和样式，使用受控数据和请求，勾选两台设备并提交，核对第三台离线不可选、请求只含选中 ID、长主机名不撑宽选项。未连接真实协作服务。

## 同机两个独立 Worker 进程

使用 [W3d](collaboration-external-worker-w3d.zh.md) 的原生夹具。先在环境中设置 `TEAMX_CODEX_BINARY`、`TEAMX_CODEX_AUTH` 的绝对路径。只向模型发送隔离任务。

```sh
export TEAMX_W3E_WORKER="$(mktemp -d)/teamx-worker"
go build -o "$TEAMX_W3E_WORKER" ./cmd/teamx-worker
go test -tags=e2e -count=1 ./internal/room -run '^TestRemoteMultiDeviceCodex$' -v -timeout 8m
```

实测 138.95 秒。上海时间，Room 前缀 `b25071fb`，Room 上限 2，两条独立回环 HTTPS 连接使用不同设备目录。表内标识已截短，占用顺序为两台设备各自的已用数／上限。

| 任务 | 设备 | 准备操作 | Assignment | 回合 | 时间区间 | 占用 |
| --- | --- | --- | --- | --- | --- | --- |
| #3 | 0d126113 | JWAFUCO2 | 3aea5499 | VAKNABJW | 11:27:09.597 – 11:27:49.097 | 1/1、0/2 |
| #4 | 89304118 | NCDB2OWI | b9a48970 | SVOLFRN3 | 11:27:09.597 – 11:27:50.534 | 1/1、1/2 |
| #3 返工 | 0d126113 | 沿用 | 3aea5499 | YOHHWFGF | 11:27:50.535 – 11:28:13.989 | 1/1、1/2 |
| #5 | 89304118 | PLKUVMCH | 0f97e9d9 | 27CC3V3S | 11:28:14.553 – 11:28:51.081 | 1/1、1/2 |

两个回合重叠约 39.5 秒，包含输入确认和工具等待。11:27:44 在两个工具回调同时等待时确认不同进程、工作区、登录文件和线程。Room 满载期间第三项被拒。#4 归档操作 `XV76V3I3` 后才准备 #5，最后两次归档后占用归零。

本轮由夹具控制任务源、Lead 和工具应答，驱动成员准备与归档，按已保存绑定执行真实 Codex 回合。尚需按[计划第 7.2 节](../COLLABORATION-EXTERNAL-WORKER-PLAN.zh.md)在两台实际设备上从卡片启动，核对断线续派、重连无重复认领、准确版本、独立验收和整链路结清。Intel Mac 仍需 W3c 原生准入与隔离验证。Mac、Linux 日常服务均未升级。
