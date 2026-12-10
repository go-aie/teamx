# Scion 执行 R4.2：真实并行与故障组合

日期：2026-12-10。对应[多用户仓库执行方案 R4.2](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md#r42真实并行与故障组合)。**R4.2 已达到出口，R4.1＋R4.2 的 Linux amd64 standard＋SRT＋Scion 组合通过。** 内部 candidate 门禁已移除；正式发行、完整打包／安装升级、Mac／Linux 日常服务采用仍独立处理，本轮没有升级或重启日常服务。

## 本轮完整出口

最终私有运行 `r42-final-c04b` 使用同一冻结候选，Go 完整入口 **802.66 秒通过**，外部驱动 803.47 秒、退出码 0。两个 Space 的浏览器均自动完成并通过截图复核，没有手工补跑或拼接前几轮结果。

| 范围 | 本轮实际证据 |
| --- | --- |
| 正式装配与并行 | 普通 UID、正式 SpaceServer／SpaceRuntime、双注册 owner／独立 Space、两个实际模型 Turn／前台工具同时运行；新副本的原生忽略与锁定 SRT 实际 13 项保护路径一致 |
| 维护与故障 | 慢 clone 的 launcher／I/O 反压保持在途，原周期整体续租上界 **3,705 ms**；两个 owner 的 heartbeat 命令最大 **1,359／1,133 ms**，成功冷核验最大 **1,440／1,204 ms**；原生 claim 失效后拒绝工具／checkpoint、取消并结清，一侧不影响另一侧 |
| 暂停与恢复 | 正式读取、成功 plan checkpoint、原输入 owner 确认接收后正常暂停；hosted 重建保持原 Assignment／暂停；已有交付恢复保持 delivery ID／digest／commit 和原 Turn，不新开模型回合 |
| 准确集成与完成 | 两准确依赖分别取得成功原生 cherry-pick 回执；两份依赖及最终集成版本各在新产品受管副本独立 unittest、原技术接受／finish；集成由原 ready 自动派发，另有最终外部合同核验；三项自动退役，main 保持原版本 |
| 原页面 | 两 Space 的 Chromium **1440／390 px**、刷新及历史成员，分别保留 3／2 条归档记录；截图前等待实际 Room、加载结束、完整任务数量、来源完整和稳定内容，截图人工复核通过 |

认证 Provider 为受控实现；两个独立 Space 使用同一个指定 Scion 外部账号的独立复制材料，不冒充真实 SSO 或两个外部账号授权。恢复探针是同进程 hosted 重建；未受影响的 R3／C5 安装、命令隔离与独立进程恢复基线沿用。移动视口不代表实体手机。完整代码评审与目标合入策略仍按独立阶段判断。

## 修正、回归与准入

沿用前两轮的 SRT 占位忽略、同伴准备并发准入及原生 cherry-pick 修正；没有增加执行层、维护循环、缓存、native 回退或 Space 开关。

- 方案点名的 recovery admission、CLI 原身份／Session 重启恢复、共享账号切换和 Workspace 失败修订，以及并发准入／部署能力检查，在最终候选定向 race **37.578 秒通过**。旧 CLI 夹具的空 access 不再满足注册 Space 启动合同，已保留真实启动／恢复／关闭链，为其旧原生协议提供单独测试端点，没有放松生产身份校验。
- SRT、Scion、Workspace Scion、内置 Scion、共享协作 Runner 和架构边界整包 race 通过。DSH 整包 race **43.931 秒通过**；首轮 30 ms 清理夹具超时的原结果保留，同一源码整包及该项连续 10 次复验通过。macOS e2e 编译、Linux Room／Scion e2e 编译、相关 `go vet -composites=false` 及 25 项协作 Web 检查通过。
- **按用户本轮后续要求，范围聚焦 Linux＋SRT＋Scion 及其共用 CLI／Workspace／执行生命周期。** 无关 Gmail 平台数量／JSON 比较、旧通知前端夹具问题留待其他阶段，本轮试做的无关测试改动已撤回。全仓 race 曾达到 25 分钟包超时，原失败和超时日志保留，未继续无关续跑，**不宣称全仓通过**。默认 vet 的 12 项 unkeyed composite 警告涉及源码与 R4 前基线相同，沿前轮显式使用 `-composites=false`，未扩散修改。
- 完整出口通过后，将候选验证过的门禁移除应用到工作区：删除 `collaborationCandidate`，保留真实 owner、执行后端、所选任务源 Claims／Deliveries／WorkspaceVersion、隔离 Workspace、私有账号／成员目录命令及临时根。创建、准备、启动、派发、恢复和 UI options 共用此判断。移除后定向 race **13.217 秒通过**，缺能力／Git 拒绝保持；四份使用手册已同步。

## 源码、证据与收尾

私有根：`.local/scion-execution-r42-completion-20261210/`。冻结候选 production 源码与前一份整仓回归快照一致，差异仅为测试／验收文件，核对见 `candidate04-production-equivalence.json`。源归档保留冻结时的测试夹具，工作区已撤回无关测试修正；未把其他并行阶段的后续改动冒充本轮真实验收。

末次核对另发现并行 P3 新增 `code_authority.go`、旧 claim 的可选 `Code` 字段及原生／REST 关闭元数据。已追到正式 `taskSource()` 仍注册原 `taskClaims`，新 retained Authority 未接入；旧 claim 的可选字段省略，原 `TaskFacts.fact` 不消费新增关闭元数据。补跑当前 Scion／内置 Scion 整包 race（10.600／5.642 秒）通过，Room 隔离／准入定向 race（19.667 秒）亦通过。后续并行 P3 的 Review／受管合入／访问材料代码仍在写入，正式任务源注册与冻结候选相同；差异及当时文件摘要保存在 `final-review.json`，不宣称整个并行工作区或 P3 已通过本轮 Linux 真实验收。

| 材料 | SHA-256 |
| --- | --- |
| `source-candidate04.tar.gz` | `5d0a02e4edeb7b8ad6095525c97e10e55163252f659413c961a7680af9c5f299` |
| `teamx-candidate04` | `42fb1bab1a1f511958d03053102e60e7e72c703da6883f9068516ebd4f3470cb` |
| `room-candidate04.test` | `e99eb002a933a7f57d9f09f79f719f3e4f5635b9d79cd86da594671d10c48fc3` |
| `evidence-r42-final-c04b.tar.gz` | `9c1a5c6a05b9fcf31b489a22094dfea42ff2d3559c1799bdc087dfc8c2f50fd9` |

锁定组合为 Linux amd64 standard、scn 0.1.33、Node 26.13.1、SRT 0.0.83、DSH 0.2.3-alpha.4。复用独立提取的 standard 包与已有安装合同，本轮没有重新执行完整分发打包／安装器。

三轮原结果分别保留：`r42-final-c03` 的 Go 流程和原页面断言通过，但截图发现桌面仍在同步、另一 Space 刷新为空，按部分证据保留；页面脚本随后补实际 Room／加载／任务数量／稳定状态等待。`r42-final-c04` 与最终轮同一产物，但 Beta 正式读取后跳过 checkpoint／前台探针直接编码交付，未取得两个并行探针，保留失败及原始工具调用。`r42-final-c04b` 在新隔离任务／输出中，以同一最终候选完整通过全部出口及收紧的浏览器；**仅此轮作为最终通过依据**。不伪造确认，不清 pending，不重放失败轮写入。

最终扫描 82 份证据未发现复制凭据；本轮 **21 个测试 Issue** 再次只读核对均 closed、无 claim／submission。归档取回并校验后，隔离实例、远端临时根及本地复制凭据均已删除，无候选进程。Linux 日常服务 MainPID、启动时间、NRestarts、程序路径及 unit 摘要均与开始时一致，Mac 未安装或升级。收尾见 `final-cleanup.json`；任务分支／准确发布版本保留，未合入 main。

## 可复跑入口

```sh
TEAMX_SCION_R42_REAL=1 \
TEAMX_HOSTED_RELEASE=/absolute/protected/standard-release \
TEAMX_SCION_CONFIG=/absolute/isolated/config.toml \
TEAMX_SCION_ORIGIN=https://your-hub \
TEAMX_SCION_REPO=owner/demo \
TEAMX_SCION_SUBJECT=expected-subject \
TEAMX_SCION_TEST_CREDENTIALS=/absolute/isolated/credentials.json \
TEAMX_DSH_OUTPUT=/absolute/new-evidence-directory \
TEAMX_R42_LISTEN=127.0.0.1:38465 \
go test -tags=e2e ./internal/room \
  -run '^TestScionRestrictedCollaborationParallel$' -count=1 -v -timeout=34m
```

操作者须先将本仓库 `internal/room/testdata/scion_slow_clone.sh` 安装为该隔离受保护 release 下的 `bin/r42-slow-scn`（0755、Agent 不可写）；仅本验收探针会选择它。

浏览器默认使用 Node／Playwright；也可用 `TEAMX_R42_BROWSER_EXTERNAL=1` 沿 R3 的外部浏览器方式，经独立 SSH 隧道读取本轮临时 `browser-*-ready.json`，核对实际页面后写入对应 completed 标记。浏览器凭据只在私有目录与子进程环境中传递，收尾删除；截图、JSON、日志及凭据不提交。

## 前两轮历史与停止记录

以下保留当时的未验状态和原失败；其中的“下次入口／candidate 保留”是历史描述，当前范围以上文本轮结论为准。

<details>
<summary>展开前两轮记录</summary>

日期：2026-12-10。对应[多用户仓库执行方案 R4.2](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md#r42真实并行与故障组合)。**第二轮续验已按用户要求停止，R4.2 未验收通过，常规 candidate 门禁保留。** 以下本轮收尾清单是下次入口；更早的停止记录作为历史保留。

## 本轮收尾与下次入口（2026-12-10，第二次停止）

用户选择“现在收尾，保留证据和明确复跑入口”。不再启动新的完整验收，不开放常规门禁，不升级 Mac／Linux 日常服务。当前代码保留必要修复；没有一轮**包含全部最新修复的最终候选**完整通过，不能合并多轮证据宣称通过。

### 本轮新增修复与证据边界

- **SRT 占位文件与原生集成**：沿原 Execution → Workspace Access → Scion adapter 传递锁定后端的有限保护路径，只为新准备副本补原生 `.scionignore`，保留跟踪文件、用户规则和既有副本。锁定 SRT 0.0.83 的实际 13 项路径已经校准，真实准备检查通过；本地独立副本原生 cherry-pick 成功。尚无包含该修复的真实完整集成出口。
- **同伴准备拦住已运行成员**：`r42-final07` 中 Alpha 已正式读完输入，却在 Beta 动态准备期间连续收到 `ErrBusy`，plan checkpoint 未保存；这是产品并发准入缺口，不是未确认输入。修复只允许当前运行时确实拥有的成员事务中、前后完整配置相同的原有成员继续原工具／检查点；新成员、退出成员、不同运行时 owner、全局忙碌及账号变更仍受门禁约束。修复尚未重新打 Linux 产物或真实复验。
- **合并检查相关问题**：最初 7 项失败已按 R4 前 `ae042e7` 区分并修复相关指导／消费者／夹具问题，定向通过。较宽检查又发现新增代码能力依赖未从“缺失 Workspace”夹具移除、输入契约断言错误覆盖业务指导、旧快照测试把已支持的协作 version 2 当作未知版本；均已修正。CLI 启动失败补充退出日志，未据偶发 EOF 改生产恢复策略。
- **验收入口**：手机使用实际菜单，浏览器在同步完成后截图；输入须正式读取并成功保存 plan checkpoint 后再启动长工具。真实暂停回执和两个准确依赖的成功原生 cherry-pick 命令分别留证。不清 pending、不推进消费、不伪造确认、不重放未知写入。

### 各轮结果，不互相替代

| 私有运行标签 | 结果与边界 |
| --- | --- |
| `r42-resume01` | Go 完整流程通过（1011.3756 秒）；隧道／手机脚本修复后手工补跑两阶段页面检查。不是后来最终候选的自动完整出口。 |
| `r42-final02` | whoami／Issue HTTP 503 失败；保留 stopping／unknown 原回执。独立确认物理结清及原 claim 身份后一次性清理，不改写成功。 |
| `r42-final03` | 并行、慢 clone 续租、claim 失效、暂停与交付恢复、依赖独立测试／完成通过；自动集成因 SRT 占位未提交内容和 VFS 槽位失败。 |
| `r42-final05` | 首个校准提前失败：实际 mandatory 路径是 `.claude/agents`、`.claude/commands`，不能用整个 `.claude`。未创建任务。 |
| `r42-final06` | 校准通过，首个 Issue 创建退出 4，结果按未知保留；最终唯一标签只读查询为空且未截断。未重放该创建。 |
| `r42-final07` | 与 final06 同一产物；真实暴露同伴准备期间的 busy 缺口，未到并行探针。7 项任务原清理后全部关闭。 |

### 下次必做，按依赖顺序

1. **先收敛相关回归**。从当前最新合并工作区固定源码，不直接采用旧二进制。先复核并发准入修复和 `.scionignore` 准备；复查 `core-candidate04.log`／`race-room-candidate04.log` 中的 `TestRecoveryAdmissionFailureBacksOffAndRechecks`、`TestRealCLIRestartRestoresMembersSessionsAndToolIdentity`、`TestWorkspaceSharedPlatformReuseFailureAndLateProjectCheck`、`TestWorkspaceApplyRevisesSettledPreparationFailure/repository`。这些曾在较宽运行失败、普通定向重跑通过，尚未完成 race／全量收敛；不可仅以“修改前也失败”排除，凡 R4.1／R4.2 引入或相关必须修复。最后以同一固定源码完成整体检查，并按当时仓库测试规范运行，不把旧快照的通过套给并行 P3／UI 改动。
2. **再跑同一最终 Linux 候选完整出口**。沿现有入口，在日常服务之外重建普通 UID、双 owner／双 Space 的 standard＋SRT 实例：两 worker 并行 → 慢准备原周期续租 → claim 失效拒绝／取消结清 → 原输入已确认后的暂停及恢复 → 原交付恢复不重开模型 → 两准确依赖成功原生 cherry-pick → 自动集成 → 三份准确版本独立测试／原接受 finish → 自动退役 → 两 Space 桌面／手机同步、刷新与历史成员。不得用本地 cherry-pick 或分轮部分通过替代。
3. **通过后才放行和同步手册**。常规工作区仍有 `collaborationCandidate`；私有冻结候选曾仅在副本移除该开关，完整通过后再把相同移除应用到工作区，复验能力缺失拒绝，更新 Scion／Workspace／Linux／tools 手册。正式发行、安装升级及日常服务采用独立处理。

### 保留材料与复跑方式

- 本轮私有根：`.local/scion-execution-r42-resume-20261210/`。每轮 `*-result.json`、失败日志、原执行／成员／DSH settlement 及对象清单已保留；本轮任务最终只读核对见 `resumed-extra/native-final-inspection.json`，未知创建查询见 `unknown-create-final-inspection.json`。
- 收尾源码保存在 `source-resume-stop08.tar.gz`，文件摘要见 `source-files-resume-stop08.json` 和 `freeze-stop08.json`；该源码保留 candidate 门禁，**没有对应新 Linux 产物**。下次优先从最新工作区重冻，不直接恢复旧目录。
- 最后实际运行的是 `source-candidate06.tar.gz`，SHA-256 `302b14fa23f273d23142f9cc784f28694b653a039b7d8e89141dbaefc3fe69b7`；runtime `teamx-candidate06`，SHA-256 `4cb6b6934aebb918242cee3bf2fef40b6b69145072d62b75756de21ba63f7a24`。它没有随后 busy 修复。
- 失败现场归档 `resumed-extra.tar.gz`，SHA-256 `04707d1ec3c8ae2986044b0aa29d6ee8c6e34194c987b186e42bfe1f6e73d50d`。更早 resume01 的单轮证据与其原浏览器失败／补跑记录分别保留。
- `freeze06.py`、`refresh06.py`、`run06.py`、`collect.py` 是上一候选的私有编排参考，**不能原样重用已删除的远端根、凭据或 output 标签**。重建隔离 release／输入、按新名字冻结并构建原测试入口；受保护 launcher 仍取仓库 `internal/room/testdata/scion_slow_clone.sh`，公开 opt-in 环境入口见下文。
- 锁定组合沿用 Linux amd64 standard、scn 0.1.33、Node 26.13.1、SRT 0.0.83、DSH 0.2.3-alpha.4。受控认证 Provider 和同一指定外部账号复制的两个 Space 只证明 Space 隔离，不证明真实 SSO／两个外部账号授权。
- 收尾定向回归 `stop-targeted08.log` 通过（5.687 秒）；`stop-targeted-race08.log` 通过（8.963 秒），包含同伴准备期间 status／checkpoint、其余 busy 门禁、输入契约、MCP 完整输出确认及 CLI 确认失败／丢回复。不是全量 core／race 通过。
- 本轮新增 28 个测试任务只读核对全部关闭，无 claim／submission；第六轮未知创建标签最终查询为空。隔离实例与本地复制凭据已删除，无候选进程；日常 Linux 服务 PID、重启次数、启动时间、程序及 unit 摘要均与开始时一致，Mac 服务未升级。逐项结果见 `stop-cleanup.json`；保留历史失败，不将清理写成验收成功。

## 本轮进展历史（2026-12-10，停止前）

在新隔离根 `.local/scion-execution-r42-resume-20261210/` 重新冻结完整源码并复制临时凭据，未升级日常服务。首轮原 Go 入口完成并行、故障、恢复、三份准确交付的独立测试及退役；浏览器隧道空闲断开和手机菜单脚本问题修正后，两 Space 的页面检查完成，但不作为修改后的最终候选出口。后续轮次分别保留原生 Issue 读取 HTTP 503、SRT 挂载占位导致集成失败、保护路径校准失败的原结果。

真实集成暴露 SRT 必须写保护的占位文件被 Scion 视为未提交内容，阻止 `cherry-pick`。当前修正沿原执行后端提供有限的相对路径清单，由原 Workspace 准备 owner 交给 Scion adapter，以原生 `.scionignore` 排除未跟踪的占位内容。保留原忽略规则、版本化文件及既有副本；不删除活动挂载、不改原生索引、不放宽 SRT 权限。独立本地副本已证实原生忽略及准确 commit 的 cherry-pick 有效；真实完整组合待新候选通过。

前置探针直接读取锁定 SRT 的实际 mandatory 路径，发现 `.claude/agents` 与 `.claude/commands` 两项，已按其实际粒度收窄。新成员和自动集成成员还须实际具有准备完成的本地忽略配置。暂停回执及两个准确依赖的成功原生命令也单独留证，浏览器须等待同步完成。

全量 core 检查发现 7 项失败。对照 R4 前的 `ae042e7` 后，修复了完整指导超长、共享层混入平台知识及续跑夹具复用已结束 Turn；同步旧的三平台数量、公开 JSON 投影和 DSH 冻结配置断言。7 项定向复验已通过，保留 64 KiB 限额和原输入关闭规则。全量回归、同一最终 Linux 候选及收尾仍在进行；常规门禁继续保留。并行代码策略／UI 的后续改动不自动获得本轮真实验收结论。


## 首次停止时的历史清单（本轮已继续处理，当前清单见上文）

停止时间：2026-12-10，用户要求不再继续耗时验收。**没有一轮真实入口完整通过，不能把多个失败轮次拼成完整通过，也不能宣称 R4 完成。** 不升级日常服务，不迁入正式任务。

### 已实施，保留代码

- 原部署能力判断与候选装配；动态成员的原私有 Workspace／tracker／结清 owner 沿 R4.1 保留。
- 所有 worker 归档后，用原已结清终态 Runner 恢复协作标记和 Lead 控制；不复活旧成员。
- 终态 Close 跳过重复 actor 结清及 Execution 回执重写，保留首次退役的原 Work 关闭；已归档标记不重复关闭旧 Work。
- Linux 受限 Workspace 补齐原生 `cherry-pick`，保留 `-C`、clone/import、凭据、端点和服务认领命令限制。
- Linux 双 owner／双 Space 验收入口、准确宿主进程身份探针、受保护慢 clone launcher、原页面浏览器脚本；UI 组件夹具等待真实 running Turn。

### 已取得的证据（各自范围）

- 最终生产逻辑冻结在 `source06.tar.gz`；Room 协作定向全量 race **369.884 秒通过**，Scion／适配器／协作 Runner 全包 race 通过；架构、Linux vet（`-composites=false`）、e2e 编译及 5 项受影响 Web 测试通过。
- `source07.tar.gz` **只改验收探针流程**，沿用同一 `teamx06` runtime；输入安全门禁 race **4.998 秒通过**，input bridge **14 项通过**。停止后恢复 candidate 门禁的工作区调整未再运行测试；这不是放行代码。
- 真实失败轮次已分别到达：两个真实 worker／前台工具并行、慢 clone 期间原周期 heartbeat、跨 Space claim 失效工具拒绝／取消结清、暂停后完整 hosted 重建保持原 Assignment、既有交付保持 ID／digest／commit 和原 Turn、两项依赖新产品副本的独立 unittest／原接受与 finish、后置集成由 ready 自动派发。
- 尚没有真实集成任务完成、准确最终集成版本的独立测试、三项完成后的自动归档及双 Space 浏览器完整通过证据。

### 未实施或未验收完成

1. **真实完整出口未完成（必做）**：以一个新隔离运行完整跑通两个并行 worker → 原 ready 自动集成 → 三份准确交付的独立测试 → 原技术接受／finish → 自动退役 → 双 Space 桌面／手机刷新、历史成员状态。必须同一最终候选通过。
2. **`cherry-pick` 的 Linux 真实集成效果未证实（必做）**：白名单与拒绝回归已通过，第六轮在集成前被输入门禁挡住；不得只用平台组件或两项依赖已完成代替。
3. **最新第七轮探针流程未验完（必做）**：先完成正式读取和成功 plan checkpoint，禁止与长前台工具批处理；两个 Alice 前台工具保持到 Bob 原生 claim 失效后再暂停，框架确认由原输入 owner 只读检查。最新一轮按用户要求中止，不计通过。
4. **正常暂停与在途输入须分别报告（必做）**：第六轮有 `awaiting_confirmation` 页、没有框架接收证明，原 `input_page_pending` 正确拒绝继续／Work 关闭。保留该失败轮原状态；不要清 pending、推进消费、伪造 receipt 或换 ID 重发。正常暂停探针应在实际确认之后执行。若续跑仍出现真正产品缺口，再沿原输入 owner 单独定位，不提前重做输入协议。
5. **常规 Linux 协作门禁最终移除尚未交付（最后做）**：停止时已恢复 `collaborationCandidate`；只有完整出口通过后，才移除内部候选开关，并同步 Scion／Workspace／Linux／tools 手册。当前这些手册继续保留 R4.1 的关闭说明。
6. **最新合并工作区整体一致性未验（必做）**：本轮期间存在并行的代码评审／准备和 UI 改动，曾临时不可编译。验收使用第一轮已编译快照叠加本轮必要差异；不能宣称当前整个 dirty 工作区或并行 P3／UI 已通过。续跑先固定最新完整源码，复核实际受影响消费者，再验证其候选；不覆盖并行工作。
7. 正式多用户发行、完整重新打包／安装升级、Mac／Linux 日常服务采用仍独立，本轮没有执行。

### 续跑材料

- 私有入口与各轮日志：`.local/scion-execution-r42-20261210/`；每轮 `*-result.json`、`*-objects.json`／远端保存的原 Room、成员、执行及 Session 记录用于追溯，失败不改写为成功。
- 最后 runtime：`teamx06`，SHA-256 `5cf0c8ce266e11099d0ddd5b9db568e2bcc462d26a4a1b960c7139b77b8d5008`。
- 最后完整生产逻辑快照：`source06.tar.gz`，SHA-256 `c642799ab45a232fff3d70474df88dce3644d57d738b09eb2eca54bd02ec3748`。
- 最后待复验探针快照：`source07.tar.gz`，SHA-256 `09b0e84d5f8ffa2575203535694327f28388b066ab1509cf7e0f2c21db87f503`；测试程序 `room07.test` SHA-256 `4a81134fcef99fdd60ba436a276950383cc90637910e8abd28acfa91638f46c6`。
- 原生固定组合：Linux amd64 standard、scn 0.1.33、Node 26.13.1、SRT 0.0.83、DSH 0.2.3-alpha.4。真实认证 Provider 是受控测试实现；两个 Space 独立复制同一个指定 Scion 测试账号，不冒充真实外部 SSO 或不同外部账号授权。
- 下文 opt-in 命令是可独立启动入口；只在全新的 output／Space／任务分支运行。操作者安装受保护 `bin/r42-slow-scn`；当前工作区候选装配显式 `collaborationCandidate=true`。重新准备隔离凭据，不依赖已收尾的旧实例，不把失败目录当成可直接重跑目录。

## 实现范围

沿 R4.1 的同一部署能力判断实施；曾在隔离候选中移除 `collaborationCandidate` 进行验证。由于完整出口尚未通过，停止本轮时恢复原内部 candidate 门禁，普通受限部署继续拒绝协作，正式开放留到续验通过后。受限部署仍须具有所选任务源的 Claims、Deliveries、WorkspaceVersion、隔离 Workspace、账号命令、成员目录命令、私有临时根、Agent 执行装配及真实 owner。创建、preflight、准备、启动、派发、恢复与 UI options 共用该判断；没有新增 Space 开关、任务执行层、维护循环、缓存或 native 回退。Git 与缺能力组合继续拒绝。

[Linux 入口](../../internal/room/collaboration_parallel_linux_real_test.go)和[多用户装配夹具](../../internal/room/collaboration_parallel_linux_fixture_test.go)使用正式 SpaceServer／SpaceRuntime、两个注册 owner 和独立 Space。只有身份 Provider 为受控实现；Scion、模型、DSH、SRT、wrapper 与工作副本均实际执行。写入限新建隔离 Epic／任务及任务分支，原 main 保持。

验收扩展包括：

- 原 ready 自动派发两个 worker，核对两个模型 Turn 与前台 Python 工具实际同时运行，分别暂停并核对进程及迟到写入。
- 另一 owner 的 Space 启动实际取消探针；通过受保护测试 launcher 在 SRT 内等待 25 秒再 exec 原 clone，并对其就绪输出施加受控反压，在原续租阈值验证同 Space 的真实 heartbeat。等待和反压是测试注入，不将其写成远端自然慢 clone；不缩短租约或改变生产预算。
- 原生释放认领后，原 Runner 必须关闭后续工具／checkpoint 准入、取消前台工具、结清并 reconcile、退役。另一 Space 的原 worker 继续其授权编码，不受影响。
- 暂停后完整关闭／重建 hosted 服务，保持原 Assignment 和暂停状态；已有交付再恢复，核对同一 delivery ID／digest／commit 与原 Turn，没有新模型回合。此入口是同一测试进程内的服务重建，不能代替独立进程强杀恢复证据。
- 两项依赖经新产品受管 clone 核对准确发布版本、独立 unittest 和原技术接受／finish；集成仅在原依赖完成后由 ready 自动派发，并核对准确依赖 commit、独立集成测试、归档与原页面。

## 归档恢复修正

真实候选发现：同一 Room 的所有 worker 退役后，`recoverCollaborationOpen` 找不到 prepared 执行，返回 `collaboration_prepared_execution_unavailable`，导致历史协作无法重新打开。修正在原恢复 owner：只有全部 Assignment 已归档、已有执行均满足 `CanArchive` 时，才恢复一份原已结清终态 Runner 作为既有协作标记；不重新挂载原 worker，不重建 Membership，不认领或核对已结清的业务。普通 activation 的准备门禁不变，尚未执行的准备记录和不可信结清继续拒绝。

新恢复出来的终态 Runner 仍须正常关闭。原 `Close` 对新对象再次调用 Stop／Settle，会查找已退役的 actor；现在以原 `CanArchive` 为条件，已确认终态结清时跳过对同一 actor 的重复结清和业务回执重写，仍保留原 Work 关闭及维护循环等待。第一次退役继续关闭原 Work；恢复的已归档终态标记由 Room 按原归档事实跳过重复 Work 关闭。未结清记录继续调用原结清链；submitted 不因编码结束而进入该分支。定向 race 回归分别覆盖 terminal 的三种状态、结清／未结清、Room 重启后不复活成员、回执不变和不重放原生操作。

## 早期失败与证据边界

第一轮在暂停核对中把 SRT 内 `os.getpid()` 直接交给宿主 `ps`，命中了无关的内核线程，误报子进程存活。探针现在在实际工具运行时，结合 `NSpid`、准确 cwd 和宿主启动身份记录对应进程；结清后核对同一宿主 incarnation，既不误认 PID 复用，也不向探针发现的 PID 发信号。原失败回执保留；旧认领先只读核对并在进程已结清后通过一次性操作者清理关闭，不补写成功。

第二轮已通过真实并行及暂停，但当前 Scion clone 成功时无 stdout，原反压条件未触发，因此没有计为通过。改用上述受保护 launcher；它不替换 Scion 业务，不修改租约、预算或执行边界。该轮原 owner 清理后，独立只读核对所有测试任务关闭且无 claim／submission。

第三轮已通过真实慢 clone 期间续租和跨 Space claim 失效结清，随后在重启时暴露上述全退役 Room 恢复缺口。原 open operation 的最终状态明确为 failed；探针也改为读取原 operation 的最终回执，避免只展示初始 running 状态。该轮原 owner 清理后，测试任务均已关闭、无 claim／submission。最终通过范围以新候选完整复跑为准。组件复验同时确认：跳过重复 actor 结清不能省略首次退役的原 Work 关闭，否则会阻塞自动后继派发。修正后归档恢复、后继派发与页面投影的定向 race 回归通过。

第四轮在派发前连续出现 whoami 业务退出及 8 秒核验超时，模型编码尚未开始。沙箱外同一指定程序的只读 identity 对照也曾耗时 7.82 秒，随后恢复到 0.053 秒，Issue 读取恢复到 0.294 秒；没有记录足以精确归因的原始 HTTP 失败信息，不把所有故障归结为 SRT 或账号权限。该轮原责任保持 stopping／unknown；在独立核对命令全部已结清、handoff 为零、无候选进程和原生 claim 身份后，执行一次性操作者清理，所有测试任务关闭且无 claim／submission。没有重放未知写入、伪造成功或放大预算。

第五轮已通过双 worker、慢准备续租、claim 失效结清、暂停重启、既有交付恢复和两项依赖的准确版本独立测试／完成，集成由原 ready 自动派发。随后真实模型发现 Linux Workspace 白名单漏掉 `cherry-pick`，请求在本地 args 准入时被拒绝，未触达 Scion 后端。补齐该原生命令，保留统一目录覆盖和凭据／端点限制；回归覆盖准确提交参数、帮助／abort 和 `cherry-pick -C` 拒绝，不添加命令翻译或 native 回退。该轮所有测试任务最终已关闭、无 claim／submission；两份已发布依赖分支保留，未合入 main。

该模型随后用了不合法的 checkpoint stage `blocked-changelog`，消息也带了不支持的字段；这些请求错误不构成身份损坏证据。验收任务指导补充原有合法 stage，不放宽业务校验。新的完整复跑须实际完成集成后才计为通过。

较宽组件回归还发现 UI 多任务夹具只等待两个 Assignment 预留，未等到两个阻塞式受控 worker 真正启动便退出，导致清理时缺少尚未建立的 agent.json。夹具现在等待原 handoff 和实际 running Turn；单项 race 重复三次通过。此修正不放宽产品准备／结清规则，也不为简单映射新增镜像测试。

## 验证与采用边界

本轮已停止，完整出口未通过。停止前通过原 Room end 控制结束两个 owner 的当前协作，再停止独立 unit；第七轮日志中的后续停止诊断是该用户控制的结果，驱动退出码 0 不代表验收通过。49 个本轮测试 Issue 均独立核对为 closed、无 claim／submission；424 份保留材料已扫描，未发现复制的真实凭据。证据取回并校验后，删除本机复制凭据及远端整个隔离目录；候选无进程残留。部分证据归档位于 `.local/scion-execution-r42-20261210/partial-evidence.tar.gz`，SHA-256 `4cc04407836132a8a2eef55b6c9f8dfd898165160676003c408b4eafb9b985f3`，停止及清理回执见同目录 `user-stop-controls.json`、`user-stop-cleanup.json`。现有 C5／R3／R4.1 中未受影响的安装、归档、命令隔离、未知写入规则、个人版 native 与 DSH 恢复证据按实际源码复用，不把旧结果重写为本轮通过。

Linux 日常服务与既有 Space 未参与此候选运行；停止前后 MainPID、启动时间、NRestarts、可执行路径和 unit 摘要保持一致。Mac 日常服务未安装或升级。源码实现、组件回归、真实平台／模型、浏览器、发行门槛和日常服务采用分别判断。

</details>
