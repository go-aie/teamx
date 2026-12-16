# 实施记录

> 脱敏说明：本文历史验收中的身份、实例、目标和本机标识已通用化；示例值不表示该示例环境曾通过验收。原始目标及回执保留在本地私有材料，原结果与未验边界不变。

这里保存已实施阶段和被替代方案的历史记录。阶段性验收记录已去重，仍需维护的验证方法和未完成项保存在对应模块说明；保留方案只用于追溯设计。当前使用方法见[项目说明](../../README.md)、[Server 架构](../server.zh.md)、[通知手册](../notifications.zh.md)和[飞书说明](../lark.zh.md)；待实施方案继续保留在 `docs/`。

本目录只提交可维护的实施说明。验收日志、截图及 JSON 报告保留在本地，不纳入版本控制；复验入口与结论记录在对应 Markdown 中。

| 记录 | 范围 |
| --- | --- |
| [协作启动卡片引导与跳转](collaboration-startup-guidance.zh.md) | 引导与卡片组成同一条回复、同 ID 重试和旧卡片兼容；复用现有 Room 导航，真实模型无额外 send 验证 |
| [协作 Room 通知收敛](collaboration-room-notifications.zh.md) | 创建成功后消息、通知和授权卡片留在协作 Room；原发起身份、旧通知和处理意图恢复保留 |
| [协作人工提醒与 Lead 沟通收敛](collaboration-human-attention.zh.md) | Lead 接收简短事实并统一说明；后台记录不自动变聊天卡片，仅授权保留内联按钮，必要兜底合并提醒；原合入结果只读观察 |
| [协作默认启动确认](collaboration-startup-default-confirmation.zh.md) | 默认原卡片选择后启动、显式即时启动参数、取消及已有启动恢复边界；复用现有执行流程 |
| [协作合入方式综合验收 M4](collaboration-merge-m4.zh.md) | 核心衔接收尾、固定候选两档业务闭环及最后正式交付唤醒修复；按用户要求停止扩验，零调用／DSH 崩溃恢复未完成，综合门禁关闭 |
| [协作通知、最终授权与处理恢复 M3b](collaboration-merge-m3b.zh.md) | 原会话 human mention、持久通知去重、原用户目标授权／暂不授权、原核对及正确 owner 恢复；真实平台／模型汇合仍留 M4 |
| [协作原循环自动推进 M2b](collaboration-merge-modes-m2b.zh.md) | 原 dispatcher 有界自动收尾、稳定请求、通知选择、控制及重启恢复；隔离宿主验证，公开放行仍留 M4 |
| [协作状态接入与展示 M3a.2](collaboration-merge-m3a2.zh.md) | 源会话只读事项、两档及完成依据、列表／拓扑／详情与处理人筛选；通知和卡片写入留 M3b |
| [协作统一动作及完成依据 M2a](collaboration-merge-modes-m2a.zh.md) | 作者报告、reviewed／automatic 原动作依据、准确结果与来源完成／结清、进度和依赖共用判定；自动调度及综合放行留 M2b／M4 |
| [协作合入方式启动交互 M1b](collaboration-merge-modes-m1b.zh.md) | 原启动卡片直接选择、准确模式／授权说明、旧卡片兼容与同 ID 重试；真实 HTTP 桌面／窄屏浏览器，自动执行及完整 launch 留 M2b／M4 |
| [协作合入事实与下一步 M0](collaboration-merge-m0.zh.md) | 有据的 Scion 原生门禁、严格 next／guidance、授权与结清提示；扩大 Room race 固定候选整组通过，真实综合旅程不在本阶段 |
| [协作代码综合验收 P4](scion-collaboration-code-acceptance-p4.zh.md) | 同一固定 macOS arm64 归档的非 Scion 真实 Git 合同、真实模型并行／返工／最终合入、浏览器及重启；失败记录与只读结清审计保留，日常服务未采用，关闭无证据仍 unknown |
| [删除后查询与旧 launch 防重放 P3](collaboration-conversation-lifecycle-p3.zh.md) | 原 catalog 删除后投影、只读合并查询、原 ID 写前拒绝及来源／Space 隔离；浏览器、真实模型／平台和原生包组合证据 |
| [协作房间安全删除 P2](collaboration-conversation-delete-p2.zh.md) | 人工／来源先 end 再进入原 delete owner、最小 catalog 凭据／容量与恢复、原 UI 衔接；删除后查询与组合验收已接续 P3 |
| [原对话结束协作 P1](collaboration-conversation-end-p1.zh.md) | 来源授权与 source-end、原 control 回执／结清、只读结束结果、submitted／暂停责任终止及同 ID 重启续接；删除和真实组合验收留 P2／P3 |
| [Scion 合入与收尾阻塞定位](scion-collaboration-code-blocker-diagnosis.zh.md) | 追到当前官方固定源码的目标 CAS／submission 消费／默认分支自动关闭条件，给出最小上游修复；已修复 TeamX 的 SUBMISSION_LOST 误归 unknown，P3.8 门槛仍待上游接通 |
| [协作正式入口联调 P3.8b](scion-collaboration-code-integration-p38b.zh.md) | 原认证入口／Workspace／成员／工具贯通准确准备、发布、评审返工、Epic／最终目标合入、结果核验、依赖和完成；同一固定隔离组合及持久成功恢复通过；后续 P4 已收口，日常服务未采用 |
| [协作受限组合接入 P3.8a](scion-collaboration-code-retained-claim-p38a.zh.md) | 固定隔离 Core／Hub 的排队／重启／到期保护、原 claim 收尾与成功证据恢复、unknown 封闭及原 Runner 结清／依赖通过；补原宿主最小装配；正式入口后续由 P3.8b 收口 |
| [受限组合历史探针](scion-collaboration-code-restricted-claim.zh.md) | 直接 retarget／受限合入／原 claim fenced close 的原始证据；按当时完整自动恢复标准停止，保留历史判定 |
| [协作代码联调准备 P3.8](scion-collaboration-code-integration-p38.zh.md) | 已有交接／拒绝补测；当前范围调整为正常自动闭环、已有证据恢复及缺证据异常停住待人工处理，后续 P3.8a 已完成固定隔离组合与最小接入，P3.8b 已在同一固定隔离组合完成正式入口联调，后续 P4 已在固定 macOS arm64 组合收口 |
| [协作产品入口与指导 P3.7](scion-collaboration-code-product-p37.zh.md) | 原 UI／overview 公共代码回执、准确阶段与责任人、来源与授权摘要、缺能力提示及 CLI／Agent 指导；完整 Scion 准入保持关闭 |
| [协作完成与依赖闭环 P3.6](scion-collaboration-code-completion-p36.zh.md) | 准确合入结果独立验收、原正式完成／只读恢复、本地结清、依赖与最终目标包含性及人类受限授权；通用隔离组件，Scion 原生收尾与完整准入仍关闭 |
| [协作受管合入 P3.5](scion-collaboration-code-merge-p35.zh.md) | 原 Runner 合入门禁、跨 Runner 目标协调、实际输入／结果回执、pending／unknown 只读恢复及 CLI／HTTP；通用隔离组件，Scion 原生目标保护与完整准入仍关闭 |
| [协作独立核验与原责任返工 P3.4](scion-collaboration-code-verification-p34.zh.md) | 作者版本／准确 Review 独立验收、原责任交接与两段返工、旧结论失效和只读恢复；通用隔离组件，完整策略及 Scion 合入／完成仍关闭 |
| [协作 Review 与交付绑定 P3.3](scion-collaboration-code-review-p33.zh.md) | 原 Review 创建／更新、准确 Snapshot 与交付门禁、原意图只读恢复、CLI／HTTP 和工具限制；隔离组件验收，真实 Scion 串接及完整准入仍待后续 |
| [协作受管发布 P3.2](scion-collaboration-code-publication-p32.zh.md) | 原 Runner 发布意图／实际 head 回执、锁外 I/O、只读恢复、CLI／HTTP 与新代码策略工具限制；真实 Git 与受控 Scion 组件，完整准入仍关闭 |
| [协作准确代码准备 P3.1](scion-collaboration-code-preparation-p31.zh.md) | 原 Runner 锁外准备、持久意图／回执、Baseline 冻结、维护／取消竞态与只读恢复；真实 Git 与受控 Scion 组件，完整新策略准入仍关闭 |
| [协作代码评审生命周期 P2.1](scion-collaboration-lifecycle-p21.zh.md) | 编码准入、执行权维护／观察、业务完成和归档分开判定；旧 submitted 责任、暂停／续租／停止／恢复和退役行为回归，新业务动作未接入 |
| [协作代码装配与回归 P2.3](scion-collaboration-assembly-p23.zh.md) | 正常 Catalog／独立账号／Workspace 只读链路、Runner 能力接口、步骤投影、新旧格式与缺能力拒绝；新写入口关闭，两项 Scion 门槛仍未通过 |
| [协作代码绑定与策略 P2.2](scion-collaboration-code-policy.zh.md) | 独立三类绑定、冻结授权、格式兼容拒绝、完整策略预检及原入口写前拒绝；新写入口关闭，后续装配与回归见 P2.3，两项 Scion 门槛仍未通过 |
| [协作代码评审边界冻结 P1.3](scion-collaboration-boundary-freeze.zh.md) | P1 消费者合同冻结，作者／结果验收、正式分步收尾、缺能力拒绝及上游复验条件；Scion 目标保护和安全收尾仍未通过，后续见 P2.1／P2.2 |
| [协作代码评审原生合同 P1.2](scion-collaboration-native-review-contract.zh.md) | 固定官方 CLI／真实 Hub 隔离核验完成：准确准备、包含性、返工与丢响应恢复；目标原子保护及 land 后任务收尾两项阻塞，后续冻结见 P1.3 |
| [协作代码评审最小接口草案 P1.1](scion-collaboration-code-contracts.zh.md) | 三类独立绑定、中性版本／评审引用、执行权／代码／评审消费者合同与小夹具；原生反馈见 P1.2，边界冻结见 P1.3，生产接入待后续 |
| [协作执行组合验收 P5](collaboration-combination-p5.zh.md) | 真实 Lead 自主验收／finish、隔离 Scion 串并行与恢复、浏览器、旧状态和资源分层证据 |
| [协作任务拓扑 P4](collaboration-topology-p4.zh.md) | 同源只读图、完整身份与依赖归一、环与外部依赖、画布导航；256 项容量、受控浏览器及 core／Scion 资源候选 |
| [协作验收诊断与纠错 P3.1](collaboration-acceptance-diagnostics-p31.zh.md) | 精确 reason／outcome／hint、完整验收顺序与稳定 ID；真实 Lead 自主纠错、结论复用、失效与未知写入对照、已有 Session 生效证据 |
| [协作侧栏与入口统一 P3](collaboration-sidebar-p3.zh.md) | 私信自然语言入口、原来源找回、公共侧栏导航、同源状态列表及 Markdown；受控浏览器与资源候选验证，真实组合留 P5 |
| [协作验收闭环 P2b](collaboration-acceptance-p2b.zh.md) | 准确交付验收、原 finish 门禁、补充核验／返工、版本修订、稳定回执与原成员恢复；真实组合验收留 P5 |
| [协作能力与原问题 P2a](collaboration-capability-questions-p2a.zh.md) | 新 launch 的 Lead 准备、撤权与人工控制保护、旧房间显式配置事件、Lead 原问题及真实答复归属；验收写入和组合验收留后续 |
| [协作状态事实 P1](collaboration-progress-p1.zh.md) | 共用阶段／运行状态／原因与责任人、完整身份和历史、scope／ready 来源及派发解释；human view／Lead overview 同源，能力准备／验收闭环及 UI 留后续 |
| [平台配置 C4 验收与修复](platform-configuration-cli-c4.zh.md) | C4a／C4b／C4c 独立证据；Scion 权限诊断、指引与浏览器夹具修复，真实模型、平台和产物恢复补验；旧冻结 Session 指引兼容已修复，本机所选范围通过 |
| [Gmail 选择结果 CLI 薄入口](platform-configuration-cli-c3a.zh.md) | C3a：冻结选择到原完整请求、schema 6 绑定、稳定 ID 和历史回执恢复；无新 HTTP／持久格式 |
| [Scion 仓库选择 CLI 薄入口](platform-configuration-cli-c3b1.zh.md) | C3b.1：确认结果到原仓库补丁，显式观察版本、稳定 ID、原回执与 Workspace 独立结果；无新 HTTP／持久格式 |
| [飞书群选择 CLI 薄入口](platform-configuration-cli-c3b2a.zh.md) | C3b.2a：显式添加／替换到原范围补丁，私聊／消息条件／进度保留、旧观察冲突与原回执恢复；无新 HTTP／持久格式 |
| [GitLab 项目选择 CLI 薄入口](platform-configuration-cli-c3b2b.zh.md) | C3b.2b：确认项目／过滤到原聚合补丁，显式观察、共同版本与独立采集状态、暂停 Todos 和原回执恢复；无新 HTTP／持久格式 |
| [平台配置 CLI：轻量帮助与使用验证](platform-configuration-cli-c2.zh.md) | C2：provider 帮助／任务过滤、同源示例与原 parser／writer、原回执验证；同模型三次 Scion 配置通过，工作仓库等待与完整切换证据分开，C3 按需、C4 独立 |
| [协作负责人启动、交付交接与续租诊断修复](collaboration-lifecycle-recovery.zh.md) | 按保存意图运行负责人、交付后定向报告、整体／成员暂停和重启边界、续租分类与原操作只读核对；隔离组件及 race 验证，现有服务恢复另验 |
| [协作发起链路组合验收](collaboration-launch-acceptance.zh.md) | L3：正常库／空库／中断恢复组合、生产浏览器和同模型六次真实 DSH；补全 scope 数组及任务根帮助，真实平台与产物升级仍独立验收 |
| [协作同来源跨 ID 防重复](collaboration-launch-intent.zh.md) | L2b：原创建锁内两次复查同来源意图、冲突返回原 launch／Room、保留原 ID 恢复和新 human 消息启动；历史多候选只读查询，组合验收留 L3 |
| [协作仓库预检与就绪状态](collaboration-repository-preflight.zh.md) | L1b：创建前只读基线检查、plan 独立 readiness、创建后复核与原部分结果／同 ID 恢复；跨 ID 去重及组合验收留后续 |
| [协作 launch 原结果查询与部分结果](collaboration-launch-status.zh.md) | L2a：来源 launch-status 纯读取、原阶段／部分结果与 CLI 保留、权限及无副作用／原 ID 恢复；预检前移与跨 ID 去重留后续 |
| [协作仓库验证与命令诊断](collaboration-verification-diagnostics.zh.md) | L1a：仓库／分支原因、角色与 Assignment 缺参诊断、TaskRef／stdin 同源帮助；保留创建顺序与部分创建边界，查询／预检前移留后续 |
| [Scion 协作 C5：组合验收与交付边界](scion-collaboration-c5.zh.md) | 本机代表性范围通过：真实自动 ready、运行中失效取消／结清、输入／重启组合、历史回归及容量边界；三项归档和实际归档进程的浏览器真实 Epic 通过；Linux amd64 部署差异补验通过，日常采用／多用户编码扩展另验 |
| [Scion 协作 C4b：多任务产品界面](scion-collaboration-c4b.zh.md) | 共享任务依赖快照、成员／历史、原问题答复、并发控制及准确集成交付；确定性多任务 Chromium 验证，真实组合留 C5 |
| [Scion 协作 C4a：单任务界面](scion-collaboration-c4a.zh.md) | 关联 Room 发起、定向补充、活动与控制、UI updates；桌面／手机 Chromium 与单项 race，所选资源验证；多任务产品和真实模型组合留后续 |
| [Scion 协作 C3a：串并行派发](scion-collaboration-c3a.zh.md) | 原生 ready／准确依赖版本、动态并发与在线成员事务、停止优先级及多 Assignment 恢复；确定性重叠执行与后置解锁验证，真实多模型组合另验 |
| [Scion 协作 C3b：协调与人工答复](scion-collaboration-c3b.zh.md) | 定向同伴消息、原问题公开／真实答复、暂停恢复、去重进展提醒及补充约束修订；实现与本地退出验收完成，归档／重启／迟到答复／新身份约束及相关 race 通过；真实组合另验 |
| [Scion 协作 C2c：控制与恢复](scion-collaboration-c2c.zh.md) | 持久控制、认领对账、原输入续办、执行后归档与新身份；恢复故障验证及一项隔离真实编码闭环通过 |
| [Scion 协作 C2b：单任务执行](scion-collaboration-c2b.zh.md) | 持久认领／私有句柄、原 MemberAgent 与定向输入、独立续租、交付核验、原生收尾及基本取消；确定性服务验证，完整恢复与真实编码留 C2c |
| [Scion 协作 C2a：受管成员事务](scion-collaboration-c2a.zh.md) | 关联 Room、固定任务源／角色、独立 worker／Workspace 准备及归档事务；故障重试与本地对账，模型／任务执行留 C2b／C2c |
| [Scion 协作 C1b：公共展示投影](scion-collaboration-c1b.zh.md) | 统一时间线／会话预览／人的未读与提及分类、原 Seq 分页；定向 race、前端及桌面／手机 Chromium 验证，完整 e2e 的既有阻碍单列 |
| [Agent 执行中输入 L0](agent-running-input-l0.zh.md) | 固定 DSH 安装包的两个 hook、原 ACP turn 与持久日志、根身份／公开依赖及 macOS SRT 最小路径探针通过；业务闭环与 Linux 采用留后续 |
| [Agent 执行中输入 L1](agent-running-input-l1.zh.md) | native＋MCP 私信两个检查点、正式消费与真实模型纠偏通过；取消／限额／查询降级／后续调度保持，群聊与安装采用留 L2／L3 |
| [Agent 执行中输入 L2](agent-running-input-l2.zh.md) | 双成员真实群聊、CLI、续办／Calendar、分页／图片和旧 Session 安全轮换／重启通过；最终安装与 Linux SRT 采用留 L3 |
| [Agent 执行中输入 L3](agent-running-input-l3.zh.md) | DSH 0.2.3-alpha.4／Node 26.13.1、最终归档、Linux SRT 与真实模型纠偏及安全升级通过；本地 macOS 已采用，日常 Linux 未升级 |
| [Agent 中断工作续办 W1a](agent-work-continuation-w1a.zh.md) | 隔离最小链路、原证明、准确 cursor 与成本基线；产品调度尚不创建工作 |
| [Agent 中断工作续办 W1b](agent-work-continuation-w1b.zh.md) | 三类正文及离线保护、附件引用复用、准确停止、重开／未知提交与容量背压；自动续办及采用仍待后续批次 |
| [Agent 中断工作续办 W2](agent-work-continuation-w2.zh.md) | 准确 History／重建／预算、单一相关上下文与新人类入口；工程及真实 Agent 小样本通过，自动调度及采用留后续 |
| [Agent 中断工作续办 W3a](agent-work-continuation-w3a.zh.md) | 健康同 Session 空 Inbox 自动续办、持久次数／退避、精确停止与有限重试；故障换代／重启及采用留 W3b／W4 |
| [Agent 中断工作续办 W3b](agent-work-continuation-w3b.zh.md) | 故障换代／重启、Calendar／管理边界及原安全门禁；真实 DSH＋受控上游 CLI／MCP 验证通过，完整验收及采用留 W4 |
| [Agent 中断工作续办 W4](agent-work-continuation-w4.zh.md) | 完整工程矩阵、八项真实模型样本、DSH 故障／重启复验、桌面／手机准确停止和成本；隔离验收通过，既有全量测试与实际采用条件单列 |
| [平台模块化 M1：GitLab 项目读取](architecture/platform-modularization-m1.zh.md) | 所选 API／CLI 贡献、原准入／lease／Call、取消与晚结果保护；空／GitLab 单选／原默认的依赖和实际符号探针，其他平台残留明确保留 |
| [平台模块化 M2a：Scion 完整边界](architecture/platform-modularization-m2a.zh.md) | 授权会话、仓库读取、成员通知与 Workspace 归属；原 writer／取消和实际结清；四组合 selected/v1 的依赖／符号、API／CLI、嵌入资源与浏览器验证；保留全量 Room 超时限制 |
| [平台模块化 M2b：GitLab 完整边界](architecture/platform-modularization-m2b.zh.md) | 原生授权／托管应用／连接与 CLI、耦合通知／成员配置／历史 codec、Workspace 和 UI 归属；保留原提交与结清 owner；四组合依赖／符号、资源／浏览器与阶段回归通过，列明既有飞书测试及真实环境限制 |
| [平台模块化 M2c：飞书完整边界](architecture/platform-modularization-m2c.zh.md) | 授权／连接、权限、读取、成员工具／通知和 UI 归所选应用；实际程序／资源四组合通过；列明全量 Room 批次超时与真实平台验收限制 |
| [平台模块化 M2d：Gmail 现有能力对齐](architecture/platform-modularization-m2d.zh.md) | 所选 OAuth 提示与连接参数、声明／持久证据核验；保留读取／通知和公共生命周期；四组合程序／资源／浏览器／打包准入及定向回归通过，真实 Google 门槛独立 |
| [平台模块化 M3.1：账号访问与独立作者贯通](architecture/platform-modularization-m31.zh.md) | 公开 AccountHTTP／Process 与单次查询访问、Scion 共用受限执行、独立 module 的真实 HTTPS／进程和正常成员 CLI；取消结清、切换／重开及 race，删除过渡接线与测试生产包装 |
| [平台模块化 M3.2：贡献接点与合同收口](architecture/platform-modularization-m32.zh.md) | 第二同型仓库按来源定位，原 Workspace owner／旧 intent／独立重试；公开作者工具与持久通知／原 ID／unknown，四个实际资源代表、浏览器及 race；M3.2L 与联合冻结另验 |
| [平台模块化 M3.2L：Linux 多用户差异](architecture/platform-modularization-m32l.zh.md) | 实际三平台 standard／selected-v1 的普通 UID、双用户／Space 隔离、受限账号访问、原通知／Workspace 支持范围及实际 SRT／ACP；生命周期与个人入口回归通过，日常服务保持不变 |
| [平台模块化 M3.3：联合验收与合同冻结](architecture/platform-modularization-m33.zh.md) | 16 唯一静态组合、七个内置资源／浏览器代表、独立作者／第二仓库、旧状态与 race；最终输入关联实际 Linux／SRT，冻结公开／内部及错误／存储边界，M4 另验 |
| [平台模块化 M4：默认产品与实际交付](architecture/platform-modularization-m4.zh.md) | 无平台 core、旧包／配方与简洁包名兼容；六份本机归档、三份 Linux 归档、快照／离线消费者、真实 launchd／systemd 安装、同组合升级及备份恢复；日常服务保持不变 |
| [Gmail 标签对话卡片与双入口 LF3b](gmail-lf3b.zh.md) | 共用编辑器、原生选择载荷、不可变确认、成员配置引用与真实回执、旧版本拒绝；浏览器／真实模型／真实 Gmail 分别记录，保留自然新来信门槛 |
| [Gmail 通知设置与标签编辑 LF3a](gmail-lf3a.zh.md) | 共用值编辑组件、设置详情搜索／包含排除／清空／恢复、失效标签与诊断；原 HTTP 保存及作用域围栏，受控桌面／手机通过；对话卡片另属 LF3b |
| [Gmail 通知过滤与保存 LF2](gmail-lf2.zh.md) | Config／State v2、单封标签过滤、HTTP／成员 CLI、旧 v1 覆盖保护、独立来源离线事务和恢复；真实过滤来信及设置／卡片另验 |
| [Gmail 标签发现 LF1](gmail-lf1.zh.md) | 受限标签目录 HTTP／成员 CLI、完整性校验和原租约单次 401 恢复；受控／race 与真实个人账号 28 个标签查询通过，过滤与界面另属 LF2／LF3 |
| [Gmail 个人可选交付与兼容](gmail-g4.zh.md) | G4 所验 macOS ARM64 开发交付完成：16 静态选择、7 份 core／standard／full 代表归档、完整 smoke、实际消费者及第二版本兼容；缺授权／codec 拒绝且保存树不变，未生产安装或发布 |
| [Gmail 个人通知与持久 Inbox](gmail-g2.zh.md) | G2 已实施：历史增量／恢复、原 pending／持久收件确认、成员设置／卡片、保存引用；真实 19:00 起点回补 3 封、Agent 与桌面／移动视口通过，真实新到信另验 |
| [Gmail 个人只读工具](gmail-g1b.zh.md) | G1b：搜索／分页、受限 MIME／正文／会话、账号与成员游标隔离、只读引用；真实个人单账号、Agent 指引及桌面／移动视口恢复通过，通知与交付另验 |
| [Gmail 个人卡片连接](gmail-g1a.zh.md) | G1a：同一 OAuth owner、对话卡片授权、成员工具、元数据读取与个人单账号真实刷新／重开；后续只读工具见 G1b |
| [Gmail G0：官方 CLI 与部署合同](gmail-g0.zh.md) | 历史 CLI 路线评估；当前方案已转为 TeamX 原生 OAuth／REST，实际个人连接及读取见 G1a／G1b |
| [仓库脱敏 S4：v0.0.5 发行](repository-sanitization-s4.zh.md) | S3 干净历史接续、8 包原生构建及下载复验、公开前源码／实际产物扫描、正式发行与临时凭据清理 |
| [执行故障恢复与归属边界](execution-recovery.zh.md) | 观察容错、EOF 后自动恢复、真实 native／SRT 工具及内部子任务退出边界、局部索引与扫描对照；取消／结清屏障保留 |
| [Scion 执行 R4.2：真实并行与故障组合](scion-execution-r42.zh.md) | 同一最终 Linux／SRT 候选 802.66 秒完整通过：双 Space 并行、慢准备续租、claim 失效结清、恢复、准确依赖原生集成、三份独立测试／完成、退役与稳定页面；内部 candidate 门禁移除，发行及日常服务采用另行处理 |
| [Scion 执行 R4.1：多用户装配与单 worker 生命周期](scion-execution-r41.zh.md) | 候选能力、动态私有副本与原准备记录；正式 Linux／SRT 的单 worker 停止、暂停、续租、编码交付、恢复、独立测试、关闭及退役通过，R4.2 与日常服务采用另验 |
| [Scion 执行 R3：首批组合与原流程回归](scion-execution-r3.zh.md) | 正式装配、回执身份与代理故障修复；Linux 并发／强杀、原 Session／保留 release 和双 Space 浏览器通过，Web 复用 R2.2 基线，日常服务未升级，R4 另验 |
| [Scion 执行 R2.2：普通 Room 与产品闭环](scion-execution-r22.zh.md) | 隔离候选的成员 cwd、Scion 类型入口、原通知关联与真实开发／Review／浏览器组合通过；R2 完成，R3 与 Linux 协作另验 |
| [Scion 执行 R2.1：Workspace 准备与基本恢复](scion-execution-r21.zh.md) | 候选私有根、最小授权、启动／结清回执、失败重试及基本恢复通过；真实产品闭环见 R2.2 |
| [Scion 执行 R1b：Linux 调用预算复核](scion-execution-r1b.zh.md) | 六类正式消费者首次／连续调用与四路有界并发达标；保留逐次核验，无缓存或生产优化，R1 完成 |
| [Scion 执行 R1a.2：共用消费者与内部核验](scion-execution-r1a2.zh.md) | 账号、通知、WithPrepared 与服务私有消费者接通同一后端；Linux 15 条命令、慢业务与续租并发、HTTP 凭据寿命与通知生命周期通过，R1a 完成 |
| [Scion 执行 R1a.1：正式工具与命令结清](scion-execution-r1a1.zh.md) | 正式 tools run 及内部 version／whoami 进入 SRT；可信退出与 signal、I/O、取消、后代／代理结清和双 Space 基础拒绝通过；其余消费者见 R1a.2 |
| [Scion 执行 R0：2026-12-10 复验](scion-execution-r0-20261210.zh.md) | scn 0.1.33／Node 26.13.1／SRT 0.0.83 的 Core／Hub 代理、TLS、旁路拒绝、目录及基础结清通过，成功核验低于 8 秒；正式工具接入见 R1a.1 |
| [Scion 执行 R0：旧组合兼容性与基线](scion-execution-r0.zh.md) | 保留 2026-11-30 的 scn 0.1.13 gRPC 代理失败和历史调用／目录／生命周期证据 |
| [Session 运行环境兼容：阶段 3](session-runtime-s3.zh.md) | 同一归档双用户升级／重启／备份恢复与原会话通过，冷读校验优化及线上采用完成；线上 7 个当前目标仅确认兼容预检通过 |
| [Session 运行环境兼容：阶段 2](session-runtime-s2.zh.md) | 旧受管描述／精确基线、备份导入、旧收据规范化、历史前置失败与原 pending；隔离 Linux 原会话／无映射新代恢复通过，线上采用留阶段 3 |
| [Session 运行环境兼容：阶段 1](session-runtime-s1.zh.md) | 双摘要与统一比较、新收据／新 generation、真实宿主库更新后的原 Session 恢复；旧数据适配见阶段 2 |
| [统一对话交互卡片](conversation-interaction-cards.zh.md) | K1：独立 Agent 行与结果摘要；K2：前端平台模块与共享授权；K3：后端平台处理、公共版本重查与终态回执；定向 race／Chromium 通过，整体本地失败及真实专项门槛见记录 |
| [平台程序绑定与 GitLab／Scion CLI 一致性](platform-program-dependencies.zh.md) | 程序依赖阶段 1–3：三个平台程序与连接身份分离、Linux 完整产物验收及同包实机升级；原通知／成员工具恢复，原 onboarding 续跑及真实刷新未验 |
| [个人空间重置](space-reset-personal.zh.md) | 重置阶段 1：持久操作、结清与保护清理、配置／模板初始化、页面与缓存隔离；真实 DSH／模型、浏览器及进程中断验证 |
| [Linux 多用户空间重置](space-reset-hosted.zh.md) | 重置阶段 2：私有 CLI／临时材料清理、用户停用与资源准入、默认模型和隔离；真实 Linux 凭证材料与网关验证，正式安装组合门槛保留 |
| [Space 重置安装交付验证](space-reset-delivery.zh.md) | Linux amd64 standard／SRT 开发包的新装、旧包升级、正式服务与重置冒烟通过；修复 root 维护的登记 UID 检查，日常服务未变 |
| [空间部署与恢复验收](space-deployment.zh.md) | 本轮开发部署与实机预验收已收尾，alpha 留存人工验证；真实登录／模型首用、同模式升级及旧运行指纹通过；源码补包、备份容量、完整恢复及正式 S5a 出口保留 |
| [Linux standard 的 SRT 打包与安装](srt-packaging.zh.md) | 空间 S5.0：固定 SRT 资源、宿主依赖、安装／升级与开发归档验证；首发冻结及 S5a／S5b 门槛保留 |
| [空间归档、结清与恢复](spaces-archive-restore-s2b.zh.md) | 空间 S2b：原 owner 结清、超时保留、新运行对象恢复及独立后台运行 |
| [平台工具与私有 CLI 上下文](platform-tools-admission.zh.md) | 空间 S3b.2a：工具准入、托管 Git 禁用与 Linux 飞书私有凭据上下文；真实飞书验收门槛保留 |
| [独立 SRT 隔离检查](srt-independent-isolation.zh.md) | 空间 S3a.1：文件、网络与监督条件的独立实测；DSH 接入见执行记录 |
| [SRT 与 DSH 隔离检查](srt-dsh-isolation.zh.md) | SRT 包装 DSH 的原始兼容性证据与边界 |
| [OpenCSG SSO 与用户生命周期](opencsg-auth-preflight.zh.md) | S4a 代码及本地闭环；Linux 安装实例真实单账号登录／模型首用、显式开放认证后准入；真实多账号／远端撤权及正式门槛保留 |
| [测试改造最终验收](test-suite-final-validation.zh.md) | F5：固定快照完整 integration／race、身份与时序夹具修正、成本分布及停止决策；CLI／Space 失败与未达预算保留 |
| [Workspace 夹具隔离](workspace-fixture-isolation.zh.md) | F4：私有 Git／HOME 环境、真实准备与重启边界、四槽并行和局部成本对照 |
| [Lark 图文动作职责拆分](lark-image-action-responsibilities.zh.md) | provider 真实发送协议、Room 账本与租约承接、重型组合退出及整族验证 |
| [动作 ledger 恢复分工](action-ledger-recovery.zh.md) | 测试 F3：四类真实落盘故障改由新组件重读，保留文本／图片真实进程恢复；回执与身份补强、健康修复和局部收益判断 |
| [Lark 配置族编译 CLI 夹具](lark-configuration-cli.zh.md) | F2 首族：只读原生协议、私有身份／scope／门闩、真实进程取消；整族对照、构建复用与扩散门槛 |
| [平台配置规则减装配](platform-configuration-rules.zh.md) | F1：补丁规则最小依赖、单成员连接夹具、请求拒绝及正式访问身份修复；相关族对照与未验边界 |
| [空间执行隔离路线验证](space-execution-isolation.zh.md) | 空间 S3a 历史探针：DSH／文件／Shell／CLI、UID／容器及取消恢复证据保留；每空间业务 worker 路线已被替代，下一步 S3a.1 验证 SRT |
| [空间与执行资源准入](space-resource-admission.zh.md) | 空间 S3b 部分实现：共享核心中的空间／占有 Session 额度及结清释放保留；SRT 接入、工具链／硬资源与组合验收仍未完成 |
| [Agent 执行环境接入与恢复](agent-execution.zh.md) | 空间 S3b.1 完成：原生／SRT 执行合同、非 root 真实 DSH 的 MCP／CLI 回调、取消／故障／重启恢复／轮换及资源结清；多用户仍关闭 |
| [GitLab 服务应用与空间私有授权](gitlab-service-applications.zh.md) | 空间 S4b：共用授权编排、控制面应用与 Secret、按空间提交 grant、管理员轮换／停用及结清；真实 GitLab／Linux 发布验收留 S5 |
| [共享服务与真实模型增量验收](shared-service-acceptance.zh.md) | 空间 S3b.3 增量通过：同服务双空间、真实模型 MCP／CLI、A 归档时 B 继续执行、原 Session 恢复及结清；正式出口仍等待 S3b.2a 真实飞书验收 |
| [多空间创建、切换与独立运行](spaces-create-switch-s2a.zh.md) | 空间 S2a：创建／改名／切换、私有运行时与凭据、目录占用、后台恢复、双真实 DSH 与双 AIO 验收；归档／重开留 S2b |
| [默认空间与正式身份](space-identity-s1a.zh.md) | 空间 S1a：可恢复 User／Space 登记、原地归属、统一默认空间授权、浏览器与执行身份；运行时装配见 S1b |
| [默认空间运行时与部署装配](space-runtime-s1b.zh.md) | 空间 S1b：实际个人组合、默认 SpaceRuntime、配置与资源归属、原关闭权威、超时保留及原 Session 恢复；S1 完成；创建／切换见 S2a |
| [Computer 首版发布与采用](computer/release-adoption.zh.md) | C4：旧 MCP／environment 入口退出、可选 Runtime 打包、双真实 DSH 与 Chromium 组合、升级采用与无容器复核 |
| [Computer 本机 Docker 托管启停](computer/docker-lifecycle.zh.md) | 本机固定镜像、全局创建／启动／结清停止、资源归属与重启恢复；发布与真实平台验收边界单列 |
| [Computer 成员能力与 Agent 执行](computer/agent-capabilities.zh.md) | C2：统一 MCP、成员开关、Session 能力、外部执行结清／轮换；真实模型文本／像素任务、关闭后请求 Schema 和离线普通回合证据 |
| [Computer 观看与人工接管](computer/view-control.zh.md) | C3a 统一电脑面板、服务端只读、排他接管、输入退出 Fence、暂停意图和真实双屏／浏览器验收；文件交付后置，日常采用另见 C4 记录 |
| [Computer 全局设置与在线连接管理](computer/online-connection.zh.md) | C1b：在线接入、私有凭据、原子配置与单一应用操作、逐屏结清／重启、无容器路径及真实 AIO／浏览器组件；成员与 Agent 闭环留 C2 |
| [受管 Computer 与 AIO Screen Runtime](computer/managed-runtime.zh.md) | C1a：Provider／Screen、认证管理入口、唯一原生调用、去重与 fencing、Drain／Stop、双屏真实 AIO 与 Runtime 崩溃恢复；设置和 Agent 接入留后续阶段 |
| [共享 Computer 双屏运行可行性](computer/runtime-feasibility.zh.md) | C0：固定新版 AIO 派生镜像、独立登录与双屏操作、21 项原生工具、只读观看、单屏停止和容器重启；正式服务与 Agent 接入留后续阶段 |
| [右侧环境画面与人工接管](agent-sandbox/environment-viewer.zh.md) | 历史旧入口，已由共享 Computer 替代；noVNC 侧栏、独立网关配置、暂停与交还、成员与登录隔离；真实 AIO 输入／虚构登录和受控 Agent 恢复验收 |
| [Agent 工具目录精简投影](agent-tool-discovery.zh.md) | S3b：明确 Agent 字段、准确入口与配置授权、可用性及修复诊断；所选组合验证和八回合真实模型只读对照 |
| [现有工具绑定总开关短路径](agent-tool-toggle.zh.md) | S3a：服务端冻结现有绑定和授权、稳定回执、休眠授权恢复、并发复核与撤权结清；完整编辑合同保留 |
| [DSH 内部助手操作与生命周期验证](agent-collaboration-boundaries.zh.md) | S2a：打包版本、子 Agent 实际工具与成员边界、取消／关闭及恢复／轮换证据；逐项兼容限制与修复单，不代表完整 S2／P4b |
| [工作区图片、相对资源与下载](workspace-resources-and-downloads.zh.md) | F3：图片验证与放大、文档相对链接／锚点、图片预算和有界下载；隔离 HTTP／浏览器证据，真实模型闭环留 F4 |
| [Agent 常驻流程收敛](agent-resident-guidance.zh.md) | S1d 候选：已有 topic 的直接路由与安全边界、最终工厂指导和分层验证；URL 真实模型成本门槛未闭合，未切换日常 Session |
| [飞书嵌套动作别名评估](agent-lark-action-alias.zh.md) | S1c-C2：共享合同／回执对照、最终输出 Call 所有权差异与保留结论；不删除别名、不改生命周期 |
| [飞书保存目标读取入口收敛](agent-lark-read-entry.zh.md) | S1c-C1：根 lark read 别名移除，准确 ENTRY 的正文／上下文分页、账号恢复及隔离；原 Runtime/Host、HTTP 与结清保留 |
| [GitLab 发送 Skill 按任务加载](agent-gitlab-send-skill-topic.zh.md) | S1b-B2：准确 ENTRY 的 managed-send topic、文本／图文与准确讨论、跨轮目标复用和 unknown 恢复；默认完整指南兼容及分层验证 |
| [平台设置 Skill 按任务加载](agent-platform-skill-topics.zh.md) | S1b-B1：通知总开关、选择卡片两个自足 topic；公共路由、异步恢复、完整指南兼容及分层验证 |
| [Agent 后端身份与通信说明](agent-backend-guidance.zh.md) | S1a-A3：公共身份边界、DSH 内部通信与 review 归属；真实模型对照、子 Agent 指令接收证明及 Session 生效边界 |
| [Agent 正常业务指导校正](agent-business-guidance.zh.md) | S1a-A2：流式输入/来源恢复、事项自动关联与结算、准确工具入口和托管发送指导；隔离模型对照及 Session 生效边界 |
| [GitLab 隔离托管图文动作](gitlab-image-send-s1.zh.md) | 阶段 1：项目原图上传、单次评论／准确讨论回复、回读与最小 Agent 合同；后续真实 Agent 与恢复见阶段 2 |
| [GitLab 图文 Agent 使用与恢复](gitlab-image-send-s2.zh.md) | 阶段 2：指引／字段反馈、普通 Room／默认助理各 16 场景真实 DSH、独立进程恢复／并发与定向 race；正式图文保持关闭，真实 GitLab 验收见阶段 3 |
| [GitLab 图文真实验收与开放](gitlab-image-send-s3.zh.md) | 阶段 3：真实 Agent 发布、原图下载比对、独立进程回执重查、真实通知回流和浏览器验证；正式注册开放，日常服务／Session 未切换 |
| [GitLab 完整 URL 托管目标入口](gitlab-image-send-s4.zh.md) | 阶段 4：完整 MR／note／discussion URL 核实及稳定引用，全新成员托管链路、真实只读定位和两条授权发布；保留首次模型审计失败及分层复验边界，日常服务未重启 |
| [所选账号核验与运行绑定：飞书切片](architecture/platform-account-runtime.zh.md) | P2r.2a.1（飞书）完成，整批随 Scion／GitLab 切片闭合：所选连接运行对象、飞书程序／私有目录与账号队列绑定，核验／发现／权限／连接复用共用原实现；版本重查、通知恢复和 Call 结清保持，其余调用族留后续 |
| [Scion／GitLab 账号运行绑定](architecture/platform-account-runtime-scion-gitlab.zh.md) | P2r.2a.1 剩余两平台切片：所选核验／发现、准确私有根和程序、应用 Source／grant 观察与原 Use／lease；三平台 2a.1 整批闭合；读取与普通工具见 2c.1 记录 |
| [带账号只读工具扩展接入](architecture/platform-account-extension.zh.md) | P6a 已完成：所选 profile 编辑、正常连接／成员工具与消息读转接；第四平台两账号／两成员、另一标识、实际 HTTP／CLI／桌面手机 Chromium、取消与 race 通过。通知及公开作者／交付见下两项 |
| [通知扩展到持久 Inbox](architecture/platform-notification-extension.zh.md) | P6b 已完成：所选严格配置、普通人类／成员入口、轮询设置及受控后台持久收件；两账号隔离、失败恢复、容量／撤权、原受管动作及桌面／手机验证；公开作者／交付见下项 |
| [P6c 独立作者与静态交付](architecture/platform-author-delivery-extension.zh.md) | P6c 已完成：公开账号声明、独立 module、16 选择＋默认入口、旧资源格式、4 份 macOS ARM64 core／standard 归档及兼容边界；真实 Gmail 与其他正式目标另验 |
| [三平台通知应用](architecture/platform-notification-application.zh.md) | P2r.2b：飞书 messages、GitLab events／todos、Scion workitems 的所选运行绑定、配置／成员范围、恢复和诊断；原 writer、Calls／lease、pending 和持久收件后确认保持 |
| [所选平台读取与普通工具执行](architecture/platform-tool-reads.zh.md) | P2r.2c.1（三平台）：飞书消息／文档／保存目标、GitLab API／项目与普通 CLI、Scion 仓库／私有凭据和程序适配；原 Call、OAuth lease、输出／撤权结清保留；动作／Workspace 见 2c.2，附件下载与联合依赖出口留后续 |
| [三平台引用、动作与 Workspace 平台适配](architecture/platform-reference-actions.zh.md) | P2r.2c.2：所选飞书／GitLab 引用与文字／图文动作、grants／self evidence，GitLab／Scion Workspace 原生准备；原 Call／lease、dispatch／账本和 Workspace writer 保持，附件下载与联合出口留后续 |
| [原生图片与附件适配](architecture/platform-attachments.zh.md) | P2r.2c.3：飞书／GitLab 图片定位、账号／来源关系核验与下载经所选实现；聊天／Inbox 和 Agent 材料共用，Scion 不适用；原 Call／lease、预算和交付前重查保持 |
| [三平台保存内容与普通离线读取](architecture/platform-saved-inputs.zh.md) | P2r.2d.1：共享输入使用所选 codec，恢复／清理前只读校验三平台保存输入与未结动作能力；原消费、目标及回执保持，缺能力拒绝且保存证据不变；必要转换与八组合联合出口另验 |
| [旧升级路径依赖退场与兼容验收](architecture/platform-upgrades.zh.md) | P2r.2d.2：飞书旧 schema 使用所选升级贡献，GitLab 旧设置复用所选订阅投影；离线通知升级不绑定运行能力，原备份／journal／恢复保持，本轮无需新格式迁移；八组合联合出口另验 |
| [八种平台组合联合入口验收](architecture/platform-matrix.zh.md) | P2r.2 初次扫描历史：八组可构建／启动，七个裁剪组合当时有原生回引；后续编译边界与最终联合结案分别记录 |
| [GitLab 编译边界闭合](architecture/platform-gitlab-compilation.zh.md) | P2r.2e.1：项目纯值／读取合同／成员回执与部署摘要移除 GitLab 原生回引，保留原 lease／Call／版本重查；排除 GitLab 与完整公开入口构建／启动通过，后续平台及联合证据分别记录 |
| [Scion 编译边界闭合](architecture/platform-scion-compilation.zh.md) | P2r.2e.2：仓库与创建证据纯值、收窄旧读取合同及来源常量，拆出 Workspace 静态校验；原凭据／Call／版本复查保持，排除 Scion 与完整公开入口构建／启动通过，后续飞书及联合证据分别记录 |
| [飞书编译边界闭合](architecture/platform-lark-compilation.zh.md) | P2r.2e.3：聊天／关系／消息请求纯值、所选聊天查询及旧消息读取，移除 Room 客户端桥与原生错误解释；排除飞书和完整入口通过构建／依赖／启动；最终联合出口见 2e.4 结案，P5 后续实施 |
| [八组合联合复验与结案](architecture/platform-matrix-closure.zh.md) | P2r.2e.4：八组公开入口依赖／构建／启动、受控资源隔离、七组有状态通知 worker 重开及工具入口、离线／缺能力证据通过；P2r.2 闭合，后续 P5a／P5b |
| [Gordis Build 链接元数据 SDK](architecture/gordis-build-linker-sdk.zh.md) | P5a.1a 已完成：受控字符串链接赋值与记录、固定版本获取及独立 fixture 验证；P5a.1b 见下一条 |
| [TeamX 最小配方与构建元数据](architecture/teamx-build-recipe.zh.md) | P5a.1b 已完成：独立构建模块、稳定组合、原链接元数据／来源及 manifest 关联；开发与干净标签夹具通过，八组合及打包留后续 |
| [公开入口构建矩阵](architecture/teamx-build-matrix.zh.md) | P5a.2：八平台集合及外部工具／Skill 构建，依赖、发现／指引及隔离启动；固定发布模块无本地映射单独验证 |
| [原流水线打包接纳](architecture/teamx-build-packaging.zh.md) | P5a.3：确切 Build binary／记录接纳、所选辅助程序计划、签名前后摘要及默认 standard 完整 smoke；P5a 闭合，裁剪资源／安装留 P5b |
| [依赖供应与缓存](architecture/teamx-delivery-dependencies.zh.md) | P5b.1a：八组合供应／辅助程序／许可证与 manifest 推导、实际集合缓存及默认包完整 smoke；历史供应切片记录，消费者见下一行 |
| [交付消费者与升级边界](architecture/teamx-delivery-consumers.zh.md) | P5b.1b：smoke／doctor／服务归档同一投影、安装与备份组合记录、同组合更新及跨组合拒绝；P5b.1 闭合，资源与裁剪安装出口待后续 |
| [隔离资源构建机制](architecture/teamx-build-resources.zh.md) | P5b.3a：所选编译输入隔离导出、准确 embed 与原／派生摘要、本地映射及漂移拒绝；默认／受控差异实际候选通过，完整资源排除留 3b |
| [Scion 前端设置切片](architecture/platform-scion-settings.zh.md) | P5b.2a：专属 DOM／样式、按所选能力挂载／清理、共享日期与通知协调；默认／仅 Scion／排除的桌面手机页面通过，GitLab 后续见下一项 |
| [GitLab 前端设置切片](architecture/platform-gitlab-settings.zh.md) | P5b.2b：连接／events／todos 专属 DOM、样式与按能力挂载清理，保持共用配置和独立频道；桌面手机三集合及 Scion／消息回归通过，后续 P5b.2c |
| [飞书前端与共享装配结案](architecture/platform-lark-settings.zh.md) | P5b.2c：飞书表单／聊天选择／样式归平台，八集合挂载及生命周期、三平台浏览器与完整 Web 回归通过；P5b.2 闭合，资源排除留给 3b |
| [所选平台资源生成与八组合排除](architecture/teamx-selected-resources.zh.md) | P5b.3b：同一平台集合生成静态 JS／CSS／HTML 模块与准确 embed、原／派生打包盘点，八集合及外部工具实际资源／HTTP／Skill／Chromium、默认归档完整 smoke 通过；P5b.3 闭合，安装及旧数据联合出口留 4 |
| [归档、安装与兼容联合出口](architecture/teamx-delivery-closure.zh.md) | P5b.4：本机八组合 standard、core 代表及同组合新版共 11 份真实归档，8 组安装／停止、16 个浏览器页面、升级恢复与跨组合拒绝通过；其他正式目标保留各自产物门槛 |
| [Linux 服务关键差异补验](architecture/teamx-delivery-linux.zh.md) | P5b.4 Linux：实际部署 standard／SRT 组合的原生归档、systemd、普通账号、真实 DSH／ACP、同组合升级及恢复功能补验通过；通用矩阵复用，现有服务未升级，失败轮及稳定性边界单列 |
| [三平台选择与候选查询](architecture/platform-selections.zh.md) | P2r.2a.2：所选校验／分页／提交核验、原生 DTO 归平台；原版本重查、并发赢家、冻结回执与 Workspace 预留保持，无需迁移保存格式 |
| [三平台完整连接与授权](architecture/platform-authorization.zh.md) | P2r.2a.3：飞书 setup／登录／补权／退出、Scion 原生登录／清理、GitLab OAuth／应用所有权及所选服务应用控制面；原 session／writer／flight／lease 和结清保持，JSON 无需迁移 |
| [平台消息展示贡献](architecture/platform-messages.zh.md) | P2r.1c：聊天／Inbox 共用所选只读贡献，原生正文／头像归平台，历史回退、安全 token 与作用域重绘；资源裁剪留 P5 |
| [平台能力摘要与接入选择](architecture/platform-capabilities.zh.md) | P2r.1b：Agent／usage／UI 共用短能力事实、首页与卡片跟随选择、失败重供、保存 Session 和受控恢复；消息与资源裁剪留后续 |
| [平台指引贡献与有效资源读取](architecture/platform-guidance.zh.md) | P2r.1a：公开 Skill／主题／Workflow／help 贡献、同一 Catalog 选择、内置正文归属、受限说明及外部 module 实际读取；Agent／接入选择见 P2r.1b，消息与资源裁剪留后续 |
| [飞书内置工具应用运行边界](architecture/tool-runtime.zh.md) | P2t：所选工厂运行绑定、help／read／actions 应用与 HTTP 分离、共享原图宿主及原 Calls／动作结清；其余 R6 调用族与产品裁剪留后续 |
| [通知来源运行绑定](architecture/notification-runtime.zh.md) | P2n：飞书 messages 显式 Bind／准入／加载、原 owner 与结清；外部通知 module 的持久投递、重开与缺 codec 保护 |
| [外部本地工具公开装配](architecture/extension-assembly.zh.md) | P1b：公开 Tool／Compose／boot、正常默认入口、显式选择贯穿离线操作；独立 module 的发现／执行与结清验收，产品裁剪留 P2r／P5 |
| [公共平台目录与内置工厂解耦](architecture/platform-catalog.zh.md) | P1a：通用目录与三个内置工厂分包、专用来源查询绑定、默认完整入口及依赖／定向验证；外部作者入口与产品裁剪留后续 |
| [扩展与按需构建的基线及分支交接](architecture/plugin-handoff.zh.md) | P0：当前工作树、owner／锁／关闭链、Gordis／Build 发布 API 与定向验证；平台 P1a 可进入，DSH 跨包前须收敛宿主操作，保留组件超时与未验收范围 |
| [飞书完整托管图文动作](lark-image-send-s2.zh.md) | 隔离 self／群原图上传与单次发送、完整内容冻结和最终授权复核；真实验收与正式开放见阶段 4 记录 |
| [飞书图文 Agent 使用与恢复](lark-image-send-s3.zh.md) | 指引、可选图片权限修复、独立进程恢复与并发、浏览器及两种入口各 12 回合真实 Agent 隔离验收；阶段 4 真实开放见下条 |
| [飞书图文发送：真实验收与开放](lark-image-send-s4.zh.md) | 阶段 4 真实 DSH／飞书六样本、同 ID／重启恢复及回流通过，正式 self／指定群图文已注册；含历史 unknown 修复证据与部署采用边界 |
| [Room 图片附件完整链路验收](room-image-attachments-acceptance.zh.md) | 阶段 4 真实 HTTP／存储、Chromium、重启、原请求重试和真实 DSH 读图／History；实体手机待用户验证 |
| [Room 图片附件客户端](room-image-attachments-client.zh.md) | 阶段 3 选图／粘贴、草稿恢复、消息预览及模拟 HTTP 浏览器验证；后续真实验收见上条 |
| [Room 图片附件读取](room-image-attachments-reading.zh.md) | 阶段 2 正式读取／History、本地 resolver、来源去重与交付保护；前端见上条，完整真实验收留阶段 4 |
| [Room 图片附件存储](room-image-attachments-storage.zh.md) | 阶段 1 对象持久化、HTTP、消息合同与回收；Agent 适配见上条 |
| [测试健康度与核心回归提速](test-suite-health.zh.md) | T1–T4 修复、提速、规则下沉与浏览器分层证据；核心全仓 7 分 33 秒通过、预算未达；最新完整集成见第四批记录，全仓 race 待验 |
| [Room Worker 轻量夹具 P11](room-worker-fixture-p11.zh.md) | 消息、身份、暂停与回执用例迁移，保留原生 Claim 和释放验证 |
| [Room 独立夹具有界并行 P10](room-parallel-fixture-p10.zh.md) | 首批 39 项评估、37 项复用四槽；切片中位数减少 33.0%，单并发及两轮 race 通过；Room 核心整包仍在 12 分钟超时 |
| [Room 授权与工具测试收缩](authorization-tool-matrix.zh.md) | §9.2 第二批：动作规则及工具矩阵承接、模型夹具收缩；切片约缩短 13.2%，完整集成 12 分 49 秒通过、八分钟预算未达 |
| [Lark 原生协议测试矩阵下沉](lark-protocol-matrix.zh.md) | §9.2 第三批：候选校验及错误矩阵下沉、四槽诊断；Lark 切片约缩短 19.6%，完整集成通过，八分钟预算未达 |
| [定时等待与日历发布夹具收缩](timer-assembly.zh.md) | §9.2 第四批：受控负向窗口、Inbox 最小规则状态及真实发布组件；切片中位数约缩短 24.2%，完整集成通过，八分钟预算未达 |
| [Lark provider 与成员最小夹具](provider-fixtures.zh.md) | H1 首组：去无关 GitLab 装配、单／双成员按需创建；整族对照未证明提速，后续 provider 族暂不扩散 |
| [核心测试规则与夹具收缩](core-test-fixtures.zh.md) | H2：Input／History、Workspace、平台配置及输入升级的规则承接、薄接线与不可变种子；完整四族对照和定向验证 |
| [动作与引用撤权矩阵收缩](platform-revocation-matrix.zh.md) | H3.1：保留真实撤权入口及三个阶段，补齐 owner 隔离和正式 OAuth callback；整族 42.4 → 22.1 秒，单并发与定向 race 通过，既有 vet 阻挡保留 |
| [后端生命周期依赖收敛](architecture/backend-lifecycle.zh.md) | R5b.1：原包接通执行、结清、轮换、恢复、检查点与模型应用合同；真实 DSH 手动／自动轮换与正常恢复已验，成员状态机迁移及 Codex 接入另行实施 |
| [平台在途调用登记与结清](architecture/platform-calls.zh.md) | R6a.1：全部调用族共用登记、取消、完成回执与等待；准入、绑定变更及配置仍在原 manager 门槛内 |
| [平台静态能力装配](architecture/platform-assembly.zh.md) | R3b：平台类型、工具、通知来源、输入 codec 和引用能力使用同一已校验描述；registry 注入快照，运行权限与生命周期留在外层 |
| [回合调度器](architecture/turn-scheduler.zh.md) | R5a：serial／parallel 授予、排队、取消／释放、退出结清和服务冻结门槛；共享身份归位，成员状态机及后端生命周期保留 |
| [快照 writer 与健康围栏](architecture/persistence-writer.zh.md) | R1a：通用快照读写／删除、同路径串行、共享健康围栏和关闭结清；原目录锁及业务 owner 保留 |
| [平台精确工具入口解析](architecture/platform-entries.zh.md) | R3a：无 I/O 绑定／入口／连接匹配，正常列表与执行接入；保留按需 registry 读取、错误顺序和原准入／结清 |
| [模块边界重构基线](architecture/baseline.zh.md) | R0：受管／单 Room 入口、History 合同、状态 owner／持久路径／关闭顺序、后续调用点与测试索引、生产依赖约束及基线失败；后续状态见各单元记录 |
| [日历界面与任务信息分层](calendar/refinement.zh.md) | 紧凑工具栏、月历导航、分钟时间轴、分层表单与详情；桌面及手机视口验证 |
| [私信日历首版交付与组合验收](calendar/release.zh.md) | C4 重复任务、会话隔离、暂停恢复、离线周期、受管服务重建与页面组合；汇总 C1–C3 证据，区分真实模型、受控执行和模拟视口 |
| [会话日历体验与管理](calendar/experience.zh.md) | C3 周视图、手机日程、任务编辑、历史与聊天跳转；浏览器视口模拟，首版组合与交付见上条 |
| [会话目录独立读取](unified-inbox-catalog.zh.md) | 统一 Inbox S1：不可变目录、锁外摘要、健康及 settings 投影、阻塞期间列表与 Chromium 验收 |
| [共享项目 Inbox 与双成员消费](unified-inbox-shared.zh.md) | 统一 Inbox S5：正常配置、Grant、固定页与独立消费、释放及回收，真实平台／双成员模型／页面和重启证据 |
| [每 Room 通知 owner 与来源释放](unified-inbox-notification-owner.zh.md) | 统一 Inbox S4：独立来源 owner、可靠投递与释放、并发和分层验证 |
| [共用持久 writer](unified-inbox-writer.zh.md) | 统一 Inbox S3：健康准入、不同路径并发、独立提交结果、冻结、关闭结清与私有服务重启 |
| [Agent 历史入口收敛与生产路径验收](agent-history-h4.zh.md) | 默认 History MCP、旧 CLI 退出及生产路径验证；现有运行服务的切换独立记录 |
| [Agent 历史恢复与集成验收](agent-history-h3.zh.md) | H3 隔离 Agent／恢复指引、真实 DSH 代表任务、真实 GitLab／飞书图文、工具集安全刷新及容量并发；旧命令和正式服务切换留 H4 |
| [Agent 历史 MCP 与图文交付](agent-history-h2.zh.md) | H2 隔离两工具、HTTP／CLI 模式、材料与账号复用、输出生命周期和真实 DSH／ACP 图文小样本；生产尚未启用 |
| [Agent 历史读取视图与续页](agent-history-h1.zh.md) | H1 保留流目录、固定快照、正文续页、预算与只读边界 |
| [Agent 输入流真实验收与启用](agent-input-streams-acceptance.zh.md) | 阶段 6 隔离真实验收、图文及重启证据，授权启用待确认目标 |
| [Agent 输入格式升级与启动恢复](agent-input-streams-upgrade.zh.md) | 阶段 5 正常启动、备份校验、逐文件续做、消费守恒与 Session 换代 |
| [Agent 输入流整体审查](agent-input-streams-review.zh.md) | 阶段 4B 交付、存储、回收、成员 Inbox 只读浏览及迁移引用；含格式基线与复验状态 |
| [Agent 两工具输入](agent-input-streams-simple.zh.md) | 阶段 4A list/read、框架隐藏绑定与持久图文确认；候选 55/55、P90 门槛及本地回归通过，未迁移或启用生产 |
| [Room 与统一 Agent 输入](agent-input-streams-unified.zh.md) | 阶段 4 共享时间线、统一交付／Session／关注设置与隔离验证；模型正确性和成本门禁尚未通过，不启用生产 |
| [Agent 平台按流读取](agent-input-streams-consumption.zh.md) | 阶段 3 检查点、共用正式页／额度、来源与图文、输出后确认、恢复及权威回收；未切换生产 |
| [Agent 平台可靠存储](agent-input-streams-storage.zh.md) | 阶段 2 通用／原生边界、分段日志、容量、回收与故障恢复；生产消费与升级留后续阶段 |
| [Agent 输入简化四工具对照](agent-input-streams-views.zh.md) | 阶段 1B 隔离 stats/list/preview/read 候选、128 次真实 DSH 对照及不采用决议；原四工具合同保留 |
| [Agent 输入发现工具对照](agent-input-streams-discovery.zh.md) | 阶段 1A 隔离 find/read 候选、四工具真实 DSH 对照及工具合同决议；生产集成仍按后续阶段 |
| [Web 更新通知通道](web-updates-channel.zh.md) | S1a 后端 SSE、消息安装通知、认证与生命周期、真实浏览器基线；生产切换见 S2b |
| [Web 更新通知来源](web-updates-sources.zh.md) | S1b 状态安装、后台及到期通知覆盖；生产切换见 S2b |
| [Web 读取调度与刷新拆分](web-updates-reads.zh.md) | S2a dirty、读取限频、串行与共享读取、上下文隔离及独立入口；生产切换见 S2b |
| [Web 生产 SSE 切换](web-updates-subscription.zh.md) | S2b 单连接、恢复、业务显示轮询移除和浏览器基础验收；组合见下条 |
| [Web 更新组合验收与性能](web-updates-performance.zh.md) | S3 同机配对、固定分页负载、延迟／CPU／内存、完整组合回归及设备／部署边界 |
| [配置组合验收与发布检查](configuration-combination-acceptance.zh.md) | 跨入口／跨领域恢复、桌面／手机 Chromium、真实 DSH＋模拟提供方；真实平台门槛与部署约束保留 |
| [通知观察保护与规则记录级并发](configuration-observation.zh.md) | 准确通知观察前提、规则记录级写入及历史幂等证据兼容；配置意图方案阶段二 |
| [工具绑定配置意图与并发检查](configuration-intent-tools.zh.md) | 准确绑定版本、Agent／设置页／onboarding 合同、幂等和未知结果保护；配置意图方案阶段一 |
| [Scion 协作 C0b 原生核验](scion-collaboration-c0b.zh.md) | C0b 完成：真实原生语义、完整依赖身份、官方 ready／分页及有句柄关闭正式接入；原账号 Call 结清和真实适配丢响应核对通过，执行／恢复仍属 C2b／C2c |
| [Scion 对话配置](scion-conversation-configuration.zh.md) | 已有账号选择、成员工具和 Issue 通知配置、同源回执与独立验收 |
| [Scion 共享账号真实并发验收](scion-parallel-acceptance.zh.md) | 真实 DSH 编码重叠、共享 demo-user 远端发布、Room 交接、独立集成测试与重启；含误建分支的授权清理记录 |
| [Scion 并行团队与环境准备](scion-parallel-environment.zh.md) | 四成员并行模板、共享 demo-user 平台、正常成员工具入口和独立工作副本／基线；真实编码结果见上 |
| [Room 调度](room-scheduling.zh.md) | 串行／并发调度、配置快照和生命周期验证；真实平台环境见上 |
| [GitHub Release 自动发布简化](github-release-simplification.zh.md) | 移除资格审批、同次运行 8 包自动发布、草稿恢复与当前操作指南；真实 GitHub 发布闭环尚未验证 |
| [统一安装入口](server-installer.zh.md) | 单次脚本安装、离线归档、PATH 命令、发行资产与服务管理衔接 |
| [最终归档、浏览器与发行资格](server-release-acceptance.zh.md) | W6 同归档模型／浏览器声明、只读 24 小时观察工具、Linux arm64 原生容器／amd64 模拟证据与正式发行门槛 |
| [常驻部署、归档与手动升级](server-deployment.zh.md) | W5 systemd／LaunchAgent、归档安装、完整备份恢复、手动升级与真实出口限制 |
| [模型删除、迁移与交付](model-deletion-migration-delivery.zh.md) | 删除替换、旧配置／凭据一次迁移、旧 Session 恢复、专项与发行验收 |
| [在线模型管理](model-live-apply.zh.md) | 集中列表、默认／固定选择、逐成员安全切换与恢复；后续交付见上 |
| [模型首次使用闭环](model-first-use.zh.md) | 直接启动、首次认证、网页真实验证与托管凭据、默认助理及重启；在线管理及旧数据迁移见上 |
| [桌面／手机共用 Web 体验](server-web-experience.zh.md) | W3 布局、触控、输入法、浏览器返回、展示轮询与恢复；真实手机软键盘／后台冻结仍待验 |
| [Server 访问与模型设置](server-access.zh.md) | W2 管理 token／内存会话、Agent 执行凭据、受保护模型设置、规范代理；本机 HTTPS／真实模型已验，公网与真机待验 |
| [独立 Server 生命周期与版本目录](server-lifecycle.zh.md) | W1 可取消服务核心、home／版本根、最少登记、受限设置状态与正常停止；认证见 W2，部署留待 W5 |
| [常驻 Server 与 Web Client 基础](server-web-foundation.zh.md) | W0 固定契约、隔离 standard 后台生命周期、Linux 官方加密存储探针；真实平台／原生 Linux／手机与后续实现仍待验 |
| [飞书连接与工具授权验收](lark-connection-authorization-a4.zh.md) | A4 旧故障复现、真实 Chromium／DSH、三种真实消息动作与同 ID 防重；OAuth 负向／自动延续、本人重载／稳定索引排除与全量集成门槛未齐 |
| [飞书连接与补全授权](lark-connection-authorization-a3.zh.md) | A3 统一登录、精确账号补权、共享 profile 恢复及界面／Agent 引导；真实验收待 A4 |
| [飞书成员工具统一配置](lark-connection-authorization-a2.zh.md) | A2 共同启用服务、指定动作、证据与回执隔离；连接与真实验收待后续阶段 |
| [飞书搜索采集能力](lark-search-capabilities.zh.md) | S1 只读工具、真实 API 合同与覆盖矩阵；话题群和索引延迟等仍待补验，未切换正式采集 |
| [Session 自动轮换](session-auto-rotation/SESSION-AUTO-ROTATION-PLAN.zh.md) | S1–S3 方案；用量策略另行设计 |
| [时区与时间上下文](timezone/TIMEZONE-AND-AGENT-TIME-CONTEXT-PLAN.zh.md) | T1–T3 方案 |
| [飞书本人自聊](lark-self-send/LARK-SELF-SEND-PLAN.zh.md) | S1–S3 方案；真实平台故障注入未执行 |
| [打包与发行](packaging/README.zh.md) | 各阶段实施、平台验证和发行边界 |
| [MCP 默认切换与最小恢复](teamx-mcp-default.zh.md) | HTTP 默认接入、Session 受控轮换、仅状态唤醒、持久有限恢复与继续操作 |
| [MCP Inbox 图文读取](teamx-mcp-inbox.zh.md) | 正式读取、分页缓存、图片预算、确认失败与凭据生命周期；真实 DSH 多图／平台下载已验，默认切换及恢复见上条 |
| [HTTP MCP 接入与输出确认](teamx-mcp-http.zh.md) | 同服务鉴权、ACP HTTP 配置、实际输出后确认与在途屏障；正式 Inbox 读取见上，默认切换及恢复见上条 |
| [成员通知订阅](../MEMBER-NOTIFICATION-SUBSCRIPTIONS-PLAN.zh.md) | M1–M5 实施记录在本目录，完整验收仍有未执行项 |
| [旧通知收件箱方案](legacy-agent-inbox/ASSISTANT-NOTIFICATION-INBOX-PLAN.zh.md)、[旧策略与动作方案](legacy-agent-inbox/AGENT-POLICY-ACTION-SIMPLIFICATION-PLAN.zh.md) | 已被稳定引用与跟进设计替代，仅供追溯 |

验收结束后，清理不再需要的本地二进制、可恢复源码副本及一次性脚本；保留最终报告、必要截图、未解决问题的失败证据、远端回执和防重发记录。完成的方案按功能归档并同步修正引用，不重复保留正文或逐阶段验收流水账。
