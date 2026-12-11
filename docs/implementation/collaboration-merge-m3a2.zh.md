# M3a.2：状态接入与展示

日期：2026-12-11。范围依据：[合入方式与评审交互方案](../COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)第 8—10 节及 11.2.1。

状态：实现完成；阶段验证结果见下文。M3b 的通知、最终授权卡片写入及处理后唤醒仍未接通，自动启动及原循环自动推进仍由 M2b 负责。

## 实现

- `collaboration_operations.go` 从原 `ProjectProgress`、冻结 Definition、公开 Execution／原完成回执及控制事实生成三种只读视图：`final_authorization`、`native_approval`、`operator_reconcile`。未保存第二份卡片状态、批准或授权事实，也没有增加通知账本、Runner 或平台调用。普通平台 checks 和原合入正常排队不创建人工事项。
- `/v1/collaboration/view` 返回 `operations`；现有 `/v1/platforms/interactions/list` 返回 `collaboration_operations`。两者仍采用已有的只读 POST 协议；GET 不新增任何写入行为。源会话聚合只读取同一 Space 的原 Room 实例、原人类消息及关联协作，校验原用户；不激活运行时、不刷新平台、不发消息或自动修复。
- 源会话的操作视图附在原人类消息下，不伪造 Agent 发布者；直接 launch 没有 startup 记录时同样可用。source message 尚未加载时沿原历史加载显示；目标协作详情仍提供同一事项。M3b 才负责真正的持久通知、mention 和通知回执。
- factory 按 collaboration 的具体 kind 分派，startup 不再接收所有 collaboration 视图。卡片沿 M3a.1 的准确链接查看任务、交付、Review 和核验；失效观察明确标记，缺少对应旧 Review 请求时不替换为最新请求。读失败保留只读说明，跨用户／Room／Space 切换沿原查询隔离清理。
- 原 execution／journal／control 保存和原 dispatch 观察完成后，沿现有 SSE invalidation 同时刷新目标看板与原源会话的 interaction 查询；不新增轮询器或执行唤醒。只读查询不发出变更事件，其他 Room 不收到该失效通知。
- 列表、拓扑、详情及汇总共用 `stageLabel`、`taskListSummary` 等展示函数，消费 M0／M2a 的 next，而不从前端重新决定可合入条件。区分自动交接／合入／结果核对、等待 Lead、平台 checks／批准、草稿、失败、事实不足和最终授权；未将 worker 运行误报为 Lead 正在评审。
- 处理人来自当前 next 的原成员身份；平台只给账号时显示该平台批准者，没有信息时说明批准者尚未确定。原用户是协调人，不冒称其拥有平台批准权限；没有新增账号到 TeamX 人类的映射。
- 展示 M1a 冻结的有效 `merge_mode`，最终集成仍显示评审流程。M2a 的 `automatic_completed`、原 `CompletionView.basis` 和 `result_verified` 分别说明作者自测、后端准确结果事实核对与独立核验；不填 reviewer 或伪造独立结论。作者检查的失败、pending、证据及未验项保留在详情和查看入口。
- 列表和拓扑为模式／处理者保留独立文字行，避免阻塞长说明截断实际处理人。
- 修复源链接进入后的浏览器返回：原导航 owner 在异步 `history.go` 完成后更新 URL，避免旧父页面的 Review hash 重新打开已退出对象；补充过期视图及父页面落点回归。
- 新增「需要我处理」筛选；只包含服务端投影为仍需本用户操作／协调的事项及原待答复问题。正常 checks、自动步骤和正常合入排队不算人工待办；原有异常／配置筛选保留。
- 最终授权、暂不授权及原操作核对按钮在本阶段禁用，并说明应使用原业务入口；打开平台 Review 是查看入口，点击不代表已批准。

## M3b 接口接点

`collaborationOperationView` 是只读投影，没有独立持久格式。`operation_id` 绑定原 Room 实例、Assignment、kind 及相应 Review token／原操作 ID；`basis` 包含原 progress 的 journal／control／execution revision、准确交付 ID／digest、Review 快照及原操作 ID。目标和原人类来源来自冻结记录，`human_id` 对平台事项只表示协调者。`status`、`needs_human` 随原事实重新计算；`write_available` 当前固定 false。

后续写入请求应另外携带稳定动作 ID、此 view ID、原通知引用及所见 basis；服务端必须重新解析 Assignment／目标／源会话，并在原业务入口复核身份、版本和控制。不能将 view 的状态、请求带来的 target 或客户端声称的 `write_available` 当作授权。最终授权仍沿原目标范围语义；M3b 在原 Execution owner 下补通知回执和发布恢复，不给此投影新增业务状态机。

## 验证与证据边界

已通过：

- 全量 Web：1249 项，最终日志 `.local/collaboration-merge-m3a2-web-verified.log`；包含新增 factory 分派、两档、自动完成与独立核验边界、正常 checks／自动步骤筛选排除、原用户协调及过期只读操作。
- 真实 Room manager／持久文件／原公开接口的 race 回归（`.local/collaboration-merge-m3a2-room-race-verified.log`）：平台批准、stale 候选、停止、源会话与直接 launch 聚合、原用户隔离、最终授权与无效授权回执、原合入核对、正常排队排除、源会话失效通知隔离，以及冻结自动模式的 service next。重复查询后 execution／journal／control／config／平台查询记录不变。M3a.1 原查看／访问回归亦通过。
- M2a 实际自动闭环核心及 M0 strict next 定向回归通过；正常自动交付、交接、合入、结果核对、完成及 `automatic_completed` 使用真实核心实现，平台与作者报告为隔离组件夹具，未宣称真实模型／Hub 验收。
- `internal/web`、`internal/architecture` 通过，build `recipe` 的资源清单／嵌入一致性测试通过；新 factory 已纳入 `resources.json` 并重新生成 embed。

真实 Room HTTP／嵌入页面的浏览器旅程通过：1440px／390px 下，从原人类消息的操作卡片以键盘进入准确 Review，返回任务详情、列表和拓扑，核对处理人、模式、「需要我处理」筛选及刷新后重新进入。未拦截或替换 view 响应，捕获的协作请求只有原只读 view，没有授权、核对、合入或派发写请求。日志为 `.local/collaboration-merge-m3a2-browser-current.log`，截图为 `.local/acceptance/collaboration-merge-m3a2/operations-{1440,390}.png`，已检查处理人文字和窄屏溢出。

浏览器使用真实 manager、文件、接口、导航与页面；原生对象和检查报告是合成记录。真实自动完成链路由核心组件验证，前端对 `automatic_completed`／原完成依据另做组件验证；没有把合成数据称为真实平台或模型验收。

可复现：

```sh
node --test internal/web/tests/*_test.mjs
go test -race ./internal/room -run '^TestCollaboration(Operations(Actual|Source|Final|Frozen)|ReviewDisplayReadOnlyAndAccess)' -count=1 -timeout=5m
go test ./internal/app/collaboration -run '^(TestCodeAutomatic|TestCodeNextStrictProgress)' -count=1 -timeout=3m
go test ./internal/web ./internal/architecture -count=1 -timeout=3m
go -C build test ./recipe -run '^TestDefaultResourceInventoryMatchesLegacyAndCheckedInEmbed$' -count=1
TEAMX_COLLABORATION_OPERATIONS_BROWSER=1 \
TEAMX_COLLABORATION_SCREENSHOTS_DIR="$PWD/.local/acceptance/collaboration-merge-m3a2" \
go test ./internal/room -run '^TestCollaborationOperationsBrowser$' -count=1 -timeout=3m -v
```

日志保留在 `.local/collaboration-merge-m3a2-*.log`。早期夹具缺少原交接 finish 回执及 dispatcher cache 初始化，修正了夹具；共享工作区 M2a 更新期间曾遇到重复声明及暂缺 `reflect` 导入，已撤去本轮重叠的核心分支，消费同一公开实现。浏览器初次因测试登录用户并非原发起人而正确隐藏源卡片，修正测试身份后重验。随后浏览器暴露了真实的父历史项 Review hash 重开问题，已修复并复验；移动端刷新后按实际入口重新选择会话再打开协作。早期用错 build 测试包得到 no test files，最终改在 `build/recipe` 执行真实清单测试。源会话 SSE 测试曾将独立的原成员 runtime 更新误判为查询写入，最终断言限定本投影的 `interactions` 事件，同时保留业务文件逐字节不变校验。上述失败不作为通过证据。

未调用真实模型，未向真实平台提交批准、授权或合入；本阶段不替代 M2b／M3b／M4。工作区同时有其他阶段修改，本记录只归属 M3a.2 的接点与验证。未提交本轮代码；Mac、Linux 日常服务均未由本轮构建、部署或重启。
