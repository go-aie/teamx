# M3b：通知、最终授权及处理后恢复

日期：2026-12-11。范围依据：[合入方式与评审交互方案](../COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)第 9 节及 M3b 阶段出口。

状态：实现完成，阶段验证见下文。真实模型／平台批准与同一最终构建的完整重启旅程仍按 M4 验收；本阶段未更新日常服务。

## 实现

- 三类事项继续由原 `ProjectProgress`、冻结 Definition、Review 观察及原操作回执投影。没有新增人工事项的 pending／resolved 状态、授权历史、审批库或 Runner。平台 checks、正常合入排队不发布人工提醒。
- 在原 Execution 下保存有界 `OperationNotices` 和用户处理意图 `NoticeActions`。前者只保存通知 key、原源会话／人类、原正文／展示引用／时间、消息 seq 和暂不授权意图；后者保存原动作 ID、参数、展示依据、原点击时间、源动作 seq 及处理回执。它们不拥有授权、批准或任务完成事实。通知历史最多 64 条，处理意图最多 128 条，并继续受原 Execution 字节容量限制。
- 使用 Execution v3 保护新通知字段；旧构建会拒绝。v1 不增加通知、不迁移旧动作依据，继续使用原业务入口；v2 在实际产生通知时才保存为 v3，保留原 v2 的技术／自动依据语义。公开 view、深克隆、持久校验及自动交接／合入／完成对新格式保持一致。
- 在原 Room dispatcher 的有界循环中补齐通知和处理恢复，不在查询路径发布或授权。单个 Assignment 的通知失败不会阻止其他 Assignment 的通知处理。正常执行与合入仍由原调度／动作 owner 推进。
- 通知发布到原私信／Room，沿原 `AppendRoomEvent`／`EventReceipts` 持久去重；保存原正文、时间和引用后再发布，发布成功但本地 seq 未保存时仍复用相同 Room 事件。显式保存 `kind=human` 的真实 ID 和 UTF-16 文本区间，复用原未读／mention 机制。没有新增外部通知渠道。
- 系统通知采用可信发布身份；源会话卡片挂在真实通知消息下。查看接口仍使用原事实，无通知时保留原消息下的只读入口。通知事件保留交互挂载点、结构化 mention 和可点击查看入口；其余系统事件维持原展示。通知正文和授权确认文案使用任务编号与目标名称，不展示内部 Assignment ID。
- 首版平台批准提醒原发起人协调，并说明需要平台有权账号；没有新增跨平台身份映射或代平台审批。Review 点击只负责查看。原会话／原发起成员不可用时保留只读说明，不借新成员身份补发。
- `/v1/collaboration/operation` 只接受原认证人类。请求绑定原源会话实例、协作 Room 实例、Assignment、通知 key／seq、稳定动作 ID 及展示依据；目标从冻结记录读取。新请求重新核对当前待处理事实、业务／控制／Execution revision、准确交付和 Review。只读观察的时间更新不会被误当成候选变更；过期对象或已结束／暂停的控制不能授予权限。
- 最终授权按钮先持久保存原用户处理意图，再发布原用户的明确授权动作，最后沿原 `AuthorizeFinalMerge` 保存 Assignment／仓库／目标范围授权。正文、时间、ID 和原参数可恢复；不把普通“同意”、问题回复或查看操作当成授权。同 ID 响应丢失返回原回执；已有同目标授权不会再次创建授权。候选更新继续要求重新核验技术结论，保留原目标授权。
- 新授权提交在原 Execution 保存处与 Room 控制串行，暂停／停止／结束不能穿过最后提交边界。授权保存失败恢复原 revision，原 ID 可重试。保存后的稳定完成事件唤醒原 Lead；通知失败可从原授权及消息回执补齐。原 CLI 授权也使用同一完成通知。
- “暂不授权”只保存展示意图，继续等待授权；不关闭 Review、不释放责任，也不授予新工具或目标权限。
- “核对原操作”调用原只读 reconcile，保持原请求，不能重放 merge。成功后，只有准确原 control 回执、相同控制代次、已交付／结清且无其他未决写入时，才解除本次核对自己引入的评审暂停；不启动 worker 编码，不清除原有或后来的人类暂停。unknown 继续保留原操作和恢复 owner，不按按钮结果伪造成功。
- 平台门禁满足或原核对结清后，卡片依据原观察／回执显示已解决；旧候选显示已变化。当前 next 为 Lead 时发布稳定唤醒事件，自动子任务由原 service 循环继续。原暂停、停止、事实不足及其他未决操作始终保留各自门禁。
- 同步原指导、merge help、agent-guide、Scion managed-code 和 usage 内容：原用户卡片处理、原平台批准和原操作核对分别说明；成功后无需再发送同义“继续”消息。

## 验证与证据边界

已通过的阶段验证：

- 全量协作核心通过（312.824s）；日志 `.local/collaboration-merge-m3b-core-full-final.log`。最后对处理意图的点击时间补充持久绑定后，追加定向 race（核心 11.888s、Room 29.080s）与桌面／窄屏浏览器复验均通过，分别保留在 `.local/collaboration-merge-m3b-intent-time-race.log` 和原浏览器最终日志中。

- Web 全量 1253 项及新增组件回归：三类 factory、通知消息的 mention／卡片挂载、精确来源与展示参数、响应丢失原 ID 重试、暂不授权、过期按钮和授权后的只读反馈。
- 原 Room manager、公开 HTTP、真实持久文件及原核心 Runner 的 race 回归：原用户／其他用户／Agent／跨实例／通知引用／过期交付及 revision 拒绝；授权重复提交、暂不授权、通知发布与本地 seq 保存之间的恢复、源动作保存而授权尚未保存、授权保存而处理回执未保存、Lead 唤醒去重；M3a.2 原查询只读／来源隔离回归。
- 核心验证：新通知格式不改变自动子任务的正式交接、合入、结果核对、完成和依赖依据；旧外层格式拒绝通知字段。授权保存失败保留原 ID／revision。真实隔离 Git 合入丢响应后，原只读 reconcile 只检查原合入事实，不重复写入；解除本次评审暂停，同时保留后来的人类暂停。
- `internal/web`、`internal/architecture` 和 `build/recipe` 资源清单／embed 一致性验证。
- 真实 Room HTTP／嵌入页面的 1440px／390px 浏览器流程：原会话收到带 human mention 的真实通知，卡片暂不授权后刷新仍等待，以键盘授权后显示已授权并禁用旧按钮，再刷新仍保持；无水平溢出。截图已检查。

主要日志：`.local/collaboration-merge-m3b-final-race.log`、`.local/collaboration-merge-m3b-operator.log`、`.local/collaboration-merge-m3b-web-final.log`、`.local/collaboration-merge-m3b-browser-final.log`、`.local/collaboration-merge-m3b-web-architecture-final.log`、`.local/collaboration-merge-m3b-resources.log`。截图：`.local/acceptance/collaboration-merge-m3b/authorization-{1440,390}.png`。

浏览器使用真实 manager、文件、HTTP、页面及授权 owner；平台事实、交付和技术结论是隔离夹具。没有调用真实模型，没有向真实平台提交批准或合入，不能替代 M4 的固定平台／不同账号批准和完整服务重启旅程。

早期验证保留的失败：旧测试源 Room 尚无统一输入日志，修正隔离夹具以沿标准升级后发布事件；系统事件最初没有卡片挂载点，修复真实展示接点后桌面／窄屏复验通过；展示提交校验收敛为业务 revision 与准确对象身份，并独立检查 freshness，避免仅因只读观察时间更新而误拒绝；同一处理动作已完成后的恢复曾错误回写中间态，已改为先读取原保存回执。全量核心首轮采用 6 分钟总时限而超时，原日志 `.local/collaboration-merge-m3b-core-web-architecture.log` 保留；后续全量结果单独记录，不以定向通过替代。

可复现：

```sh
go test ./internal/app/collaboration -count=1 -timeout=12m
node --test internal/web/tests/*_test.mjs
go test -race ./internal/app/collaboration ./internal/room \
  -run '^(TestOperationNotice|TestFinalAuthorizationSave|TestCollaborationOperation(Notice|Final|Defer|Source|Reconcile)|TestCollaborationOperations|TestCollaborationReviewDisplayReadOnlyAndAccess|TestCollaborationPublicTimeline)' \
  -count=1 -timeout=5m
go test ./internal/web ./internal/architecture -count=1 -timeout=3m
go -C build test ./recipe -run '^TestDefaultResourceInventoryMatchesLegacyAndCheckedInEmbed$' -count=1
TEAMX_COLLABORATION_ACTION_BROWSER=1 \
TEAMX_COLLABORATION_SCREENSHOTS_DIR="$PWD/.local/acceptance/collaboration-merge-m3b" \
go test ./internal/room -run '^TestCollaborationOperationActionBrowser$' -count=1 -timeout=4m -v
```

本阶段没有提交代码。工作区同时包含其他阶段修改；本记录只归属 M3b 的通知、授权及处理恢复接点。Mac 和 Linux 日常服务均未由本阶段构建、部署或重启。
