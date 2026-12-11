# S4：接口简化综合验收

日期：2026-12-11。对应[主方案 §8—9](../COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md)。状态：**S4 已在固定 macOS arm64 个人 standard / 官方 retained-claim 组合通过综合验收。** 真实模型、Hub、Chromium 和重启证据来自同一最终归档；所选 Room 全组中的既有根 Skill 大小失败及模型纠错仍单列保留，不报告仓库全绿或零纠错。私有证据位于 `.local/acceptance/collaboration-scion-s4-20261211-01/`；原始模型轨迹、配置、凭据和构建产物不入库。

## 本轮变更

- 复用 P4 的 `TestCodeWorkflowArchiveRealHub` 和原归档旅程，增加显式 `TEAMX_SCION_TEST_AGENT_SIMPLIFICATION=1` 模式。业务程序始终来自实际解包归档；源 Agent、worker 和 Lead 通过真实 MemberAgent / DSH、生产 CLI、认证 HTTP 与原 Runner 执行。驱动只创建隔离需求、发送阶段指令、给出测试人类答复和原人类的最终目标授权、观察和断言，不代写代码、验收、Review、合入或完成回执。
- S4 模式使用短启动、消息业务目标、原问题短引用、commit 发布、publication / Review 操作引用交付及有限 author / merge_result subject。保留初始基线、依赖版本、实际检查、正式返工、原责任与 Review、独立结果验收和完成结清。短启动不预授最终合入；最终阶段仍由原认证人类沿原 `authorize_final` 保存准确授权。原 P4 模式继续保留完整输入。
- 将既有非 Scion 连续真实 Git 合同扩展为完整 / 简化两种输入。两者都经过正式返工、Review 丢响应、公共 Runner 重建、只读恢复、实际合入丢响应、独立结果 clone 核验和持久完成；简化路径额外用同 ID / 原 revision 的完整历史输入恢复交付和验收，不重复业务写入。
- 完整归档冒烟发现登录页直接依赖的 `/ui/room-links.mjs` 被鉴权阻挡。仅补入准确静态资源清单，原依赖遍历测试和完整冒烟继续检查匿名登录及其他资源隔离。
- 修正人类 create 的删除后恢复顺序：认证当前人类后，先核对原删除回执的 source / human / sequence，再解释新的启动参数和默认策略。原 ID 改参数仍返回原删除事实，不进入新准备；跨 Space / 源会话隔离照旧。
- 真实 worker 首轮曾在 Scion 副本误用 Git status / add / commit 后自行纠正；受管 topic 补强为直接使用准确 Scion entry，不执行这些 Git 命令。没有改变普通 Room 的原生工作流。
- 真实代码 worker 的 Lead 消息暴露 `publishCodeAdmission` 遗漏 `reportable`：代码策略下 `CanReport()` 恒为 false，表现为持续 busy。现复用原 `Execution.canReport()` 填入同一准入快照；保留原交接、停止、完成及外部暂停检查，没有授予编码、原生写入、合入或依赖放行权限。新增回归先在未修正代码上复现，再验证可汇报状态和不得执行的边界。
- 源启动模型夹具允许原约定中的隔离 Workspace 相对临时输入、临时发送正文及无路径的 `ls -la`。仍拒绝其他文件读取、二进制 / 环境 / 网络诊断、无关业务操作、例行轮询和截断启动回执；没有为模型失败放宽业务准入。
- Lead 模板和 merge 帮助明确先读 `status.final_authorization`：原人类保存的准确 bounded grant 可以授权其 Assignment / repository / target，而冻结 Definition 的 `merge_final=false` 不会被改写。匹配的原授权无需重复申请；缺失 / 不匹配及其他当前门禁照常拒绝。阶段驱动转告已经成功保存的原授权操作 ID，没有替 Lead 自授权。

## 候选与证据

`source01-manifest.json` 固定最初源码；`source02-manifest.json` 固定登录资源修正后的候选；`source03-manifest.json` 包含删除恢复及 Scion 指导修正；`source04-manifest.json` 再加入汇报准入修正。共享工作区期间出现独立的 `78e9bdc` 提交；候选逐文件核对，不以 HEAD 名称代替字节依据。后续 test-only 旅程和启动夹具调整单独记录，不改变归档业务程序。

授权指导修正前的候选为 `packages05/teamx-dev-78e9bdcd2ee6-dirty-darwin-arm64-standard.tar.gz`，SHA-256 为 `93fb153446127ddc955f7c20f4313bbf6bac056a9ab18bb9203baeda6e545029`。完整打包 168.73s、完整冒烟 78.39s 均通过；`package05.log`。`source04-current-comparison.json` 记录了当时生产源码与工作区一致；后续并发改动另行隔离。

最终验收候选为 `packages06/teamx-dev-78e9bdcd2ee6-dirty-darwin-arm64-standard.tar.gz`，SHA-256 `dd23c76def5fb6acfd3dec9a920c2b7a445dfc64f58be1e3069eec59e2baa275`。完整打包 210.20s、完整冒烟 98.24s 均通过；`package06.log`。`source05-manifest.json` 以 source04 为基线，只叠加明确列出的 S4 授权指导、测试与文档；未吸收同期飞书、全平台根指导、协作诊断等其他在途修改。真实入口也从该冻结源码编译，实际业务仍只运行归档程序。`final-source-comparison.json` 确认 source04 → source05 的生产差异只有 Lead 模板 / merge 帮助，完整 owner race 对应的业务 owner 字节未变。

验收期间，工作区另有并行提交 `761b86d refactor: simplify agent-facing workflows`，包含本轮实现及其他 Agent 接口整理；本轮没有创建该提交，也未替换冻结归档。不能将这份冻结候选的真实组合结果直接称为 `761b86d` 整个整合版本的真实验收。最终验收文档和度量提取器补充保留在工作区。

`archive06` 是最终完整旅程，`acceptance-link.json` 关联归档、源码与测试驱动清单、程序 hash、后端 provenance、业务 / 浏览器 / 重启报告、完整模型统计和清理证据。官方 CLI 为 0.1.33、Core 为 0.1.35，Hub 为 P4 同一官方源码构建；`hub03/provenance.json` 的原生二进制 hash 与前两套隔离后端一致。它们均是独立回环端口 / PostgreSQL / CA / probe 账号 / 新建测试仓库，不是公共 Hub 或日常业务仓库。

## 已取得的验证

| 检查 | 结果与范围 |
| --- | --- |
| 协作 owner、Scion 扩展 / 原生层、architecture race | 通过；owner 299.291s，原生层 5.119s，architecture 6.380s；扩展命中验证缓存。`owner-adapters-architecture-race.log` |
| 汇报修正后的协作 owner 完整 race | 通过，304.167s；`owner-final-race.log`，包含完整 / 紧凑真实 Git 连续闭环及原业务门禁 |
| 连续非 Scion Git 合同 race | 完整 / 简化均通过，合计 9.77s；`git-continuous-race01.log`。含两次重启及原结果恢复，不是 Scion Hub 证据 |
| 汇报准入 / 连续闭环 / 原代码门禁最终定向 race | 通过，97.673s；`code-reporting-workflow-final-race.log`。修正前 `code-reporting-baseline.log` 稳定复现六种本应可汇报状态被拒；暂停、停止、未交接和结束状态仍不能借汇报取得执行权 |
| Session 冻结指导 / 新代次合同 race | 通过，4.375s；`session-adoption-race.log`。恢复保持原指导，新代次按原规则使用当前指导，不覆盖冻结角色 |
| Catalog 选择组合 race | 通过，1.325s；`catalog-composition-race.log` |
| 登录依赖回归 race | 通过，2.012s；`login-fixed-race.log`。修正前的 401 保留在 `login-baseline.log` |
| 源启动 / 生命周期最终 race | 通过，149.735s；`source-lifecycle-final-race.log`。删除回执查询 / 重放 / 重启 / 隔离三项另行通过，10.083s，`deleted-launch-final-race.log` |
| 紧凑输入 / 消息 / 问题 / 实际 Session 指导最终 race | 通过，50.160s；`room-inputs-guidance-final-race.log` |
| 最终授权指导 / 认证 CLI / 输入 / 实际 Session 装配 race | 冻结 source05 上通过，34.907s；`final-grant-guidance-candidate-race02.log` |
| 当前共享工作区交集回归 race | 通过，108.668s；`shared-workspace-intersection-race.log`。覆盖汇报门禁、真实 Git 连续闭环、代码准备 / 验收 / 停止及旧生命周期；不把该组件结果当作并发修改后的完整模型 / Hub 验收 |
| 并行提交后的 S4 Room 交集 race | `761b86d` 工作区上通过，34.972s；`current-head-s4-intersection-race.log`。覆盖认证 merge / 授权隔离、离线帮助、实际 Session 指导、紧凑发布 / 交付 / 验收及 Agent view；不替代该整合提交的完整真实组合验收 |
| 最终 Scion 两层 / architecture race | 通过，3.307s / 6.629s / 6.322s；`adapters-architecture-final-race.log` |
| Room 协作综合 race 首轮 | 613.959s，删除后人类 create 的 400 和既有全平台根 Skill 64 KiB 超限两项失败；`room-integration-race01.log`。前者修正后通过上述定向批次，后者是 S3a / S3b 已记录的同类失败，本轮保留，未提高上限或扩大到其他平台根指导 |
| e2e / collaboration_real 编译 | 通过，`e2e-compile.log`；仅编译，不计真实模型 / 平台验收 |
| 真实 retained-claim 适配器 | 六场景通过，28.86s；`retained-real-hub01.log`。正常关闭、Review / 直接合入 / 排队合入丢响应、close 响应 / 保存丢失；后两者保持 unknown，不重放或提前释放依赖 |
| 新隔离后端的真实适配器复验 | 六场景再次通过，31.41s（package 31.712s）；`retained-real-hub02.log`，与最终旅程使用同一套固定官方二进制组合 |
| 最终后端真实适配器复验 | 六场景通过，34.78s（package 35.078s）；`retained-real-hub03.log`。没有把组件故障注入说成每个故障都在完整模型旅程发生 |
| 真实源启动模型 | 首轮正常 2/3、空仓库阻塞 3/3；正常第 2 例被旧夹具误拒，定向复验通过。`launch-model01.log` / `launch-model02.log`；真实 DSH 与认证生产 CLI，平台为合成子进程 / HTTP，无真实 Hub 写入 |
| 最终完整归档旅程 | 通过，596.33s（package 597.113s）；`archive06.log` 与 `archive06/report.json` 均通过。真实源 / worker / Lead，3/3 完成、正式返工、准确最终合入、结果核验和结清；详见下节 |
| 原生只读完成审计 | 通过；`archive06/completion-audit.json`。三个原任务均 closed / completed、无 claim / submission，三个 Review 均 landed，main 与原结果回执 / 独立 clone 的完整版本相同；未补写业务结果 |
| 最终清理 | 通过；`cleanup-final.json`。三套 Core / Hub 子进程退出、PostgreSQL 停止、fixture 凭据移除；六轮复制的模型 / Scion / admin 凭据均移除，匹配本轮路径的业务进程为零 |

## 同一归档的完整业务闭环

`deepseek-v4.1-flash-1017` 的五个业务 Session（源会话、Lead、三个 worker）实际执行以下旅程，驱动不代写业务回执：

1. 源 Agent 使用 `source_seq + task_url + 字符串 integration_id` 短启动，不先 plan；返回 dispatch_enabled 后发送准确 Room 链接并结束。两个原 worker 模型回合确有重叠。
2. worker 在自己的准备副本编码 / 测试 / 提交，使用 commit 发布、原 publication / Review 操作引用交付，并通过业务目标向冻结 Lead 汇报。Lead 的准确 worker 目标消息、原问题保存 / 短引用读取 / 唯一 notice 发布、真实人类 reply_to 答复也进入原账本。
3. Lead 在自己的副本切到准确不可变版本并实际执行 unittest，保存紧凑 author ready，正式 Review 交接及 accepted；随后 request_changes。Alpha 保持原 Assignment / Membership / 初始基线 / Review，改为 ALPHA_V2 并保存新交付。原 ready 再用于新交付被明确以 acceptance_stale / not_applied 拒绝。
4. 返工后 ready 的同 ID / 原 revision（71）用保存的完整 subject / checks / 正文重试，返回原结论，没有新增 acceptance；`call_00_f10enruhv3rhz3nwjmboexe4` 保存准确完整恢复请求及成功回执。普通流程的 author / merge_result 使用紧凑引用，未要求复制完整快照；这次完整输入只用于历史合同恢复验证。
5. 两项叶任务实际合入 Epic，各自切到实际合入结果再次独立测试、保存 merge_result accepted，再正式 close_completed / local_settled。只有这两项来源完成且本地结清后才派发集成。集成的来源作者版本和 `code_preparation.required` 所含两个实际合入结果分别准确匹配，没有混淆任务来源与代码仓库版本。
6. 原人类通过原 control owner 保存 `s4-authorize-final`。Lead 读取已保存 grant，在冻结 `merge_final=false` 下正常完成准确 main 目标合入，没有再索取授权或改目标。它再次在自己的副本核验实际结果，保存紧凑 merge_result、原生完成和本地结清。
7. 原生独立 clone main 的完整版本为 `c14087ae11765cdd630cc30fd01868c9784081b6d0784927d4eccd3a38ac34292a`；独立 unittest 4 项全部通过。Chromium 在 1440px / 390px 视口核对实际 3/3、结果与具名报告，无横向溢出 / page error；不是实体手机验收。
8. 停止并重启同一归档，只读取得三个原完成 / local_settled 回执，没有重合入、重关闭或发起模型回合。最终报告 passed、原业务进程退出 0，原生只读审计及清理也通过。

独立检查仍是具名 reviewer 的真实执行证据，不称后端自动生成测试通过。author 的 target_input=true 完整 subject、SameVersion / SameCandidate、错误引用、撤权 / 暂停 / 接管、peer/shared 私有性等其他分支由上述组件矩阵覆盖；没有把所有分支都包装成同一模型旅程或其他部署组合的真实验收。

## 实测调用与未被掩盖的纠错

`archive06-evidence` 从完整 DSH v4 journals 按 journal + callId 去重，162 次工具调用，工具参数按 JSON 规范化后的输入 / 完整工具文本输出分别为 140,843 / 324,919 UTF-8 字节；缺失 tool/result 为 0。字节数不是 HTTP wire bytes、模型 token 或服务内原生子进程总量。

逐条展开 shell 批处理、CLI 别名和循环，并剔除未执行重定向 / 被取消权限请求后，实际 TeamX CLI 调用为 **244**：帮助 32、发现 / Skill 读取 8、协作业务入口 62（含原问题读取、历史重试及拒绝）、只读 status / overview 59、非帮助平台命令 80、公开 send 3。`commands-audited.json` 保存逐调用校正：一个结果验收循环实际发出三次相同拒绝，按三次计，不被 shell 批处理藏掉。夹具初始化、浏览器 / 原生审计和模型 catalog 校验不在这五个业务 Session 的 Agent 调用数内。

本轮**不是零错误、最短调用或无人阶段干预证明**：

- Lead 两次选择沙箱不允许的日志目录，一次尝试升级文件沙箱被运行时取消；随后自行改用合法临时目录完成真实检查，没有依赖新权限。该取消是唯一 tool isError，其他 CLI 拒绝仍保留在完整文本中。
- 存在 macOS shell 大小写替换 / ObjectId 长度假设 / 本地 Python 格式错误、准确引用及 revision 纠正。结果验收遗漏原始未验证项时连续三次收到同一 not_applied，随后补齐准确 resolutions 成功；未放宽检查或原始文本要求。
- 归档后尝试向已结束 worker 发新通知，四次被原阶段门禁拒绝；另有交付后不再准入的原生查询被拒。没有把拒绝计为消息成功，也没有重开编码阶段或替换成员。
- 原私有 Room 配置、凭据或 agent.json 诊断读取为 0，未因本地参数拒绝宣称 Hub 不可用；最终目标没有重复索取已存在授权。仍保留上述无效重试，不宣称消除了所有 Agent 犯错。

没有同任务、同模型条件下的可比旧接口轨迹，不报告改善比例或 token 节省。旧 P4 轨迹只用于校验提取器，不作为性能对照。

## 采用与复验边界

新 Room / 新业务 Session 实际采用了新角色和受管指导。已有 Room 正常创建新 Session 时如何组合当前公共指导与冻结 / 自定义角色，由实际 OpenSession factory 测试验证；恢复旧 Session 保留冻结指导，由 DSH 恢复 / 新代次合同测试验证。没有覆盖或轮换任何日常业务 Session，也没有把组件证据说成旧业务 Session 已现场迁移。

本轮新构建只在隔离实例运行，**未由本轮升级 Mac / Linux 日常服务**；未由本轮执行提交或推送，同期外部提交如上。此结论不覆盖 Linux、多用户 / SRT、其他架构、公共 Hub、其他 native 组合或原生交接路径。其他并发工作区修改只有交集组件回归，不包含在该最终归档的真实组合声明中。冻结候选的既有平台根 Skill 64 KiB 检查失败仍保留，未提高限额或借此整理其他平台。

复验沿用 `TestCodeWorkflowArchiveRealHub`：`-tags='e2e collaboration_real'`，显式 `TEAMX_SCION_TEST_CODE_ARCHIVE=1`、`TEAMX_SCION_TEST_AGENT_SIMPLIFICATION=1`、全新隔离官方 fixture config / 模型 config / 实际解包 release / 私有 `TEAMX_DSH_OUTPUT`。使用 `scripts/scion-retained-claim-fixture.py` 创建新后端，禁止复用失败输出 / 旧责任重放。最终冻结入口与驱动 hash 见 `journey06-manifest.json`。完整 journal 度量使用 `internal/room/testdata/collaboration_simplification_evidence.py`；动态 shell 分支必须按完整输出复核，不能把静态匹配直接当执行数。

## 首次失败

1. `package01.log`：新快照默认缓存未含私有 Scion 发行包，下载 HTTP 401；改为复用本机既有锁定缓存，仍由打包器校验 hash，没有更换 CLI / provider 或导出下载凭据。
2. `package02.log`：完整冒烟发现登录页依赖 `/ui/room-links.mjs` 返回 401；原单测复现后作上述限定修正，再建新候选，未覆盖失败归档和日志。
3. `launch-model01/ok-2`：模型已正常 launch / send，但旧夹具将当前目录列表判为无关读取，且未覆盖指令本已允许的相对临时回复文件。按限定 Workspace 范围修正夹具后定向复验，不把首轮改写为通过，也不把额外列表算作理想最短流程。
4. `archive01`：真实源启动、两个 worker 重叠、两项首次交付和原问题发布 / 人类答复后，驱动重复请求仍在活动的 Lead run，超过 busy 等待窗口而退出。驱动改为先暂停调度、通过原成员公开 execution 观察当前回合物理结算，再发送下一阶段指令；没有取消或更换 Session。首轮 `report.json` 保持 failed，原任务 / 进程已清理。第一轮完整工具轨迹为 79 调用，输入 / 输出 26,859 / 211,179 UTF-8 字节，不作为完整业务闭环。
5. `archive02`：代码 worker 保存 publication / Review 后，给 Lead 的消息因上述汇报准入遗漏而持续 busy；模型读取原输入、保持原消息 ID 重试后仍失败，进一步尝试了不必要的文件沙箱权限升级，被测试运行时拒绝，并保存 waiting。根因由原始日志和确定性回归确认后，向原 Python 驱动发送 SIGINT，沿它原有 finally 结清测试责任和进程；`report.json` 保持 failed，`local_cleanup/process_cleanup=settled`、`issues_cleaned=true`。未在旧候选中重写回执或重新认领；修正后重新建立全新候选 / Hub / 旅程。
6. `archive03`：使用最终生产候选，worker 消息和交付正常保存。问题答复到达时 Lead 尚可自动运行，模型合法地先执行交接前 request_changes，并在原 Assignment / Review 上完成新交付；此时没有作者验收历史。驱动仍假定已有 ready_for_review，访问 `acceptances` 抛 KeyError。修正为答复前暂停调度并等待原回合结束，再分别指令 / 观察初始作者 ready、Review handoff / accepted 和正式返工；不以测试要求修改原业务允许的交接前返工语义。该轮模型曾选错 delivery_id 并遇到 revision 冲突，原始调用及纠正均保留。原报告维持 failed，原 finally 已结清任务与进程。下一轮复用同一最终生产归档，使用新仓库 / Room 和输出目录。
7. `archive04`：完成真实初始作者验收、Review 交接、accepted、原责任返工、旧结论明确拒绝；两项叶任务实际合入、独立结果验收和原生完成 / 本地结清，集成任务也已交付。新增断言错误地把 `Execution.dependencies` 的来源作者 commit 与实际 merge result 比较，导致最终目标授权之前退出。修正为按完整 TaskRef 核对来源交付版本，同时按完整 Repository / VersionRef 核对 `code_preparation.required` 的两个合入结果。用该轮真实持久记录验证修正后的断言通过，分别篡改作者版本 / 合入结果均被拒，见 `archive04/integration-assertion-regression.json`；没有修改原记录或生产依赖合同。该轮原报告保持 failed，清理均已结算。
8. `archive05`：两项叶任务完整结清，集成来源作者版本和准备所需合入结果准确，集成作者版本独立验收 / Review 交接 / accepted 均已保存，原人类也已保存 `s4-authorize-final`。Lead 却只依据冻结的 `merge_final=false` 再次公开请求授权，未使用已有 `final_authorization`，最后在等待完成处超时（1065.84s）；原报告 failed，任务 / 进程已结清。尝试转告原授权时管理员 token 已随 teardown 移除，因此没有发送额外消息，更没有新授权 / 合入。补齐上述指导和原授权结果交接后建立新候选，未将第五轮改写成通过。
9. 新候选复制尚未结束就启动了一次测试，报缺少尚未复制的 `internal/workspace` 包；`final-grant-guidance-candidate-race.log` 保留 setup failed。等待 `source05-manifest.json` 完成后同范围通过，未安装新依赖或修改模块声明。

`archive04` 的初始 Lead 曾把“等待 operator stage”执行为 `wait_agent(timeout_ms=180000)`；额外发送过一次原测试人类的纯调度澄清，要求结束回合而非等待。`stage-wait-clarification.json` 保存准确请求 / seq；没有取消 Session、替代成员或代写技术回执。后续夹具明确“等待时结束回合，不 sleep / wait_agent / poll”。上述旅程采用显式阶段指令，不称全程无人干预。

失败轮次的原报告均保留；没有通过业务补写、重新认领、旧 ID 换目标、自动迁移 Session 或放宽原门禁来收口。
