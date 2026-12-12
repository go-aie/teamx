# 协作启动卡片的引导文字与跳转

日期：2026-12-12。

协作启动沿用平台卡片的消息呈现机制：Agent 在 `collaboration launch --input` JSON 中提供可选 `message`，引导和卡片显示在同一条 Agent 回复中。收到 `awaiting_confirmation` 后结束源回合，不额外 send、重复设置说明或轮询等待点击。引导通常只有一句操作说明；启动状态继续更新原卡片。

## 实现边界

- 引导保存于原 startup 记录，沿用平台卡片的文本校验、消息展示和来源／成员绑定；不加入冻结交付策略，不产生新的 Room 消息或推进消息序号。同 ID 重试必须保持原引导；确认、取消不能替换它。
- 可选字段缺省为空，旧卡片保持原格式和读取语义，不迁移或重写既有聊天历史。
- CLI 紧凑回执与只读 launch-status 使用相同的等待指导；Agent guide、CLI help、usage Skill 和说明同步，不再要求另发“请查看卡片”。明确要求立即启动时，原成功链接回执保留。
- 「进入协作」复用现有 `openRoomLink`，按准确 Room 实例读取当前目录项后导航。已就绪 Room 直接切换；已删除／不可用或正在处理时使用已有错误反馈，不依赖启动回执中缺少运行状态的 Room 摘要。

## 验证

- 相关 Room／平台卡片 integration＋race 通过（100.077s）：认证 CLI 创建、同 ID 重试及冲突、引导只在创建时写入、读取投影、取消和重启恢复、旧卡片字节保留、默认／显式启动与模式边界。日志：`.local/collaboration-startup-guidance-race.log`。
- Web 整组 1,238 项通过；新增用实际应用入口覆盖同一消息内的引导与卡片、刷新不重复、旧卡片、就绪 Room 不重复 open、已移除目标反馈。日志：`.local/collaboration-startup-guidance-web.log`。
- 真实 Chromium／Manager HTTP 完成原卡片确认、刷新、1440px／390px 导航和无额外 source send／重复 open（8.332s）。平台和模型组件使用受控夹具；受控 worker 通过原 prepare/start 接口形成真实运行实例，不伪造完成记录。日志：`.local/collaboration-startup-guidance-browser-navigation.log`。
- 原默认／明确 auto／旧卡片的浏览器预检拒绝、原版本重试和取消通过。早期导航夹具没有运行 worker，触发 `prepared_execution_unavailable`；随后使用完整原生执行夹具并修正 preset。早期失败日志保留，不计通过。
- 真实 DSH／`deepseek-v4.1-flash-1017` 验证通过：一次 launch，卡片持久保存简短引导，零额外 send、零状态轮询、零等待中的执行资源。最终实际引导为“请确认下方协作设置，然后开始协作；本次只发布任务分支，不合入、不部署。”平台使用合成 Scion，不产生远端业务写入。日志：`.local/collaboration-startup-guidance-model-final.log`；报告：`.local/acceptance/collaboration-startup-guidance-model-final-20261212/card-1/report.json`。
- 架构与 Web 资源检查、主程序构建通过。日志：`.local/collaboration-startup-guidance-resources.log`；本地构建：`.local/teamx-startup-guidance`。

上述检查分别记录对应源码快照；工作区其他并行改动不属于本轮验收。不将单次真实模型验证视为所有模型组合或完整合入流程验收。Mac／Linux 日常服务未由本轮升级或重启；既有 #57 协作保持原运行状态。
