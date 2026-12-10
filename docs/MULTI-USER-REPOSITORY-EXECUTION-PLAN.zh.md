# Linux 多用户 Scion SRT 隔离接入方案

日期：2026-11-29；收敛更新：2026-12-09；R0 至 R4.1 验证更新：2026-12-10。状态：**R0 当前 Linux 组合复验通过，旧失败记录保留；R1 通过；R2.1 与 R2.2 的候选范围通过，R2 完成；R3 首批冻结组合通过；R4.1 单 worker 候选通过，R4.2 第二轮续验已停止，修复真实集成、并发准入及相关合并检查问题，尚未达到出口**。

评估基线为 HEAD `6e099a55c63c37b0e7ab086f009836bf3bf5232c` 加当前工作区，并对照[协作方案](SCION-MULTI-AGENT-COLLABORATION-PLAN.zh.md)与[C5 记录](implementation/scion-collaboration-c5.zh.md)。R0 的实际源码与依赖摘要、结果及边界见[2026-12-10 复验记录](implementation/scion-execution-r0-20261210.zh.md)；[R1a.1 记录](implementation/scion-execution-r1a1.zh.md)覆盖正式成员工具接缝；[R1a.2 记录](implementation/scion-execution-r1a2.zh.md)覆盖账号、通知、WithPrepared 与服务私有消费者；[R2.1 记录](implementation/scion-execution-r21.zh.md)覆盖候选 Workspace、准备记录与基本恢复，各次实施以其冻结源码摘要为准。

**主线：R0 新组合复验 → R1a 正式隔离调用 → R1b Linux 调用预算复核与必要优化 → R2 普通 Room 开发闭环 → R3 首批组合验收 → R4 Linux 协作增量接入。** 保留六个里程碑，R1a／R2／R4 各分两个实施单元，共九个单元。R1b 不强制交付缓存或减少核验次数，达标可以不改代码。R2 只在隔离候选中验证，R3 是普通 Room 首批支持出口，R4 单独开放协作。

[R2.2 记录](implementation/scion-execution-r22.zh.md)补充普通 Room、真实开发／Review 与浏览器证据，以及未恢复的旧候选、固定产物和服务收尾边界。

## 1. 目标与版本差异

本方案只补 Linux 多用户部署下 Scion 外部进程的文件／网络隔离、执行结果和结清适配。SRT 负责子进程及其后代的访问边界；平台模块继续解释账号、凭据、参数和目标；原 Call、Workspace、协作 Runner 继续拥有业务责任。

### 1.1 个人版与多用户版的约定

| 范围 | 个人部署 | Linux 多用户部署 |
| --- | --- | --- |
| 程序选择 | 保留现有受管 wrapper／原生／自定义程序选择规则 | 沿原可信服务程序选择，增加 SRT 执行；不受 Agent PATH 或仓库影响 |
| 执行路径 | 保留原 `tool.Process` 和 preparation 的 native 路径，不要求迁入新 Runner | 显式注入已验证的 SRT 命令执行能力，缺失或失败时拒绝 |
| 账号核验 | 保留现有版本检查、whoami、凭据快照及失败反馈 | 必要核验与业务 CLI 均进入 SRT；先保留原检查，实测后才决定是否优化 |
| 凭据与临时材料 | 保留当前个人版存储和清理规则 | 使用受信 Space 私有根与本次独占材料，不暴露原 profile 或其他 Space |
| 性能改造 | 不作为本批目标，不要求跳过检查、切换原生 scn 或增加缓存 | 只处理实测影响调用／续租预算的重复开销 |
| Workspace 与协作 | 保留已支持的业务流程和能力 | 按 R2／R4 出口逐项开放，Git 和其他未交付能力继续拒绝 |

允许在真实进程启动点补一个窄接缝，共用原有平台业务和 owner；不以统一接口为由重写个人版。共享函数确需调整时，个人版的程序选择、输入输出、退出与取消结果必须回归一致。`ManagedProgram` 也适用于个人安装包，不能用它代替多用户部署判断或启用新优化。

### 1.2 首批和扩展范围

固定目标为 Linux amd64 standard＋SRT、当前锁定的 `scn 0.1.33`、SRT `0.0.83` 和 Node `26.13.1`。先复验现有受管组合，不以升级 scn 为前置；依赖变化时只重验受影响部分。

- **R0–R3：** 命令执行接缝、成员工具与必要核验、查询／通知／协作适配共用的 CLI 路径，以及普通 Room 的独立工作副本开发与 Review 流程。
- **R4：** 在已交付协作上补 Linux 多用户装配、动态 worker 准备、部署能力判断和增量验收；复用编排、输入、派发与 UI。
- **不纳入：** Git、飞书、glab 的隔离迁移，个人版性能改造，其他 OS／容器后端，通用执行调度器、凭据框架、worker 池或新的任务数据库。

其他平台接入时再处理其原生差异，不提前添加占位实现。R4 不依赖 Git／飞书／glab 迁移。本方案的阶段完成也不自动解除整个多用户发行门禁或授权线上升级。

## 2. 当前代码与已有证据

### 2.1 复用的实际接缝

| 当前入口 | 保留职责 | 本次必要变化 |
| --- | --- | --- |
| [tools.go](../internal/room/tools.go)、[tools_http.go](../internal/room/tools_http.go)、[Call 生命周期](../internal/room/platform_call_lifecycle.go) | 工具／成员准入、原授权、stdin 与 NDJSON 输出、取消和撤权等待 | 在已准入调用内选择 SRT，结清后才结束原 Call；外部协议保持 |
| [tool.Process](../internal/platform/tool/process.go) | 依赖检查、私有环境、凭据准备和 native 执行 | 增加显式执行接缝；个人版和未迁移平台继续原 native 分支 |
| [Scion ProcessAdapter](../internal/app/builtinplatforms/scion/process.go)、[连接 runtime](../internal/app/builtinplatforms/scion/connections.go)、[账号准备](../internal/app/builtinplatforms/scion/read.go) | 平台程序、参数、账号与凭据规则 | 为多用户传入必要执行能力，不把 Scion 逻辑搬回 Room |
| [scion/profile.go](../internal/platform/scion/profile.go) | 固定凭据快照、版本／身份核验 | 多用户内部核验也使用所选后端；个人版校验合同保持 |
| [账号执行](../internal/room/platform_account_execution.go)、[通知执行](../internal/room/platform_notification_execution.go) | 各自准入、版本复核、Call 与 HTTP／进程结清 | 业务 CLI 和 WithPrepared 内部核验一起接通，不改通知状态机 |
| [Scion WorkspaceApplication](../internal/app/builtinplatforms/scion/workspace.go)、[宿主桥](../internal/room/workspace_platform_runtime.go)、[仓库 adapter](../internal/workspace/scion/adapter.go) | 仓库语义、账号目标、clone／revisit 与配置 owner | 多用户使用私有临时根与 SRT，保留原 Execute 接缝 |
| [Workspace 事务](../internal/room/workspace_management.go)、[preparation](../internal/room/preparation.go)、[准备记录](../internal/room/workspace_records.go) | 意图、启动记录、失败现场、重试和配置生效 | 为 SRT 增补可核对的执行身份，不重建状态机 |
| [协作绑定](../internal/room/collaboration_execution.go)、[Scion 任务适配](../internal/app/builtinplatforms/scion/tasks.go)、[认领／交付适配](../internal/app/builtinplatforms/scion/task_claims.go) | taskapi、账号 Call、私有 claim、fencing、交付核验 | 底层 CLI 接入 SRT，REST 和业务 owner 保持 |
| [协作 Runner](../internal/app/collaboration/execution.go)、[动态成员](../internal/room/collaboration_members.go)、[派发](../internal/room/collaboration_dispatch.go) | 续租、控制、准备／归档、并发与恢复 | R4 适配部署准入和准备记录，回归原维护顺序 |
| [Agent SRT](../internal/agent/srt/factory.go)、[Space 恢复](../internal/room/space_runtime.go) | DSH Session、固定依赖、策略和 retained release | 只复用确实需要的底层检查，不改 DSH supervisor 或恢复摘要 |

R2.1 为显式注入已验证 Workspace 命令能力的隔离候选贯通仓库检查、apply／retry 和准备执行；R2.2 再接通普通 Room 成员 cwd、产品入口及原通知关联。R3 已在正式 SpaceRuntime 装配中绑定有效 SRT、真实 User／Space 和单成员目录能力，普通 Room 可使用所选 Scion；Git、Linux 协作和缺少隔离能力的组合仍拒绝。`WorkspaceApplication.Isolated` 本身仍不等于 SRT，个人版继续环境过滤后的 native preparation，多用户还必须具备明确的执行能力。

### 2.2 证据的适用范围

- [新 R0 记录](implementation/scion-execution-r0-20261210.zh.md)在 Linux amd64／普通 UID 下通过锁定 `scn 0.1.33`＋Node `26.13.1`＋SRT `0.0.83` 的 Core／Hub CONNECT、TLS／错误 CA、旁路拒绝、空目标 clone 和基础生命周期；成功 wrapper 核验低于 8 秒。本证据只解除 R1a 的可行性前置，不代表正式执行合同或产品能力通过。
- [旧 R0 记录](implementation/scion-execution-r0.zh.md)证明 `scn 0.1.13` 不走 SRT 代理，同时保留当时的调用计数、目录和基础生命周期证据；不改写为新版通过。
- 本机官方 `0.1.33` 已用合成凭据和代理专用域名通过 HTTP CONNECT；代理失败、NO_PROXY、localhost 和 TLS 对照有本地记录。对比的 `0.1.35` 代理／Core／Hub 源码相同，但未据此验证其二进制或正式 Linux 工具链。本地证据入口为 `.local/scn-proxy-review-u00kedcd/RESULT.zh.md`。
- [C5](implementation/scion-collaboration-c5.zh.md)已在约定的 darwin/arm64 代表性范围通过，包含真实自动 ready、claim 失效后的工具拒绝／取消／结清和归档进程 Epic。Linux amd64 小范围补验也已通过安装、SRT／ACP、原准入拒绝、账号隔离及相关恢复；**未开放或验收 Scion 的 Linux 多用户实际编码**。
- 当前基础边界已补查：6 项定向 race 回归、2 项架构边界检查通过，覆盖凭据保留、取消结清、程序绑定、显式撤权和受限部署拒绝。这是现有链路证据，不是新 SRT 适配通过。

C5 的原修复、归档、输入和恢复证据按实际源码复用，代码变化使其失效时只补受影响部分。R4 不再等待已经关闭的 C5 缺口；它需要验证新部署带来的增量，不重做 C0–C5。

## 3. 最小执行设计

### 3.1 调用关系与装配

```mermaid
flowchart TD
    A[已准入的工具／账号／Workspace 调用] --> B[原所选 Scion 适配]
    B --> P[个人部署：原有 native 路径]
    B --> S[多用户部署：SRT 命令执行接缝]
    H[Go REST 调用] --> C[原账号准备与必要核验]
    C --> B
    C --> F[Go HTTP：保留原 Call 与 HTTP 结清]
    D[DSH Session] --> E[原 Agent SRT]
```

服务装配按真实 User／Space 绑定多用户命令执行能力，沿 `ProcessAdapter`、`AccountProcess`、`WorkspaceHost` 传到实际启动点；必要核验与业务命令使用同一后端。受限部署缺少该能力即拒绝，不能依赖 nil 时的 native 默认值；个人版未选 SRT 时继续原 native 分支，二者不属于失败回退关系。

不新增独立的个人版 native Runner，不要求个人版经过新执行包。新命令代码可以放在小型 `internal/execution/command/`，但包名与接口形状由 R1a 的实际消费者决定，不冻结成公共 SDK，也不导入 Room、具体平台或 DSH 业务。

命令使用当前可信服务 release。`SpaceRuntime` 为旧 Agent 选择 retained factory／CLI 时，不覆盖命令执行引用；原 DSH 的程序、策略和恢复摘要按原规则核验。

### 3.2 执行接缝只承载命令与具体资源

以下只说明数据范围，优先沿用已有类型和执行回调，不要求逐字实现新类型：

```go
type Command struct {
    Executable  string
    Args        []string
    Directory   string
    Environment []string
    ReadPaths   []string
    WritePaths  []string
    Endpoints   []string
    Stdin       io.Reader
    Stdout      io.Writer
    Stderr      io.Writer
}

type Result struct {
    ExitCode int
    Signal   string
    Failure  error // 启动、隔离、I/O 或清理故障；区别于业务非零退出
}
```

执行能力已绑定原 User／Space；Call、Room／instance、Membership 或 OperationID 沿原 owner 和上下文传递，只在存在时使用。不再新增一套 Binding 身份模型或 Access 授权对象；路径和端点由已准入的平台适配／宿主提供，执行器与部署上限交叉核对，不能由模型任意指定。

同步执行直到资源实际结清后再返回。当前 `Process.Run` 的整数结果和进程组发信号，不能直接代表新增 supervisor、CLI、后代、代理与 I/O 已结束。需要可信原生退出码／signal 和私有监督回报；shell 的 143 不等于已取得原生 signal。业务程序不得继承可伪造回报的 FD，stdout／stderr 不混入控制信息。

沿现有 preparation tracker 提供窄的启动回报：starting 意图先持久化，启动后记录可核对身份，结清后置 settled。不增加通用 Start／Wait／Stop 句柄、执行任务数据库、多阶段 hook、策略 DSL 或调度系统。

### 3.3 保留原 owner 与失败语义

1. 原 `platformCall`／Workspace operation／协作 Runner 管业务准入、撤权和持久责任；命令层只管进程及资源。
2. 取消、超时、未消费 stdin、输出反压或 HTTP 断流时仍须终止并等待相关进程与 I/O。
3. 结清未确认时由原调用继续持有，不 Finish、不删凭据、不清 busy、不释放容量；不能提前返回一个 cleanup error 触发外层无条件 defer 清理。
4. SRT 故障不变成平台权限不足、普通业务退出 1 或伪造成功。保留原结构化错误、诊断脱敏和未知写入核对，不自动重放命令。
5. 原 `tools run` 与 NDJSON stdout／stderr／exit 协议保持。新适配内部保留更完整的监督事实，不借此重做工具协议或业务结果账本。

### 3.4 共享与差异的审阅边界

| 保留共性 | 保留差异 |
| --- | --- |
| 原平台业务、Call、账号快照、Workspace、协作 owner 与生命周期 | 个人 native、多用户 SRT 的启动与资源授权方式 |
| 确实共用的固定依赖、物理路径、挂载／硬链接与基础策略检查 | DSH Session 的授权和摘要、单次命令的退出与监督合同 |
| 原 Catalog／selected composition 和纯声明装配 | 多用户专用运行状态或优化不进入个人版默认路径 |

原生路径不因公共字段增加就切换实现、改程序选择或新增启动预检。若补共享接缝，须验证未选中时仍走原分支；不在 Room、协作和通知业务内散布 OS／SRT 判断，也不让未选 Scion 的 core 引入其实现。

## 4. 文件、网络与凭据边界

| 资源 | 多用户本次授权 |
| --- | --- |
| 受保护的 scn／wrapper、SRT／Node／helper 与必要宿主库 | 经部署检查的只读访问 |
| 本次 HOME／cache／tmp 与凭据副本 | Space 私有根下的独占材料，只授权本次子目录 |
| 成员工作副本 | 只在工作副本命令需要时授权有效成员目录 |
| 原 profile、其他 Space、claim 存储、模型秘密与控制面 | 不授权 |

保留物理路径、符号链接、预存硬链接、挂载别名与扫描上限检查。0700／0600 不能单独证明同 UID 隔离，需验证 `/proc`、环境、FD、socket 和并发临时路径；不授权共享临时根、Room 根或 Space 数据根。

个人版 Scion Workspace 继续使用系统临时目录。R2.1 多用户候选使用受信私有临时根，与 `Process.TempRoot` 沿同一规则；缺失或不安全时拒绝，恢复时也复核根与回执目录。原始 profile 只由宿主读取，核验和业务使用同一份已固定凭据快照。

clone 优先由核心预建成员独占空目标，并核对实际 cwd 需要；不能因现有 adapter 从父目录启动而授权多成员共享父目录。新版需复验预建目录及正式非空仓库；空仓库 `base=null` 只证明目录兼容，不满足现有 Workspace.Check。

网络上限为“部署授权端点 ∩ 本次实际需要端点”。Core／Hub 使用固定单 endpoint；当前代理不支持多端点／DNS 负载均衡池。使用 SRT 最终产生的 HTTP_PROXY／HTTPS_PROXY，处理大小写及 NO_PROXY，清除继承的 SCION_PROXY／off 等覆盖来源；不依赖 ALL_PROXY，不继承 SCION_TOKEN、全局 Keychain、管理员或模型环境，保持 daemon 禁用。

普通 FQDN 通过 CONNECT，TLS 保持端到端校验。loopback 自动绕过应在隔离内拒绝；本批不承诺本地 origin 的透明重写。确需别名时须另证 TLS、凭据 origin 与 `.scion` 身份一致，不直接套用模型端点重写。不关闭网络 namespace、不开放任意出口、不弱化沙箱。

## 5. 各调用的接入范围

| 调用 | 多用户处理 | 原业务责任 |
| --- | --- | --- |
| 成员远端／工作副本 CLI | 原 ProcessAdapter 后接 SRT，固定私有目录或有效成员 cwd | 原工具绑定、成员／任务范围、平台权限、写入授权 |
| 仓库／分支核验、clone、revisit | Workspace Execute 接缝进入 SRT | 原目标复核、准备事务、配置生效及失败现场 |
| 查询／通知／账号准备 | AccountProcess 与 Prepare 内部核验一起接入 | 原订阅、账号、版本和结果复核；不改通知状态机 |
| claim／heartbeat／submit／resume／release 及交接 | 服务私有 TaskClient 注入执行函数进入 SRT，按实际 transport 分别核对 | 原私有句柄、fencing、持久意图、租约及未知结果 |
| 版本／交付核验 | rev-parse、branch ls、Review show 等远端读取进入同一后端，无须工作副本 | 原准确 base／commit／revision 和技术接收 |
| 事实／分页和带 fencing 的 REST | 保留 Go HTTP；WithPrepared 的必要 CLI 核验进入 SRT | 原有限 API、固定 origin、禁止重定向、HTTP 实际返回后清理 |

多用户调用不能只隔离外层业务命令而把 whoami 留在宿主。无模型 Session 的查询、通知和维护沿真实 Call／QueryScope 运行，不伪造 Membership 或 generation。普通 Agent tools 继续受 ManagedArguments 和 worker 准入约束，不获得服务认领／续租／释放权限。

操作者登录／discover 仍可保留原参数固定、专用 PAT 接口的可信路径，实施时明确盘点并回归；不据此宣称所有 Scion 进程均已迁入 SRT，也不把该例外用作业务失败回退。

工作副本命令保留目标、账号及冻结 Workspace 复核，clone 只由受管准备执行；拒绝任意登录、配置、daemon、自更新、跨目录 `-C` 或未授权文件。不同成员可沿原规则使用自己的连接，不强制复用 clone 的 profile。SRT 端点放行不替代这些平台规则。

## 6. 必要优化的停止线

### 6.1 默认保留校验，先测量

当前 Prepare／VerifyWithRun 逐次 version 与 whoami、wrapper 自检存在重复；旧计数与耗时见 R0。首版先保留这些检查，验证其进入 SRT 后的真实预算。R1b 必须交付测量与结论，但不要求交付成功表、一次业务 scn 或新的账号状态。

优化限于 Linux 多用户的受管路径，且由明确部署执行上下文选择，不能仅凭程序受管或安装包存在启用。若原路径达标且没有影响续租的瓶颈，保持原样即可退出。个人版的检查次数、程序选择和性能不是本批出口。

### 6.2 只有必要时才逐步减少重复开销

优先复用现有 wrapper 与准备规则。先检查能否只复用受保护程序的版本／依赖验证；不为了少一次探测强制绕过 wrapper。若确需直接执行受管原生 scn，须核对不可变程序身份，并保留 wrapper 的私有 HOME、XDG／Git 全局配置过滤、固定 endpoint／hub、daemon 禁用及清理行为。独立 wrapper、自定义程序和个人版合同不改。

只有实际瓶颈仍来自重复身份核验时，才为该多用户 Space 的所选 Scion runtime 增加小型内存成功表；工具、账号、通知、Workspace 通过同一实例或窄能力访问，不让无状态 Accounts 的多处构造各建缓存。

必要安全合同为：

- key 绑定 Space、origin、profile、预期 subject、实际所选凭据摘要及受信程序身份；凭据与摘要不对外公开。
- 每次仍按原 Snapshot 路径／权限规则固定独占副本；未命中只核验这份副本，后续业务不重读原 profile 换凭据。
- 发布证据前复核原账号／连接状态与版本；换号、程序变化、注销或凭据变化不复用旧证据。服务重启丢弃表，按需冷核验。
- 缺失凭据、subject 不符即拒绝，不缓存秘密兜底；网络、429、权限不足和未知写入不一律解释为认证失效。

范围只到当前已验证 PAT；不新增 Registry 指纹语义、持久缓存、启动全量核验、登录证据回填、后台刷新或通用 credential provider，也不预建并发冷核验合并。保留个人版无状态路径；若未来原生凭据刷新需要支持，另按实际行为设计。

## 7. 生命周期、维护与能力开放

### 7.1 准备记录与旧数据

保留原 OperationID、target、previous／prepared config、Session 停止重开及显式重试。SRT 增加的 supervisor／代理不能仅由原 PID 进程组消失证明结清；只增补所需后端种类和可核对启动身份，不保存秘密或任意命令。

普通 Workspace 与协作 Pending.Preparation 复用相同的最小执行身份和判定，各自仍归原事务。starting／启动记录缺口、PID 复用或新 SRT 身份不足时保持受阻，不盲杀或重放。旧 native 记录继续原保守恢复规则，不借本批迁移已有个人数据、profile、通知基线或 Session。

### 7.2 协作预算和停止顺序

当前 TaskQueryTimeout 为 15 秒，协作外层账号 Call 为 45 秒，身份核验预算为 8 秒；Runner 在租约剩余两分钟时续租，接近到期或事实不足时关闭准入。测量须包含 SRT 启动／清理、核验及业务总耗时，不用五分钟租约掩盖单次超时，也不单纯放大预算。

保留原独立续租和范围观察循环；慢查询、clone、模型回合或另一 worker 的取消不能因新增全局长锁阻塞必要维护。不增加心跳服务、scn daemon、进程池或优先级队列；确需并发上限时只用简单有界计数，结清后释放。

停止／关闭由原 owner 禁止后续业务，再按原控制语义暂停或停止 worker、等待 Session／工具／Scion 后代与代理结清，之后核对或收尾 claim、退役成员并释放容量。暂停不自动释放认领；结清等待中保留必要续租，失败时不先停 renewer 或创建第二个执行。

claim 丢失后禁止后续写入并取消／结清原执行；在途远端写入可能已经完成，沿原只读对账，不自动重放或声称取消已撤销写入。关房、撤权、注销、归档／重置和服务关闭继续沿原取消等待链。

### 7.3 仅开放已交付能力

R0–R3 保留 Linux 协作创建／worker 准备／启动门禁；R2 仅在隔离候选中按规范化 repository kind 接通普通 Room Scion，R3 已完成该冻结组合的首批支持出口，并移除内部候选开关，保留实际 SRT 与所选平台准入，不整体关闭 restricted 或连带开放 Git。managed_repositories 可作为摘要，必要时增加最小可用类型列表，不建设动态能力 registry。

apply／retry／ensureWorkspaces／后台准备／恢复、成员 cwd 与原通知 offer／intent／retry 使用一致判断；页面复用原 [workspace.mjs](../internal/web/assets/features/workspace.mjs) 和[通知关联](../internal/room/notification_workspace.go)。目录选择、未受管外部目录及其他平台保持原规则。

R4 再按实际 SRT、所选 Scion 和 Workspace 能力替换协作创建、动态准备、启动、派发与恢复的门禁。部署、账号或执行能力缺失时仍拒绝。工具说明、CLI help、原 UI、[Scion 文档](scion.zh.md)、[Workspace 文档](workspace.zh.md)、[Linux 部署说明](linux-deployment.zh.md)与[工具手册](../tools/scion/README.zh.md)按交付阶段更新；个人版不增加新的操作步骤或 SRT 要求。

## 8. 分阶段实施

| 阶段 | 必须交付 | 停止点 |
| --- | --- | --- |
| R0 | 当前 Linux 组合的传输、目录、生命周期与预算基线 | 可行性失败阻断；可局部优化的预算缺口留给 R1b；不开放产品能力 |
| R1a | R1a.1 正式工具读取与完整结清；R1a.2 共用消费者与内部核验接通 | 两个单元均通过才完成；不开放工作副本或 Linux 协作 |
| R1b | 已接通路径的预算复核；必要时局部优化，或记录无需优化 | 不预验未来负载，不改个人版，不以新增缓存作为完成条件 |
| R2 | R2.1 Workspace 准备与基本恢复；R2.2 普通 Room 开发、发布及 Review | 仅在隔离候选验证；Linux 协作与 Git 仍拒绝 |
| R3 | 首批候选的并发、故障、恢复与原流程回归闭合 | 普通 Room 首批完成，不自动升级服务 |
| R4 | R4.1 多用户装配与单 worker 生命周期；R4.2 真实并行与故障组合 | 两个单元均通过才声明该组合支持协作，发行与现场采用仍独立 |

R1a 与 R1b 合起来是原 R1；R1b 测量达标且不改代码也是有效出口。R4 前置为 R3 与已具备可追溯基线的 C5 适用成果；不重设已经关闭的 C5 阻碍。

九个实施单元按上表及后文顺序推进；它们不新增产品阶段，也不要求一单元对应一个 PR。每个单元保留可追溯源码、验证入口、结果与未验边界。完整结清在 R1a、准备记录与基本恢复在 R2 当场交付，R3 只收尾组合与兼容证据，不补做此前遗漏的基础安全能力。个人版只做受影响回归，不增加迁移单元。

### R0：更新探针并复验新组合

修订原 [run.py](../scripts/scion_execution_probe/run.py) 和实验 [supervisor](../scripts/scion_execution_probe/supervisor.mjs)：按当前锁核对 scn／Node／SRT 与受保护路径，替换旧摘要和 Node 唯一版本条件；保留固定依赖检查。CONNECT 用每项前后差值，不沿用累计等于 1 的旧假设；代理专用域名为正例，loopback／NO_PROXY 旁路在隔离内为拒绝对照。身份核验以成功代理请求计时，对照现有 8 秒预算，Core 与 Hub 分别验证；受控诊断可单列耗时，不据此放大产品预算。

在独立目录或隔离实例、普通 UID、空 capabilities 与 no-new-privileges 下测私有材料、TLS／错误 CA、代理失败、未授权端点、预建 clone 目标、退出码、stdin／stderr、基础取消和后代。预算先保留现有 wrapper／核验路径，用于判断 R1b 是否必要；不因此发起真实 claim 或建设长期维护原型。

复用有效旧证据，受程序或夹具变化影响的部分重跑；新增带日期记录，不覆盖旧失败。保持现有 Linux 服务与 Space 数据，真实平台写入限执行时明确授权的隔离目标。R0 通过才进入 R1a；shell signal、正式调用和完整开发的证据仍按后续阶段完成。

出口区分两类问题：代理／TLS 不成立、隔离边界不成立、基础取消无法可靠完成，或严重超时导致无法可靠执行，均阻断 R1a；已证明可行、仅有重复核验开销的预算缺口，记录证据和局部优化方向后交 R1b 闭合，不要求先实施优化才能通过 R0。R0 不建设正式执行框架。

### R1a：最小接缝与正式隔离调用

#### R1a.1：正式工具读取与完整结清

**2026-12-10 已完成。** 正式 TeamX CLI → HTTP／NDJSON → Scion adapter → SRT → 真实 wrapper／scn 的 TLS 合成仓库读取，以及 16 项 Linux 执行合同检查通过；源码、回归与边界见 [R1a.1 记录](implementation/scion-execution-r1a1.zh.md)。该单元只注入普通成员工具；账号／通知与其余消费者由 R1a.2 完成。

以一条正式 tools run 远端读取驱动最小接缝，业务 CLI 及该调用内部 version／whoami 一起进入 SRT。验证原生退出码与可信 signal、私有监督通道、I/O、断流、未消费输入、取消、完整结清及双 Space 基础访问拒绝；不是只交付独立 Runner 单测。

出口为可核对的正式工具读取与完整执行合同。共享接缝未选中时，个人与其他平台仍走原 native 分支，程序选择和检查频率保持，不要求新增 native 后端。此出口只完成 R1a.1，不代表 R1a 或全部消费者已完成。

#### R1a.2：共用消费者与内部核验

**2026-12-10 已完成，R1a 通过。** 正式账号 HTTP／Selection CLI、通知与服务私有消费者及其内部核验已接通同一后端；Linux 实际 SRT 的 15 条命令盘点、受控慢业务／续租并发、HTTP 凭据寿命及通知取消／注销／换号回归通过，见 [R1a.2 记录](implementation/scion-execution-r1a2.zh.md)。Workspace 与 Linux 协作门禁保持。

沿实际 Process／AccountProcess 接缝接通账号查询、通知、WithPrepared 内部核验和第 5 节服务私有 CLI 消费者。Go REST 保留原执行与 HTTP owner，不放宽普通 Agent 的 claim 命令限制，不改协作准入。

用正式 HTTP／CLI 入口和受控消费者验证同后端执行、慢业务与续租并发、HTTP 未返回时保留凭据、通知取消／注销及账号替换。出口为适用消费者和内部核验盘点闭合，原 Call 与凭据寿命保持；真实协作任务闭环留给 R4。R1a.1 与 R1a.2 均通过才完成 R1a，不以一条读取替代全部入口覆盖。

### R1b：多用户预算复核与必要优化

**2026-12-10 已完成，R1 通过。** 固定 Linux 组合的六类消费者首次／连续调用、SRT 启停与四路有界并发通过；单次核验最大 1407.333 ms，消费者整次调用最大 2359.428 ms，慢通知期间独立调用最大 2982.966 ms。原预算成立，保留逐次 version／whoami，无缓存或生产优化。源码、结果及合成远端边界见 [R1b 记录](implementation/scion-execution-r1b.zh.md)；R2 准备与 R4 真实负载仍另证。

以 R0 和 R1a 的固定组合，对已经接通的工具、账号、通知及服务私有消费者复核冷／连续调用、SRT 启停、核验、业务总耗时和有界并发；满足现有调用／维护预算且无明显瓶颈时，记录原路径达标即可完成。服务维护的真实负载在 R4 另证。

如确有必要，按第 6 节从版本验证复用开始，仅在瓶颈仍存在时增加多用户私有账号证据。优化后验证同一快照、换号拒绝、注销时迟到结果、程序／凭据变化、服务重启及共用消费者；有缓存才要求对应命中／失效断言，没有缓存就保留逐次核验断言。对照个人版证明仍未启用新优化。

出口是已接通路径预算成立、R0 遗留预算缺口闭合、改动理由可核对、原安全合同保持；不强制“一次业务 scn”“热请求零 whoami”或所有入口同时改写。R2 的 clone／准备与 R4 的真实并行只补测新增负载；如出现瓶颈，在对应单元按第 6 节处理，不预设 R1b 已证明未来负载，也不整阶段重跑优化。

### R2：普通 Room 开发闭环

#### R2.1：Workspace 准备与基本恢复

**2026-12-10 已完成，候选范围通过。** 私有根、预建独占目标、最小 cwd、可信启动记录、基本取消、失败现场、显式 retry、管理器重启及调用方丢失后的回执核对已贯通。固定 Linux 组合以真实 SRT／wrapper／scn 拉取合成非空远端，三个成员的成功准备共 8.838 秒，保留逐次核验与原预算，无优化。真实平台、模型及浏览器闭环仍由 R2.2 推进；常规部署和 Linux 协作未开放。源码、证据与限制见 [R2.1 记录](implementation/scion-execution-r21.zh.md)。

多用户 Workspace 接入受信临时根、独占 clone 目标、最小 cwd 授权与可信启动记录，覆盖核验、clone、revisit 和工作副本命令。沿原 apply／retry／后台准备／恢复贯通，补测 clone／准备耗时。R1b 未启用优化时保留原核验；启用时只在同一多用户上下文复用证据。

出口包含基本取消、starting／运行／结清记录、失败现场、显式重试、基本重启恢复和成员副本隔离，不留到 R3。个人 Workspace、协作动态准备与 native 记录做受影响回归；本单元不开放 Linux 协作。

#### R2.2：普通 Room 开发与产品闭环

**2026-12-10 已完成，候选范围通过。** 内部候选接通原普通 Room、成员工具 cwd、按仓库类型显示的页面与原通知关联。固定 Linux／SRT／Scion／真实模型与 Chromium 组合用时 450.12 秒，完成准备失败与同 operation 重试、显式作者及路径提交、任务分支发布、同一 Review 两次 revision 与 full head 的独立评审。独立原生核对确认最终 6 项测试、作者／文件范围、版本评论及 main 保持不变。早期失败、受控身份 Provider、恢复探针未恢复和产物边界分别保留；详见 [R2.2 记录](implementation/scion-execution-r22.zh.md)。常规部署、Git 和 Linux 协作保持关闭。

仅在隔离候选中按 Scion 类型接通普通 Room、成员 cwd 和原通知仓库关联，更新对应页面与指导。正式 Room 完成初始化、Agent 修改／测试、显式 commit、任务分支发布、Review 创建／更新和准确 head 的独立评审，浏览器验证准备、失败重试及通知关联。

出口为隔离候选中的普通 Room 正常开发和产品闭环通过。R2.1 与 R2.2 均通过才完成 R2；Linux 协作与 Git 仍拒绝，R3 前不声明普通 Room 首批支持，也不改变现有服务。

### R3：首批组合与原流程回归

**2026-12-10 已完成，首批冻结组合通过。** 正式 SpaceRuntime 接通普通 Room Scion；修复结清回执身份错配和失效代理被回报为业务退出的缺口。真实 Linux 的双 Space／四成员、在途撤权、supervisor／HTTP relay 故障、调用方与 reaper 强杀、记录缺口及原 Session 恢复通过。两个独立进程复用原 Room、generation、Session ID 和逐字节模型快照，两个 Space 的桌面／手机刷新重进通过。Web 复用 R2.2 已验证完整基线，并行协作 UI 不计入本轮；源码、早期失败与收尾见 [R3 记录](implementation/scion-execution-r3.zh.md)。日常服务未升级，Git 与 Linux 协作保持关闭。

补齐双 Space／多成员并发、一侧撤权取消、supervisor／proxy 故障、强杀、核心重启、记录缺口、PID 复用与未知写入核对。验证浏览器刷新／重进、旧 CLI／保留 release 与原 DSH Session 恢复，不用新建 Room 替代升级兼容检查。

复用 C5 已完成基线，按本批实际改动回归 claim 失效后的工具拒绝、显式工具撤销、Lead／worker 准入、稳定交付回执、delivery_ready 恢复不重开模型、定向输入以及关闭／退役顺序。只补被改动使证据失效的真实场景，不重跑全 C0–C5 或全档位矩阵。

本阶段收尾并发、故障组合与兼容证据；R1a 的完整结清和 R2 的准备记录／基本恢复是进入前提，发现缺口须回到相应单元修复并重验。出口为同一候选的普通 Room 首批证据闭合，可声明该组合首批支持；个人版 native 业务和程序／核验差异保持，无新增 SRT 配置、缓存或迁移要求。已知影响必须修复并复核，不能仅记录后宣称通过，不自动升级现有服务。

### R4：Linux 多用户协作增量接入

#### R4.1：多用户装配与单 worker 生命周期

**2026-12-10 已完成，候选范围通过。** 正式 Linux 多用户 SpaceRuntime／SRT 以最多一个 worker 贯通动态准备、真实停止／暂停、原周期续租、编码发布、准确交付、同进程 hosted 重建恢复、独立三项测试、原技术接受／finish 和退役。修复已物理结清的异常 Session 阻塞 stop，以及纯本地参数拒绝被误报为未知结果；完整最终入口 402.87 秒通过。准入仍限内部隔离候选，R4.2 与日常服务采用未开放。冻结源码、早期失败、预算和清理见 [R4.1 记录](implementation/scion-execution-r41.zh.md)。

复用已交付的 taskapi、Scion 适配、Runner、成员事务、派发、输入和 UI。仅替换有证据的部署能力拒绝判断；动态新 Membership 使用独立副本与真实 User／Space，复用 R2 的私有材料和启动记录，只准备新成员、不重配同伴。

在日常服务之外的正式多用户 Linux standard＋SRT 隔离候选中，以一个真实 worker 贯通创建、动态准备、认领／续租、编码、准确交付与收尾。验证基本暂停／停止、取消结清、已有交付恢复和退役，补测实际维护预算；不新建协作执行层。

出口为该部署的单 worker 生命周期和原 owner 复用通过。准入调整仅用于候选验证；不以单 worker 通过声明多用户协作支持。

#### R4.2：真实并行与故障组合

**2026-12-10 已完成，Linux amd64 standard＋SRT＋Scion 组合通过。** 同一最终候选完整跑通双 owner／双 Space、两个真实并行 worker、慢 clone 原周期续租、claim 失效拒绝与取消结清、暂停及既有交付恢复、两个准确依赖的原生 cherry-pick、自动集成、三份交付的独立测试／原接受与 finish、自动退役，以及两 Space 的桌面／移动视口刷新与历史成员。最终入口 802.66 秒通过；已移除内部 candidate 门禁，缺能力／Git 拒绝保持。按本轮用户要求，回归聚焦 Linux＋SRT＋Scion 及其共用生命周期，无关全仓失败留待其他阶段，不宣称全仓通过。原失败、源码／产物、证据及复跑入口见 [R4.2 记录](implementation/scion-execution-r42.zh.md)。Mac／Linux 日常服务均未升级。

在同一正式多用户 Linux 候选中验收双 owner／双 Space、至少两个真实并行 worker、依赖完成后由原 ready 自动派发集成、准确版本的独立测试。补测真实并行预算，覆盖慢 clone 时续租、claim 失效后的后续工具拒绝与取消结清、暂停重启、已有交付恢复、归档与原页面状态；在途结果按原未知规则核对。

扩展现有真实 Epic／Linux 验收入口，复用源码冻结、原打包安装和 C5 证据结构；不能只把个人服务探针编译到 Linux 就计为多用户通过。只补新部署差异及本批使证据失效的部分。

出口为同一 Linux 候选的动态执行、维护、故障和产品闭环通过，未选 Scion／无有效 SRT／Git 等必要拒绝仍有效。R4.1 与 R4.2 均通过才完成 R4 并声明该组合支持新协作，不自动迁入正式任务或升级现有服务。

## 9. 验证矩阵与证据复用

| 范围 | 必须核对 | 阶段 |
| --- | --- | --- |
| 新组合 | 程序／依赖摘要、Core／Hub CONNECT、TLS、旁路拒绝、冷核验预算 | R0；R1a 正式路径 |
| 命令与结清 | 字节流、退出码 0／1／5／127、signal、控制 FD、取消／反压、后代及代理退出后才 Finish／清理 | R1a；R2 准备；R3 故障组合 |
| 共用消费者 | CLI 与内部核验同后端，REST 原目标／HTTP owner 保持，服务 claim 操作不向模型开放 | R1a；R4 正式协作 |
| 预算与必要优化 | 含启停的总耗时、慢业务不阻塞维护；优化如启用才验证实际凭据绑定与失效 | R0 基线；R1b 已接通路径；R2.1 准备增量；R4 真实维护／并行 |
| Workspace | 私有临时根、独占目标／cwd、非空仓库准确身份、启动记录、失败重试及重启核对 | R2；R3；R4 动态准备 |
| 双 Space | 原 profile／claim／环境／FD 不暴露，一侧取消、注销或故障不影响另一侧 | R1a 基础；R3／R4 组合 |
| 个人版与其他平台 | 原程序选择、wrapper、逐次核验、native 输入输出及取消、原 Workspace／Session 保持；不初始化新缓存或命令 SRT 后端 | R1／R2 受影响回归；R3 候选 |
| 协作与产品 | 自动派发、claim 失效拒绝和结清、准确依赖／交付、暂停恢复、成员归档与页面反馈 | C5 基线＋R4 Linux 增量 |

已有重点测试包括 TestScionSpacesCredentialIsolationLogoutAndRestart、TestScionProgramWorkspaceUsesBoundPairAndSnapshot、TestPreparedAccountQueryRetainsCallAndCredentialsUntilHTTPSettles、TestScionNotificationCancelSettlesPrivateCredentials、TestScionWorkspaceCloneCancelSettles、TestCollaborationStartPreservesExplicitToolRevocation 和 TestCollaborationRestrictedDeploymentRejectsBeforeResponsibility。真实 Workspace／协作与 TestLinuxDSHExecution 按原 opt-in 使用，不把跳过计为通过。

新增断言针对真实执行边界与变更后的合同，不为简单映射补镜像测试。只有多用户优化实际改变的检查计数需要调整；个人版原断言不能因统一新合同被删除。代码落地后按实际新增包和受影响范围执行：

```sh
make test-race TEST_PACKAGES='./internal/platform/tool ./internal/platform/scion ./internal/app/builtinplatforms/scion' TEST_RUN='.'
make test-race TEST_PACKAGES='./internal/agent/srt ./internal/agent/dsh' TEST_RUN='Test.*(Execution|Runtime|Compat|Policy|SRT|Recovery)'
make test-race TEST_PACKAGES='./internal/room' TEST_RUN='Test.*(Command|HostTool|Scion|Workspace|PlatformCall|PreparedAccount|AccountQuery|Collaboration|Tool)'
go test ./internal/architecture -run 'Test.*(ProductionImportBoundaries|Scion|Collaboration)' -count=1
make test-e2e-check TEST_PACKAGES='./internal/room ./internal/agent/srt'
git diff --check
```

新增命令包另加入定向 race／vet；共享 Process 改动回归既有其他 provider。Web 只运行受影响路径，真实浏览器验证入口、准备／失败重试、通知关联和恢复反馈。组件、编译、正式调用链、SRT、真实平台／模型、浏览器、归档与安装分别报告。

Linux 验收使用候选产物、真实 SRT、普通 UID 和原多用户装配，在隔离实例进行。现有 C5 的 Linux 安装／恢复／拒绝证据在摘要匹配且未受变动影响时复用；Scion 真实编码与新进程隔离的新增路径必须另证。保持现有服务和 Space 数据。

## 10. 交付边界、复杂度与完成标准

沿原 recipe／selected composition、CLI lock、SRT manifest、安装／升级／备份恢复链交付。选入 Scion、供应 scn、部署许可、账号授权与实际隔离能力分别核对；不新增协作专用打包器，也不重解释旧归档能力。

可接受的新增复杂度只到：窄执行接缝与 SRT supervisor、多用户私有资源授权、原准备记录的必要扩展，以及实测必要时的 Scion 私有优化。核心不新增授权系统、执行数据库、协作／Session owner 或个人版统一迁移。旧文件数和工期粗估不作为承诺，R0 后按实际必要差异估算；R4 单独估算。

### 10.1 R0–R3 首批完成

1. 正式多用户工具、必要核验、共用 CLI 与 Workspace 通过已验证 SRT 执行；REST 和各原 owner 保持，无非隔离 fallback。
2. 退出、signal、取消、双 Space 边界、凭据寿命及准备恢复有可追溯证据；未知写入不重放，结清前不释放责任。
3. 普通 Room 完成 Scion 开发／发布／Review，页面和指导与实际能力一致；Linux 协作与 Git 仍受原门禁保护。
4. R1b 的预算与是否优化有明确结论；无必要则无缓存。启用的优化满足第 6 节合同，不扩大个人版范围。
5. 个人版原 native／wrapper／校验流程、原 DSH 策略／摘要／保留 release 和其他平台通过受影响回归，不新增命令 SRT、缓存或配置要求。

### 10.2 R4 协作扩展完成

1. 复用 C5 已通过成果及原 Linux 部署基线，取得本次 SRT／多用户编码的实际增量证据，不重开已关闭的 C5 阻碍。
2. 创建、动态准备、启动、派发、恢复使用一致的已验证能力，未交付组合继续明确拒绝。
3. 真实自动并行与后置集成、claim 失效取消结清、维护预算、双 Space、暂停重启、准确交付和退役均通过；原模型输入／业务权限机制不变。
4. 同一候选源码／产物与实际采用范围可追溯；未安装／未升级的日常服务不宣称已采用，整个平台发行与现场升级仍独立处理。

R0、R1（R1a＋R1b）、R2（R2.1＋R2.2）、R3 与 R4（R4.1＋R4.2）的所验组合已通过；R4.2 的最终完整出口、回归范围、历史失败与复跑入口见 [实施记录](implementation/scion-execution-r42.zh.md)。共用业务与生命周期，保留个人版 native 和多用户 SRT 应有的执行差别。支持声明限已验组合；正式多用户发行、完整打包／安装升级和日常服务采用仍独立处理，不自动迁入正式任务或升级既有服务。
