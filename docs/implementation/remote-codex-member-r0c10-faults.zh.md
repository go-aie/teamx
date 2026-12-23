# R0c.10 · 最后名额与跨机故障复验

**[阶段结论](../REMOTE-CODEX-MEMBER-PLAN.zh.md#r0c10--长会话跨机与最终验收)。** R0c 和 R0 已结束，R1 待启动。

2026-12-22。基线 `821df79a` 加工作树中的远程成员变更。**成员单名额竞争、协作跨 Room 竞争和四组跨机故障复验通过。** 两类授权仍然分开，尚未证明成员和协作任务能在同一设备上安全混合调度。正式混合调度留给 R1。

## 补交退出回执的修复

同机真实设备在保存成功回执后被强杀。重连按原操作补交，Server 已持久化结果并恢复名额，测试控制器将首次成功响应替换成 503。原设备只发送一次，报告 `finish rejected`。这次失败发生在退出确认环节，消息已经发布。

[WorkerLink 连接器](../../internal/collaboration/workerlink/work.go)现在让正常退出和重连补交共用 finish 发送逻辑。读取一次原结果，在已有的 15 秒窗口内，每隔一秒重试可重试错误。即使心跳因 Server 已经结清而取消旧回合，仍能用相同事件 ID、操作、请求摘要及结果取得确认。授权失败停止重试，退出证据不足时仍不发送。该修复也适用于原有协作 Worker。未改变消息发布、活动和源码传输的重试规则。

[确定性测试](../../internal/collaboration/workerlink/work_test.go)在首次提交时取消回合并丢失响应，核对一次读取、两次内容一致的提交和一次确认。同机真实复测取得 503、200，耗时 37.84 秒，消息只发布一次。

## 名额竞争的证据边界

- [成员授权](../../internal/collaboration/workerlink/server/member_e2e_test.go)下，两个有效请求同时争一个空闲名额。同步只返回获胜操作和对应摘要，可用名额为 0。领取前取消获胜操作，名额恢复至 1，落败操作没有执行或完成记录。与成员撤权测试一起在 race 下重复 10 次通过。
- [协作 Room](../../internal/room/collaboration_remote_worker_test.go)沿现有管理锁和持久日志争最后一个名额。跨 Room 预留、未结清暂停、恢复竞争、释放后唤醒和多设备恢复定向 race 通过。[WorkerLink](../../internal/collaboration/workerlink/server/work_test.go)另覆盖领取后取消、等待工具退出、替换连接和重开后重复结清。
- 成员原型限定单代际和单名额。协作授权拒绝成员 Job，成员授权拒绝 Assignment。两项竞争测试不能替代第 3.3 节的混合竞争验收。R1 正式装配需让两类预留在同一管理边界内互斥，并验证落败成员不读页、不扣预算。

## 跨机实测

macOS arm64 设备，Codex 0.179.0，gpt-6.1-sol，low。Linux amd64 运行独立 Room 测试进程，以临时普通用户权限运行，使用独立目录、回环 HTTPS 和 SSH 转发。只传测试程序，不传设备密钥和模型登录。日常服务未变更。测试结束已核对并移除远端临时目录。

| 套件 | 故障与结果 | 用例秒数 |
| --- | --- | ---: |
| boundary | 首轮丢读页、确认和 finish 成功响应，第二轮丢发布成功响应。重传内容与原请求和回执一致。设备重启后追问正确，21 条分页只在末页发布，交付前取消未推进游标 | 108.87 |
| crash | 设备保存回执后、提交前强杀，原 Server 进程内重开授权和传输。补交首次返回 503，重试取得 200 | 44.10 |
| crash-server | 同一设备故障后，在原 Run 仍未结清时强杀整个 Room 测试进程。独立进程从磁盘重新打开 Store 和授权，补交同一回执取得 503、200。原操作完成，名额恢复至 1，持久 Room 快照摘要不变 | 52.78 |
| crash-revoked | 设备保存回执后被强杀，Server 撤权。独立检查进程锁定原设备目录，控制器通过 SSH 标准输入传送最小回执。重复导入两次并重开后原操作已结清，授权仍关闭，可用名额为 0 | 41.40 |

[逐页故障数据](remote-codex-member-r0c10-faults.csv)中，每列按顺序列出相应操作的 HTTP 状态。0 表示未取得响应，空白表示没有该操作或未采集。before 和 after 为同机修复前后，cross 为跨机。撤权后的核对仅使用可信测试控制器，未通过旧授权发起 finish，也未开放产品级导入。旧凭据被拒另有组件测试覆盖。

[进程重启夹具](../../internal/room/remote_codex_member_test.go)只通过私有管道保留测试目录位置、Room 和操作标识、预期快照摘要。接替进程没有原业务回调。退出证据来自重连设备，不能用快照摘要代替。实测范围为隔离 Room、WorkerLink 和真实设备，未部署完整日常 Server。以上为故障样本，不参与性能对照。

## 复验

Go 1.27.1，测试程序用 `go test -tags=e2e -c` 构建。Linux 交叉编译指定 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`。设备程序 SHA-256 为 `3458cd30a4cee6fabc443df77d4c63d48d11f8e82fdd8f9e36d02079d2ff177e`。前两组 Linux 测试程序为 `3ef2bb03f11ee0f28c4960087f82cd6806dba44d75e6c16ac358032ef8cd1126`，加入完整进程强杀夹具后的后两组为 `5b6758339824b8eac8f454e8f026cbae83c5f769edbfac0079d62190b4122aa9`。

沿用 [R0c.5 跨机准备](remote-codex-member-r0c5.zh.md)。以下命令会调用真实模型。远端入口应转发原测试参数和合成变量，支持同一测试程序启动子进程。

```sh
for suite in boundary crash crash-server crash-revoked
do
  TEAMX_R0C4_MODE=combined python3 scripts/remote-codex-member.py --suite "$suite" \
    --worker "$d/worker.test" --ssh "$SSH_HOST" --server "$REMOTE_ROOM" || break
done
```

Codex、WorkerLink、teamx-worker 普通及 e2e 标签测试，DSH 整包、架构、Room 的 Codex/Remote/Worker 定向回归，WorkerLink 与 teamx-worker 的 e2e race 和静态检查均通过。未运行全仓、网页和日常部署验收。

后续已完成[同后端交替对照](remote-codex-member-r0c10-performance.zh.md)。

## macOS 同次开机内的退出证明

2026-12-23，基线 `821df79a` 叠加工作树变更。Darwin 24.6.0 arm64，Python 3.14.3，真实 Codex 0.179.0，gpt-6.1-sol，单页组合路径。同机独立 Room 和单名额设备通过 WorkerLink 通信。**有完整退出证据的两项按中断结清，缺少证明的对照保留原操作。**

| 套件 | 强杀时点 | 最终游标 / 发布数 | 可用名额 | 用例耗时 |
| --- | --- | --- | --- | --- |
| crash-reap-proof | 确认后、工作放行前 | 1 / 0 | 0 → 1 | 22.66 秒 |
| crash-reap-publish | 发布后、工具结果返回前 | 1 / 1 | 0 → 1 | 27.21 秒 |
| crash-proof | 确认后，无独立观察者 | 1 / 0 | 0 | 25.48 秒 |

前两项均在设备被强杀后查到仍存活的独立会话子进程。发布用例另查到模型命令开始标记，尚无完成标记，重连后原消息 ID 和正文不变。存活探针是额外的三秒 sleep，不能据此推断模型命令的剩余时长。另做三轮独立进程实验，子进程在 0.5 秒后退出，更深一层的后代另建会话、关闭继承的标准流并在两秒后写标记，三轮收到结清通知时均已见到标记。

### 判定与边界

[隔离控制器](../../scripts/remote-codex-member.py)用 launchctl submit 临时启动独立观察者，校验 Unix 套接字对端 PID 后传递管道。启动设备前要求资源组里只有观察者。强杀前核对设备的组，强杀后核对独立会话子进程仍在同一组。根据 [XNU 的继承规则](https://github.com/apple-oss-distributions/xnu/blob/main/doc/observability/coalitions.md)，fork、exec 和 posix_spawn 保留资源组。观察者读取[内核的启动和退出计数](https://github.com/apple-oss-distributions/xnu/blob/main/osfmk/kern/coalition.c)，两者之差回到 1 才报告所有后代退出。观察者自身始终计入。没有按 PID 列表或普通父进程的 ECHILD 判断。

[重连设备](../../cmd/teamx-worker/member_e2e_test.go)在原设备锁内核对同一主机、同次开机、原操作、成员、请求和代际。只清理对应登录副本，保存 worker_turn_failed，保留原生未决记录。重复核对沿用已保存的结果。[Room 断言](../../internal/room/remote_codex_member_test.go)核对名额、游标、消息和失败结果。观察者失联、计数读取失败或等待超时均不能提供证明。

该验证依赖本机可信控制器和 Darwin 24 的私有接口。摘要只负责匹配。证据仅涵盖该独立资源组内的进程后代，不包括委托给其他系统服务的任务、多个并发名额或跨机传递。普通构建未启用该路径，未安装常驻服务。

## 预发布版拒绝与原版恢复

以下为移除版本限制前的基线。当前行为见[按能力验证新会话](#按能力验证新会话)。

在临时目录解包 npm 官方仓库的 `@openai/codex@0.181.0-alpha.3-darwin-arm64`，校验可执行文件签名及与原版相同的 OpenAI 开发者标识。未替换日常安装。两版均通过独立预检。[真实文件测试](../../builtin/agents/codex/member_recovery_e2e_test.go)分别写入合成消息，0.179.0 的证明被接受，0.181.0-alpha.3 的证明被拒绝。

[原会话恢复测试](../../internal/room/remote_codex_baseline_test.go)耗时 50.50 秒。分别在待确认、已确认未工作、已发布时尝试用预发布版重开同一代际，三次均在成员版本检查处拒绝。按原版本重开，继续核对原调用和正文。全程读页一次，含丢确认响应在内共三次确认，游标从 0 到 1，仅发布一次，已放行的工作拒绝重放。缺失、截断、压缩、回滚、版本变化及追加记录的拒绝检查通过。

本次只证明固定版本检查生效，未让预发布版改写旧线程。另缺隔离 Mac 的真实系统重启和可在模型服务端撤销的隔离账号。未重启日常主机或撤销日常登录。

### 复验

按 [R0c.6 构建步骤](remote-codex-member-r0c6.zh.md#复验步骤)生成测试程序。以下命令使用真实登录副本，部分用例调用模型。`NEXT` 指向已核验的预发布版原生程序绝对路径。

```sh
for suite in crash-reap-proof crash-reap-publish crash-proof
do
  python3 scripts/remote-codex-member.py --suite "$suite" \
    --worker "$d/worker.test" --server "$d/room.test" || break
done
TEAMX_R0C5_PROBE=1 TEAMX_CODEX_BINARY="$NEXT" go test -count=1 -tags=e2e \
  ./builtin/agents/codex -run '^TestMemberTrialFormat$' -v
TEAMX_R0C5_PROBE=1 TEAMX_R0C_NEXT_BINARY="$NEXT" go test -count=1 -tags=e2e \
  ./internal/room -run '^TestRemoteCodexTrialRecovery$' -v
```

Codex、WorkerLink、teamx-worker 和架构的 e2e 标签回归通过。TestReapedMemberReceipt 在 race 下三轮通过。Linux amd64 仅交叉编译设备测试程序。teamx-worker 的 go vet 通过，Room 的 go vet 报告其他测试文件中 7 处既有 Author 无字段名初始化，关闭 composites 后其余检查通过。未跑全仓或部署验收。

## 跨系统重启的分步验收

2026-12-23，**重启前通过，真实重启后待验。** [控制器](../../scripts/remote-codex-member.py)复用 [Room 进程重启测试](../../internal/room/remote_codex_member_test.go)。真实 Codex 0.179.0 发布一条消息后，在工具返回前强杀设备，再强杀 Room 测试进程。重新打开持久记录并连接原设备，发布和游标保持不变，原操作仍未结清，可用名额为 0，耗时 29.38 秒。首次在仓库内试跑时 thread/start 返回 -32603，未发布；换到仓库外的新目录后通过，未确认报错原因。

控制器在设备退出后删除测试登录副本。私有目录保留测试设备密钥、未完成回执、原生会话、授权和 Room 存储。不得上传或提交该目录。重启前后保持同一台 Mac、同一用户、同一设备身份和同一路径。按前文步骤构建测试程序，首次使用尚不存在的目录。

```sh
python3 scripts/remote-codex-member.py --suite crash-boot --boot-dir "$HOME/.teamx-r0c10-boot" \
  --worker "$d/worker.test" --server "$d/room.test"
```

本轮已完成上一步。下次系统自然重启后只执行下列命令。不要修改原始开机标识。恢复完成后检查测试设备的失败回执，确认名额由 0 恢复到 1，原消息和游标保持不变。

```sh
python3 scripts/remote-codex-member.py --suite resume-boot --boot-dir "$HOME/.teamx-r0c10-boot" \
  --worker "$d/worker.test" --server "$d/room.test"
```

在单独复制的现场验证两条分支。同次开机被[设备](../../cmd/teamx-worker/member_e2e_test.go)拒绝。另一份副本仅模拟上一轮开机，原操作按中断结清，首次 finish 响应丢失后原样重试，取得 503、200，名额恢复，Room 快照不变，耗时 6.11 秒。原有 crash-server 成功回执路径复测通过，耗时 27.17 秒。Worker、WorkerLink 和架构的 e2e 标签回归通过。

## 账号与验收边界

上述重启、历史和恢复验证沿用设备本人的 Codex 登录。成员各自使用隔离的工作目录和原生会话，不要求逐成员注册模型账号。Linux 托管进程的 SRT 隔离与远程设备的登录归属分别核验。多用户场景还需按用户和 Space 核对设备、授权与撤权范围。

只有验证模型服务端撤销生效时间的实验需要可单独撤销的授权，防止影响日常登录。删除本地副本、TeamX 撤权和模型服务拒绝分别记录。当前未对日常账号执行撤销。

## 按能力验证新会话

2026-12-23，macOS arm64，基线 `821df79a` 加工作树变更。**已移除新会话的固定版本限制，旧会话仍绑定创建时的安装。** [成员入口](../../builtin/agents/codex/factory.go)保留身份和安装检查。[接收路径](../../builtin/agents/codex/page.go)在首个真实页面调用注入和取消订阅，[原生历史读取](../../builtin/agents/codex/injection.go)核对本代际的线程与 CLI 版本、原调用、消息结构和完整正文。沿用原有权限、压缩、回滚、截断、完整性及防重放检查。没有新增模型回合或额外探测进程。

| 创建会话的 CLI | 尝试接管的 CLI | 真实文件核对 | Room 中断与恢复 |
| --- | --- | --- | --- |
| 0.178.0 | 0.179.0 | 重试通过 | 通过，43.18 秒 |
| 0.179.0 | 0.181.0-alpha.3 | 通过 | 通过，38.18 秒 |
| 0.181.0-alpha.3 | 0.179.0 | 通过 | 通过，45.55 秒 |

0.178.0 首次在计算可执行文件摘要时触发 10 秒超时，尚未读历史，原配置重试通过。未调整超时。预发布版沿用前述签名核验和隔离安装。表中耗时仅标识本次测试记录。

每个版本均独立新建会话，使用真实模型 gpt-6.1-sol。在待确认、已确认未工作、发布后三个时点，另一安装通过预检但均无法接管。恢复原安装后全程读页一次，计入确认响应丢失共确认三次，游标推进一次，发布一次，拒绝重放。各组均拒绝损坏的历史。升级后要沿用未结会话，须恢复原安装核对原操作。结清后可显式新建会话。未迁移旧线程，也不保证任意未来版本均可用。

预发布版另通过同机 WorkerLink 三轮真实对话，覆盖读页和发布响应丢失、设备进程重启及原线程续聊，耗时 56.57 秒。真实压缩后原行仍在，接收和审计均拒绝。Codex、Worker、WorkerLink 普通和 e2e 标签回归、DSH、架构、Codex 定向 race 及 Codex 和 Worker 的 e2e 静态检查通过。本轮未重跑跨机、全仓或日常部署验收。

复验时，按上表逐组将 `ORIGINAL`、`OTHER` 设为已核验的原生程序绝对路径。沿用前文构建步骤。

```sh
TEAMX_CODEX_BINARY="$ORIGINAL" TEAMX_R0C5_PROBE=1 go test -tags=e2e -count=1 \
  ./builtin/agents/codex -run '^TestMemberTrialFormat$' -v
TEAMX_CODEX_BINARY="$ORIGINAL" TEAMX_R0C_NEXT_BINARY="$OTHER" TEAMX_R0C5_PROBE=1 \
  "$d/room.test" -test.run '^TestRemoteCodexTrialRecovery$' -test.v
TEAMX_CODEX_BINARY="$NEXT" TEAMX_R0C4_MODE=combined python3 scripts/remote-codex-member.py \
  --suite dialogue --server "$d/room.test" --worker "$d/worker.test"
TEAMX_CODEX_BINARY="$NEXT" TEAMX_R0C5_PROBE=1 go test -tags=e2e -count=1 \
  ./builtin/agents/codex -run '^TestMemberTrialCompaction$' -v
```
