# Scion 协作 C4a：单任务界面

日期：2026-12-09。对应[协作方案](../SCION-MULTI-AGENT-COLLABORATION-PLAN.zh.md) C4a。已有 C2 单任务执行、控制和恢复能力现可从浏览器操作。这里只验收显式的一项 Assignment，不表示 C4b 多任务产品闭环、C5 真实模型组合验收或日常服务采用。

后续交互调整：默认不再要求团队／角色，改为通用负责人和按任务创建的 worker；任务链接、简化入口和对话式发起见[实施记录](scion-collaboration-onboarding.zh.md)。下文保留原阶段证据范围，不将旧快照的真实／确定性结果计为新交互验收。

## 使用入口

在已打开的私信或普通 Room 顶部点击“协作开发”（手机通过会话菜单进入），粘贴 Epic／父任务链接并查看范围；也可展开仓库／编号方式查找仓库。默认采用通用负责人和按任务创建的 worker，使用已配置模型；无需团队文件或职业角色。核对最终交付检查任务和并发后开始，名称、分支范围、单任务启动及自定义团队在“更多设置”中按需配置。新成员保留独立身份，不复制旧会话，也不索取原生认领句柄。

界面依次复用原消息回执、关联 Room 创建、Workspace 操作、受管成员准备和 Assignment 启动。Workspace 已受理的正常准备通过原操作状态有界查询，完成后自动继续；响应丢失、失败或超过等待预算时，显示“结果待确认”和“核对并继续原创建”；重试使用原 create／Workspace／prepare／start ID 及原参数。来源对话保留说明，并提供“进入协作”入口。未选入任务贡献或受限部署没有相应编码能力时，界面明确说明不可用，不补装依赖或替换任务源。

协作 Room 主对话面向负责人；“任务与协作”复用已有辅助区，任务列表可打开详情。详情包含原生任务要求、当前业务进展、准确基线／依赖版本、交付和版本存在性核验，以及与该 Assignment 关联的原生定向记录。模型报告的测试记录与远端版本存在性核验分别表述；读取不代表完成。

详情内“发送目标”持续显示任务与接收者。任务补充使用原 Room 定向消息、真实人类作者及原 Seq，不进入公共聊天，也不增加消费游标。草稿按安装、操作者、Room、Assignment 和目标分别保存。目标已结束时不自动转投，需明确选择负责人；无活动服务时保留受阻反馈。旧 Assignment 的准确已提交消息回执仍可查询，新的旧目标消息被拒绝。

“查看执行活动”使用已有成员活动视图，返回原任务保留草稿。暂停／继续任务、暂停派发、暂停／继续协作、停止单项和结束协作调用原控制 owner；停止保持处理中直到原执行和原生责任结清、成员归档。重新安排已停止任务须显式解除其停止意愿，再创建新的 Assignment 和成员身份。

## 投影与更新

新增 human-only 的 `/v1/collaboration/options|preview|view`，复用现有账号 Call 和所选 TaskSource 的有界事实查询。preview 用于范围核对和进入任务视图；运行中的认领与事实维护仍归原 Runner，不增加 Scion SSE 或另一条浏览器轮询循环。任务链接由所选适配贡献，不在通用界面拼原生命令。

view 只返回冻结范围、公开 Assignment／Execution 投影、控制状态、角色名称与最近 100 条关联消息。已归档执行的读取状态保留原退役成员依据。普通交接的结构化执行正文在人的界面显示为交接说明；正文仍按原输入协议供 Agent 读取。服务端不返回 claim_ref、native run_id、fencing token、凭据或完整成员运行配置。

显式协作 Room 提交成功后发送原 UI updates 的 collaboration 失效信号，通过原资源调度器合并读取。消息提交同时失效该投影，以刷新原确认状态；重连和重进重新取得投影。页面显示最后核对时间，网络中断保留内容和草稿。读请求有 Room／视图代际保护，待确认写请求保留原目标和操作 ID，不随切换视图改投。

运行中成员归档的集成验证还覆盖了无共享 grant 的 worker：无撤销责任时不再尝试加载已退役成员的输入 reader。真正存在 grant 的撤销仍走原 owner。

## 验证

`TestCollaborationUIProjectionAndSupplement` 验证人类投影、错误目标、去重与正文冲突、原 Seq／待读取、敏感字段隔离、所选来源查询，以及归档后的准确回执和新旧目标拒绝。

`TestCollaborationUIBrowser` 是实际 Chromium＋HTTP＋Store＋Room＋MemberAgent／Backend 工厂的确定性集成；Hub 和模型为受控组件，不计真实平台／模型验收。桌面 1440px 与手机 390px 流程覆盖：

- 从普通 Room 发起，故意丢失创建响应，以原请求继续，只创建一个新 Room／认领意图。
- 准备独立 Workspace 并启动所选任务；服务端进展经 UI updates 自动出现。
- 定向补充仅在任务记录显示，公共聊天不出现该正文；故意丢失补充响应后仍重试原 ID／正文，不将新草稿静默重发或清空；待读取和草稿准确保留。
- 暂停／继续原执行；打开活动再返回；关闭面板、重新进入、短暂离线和页面重载后草稿仍在。
- 手机无横向溢出；停止等待结清并归档，不显示可继续旧执行的按钮。

浏览器和投影测试已通过 race；现有应用、辅助面板、导航及连接测试 267 项通过。原成员／恢复和共享输入回归也已通过。额外的原 UI updates 检查要求普通 Room 不增加协作帧；协作消息／读取确认才发布相应失效信号。完整 e2e、真实 Hub 写入和模型开发、完整多任务问答／依赖／交付产品、Linux 编码及日常服务升级不计入本次证据。

资源沿既有 resources.json、embed、recipe 和 manifest 检查。通用面板可以进入 core；原生任务链接实现仍随 Scion 贡献选择裁剪，没有新增 Scion 专属浏览器资源或团队文件。实际 core 与 Scion 单选的 selected/v1 本机 SDK 编译、嵌入资产／HTTP 字节、guidance 和依赖供应验证通过，证据位于 `.local/c4a-final4-core/summary.json`、`.local/c4a-final4-scion/summary.json`；这不是发行归档或 Linux 验收。

初轮资源构建与其他工作区写入重叠，源身份保护主动拒绝；随后从 `.local/c4a-resource-snapshot`／最终 `.local/c4a-final-source` 冻结副本重新核验。初轮浏览器暴露运行中 roster 的 Actor 绑定及无 grant 成员退役清理问题；当前工作区修正后完成流程与正常服务关闭，不把早期失败算作通过。

最终本地报告、日志和桌面／手机截图保存于 `.local/c4a-ui-evidence/`。资源候选以所列冻结源的实际编译输入为准；共享工作区中的其他独立变更不据此计为整体联合验收。

复跑入口：

```sh
TEAMX_COLLABORATION_UI_BROWSER=1 go test -race ./internal/room \
  -run '^(TestCollaborationUI|TestUIUpdate)' -count=1 -timeout=4m
go test -race ./internal/room \
  -run '^(TestCollaboration(Recovery|Members)|TestSharedInbox|TestMemberInputRetirement)' \
  -count=1 -timeout=4m
node --test internal/web/tests/web_app_test.mjs internal/web/tests/web_auxiliary_test.mjs \
  internal/web/tests/web_navigation_test.mjs internal/web/tests/web_update_connection_test.mjs
(cd build && go test ./recipe -count=1)
node scripts/check-packaging.mjs
```

Chromium 截图可通过 `TEAMX_COLLABORATION_SCREENSHOTS_DIR` 指定本地输出目录；未设置 `TEAMX_COLLABORATION_UI_BROWSER=1` 时跳过浏览器，不能把跳过计为验收。
