# P3v 扩展联合验收

2026-12-12。范围见[方案 §9.3](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#p3v-扩展联合验收)。保留旧协作和原 Session。没有迁移数据、切换 Mac 或 Linux 日常服务，也没有实施 P3b、P4、P5。

## 联调改动

最初从真实启动卡片创建的代码 Room 仍冻结 Definition v3／Execution v4，交接回执由 Lead 写入。现为新建代码协作启用配置 v6、Definition v4、Execution v5。启动预检、执行分配和恢复都依照冻结版本。旧配置 v5 的后续任务继续使用原 Lead 收尾协议。

真实链路中出现发布和 Review 中断，以及合入后结果核对超时。Room 的代码推进仍在 20 秒内轮转，单项普通步骤上限 5 秒，已合入结果核对 10 秒，活跃交付 15 秒。轮转剩余不足 10 秒时把该交付留给下一轮，避免在多次平台读取后只剩很短的写入窗口。超时仍按原回执区分明确未生效与未知。Lead 指引和帮助明确交接索引只读，复用时将原检查对象及来源、执行者放入 `acceptance.checks`。

## 分层证据

- 核心、Room、架构和 Scion 适配定向 race 测试覆盖推进、版本隔离、权限、控制、恢复、指引和投递。慢速环境下一次组合运行超时，拆分验证原 submission 恢复用例。中间构建两项 Room 夹具失败，单独复验通过。
- 受控平台配真实 DSH 的 `TestCollaborationCodeInputsRealDSH`、`TestCollaborationAcceptanceInputsRealDSH` 验证 worker 交付和 Lead 独立检查、ready 报告。隔离真实 Hub 配受控作者的 `TestCodeEntryRetainedClaimRealHub` 验证严格子任务、原 Review 返工、最终集成和重启回执。这些是独立的组件证据。
- [真实旅程](../../internal/room/testdata/collaboration_merge_m4_real.py)复用 `TestCodeWorkflowArchiveRealHub`，设置 `TEAMX_COLLABORATION_P3V=1`、`TEAMX_COLLABORATION_M4_RECOVERY=normal` 和对应的 `TEAMX_COLLABORATION_M4_MODE`。两个隔离的本机 Scion Core／Hub 分别使用新仓库和独立数据目录。TeamX 由工作区 `go build ./cmd/teamx` 构建，复用本机标准包运行资源。未验正式安装包、Linux 或多用户部署。
- 浏览器验证启动模式和最终授权。独立原生 reviewer 账号由夹具通过 scn 批准。原用户在任务卡选择暂不授权，刷新确认，再授权一次。浏览器在服务已返回成功后丢弃响应。完成后正常关闭服务并重启，核对完整原授权、交付和合入 ID、完成及结清。未覆盖运行中崩溃，原 DSH Session 崩溃后的物理结清仍未证明。

## 失败与修正记录

早期试运行发现旧协议仍生效、浏览器依赖旧消息卡片，以及一次 worker 越出任务目录查看测试环境和服务信息。已终止该隔离试验并明确工作区边界。后续改为从任务页按原操作 ID 定位。05 的 auto 在浏览器检查审批详情时超时，strict 两项子任务完成后最终 Review 读取失败。保留原操作核对及人工恢复记录，均未计为通过。

06 构建 `70f9262d2ba0` 的 auto 完成，耗时 402.30 秒，独立克隆通过 4 项测试。Lead 曾两次提交只读索引并搜索本机源码，另有人工审批询问。strict 在 371.63 秒失败，beta 的原 Review 创建在 Hub 持续为 `in_progress`，只读核对无法确认。没有重发或更换该请求。两条轨迹分别有 110／89 次工具调用，provider totalTokens 为 4,282,890／3,389,641。保留这组失败证据，修正交接指引和交付时间预算后重新冻结。

## 同构建并行旅程 07

TeamX SHA-256 为 `46fa7a9819e37170cee9350826e13b5011efd9013ca4f464d390b0b2cea57e7c`。私有证据根为 `.local/acceptance/p3v/`，构建与驱动清单见 `build7.sha256`、`journey07.sha256`。保留 `auto-07/` 和 `lead_review-07/` 下的原 journal、重叠记录、浏览器请求、执行视图和独立测试。用 [journal 提取脚本](../../scripts/collaboration-merge-evidence.py) 的 `--all-tools` 导出完整参数与结果供本地核对，原始材料含私有信息，不入库。

按 journal 计所有角色的实际工具调用。另按 shell 展开 TeamX CLI，计入同一调用内的多个命令、帮助和失败，排除变量打印和报告中引用的命令。usage 按有回报的模型步骤去重，totalTokens 含缓存读取，不推算缺失值或网关内部重试。总时间按 Go 测试计，包含启动与收尾。

### auto 通过

- 236.66 秒。两个子任务实际并行，均由服务自动合入及完成，零技术验收。最终集成依次有独立 ready、服务交接、作者 accepted、显式 merge、实际结果 accepted、服务完成。独立克隆 main 与原合入结果一致，4 项测试通过。原授权丢响应与正常重启检查通过。
- 有效业务写为 3 次交付、3 次验收、1 次 Lead 合入。Agent 未调用 finish。3 名 worker 各运行一次测试，Lead 在最终作者版和真实合入结果上各运行一次，复用 ready 检查时未重跑。独立克隆另计。
- 8 个回合，88 次工具调用（74 bash、8 Inbox、5 文件写入、1 历史读取），展开 93 次 CLI，其中 help 16、status 14、overview 5。Lead 交付前两回合只查概况，验收期间另有 4 秒和 5 秒的等待查询。Lead 发出授权提醒，人工催办 0。
- 交付请求共 4 次，集成 worker 遇到 revision 冲突，查新版本后沿用原 ID 成功。另有 3 次无效 checkpoint（含未修正重试），原生 ls、land 被拦截，log 格式参数报错。无未知写重放。90 个有回报步骤，input 217,040、output 16,436、cacheRead 2,533,248、total 2,766,724。

### lead_review 通过

- 864.85 秒。alpha 首次独立检查实际得到 ALPHA，未满足 ALPHA_V2。Lead 记录失败并正式返工，原 Assignment、Membership、基线、Review 不变，第二次交付明确替代第一版。两项子任务和最终集成都有服务交接、Lead 作者结论、显式合入、准确结果独立验收及服务收尾。独立克隆通过 4 项测试。原授权丢响应和正常重启检查通过。完成瞬间有一条不可写、无通知序号的核对投影，重启后无待办，三项均已结清。
- 有效业务写为 4 次交付、10 次验收（含一次要求修改）、1 次正式返工、3 次 Lead 合入。Agent 未调用 finish。验收调用 11 次，alpha 结果发生 revision 冲突后查新版本沿用原 ID。合入调用 6 次。beta 误用 ready 结论被明确拒绝，补齐作者 accepted 后沿用原 ID。alpha 冲突后查到原合入列表为空，复核版本后使用相同请求。最终目标未授权时明确未生效，取得原用户授权后用了新 ID。三项均只有一条实际合入。还有 4 次无效 checkpoint（含改 ID 重试）、交付后两次 worker 查询冲突和一次无效 attention 帮助。
- worker 运行 5 次测试，含返工后重验和 beta 在临时副本对未变内容的重复验证。Lead 对 4 个作者版本和 3 个实际结果分别执行测试，另在最终候选全套通过后重复单跑集成用例。独立克隆另计。
- 13 个回合，177 次工具调用（147 bash、13 Inbox、17 其他），展开 189 次 CLI，含循环和 Python 子进程，其中 help 18、status 36、overview 9。181 个有回报步骤，input 390,859、output 45,697、cacheRead 9,094,144、total 9,530,700。人工催办 0。按无有效业务推进计，Lead 有首轮空等和一次集成交付前只读观察。
- 首轮 Lead 将 DSH 的 `wait_agent` 用于等待 Room 成员，180 秒超时后再等 300 秒，约 289 秒后原 journal 记录 aborted。TeamX 的 `rotation.json` 记录自动 `backend_recovery` 完成，同一成员与工作项在新 Session 续办。没有人工换会话，也没有把此次自动轮换计作运行中崩溃原 Session 恢复。旅程 07 的冻结构建未屏蔽该工具。

### 结论

两条旅程均保留正式审批、授权和独立检查，未发现未知写重放、授权越界或伪造技术结论。worker 每次有效交付只提交一次意图，4 个 reviewed 任务的 8 次交接与收尾均由服务办理，底层平台步骤保留。仍有错误引用、拒绝后未修正重试、重复检查与空等。没有同任务、同模型配对样本，错误率、总调用、耗时和成本收益未证明。

最终 Room 定向 race 集合 19 项通过（`room-07.log`）。两个隔离后端均由 fixture 确认子进程退出、PostgreSQL 停止、临时凭据删除。P3v 到此停止。

## P3v 后续调整

2026-12-12。协作 Lead 通过 TeamX 的 `collaboration message` 向指定 Assignment 发送消息。等待交付或人工决定时结束当前回合，由正式输入唤醒。worker 和普通会话仍可在自己的成员身份内委派辅助工作。

按冻结的 Lead 完整成员身份选择 DSH 配置。Lead 不加载内部委派指引，关闭 `tool-subagent`、`tool-subagent-fork`、`tool-subagent-control`、`tool-workflow` 和 `tool-agent-team`。移除临时的等待检查插件。工具策略纳入 Session 配置指纹，旧 Lead Session 在配置不匹配时须按既有结清和轮换规则处理。保留 backend recovery。

隔离的 DSH 0.2.3-alpha.4 配受控本机模型上游，加载 TeamX 输入桥后核对新建和恢复 Session 的实际模型请求。与普通配置相比，Lead 少了 `subagent`、`subagent_fork`、`workflow`、`list_agents`、`send_message` 和 `wait_agent`，其余工具一致。DSH 0.2.2-rc.1 也通过新建和恢复检查，该版本普通配置原本就没有 `wait_agent`，其缺席不能单独证明限制生效。

Room、DSH 和架构定向 race 测试覆盖角色隔离、定向消息、交付及审批唤醒、恢复兼容检查。此次未重跑真实模型与 Hub 完整旅程，未切换 Mac 或 Linux 日常服务。
