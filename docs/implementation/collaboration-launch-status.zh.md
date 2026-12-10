# 协作 launch 原结果查询与部分结果

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 L2a；在已有 C1、L1a 工作区基础上实施。

## 已交付行为

来源会话可使用两个只读入口，二者互斥，不读取 stdin：

```sh
teamx collaboration launch-status --id ORIGINAL_LAUNCH_ID
teamx collaboration launch-status --source-seq ORIGINAL_HUMAN_SEQ
```

HTTP 使用 `/v1/collaboration/launch-status`，只接受当前执行绑定、`operation_id` 或 `source_seq`，不接受 launch 输入、另一个 Membership 或控制参数。服务验证当前来源 Room 的有效非 worker 成员、准确 Room instance、原 human 消息及其作者证据；已有 control initiator 也必须与原作者一致。来源不能查询其他 Room 的 launch，worker 不能取得该能力。execution credential 的原身份绑定和未知结果准入保持。

创建回执的纯读取与创建接续已拆开。原 launch 重试仍通过 `collaborationCreateReceipt` 核对冻结请求，再由 `createPreparedRoom` 接续初始化；新查询只读取既有 catalog／冻结配置、Workspace 记录及 control receipt，不调用创建、初始化、Workspace apply、control 写入或平台适配器，不打开目标 runtime。

按 ID 查询返回单个结果；按原消息查询返回 `launches`，最多 20 项，并显式返回 `truncated`。多个历史关联返回警示，保留每个原 launch／Room 引用，不任选一间、不合并、不清理。不存在或不可访问的 ID 不扩大读取范围；原消息合法但没有记录时返回空列表。

结果保留原成功响应的 `room` 和 `status`，增加 `launch_id`、`source_seq`、最小 Workspace／control 引用、`effects`、`blocker`、只读 `query.operation_id` 及 `next_action`。Room 的原始初始化错误不导出；不返回配置、定向正文、Session、凭据、进程参数或 claim handle。

- 初始化中／失败：`room_created`，使用静态初始化 blocker，不因查询完成初始化。
- Room 已就绪但没有 Workspace 记录：`workspace_not_reserved`。不推断此前仓库错误；新远端事实需显式 `plan`。
- 原 Workspace：投影 `workspace_running`／`workspace_failed`／`workspace_completed`，保留操作 ID、phase、静态 error code 和 config_committed；`commit_unknown` 的配置效果保持 unknown，须对账后再写。
- 原 control：投影派发启用、pending、人工暂停或结束；原 launch control ID 仅在 receipt 存在时返回。暂停／结束仍由原 human control 流程管理，派发准入不表示任务完成。

launch 的错误也附带原结果。已核实 Room 创建时，原 HTTP 错误信封增加 `outcome=partial` 和 `launch`；CLI 错误保留该结构化结果、阶段、原操作 ID 和原诊断。未能核实的结果标为 unknown，不能声称未执行；提交未知保留原保护，不自动换 ID 重试。失败响应可显示当次验证得到的仓库 reason；之后的纯查询只显示耐久证据，不额外保存 launch journal。

实际 CLI 帮助及本地帮助投影继续使用同一固定操作描述；公共 Agent guide、usage Skill 和发起说明同步推荐来源查询，保留 overview／Assignment status／human control 的角色区分。

## 验证

`collaboration_launch_status_test.go` 经过真实 CLI parser、execution credential、隔离 HTTP 服务及原创建／Workspace／control owner，覆盖：

- 初始化前中断、初始化失败且目录不可用：反复查询保持 catalog、配置／目录、原生 fixture 文件内容和修改时间不变，不新增 runtime／Call／Workspace 操作；显式原 ID 恢复仍完成同一个 Room。
- 空库在 Room 创建后的验证失败：CLI 保留 partial、准确阶段、Room 引用及 repository_empty；纯查询不重试仓库，fixture 在测试外显式换为可用基线后，原 ID／输入继续到 dispatch_enabled。
- 同一消息的两个历史 launch：分别列出并警示；无自动选择或去重。验证非法参数、原消息缺失、过期 epoch、伪造 Membership、跨 Room 执行绑定和无关来源拒绝。
- 原生 clone 失败、有效的中断 running 记录、commit_unknown、manager 重启：查询保留原 Room／Workspace 引用、失败或未知状态，不创建新 owner／runtime 或原生调用。
- 人工 pause_dispatch／end 后查询及原 launch 重放仍保留原控制；worker 查询拒绝。已知 task 错误、提交未知和原始私有错误经 HTTP 包装后仍保留 partial，并过滤私有正文。

已通过协作核心包、公共 Skill 和架构边界测试、e2e 标签编译，以及最终快照的 L2a／原 launch／帮助／角色定向 race 回归（24.340 秒）。最后补充来源目录的无修改断言后，初始化查询与原 ID 恢复单独 race 通过（3.981 秒）。

```sh
make test TEST_PACKAGES='./internal/app/collaboration/... ./internal/platform/tool ./internal/architecture'
make test-e2e-check TEST_PACKAGES=./internal/room
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaborationLaunchStatus|TestCollaborationLaunchPartial|TestCollaborationLaunchError|TestCollaborationConversation|TestCollaborationStdinHelp|TestCollaborationEmptyRepository|TestCollaborationSourceRole'
```

扩大范围 race 使用以下命令，运行 254.828 秒后有一项失败，其余项未报告失败，不能记为整组通过：

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaboration|TestScionWorkspace|TestPreparation|TestScopedHelp|TestAPIDiagnostics|TestUsageSkill'
```

失败为 `TestCollaborationConstraintsRequireSettledPauseAndHumanSource` 的 manager cleanup：关闭测试服务时读取某 worker 的 `agent.json` 得到 `no such file or directory`。该场景测试补充约束、旧身份停止和新身份启动，不调用来源 launch／launch-status；本次没有修改该测试或其执行／关闭 owner。此失败暂未稳定复现，不能据此宣称已经修复或确认是既有缺陷。下面的同项独立 race 连续 3 轮通过（19.342 秒），保留扩大回归的失败记录：

```sh
go test -race -tags=integration ./internal/room \
  -run '^TestCollaborationConstraintsRequireSettledPauseAndHumanSource$' -count=3 -timeout=2m
```

未执行浏览器或真实 DSH；`git diff --check` 通过。

## 边界

L2a 保持原创建顺序，不增加仓库预检或同来源跨 ID 去重，也不引入 schema 7。仓库预检前移属于 L1b，跨 ID 防重复属于 L2b，浏览器及真实 DSH 组合验收属于 L3；本地组件和隔离 subprocess 证据不替代这些门槛。本次不初始化正式仓库、不恢复历史失败操作、不清理历史 Room、不更改运行配置或部署服务。
