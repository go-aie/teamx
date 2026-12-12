# P6v 定向联合验收

**结论**　定向功能验收通过，确认合入后少查一次结果。没有证明整体查询、成本或耗时下降。保留两轮并行样本中的失败和重复读取，按 §10.4 停止。

## 候选与口径

2026-12-12。基线为 `9bddd39`，叠加 P6b、P6c、P6d 和验收文件。并行的本机电脑开发曾使工作树编译报 `undefined: local.ConfirmMac`，因此从基线导出隔离源码，只复制本批文件。私有目录 `.local/acceptance/p6v/` 中的生产 CLI `candidate` SHA-256 为 `53dbb6db6c0aea4c8557cda83fad55cb9375e38e70694346d222139ebd8ac773`。不使用此前混合工作树的 teamx 二进制。

[07](collaboration-flow-simplification-p3v.zh.md#同构建并行旅程-07) 的 5 份 auto 和 6 份 lead_review 原 journal 均已核对 SHA-256。用 [extract](../../scripts/collaboration-merge-evidence.py) 重新读取，88 和 177 条工具记录与原导出逐项一致。以下序号按各自 all-tool-calls-private.json 从 0 开始，省略真实身份、路径、正文和对象 ID。

| 07 场景与角色 | 输入与拒绝 | 下一步与纠正 |
| --- | --- | --- |
| auto 普通 worker #14、17、18 | plan 有 branch、空 commit，通用参数错误 | 同 ID 改文件或 stdin 传法又拒两次。改报带准确版本的 impl，未补成 plan |
| strict 普通 worker #42、44 | 同类 plan 错误 | 补齐分支和准确提交，换 ID 后成功 |
| strict 集成 worker #172–175 | 同类 plan 错误 | 换 ID、改正文仍缺版本，再拒两次。后报 impl |
| strict Lead beta #105–114 | merge 使用 ready，acceptance_stale | #106–109 四次 status 拆读作者事实，#110 补 accepted，#111 原 ID 合入，#112 再查结果，独立检查后 #114 验收 |
| strict Lead alpha #117–123 | merge 执行 revision 冲突 | 查原请求为空、复核候选后原 ID 合入。冲突复核保留 |
| strict Lead 最终目标 #147–152 | 缺原用户授权，明确未生效 | 查状态并请求授权，获准后再核对，用新 ID 合入。没有未知写重放 |

07 的 Lead 尚可调用 wait_agent。候选保留 `5ed6464` 的 Lead 工具隔离和 `cf8d925` 的交接恢复。两者不计 P6 收益。P6 仅改变提示、诊断、返回与输入投递，平台写入、授权判定和未知写恢复协议未变。本轮不重跑 Scion／Hub，没有切换 Mac 或 Linux 日常服务。

## 真实模型与受控平台

[DSH 测试](../../internal/room/collaboration_journey_dsh_real_test.go)使用默认模型 `deepseek-v4.1-flash-1017`、DSH 0.2.3-alpha.4、生产 CLI、执行凭据和认证 HTTP。worker 和 Lead 在两个进程中并行，各用独立 Room 和临时业务对象。两者没有共享 Assignment。Lead 的工作区脚本只验证受控平台的精确对象 ID，作者版本和合入结果不同。不能据此声称验证了真实仓库内容。

[Lead 旅程](../../internal/room/collaboration_reviewed_journey_test.go)从已保存交付开始。服务使用真实常驻调度循环，测试驱动只从 Room 已落盘的事件提取输入，按事件 ID 去重后调用同一 DSH Session。模型运行期间不插入催办。该驱动覆盖事件产生和后续真实模型回合，完整成员调度、统一输入读取与补发另由组件测试覆盖。worker 的交付推进沿用受控夹具，在模型返回后开放服务准入。

每行按该角色的原始 v4 journal 统计，实际工具含非 CLI 操作。CLI 展开 shell 后计入失败和离线帮助，排除打印变量、正文引用。工具参数为紧凑 UTF-8 JSON，结果为工具返回文本，可能已被 shell 筛选。usage 按 turn 和 step 去重，顺序为 input／output／cacheRead／total。秒数含启动、夹具和清理，两个并行进程不相加。

| 样本 | 回合／工具／CLI | help／status／overview | 指令字节／各回合输入字节 | 工具参数／结果字节 | 有回报步骤与 usage | 秒 |
| --- | --- | --- | --- | --- | --- | ---: |
| worker 1 | 1／8／6 | 2／1／0 | 35223／1748 | 2080／7296 | 7，11387／1428／92288／105103 | 30.21 |
| Lead 1 | 2／22／14 | 2／7／0 | 35611／429、575 | 13929／50426 | 21，26449／6211／405888／438548 | 66.24 |
| worker 2 | 1／6／6 | 2／1／0 | 35223／1836 | 1975／7000 | 7，23638／1149／78336／103123 | 28.10 |
| Lead 2 | 2／18／14 | 3／3／4 | 35611／429、575 | 8489／90106 | 20，61886／4340／408832／475058 | 60.11 |
| worker 3 | 1／7／5 | 2／0／0 | 35223／1812 | 2292／7066 | 7，11497／1348／89856／102701 | 23.98 |

### 逐项核对

- worker 1 和 2 均按用例注入一次 branch 单填错误，得到 checkpoint.commit 与 not_applied，下一次沿用 plan、去掉版本对成功。无改 ID 绕过、无未修正重试。worker 1 在 checkpoint 回执已给出 revision 8 后仍补查一次 status，worker 2 在纠错前读一次。两轮各一次 submit_delivery，没有轮询服务。首轮已发布并创建 Review 各一次，但只提供作者证据引用，模型据此填写 passed，故该样本只采信纠错轨迹。
- **worker 2 失败。** 加上明确作者检查结果后，模型将 66 字符提交抄成 64 字符。提交意图已保存，服务返回 code_publication_precondition，平台未写，未另起请求。保留原失败。该夹具没有真实仓库供程序取值，因此补充从 InspectWorkspace 得到的 author-head 文件，单独验证不同的版本输入方式，不改生产校验。
- **worker 3 单独复测通过。** 生产 CLI、Room 和模型未变，仅调整测试中的版本来源。原 ID 一次纠正计划后直接使用回执 revision，未查 status。保留未验证项，只保存一次交付意图，服务实际发布和创建 Review 各一次。该结果不覆盖手抄错误。
- 两轮 Lead 均收到 2 条正式输入。首次独立检查后保存 ready，结束回合。服务交接一次，下一条输入带 ready 和可复用索引。第二回合保存作者 accepted，显式 merge 一次，使用实际结果与原 merge ID 独立验收，服务完成一次且本地结清。每轮 3 次有效验收、1 次实际合入，模型未调 finish，无人工催办、未知写重放或授权越界。
- Lead 1 首次把 Review 请求 ID 当作新验收 ID，409 后补查 3 次 status，换独立 ID 保存。还把占位符传给检查脚本，失败后对准确作者和结果各检查一次。Lead 2 把 32 字符 Assignment 抄为 30 字符，status 返回 403，随后用过滤命令查看 TEAMX 环境字段（对 TOKEN、SECRET 和 KEY 做掩码）并连续筛选 4 次 overview，重复执行一次未变的作者检查。两次均未把 ready 用作合入引用。
- **可观察到的减少限于具体阶段。** 07 beta 在交接后 #106–109 对 beta 读取 4 次 status，#112 又查一次结果。Lead 1 同阶段在作者 accepted 前读 2 次，merge 前再读 1 次，合入后 0 次。Lead 2 同阶段读 2 次 status（含 403）和 4 次 overview，合入后也是 0 次。两轮都直接使用合入回执定位结果，未省略独立检查。总查询未稳定减少，不能以改读 overview 计节省，也没有同任务配对证据证明总体工具次数、错误率、耗时或 token 收益。

## 回归与复核

在隔离源码目录指定同一绝对路径的 TEAMX_TEST_CLI，执行以下测试。真实模型需显式提供 TEAMX_P6V_CONFIG 与新的私有 TEAMX_P6V_OUTPUT 绝对路径。验收时先用 go test -tags=e2e -c 编译一次，再从 internal/room 分别启动同一测试二进制的 Worker 和 Lead 用例。原始日志和 journal 仅在私有目录保存。

```sh
go test -race -count=1 ./internal/app/collaboration ./internal/room \
  -run 'Checkpoint|CodeMerge|TestReviewed|Collaboration(AgentView|AgentStatus|AgentWrite|AgentReplay|AgentSuperseded|ProgressView|Reviewed|Automatic|AcceptanceDiagnostic|LeadDisables)'
go test -race -count=1 ./internal/app/collaboration -run 'OperationNotice|FinalAuthorization'
go test -tags=e2e -count=1 ./internal/room -run '^TestCollaborationJourney(Worker|Lead)RealDSH$'
```

两组定向 race 分别通过 61 和 6 个顶层测试。包括 Runner 与认证 CLI 纠错、离线帮助、同快照的进度和指引、原回执与精简历史、漏投补发、重复刷新、暂停撤权、旧输入、未知与排队合入、最终授权及原生门禁复核。测试开发初版只手动调用 dispatch，交接后缺失下一条输入。换用真实常驻循环后通过，未修改生产调度或恢复逻辑。
