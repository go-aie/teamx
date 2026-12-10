# Scion 执行 R1a.1：正式成员工具与命令结清

日期：2026-12-10。对应[多用户仓库执行方案 R1a.1](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md#r1a1正式工具读取与完整结清)。**R1a.1 通过；R1a.2 尚未开始。** 本单元接入已准入成员工具，以及该调用内部的 version／whoami；账号查询、通知、WithPrepared 和服务私有 CLI 留在 R1a.2。Workspace、Git 和 Linux 协作门禁保持。

## 实现边界

| 接缝 | 本次变化 |
| --- | --- |
| [Process](../../internal/platform/tool/process.go) | 只在 `Definition.Execute` 显式存在时使用命令后端；未选择时继续原 native 分支。核验的临时材料也使用 Space 私有根 |
| [Scion ProcessAdapter](../../internal/app/builtinplatforms/scion/process.go) | restricted 调用缺少执行能力或临时根时拒绝；将所选后端传给本次业务及 Prepare 内部核验；程序选择和检查次数保持 |
| [Space 装配](../../internal/room/space_runtime.go) | 在 retained Agent factory 选择之前，从当前可信服务 release 绑定 User／Space／临时根／helper；旧 DSH／Agent CLI 不覆盖命令能力 |
| [命令合同与监督](../../internal/execution/command/) | 仅依赖标准库，接收具体命令和资源；原生退出、signal、监督故障与结清事实分开，原 Call 继续拥有准入与凭据寿命 |
| [SRT 命令适配](../../internal/agent/srt/command.go) | 复用固定依赖核验、基础策略、物理路径、挂载及硬链接检查；使用独立 command supervisor，DSH supervisor、恢复摘要和版本缓存保持 |
| [tools HTTP](../../internal/room/tools_http.go) | 保留 stdin 与 NDJSON 协议；返回前同时等待上传 copier，取消时仍沿原读写 deadline 解除 HTTP 阻塞 |

没有建立个人 native Runner、公共 SDK、执行数据库、调度器、凭据缓存或新的业务 owner。`ManagedProgram` 不选择后端。账号／通知的 `connectionEnvironment()` 没有注入这项仅用于已准入普通工具的能力。

## 可信退出与完整结清

宿主使用当前 TeamX 二进制的私有 re-exec 模式，独占 subreaper。它先安装取消处理并回报 ready，再启动 Node／SRT；取消时先 TERM，必要时 KILL，之后递归清理并等待内核返回 `ECHILD`，确认本次代理及逃逸进程组的后代已被回收。不会改变服务器的全局 wait 语义，也不会回收另一条 Call 的子进程。

沙箱内的可信 helper 直接 wait 实际所选的程序（wrapper 或 native 程序），取得 `WaitStatus`，区分普通退出 143 与真正 SIGTERM；wrapper 内部对子 CLI 的既有返回规则保持。helper 设置 non-dumpable，并对控制 FD 设置 close-on-exec；业务仅继承 stdin／stdout／stderr。每次调用的随机认证键经管道消费，业务启动前已经读完并关闭；原生状态带 HMAC，外层校验后才接受。即使 SRT 的 relay 或 shell 留有额外 FD 副本，也不能据此伪造成功回报。宿主控制文件使用已 unlink 的文件，控制信息不进入业务 stdout／stderr。

宿主 reaper 回报已结清之后，原调用还等待父进程侧的 I/O copier；此后才删除临时凭据、Finish Call 并释放容量。输出写失败会触发取消；流式输入使用文件描述符，有限内存输入先物化，避免未消费 stdin 使 exec 的复制协程悬挂。

隔离／监督故障返回固定、脱敏诊断及工具退出 125，Prepare 将其保留为 `isolation_failed`／`ErrIsolation`，不会解释成账号权限退出 5。业务原生非零退出保持；signal／原调用取消沿原工具协议返回 130。内部 `Result` 保留更准确的状态，不改 NDJSON schema。

若宿主 reaper 被异常杀死或其结清回报缺失，当前调用保持挂起，继续持有凭据与 Call，不能凭清理超时提前释放。这是保守失败状态，未引入自动重放或重启恢复；Workspace 的持久准备身份与恢复仍属 R2。

## 资源与网络

R1a.1 只接收绑定 Space 临时根下的本次私有目录，拒绝根目录本身、其他 Space、共享临时根和工作副本。路径须物理一致、目录 0700，拒绝预存符号链接、硬链接、非普通资源、挂载别名和超过 100,000 项的扫描。业务与 whoami 使用同一份宿主固定的凭据快照，原 profile、claim 和 Space 数据根不授权。

程序及 helper 须在当前受保护 release 的只读范围内。每次网络授权为部署批准的精确 origin 与所选账号 origin 的交集；不使用模型端点的 loopback 别名重写。命令清除继承的代理覆盖、NO_PROXY／ALL_PROXY、SCION_PROXY／SCION_TOKEN、管理员与模型环境，使用 SRT 最终生成的大小写 HTTP(S) 代理，保持 daemon 禁用和 TLS 校验。

scn 的额外 CA 输入是 `SCION_TLS_CA_FILE`，不能用通用 `SSL_CERT_FILE` 替代。部署可为该隔离工具路径提供 `TEAMX_SCION_TLS_CA_FILE`；CA 必须已在受保护只读授权内。Scion adapter 显式标记隔离调用后，wrapper 才传递这项 CA，凭据为空的版本探测不传递。个人 native 默认环境和 wrapper 自检保持。该选项只覆盖本单元，不代表登录／检测或 R1a.2 消费者已经接通。

## 验证入口与证据

实际证据保留在忽略的 `.local/scion-execution-r1a1-20261210/`。Linux 验证使用独立目录、普通 UID、空 capabilities、no-new-privileges、nice 15，以及有外层超时的独立临时 unit。只使用合成 PAT／subject、临时 TLS 证书和 gRPC fixture；没有真实平台写入或 claim。

- [Linux 命令合同](../../internal/agent/srt/command_linux_real_test.go)：设置 `TEAMX_COMMAND_TEST_CONFIG`、`TEAMX_COMMAND_TEST_HELPER`、`TEAMX_COMMAND_TEST_WORKLOAD`，运行 `TestCommandSRTContract`。覆盖原生退出 0／1／5／127／143、signal、二进制 I/O、未消费输入、取消、断流、脱离进程组后代、环境／proc／FD／socket 拒绝及并发双 Space；另用受控故障验证伪造回报拒绝和 Node supervisor SIGKILL 后的回收。
- [正式成员工具读取](../../internal/room/scion_command_linux_real_test.go)：在上述配置外提供 `TEAMX_COMMAND_TEST_SCION_BIN`、`TEAMX_COMMAND_TEST_CERT`、`TEAMX_COMMAND_TEST_KEY`，运行 integration 标签的 `TestScionCommandFormalToolRead`。通过真实 TeamX CLI、成员身份、HTTP／NDJSON、原 Call、Scion adapter、SRT、真实 wrapper 和锁定 scn，读取合成仓库列表；工具内部三个命令分别核对为 version、whoami、repo ls。fixture 的私有 CA 通过受控 operator bootstrap 取得原生身份事实；正式工具执行使用产品的隔离 CA 接缝。
- [Call 与凭据寿命](../../internal/room/scion_command_test.go)：缺失后端拒绝；取消后直到后端确认结清才删除快照和 Finish。旧跨 Space 组件测试显式注入合成后端，不将其当作 SRT 证据。
- [描述符工具](../../scripts/scion_execution_probe/command_config/main.go)：只为已提取、受保护的现有 release 与当前 helper 生成测试描述符；不安装或修改服务。CA 使用带 fixture 主机名 SAN 的临时证书，TLS 校验始终开启。

固定组合沿用 R0 的 Linux amd64 standard、scn 0.1.33、Node 26.13.1、SRT 0.0.83；scn／Node／SRT 来自已核对的旧归档，TeamX helper 与增加隔离 CA 接缝的 wrapper 从本轮冻结源码构建。源码快照、后续本单元文件覆盖及二进制分别记录摘要，不把旧归档称为当前全应用部署。原 DSH supervisor 和 SRT npm 锁未修改。

实际构建输入保存在 `source-final.tar.gz`，SHA-256 为 `317906951701793509a6d60e05ad777097b0022af1621a081ed5bd46b23c0a1f`。helper 为 `b3a1d09e246db0b7f408891f288057053dca69bb2ad346610942b98dd0c98682`，wrapper 为 `fc38b688c072c7009ab70c05d6f9a2b099cd0b60bb4c1e59641991e85e782c41`；本单元生产源码及正式验收入口与本机最终文件逐项摘要一致，详情为 `expected-final.json`／`remote-final.json`。

本轮未减少检查、增加缓存或改变个人版性能路径；正式预算与全部消费者仍由 R1a.2／R1b 完成。跨阶段的重启、Workspace 事务恢复、完整开发与协作维护不属于本记录。

## 结果与保留边界

最终正式读取为 `formal-04.log`，通过，包含 fixture／账号准备的整项测试耗时 4.70 秒；命令合同为 `contract-06.log`，16 个子项全部通过，合计 10.15 秒。后者包含显式故障夹具：确认伪造数据确已写入私有回报管道后，生产校验器仍拒绝它；不是将 import 或启动失败当作认证拒绝通过。上述时间不作为 R1b 的真实远端预算结论。

相关 7 包 integration、成员程序选择／跨 Space 回归、CLI duplex／取消／未消费 stdin／原生命周期回归、定向 race、生产文件 vet 和架构边界检查通过。Node 语法与 diff 检查通过。全量 Room 测试未宣称通过：已有 `TestScionRepositorySelectionReadableWithoutAdminAndPermissionFailure/true` 在本轮与独立 HEAD 基线均返回 500 而非预期 403；默认 vet 也有基线既存的 Scion 测试非具名结构体字面量告警，分别保留在本地基线日志。本轮没有修改这些无关用例来取得通过。

初次 unit 因测试目录祖先不可遍历而未启动；只移动本次新建目录，没有改变既有私有目录权限。早期正式读取还保留了 TLS 输入被过滤、普通域名解析到 loopback 被 SRT 拒绝的失败记录。最终 fixture 只监听 `::1`，使用本机实际解析的显式 `r1a1.localhost` origin、同名证书与凭据键；没有改 DNS／hosts、增加 loopback IP 放行或修改 SRT 地址防护。裸 localhost 的 scn 代理自动旁路仍由隔离拒绝，未承诺透明改写。

收尾时本次进程与 fixture 均无残留；已取回源码及回执、校验归档摘要，再删除临时私钥和整个独立 Linux 目录。既有服务始终 active，MainPID、启动时间、可执行路径、unit 摘要与执行前一致，NRestarts=0；没有安装、升级、重启服务或修改已有 Space 数据。证据为 `cleanup.json`／`final-evidence.json`，不据这些进程事实推断请求延迟没有变化。
