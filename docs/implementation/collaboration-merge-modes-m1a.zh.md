# M1a：子任务合入策略及启动合同

日期：2026-12-11。实现复核基于 `e273167` 及共享工作区实际修改，未把 HEAD 等同于全部验证源码。范围依据：[主方案 M1a](../COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)。

状态：M1a 已实施并通过阶段验证；核心、接口、兼容及相关 integration／race 回归通过。本记录只验收 M1a，不放行自动执行或日常部署。

## 实现与接入

- 协作核心定义 `SubtaskMergeMode`，合法值只有 `lead_review`、`auto`。新启动未选择时默认 `lead_review`；完整 policy 与短字段冲突、未知枚举及保存后的 v2 policy 缺少模式均拒绝。
- `Definition.EffectiveCodeMergeMode(task)` 统一读取冻结策略；普通子任务采用选择值，最终集成任务固定 `lead_review`。这个函数只给出策略，不授予执行权限。
- `collaborationSelection.subtask_merge_mode` 接入原 CLI JSON、HTTP plan／launch／create 和 startup 确认。执行依据仍只在 `Definition.CodePolicy`；没有新增运行时策略 owner。
- 预检摘要增加 `subtask_merge_mode`、`final_independent_verification`；`independent_verification` 表示普通子任务是否需要独立技术核验。两档都保留版本化 Review、最终独立核验及原目标授权语义，不包含部署。
- 自动动作及宿主推进尚未实现。即使任务、仓库、评审、准确目标保护和安全完成能力全都满足，`auto` 仍返回唯一新增阻塞 `automatic_subtask_merge_unavailable`。原预检门禁同时约束正式启动、卡片确认和公开 Runner 装配；不能复用严格流程的可用标记开启自动执行。
- 原会话 Agent 的 launch help、agent-guide 和 usage 指导明确：用户明确要求“自测后直接合入”时传 `auto` 和原 `source_seq`，没有明确选择时保留评审默认值；自动模式阻塞后应报告原因，不得改交付范围、账号、模式或启动 ID 绕过。

本阶段没有修改启动卡片组件。M1b 可消费新字段及 schema；旧前端省略确认字段时，后端保留原卡片选择。

## 持久格式与恢复

| 对象 | 历史格式 | 新格式及限制 |
| --- | --- | --- |
| CodePolicy | v1，无模式字段，始终严格评审 | v2，模式必须明确合法；不向保存后缺失的字段补默认值 |
| Definition | v2，仅接受 v1 policy | v3，接受合法 v2 policy；也可承载旧卡片原有的严格 v1 policy |
| 代码 Room config | v4 配合 Definition v2／policy v1 | v5 配合 Definition v3；旧外层格式不能嵌入新 policy |
| Startup | schema 1，保持原选择及严格语义 | schema 2，代码选择保存明确模式；原始输入保留用户／Agent 当时的参数 |

非代码及仅发布任务分支仍使用原格式，不得携带代码合入策略。新格式依赖旧构建已经存在的外层版本拒绝，不能只靠旧构建会忽略的新 JSON 字段。

读取和重试旧 Room 不写回或升级 policy。原 ID 重试的短输入若省略 policy，复用原请求中的冻结 policy，避免重新按新默认值生成。显式改成 `auto` 会被拒绝。旧待确认卡片不能切到 `auto`；其原确认流程可以继续，首次生成的策略保留 v1 严格语义，原卡片 schema 不升级。

确认仍沿原用户、源消息、成员、卡片版本及启动 ID 校验；通过预检后先保存 `accepted` 和最终选择，再进入远端准备。已接受卡片重试不能改变模式；等待中的卡片不能换 ID 或绕过确认。

本阶段只增加小型策略及启动字段，不改变 Execution、交付、动作依据或通知回执，因此没有提前引入 M2a／M3b 的持久记录。后续应在原动作中实现 `reviewed / automatic` 引用，不新增独立策略验收账本。

## 验证与证据边界

已通过：

```sh
go test ./internal/app/collaboration -run 'TestCodeMergeMode' -count=1
go test ./internal/room -run 'TestCollaborationMergeMode' -count=1
go test ./internal/app/collaboration ./internal/architecture
go test -race -tags=integration ./internal/app/collaboration ./internal/room -run '^(TestCode(MergeMode|Policy|Preflight|Services|Assembly|EntrySelected)|TestCollaboration(MergeMode|DefaultCodePolicy|StartupCard|EachCommandHelp|StdinHelp)|TestManagedScionLocalRejectionAndHelp|TestUsageSkill)' -count=1 -timeout=8m
go test -race -tags=integration ./internal/room -run '^TestCollaboration(MergeMode|StartupCard)' -count=1 -timeout=5m
```

协作核心全量测试通过（472.655s），架构检查通过（4.776s）；新增 Room 模式矩阵通过（39.074s）。相关核心 integration／race 通过（1.333s），Room 启动及兼容 integration／race 通过（146.099s）；最后收紧保存格式并统一确认默认解析后，最终 Room 模式与 startup 定向 integration／race 复验通过（50.711s）。`git diff --check` 通过。未执行全仓回归，不把上述范围外的并行改动算作本阶段验收。

核心矩阵覆盖默认／显式模式、完整／短字段一致性、v1 原样往返、新格式缺失／未知值、旧外层拒绝新 policy、最终任务固定评审、最终已有授权不重复索取及自动模式未接通拒绝。Room 矩阵使用真实应用装配、CLI／HTTP 及持久化 owner，远端事实由隔离 fixture 提供；覆盖策略一致性、自动拒绝无执行资源、旧配置重读与重试、新旧卡片确认、保存后格式损坏及同 ID／换 ID 边界。

初次既有启动回归出现 `TestCodeAssemblyConfigVersionAndLegacyIsolation: invalid snapshot`：该测试把普通任务分支 fixture 注入代码 policy，却保留 `delivery_mode=task_branch`。已将该 fixture 及相同用途的受管 CLI fixture 明确设为 `code`，继续保留生产校验，不放宽非代码范围。另一次 race 编译与并行展示测试的临时 `DeliveryHistory` 字段引用冲突；该 fixture 恢复使用现有 `DeliveryVersions` 后重跑。上述范围回归已全部通过。最终定向复验使用收紧后的源码；替换该修订前曾主动终止一轮过期的定向编译，未计作通过。

未执行真实模型、Hub 或浏览器旅程；没有以 fixture 证明自然语言选择、平台自动合入或完整启动 UI 已验收。M1b 负责启动选择交互，M2a／M2b 负责自动依据及驱动，M4 负责同一构建的完整旅程。

本轮未更新 Mac 或 Linux 日常服务，也没有提交本阶段代码或执行远端业务写入。
