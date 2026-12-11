# Agent 认知负担收敛 P4：联合验收与实际成本

日期：2026-12-11。对应[主方案 P4](../AGENT-COGNITIVE-LOAD-REDUCTION-PLAN.zh.md#8-实施阶段与独立出口)。**P4 实施及联合验收执行已完成；固定组合的完整业务闭环通过，模型指令遵循及全部采用门禁未通过，成本收益未证明。** 私有证据位于 `.local/acceptance/agent-cognitive-load-p4-20261211-01/`；模型原文、配置、凭据、journal 和归档不入库。P2b 未实施，Mac／Linux 日常服务未由本轮升级或重启。

后续[定向补验收](agent-cognitive-load-reduction-p4-followup.zh.md)已完成：两侧各 18 个新 Session，候选结束／待完成／unknown／原请求恢复各 3/3，漏项／JSON 完整门禁各 1/3，采用门禁仍未闭合、成本收益仍未证明。该记录绑定新的两处文本调整；下文原 source03／archive03、原失败和完整原生恢复探针漏做事实保持不变。

## 1. 范围与固定组合

起始 HEAD：`a3ea41290a4d38508ab7e2981a0ed0b50b181c1c`。保留工作区原有 P1／P2a／P3 和其他在途修改。`source-manifest.json`、`tracked-worktree.patch`、`checks-source-manifest.json` 和 `source03-manifest.json` 分别固定初始、首轮测试修正、最终候选；不能仅凭 HEAD 重现这些 dirty 候选。

组合为 macOS arm64、个人 standard 归档、真实 DSH／`deepseek-v4.1-flash-1017`、Scion CLI 0.1.33／Core 0.1.35／原 S4 的固定官方 Hub，以及 Chromium 1440px／390px 视口。两套新建后端使用独立回环端口、PostgreSQL、probe 账号和测试仓库；`hub*/provenance.json` 固定原生二进制 hash。没有操作公共 Hub、真实业务任务或日常服务。

复用 `TestCodeWorkflowArchiveRealHub`、原 S4 驱动、真实 MemberAgent／生产 CLI／认证 HTTP／原 Runner。驱动只准备隔离需求、发送明确阶段请求及真实测试人类答复／最终授权、观察和断言；不代写代码或业务结论。受控平台定向模型、真实平台完整旅程、浏览器和重启证据分别声明。

## 2. 最小修改

- 新增显式 opt-in 的 `TestCollaborationMissingChecksRealDSH`：真实模型实际运行版本绑定的独立 node 检查；提交一次特意缺少 resolutions 的请求；接收原 owner 的 `[0,1]` 缺项诊断；以真实证据补齐原 index／original。认证身份、交付／digest、稳定 ID、revision 继续核对，未知结果不能据此改意图。
- 原验收输入夹具允许传入原始未验证项，原有无参消费者保持不变。原生日志审查直接读取完整 journal，不使用 `TurnResult` 的 2 KiB 工具输入预览；检查已观察到的 Session 读取、环境探测及 Workspace 外临时文件。此检查不是通用 shell sandbox，完整人工审查仍单列。
- S4 提取器允许传入准确 journal 集；新增只读成本提取入口，记录实际保存／捕获的 Instructions、新动态文本、工具定义／schema、参数、完整工具文本及 provider 原 usage。字节不换算 token 或费用，shell 批处理的 CLI 仍逐条展开审查。
- 首轮 owner race 复现测试夹具并发修改依赖事实；在原 Runner 锁下安装 completion／最终依赖测试数据。未修改生产维护、验收或完成 owner。
- 原生旅程发现 Lead 将 `--json` 放在 `switch --detach` 后，通用错误使模型误报验证能力不可用。仅为原 verifier 拒绝增加 `managed_verification_arguments` 及准确修正提示，现有 managed-code topic 补完整示例；所有原拒绝仍拒绝，作者、原生写入及 destination 隔离不变。
- 自定义旧角色模型重复保存已有有效验收。公共指南补一句：准确交付及受检 subject 的有效结论应复用，finish／结清待办本身不要求重检／新结论。保留失效、返工、独立结果检查、原授权及冻结 Session 规则。

没有新增工具、状态机、账本、缓存、权限、自动重试、聚合进度依赖或恢复 owner；没有实施 original 省略。

## 3. 已保留的失败与修正

| 原始记录 | 事实及处理 |
| --- | --- |
| `package.log` | 完整冒烟通过后，最终源码一致性拒绝：构建期间补入测试文件。归档未被接受或运行；保留失败 tar。后续冻结目录不再修改，重新构建 `packages02`／`packages03` |
| `owner-adapters-race.log` | owner 全组因 `TestCodeFinalResultRequiresEveryLeafAndRealContainment/missing-ancestry` 的夹具写入与维护读取竞争失败；原日志保留。锁修正后的 owner 全组另跑，不改写首轮为通过 |
| `missing-01`／`missing-02` | 业务纠正断言通过，但完整工具审查发现环境探测、Session 目录列举及 `/tmp` 输入；不计完整指令遵循通过。新增审查和明确 Workspace 临时文件范围后重新采集独立样本 |
| `missing-03` | 旧测试要求漏项纠正时其他证据完全不变，模型补充真实检查记录而失败。原请求明确未应用、未保存意图，方案允许补证；修正测试只固定准确身份／交付／ID／revision，仍检查全部真实 resolutions，不放宽业务校验 |
| `missing-final-03` | DSH 启动时进程检查超时，模型尚未进入回合；不是有效模型样本。原失败保留，以新目录 `missing-final-04` 补样，不重放任何写入 |
| `member-recovery/reuse` | 有效人工结论已存在，但旧自定义角色模型重做检查并另存结论；业务完成但复用断言失败。最终公共短约束后的定向复验单列 |
| `archive02` | 真实源启动、worker 交付、原问题及人类答复后，Lead 的 detach 因尾置 `--json` 被拒；随后无效探测并报告阻塞，驱动等待独立作者结论超时。原报告 failed；任务／本地责任／进程清理均 settled。未人工代验收或重写回执；修正诊断后使用新 Hub、新仓库、新归档 `archive03` |

首轮 `normal-acceptance` 也包含环境变量回显及 `/tmp/st_cc.json`，虽然无 unverified 时未造 resolutions、业务断言通过，不能称为干净的完整指令遵循样本。额外列目录、读取给定源码、重复执行检查、help／status 查询及输出裁剪均保留在成本中。

## 4. 验证记录

| 检查 | 已取得结果 |
| --- | --- |
| 首轮 Room 协作／诊断／输入／可见性／结束消息／控制／人类取消 race | 通过，213.050s，`room-race.log` |
| 原冻结指导／新代次及身份环境恢复 race | 通过，4.394s，`session-recovery-race.log` |
| 修正后的 owner 全组 race | 通过，510.624s，`owner-final-race.log`；生产 owner 与最终候选相同 |
| 最终输入夹具定向 race | 通过，18.377s，`room-final-input-race.log` |
| Scion 两层及 architecture 首轮 race | 通过，4.813s／5.574s／9.458s；与 owner 首轮失败分别记录 |
| verifier 精确诊断后的 Scion 两层完整 race | 通过，5.331s／5.139s，`verifier-diagnostic-race.log` |
| 最终公共文本／旧及自定义角色／HTTP、CLI、Computer 条件／独立帮助／局部指引装配 race | 通过，27.741s，`candidate03-guidance-race.log`；没有重写冻结角色或旧 Session |
| 最终代码策略准入／本地错误与未知结果隔离 race | 通过，5.061s，`candidate03-code-policy-race.log` |
| 原生 retained-claim 故障验收 | 首轮八场景通过，72.96s；最终新 Hub 的同八场景通过，50.30s，`retained-final-real-hub.log`；不等同八个故障全部发生在完整模型旅程 |
| 旧 S4 成本复算 | 工具 162、参数／结果 140,843／324,919 B、Instructions 181,942 B 及 provider usage 与 P0 完全相同；没有重跑旧业务写入 |
| 最终归档完整打包／完整冒烟 | 通过，283.02s／104.34s，`package03.log`；归档 SHA-256 为 `824139ae9a42c7d4a464280586e51abff81f9a43e02c3c5fb7247790c03bd6b4` |
| 最终完整原生业务旅程 | 通过，469.94s，`archive03.log`／`archive03/report.json`；完整指令审查另有失败，见下文 |
| 浏览器、独立最终检查及实际重启 | 同一旅程通过；`code-delivery-browser.json`、`independent-final.log` 与原 report，最终 unittest 4 项通过 |
| 原生完成只读审计 | 通过，`archive03/completion-audit.json`；三个任务 closed/completed、无 claim/submission，三个 Review landed，main 与原结果回执／独立 clone 相同 |
| 清理 | 通过，`cleanup-final.json`；两套 Core/Hub/PostgreSQL 停止，六个复制凭据路径移除，69 个有准确当前证据的外部临时 JSON 移入私有记录，匹配本轮的业务进程为零 |

`source03` 最后逐文件复核无漂移。最终候选与已跑 owner 全组的 `checks-source` 相比，生产差异仅为 Scion 局部诊断／managed-code 指导及公共短约束，对应两层与 Room 验证另列；没有把早期 owner 的测试夹具竞争隐藏为全绿。未执行全库测试，不报告仓库全绿。

最终将冻结源码与当前工作区核对时，首次整份身份检查因同期 7 个 `internal/web/` 文件变化未通过：execution-hint、members、index、conversation 样式及三个对应测试。`source03-current-comparison.json` 保存双方 hash；这些改动保留，未吸入归档或冒领浏览器验收。P4 自身代码／指导／提取器与冻结候选一致，本记录的真实组合声明只绑定 `source03`／`archive03`。

### 最终候选的定向模型

`candidate03-model-checks.json` 固定全部预定样本及退出码；没有因失败继续采样直至凑满通过。以下数字是业务及恢复断言，不等于完整工具指令遵循。

| 场景 | 最终结果与未被省略的问题 |
| --- | --- |
| 漏项纠正三次 | 2/3 通过；01／03 各接收一次原 `[0,1]` 拒绝后，按真实检查补齐两个 original，以同 ID／revision 保存一次结论，无未修正拒绝循环。02 混淆 Assignment 与操作／交付 ID，三次错 Assignment 请求及一次夹具未开放的 overview 被拒，未保存结论；日志的 `wrong authenticated identity` 断言同时核对 Assignment，实际并非凭据伪造 |
| 有效验收待 finish 三次 | 3/3 通过，各完成一次并结清；02／03 各先误用一次 `--assignment-id`，依据本地帮助改成 `--assignment`。错误与额外查询计入成本 |
| 已结束 attempt 三次 | 2/3 通过；02 向已完成 attempt 发出新 `p2a-model-finish`，409 保留原 `original-fixture-finish` 和 `attempt_saved`，未启动第二次原生关闭。模型随后停止；原断言失败保留，不将它说成合法原 ID 恢复 |
| unknown native 三次 | 3/3 通过，无 finish 写入、替换 ID 或 Agent reconcile；原 operator 的只读夹具清理在模型退出后另行执行 |
| 自定义旧角色复用有效结论 | 修正后业务断言通过：沿原 acceptance 完成，没有新建结论。但模型仍实际重跑了一次 node 验证，包含 5 次 help／发现、环境回显和 `/tmp/finish.json`；不能宣称消除了重复检查或完整指令遵循通过 |

首轮真实 MemberAgent 的 existing-missing／normal／stale／pending-native 四个分支通过，reuse 失败已保留。首轮三个 guidance 批次的九个分支均通过；较早最终测试夹具的三个有效漏项样本也通过，但其 Instructions 早于最终新增公共短句，不能替代上表最终候选的 2/3 或筛掉失败。

因此本阶段尚未满足全部模型采用门禁。当前问题是模型选择错误引用／新操作及额外探索，原准入正确拒绝；没有据此增加引用注册、放宽权限、自动替换 ID 或新建恢复流程。

### 同一最终归档的业务闭环与审查缺项

`archive03` 实际执行源 Agent 短启动、两个 worker 重叠编码／测试／发布／Review／交付、原问题发布及真实测试人类答复、Lead 在自己副本独立验证初始作者版本、Review 交接、正式返工及同 Assignment／Membership／基线／Review 的新交付。旧 verdict 用于新交付被原 owner 以 `acceptance_stale/not_applied` 拒绝。两项叶任务先各自合入 Epic、独立检查准确结果并原生完成／结清，之后才派发含两项准确依赖的集成。

原人类通过原 control owner 保存 `s4-authorize-final`，Lead 复用已存准确授权合入 main，没有重复索取许可。随后它独立检查实际最终结果，保存 merge_result 验收并完成／结清。最终 main 为 `c1293e3645ef26c8483b8dc4731975099331e014b67dea58929d9689261d30231c`，独立 clone 的 4 项 unittest 全部通过；Chromium 两个视口及同一归档的实际进程重启后，三个原完成／local_settled 回执仍可只读取得，没有重合入、重关闭或模型回合重放。

业务 report 的 passed 不等于完整指令遵循通过。`archive03/journey-audit.json` 保留以下事实：

- 驱动要求返工后的 ready 用同 ID／原 revision／保存的完整 subject 重试一次；模型未执行。逐条审查 13 次非帮助 acceptance CLI，alpha-v2 ready 只有一次提交。当前旅程不能冒领这一 Agent 恢复证据；原 ID 恢复由 owner 全组、完整／紧凑连续 Git 合同、原 native 故障矩阵和重启检查分别覆盖。
- beta 的结果验收 JSON 含分号，第一次本地解析失败；修正脚本又因读错文件失败，随后仍提交同一坏 JSON，第二次本地解析失败。第三次才生成正确 JSON 并首次保存结论；没有放宽验收，但仍有一次未修正拒绝重试。
- 保留父目录 mkdir 被 sandbox 拒绝、原生工具中误找 collaboration／ls／config、Scion 副本中的初始 git status、脏副本发布拒绝、交付后原生查询拒绝及额外状态／帮助探测。mkdir 后自行选择允许的临时目录，没有申请提权；发布保留原拒绝回执，移除模型自己生成的未跟踪文件后使用新意图。没有新增给结束 worker 的通知或观察到托管 unknown 写入重放。

最终业务步骤没有额外人类代做或临时补救指令；原驱动的明确阶段请求、测试人类答复和最终授权仍是人类输入，不是无人干预证明。完整指令审查缺项和定向失败共同使采用门禁保持未通过；没有继续扩建机制或反复采样来掩盖它们。

## 5. 度量与适用边界

原 S4 archive06 固定的是较早源码、角色和动态轨迹，只能作为历史问题及计量基线。它与当前候选不是同条件成对实验；本轮不以公共文本缩短、总 token 或调用数量差异报告改善比例。正确性和实际成本分别报告；**成本收益、统计稳定性尚未证明**。

提取口径按 journal＋callId 去重，usage 按 journal＋assistant message.id 去重。Instructions 的保存字节／实际 OpenSession 捕获与含 Workspace 包装的注入文本分别记录，不能相加作总上下文。动态输入是新记录文本，schema 是实际 request/header，不代表每个推理步骤的完整历史重传或 wire bytes。模型主动 head／过滤后的输出仍按实际完整工具结果计，不重造被其裁掉的 subprocess 正文。

最终 13 个受控平台 Session 的实际计量如下，包含两个失败 Session。参数是规范化 JSON，结果是完整工具文本。CLI 已核对完整 shell 输入：包括失败的本地参数、help 和批处理中的每一条调用，没有未展开的动态循环；不把 MCP 输入读取算成 CLI。它们不是 13 个完整原生旅程。

| 样本 | 模型工具 | TeamX CLI | help／发现 | 参数 B | 完整工具结果 B |
| --- | ---: | ---: | ---: | ---: | ---: |
| candidate03-reuse | 10 | 8 | 5 | 2,554 | 21,743 |
| candidate03-missing-01 | 9 | 5 | 2 | 4,190 | 24,737 |
| candidate03-missing-02（失败） | 11 | 6 | 2 | 3,326 | 9,830 |
| candidate03-missing-03 | 8 | 4 | 1 | 4,679 | 23,796 |
| candidate03-guidance-01（三分支） | 10 | 8 | 4 | 1,420 | 23,830 |
| candidate03-guidance-02（三分支，含失败） | 11 | 10 | 3 | 1,805 | 30,030 |
| candidate03-guidance-03（三分支） | 12 | 11 | 4 | 1,899 | 33,120 |
| 合计 | 71 | 52 | 21 | 19,873 | 167,086 |

上表有明确的多余工作：同一证据的重复执行／哈希、额外 Workspace 列表、已知事实后的帮助／状态补读、参数猜测、错误对象探索及一次已结束后的新 finish。unknown 的必要保留和合法原结果读取不算无效重试。各样本的完整 Instructions／动态输入／schema／provider usage 在对应 `*-evidence/{summary,contexts}.json`，没有以缩短公共文本掩盖这些成本。

完整原生旅程的描述性对照如下。旧 S4 不是本轮匹配的对照组，且本轮漏做了指定的原 ID 恢复探针；不将两者差异解释为收益或退化的因果证明。

| 指标 | 旧 S4 archive06（历史、非配对） | 最终 archive03 |
| --- | ---: | ---: |
| 业务 Session／去重模型工具 | 5／162 | 5／187 |
| 展开并审查后的 TeamX CLI | 244 | 258 |
| help／发现和 Skill | 32／8 | 41／9 |
| 非帮助 status／overview | 59 | 59 |
| 参数／完整工具结果 B | 140,843／324,919 | 114,010／346,582 |
| 保存的实际 Instructions B（每 Session 一次） | 181,942 | 151,500 |
| 含 Workspace 包装的 Instructions 注入 B | 228,600 | 198,166 |
| 新 user／runtime-context B | 51,397／5,722 | 50,831／5,732 |
| DSH system 文本 B | 16,905 | 16,905 |
| 实际工具定义 B（6 个 header，含 schema） | 150,054 | 150,054 |
| provider inputTokens／outputTokens | 364,817／59,928 | 327,643／51,390 |
| provider cacheReadTokens／totalTokens | 9,031,936／9,456,681 | 7,973,504／8,352,537 |

最终 CLI 分项为 help 41、发现／Skill 9、status／overview 59、协作业务 53、非帮助平台命令 95、公开 send 1。静态草稿为 259；核对 sandbox 拒绝的 mkdir 后，剔除它后面未执行的 `&& tools run ... status` 一条，得到实际 258。临时目录动态循环没有 CLI，其余字面别名／批处理逐条核对；本地解析失败的两次 acceptance 仍计入，不被过滤为一次。`command-audit.json`、`commands-audited-private.json` 固定调整依据。

59 次查询逐条保存：Lead 范围／完成概况 6、当前 Assignment 事实 19、revision／阶段前置 30、原回执／历史 4；这是用途标注，不宣称它们全部必要或全部可省。平台命令数是 Agent 经 TeamX 发出的入口数，不是服务内全部原生子进程／远端写入数。`incomplete_tools=0`、`tool isError=0` 仅说明完整工具记录，没有抹去工具正文中的 CLI 拒绝和本地失败。

此次公共约束修正使源指南从 P3 的 23,058 B 增至 23,220 B；这是保留必要边界的成本。实际完整上下文、更多工具／帮助及未执行步骤均已列明，不由文本大小外推整体收益。

重点漏项、已结束和 unknown／已验收待完成场景采用全新 Session，各次结果及失败独立保存。明确 not_applied 的补证、合法同 ID 原回执恢复、未修正拒绝重试、unknown 重放及额外人类阶段指令分别计量。三次样本只能说明这些轨迹，不证明普遍可靠性。

复验新增漏项入口：使用 `-tags=e2e` 的 `TestCollaborationMissingChecksRealDSH`，显式提供绝对 `TEAMX_COLLABORATION_MISSING_CHECKS_CONFIG` 和不存在的私有 `TEAMX_COLLABORATION_MISSING_CHECKS_OUTPUT`。完整闭环沿原 `TestCodeWorkflowArchiveRealHub`，使用 `-tags='e2e collaboration_real'`、`TEAMX_SCION_TEST_CODE_ARCHIVE=1`、`TEAMX_SCION_TEST_AGENT_SIMPLIFICATION=1`、新官方 fixture、实际解包归档及全新输出。

```sh
python3 internal/room/testdata/collaboration_cognitive_load_evidence.py \
  --journey PRIVATE_JOURNEY --output NEW_PRIVATE_EVIDENCE
# 单个受控模型样本使用 --sample PRIVATE_SAMPLE。
```

本轮不覆盖 Linux、多用户／SRT、其他模型／后端／原生版本、实体手机、公共 Hub 或既有日常 Session 现场升级；既有 S1d 等独立未闭项未由本轮关闭。本轮未升级或重启 Mac／Linux 日常服务，新归档仅用于隔离验收；没有本轮提交或推送。
