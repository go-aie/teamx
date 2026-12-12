# 协作人工提醒与 Lead 沟通收敛

日期：2026-12-12。范围：协作 Room 的人工提醒、必要操作入口及原合入结果观察。沿用原执行、通知与授权记录，不新增 Agent、工具或人工事项状态机。

## 行为

- Lead 统一对人沟通。发给 Lead 的是按事项种类合并的简短事实事件及原引用，不是 UI 卡片，也不重复注入操作指导。正常执行、依赖等待、平台检查和自动合入不主动打扰人。
- 后台先保存准确事项及原消息引用；新待办记录不直接显示成聊天消息。Lead 读取当前事实后，仅对仍需人决策、授权、平台批准或操作员处理的事项，发一条简短说明并引用事件的 `source_seq`。一条回复可承接同组事项。
- 对人仅最终授权保留内联按钮。平台批准与异常核对只附任务处理入口，具体操作及技术记录留在任务详情；最终授权卡片的技术记录默认折叠。系统没有「协作通知」成员，不显示虚拟头像、姓名或聊天气泡。
- Lead 未回复且事项仍待处理时，两分钟后按同类事项合并做一次 human mention 兜底。已解决、陈旧、暂停、停止、暂不授权或已经提醒的事项不继续催促。用户已读不代表事项已完成。
- 通知分组只保存于原 Room 事件引用：最多 64 个历史消息序号，必须唯一、早于事件且包含主引用。原 Execution 的每项通知、原用户、Assignment、通知 key／seq、展示依据与授权校验保持独立；展示挂到 Lead 回复或兜底消息，不改变写操作依据。
- 历史通知保留原正文、mention 与发布摘要；已发布但本地 seq 未保存时恢复原回执，即使事项已经解决也不重发。历史公开提醒采用无角色展示。

## 自动核对的边界

原 dispatcher 可以通过原 Runner 观察**已经发出的 pending／unknown 合入请求**，只调用原 `InspectMerge` 及结果校验，保留原恢复检查和可取消 I/O 槽。unknown 合入在首次保存通知后有一分钟观察窗口，截止时间不因轮询或重启延长；确认结果则不再发人工核对提醒。正常合入排队继续静默观察。

观察不重新合入、不代人授权、不恢复 worker、不解除人类暂停、不修改控制代次、不完成任务或提前解锁依赖。其他未知写入及人工修复仍由原操作员路径处理；没有向 Agent 开放 reconcile 权限。

## 验证

- Room 定向回归通过：三类事项、原引用与授权校验、暂不授权、原请求核对、旧源会话关闭及旧记录恢复。日志：`.local/collaboration-attention-room.log`。自动推进／通知控制和既有事件恢复回归通过：`.local/collaboration-attention-related.log`。
- 核心最终 race 通过，覆盖原合入结果观察、响应丢失、恢复拒绝、错误结果证明、人类暂停保留及原自动步骤；日志：`.local/collaboration-attention-race-core-final.log`。Room 最终 race 通过，覆盖原消息发布摘要核对、事项已经解决后的丢回执恢复、授权、原请求核对及分组；日志：`.local/collaboration-attention-race-room-final.log`。分组去重与真实 Lead 提醒时间起算的 grace 回归另见 `.local/collaboration-attention-timing-final.log`、`.local/collaboration-attention-grace-final.log`。初轮 race 中不必要的执行格式筛选导致旧格式夹具未进入观察，已去除该筛选后复验通过；初轮失败原样保存在 `.local/collaboration-attention-race.log`。
- Web 全量 1259 项通过；最终简化文案与列表预览后，相关 246 项复验通过。日志：`.local/collaboration-attention-web.log`、`.local/collaboration-attention-web-final.log`。Web／architecture 检查与 Go vet 通过，见 `.local/collaboration-attention-architecture.log`、`.local/collaboration-attention-vet.log`。
- 真实隔离 Room／HTTP／页面的 1440px 与 390px 共八个浏览器场景通过：内部待办没有人可见消息／卡片、Lead 回复承接授权按钮、无角色的必要兜底、平台批准仅有处理入口。覆盖暂不授权、刷新恢复、键盘授权、原 `notice_seq` 未被展示引用替换、无水平溢出和页面异常；最终兜底／批准路径另做定向复验。日志：`.local/collaboration-attention-browser.log`、`.local/collaboration-attention-browser-final.log`；截图在 `.local/acceptance/collaboration-attention/`。
- 最后视觉检查清除了已授权事项上误导性的“通知尚未发布”旧提示，并缩短已授权说明、移除列表预览中的系统发言者前缀。授权回执 race 与两档兜底页面复验通过，见 `.local/collaboration-attention-resolved-final.log`、`.local/collaboration-attention-browser-resolved-final.log`。

浏览器的平台事实与 Lead 回复由隔离夹具提供；测试验证实际后端、持久记录与 UI，不证明真实模型会严格遵守新的沟通指导。

本轮不执行真实平台批准／合入，不调用真实模型，也不部署、重启 Mac 或 Linux 日常服务。隔离服务与真实页面的验证不代表日常服务已经采用本轮构建。
