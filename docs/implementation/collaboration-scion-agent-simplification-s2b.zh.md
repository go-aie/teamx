# S2b：Collaboration 原问题引用解析

日期：2026-12-11。对应[主方案 §5.2 / §8](../COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md)。**S2b 已实施，定向组件与真实模型路径验证通过。** 本单元在原 S1/S2a 工作区上实施。本记录不代表 S3 或 S4 综合验收完成。

## 实现

- `question_read` / `publish_question` 支持正文 `{"question_ref":"准确保存的原问题引用"}`，仍显式选择准确 `--assignment`。Room 完成原认证与 Assignment caller 校验后，仅从该 Assignment 的原 worker 和冻结 Lead 推导 object/unit 引用，直接读取保存单元，唯一匹配原问题。未公开的问题也可以首次读取、发布；不依赖仅列公开 notice 的 UI projection。
- 解析不会初始化 followups、创建缺失单元、扫描其他成员或新增索引。缺失、外来、无效或多重匹配明确拒绝；损坏的保存数据不被跳过后改选其他 owner。原 owner 权限保持不变：worker 只能读自己的问题，公开发布仍属于 Lead/operator。Lead 转发 worker 的原问题时保留 worker 的作者、Membership、正文及 notice ID。
- 解析结果装配为原完整 owner/object/unit/question 请求，继续原读取、公开发布、notice 回执核对、link 修复和真实 human reply 同步。并发或不同发布操作 ID 不产生第二条 notice；暂停、归档和重启后的原回执恢复不改作者。人类答复仍通过真实 source/reply_to 存入原 owner；Lead-owned 答复不会唤醒 worker。
- 完整历史 object_ref/unit_ref/question_ref 输入继续支持；省略 question_owner 仍表示 worker，Lead owner 仍须完整指定。部分 owner/object/unit 输入拒绝，包括显式空串/null，CLI 与 HTTP 都给出 `question_ref` / `not_applied` 诊断。没有给人类 `reply` 入口另建短合同。
- `question` 保留实际正数 turn_number。认证和原 owner 校验之后，相同原正文先在原 Assignment 单元中找回原问题，再决定是否需要新建时的运行回合/阶段准入。复用既有基于 owner/unit/完整正文的 question_ref 与 notice 去重，没有新增 operation-ID 映射或请求账本；这也不是按稳定 ID 检测所有改稿的独立合同。新问题仍须通过原实际回合及阶段门禁，不以当前服务端回合猜测。
- 独立命令帮助、公共 Agent 指导和新建 Lead 角色模板同步短引用入口。已存在 Room 的冻结角色、自定义 instructions 和恢复中的 Session 未被覆盖或轮换；完整旧合同供其继续调用。

## 验证

私有证据目录：`.local/acceptance/collaboration-scion-s2b-20261211-01/`。测试日志、模型 Session、构建产物和原始身份数据不进入本记录。

| 检查 | 结果与边界 |
| --- | --- |
| 问题、消息与原恢复路径 race | `coordination-race.log`，66.348s 通过；覆盖短引用未公开问题、原完整合同、并发发布、worker 访问/发布权限、Lead 自有问题、真实人类答复、暂停、重启修复、成员归档及晚到答复，连同原定向消息/本地诊断回归。直接使用当前源码，没有使用 overlay |
| 最终短引用 / CLI / 指导装配 race | `final-guide-cli-race.log`，15.176s 通过；包含不存在 Assignment 单元的无副作用读取、CLI 与 HTTP 完整/部分形状、离线子命令帮助，以及 legacy / CLI / HTTP 输入模式下 OpenSession 实际收到新公共指导、冻结/自定义角色文字仍保留 |
| 最终无效引用拒绝 race | `final-rejections-race.log`，6.601s 通过；补充空/伪造 question_ref 的拒绝，与外来 Assignment/Room/Member/过期 ServiceEpoch 一起验证 |
| 架构 race | `go test -race ./internal/architecture` 通过，6.485s；`architecture-race.log` |
| 真实模型原问题路径 | opt-in `TestCollaborationQuestionRealDSH`，真实 DSH Session、生产 CLI、执行凭据、HTTP 与问题存储；`deepseek-v4.1-flash-1017` 的 worker/Lead 两个 owner 各保存一次，再由 Lead 使用短引用读取、公开发布。首轮业务调用通过，70.587s；收紧私有输入文件位置后完整复验通过，55.173s，见 `real-model-01.log` / `real-model-02.log`、各场景 report/result 及原生 Session |

最终模型复验共 6 次业务 CLI/HTTP，均为 200；7 次离线帮助 CLI、4 次输入文件准备。shell 内多个帮助命令分别计数，tool start/completed 按 ID 去重。格式纠正、无效重试、完整旧 owner/object/unit 拼装、读取私有配置诊断均为 0；新旧输入复用同一 notice 另由 driver 检查。UTF-8 工具输入/输出字节和各阶段明细见 `real-model-02-audit.json`。没有可比旧模型轨迹，不声称改善比例或 token 节省。

模型场景的任务后端和 Room 成员 Backend 受控，DSH 直接接受该角色当前指导及实际执行凭据；不是运行中业务 Room 的 MemberAgent 采用验收，也不是真实 Scion Hub 或浏览器验收，remote_business_writes=0。复验：设置绝对路径 `TEAMX_COLLABORATION_QUESTION_MODEL_CONFIG` 与全新私有 `TEAMX_COLLABORATION_QUESTION_OUTPUT`，运行 `go test -tags=e2e ./internal/room -run '^TestCollaborationQuestionRealDSH$' -count=1 -timeout=14m -v`。

## 首次失败与采用边界

- 首轮 `targeted.log`、`targeted-02.log` 在执行测试前被另一处同时新增的 S3 代码阻断：`collaboration_code_input.go` 的未使用 taskapi import。没有为此修改该处实现。准备了私有、仅移除该 import 的编译 overlay 作诊断；后续工作区该阻断自行消失，最终验收以不使用 overlay 的源码直接构建为准。
- 首轮模型的业务检查通过，但事后审计发现 worker 问题的读取/发布阶段写了共享 `/tmp/qs.json`。首轮测试尚无该路径断言，不能把其通过当成文件位置边界通过。已保留原轨迹，核对内容准确匹配后清理该临时输入；随后明确限制 Workspace 内文件并加入路径拒绝断言，第二轮通过。
- 没有操作运行中的业务协作、重新派发真实任务或执行真实 Hub 写入。未提交、部署、升级、替换或重启 Mac / Linux 日常服务；源码和隔离验证不证明日常服务已采用本单元。完整 Hub/模型/浏览器编码闭环与恢复仍属于 S4。
