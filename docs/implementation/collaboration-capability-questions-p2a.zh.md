# 协作能力与原问题 P2a

日期：2026-12-10。对应[协作执行与 UI 改进方案](../COLLABORATION-EXECUTION-AND-UI-REFINEMENT-PLAN.zh.md)的 P2a，基于已有 P1 投影。本期不包含 P2b 的 acceptance／返工／交付修订，也不将本地组件验收计为 P5 的真实模型或真实平台组合验收。

## 负责人准备与旧房间修复

新对话 launch 在原 Workspace 完成后、启用 dispatch 前准备冻结 Definition 的 Lead。普通创建表单的自动派发／先执行一项两条路径调用同一 `prepare-lead` owner；操作员 CLI 可用 `collaboration prepare-lead --room ROOM --id ORIGINAL_CREATE_ID` 接续原创建。来源 Agent 仍只调用原 launch，无跨房间成员管理权限。

- Lead 与 worker 共用受管工具绑定校验；只绑定所选平台，校验完整成员身份、账号版本、instance、generation 和所选 TaskSource／工具贡献。已有准确绑定复用，不复制通知、兄弟工具、共享 Inbox 或 action grants。后续真实工具调用仍通过原 Prepare／scope／策略门禁。
- 准备成功回执作为可选 `lead_preparation` 字段保存在原 collaboration control 中；包含准确 Lead、平台版本和绑定 revision。没有另建 launch journal、工具状态副本或轮询器。旧 control 无字段仍按原合同读取，不伪造准备记录；有旧执行、但没有准备记录的历史启动不自动补绑。
- 显式 disabled、账号／generation／版本不匹配、成员或平台能力不合法时，不覆盖保存选择，不先认领 worker。已有准备记录的执行在认领前再次检查 Lead 工具事实。
- 普通表单的派发重试读取原准备接口返回的控制回执，沿用原 dispatch ID／revision，覆盖响应丢失及准备新增 revision 的接续。原 ID 重放保留人工 pause／end 和成功 launch 的实际结果；撤权不会由重放恢复。准备后、派发前的失败仍以原 ID 接续。`launch-status` 只读原回执和本地绑定事实，返回准备结果、当前缺口与准确成员配置目标，不取凭据、访问平台或继续执行。
- 旧房间仍通过既有成员平台配置显式修复。原工具 writer 成功后，按准确绑定 target revision 发布只面向 Lead 的协作事件，原 Room event receipt 去重。关闭房间不为配置通知启动 runtime；已有维护／正常打开路径修复事件提交间隙。事件不解除暂停、恢复执行或改变工具授权。

## Lead 原问题与答复归属

Lead 可在有效回合中，对已有准确 Assignment 调用 `question`，使用自己的 MemberIdentity 写入原 `ensureAssignmentFollowup`／followupUnit。Worker 原准入不放宽，尚无 Assignment 时不创建空 matter。

`question_read`／`publish_question`／`reply` 支持完整 `question_owner`：

```json
{
  "question_owner": {
    "room_id": "ROOM",
    "room_instance": "INSTANCE",
    "agent_id": "ORIGINAL_AUTHOR",
    "membership_id": "ORIGINAL_MEMBERSHIP"
  },
  "object_ref": "RETURNED_OBJECT_REF",
  "unit_ref": "RETURNED_UNIT_REF",
  "question_ref": "RETURNED_QUESTION_REF"
}
```

旧调用省略 owner 时保留 worker 语义；Lead 创建问题默认使用自己。读取／发布／答复均校验 Assignment、原 owner 和原引用，不允许 worker 读取 Lead matter 或替换其他作者。公开沿用原作者、正文和公开回执，重复请求返回原消息。仅正式公开问题进入 view／overview 的待答复计数；普通 @消息不转成问题或授权。

答复保存真实 human author／reply_to，仍由原 followup owner 处理。Worker 问题返回原 worker 和 Lead；Lead 问题仅返回 Lead，不重复投递给自己、不唤醒当前或后来接手的 worker。暂停时保存答复；worker 归档后仍可关联原问题。正常打开及已有维护循环修复持久问题／公开／答复间隙，不依赖负责人模型在线。

共享进展投影识别 Lead 拥有的 Assignment 问题；人类 DTO 明确返回 `question_owner`，详情答复携带相同身份并显示原提问者。只同步所需的创建说明、问题作者和答复语义，没有实施 P3 的侧栏改版。

默认 Lead 指引、通用 agent-guide、CLI help 和 usage skill 已同步：授权内主动核验；工具缺口请求准确配置；只有具体人工决策才保存并公开原问题；配置事件后无需用户重复“继续验收”。既有房间冻结的角色正文不由升级改写，通用 guide 和原工具门禁继续生效。

## 验证

定向覆盖：准备／重试、disabled／generation／账号／版本／身份／人工暂停、阻塞时无 worker claim、原来源认证 CLI 的同 ID 接续、成功启动后的撤权、只读 launch-status 不修改文件或原生状态、显式修复的定向事件及去重；Lead 有效回合原问题、公开回执、错误 owner／worker 越权、暂停答复、计数、归档迟到答复和服务重启接续。既有 worker 公开／答复／归档归属测试继续回归。

复验入口：

```sh
go test -race ./internal/app/collaboration/... -count=1 -timeout=2m

go test -race ./internal/room \
  -run '^TestCollaboration(Lead|Coordination|Progress|Conversation|LaunchStatus|StartPreserves)' \
  -count=1 -timeout=5m

go test ./internal/room -run '^TestCollaboration' -count=1 -timeout=10m

go test -tags=integration ./internal/room \
  -run '^Test(ScopedHelp|UsageSkill)' -count=1 -timeout=3m

node --test internal/web/tests/web_app_test.mjs

go test ./internal/architecture -count=1 -timeout=3m
(cd build && go test ./recipe -count=1 -timeout=3m)
```

浏览器沿原 `TEAMX_COLLABORATION_UI_BROWSER=1` 入口，验证真实 Room／MemberAgent／Runner／HTTP 下的创建与答复交互；Hub 和模型为受控组件。截图留私有输出，不提交仓库。本次未新增 Web 模块或资源清单项，原 embed 与 selected resources 路径继续复用。

本轮结果：

- 应用层协作全包 race 通过；Room 的 Lead／原问题／进展／对话／launch-status／撤权／约束修订定向 race 通过（121.575s），最终原问题／重启／归档归属补验通过（26.515s），实际 Lead 自动收到配置输入的独立 race 用例通过（8.105s）。
- 完整 `TestCollaboration` 组复跑通过（307.191s）。真实模型／平台和浏览器的 opt-in 用例在此组不开启；浏览器另行显式执行。首轮整组中有一次约束修订用例在清理时缺失成员文件；同用例定向 race 与最终整组复跑均通过，未稳定复现，未据此改动业务状态或删除数据。
- 两项真实 Chromium 验收显式启用并通过 race（113.753s）：单任务创建与工作区／负责人准备、原创建回执恢复；多任务原 dispatch 响应丢失接续、既有 worker 问题答复、暂停／停止、草稿、重连、桌面和手机。已人工查看最终创建与任务截图。Lead 问题及答复归属由上述 Go 集成验证，本轮浏览器没有以真实 Lead 模型代写技术结论。
- Web 组件 232 项通过；`ScopedHelp|UsageSkill` integration、architecture 和 build/recipe 全包通过；`git diff --check` 通过。

没有操作现场房间、原生任务、真实平台或部署服务；真实 Lead 自主核验和真实 Scion 的组合仍属 P5。
