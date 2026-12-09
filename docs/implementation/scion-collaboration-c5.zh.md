# Scion 协作 C5：组合验收与交付边界

日期：2026-12-09。状态：C5 已在方案约定的本机 darwin/arm64 代表性范围内通过。全方案收尾复验补齐真实自动 ready 派发、运行中 claim 失效取消／结清、历史回归、容量边界及最终归档进程的真实 Epic；最终源码上的人工答复、输入隔离与重启组合另有同轮复验。Linux amd64 的小范围部署差异已另行补验；日常服务采用及 Linux 多用户编码扩展仍独立验收。对应[协作方案](../SCION-MULTI-AGENT-COLLABORATION-PLAN.zh.md) C5。使用日常服务以外的隔离 Room、新建 demo Epic／任务与任务分支；没有升级日常服务、迁入正式任务、合入目标分支或正式部署。

## 可复跑入口

`TestCollaborationEpicRealCoding` 使用已有账号查询／工具绑定、原生任务适配、Room／Store／MemberAgent、DSH／统一输入和真实 Chromium。任务源和模型均不替换。创建两个独立开发任务及依赖二者的集成任务，准备独立工作副本和新 Membership，显式启动真实执行；本探针的启动由操作者执行，自动 ready 派发的产品接线仍由 C3a／C4b 确定性证据承担。

真实任务与分支写入必须显式启用。每次使用新的绝对证据目录；失败后先检查原报告与原生占用，不复跑原目录，不重发未知写入。

```sh
TEAMX_SCION_TEST_EPIC_CODING=1 \
TEAMX_SCION_CONFIG=/absolute/config.toml \
TEAMX_SCION_BIN=/absolute/scn \
TEAMX_SCION_ORIGIN=https://your-hub \
TEAMX_SCION_REPO=owner/demo \
TEAMX_SCION_SUBJECT=expected-subject \
TEAMX_SCION_TEST_CREDENTIALS=/absolute/isolated/credentials.json \
TEAMX_DSH_OUTPUT=/absolute/new-evidence-directory \
go test -tags=collaboration_real ./internal/room \
  -run '^TestCollaborationEpicRealCoding$' -count=1 -v -timeout=25m
```

探针保存源码输入摘要、实际 CLI／DSH／Scion 摘要、模型标识、TaskRef／Assignment、同时运行的原回合、原问题／答复、恢复与交付依据。浏览器读取原问题正文，而非假定模型使用固定语言或完全固定的句子。浏览器、CLI、模型工具共用同一隔离实例身份。

每项交付从远端重新克隆，核对其 commit 恰为保存版本并独立执行测试；集成还核对两个准确依赖和模块内容。任务关闭只在独立验证后通过原执行 owner 请求；工作成员按原成员事务退役。main 的前后准确版本必须相同。原输入证明与固定 DSH 会话中的实际 Inbox 工具结果用于核对局部补充和业务问题答复的交付范围，不依赖退役后可能已正常回收的输入页，也不以页面隐藏代替模型输入证据。解析本机证据需要已有 zstd；探针在远端写入前核对此工具，不增加产品依赖。

`TestCollaborationEpicRealCleanupExisting` 为已检查失败目录提供显式恢复／结清入口：`TEAMX_SCION_TEST_EPIC_CLEANUP=1`，沿相同配置和 `TEAMX_DSH_OUTPUT` 读取原记录，不启动模型或创建新的远端对象；无法核实的责任保留受阻。任务分支保留作证据。

## 同一生产快照的归档

沿现有 `build/delivery_matrix.py` 增加 `--collaboration --archives-only` 有界选择，复用原 freeze、SDK Build／Verify、候选接收、extensions check、delivery plan、原打包器和 full smoke，不增加另一套协作打包器。

```sh
python3 build/delivery_matrix.py --output .local/collaboration-delivery \
  --collaboration --archives-only --cache /absolute/verified-dependency-cache
```

三项均为本机 darwin/arm64、selected/v1 开发归档：

| 候选 | 平台／profile | 核对 |
| --- | --- | --- |
| none-core | 无平台／core | 实际编译和 embed 排除 Scion，普通运行／guidance；原受管安装拒绝 |
| scion | Scion／standard | 原生贡献、Web、guidance 和 wrapper 随选择带入，供应固定 scn，实际归档 full smoke |
| scion-core | Scion／core | wrapper 随选择带入；仅供应 Node／DSH，manifest 声明宿主提供 scn；原受管安装仍拒绝 core |

首轮 `.local/collaboration-delivery/summary.json` 三项通过；中间快照另见 `.local/collaboration-delivery-final-source/summary.json`；包含全部恢复修正的最终快照为 `.local/collaboration-delivery-final/summary.json`；各目录保留归档、SHA-256、manifest、SDK build record、原报告及 core 安装拒绝回执。源码冻结于 `source/`，输入摘要为 `source-source.json`，基线 HEAD 为 `1fce3a1fa5486712e805f6904006be10a7db2684` 加显式工作区覆盖。生产输入与本轮真实验收工作区字节一致；验收探针的后续修订另行保存，不将其计为产品源码漂移。

最初默认缓存缺少当前固定 Node；改用已有完整 DSH 缓存，并补入经过原摘要验证的固定 Scion 下载缓存后通过。失败回执保留，不放松离线摘要、依赖或安装规则。没有签名、发布、服务安装或 Linux 编码验收。

## 真实验收发现的修正

模型曾遗漏 checkpoint／delivery 的 `--id`，服务正确拒绝写入，但笼统的请求错误导致其反复调整正确的交付 JSON。CLI 现在在读取输入和查询身份前明确提示必需的 `--id STABLE_ID`，帮助与 Agent guide 同步；没有生成自动 ID、放宽服务校验或重写原回执。定向 race 核对本地拒绝及原 worker／lead 权限合同。

真实暂停／重启还发现，继续会把已有交付覆盖为 running。现在完成原恢复核对后保留 delivery_ready 和已结清状态，不再启动一个没有新业务的模型回合；交付仍须明确技术接受才关闭原生任务。回归核对暂停／继续不重跑、同一版本与回执保留、最后仍经原完成入口核验。

合法 JSON 的空 dependencies／unverified 数组原先与 nil 不等，造成帮助示例被拒绝，或 omitempty 持久化后原请求重试冲突。交付规范化空可选数组；依赖比较保留非空顺序、TaskRef 和准确 commit，改变依赖仍冲突。启动回执同样按空列表语义比较，不放松原 ID／revision。

负责人原先落入 worker 的 claim 准入，从未真正启动。现在从原冻结 Definition 识别准确 Lead 身份，负责人沿自己的原 MemberAgent／Session 执行；worker 仍须持有对应 Runner 准入，陌生身份不获准。宿主回归通过真实 MemberAgent 调度验证负责人处理公共输入，不靠直接发布假摘要。

探针自身的问题也分别保留失败证据：尚未公开的问题需读取原 matters；不能为同一个运行中实例另建浏览器身份；服务重启保留原访问身份；模型问题正文可使用不同语言；显式启动集成必须携带原生已完成前置的准确版本。未验项拒绝回合中，模型把排除的 Review／其他分支操作列为未验项，完成门禁拒绝关闭，任务说明随后明确了实际验证范围。没有替模型删改保存的交付。

## 本轮自动化与边界

- 实际 Chromium 的 C4a／C4b 单任务／多任务 UI、投影与订阅隔离 race 通过；最终包含 UI／执行／恢复／CLI 的 race 复验为 161.04 秒，截图位于 `.local/collaboration-final-ui/`。
- 协作应用／Room 的执行、派发、协调、恢复、受管成员及约束组合 race 通过（Room 167.21 秒）；普通 owner 回归沿各原用例执行。
- 协作／Scion 适配／架构检查、recipe、packaging inventory 及 267 项前端回归通过。
- 真实 Hub `TestTaskRealHubRESTSupplement` 通过（11.11 秒），`.local/collaboration-real-fencing/` 保留准确依赖身份、旧 fencing 拒绝与当前句柄关闭的原生证据。该项不代替模型运行中的失效取消验收。

确定性 UI 证据继续覆盖 100 次安静进展、至少 10 个历史执行身份、答复重试、待评审／未知／陈旧／未验项不显示整体成功、手机／键盘及权限对照。上述结果与真实模型组合分列；跳过的 opt-in 不计真实通过。

## 最终真实组合回执

`.local/collaboration-epic-real-15/report.json` 完整通过（246.66 秒）；同一目录的 `model-input-evidence.json` 只读复核也通过。固定 scn 0.1.33 的本机 binary SHA-256 命中 lock；DSH 为既有 0.2.3-alpha.4 工件，模型为 deepseek-v4.1-flash-1017。完整二进制摘要、房间／任务／成员关联、原消费与会话日志留在私有证据目录，不复制凭据。

| 路径 | 实际证据 |
| --- | --- |
| 代表性任务 | demo Epic #115；并行开发 #116／#117，后置集成 #118；不同 Assignment／Membership 的原回合重叠，集成只在两个前置已完成并携带准确版本后启动 |
| 暂停与恢复 | 已读取任务后的取消、全局暂停、manager 完整关闭／重建；恢复保留身份、认领与原输入，显式继续后执行；已有交付等待技术核验 |
| 人工答复 | 真实 worker 保存原问题，负责人暂停时仍经实际 Chromium 发布／答复，保留原作者和人的 reply_to；桌面／390px 手机截图与交互断言通过 |
| 实际输入隔离 | 固定 DSH 压缩日志的实际 Inbox 工具结果：alpha 读到其专属补充，未读入 beta 问题；beta 读到原人类答复，未读入 alpha 补充。原正式证明仍由统一输入 owner 管理 |
| 独立验证 | 三次远端克隆均核对为交付的准确 commit；两个开发任务各通过 unittest，最终集成运行 4 项测试通过，并逐字核对两个前置模块内容；原 owner 技术接收、原生 close_completed、LocalSettled 和成员归档均完成 |
| 真实负责人 | 正常 MemberAgent／DSH 处理原交付事实，发布一次包含集成完整版本和验证范围的公共最终摘要；说明目标分支合入／部署未执行，没有冒领独立评审 |
| 最终页面 | `delivery-browser.json` 核对已完成 3/3、真实“任务与集成交付已完成”、未合入／部署声明；桌面与手机页面截图已人工检查 |

集成版本为 `c1f55363da77b53c29f1cabb73c97b25e5f086ee420ea60b5640c6954a262ff136`，任务分支 `task/collaboration-epic-real-15`。全部三项执行已结清；main 前后版本未变。隔离容器 Epic 在退出清理时按原探针约定关闭为 not-planned，三个业务叶任务仍为 completed；容器清理不作为交付完成的依据，任务分支保留。

`.local/collaboration-delivery-final/real-combination-link.json` 关联最终真实报告、模型输入证据、三个归档的完整 SHA-256 与冻结源码清单；冻结生产文件和本轮工作区逐字一致，测试／文档的后续修订另列。实际服务为同源的原装配隔离测试服务与已记录 CLI；归档沿原 full smoke 验证，没有把源码服务称为已安装的归档服务。

失败与诊断轮次 01—14 保留原日志／报告：02／03／08／10 另有 `cleanup.json` 确认原责任结清；其余轮次的清理回执在原报告。12 曾通过原操作入口显式核对恢复 pending delivery，仅计诊断证据；13 的模型没有读取已保存答复，产品保留 waiting 而未误报成功。14 已完成三项代码与集成，但错误依赖了退役后输入页仍保留的探针断言；改用实际模型日志后对该轮只读复核通过。均未计为最终完整通过，最终结论取 15。没有重写历史交付、伪造消费或删改原失败日志。

可只读复核模型输入，而不创建任务或启动模型：

```sh
TEAMX_COLLABORATION_EVIDENCE_DIR=/absolute/existing-evidence-directory \
go test -tags=collaboration_real ./internal/room \
  -run '^TestCollaborationModelInboxEvidenceExisting$' -count=1 -v
```

以上为首轮历史证据，当时尚缺真实自动 ready 派发和运行中 claim 失效取消／结清。后续全方案收尾复验见下节；原失败回执和阶段边界继续保留。

## 全方案收尾复验

2026-12-09，按用户确认的五项范围复验。使用新的隔离证据目录和 demo Epic，没有升级、替换或重启日常服务。归档通过正常 `serve` 进程启动，不注册系统服务。

### 自动派发与运行中认领失效

`TestCollaborationEpicRealCoding` 增加按业务命名的独立开关：`TEAMX_SCION_TEST_EPIC_DISPATCH=1` 使用产品原生 ready 派发，`TEAMX_SCION_TEST_EPIC_CLAIM_LOSS=1` 验证运行中真实认领失效；保留原真实写入总开关、准确目标和新证据目录要求。

- `.local/collaboration-epic-real-16/report.json` 通过（193.27 秒）：原派发 owner 自动启动两个开发任务并在独立核验／原生完成后启动集成，无逐项 start；实际原回合重叠、准确依赖、人工答复、输入隔离、暂停／服务重建、真实负责人最终摘要及桌面／手机页面继续通过。自动派发同时承担正常准备与归档责任。
- 为让人工答复／输入隔离／暂停重启也与最后工具准入修正后的同一生产快照关联，`.local/collaboration-epic-real-22/report.json` 完整复验通过（177.10 秒）。Epic #147，两个并行开发 #148／#149，自动后置集成 #150；准确集成版本 `c1b24273c53f917ba05f7100c9af13fab214db9742006443bcdbe0de682e835a08`。原问题、人的 reply_to、实际模型 Inbox 结果、原身份跨重启、远端独立测试和唯一最终摘要均通过；问答及最终手机截图已人工查看。最终源码组合结论取 22，16 保留为前次通过。
- `.local/collaboration-epic-real-23/report.json` 在最终产品源码上通过（39.42 秒）：真实模型启动一个前台 Python 工具，保存其 PID 后等待；操作者以该测试原句柄释放真实 Hub claim。服务自行观察失效并关闭业务准入、取消原回合／前台工具；检查工具进程已退出、延迟写文件未发生、后续工具和 checkpoint 请求被拒。自动派发始终开启到失效后的真实派发检查完成，确认结清前没有替代成员，再暂停后续调度并经原 reconcile 结清为 released／LocalSettled。21 的前次通过（58.97 秒）保留，最终失效结论取 23。这里测试的是明确撤销，不冒称第二次五分钟 expiry／接管；原 expiry／旧 fencing 的证据仍沿 C0b。
- 上述各轮全部测试责任已结清，正常 Epic 的三个业务叶任务按 completed 收尾；失败／容器清理不作业务完成证据。16 的桌面及手机最终截图亦已人工查看。

自动派发首次补验暴露了手动探针未覆盖的产品接线遗漏：新成员没有本次仓库工具绑定。现在启动在 claim 前通过原工具 owner 为准确 Membership 绑定冻结任务源的工具／账号引用；不复制凭据、同伴工具、行动授权或通知订阅，已有显式禁用不被重新启用。另在实际工具执行入口检查协作准入，失效／暂停的 worker 不能继续新工具执行；状态查询、原交付核验及权限拒绝仍走原 owner。没有把该门禁放进共享身份读取，以免误挡交付后的事实读取。

`TestCollaborationDispatchOverlapAndSuccessor` 核对自动启动后的真实绑定；`TestCollaborationStartPreservesExplicitToolRevocation` 核对禁用保持、原记录不变及拒绝前没有创建执行责任。初次失败与修复后 race 回执在 `.local/collaboration-acceptance-20261209/`。

### 历史回归与跨阶段组合

历史失败分别核清，没有放松输入／终态屏障：

- 两项清空测试此前只 Seal 正式页，仍有 WorkContinuation 保留引用；现在明确断言 Seal 后仍拒绝清空，沿原正常完成入口结清后再检查可清空。
- MCP 终态测试补齐实际 work 的 `end_turn`，先验证完整快照，再验证未确认输出阻止结束。
- 旧 CLI 来源测试在跨回合前沿原 owner 完成前一个回合，不跨过未结清的续办身份。
- 未用输入源数量改为相对于实际已装配源增加一项；默认平台帮助、私信建议文案和平台入口断言与现有装配对齐。只改测试，不改产品文案。
- 历史真实平台测试改用已存在的通用 Group／Config 和原测试转换 helper；`e2e` 整包可直接编译，不再用 overlay 排除旧测试。编译不计真实平台执行。

最终定向检查：

| 范围 | 证据／结果 |
| --- | --- |
| 编排、执行、恢复、协调、约束、受管成员及容量 | `orchestration-final.log`，应用与 Room race 通过，Room 159.005 秒 |
| 定向输入、公共分页、预览、人类未读及身份 | `directed-display-final.log`，race 通过，61.674 秒 |
| 普通输入／Room、共享输入证明及原授权 owner | `input-ordinary-final.log`，race 通过，62.390 秒；CLI 来源单项另有 `matters-cli-final.log` |
| WorkContinuation 原 owner | `continuation-recheck.log`，整组 race 通过，76.294 秒；成本采样 opt-in 的 skip 不算性能验收 |
| 单项／多任务实际 Chromium | `ui-verified.log`，race 通过，112.034 秒；原问答、100 次进展、历史成员、手机／键盘和四类失败投影均保留 |
| 普通私信／默认助理／公共时间线浏览器 | `ordinary-browser-second.log`，23.779 秒通过 |
| 平台适配、inputstream、架构、Extension 和 boot | `modules.log` 通过；recipe、packaging inventory 和 267 项前端回归分别通过 |

上述日志均位于 `.local/collaboration-acceptance-20261209/`。最初把多组汇总到一个预算的 race 命令分别在 4／5／6 分钟超时，原回执保留，未记为通过；最终按受影响 owner 分组并使用各自有界入口。扩大 WorkContinuation 时曾有一次原 rotation 时序等待失败；未改该产品逻辑，单项隔离、连续三次 race 和最终整组复验通过，该首次失败仍保留。

### 容量边界

`TestCollaborationScopeCapacityRejectsWithoutPartialCreation` 经原账号／REST 分页／HTTP 创建验证总范围 256 项可接收且重试复用原 Room，257 项拒绝且无部分创建。夹具按真实分页合同返回每页，不把超页响应当作大任务范围通过。

`TestCollaborationHistoryCapacityRetainsArchiveAndRetry` 用已校验归档元数据建立 255 项历史，再执行最后一项真实准备／归档事务；关闭／重建 manager 后保留原准备回执和全部身份。历史达到 256 后，重复超限请求都拒绝，journal、当前成员和 Room 正文逐字不变。它验证原子拒绝与恢复，不是 256 个真实模型或吞吐承诺。最终容量 race 及显式禁用工具的 race 分别通过。

### 最终归档与独立进程

`.local/collaboration-delivery-reaccept-final/summary.json` 三项均通过，仍复用原 Build／Verify、extensions check、delivery plan、manifest／checksums、full smoke 与必要拒绝。`.local/collaboration-acceptance-20261209/source-comparison.json` 确认冻结生产输入与当前工作区一致，后续测试／文档修改分列；源码清单 SHA-256 为 `c91c11e1f882ea50c8e725d21ea4e0bb332fc183766f95e6cb83d52a6f4ef0dd`。

新增 `TestCollaborationArchiveRealEpic` 只在显式 `TEAMX_SCION_TEST_ARCHIVE_EPIC=1`、已解包归档和新输出目录下执行。Go 入口只准备隔离配置和现有连接，执行前关闭 manager；之后由归档中的 TeamX／DSH／Scion wrapper／scn、归档角色与 Web 资源运行真实进程，验收驱动仅通过原 HTTP／CLI／Chromium 操作，不替换任务源或 Backend。

新安装路径需沿原 `/v1/models/change` 重新取得模型验证回执，包含实际文本、工具及清理验证；不复制原安装路径的成功回执，也不改写证明使其匹配。浏览器从普通对话默认入口创建协作和启用自动派发，独立远端克隆／测试后才由原完成入口接收交付。

沿用本文件开头的目标／账号／凭据变量，归档复跑另提供已校验并解包的 release 根目录和一个全新输出目录：

```sh
TEAMX_SCION_TEST_ARCHIVE_EPIC=1 \
TEAMX_COLLABORATION_RELEASE=/absolute/verified-extracted-release \
TEAMX_DSH_OUTPUT=/absolute/new-archive-evidence \
go test -tags=collaboration_real ./internal/room \
  -run '^TestCollaborationArchiveRealEpic$' -count=1 -v -timeout=25m
```

该入口只复制所选模型引用的私有凭据供隔离实例使用，原配置／回执不变；验收目录保持私有。`TEAMX_SCION_TEST_ARCHIVE_PREFLIGHT=1` 仅验证新实例／连接／模型环境，不运行任务 Epic，不能计作第五项完整通过。失败后先检查原报告和原生占用，不复用原目录开始新任务。

`.local/collaboration-archive-real-09/report.json` 完整通过（187.90 秒）。实际运行的是 `.local/collaboration-delivery-reaccept-final/` 的 Scion／standard 归档，解包后 TeamX SHA-256 为 `dde5817e1467bf728e6825b3a3b5dd80cc48aad95190608ef98fb1cd0b752fc7`，与 manifest 和运行进程一致。浏览器从普通对话默认入口创建 Epic #143 的协作；#144／#145 的真实原回合重叠，#146 由原生 ready 自动后置启动。三个交付均从远端另行克隆，核对 `.scion/state.json` 的准确版本并独立运行 unittest；集成还核对两个准确依赖和模块正文。最后由原 HTTP 完成入口技术接收、原生 completed、自动归档；真实 Lead 从原交付事实发布一条公共最终摘要，桌面／390px 页面断言和截图人工检查通过。

最终集成分支为 `task/collaboration-archive-real-09`，准确版本为 `c181189f6f03f02b67e5b20687de7b4a6321920a5582399f37b75eb21f6c41a416`；main 准确版本前后未变。原 `end` 控制、进程退出和原生测试任务清理均完成，业务叶任务保留 completed，任务分支作为证据保留。

归档探针的失败／诊断轮次 01—08 保留原日志：01—05 在真实任务创建前分别核清隔离配置、操作者格式、初始化时序、模型运行环境验证和 manager／Room 的独立 epoch；06—08 修正了异步装配时观察不到 service、明确 Busy 的有界原请求重试，以及完成后先等待原自动退役再发送最终请求。冲突、断流和未知结果不作为可重发依据。06—08 的远端对象均已无占用清理；07／08 初次结束控制受阻后，另存 `shutdown-settlement-review.json` 核对原服务关闭留下的执行已 terminal／LocalSettled。08 的三项代码与独立测试完成不算该轮完整通过，最终只取 09；没有改写失败报告。

最终 `.local/collaboration-acceptance-20261209/summary.json` 关联真实报告、原生责任结清、模型证明、截图、测试／探针摘要、冻结源码及三个归档的完整 SHA-256。日常服务未升级、安装或重启；Linux 编码、正式任务迁入与日常服务采用仍单独授权与验收。

## Linux amd64 小范围差异验收

2026-12-09，经用户另行授权，补验实际 Linux 部署组合，结果通过。本项复用前述 Darwin 协作逻辑、容量及浏览器证据，不重跑完整 Epic，也不开放多用户编码。未改产品代码；增加 `TestCollaborationRestrictedDeploymentRejectsBeforeResponsibility`，并补齐隔离验收驱动的目录权限和工作目录。

### 工件与隔离环境

使用与最终 Darwin 验收一致的生产源码，原生构建 Linux amd64／standard 的原部署组合：GitLab、飞书、Scion，`legacy-full/v1`。没有把 Darwin 的 Scion-only 选择替换进原部署。归档通过原打包入口的完整 `--smoke full`，包含完整性、包内 Node／DSH／平台工具、首次启动、HTTP／页面资源、正式输入恢复、SIGINT／SIGTERM 和进程清理。

- 归档：`teamx-dev-1fce3a1fa548-dirty-linux-amd64-standard.tar.gz`。
- 归档 SHA-256：`4b147643afa3ae2101c4665187cf8c9e544bfc34809352e398e765a6064d6b26`。
- 包内 TeamX SHA-256：`bab383af235eb977991cdbfd7086be6f27159c200189fa4bec4490532492bddf`。
- DSH `0.2.3-alpha.4`、Node `26.13.1`；沿已有 Linux 前置提供 `libatomic1`，未修改宿主依赖或执行策略。

目标为 Ubuntu 22.04／amd64。仅在一次性 systemd 容器中使用原安装器、独立安装根／Home；业务及验收进程为普通 UID 999，NoNewPrivileges 开启、capabilities 为空。容器限制 2 GiB、1.5 CPU、1024 PID，不发布端口，不挂载日常安装、用户凭据或 Space 数据。真实模型只临时复制本次选定默认模型的凭据；补验容器使用 `network=none`。

### 三项结果

| 范围 | 结果及证据 |
| --- | --- |
| 实际归档启动与安装 | 完整 smoke、原安装器、systemd 普通账号、实际 SRT／ACP、备份及原路径恢复、显式停止均通过；`evidence/acceptance/container/report.json` |
| 原部署准入 | 协作创建／执行拒绝发生在新增 Room／远端查询／执行责任前；Scion 受管程序绑定、双 Space 凭据隔离／退出／重启通过；`evidence/supplement/deployment-admission.log`。`TestPlatformHostedLinuxSRT` 另用实际归档 CLI、原认证／Space owner 和真实 SRT，核对双用户／Space 隔离、外部账号访问、受限 Workspace、原通知、错误执行绑定拒绝及真实 ACP 正常关闭，30.43 秒通过；`evidence/supplement/hosted-srt/report.json` |
| 调用、取消及恢复 | 实际归档进程的 pre-step／结束补查／用户停止三例通过：各一个 TeamX／DSH turn，正常读至 #2；停止保留 paused、ReadThrough=#1、#2 未读且无提醒。单条真实模型纠偏通过：4 次请求、正式读至 #2，仅 Inbox 读取工具。随后把该轮已正常结清的暂停 Room 恢复到新隔离容器的原路径，用同一归档程序重新启动：Session 引用及 backend 证据字节不变、仍暂停、已读／未读保留、业务 turn 仍为 1，并正常退出；`evidence/acceptance/delivery/report.json`、`evidence/acceptance/real-model/report.json`、`evidence/supplement/restart-report.json` |

Linux 原生测试二进制用 `-tags=e2e,integration` 直接编译，没有 overlay 排除；编译通过不计所有测试已执行。原生远端 Scion 身份／仓库写入和真实多用户编码不在本项内，平台业务使用既有受控夹具，真实模型调用单列。

### 失败保留与清理

首轮构建携带的 Git 对象借用路径在 Linux 不存在，改用准确基线的独立 Git 对象后完成打包，原失败日志保留。首次补充测试又暴露了私有 umask 使探针目录不可遍历，以及下一轮未指定源码夹具工作目录的问题；只修正本轮合成源码／探针目录的可遍历权限和读取夹具的工作目录，宿主证据父目录继续为 0700，未放宽 SRT。首两轮整体报告保持 failed，其中已经通过的安装、恢复和真实模型子项按原报告复用；最后 `supplement/report.json` 通过所有剩余检查，没有改写原失败报告或重复真实模型调用。

本地私有证据位于 `.local/collaboration-linux-acceptance-20261209/`：`source-files.json`、`production-source-comparison.json`、`evidence/artifact-metadata/` 关联冻结输入、真实 Build 记录及 16 项关键协作／工具／运行时源码；`summary.json` 汇总各项原报告和清理回执。最终源码、探针和归档摘要核对通过。404 份回收证据的临时模型凭据明文扫描未命中；临时模型凭据、测试容器及临时镜像已清理；现有服务的 PID、启动时间、unit 摘要及可执行文件路径前后一致。

本项足以关闭本次 Linux amd64 的小范围部署差异验收；不宣称 Linux arm64、多用户 Scion 实际编码、真实 SSO／平台写入、现场升级或完整发行资格通过。日常服务及其 Space 数据保持不变。
