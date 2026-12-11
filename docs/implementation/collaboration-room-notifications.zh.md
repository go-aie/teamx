# 协作创建成功后，消息与通知集中到协作 Room

日期：2026-12-11。

创建前仍在发起会话完成设置、确认和失败反馈；成功后，发起会话只保留一次成功回执及 Room 入口。协作进度、问题、异常、平台批准提醒、最终授权和结束反馈统一留在协作 Room。原发起人、原请求和冻结授权范围继续作为业务依据。

## 实现

- 三类人工提醒在准确协作 Room 实例内保存、发布及持久去重；新通知的消息引用不再使用另一会话的启动 seq。interaction 查询只返回当前协作 Room 中已发布通知对应的卡片，原私信／Room 不再聚合后续事项；更新也只唤醒协作 Room 的卡片读取。
- 最终授权卡片、明确授权确认和 Lead 唤醒均在协作 Room 内完成。原发起人、协作实例、通知 key／seq、Assignment、展示依据及 revision 校验保留；其他人、Agent、跨实例和原私信提交均拒绝。普通 control authorize_final 也核对协作 Room 中的原人类消息。
- 授权事实保存准确确认所在 Room；原授权记录保持可读、可复用。合入准入与 next 共用相同的 Assignment／人类／目标／实例校验。没有新增持久字段、授权状态机或自动授权。
- 原会话离线／关闭不再阻止在协作 Room 中处理。旧通知保留历史，但未发布通知不会再向原会话补发；当前仍待处理的事项以新 Room 通知身份发布一次。已保存的处理意图继续恢复：已发布旧确认只读核对并复用原回执，未发布确认写入协作 Room，原 grant 已保存则直接复用。恢复不会向原会话追加消息，也不会重放合入。
- 同步 Agent 指导、CLI help、平台 usage、Scion managed-code 指导和原浏览器验收脚本。原会话成功回执之后，Agent 应将后续协作交流留在协作 Room。

## 验证

- 原 Room manager、HTTP、持久文件和核心 Runner 的定向回归通过；包括三类事项、发布响应丢失、授权／暂不授权、原操作只读核对、原私信关闭及旧通知／处理中动作的重启恢复。日志：`.local/collaboration-room-routing-tests-final.log`。
- 相关 race 通过，覆盖卡片动作、去重、旧意图恢复、准确授权实例和 next；日志：`.local/collaboration-room-routing-race.log`。
- 前端 10 项定向测试及 `internal/web`、`internal/architecture` 检查通过；日志：`.local/collaboration-room-routing-web.log`、`.local/collaboration-room-routing-architecture.log`。
- 真实隔离 Room HTTP／页面的 1440px、390px 浏览器流程通过：在协作 Room 接收 mention 通知、暂不授权、刷新恢复、键盘授权及已授权状态；Review、任务详情、看板／拓扑导航和无水平溢出检查通过。日志：`.local/collaboration-room-routing-browser.log`；截图：`.local/acceptance/collaboration-room-routing/`。
- 旧 `TestCodeMergeHTTPCLIAndLegacyIsolation` 期待 unsupported，但返回 conflict；单独运行及临时覆盖撤销本次生产修改后均复现。保留 `.local/collaboration-room-routing-legacy.log` 和 `.local/collaboration-room-routing-legacy-baseline.log`；不报告整个仓库测试通过。早期旧记录夹具曾提前发布新通知而产生事件内容冲突，已改为从未发布通知的旧快照开始构造，再完成上述回归。

隔离浏览器使用真实 manager／文件／HTTP／页面，平台及作者／Lead 结论由测试夹具提供；没有重新验收真实模型或真实平台写入。本轮未部署或重启 Mac／Linux 日常服务。
