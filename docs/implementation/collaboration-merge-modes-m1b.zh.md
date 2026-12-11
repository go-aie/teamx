# M1b：启动选择交互

日期：2026-12-11。基于 `e273167` 及共享工作区实际源码，承接 [M1a](collaboration-merge-modes-m1a.zh.md)，范围依据：[主方案 M1b](../COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)。

M1b 已实施，组件及浏览器出口通过；附加 integration／race 回归被共享工作区其他阶段的编译错误阻塞，未计作通过。本文只记录启动选择交互，不放行自动执行、完整 launch 旅程或日常部署。

## 实现

- 原「开始协作开发」卡片在「调整设置」之外直接显示「子任务合入方式」。原生 radio／fieldset 提供「评审后合入（默认）」和「自动合入」，支持标签点击与键盘切换，沿用原「开始协作」动作，无额外同义确认。
- 显示后端解析的 `selection.subtask_merge_mode`，也可读取已有完整 policy；不重新解析自然语言。用户明确要求自测后直接合入时，沿 M1a 输入显示 `auto`；未明确选择时显示后端默认的 `lead_review`。最终集成固定保留 Lead 集中验证，最终目标分支和已有授权分别说明。
- schema 2 的代码确认提交原 ID、版本和所选模式；同版本轮询保留尚未提交的编辑。被拒绝的选择不成为持久策略，刷新恢复原保存意图。接受后禁改，重试复用同一选择；完整 policy 不提供会与其冲突的模式编辑。
- schema 1 卡片明确说明保留评审后合入，两项选项锁定，确认不发送新模式字段；既有确认及恢复继续由 M1a 后端负责。非代码／仅发布任务分支隐藏选项，确认不携带代码模式。
- 请求层保留后端已有 `code_preflight`，卡片反馈本次确认实际返回的缺项；`automatic_subtask_merge_unavailable` 显示为「自动合入暂不可用，尚未接通自动执行流程」。切回评审模式时不沿用自动模式专属阻塞；未知原因保留原值。没有绕过后端预检或创建执行资源。
- 更新 [Scion 用户说明](../scion.zh.md)、launch help、agent-guide 和 usage：启动摘要说明采用的方式，最终验证与授权分别说明；有待确认卡片时继续原卡片，不增加重复确认。未增加 API、持久格式或新的默认策略。

## 验证

```sh
node --test internal/web/tests/web_collaboration_startup_test.mjs internal/web/tests/web_client_test.mjs internal/web/tests/web_collaboration_presentation_test.mjs
node --test internal/web/tests/web*_test.mjs
TEAMX_COLLABORATION_UI_BROWSER=1 go test ./internal/room -run '^TestCollaborationStartupCardBrowser$' -count=1 -timeout=4m -v
go test ./internal/web ./internal/architecture
go test -race -tags=integration ./internal/room -run '^(TestCollaboration(MergeMode|StartupCardPersists|StartupCardExplicit|EachCommandHelp|StdinHelp)|TestManagedScionLocalRejectionAndHelp|TestUsageSkill)' -count=1 -timeout=5m
git diff --check
```

前端定向 47 项通过；此前全量 1224 项通过（32.705s），随后只补充了目标授权展示的定向用例，本阶段的前端产品源码未再改变；资源及架构检查通过。真实 Room／Manager HTTP 上的 Chromium 三组旅程通过（36.892s）：后端默认、明确 auto 输入、旧 schema 1。每组覆盖 1440px／390px、原生键盘选择、准确拒绝、同 ID／版本重试、刷新恢复及取消持久化；另覆盖非代码范围隐藏。拒绝后 Room／Workspace 数量不增加，保存的选择未被失败确认改写。浏览器使用真实应用装配及持久 owner，平台事实由隔离 fixture 提供，不执行原生业务写入。

组件还覆盖已有最终授权及换目标后不沿用原授权、完整 policy 锁定、接受后的模式冻结、完成摘要、丢响应、双击、离开会话的迟到回执及保存模式缺失拒绝。以上不证明真实模型理解自然语言、原生平台自动合入或完整成功 launch；这些仍由 M2b／M4 汇合验收。

首轮浏览器在窄屏刷新后被会话列表遮挡；测试已按实际导航重新进入原会话，最终三组全部通过，没有修改产品导航行为。期间共享工作区的其他阶段曾短暂出现未完成的方法引用和重复 import，编译／vet 失败不计作通过；本阶段未修改这些核心文件，也没有把过期编译计作验收。

附加 integration／race 回归没有通过：首轮遇到其他阶段正在写入的核心文件，后续一轮在 vet 时发现 `collaboration_ui.go` 引用了该轮构建文件列表中尚不存在的 `collaborationOperationView`。为避免写入时序继续干扰，最后将当时全部 2117 份 Go 源文件复制到本机临时目录，以 `go test -overlay=... -race -tags=integration` 对固定源码重跑相同选择器；快照在 `code_dependencies.go:104` 因 `undefined: reflect` 编译失败。该文件属于其他阶段的并行核心改动，本阶段没有补改，也不以此前 M1a 的 race 通过替代本轮结果。后续应在共享核心源码稳定后重跑上述命令。

截图与运行日志留在本机临时目录，不纳入仓库。本轮未提交代码、执行远端业务写入或更新 Mac／Linux 日常服务。
