# Agent 执行中输入 L3：安装交付与 Linux SRT

日期：2026-12-09。对应[运行中输入方案](../AGENT-RUNNING-INPUT-PLAN.zh.md)的 L3。L3 隔离验收通过；随后本地 macOS 日常服务完成采用与定向恢复，见末节。日常 Linux 服务未升级。

## 交付改动

- 生产 `packaging/dsh` 固定 `@deepseek-ai/dsh@0.2.3-alpha.4`。复用 L0 已验收闭包，移除探针专用依赖；726 个 npm 包保留官方 registry URL 和完整性锁。官方 DSH tarball、发布 tag 的 `da0d9842537f4ce472691d53ad9467eaa5a0b0a8`、源锁与许可证摘要已复核。
- 包内 Node 固定 `26.13.1`，npm `11.20.0`；四个目标归档的 SHA-256 取自同一官方 SHASUMS 文件，更新完整 Node 许可证。DSH 的 `^24.22.3 || >=26.13.1` 要求由打包预检执行；普通模型探针版本同步到新包。
- 安装包入口为 `bin/dsh`。能力识别增加该启动器的准确字节摘要校验，再解析同一产物中的 DSH package／公开消息模块；不执行 shell 解析、全局搜索或增加每 turn 能力探针。修改过的启动器及未知 DSH 版本保留原读取／调度路径。
- Linux Node 26 增加 `libatomic1` 前置依赖；已对齐交付清单、SRT 宿主库说明和部署文档。SRT 监督脚本原来只接受 Node `24.22.2`，现精确保留该版本并加入本次 `26.13.1`。未允许任意 Node，未放宽命名空间、网络、私有目录、执行绑定或 Session 兼容检查。

桥接、监督脚本和运行时指纹变化仍由原安全轮换处理。没有覆盖旧 Session、回写旧指纹或改动停止／正式 received／动作结果门禁。

## 最终产物

验收源码为 `a5c4a7449dc9` 当前工作区的独立冻结快照，含 L1–L3 改动；不是仅打包已提交 HEAD。各产物携带原生 Build 记录及实际源码摘要，运行中输入的 Go／嵌入插件／常驻指引与当前实现逐项核对。均为未签名开发归档，不代表四个平台全部验收或正式发布。

| 产物 | 组合 | SHA-256 |
| --- | --- | --- |
| macOS ARM64 | core，selected/v1，空平台组合 | `d8a8ee0ad0eae2658155d3b7ea212e13e8a0966f7f2ca37c19ed369af115a9e8` |
| Linux amd64 | standard，legacy-full/v1，GitLab＋飞书＋Scion | `e6ac9a4996d7d0faa067eb93ade4178c287005171bd3375a955d269a2abba8e4` |

两份归档均已通过完整 `--smoke full`：清单及完整性、无宿主 Go／Node／平台 CLI 的版本检查、首次启动与独立 Home、认证资源、HTTP／Room、正式输入恢复、信号停止和进程清理。macOS 已用最终归档中的 TeamX／Node／DSH 启动真实服务，通过 pre-step、结束补查、用户停止三例：各例均为一个 TeamX turn、一个 DSH turn start/end；正常补充正式读至 #2、持久提醒一次，停止保持 paused、ReadThrough=#1、无提示且新输入仍未读。实际工具仅为正式 Inbox 读取／列表，无公开发布。

## Linux 隔离验收

目标宿主为 Ubuntu 22.04、amd64。使用一次性 systemd 容器、独立安装根和数据目录、普通 UID，测试监督进程与服务均带 `NoNewPrivileges` 和空 capabilities。限制 2 GiB 内存、1.5 CPU 和 1024 PID；不发布端口，不挂载日常安装、凭据或业务数据。

复用原安装器、部署状态／身份、SRT namespace／ACP、备份恢复和停止 gate。故障夹具也使用准确的 `ForSpace(owner, space)` 和认证的 alias callback，保持与生产相同的身份和 origin 门禁。L3 使用新增的 `--runtime-only` 跳过专用于 selected/v1 资源矩阵的重复 gate；该参数不改变原默认矩阵，最终归档的完整 smoke 仍负责 HTTP／资源校验。

随后通过最终归档实际二进制验证两个检查点和停止，复用 L1 的七条确定性路径验证短查询／取消／503／额度／received／后续调度；有界真实模型只覆盖主要 SRT＋MCP 组合的纠偏。DSH 子进程只能连接本例准确的服务和模型代理 endpoint，真实模型凭据只在监督进程中使用。复用 L2 的群聊角色行为、CLI、分页／图片和工作关联证据，没有无条件重跑全部组合；没有真实 SSO、平台写操作或现场用户业务验收。

最终安装、SRT／ACP、备份／原路径恢复及停止均通过；随后下列闭环全部通过：

| Linux SRT 场景 | 实际结果 |
| --- | --- |
| 最终二进制 pre-step／结束补查 | 各 4 次模型请求，正式读至 #2；一条持久提醒、一个 TeamX／DSH turn |
| 最终二进制用户停止 | 2 次模型请求，paused 保留，ReadThrough=#1；新消息未读、无提醒、无第二个 turn |
| 七条确定性路径 | pre-step、stopping、503、timeout、late、max-tokens、received 失败均通过 |
| 查询 503／超时 | 均仅 2 次原模型请求，无提醒；超时三次各约 997 ms，没有后台重试或空模型步骤 |
| 结束补查后才到达 | 原调度在第二个 TeamX turn 读取，提示为 0；同一 DSH Session 的新绑定正常交付 |
| max-tokens／received 失败 | 原 failed／证明门禁保持；分别 2／1 次模型请求，ReadThrough 为 1／0 |
| 真实模型纠偏 | 默认 `deepseek-v4.1-flash-1017`，4 次模型请求、两次正式读取、一条持久提醒；同一 TeamX／DSH turn 读至 #2 并输出 `UPDATED_SCOPE=42`，仅 Inbox 读取工具，无发布或外部操作 |

正常查询的 handler 耗时约 1–2.5 ms，含身份复核，不含 SRT 代理／模型时间；故意在 late 响应内等待用户提交的样本不作为常规开销。1000 ms 的插件总查询预算保持。安装和独立执行均为 UID 999；NoNewPrivileges=1，effective／bounding／ambient capabilities 为零。

最终 `delivery-qualified/report.json` 为 passed，所有测试容器已删除；临时选定模型凭据已删除，414 个证据文件的明文检查未发现该凭据，临时镜像已移除。现有服务 PID、启动时间、unit 摘要和可执行文件路径前后一致。

## 安全升级与定向回归

使用经摘要验证的旧归档 DSH `0.2.2-rc.1`／Node `24.22.2` 建立并正常结清旧合同 Session，再切换新 DSH 运行时与当前输入合同：真实服务安全替换 generation，旧 backend.json 字节不变，原输入被正式读取；重启保留新 generation、ReadThrough、暂停与新未读，旧 input token 被拒绝。此项复用 L2 原升级夹具，仅增加准确的旧运行时入口，不新增生产迁移代码。

已通过：

- `go test ./internal/agent/dsh ./internal/agent/srt -count=1 -timeout=2m`，包括原持久化／received／关闭／兼容及启动器识别。
- `go test -race ./internal/room -run '^TestInputUpdates|^TestInputUpgradeRotatesSettledDSHContract$' -count=1 -timeout=90s`。
- 输入桥 Node 合同 14 项；打包缓存／SRT／release／build 28 项；安装／首次启动／离线 31 项。监督脚本变更后再次执行 Go 包回归及相关 Node 检查通过。
- 最终归档实际进程验收及 Linux gate 的范围以对应原始报告为准。Go runner 保留无关 e2e 源文件的明确 overlay 排除清单；不宣称全仓测试或全量 e2e 编译通过。

## 证据、失败记录与采用边界

复跑入口见[夹具说明](../../scripts/agent_running_input_probe/README.zh.md#l3-最终产物与-linux-srt)。本地原始材料不纳入版本控制：

- `.local/agent-running-input-l3-delivery-package/`：最终 macOS 归档、摘要、完整 smoke。
- `.local/agent-running-input-l3-delivery-confirmed/` 与 `.driver/`：最终二进制三条黑盒闭环及透明的编译闭包。
- `.local/agent-running-input-l3-runtime-upgrade-02/`：旧 DSH 包至新合同的安全轮换／重启。
- `.local/agent-running-input-l3-artifact-audit.json`：macOS 实际构建输入与当前实现／依赖锁核对。
- `.local/agent-running-input-l3-linux-evidence/`：最终 Linux 三组报告、安装／恢复／SRT 身份、完整 smoke、实际源码审计、测试 overlay 与清理收据。原始远端私有目录为本轮 `running-input-l3-20261209/delivery-qualified`，不包含日常服务数据。
- `.local/agent-running-input-l3-completion.json`：两份最终产物、行为闭环和采用边界的汇总收据。

早期失败独立保留：旧镜像缺少 libatomic、监督脚本拒绝新 Node、旧 selected/v1 资源 gate 与默认 legacy-full/v1 组合不匹配，Docker 的 none→bridge 切换限制、夹具遗漏 Space／认证 callback 接线，以及构建期间修改验收源文件触发的 source identity 拒绝。最终构建使用冻结源码；没有把这些失败、未发布归档或仅生成提醒的尝试计为通过。临时测试凭据只用于选定模型，结束后删除，不写入报告或版本控制。

日常 Linux 服务保持原 PID、启动时间、unit 摘要与 current release。上述隔离验收仅形成采用条件，不能据此报告日常 Linux 服务已支持。

## 本地 macOS 日常服务采用与工作管家恢复

用户授权采用后，核验上述 macOS 归档摘要并使用其中完整的 Node／DSH 运行环境。日常开发入口另从当前工作区构建，保留 GitLab、Gmail、飞书和 Scion；没有用空平台 core 二进制替换原服务。两个活动 Space 的后续启动配置已对齐，暂停的 Space 保持原状。默认 Space 四个模型及另一活动 Space 的一个模型，均通过真实文本、工具往返和清理验证。

现场采用还发现并修复两项此前隔离行为验收没有覆盖的问题：模型探针调用已删除的 `tools.view()`，改为公开 `tools.getAll(agent)`；输入查询较慢时会反复撤回排队续办的执行申请，现让该申请先完成原有 `CheckContinuation`，不在此期间启动下一轮输入轮询。慢查询回归在修复前失败、修复后通过；相关续办／停止／门禁回归及定向 race 检查通过。

工作管家的旧 pending generation 未启动业务执行；沿原已结清轮换的 operation ID 和目标 generation，通过一次性私有 Go overlay 使用现有快照发布及轮换核验完成采用。没有改写旧模型快照、补造 settlement 或加入生产维护入口。完整 Home 和原二进制先行备份，240 份原模型快照逐一核对未变化。

实际工作管家第 1369 次执行以 `end_turn` 成功结束，正式读至本地检查消息 #895，私有输出包含 `RUNTIME_RECOVERY_OK`；该轮仅调用 `inbox_read`，没有平台写入或 Agent 公开发言。随后恢复原已启用调度，错误状态清除。14 个 Room、4 个 Space 保留。本次是本地 macOS 采用，不是日常 Linux 升级；原 L3 归档没有因现场补修而重写。

后续在第 1371 次处理进行中停止服务，出现 `ACP cancellation did not settle`；物理清理已结清且 `CheckReset` 通过，但没有正常关闭凭据，手动重启后 `CheckResume` 正确拒绝原会话恢复。此前只确认进程退出和端口释放不足以证明可正常恢复；第 1369 次运行成功不代表这次在途停机／重启通过。该失败保留原记录，仍须走既有安全轮换及业务结果检查。

成员档案中的低频“停止本次处理”已收进小号“更多操作”菜单，主操作保留“启用／暂停”，原运行中停止入口与准确 work ID／revision 控制不变。228 项前端用例通过，实际 Chromium 在桌面、390 px 和 320 px 视口核对菜单几何、键盘、外部点击／切换页收起及原停止请求。证据保留在 `.local/member-work-menu-20261209/`；源码和新版开发二进制已更新，用户手动管理服务重启。

采用收据和回滚备份位于 `.local/daily-runtime-adoption-20261209/completion.json`、同目录 `backup/`。该目录中的 `release/` 是当前服务实际引用的固定运行时，清理本地验收材料时须保留。
