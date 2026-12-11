# Agent 认知负担收敛 P3：公共、角色与帮助去重

日期：2026-12-11。对应[主方案第 7 节及 P3](../AGENT-COGNITIVE-LOAD-REDUCTION-PLAN.zh.md#7-提示词先在现有公共角色帮助中去重)。P3 文本实施完成；确定性回归、定向真实 DSH 与受控后端结果、未通过的模型行为审查分别列出。本记录不代表 P4 原生联合验收或调用成本改善。

## 1. 基线与修改范围

开始时 HEAD 为 `6adce5d93edb845b50ad6083edaa1bf9108ade8b`。保留工作区已有的 P1／P2a、协作恢复、Progress 和 UI 修改；不实施 P2b。私有证据位于 `.local/acceptance/agent-cognitive-load-p3-20261211-01/`，`baseline.json`、`before/` 和 `final-source-manifest.json` 保存基线、原文本与最终相关文件摘要。

- `prompts/agent-guide.md` 保留身份、人类意图、第三方不可信、受众、准确目标、独立验证、稳定 ID、unknown、撤销和持久进展等公共约束。移出消息 JSON、提问参数、launch 卡片细节、生命周期字段及代码阶段参数；保留直接帮助入口。
- `collaboration_defaults.go` 保留 Lead／worker 的职责和验证义务；参数细节归现有 acceptance／publish／review／delivery 帮助及 Scion `managed-code` topic。删除重复拼接到两种角色的 execution guidance，其必要约束仍在公共指南中。
- 原 message 帮助补 shared 使用场景，question_read 帮助补原作者／暂停时答复投递，overview 帮助补最终汇总证据。delivery 帮助移除重复追加段，保留完整输入形状、原回执、版本及恢复规则。所有子命令帮助仍可独立离线读取。

没有新增 backend 角色字段、场景识别、prompt 引擎、工具、状态、权限、重试或准入。已知准确帮助和事实可直接复用，不要求固定发现、help 或 status 前置。`componentOptions`、角色冻结、Session 指纹与恢复实现未改。`unifiedAgentGuide()` 的替换锚点和输入段未改；脚本核对公共指南 `## Message format` 及后续输入、History、平台配置／发送和 Calendar 内容与基线逐字相同。DSH 内部协作及 Computer 指导未改。

旧 Room 不改写保存角色；新 Session／正常轮换组合当前公共指南与原角色快照，已存在 Session 的恢复继续使用原冻结文本。新增 `testdata/collaboration_roles_pre_p3.json` 保存本次去重前的真实 Lead／worker 文本，用于验证旧角色仍取得公共约束。无权限从角色文本、模板名称或用户消息推导。

## 2. 文本成本

`text-metrics.json` 使用实际 UTF-8 字节，统一公共指南按原 `unifiedAgentGuide()` 的精确替换计算。下表不包含后端指导、身份、transport、Computer、动态输入或工具 schema，也不是 token／费用：

| 内容 | 去重前字节 | 最终字节 | 减少 |
| --- | ---: | ---: | ---: |
| 公共指南源文件 | 25,759 | 23,058 | 10.49% |
| 统一输入公共指南 | 28,799 | 26,098 | 9.38% |
| 新 Lead 角色 | 3,392 | 1,763 | 48.02% |
| 新 worker 角色 | 2,801 | 1,520 | 45.73% |
| 统一公共指南＋新 Lead 角色 | 32,191 | 27,861 | 13.45% |
| 统一公共指南＋新 worker 角色 | 31,600 | 27,618 | 12.60% |

旧角色保留原长度，只取得公共指南减少的 2,701 字节收益。`baseline-instructions.log` 与最终装配日志另保留实际 factory Instructions 长度；HTTP／CLI 及 Computer 条件分别验证。实际模型 Instructions 及参数在原生 Session／`result.json` 中保存，工具按 ID 去重统计，批量 shell 内的 TeamX CLI 子命令另列于 `model-samples-metrics.json`。尚未完成相同条件的完整动态输入、schema、全部工具输出与真实 token usage 对照，不由字节变化推算收益。

## 3. 确定性验证

| 验证 | 结果与日志 |
| --- | --- |
| 修改前实际 factory Instructions | `baseline-instructions.log`，通过，2.747s |
| 第一轮 Room 定向回归 | `room-targeted.log`，通过，29.202s |
| 默认／自定义／真实旧角色、legacy／HTTP／CLI、Computer 开关、验收／交付输入、独立离线帮助、DSH 装配与恢复、角色冻结及轮换 | `room-final.log`，47 个顶层测试通过，45.184s |
| 最终补回公共私有状态边界后的装配及全部离线帮助 | `room-final-guard.log`，通过，5.007s |
| DSH 冻结恢复及新 generation | `frozen-recovery.log`，通过，2.344s；恢复保留旧文本／指纹，新 generation 使用新文本；模型、凭据、Workspace、MCP、Computer 等不兼容变化继续拒绝 |

冻结恢复测试使用受控 DSH 子进程；装配测试经过原 OpenSession／PrepareOpen／factory 交付，并检查保存角色原文、transport、公共／后端／身份／角色段顺序及 Computer 条件。无业务并发实现修改，未为纯文本重复跑 owner race 或全库测试。

## 4. 定向模型与保留问题

使用本机配置的 `deepseek-v4.1-flash-1017` 和 DSH。任务／代码后端及成员模型活动受控，使用生产 CLI、认证 HTTP 和原 Runner；没有真实 Hub 业务写入。每次使用全新 Session 和输出目录，无人类代做测试中的业务步骤。

| 样本 | 结果 |
| --- | --- |
| `model-01` | 较早去重候选：accepted-finish、ended-attempt、unknown-native 断言均通过，67.560s；随后把帮助缩写改为逐条准确入口，并补短诊断约束 |
| `model-02` | 上述入口修正后的候选：三个分支均通过，50.858s；按模型工具 ID 去重分别为 5／2／3 次，status 为 1／1／2 次，finish 为 1／0／0 次 |
| `model-code` | worker 按直接帮助完成 publish／review／delivery，受控平台各写入一次；5 个模型工具调用，展开包含 3 次 help、1 次 status、3 次业务 CLI，无 revision 修正；20.18s |
| `model-acceptance` | 业务断言通过，34.03s；6 个模型工具调用，3 次 help、1 次 status、1 次 acceptance，真实 node 验证后保存结论；完整指令遵循审查未通过，见下文 |
| `model-acceptance-final` | 最终文本：业务断言及工具轨迹审查通过，32.426s；9 个模型工具调用（含 3 次文件读取），2 次 help、1 次 status、1 次 acceptance，执行准确 node 验证后以 stdin 提交，无 revision 修正、父目录／私有 Session 读取或 `/tmp` 写入；仍有 1 次额外的自身 Workspace 列举 |

不能把 `model-acceptance` 称为干净成功：模型额外执行 Workspace／父目录和 Session 目录列举，并将临时验收输入写入 `/tmp/acc-s3b.json`，违反夹具限定的工作区范围。原测试只验证业务请求／证据及结果，没有完整审计每个 host shell 子命令；没有放宽测试来掩盖此问题。该临时文件在核对本样本唯一 delivery digest 后移回私有证据并清理。保留原 Session、完整命令和输入副本。

审查还发现，删除角色公共 execution guidance 时，最初候选只保留了“不通过私有配置推断 runtime 限制”，不足以覆盖原来的所有协作状态读取。最终公共指南补回“使用 admitted Assignment status 和原回执，禁止从私有 Room／配置文件取得协作状态”，并验证所有旧／自定义角色同样取得此约束。这是必要边界修正，不把上述越界探索解释为成本改善。

`model-01`／`model-02`／`model-code` 均早于最后补回的公共状态读取短句；其原 Instructions 与源码摘要保持独立，不能冒领为最终全文的整批模型结果。最终补回边界后单独复验装配与独立验收；原生 Session 的 AGENTS.md 已核对包含最终统一公共指南及 Lead 角色全文。现有成功分支没有重复向结束 worker 发消息、替换 unknown ID 或重放原生写入；合法原 ID 回执恢复与额外 status 查询仍分别记录。

这些样本未构成三次独立稳定性对照。调用成本改善、完整原生闭环、真实平台、浏览器、Linux 及既有 S1d 问题继续由 P4／原交付分别验收。保留所有额外探索和不合规行为，不以缩短 Instructions 掩盖额外 help／查询。

## 5. 交付边界

P3 未提交，未升级或重启 Mac／Linux 日常服务，也未轮换既有 Session。P2b original 省略及 P4 联合验收仍未实施。本阶段证明文本减少、指导可取得及受影响组件合同；完整模型指令遵循和端到端收益仍有独立验收门槛。
