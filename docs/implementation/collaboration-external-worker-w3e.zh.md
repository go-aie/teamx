# W3e 多设备自动分配

2026-12-17。已实现多设备启动、分配、恢复和展示。**双机严格验收通过。** 本次验收组合为个人服务、同一授权仓库、macOS amd64 和 arm64、Codex 0.178.0、gpt-6.1-sol、DSH Lead 和 `lead_review`。操作入口见 [Scion 指南](../scion.zh.md)。

## 授权与派发

- 同一个 HTTPS 监听器按设备密钥指纹路由，各设备分别校验授权、会话、操作和回执。首台设备保留原授权文件，其余按指纹分开保存。调整列表顺序不会续期或覆盖已有授权。私有 Space 目录下的 `worker-revoke` 适用于全部设备，`worker-revoke-完整指纹` 只针对对应设备。服务启动和该设备发起请求时检查标记。
- 启动时只接受原卡片中的设备，保存确认后的 ID 和运行账号、主机。只对新 Assignment 选择设备。管理器持锁读取各 Room 的成员日志，按已占用数与上限的比例排序，平局按设备 ID 升序。在同一临界区持久化准备操作和设备。连接余量用于准入，成员日志决定占用。
- 执行、返工、恢复和回执清理沿用 Assignment 绑定。设备不可用时保留原责任，未选设备不会自动加入。原单设备卡片和 Room 保持可读。回退前暂停新派发，按原设备逐项结清。

## 验证范围

受控测试在同一 HTTPS 入口连接三台模拟设备。启动确认只选两台，按相反顺序提交设备。第一项按指纹顺序分配。重开授权文件时调整顺序，只重连第二台和未选设备。第一项保留原名额和回执，第二项仍可准备。重连第一台并撤销第二台授权后，未选设备即使有余量也不能接单。重复准备、重复归档及最后零占用均有断言。独立的固定数据测试覆盖不同比例、平局和满载。

```sh
go test -race ./internal/room -run '^Test(Remote|CodexStartupAdmission|Collaboration(DispatchOverlapAndSuccessor|AcceptanceTechnical|MergeModeStartup|Startup))'
go test -race ./internal/collaboration/workerlink/... ./cmd/teamx-worker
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

本轮由夹具控制任务源、Lead 和工具应答，驱动成员准备与归档，按已保存绑定执行真实 Codex 回合。

## 两台 Mac 与隔离 Linux 服务

两台 Mac 使用 [W3c 已验证的 Worker 包](collaboration-external-worker-w3c.zh.md)。Intel Mac 上限 1，Apple Silicon 上限 2，另在后者开一条已授权、预检通过但未勾选的对照连接。浏览器从卡片选择两台设备，Room 上限 2。验收驱动使用 `TEAMX_W3E=1`，在 Beta 提问后让网关只对其设备返回 503，直到另一台领取 Gamma。设备占用按未归档 Assignment 统计，回合重叠按网关收到领取和完成请求的时间计算。

首轮两台设备重叠约 40 秒。Apple Silicon 离线时，Intel Mac 在原 Review 完成 Alpha 返工并接到 Gamma。重连后，浏览器暂停协作、答复 Beta 并继续。Beta 恢复时，全局继续操作仍在等待其他回执，工作区检查返回忙，答复页停在 `input_page_pending`，没有发起第二次远程操作。终止时 Beta 未完成业务结清。已撤销连接并关闭该轮隔离服务和数据库，该轮失败。

修复后，全局继续尚未完成时，工作区检查会核对原 Assignment 对应的继续回执。无匹配回执、已取消、暂停或停止的任务仍受阻。新派发仍要等全局继续完成。定向回归通过。

```sh
go test -race -tags=integration ./internal/room -run '^TestCollaborationManagedWorker(GlobalContinue|TechnicalPage)$' -count=1
```

第二轮使用修复后的 Linux amd64 standard 归档（SHA-256 `25511db70ba0ee8834cd6d4e22ed8ee4709f8d79a8fe30346ef42dd9fd927f08`），已通过完整冒烟。两台设备重叠 64.356 秒。Intel 离线时 Apple Silicon 领取 Gamma。重连后 Intel 在原线程确认 Beta 答复，约 30 秒后回报回合失败。这段时间同步正常，未上传、未提交，设备端原因未确认。操作已结束，输入页已确认。人工通过原任务继续接口恢复后，旧回合仍阻塞，按 Work ID 和修订号停止该次已失败的处理。原线程随后读取 Lead 已发送的定向消息，完成交付。

第二轮四项各合入一次，独立克隆版本 `c18ae58e7d55` 后 4 项测试通过，重启后回执一致，四项归档且占用归零。已记录人工恢复，严格自主验收按预期失败。第三轮 Intel 设备预检失败，未派工，三条连接均已退出。

第四轮 Lead 完成独立检查后，直接请求返工，仅提供 `delivery_id`、`kind` 和 `summary`。服务拒绝且没有写入，通用冲突错误未说明如何补齐验收依据，Lead 停下。人工提前解除断线时，驱动误访问尚未分配的 Gamma。此轮失败，已核对任务和连接结清。现在服务端在原拒绝点返回 `technical_basis_required` 和 `not_applied`，按合入模式说明合法依据。驱动在重连时先断言另一台已于离线期间领取 Gamma。

Intel 上两次本地 `doctor` 出现 `unexpected EOF` 和 `context deadline exceeded`。后续沿用 W3c 原包和分阶段预检时限，通过后才配对。没有证据把这些超时归因于待机。

### 第五轮通过

使用 `061cef7f09b2` 加本轮冻结的工作树和上述修复，Linux amd64 standard 归档 SHA-256 为 `1d0c6083a182262cda032f3e7ffbeb09c84f63363c7e5ae318d3b39b9db791dd`，完整冒烟和摘要校验通过。两台 Mac 沿用 W3c 归档。浏览器执行计划内的人类答复、审批与最终授权，未人工干预恢复。`TestCodeWorkflowArchiveRealHub` 通过，耗时 1001.75 秒。

上海时间 18:22:08 观察到两台设备同时执行，网关测得重叠 33.936 秒。18:22:51 切断 Apple Silicon 的连接，18:23:11 Room 显示离线，Beta 仍占一个名额。18:27:54 Alpha 归档后，Intel 才接到 Gamma。18:28:09 确认 Gamma 正在执行，18:28:11 观察到原设备恢复。浏览器暂停、答复并继续后，Beta 在原线程交付。下表标识均为前缀。

| 任务 | 设备 | Assignment | 准备操作 | 作者提交 | Review | 合入版本 |
| --- | --- | --- | --- | --- | --- | --- |
| #2 | Intel | ddb8a2ae1d | 53461dd690 | c184582e2394 | #1 | 独立检查失败 |
| #2 | Intel | ddb8a2ae1d | 53461dd690 | c16a6e005528 | #1 | c1ba6a0b2b29 |
| #3 | Apple Silicon | ae55668cf1 | 79f32f44c5 | c1c6ca441bfa | #3 | c1364083287e |
| #4 | Intel | c2df83ea8c | 5180c66f0b | c19da5bf13a3 | #2 | c1509b78e905 |
| #5 | Intel | 8b138cccf8 | f5f05fefe9 | c19b921fbc74 | #4 | c168b5d062e9 |

Lead 首次返工误用自动任务参数，按已有 `automatic_delivery_not_allowed` 提示自行纠正，保存独立失败结论后请求返工。第四轮新增的缺项诊断由 `TestCodeAutomaticCannotReplaceStrictOrFinalChecks` 覆盖。

- 六个回合各有一次领取、取源码、输入确认和完成。四项任务各自保持一个线程，五次上传对应五份受管提交和发布。未勾选连接没有任务或源码请求，Room 同时占用最多两个名额。
- 四次独立账号审批，四个合入请求各写入一次。集成依据覆盖三个实际合入版本。模拟最终授权响应丢失后沿用原授权。独立克隆 `main` 核对版本 `c168b5d062e9655ead43f9d6c64196be2040530704d799a5571919f237868bc5a8`，三个模块测试和集成测试均通过。
- 服务重启后原交付、合入和授权回执一致，四项全部归档，设备占用为零。三条连接均已退出，已撤销授权，隔离服务正常退出并恢复原网关配置。Mac 和 Linux 日常服务均未升级。

本轮证明上述个人服务组合可行。多用户设备隔离仍按 W3f 单独验收。网关断线由按设备注入的 503 实现，未验证整机休眠。
