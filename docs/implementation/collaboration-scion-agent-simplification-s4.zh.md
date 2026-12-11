# S4：接口简化综合验收

日期：2026-12-11。对应[主方案 §8—9](../COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md)。状态：**验收进行中；不得据此报告 S4 完成。** 私有证据位于 `.local/acceptance/collaboration-scion-s4-20261211-01/`；原始模型轨迹、配置、凭据和构建产物不入库。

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

当前待综合收口的候选为 `packages06/teamx-dev-78e9bdcd2ee6-dirty-darwin-arm64-standard.tar.gz`，SHA-256 `dd23c76def5fb6acfd3dec9a920c2b7a445dfc64f58be1e3069eec59e2baa275`。完整打包 210.20s、完整冒烟 98.24s 均通过；`package06.log`。`source05-manifest.json` 以 source04 为基线，只叠加明确列出的 S4 授权指导、测试与文档；未吸收同期飞书、全平台根指导、协作诊断等其他在途修改。真实入口也从该冻结源码编译，实际业务仍只运行归档程序。

真实旅程、模型统计和清理结论待本轮验证收口后填写。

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
| 最终 Scion 两层 / architecture race | 通过，3.307s / 6.629s / 6.322s；`adapters-architecture-final-race.log` |
| Room 协作综合 race 首轮 | 613.959s，删除后人类 create 的 400 和既有全平台根 Skill 64 KiB 超限两项失败；`room-integration-race01.log`。前者修正后通过上述定向批次，后者是 S3a / S3b 已记录的同类失败，本轮保留，未提高上限或扩大到其他平台根指导 |
| e2e / collaboration_real 编译 | 通过，`e2e-compile.log`；仅编译，不计真实模型 / 平台验收 |
| 真实 retained-claim 适配器 | 六场景通过，28.86s；`retained-real-hub01.log`。正常关闭、Review / 直接合入 / 排队合入丢响应、close 响应 / 保存丢失；后两者保持 unknown，不重放或提前释放依赖 |
| 新隔离后端的真实适配器复验 | 六场景再次通过，31.41s（package 31.712s）；`retained-real-hub02.log`，与最终旅程使用同一套固定官方二进制组合 |
| 真实源启动模型 | 首轮正常 2/3、空仓库阻塞 3/3；正常第 2 例被旧夹具误拒，定向复验通过。`launch-model01.log` / `launch-model02.log`；真实 DSH 与认证生产 CLI，平台为合成子进程 / HTTP，无真实 Hub 写入 |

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

本轮未提交、推送、部署、重启 Mac / Linux 日常服务或迁移业务 Room / Session。采用和完整旅程结果待收口。
