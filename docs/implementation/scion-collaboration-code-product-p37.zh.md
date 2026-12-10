# 协作代码评审产品入口与指导（P3.7）

日期：2026-12-10。范围为方案第 10 节及 P3.7 的现有产品入口、公共事实投影与指导；不接通新的原生写入或完整 launch。

私信和普通 Room 均沿现有自然语言请求发起；协作 Room 的“协作 → 详情”展示当前连接／已冻结来源组合缺少的目标原子保护、安全任务收尾和完整受管流程接通。同一说明也供 plan/options 的 `code_workflows` 使用。该说明分别读取任务与评审来源的本地装配事实，不运行平台程序、不替代独立绑定解析或远端账号核验；准确来源与授权仍沿原 plan/preflight 核对。缺能力的完整流程请求不会被静默降为普通协作。完整代码策略仍在任何启动写入前拒绝。

`overview` 和原 UI 共用 `progress.tasks[].code`，投影原 Execution 已有的公共准备、发布、Review、合入／任务收尾回执、后续最终目标授权与结清事实。该投影不暴露私有 claim、binding fingerprint、工作目录或原生执行权句柄；不新建持久状态、后台循环或浏览器平台查询。当前责任有身份冲突时不选一份代码记录冒充当前结果，旧普通协作不增加代码策略。

侧栏沿原服务阶段显示待评审、作者版本已通过、合并排队、已合入待结果核验、待任务收尾和来源完成待本地结清，下一责任人继续来自 `next`。模型回合状态单列。详情展开显示三类独立来源、Epic／最终目标及冻结授权；任务内的“代码与评审回执”保留完整作者 head、Review 标识／token／目标输入和真实合入结果。历史执行仍保留自己的回执。核验记录标为负责人报告，区分作者与结果对象，不称为后端自动测试证明。最终目标完成仅沿服务端已完成阶段／汇总显示，使用实际结果版本及核验／收尾说明；不复用旧任务分支的“目标未合入”摘要。

CLI help、通用 Lead／worker 指导、agent-guide、usage／platforms Skill 和 Scion guidance 同步了读取路径、受管步骤、准确版本、两段返工、缺能力责任与未知写只读恢复。正常已授权步骤继续推进；普通消息不能重开编码，人工放行不能替代原生保护，没有部署授权。

已通过的本地验证：

- `go test ./internal/architecture ./internal/app/collaboration ./internal/app/builtinplatforms/scion -count=1`：原组件与架构检查通过；其后并行落盘的 P3.6 修改另按当前受影响用例验证，不混称完整真实闭环。
- `go test -race ./internal/app/collaboration ./internal/room -run 'Test(CodeProgress|CodePreflight|CodePolicy|CodeAssembly|CodeMergeProgress|CodeReviewProgress|CollaborationCode|CollaborationUIProjection|UsageSkill)' -count=1`：公共投影、私有信息隔离、缺能力写前拒绝、原 UI／CLI／usage 边界及对应 race 通过。
- `node --test internal/web/tests/*_test.mjs`：正式前端测试集 1,177 项通过；其中协作展示 10 项覆盖独立来源、准确版本、五种评审／合入后阶段、责任人、后续人类授权和报告边界。
- `TEAMX_COLLABORATION_UI_BROWSER=1 go test ./internal/room -run '^TestCollaborationCodeUIBrowser$' -count=1 -v`：真实 Chromium 的桌面与 400／390 窄屏展示通过。复用现有 Room、认证和页面，代码阶段来自显式公共响应夹具；没有创建生产 fake 来源、打开完整 launch 或执行原生代码写。检查缺能力提示、来源／授权、准确回执、作者核验报告、五种阶段及普通协作恢复隐藏代码记录。截图保留在本机 `.local/code-collaboration-ui/`，不入版本控制。

保留的失败记录：浏览器初轮误用未连接运行时的刷新按钮，之后一次夹具缺少交付且未展开上层证据区，均修正用例后通过，没有绕过产品控件；共享工作区的 P3.6 接口正在落盘时曾编译缺类型，接口补齐后重验。前端首次误用 `*.mjs` 将需独立参数的 browser／fixture 脚本当测试入口，已中止并改为上述正式集合；该轮不计为通过。

补充扩大范围运行 `go test ./internal/architecture ./internal/platform/tool ./internal/room -run 'Test.*(Collaboration|Code|UsageSkill|AgentGuide)' -count=1`：架构部分通过，platform/tool 无匹配用例，Room 部分在约 367 秒主动取栈中止，**不计为通过**。此前按临时锁文件判断卡在进度用例不准确；`TestCollaborationProgressViewAndLeadOverviewAgree` 单独限时复跑 16.086 秒通过，实际取栈时已进入 `TestCollaborationRecoveryFormallyReadWorkContinuesWithoutNewInput` 的 Scion 夹具程序／凭据预检等待。该恢复用例随后单独以 `-timeout=60s` 复跑，8.630 秒通过；本次定向复验不能代替被中止的扩大范围整轮。原始堆栈保留在本机 `/tmp/teamx-code-product-go-tests.log`。本轮不据此宣称完整 Room 回归通过，也没有为产品展示改动任务恢复协议。

本记录不替代 P3.6 的后端完成验收、P3.8 或 P4 的后端／真实 Scion／模型验收。Mac 与 Linux 日常服务均未升级或重启。
