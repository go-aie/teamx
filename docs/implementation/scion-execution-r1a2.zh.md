# Scion 执行 R1a.2：共用消费者与内部核验

日期：2026-12-10。对应[多用户仓库执行方案 R1a.2](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md#r1a2共用消费者与内部核验)。**R1a.2 通过，结合 R1a.1 完成 R1a。** 下一单元为 R1b 的预算复核；本记录不开放 Workspace、Git 或 Linux 协作，不升级现有服务。

## 实现与消费者盘点

[Space 执行环境](../../internal/room/platform_connection_runtime.go)显式携带 `RequireIsolation`、`CommandExecution` 和私有临时根；[Scion 程序装配](../../internal/app/builtinplatforms/scion/connections.go)选择受信程序后，统一通过[命令绑定](../../internal/app/builtinplatforms/scion/command.go)接入所选后端。缺少后端或私有根即拒绝；`ManagedProgram` 本身不选择隔离。个人版未选择隔离时保留原 native 分支、程序选择与检查次数。

| 消费者 | 后端与保留责任 |
| --- | --- |
| 正式成员工具及 help | 复用同一命令绑定，原成员准入、参数范围、ManagedArguments 和 NDJSON 协议保持 |
| 账号查询、仓库候选／Selection | `accountQueryExecute` 传递同一执行环境；每次 version、whoami 和业务 CLI 都进入 SRT，原账号与版本复核保持 |
| 通知查询、仓库验证 | `executeNotificationAccount` 使用同一装配；原订阅、目标、取消、注销及换号规则保持，不创建模型工具授权 |
| `WithPrepared` | `accountQueryPrepared` 将同一后端传入 Prepare；version／whoami 进入 SRT；Go REST 仍走原固定 origin、有限 API 和 HTTP owner |
| 连接身份复核 | `VerifyIdentity` 使用同一执行环境；[VerifyProfile](../../internal/platform/scion/profile.go)的快照改在所选 Space 临时根下生成，原 profile 仅由宿主读取 |
| 服务私有 claim／heartbeat／complete／release／submit／resume／release-submission | 原 `collaborationTaskBinding` → `SelectionAccess.Execute` → AccountProcess，复用本次接通的后端；私有 claim、fencing 和未知写入结果语义保持 |
| 服务私有版本／交付核验 | rev-parse、branch ls、Review show 沿上述 AccountProcess，不需要工作副本 |
| 服务私有事实、分页、Inspect 与 fenced close REST | 原 `WithPrepared` → Go HTTP；不替换为 CLI，不向模型开放这些接口 |
| 操作者 login／discover | 明确保留原参数固定、专用 PAT 接口的 native 路径；注销本身只在结清后删除宿主管理的 profile，不启动 Scion 进程 |
| Workspace 与协作运行 | Workspace 的 Execute、准备记录与恢复留给 R2；真实 Linux worker／协作闭环留给 R4，原门禁继续拒绝 |

没有增加凭据缓存、全局执行锁、原生 Runner、维护服务或新的业务 owner。账号／通知／服务私有消费者仍由原 Call 持有责任，命令执行返回前沿 R1a.1 合同等待进程、代理与 I/O 结清；`WithPrepared` 则在 HTTP 回调实际返回之后才删除凭据。未调整 8 秒身份核验、15 秒 TaskQuery 或 45 秒协作账号 Call 预算。

## 验证

证据保存在忽略目录 `.local/scion-execution-r1a2-20261210/`。Linux 使用独立目录和临时 unit、普通 UID、空 capabilities、no-new-privileges、nice 15 与外层超时；只有合成 PAT／subject、TLS 与 gRPC 夹具，未访问真实账号或执行真实 claim。

- [Linux 正式路径](../../internal/room/scion_command_linux_real_test.go)扩展原 `TestScionCommandFormalToolRead`：真实 TeamX CLI → HTTP／NDJSON → wrapper／scn／SRT 的读取通过；新增正式账号 HTTP 查询、受控通知、服务私有 REST 准备和身份复核均通过。共核对 15 条命令：工具／账号／通知各三条，两个 REST 请求各两条内部核验，身份复核两条；全部 version／whoami 使用同一后端，REST 没有变为 CLI。最终 `linux-consumers-05.log` 整项 16.68 秒，四个新增子项分别为 1.85／1.82／2.23／1.00 秒。这是合成消费者证据，不替代 R1b 真实调用预算结论。
- [服务私有消费者](../../internal/room/scion_command_consumers_test.go)：通过真实任务适配、私有 claim 存储、账号 Call 和显式合成后端，验证 claim、heartbeat、五种 CLI transition、版本及四条交付核验。12 条业务命令各有一次同后端 version／whoami。阻塞版本查询期间，独立续租仍能完成；不构造 Linux worker 或绕过产品协作门禁。
- [HTTP 结清](../../internal/room/platform_account_prepared_test.go)：native 与隔离消费者均覆盖取消后 transport 仍未返回的窗口；Call 与 0600 凭据持续保留，实际返回后才释放，不提交取消后的事实。
- [通知生命周期](../../internal/room/platform_notification_scion_integration_test.go)：新增隔离路径的取消、暂停、注销、换 profile，以及相同账号恢复／subject 改变回归。原订阅绑定与凭据清理规则保持。
- [Selection CLI](../../internal/room/platform_selection_scion_integration_test.go)：隔离后端下正式 start／update／submit 与候选查询通过。[选择合同](../../internal/app/builtinplatforms/scion/command_test.go)另覆盖未显式选择时仍 native、缺私有根／缺后端拒绝。
- 定向消费者及结清 race 通过；8 包 integration（architecture、platforms、Scion app、Scion platform、tool、SRT、wrapper）通过；相关 Room 回归、程序选择、双 Space、受限部署门禁与生产接缝 vet 通过。命令监督、signal、后代／代理和双 Space 基础隔离复用 R1a.1，不把合成后端当成 SRT 证据。

本轮实际源码包含当前受管描述符格式 2 的检查，因此[探针描述符工具](../../scripts/scion_execution_probe/command_config/main.go)改用现有 `InstalledConfig`，helper 与 CA 放在独立候选 release 的受保护 bin 内，保留固定程序及宿主库闭包核验。没有修改生产 SRT descriptor、DSH supervisor 或恢复兼容规则。早期失败保留：测试证书被生成为 CA 证书、旧探针格式被拒绝，以及上传期间误启动导致的 `Text file busy`；最终证书为具有正确 SAN 的服务端证书，TLS 校验始终开启。

Room 全量测试不声明通过：原 R1a.1 已确认的 `TestScionRepositorySelectionReadableWithoutAdminAndPermissionFailure/true` 问题继续保留；扩大回归另发现 `TestScionAccountQueryWithoutSelectionOrNotifications` 在 Catalog 构造时报 `unsupported member example action "notifications"`，将本轮生产／测试改动替换回 R1a.1 的 overlay 基线仍可复现。排除这两个已定位的无关用例后，相关 Room 回归通过；没有修改这些用例或 guidance 取得通过。

## 可追溯输入与停止点

固定组合为 Linux amd64、scn 0.1.33、Node 26.13.1、SRT 0.0.83。依赖取自已核对归档，helper、wrapper、测试二进制和描述符工具来自本轮源码。最终源码归档 `source-final.tar.gz` 的 SHA-256 为 `07af9fd1d613405ddafebc7bdbd11ebfc72c7c27708f4fd8e2cb1f55750d78a0`；helper 为 `e88934bc3276ddc83d25c3b83413a46537183c283809eef351318837feecc744`，正式测试二进制为 `4ed1ae495eea625fe9460710d6aec3a2df9f7c926c1c57fd99170718aff9b733`。本机清单与 Linux 源码／实际执行产物逐项核对，见 `expected-final.json`、`source-final-files.json` 和 `remote-final.json`。

收尾核对既有服务 active、MainPID／启动时间／可执行路径／unit 摘要保持，NRestarts=0；本次进程无残留。取回回执后删除本次私钥、合成凭据和整个独立 Linux 目录；没有安装、升级、重启原服务或修改已有 Space 数据。这些事实不代表已验证日常请求延迟或采用了当前候选。

R1a 到此完成。缓存、减少检查或扩大并发均未实施；R1b 再测量已接通消费者的预算。Workspace 准备身份、普通 Room 开发、真实 Linux 协作、发行与现场升级仍分别属于后续阶段。
