# W3f.5 双用户私有 Worker 实机验收

2026-12-18。**最新严格复验通过**。六项任务均完成独立验收和自动结清。A 归档并撤权后，B 沿原派工继续交付。见[并行复查后的严格复验](#并行复查后的严格复验)。

12 月 17 日原严格流程未通过，补充验收通过。双方均成功更新原 Review。A 结清并撤权后旧设备被拒绝，B 继续交付。B 的原 Beta 在额外重启中被释放，重派后双方均完成独立验收和结清。六项任务中五项需人工核对原关闭请求。验收条件见[阶段计划](../COLLABORATION-EXTERNAL-WORKER-PLAN.zh.md#w3f-验证自助配对与用户隔离)。

## 12 月 17 日环境和边界

- 固定 TeamX `fcf38231` 的源码快照，避免混入并行开发的配对流程变更。真实交付复验加入下述两处修复，未覆盖后续 `6b94fa9a` 的配对流程。使用 Linux amd64 独立普通账号、独立数据目录和端口，复用宿主 SNI 和 Caddy 的系统信任链，临时精确域名经来源受限的桥接访问主服务。日常实例不参与。
- 使用[多用户 Linux 夹具](../../internal/room/collaboration_parallel_linux_fixture_test.go)和[严格交付夹具](../../internal/room/collaboration_code_archive_real_test.go)组合的测试进程。身份提供方受控，分别注册 A、B 并向独立 Chrome 159 上下文加载各自会话。使用生产多用户 Space、SRT、DSH 和 Scion 执行路径。未验证外部 IAM 登录和完整发行包安装。
- 两个 macOS arm64 Worker 运行于同一台 Mac，进程、设备密钥、状态和工作副本独立。经用户确认共用 Codex 0.178.0 登录，模型为 `gpt-6.1-sol`。两个 Space 各自配置同一隔离 Scion 作者账号，另用独立平台评审账号。隔离 Core、Hub 和 PostgreSQL 在 Mac，仅通过 SSH 回环转发连接 Linux 测试 HTTPS 前端。Worker 直接访问站点 HTTPS。
- 使用 `lead_review`，每台并发 1。沿用 [W3b.2](collaboration-external-worker-w3b-2.zh.md) 的 Alpha 返工、Beta 人工答复和集成任务，分别核对作者版本与合入版本、独立拉取测试和归档。平台审批、问题答复和最终授权由验收驱动按原流程执行。

## 浏览器与设备隔离

先用受控仓库单独核对实际网关。A 从「设置 → 协作」配对后，B 的列表为空，访问 A 的 Space 返回 403。B 配对后，使用自己的会话修改 A 的设备也返回 403。两台设备指纹前缀为 `58986205`、`dbb9c99f`。两端均通过 Codex 预检。重建服务后各自恢复一条原授权。A 解绑，原进程和沿用原设备目录的重连进程均被拒绝并以 1 退出。B 保持在线，随后单独解绑。本轮无在途任务。

## 严格交付的前置问题

- SRT 安装目录置于普通账号不可写的私有安装树，按要求清空能力并设置 no-new-privileges。Scion 测试 HTTPS 使用显式解析到回环的子域和同名证书。将公开 CA 置于只读授权目录，通过服务环境传递 `TEAMX_SCION_TLS_CA_FILE`。两位用户分别通过模型和 Scion 身份验证。
- 首次真实启动已准备 Epic 分支和工作副本，却停在 `lead_preparation`，记录显示 `lead_tool_missing`。追到[Lead 准备](../../internal/room/collaboration_lead.go)仍按多用户模式一律拒绝托管仓库，尚未进入工具绑定。没有 Assignment，核对无原生占用后关闭四个测试 Issue 并解绑。改为沿用[协作能力检查](../../internal/room/collaboration_deployment.go)，继续检查用户、隔离执行、平台能力、工作目录和原平台绑定。
- 修复后，A 的首个 Assignment 在发出源码前停下。原生状态干净，但 `scn clean --dry-run -x` 只列出服务端为 SRT 写入的 `.scionignore`。远程成员不在该目录启动本地 Agent 沙箱。[工作副本准备](../../internal/room/workspace.go)按成员传递挂载排除项，保留 Lead 的规则和现有文件。继续拒绝其他被忽略的输入，保留原始源码与上传校验。复验确认远程工作副本不再自动生成该文件。
- 下一轮 A 已收到源码，设备记录原操作失败，未建立线程。使用同一 Codex 配置单独探测，深层目录的 `thread/start` 返回 `-32603`，短临时目录成功。后续两台设备均用独立短目录。未确定是目录长度还是所在路径的其他差异。
- 上述两轮中止后，原输入均无接收证明。服务保留 `input_page_pending`、未结清的 Assignment 和占用，结束操作未能完成。没有篡改游标、手动补写证明或将这些轮次计入成功样本。

## 同仓库严格交付回执

Linux 测试程序、TeamX CLI、Mac Worker 的 SHA256 前缀分别为 `781c32f352db`、`136ddac3c99b`、`7b581845ec62`。使用 scn 0.1.33。A、B 共用基线 `c10ed524`，分别使用受保护的目标分支、不同 Epic 和不同源码子目录。下表为脱敏前缀。

| 用户 | 目标 | 设备 | Alpha Issue | Assignment | Codex 输入摘要 | 本地提交 | 发布请求 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| A | main | f800710c | 2 | 31ee043a | f8a662c3f8 | c164e826 | c057d9be |
| B | b-target | b411b34d | 6 | 02bd1c6d | f4942c1412 | c14616e8 | 03f3e339 |

1. 先配对 A。B 设备列表为空，跨 Space 读取返回 403。B 配对后，两端浏览器分别确认启动，均只有自己的设备。B 的浏览器驱动在保存成功回执后未退出，人工核对原回执及已启动的 Room，恢复驱动通知，未重复确认。两台 Worker 分别收到源码，原生回合均为 `end_turn`。按 [Codex 证明检查](../../internal/room/testdata/collaboration_codex_evidence.py)将每份原生回执与所属 Room、成员、Assignment 和已确认的输入页比对，各匹配一份。
2. 提交阶段出现 `sandbox_supervision`，两条受管提交状态均为 `unknown`。只读核对原工作副本后，以两位用户各自的会话调用核对执行权和继续。服务确认两条原提交为 `committed`。发布阶段再次出现监督失败。浏览器触发核对原操作，未得到已解决回执。用各自的 `scn land --status` 核对原请求，两次都为 `unknown`，任务分支仍在基线。没有证据证明写入未发生，未重发。尚未定位监督失败发生在哪个原生命令。
3. 在发布受阻且各占用 1 个名额时，停止流程驱动，在同一测试进程内关闭并重建多用户服务。两个 Space 的服务代际均变化。夹具在切换时仍接受 HTTP 请求，原 Worker 均收到授权拒绝并退出。人工用原设备目录重启两端，无需重新配对。浏览器重新确认各自在线、预检通过。比对重启前后 Room 实例、Assignment、设备绑定、原发布请求和占用，均一致。仅验证了手动重连，未证明自动重连。
4. 重启后原生结果仍未知，传输记录无合入请求。两端结束操作均返回 409 `code_outcome_unknown`，保留 `archive-final-cleanup`、`stopping`、原生占用和设备名额各 1。虽然本地回合已停止，Assignment 仍未归档。没有强制释放、关闭占用中的 Issue 或撤销在途设备。

因此两端均缺少 Alpha 返工、Beta 答复、作者和合入版本独立验收、最终拉取及结清证据。也未验证 A 结清后撤权、拒绝旧凭据时 B 继续交付。空闲设备验证不能替代这些步骤。Go 夹具退出成功仅表示服务正常退出。

## 收尾与后续核对

原请求、工作副本元数据、浏览器记录和原设备状态保存在本机私有验收目录。服务回执归档 SHA256 前缀为 `c338cb44a02c`。原生夹具数据保留在停机的隔离环境中。继续诊断时先对照原发布请求与原生记录，分段测量隔离命令和跨机 Scion 调用耗时。不得根据分支未推进推断原请求可重发。完整复验需单独记录新样本。

已停止测试进程、SSH 转发、桥接、回滚定时器及隔离 Core、Hub 和 PostgreSQL，清理临时登录副本、Linux 测试账号和测试目录。网关配置逐字节恢复，日常站点首页返回 303，Linux 日常服务 PID 未变。Mac 和 Linux 日常服务均未升级。

## 发布故障复核

复核了归档摘要、两份发布标记、原生状态回执和 Core 日志。Core 的两条 `CreateChangeset` 分别匹配原请求的完整 `ExpectedHead`。两份标记证明[发布前检查](../../internal/app/builtinplatforms/scion/code_publication.go)已通过。标记在调用 `land` 前写入，不能证明命令已启动或服务端已收到请求。归档中的 `publication_inspect/outcome_unknown` 是通用失败记录，最终的 `scion_remote/unavailable` 来自工作副本检查。两者都不足以定位首次监督失败。传输夹具统计的是合入请求。

优先验证调度超时。以下时间为 UTC，取自 Linux 归档文件修改时间。

| 用户 | 保存恢复回执 | 写入发布标记 | 间隔 |
| --- | --- | --- | --- |
| A | 12:33:40.492 | 12:33:59.673 | 19.181 秒 |
| B | 12:33:40.184 | 12:33:59.681 | 19.497 秒 |

[Room 调度](../../internal/room/collaboration_dispatch.go)和[自动推进](../../internal/app/collaboration/code_advance.go)均限制为 20 秒。[发布](../../internal/app/collaboration/code_publication.go)内部的 45 秒无法延长父级期限。本地临时组件探针从 `AdvanceCode` 进入替代仓库的 `Publish` 时剩余 19.94 秒，模拟超时后保留原请求供核对。恢复回执保存时间与调度起点可能不同，不能据表推算当时剩余时间。

后续完整 Room 复验时开启 `TEAMX_COLLABORATION_TIMING=1`，按 Assignment 和调度起点关联平台耗时。每次[工作副本调用](../../internal/app/builtinplatforms/scion/workspace.go)还会先执行 `--version` 和 `whoami`，两者共用最多 8 秒。需分别记录这两步和业务命令的剩余时限、耗时、取消原因与监督阶段，不记录参数、环境或原始输出。[监督器](../../internal/agent/srt/command_supervisor.mjs)将初始化、子进程回执、桥接检查和清理异常统一映射为 `sandbox_supervision`。原归档缺少分段记录，尚不能确认超时或具体失败命令。

## 12 月 17 日发布阶段实机复现

**20 秒时限可复现两路监督失败和原生 `unknown`。** 原轮没有分段日志，无法追认当时各自中断在哪条命令。W3f.5 整体验收仍未通过。

使用上轮固定源码、同一 TeamX helper、scn 0.1.33 和新建的隔离 Core、Hub、PostgreSQL。临时 Go 测试在 Linux 普通账号下并行运行两套 SRT 命令环境，同仓库不同任务分支，共用隔离作者。调用真实的工作副本检查、Scion 发布与只读核对，按生产顺序执行版本和身份验证。测试程序显式设置外层时限，计时从提交后的工作副本复查开始。每组使用新仓库和新请求。

| 计入的操作 | 测试时限 | A | B |
| --- | --- | --- | --- |
| 工作副本复查、发布及核对 | 20 秒 | 20.03 秒超时 | 20.04 秒超时 |
| 同上 | 45 秒 | 27.46 秒通过 | 27.99 秒通过 |
| 另加 Epic、子任务列表、任务详情三次真实读取 | 20 秒 | 20.05 秒超时 | 20.57 秒超时 |
| 同上 | 45 秒 | 32.83 秒通过 | 31.88 秒通过 |

- 第一组两笔已落地，核对 `status` 前的 `whoami` 只剩 330 和 401 毫秒。两次均记录 `sandbox_supervision` 和 `context deadline exceeded`。另开只读核对，两笔均确认原版本。
- 第三组进入 `land` 的版本检查时只剩 1.06 和 1.37 秒。A 在 `whoami` 超时，B 开始执行 `land` 时只剩 313 毫秒。两端均记录监督失败和 `publication_land: timeout`，按原请求查询均为 `unknown`。没有重发。两组对照只调整测试时限，均核对到预期分支和完整提交。
- 三次读取模拟[写入准入](../../internal/app/collaboration/code_publication.go)的调用成本，未验证实际任务占用和授权。此次没有运行 Room 调度、网关、Codex Worker、评审和结清。45 秒仅用于对照，尚未验证完整交付所需时限。

新回执归档 SHA256 前缀为 `971ca890236f`。已核对 8 份发布标记与 Core 日志。已停止测试服务和回环转发，删除临时账号、安装副本和测试凭据。原两笔请求未动，日常网关和服务未变更。

## 12 月 17 日减少重复沙箱启动

在同一台 Linux 主机上交替运行 12 对相同的 `teamx-scion --version`，直接执行中位数 14.5 毫秒，经过 SRT 为 434.6 毫秒。差值包含策略准入、进程和代理启动、回执验证与清理。身份校验只需要临时目录，业务命令还可能需要工作副本权限。长期共用一个可写沙箱会改变授权和进程结清边界。

本次将复用范围限定为[一次仓库操作](../../internal/app/builtinplatforms/scion/code_preparation.go)内成功的版本和身份核验。每次核对程序路径和本次凭据副本的摘要，保留每条业务命令的独立沙箱、平台绑定检查及写后核对。并行读取共享核验，新的调用重新验证。发布样本中，每路 `--version` 和 `whoami` 各从 19 次降至 5 次，16 条业务命令全部保留，合计从 54 次降至 26 次。

下表为三轮交替实测，单位为秒。每轮先用旧实现测完整耗时，再跑新实现。测试程序分别设置 45 秒和 20 秒外层时限，生产时限不变。每组重新建仓，两路同时发布不同任务分支。

| 轮次 | A 优化前 | A 优化后 | B 优化前 | B 优化后 |
| --- | ---: | ---: | ---: | ---: |
| 1 | 32.38 | 17.06 | 32.63 | 18.30 |
| 2 | 32.21 | 18.11 | 32.11 | 18.24 |
| 3 | 32.47 | 18.40 | 32.59 | 18.23 |

六个样本的中位数从 32.42 秒降至 18.24 秒，下降约 44%。测试通过临时 Go overlay 调用当前仓库的 Scion 适配器，分别绑定工作副本复查和发布操作。使用生产 SRT、真实 CLI 和独立 Core／Hub，三次任务读取通过测试夹具执行。计时截止到发布回执及远程分支核对，未包含 Room 最后的执行权复核。最慢样本只剩 1.60 秒，不能据此判断整轮稳定通过。

另用新仓库在发布后追加一次真实任务详情读取，模拟最后一次读取成本。A、B 分别在 18.57 和 18.83 秒内完成。该测量没有执行实际占用校验，W3f.5 完整验收仍待复跑。三轮对照和补测共 14 个新请求，逐个核对 Core 日志，均只有一次对应分支落地且完整提交匹配。新回执归档 SHA256 前缀为 `e3fa0abd3a67`，临时账号、转发、服务及登录副本已清理。

## 12 月 18 日双用户真实协作复验

沿用上述固定快照、两处多用户修复和两台共用登录的 Mac Worker。通过 Go overlay 引入本轮 Scion 的 workspace.go 和 code_preparation.go。Linux 测试程序和 Worker 的 SHA256 前缀分别为 `9859184fab5c`、`7b581845ec62`。本轮使用独立 Caddy 2.11.9、测试 CA 和 SSH 回环转发。浏览器和 Worker 经 HTTPS 接入。A 配对后 B 列表为空，跨 Space 请求返回 403，随后 B 独立配对。未覆盖新版配对流程和公网链路。

同仓库两条任务线分别运行真实 Codex。两位 Lead 检查首版后正式要求返工，Worker 在原 Assignment 上提交修订版。下表记录 Room 调度耗时，单位为秒。四次发布的完整提交均与 Core 落地日志匹配。

| 用户 | 首版发布 | 返工发布 | 首版 Review 写入开始 | 返工 Review 写入开始 | 返工写入前剩余预算 |
| --- | ---: | ---: | ---: | ---: | ---: |
| A | 17.99 | 18.00 | 11.65 | 19.12 | 0.88 |
| B | 18.44 | 19.28 | 11.79 | 19.38 | 0.62 |

- 首版 Review #1、#2 均已保存。最后一次执行权核对在第 19.57 和 19.54 秒开始，超时后保留了已确认的写入。人工通过正式核对和继续接口恢复，未重发，两边均完成首版交付。
- 返工时，[协作层](../../internal/app/collaboration/code_review.go)和 [Scion 适配器](../../internal/app/builtinplatforms/scion/code_review.go)分别读取 Review 和目标分支，两轮读取合计约 7.4 秒。另有写前源分支、工作副本和执行权检查。两次写入均记录 `sandbox_supervision`，调度分别在 20.06 和 22.03 秒结束。计时包含沙箱、CLI 和跨机调用，无法单独归因于服务器或文件量。
- 浏览器触发原操作核对后，A、B 更新请求（前缀 `9477817755da`、`5df8f8616b8e`）仍为 `unknown`。两次独立只读查询均得到相同结果，两份 Review 仍是第 1 版且指向各自首版提交。未重发或强制结清。此次未到达重启、合入、最终验收或撤权阶段。

首版从开始写入到最后一次执行权核对开始已需约 7.8 秒，仅省一轮约 3.7 秒的读取仍有超时风险。

私有回执归档 SHA256 前缀为 `395c9729b231`，含两笔原请求、原生查询、执行记录、四份发布标记及分段计时。隔离服务和转发已停止，测试账号、安装副本及临时凭据已清理。日常网关、Mac 和 Linux 服务未变更。

## 12 月 18 日减少 Review 重复核验

两次候选版本读取之间还会检查工作副本、任务范围和执行权。协作层需要尽早发现冲突，适配器需要在写前复核最新候选版本。两次均保留。更新时，适配器用一份完整分支列表核对源分支与目标分支。仓库和 Review 共用列表校验，拒绝截断、重复分支、空名称和无效版本。写后重新读取原请求状态、Review 和分支，核对结果后再检查执行权。

托管隔离环境下，[Review 适配器](../../internal/app/builtinplatforms/scion/code_review.go)在一次创建、更新、读取或原请求核对内复用成功的版本和身份核验。程序路径、账号、配置或凭据摘要改变时重新验证。每次独立操作重新开始，私有凭据副本和业务命令沙箱仍逐次创建和清理。未修改生产时限或自动重试写入的规则。

计时夹具在 Linux 隔离账号中运行 SRT 和真实 Scion CLI，通过 SSH 回环连接独立 Core、Hub 和 PostgreSQL。每组在新仓库内双路并行，分别占用真实任务、发布首版、创建 Review、发布修订版并更新同一 Review。计时从读取已发布分支到写后复核执行权，包含工作副本检查、任务读取、原生写入及回执核对。夹具按调用顺序执行两次任务读取，未运行 Room 的完整调度和依赖判断。旧版对照用 45 秒测完整耗时，新版保持 20 秒。各组的仓库操作均包含上轮优化。

每轮先跑新版，再跑旧版。下表单位为秒，单元格按 A、B 排列。首轮后将分支列表校验合并到仓库与 Review 的共享实现，后两轮新版使用最终实现。

| 轮次 | 首版优化前 | 首版优化后 | 返工优化前 | 返工优化后 |
| --- | --- | --- | --- | --- |
| 1 | 19.75 / 18.89 | 14.50 / 14.50 | 26.45 / 26.42 | 17.86 / 18.04 |
| 2 | 19.55 / 20.31 | 14.24 / 14.77 | 26.23 / 27.11 | 17.86 / 17.46 |
| 3 | 19.37 / 19.28 | 14.67 / 14.51 | 25.49 / 26.40 | 17.96 / 18.04 |
| 六个样本的中位数 | 19.46 | 14.51 | 26.41 | 17.91 |

首版中位数下降约 25%，返工下降约 32%。仅计 Review 和执行权核对，首版沙箱启动次数从 21 降至 11，返工从 33 降至 16。再计入同一时段内读取分支、检查工作副本和读取任务的 13 次启动，首版共 34 → 24 次，返工共 46 → 29 次。新版 12 次操作全部确认，最慢一次距 20 秒上限只剩 1.96 秒。

已逐笔核对 24 份回执与 Core 发布记录、Hub Review 编号及原请求。每份修订版均沿用首版 Review，指向新的完整提交，版本号从 1 变为 2。私有回执归档 SHA256 前缀为 `cdc79975a754`。Scion 包、架构测试和相关 Room、协作、平台定向 race 测试通过。已停止隔离服务和转发，清理临时账号、安装副本及凭据。日常实例未升级。

本轮均使用新仓库和新请求，未重发此前结果未知的两笔更新。下一步用完整双用户 Room、真实 Codex Worker 复验，继续检查返工、重启、独立验收、结清及单方撤权后的交付。

## 12 月 18 日 Review 优化后双用户实机复验

沿用固定快照和两处部署修复，叠加 Scion 命令、工作副本、读取、准备、Review 和身份核验优化。Linux 测试程序 SHA256 前缀为 `0cf4bfdb161a`。本轮使用独立 Caddy、测试 CA 和 SSH 回环转发，不改日常网关。受控登录、真实 SRT、双 Codex Worker 和隔离 Scion 服务沿用前述边界，未覆盖新版配对流程。先配对 A 时 B 的设备列表为空，跨 Space 请求返回 403。

| Alpha 阶段（秒） | A | B |
| --- | ---: | ---: |
| 首版发布 | 17.80 | 18.30 |
| 创建 Review | 15.77 | 15.36 |
| 返工发布 | 18.42 | 18.57 |
| 更新原 Review | 18.72 | 18.40 |

双方首轮独立检查均真实失败，正式返工后各自沿用原 Review，版本从 1 变为 2。四次 Review 均直接确认，未重发历史未知请求。最慢一次只剩约 1.28 秒余量。

- 两人的 Beta 均暂停等待人工答复时重启，使用原设备目录手动重连，继续原任务。先答复 A，B 保持暂停。A 的三项任务均通过作者版本和实际合入版本独立验收，最终授权模拟响应丢失。独立拉取 `main` 的 `c149a9149fcc…` 并通过 3 项测试，核对 5 份 Codex 回执，全部归档且占用为零。解除 A 绑定后原连接退出，旧凭据重连失败，B 仍在线。
- 撤权后答复 B，原 Beta 已发布并创建 Review #5。原观察脚本等待超过 1500 秒，随后受控登录过期。为恢复登录额外重启时，该任务已在等待评审，未暂停。[Runner.Close](../../internal/app/collaboration/execution.go) 释放了任务，原执行已归档，Review #5 仍开放、未合入。服务为同一任务重新派工。后续在会话有效时走受控登录回调，核对原用户和 Space，可避免为登录重启。
- 重派的 Beta 再次答复后，验收操作员在界面仍提示需要处理时暂停，恰逢发布前读取。确认回执为 `not_applied` 后通过任务留言请 Worker 重新提交同一提交，Review #6 已审批并合入。浏览器脚本个别退出卡住，依已保存的操作结果恢复观察，未重做已生效操作。

### 严格脚本和补充核验

A 通过原严格脚本的最终断言。B 的原脚本超时，重派后 3 个任务对应 4 次派工，不能按原脚本的 3 次派工通过。补充核验先检查 4 次派工全部归档、6 份 Codex 回执分别归属 4 个独立线程，以及原 Beta 已释放且无合入、无关闭。再对 3 个已完成任务沿用原断言，核对原审批、作者和实际合入版本的独立验收、集成依赖、模拟响应丢失后的同一最终授权。独立拉取 `b-target` 的 `c1b4042e09f7…`，通过 3 项测试。结清期间测试连接脚本到期，使用 B 原设备再次手动重连。B 占用归零后解除绑定，设备列表为空。

两端从创建任务到最终核验分别约 25 分 37 秒和 48 分钟，包含等待另一端、人工干预和 B 重派。9 次成功发布的中位数为 17.45 秒，9 次 Review 的中位数为 15.20 秒。逐笔匹配 Core 的 9 个完整提交，传输记录中 6 个合入请求各写入一次。服务日志共 6 次 `close_task`。

### 下一处耗时集中在结清

[结清调度](../../internal/app/collaboration/code_advance.go)的长步骤预算为 20 秒。本轮未调整生产超时。

- A 三项和 B 的 Alpha、集成共五项，`close_task` 均成功。关闭后核对 Review，再开始查询 `issue` 时已用 18.31–19.96 秒，五次调度均在 20.01–20.06 秒失败。浏览器分别选择「核对原操作」，同一请求由 `pending` 变为 `applied`，最终均确认来源已关闭、结果已验证、本地已结清。没有重复关闭。
- B 重派的 Beta 在 17.61 秒开始查询 `issue` 并成功，下一次 `review_status` 复查超时。此时来源已关闭，下一轮自动复查用时 13.75 秒，无需人工介入。
- 下一步优先验证能否在 [Scion 关闭确认已持久化](../../internal/app/builtinplatforms/scion/code_authority.go)后，将只读核对和[合入结果复查](../../internal/app/collaboration/code_completion.go)分到后续调度。保留关闭时间线、版本、目标分支、依赖祖先和权限检查。缺少确认时仍须保留原请求，禁止重发。复验时在受控会话过期前重新登录，去掉额外重启和非计划暂停，检查双方能否按原派工自动结清。

私有服务回执归档 SHA256 前缀为 `ad7ef840ce68`，另存浏览器操作和原生服务记录。已停止隔离服务和转发，清理临时账号、安装副本、设备凭据及测试密钥。Linux 日常服务仍为 active，Mac、Linux 日常服务均未升级。

## 分轮结清复验

12 月 18 日，使用 `46a5ec37` 加工作区配对、Worker 和结清改动。Linux 测试程序和 Mac Worker 的 SHA256 前缀分别为 `0411adfd8301`、`fb9d066d5caa`。隔离 Linux 普通账号运行真实服务，使用受控测试登录、两套浏览器会话、真实 DSH、两台独立目录的 Mac Codex Worker 和同仓库 Scion 0.1.33。两台 Worker 共用测试模型账号，设备和 TeamX 身份独立。

首次启动时 A 已开启分支保护，B 的 Epic 准备未确认，没有派工。停止该轮，未重发未决写入。重新创建隔离环境，等双方 Epic 分支就绪后、首次发布前启用保护。浏览器按实际选项定位问题。保留原返工、派工次数和归档断言。

- 双方自助配对，B 在配对前看不到 A 的设备，访问 A 的 Space 返回 403。计划内重启后两端以原身份重连，Beta 保留原派工。网页答复 A 后 B 仍暂停。
- A 在原 Review 返工，三个原派工全部归档。独立拉取最终版本后 3 项测试通过，设备占用归零。撤权后原连接退出，旧凭据重连被拒，B 保持在线并继续交付原 Beta。
- B 的 Lead 已识别 Epic 要求 `ALPHA_V2`，却将差异留到合入后处理。作者版本和合入结果都按 `ALPHA` 验收，独立拉取 Epic 确认实现和测试仍为 `ALPHA`。缺少原 Review 返工，严格验收已失败。
- 我未在计划内重启后 15 分钟内续登，B 的观察脚本收到 HTTP 404。未额外重启或重派。补验依据持久回执核对原 Beta 的 Review、版本和提交后，由独立账号审批一次。TeamX 随后记录合入结果未知，要求核对原操作。只读查询显示 Review 仍开放，Epic 仍指向 Alpha。B 未完成 Beta 和最终集成，也未执行末次解绑。

### 关闭后的只读核对

保留每轮 20 秒预算。下表为服务调度耗时，单位为秒。四项各调用一次 `close_task`，均有作者版本和合入结果验收、关闭确认和归档回执，无需人工核对关闭。B 的 Beta 未进入关闭阶段。

| 任务 | 关闭 | 只读核对 | 合入结果复查 |
|---|---:|---:|---:|
| A Alpha | 16.41 | 3.29 | 11.12 |
| A Beta | 16.10 | 3.54 | 11.09 |
| A 集成 | 17.80 | 3.12 | 12.31 |
| B Alpha | 17.18 | 3.67 | 11.04 |

### 合入请求冲突

A、B 的 Beta 对不同 Review（#3、#5）使用了同一个 `merge-beta-1`。传输层按请求 ID 计数为 2，唯一性断言失败。Hub 共记录四次落地，#3 一次，#5 零次。不能把两次请求计作同一 Review 重复落地。[Scion 合入与恢复](../../internal/app/builtinplatforms/scion/code_merge.go)直接传递请求 ID，并在查询操作状态时核对 Review 编号。优先用同仓库、不同 Review、同名请求复现，核实平台幂等范围及原操作恢复行为。另需修正测试登录续期和 Alpha 返工判据，再复跑完整流程。

私有回执归档 SHA256 前缀为 `7abbab848948`。已停止隔离实例和转发，清理临时账号、设备目录和密钥。Linux 日常服务保持原进程，Mac 和 Linux 日常服务均未升级。

## 12 月 18 日同名合入与验收修正

- 上轮 Hub 数据库副本中，`merge-beta-1` 只有 #3 的成功回执。隔离 Hub 源码 `c1af3615` 的 `0050_review_write_operations.sql` 用 `(repo, actor, request_id)` 作主键。`begin_review_write_op` 对有效期内同键、不同载荷返回 `KeyReused`。A、B 共用平台账号，Review 编号无法隔离同名请求。
- [真实 Hub 对照](../../internal/app/builtinplatforms/scion/code_retained_real_test.go)在同一仓库、同一平台账号下对两个 Review 使用同名本地操作。旧版首笔成功，第二笔未收到供丢包测试使用的成功响应。新版两笔均成功，第二笔丢弃成功响应后重建适配器，按私有记录查回原结果。每笔只发送一次，独立拉取验证实际版本。旧记录沿用保存的 ID，只读核对。
- B 的存档摘录明确把已知缺陷推迟到合入后。[Lead 指引](../../internal/app/builtinplatforms/scion/guidance/managed-code.md)要求从任务和适用的 Epic 要求确定预期，明确未满足时在合入前记录失败、要求返工。[验收驱动](../../internal/room/testdata/collaboration_merge_m4_real.py)把 Alpha 要求明确到本任务，在平台审批前核对原派工、原 Review 和失败证据。回放上轮归档，A 通过，B 被拦截。
- 双用户隔离夹具在计划重启后立即续登，之后每 8 分钟通过测试身份提供方重新登录两个账号。核对用户和 Space 后原子替换私有会话文件。观察脚本每次请求重新读取，浏览器撤权前重新加载当前会话。未修改产品登录期限。

## 同名请求修复后复验

2026-12-18，严格验收未通过。使用当前工作树的隔离 Linux 测试程序、CLI、Mac Worker，SHA256 前缀分别为 `3dc15d8c0fd8`、`5e0ae629220e`、`36bef8672ffd`。两个 Worker 在同一台 Mac 使用独立短目录，Codex 0.178.0，模型 `gpt-6.1-sol`。私有回执包 SHA256 前缀为 `888de77c6860`。

首次改动夹具时漏掉了重启后恢复 Space 的步骤，续登成功后业务请求仍返回 503。该轮停止。新一轮重新建立隔离仓库、账号和设备，重启后先调用 `f.owner(name, false)` 恢复原 Space，再核对身份和更新会话。后续续登仅调用 `hostedLogin`。这部分在本地双用户验收夹具中实现，仓库内单用户驱动不管理这组登录。

| 用户与任务 | 原派工前缀 | Review 与版本 | 合入结果前缀 | 关闭 / 核对 / 结果复查（秒） |
|---|---|---|---|---|
| A Alpha | 1f1b1f4a | #1 v1 → v2 | c1a2a68bbc | 17.05 / 3.56 / 10.90 |
| A Beta | edf4a79f | #3 v1 | c1ebc55491 | 15.71 / 3.18 / 10.77 |
| A 集成 | 9a0e1952 | #4 v1 | c1c83a76fb | 20.01 超时，关闭未确认 |
| B Alpha | 0dfdc57a | #2 v1 → v2 | c110723749 | 18.98 / 3.62 / 11.61 |
| B Beta | 99f15b6b | #5 v1 | c19275a585 | 16.40 / 3.61 / 10.85 |
| B 集成 | 652e8928 | #6 v1 | c117692cd7 | 17.93 / 3.43 / 12.23 |

- 自助配对和跨 Space 403 通过。两位 Lead 均记录首版独立检查失败并正式要求返工。双方暂停后计划内重启一次，两端按原设备重连，原派工保留。A 网页答复后只读核对 B 仍暂停，原问题待答。
- B 的 Lead 在聊天中转述原问题，没有正式发布。验收使用测试用户身份通过 `publish_question` 发布原问题一次。A 的“暂不授权”由单独的浏览器驱动点击，随后沿用原卡片授权。常开设备页轮询使用旧会话时仍出现 404，观察端和新开操作页使用续登后的会话。
- 双方的 25 分钟观察脚本均到时退出。补验读取原派工、Codex 证明、审批和授权继续，不重派或重复写入。A 关闭未决，因此没有先撤权，单独放行 B 回答原问题。B 三项归档、占用归零，浏览器解绑后连接退出。不能据此认定 A 结清撤权后 B 继续交付通过。
- Hub 六次落地，传输层六个原生合入 ID 各写一次。两位 Lead 这次的 Beta 操作 ID 不同，同名冲突由前述真实 Hub 对照验证。两条目标分支各自独立拉取并比对最终版本，均通过 3 项测试。
- A 最终集成在 19.665 秒时才开始唯一一次 `close_task`，约 0.342 秒后超时。两次独立只读查询均显示 Issue #8 仍开放。无持久成功确认，原操作保持 `pending`，未重发。服务退出时报 `code_merge_completion_pending`。停止隔离实例并清理临时账号、密钥、设备及转发，未升级日常服务。
- 下轮优先处理关闭写入前的时间不足。保留每轮 20 秒、合入结果和依赖祖先检查、原权限与未知写入恢复边界。另需将 B 等待 A 撤权的时间与实际执行观察分开记录，并确认 Lead 正式发布原问题。

## 并行复查后的严格复验

2026-12-18，使用当前工作树构建的 Linux 隔离测试程序、CLI 和 Mac Worker，SHA256 前缀分别为 `9d50056c412d`、`b60ae1cb26ef`、`18f5b9ad0d1e`。两个 Worker 在同一台 Mac 使用独立设备目录，Codex 0.178.0，模型 `gpt-6.1-sol`。使用测试身份提供方、生产多用户 Space 和 SRT、真实 DSH、隔离 Scion Core 与 Hub、独立评审账号。Mac 上的 Caddy 经 SSH 回环转发接入隔离 Linux 服务。私有回执包 SHA256 前缀为 `fd9d649b397a`。

[合入复查](../../internal/app/collaboration/code_result.go)并行读取原合入回执和任务范围。[Scion 计时](../../internal/app/builtinplatforms/scion/tasks.go)分别记录根任务和子任务读取。A 集成在第 0.014 秒开始读根任务，第 0.016 秒开始查合入状态，第 2.118 秒完成子任务读取。仍检查两个父版本、当前目标、两项依赖祖先和关闭权限。保留每轮 20 秒预算和未知结果的只读恢复规则。表中时间均为秒，起点是关闭所在调度轮次的开始。

| 任务 | 原派工前缀 | Review | 合入结果前缀 | 发起关闭 | 关闭调用 | 整轮 |
|---|---|---|---|---:|---:|---:|
| A Alpha | 6a127b99 | #1 v1 → v2 | c1a01dbaf8 | 14.872 | 1.085 | 15.966 |
| A Beta | 87bf9714 | #3 v1 | c15aab7d3f | 13.147 | 1.088 | 14.245 |
| A 集成 | 780322ed | #4 v1 | c10a6b80bd | 14.992 | 0.970 | 15.971 |
| B Alpha | a809c63f | #2 v1 → v2 | c1be1e9ffa | 14.592 | 1.022 | 15.633 |
| B Beta | 9fa2faf2 | #5 v1 | c1cc72efba | 13.603 | 0.966 | 14.581 |
| B 集成 | 9fb632cd | #6 v1 | c10625bd7c | 15.101 | 1.005 | 16.118 |

- 两位 Lead 在原 Review 上要求返工，首版失败证据和新版交付关系完整。六项均有作者版本和实际合入版本的独立执行通过记录。六个原生合入请求各发送一次，Hub 六次落地版本均与回执一致。每项仅发起一次 `close_task`，由服务核对并归档。两条目标分支独立拉取后各通过 3 项测试。
- 自助配对、跨 Space 403 通过。[Lead 定向消息](../../internal/room/agent_read_views.go)提供带原 Assignment 和问题引用的发布命令。双方均在网页答复前已有原问题发布序号，无人工补发。计划重启时两端进程退出，夹具用原设备目录重新拉起，指纹和派工不变。未验证进程自行重连。
- A 答复后，单独读取 B 的实时状态，确认仍暂停、原问题待答。A 三项归档、占用归零后网页解绑，当前连接退出，旧设备重连被拒绝。B 仍在线，随后才答复原问题、继续原 Beta、交付最终集成并结清，最后网页解绑。
- 本地双用户夹具独立记录计划等待，实际执行观察仍限 1500 秒。A 执行观察 1289.81 秒，另等重启协调 19.54 秒。B 执行观察 1278.29 秒，另等重启协调 19.03 秒、A 撤权 707.89 秒。常开设置页每 15 秒同步最新测试会话，三次定时续登后均未记录 404。单用户驱动只增加答复前的发布序号检查。产品登录期限未改。
- 初次启动时隔离程序未在进程启动前加载测试 CA，Scion 校验失败，尚未派工。给隔离进程配置测试信任链后重建测试 Space。验收结束后已停止隔离服务、Hub、Core、PostgreSQL、网关及转发，清理临时账号、凭据和设备目录。Mac 和 Linux 日常服务均未升级。此次结果为单轮实机证据。

## 复验入口

[Lead 与隔离命令](../../internal/room/collaboration_deployment_integration_test.go)覆盖能力缺失和齐备两种情况。[成员工作副本](../../internal/room/workspace_backend_integration_test.go)核对首次准备和重新打开时，远程、同机成员的挂载排除规则各自独立。

```sh
go test -race -count=1 ./internal/app/collaboration ./internal/room -run '^Test(CodeCompletion.*|CodeResult.*|CodeFinal.*|FinalScope.*|ReviewedServiceCompletion|CodeAutomatic.*|CollaborationLeadOriginalQuestionAndReply|CollaborationQuestion.*|CollaborationCoordination.*|CollaborationAttention.*)$'
go test -count=1 ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/architecture
go test -race -count=1 ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/app/collaboration ./internal/room -run 'Test(ReviewVerificationScope|ScionRepositoryVerificationScope|CodeReview|ProfileEvidence|CodePreparation|CodeMerge|CollaborationLiveReviewCreate|CollaborationSubmissionManagedWorker|ScionIsolatedPreparedAccountHTTPSettlement|PreparedAccountQueryRetainsCall|PreparedTaskSourcePermission)'
go test -race -tags integration ./internal/room -count=1 -run '^Test(WorkspaceOpaque|WorkspaceBackend|ScionRestrictedWorkspace|CollaborationCandidate|SharedHostTools|CollaborationLead|PrivateRemoteCollaboration|PrivateWorkerRouting|RemoteMultiDeviceRecovery)'
go test ./internal/architecture ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./internal/workspace/scion
```
