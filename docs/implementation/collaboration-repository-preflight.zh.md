# 协作仓库预检与就绪状态

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 L1b，在 C1、L1a、L2a 已有工作区改动之上实施。

## 已交付行为

新建协作在原 human 来源、成员、账号及任务范围检查后，先从来源 Room 执行有界只读仓库预检，再进入原创建锁复查并创建关联 Room。不创建临时 Room，不预留 Workspace、不克隆、不获取任务 claim，也不初始化远端仓库。

仓库检查复用所选平台的 `WorkspaceApplication.Verify`，与创建后的 Workspace 验证共用 `verifyWorkspaceRepository`。Scion 的 `InspectRepository` 共享原有读取和判定，返回实际分支及有效 changeset；原 `VerifyRepository` 继续用于 Workspace 最终准备。预检使用原账号解析、隔离凭据和进程 runner／Call 跟踪；固定账号在每次原生读取前及检查完成后复查。远程 I/O 在管理锁外，整个验证最多 45 秒，Scion 原生读取另受原查询预算约束；输出继续有界、错误不回显原始 stderr。

`plan` 和 human `preview` 保留原来的 `root`、`tasks`、任务 `observed_at`，另返回：

- `task_readiness=ready`：任务范围已成功读取。
- `repository_readiness.status=ready`：包含所检查的 provider、repository、branch、changeset 和观察时间。
- `repository_readiness.status=blocked`：保留已知任务事实，并返回静态 `blocker.code/reason/message/field/hint`。不把权限拒绝、读取失败、错误 schema、超时或取消当作空库。

readiness 是当前观察，不是授权、冻结快照或免复查凭证。仅发现连接的 `plan {"source_seq":N}` 仍沿用原 options 响应，不声称已检查仓库。

新 launch 的空仓库返回 HTTP 409、`reason=repository_empty`、`outcome=not_applied`，附带原 launch ID、`launch.failed_stage=repository_preflight` 及三项 `effects=not_started`，不留下新的 Room／Workspace 记录。其他预检失败保留原 HTTP 类别和安全诊断。CLI 保留这些结构化字段。未被接纳的预检失败没有持久 launch 回执，按来源查询返回空列表；消除 blocker 后可使用原 ID 和原输入再次提交。

同 ID 已有 Room 时，先沿原创建回执核对和恢复，不让新的预检把已有 Room 误报为未执行。创建后仍执行原 Workspace 验证及实际准备时的最终检查；预检后仓库失去基线或原生账号变化会被拒绝，返回已有 Room 的 `partial`。L2a 的纯读取 `launch-status` 继续准确显示已有阶段，查询不重试仓库，也不接续创建。原 Workspace、claim、dispatch、人工 pause／end 及未知提交保护保持原 owner。

实际 CLI 帮助、同源帮助投影、公共 Agent guide 和 usage Skill 已同步 readiness 与预检结果的含义。普通通知配置及不依赖工作副本的工具不增加仓库基线前提。

## 验证

隔离服务测试使用实际 CLI parser、execution credential、HTTP、原创建／Workspace／control owner 和 Scion 原生 subprocess fixture，覆盖：

- 默认分支名为 `main`、完整分支列表为空时，plan 保留任务事实并报告仓库 blocker；首次 launch 在创建前拒绝。
- 正常基线、缺默认分支、无有效 changeset、仓库身份不符、权限拒绝、错误 schema、读取失败分别分类；不泄露 fixture 私有输出。
- 预检不改变 catalog、来源 Room 文件／配置或 runtime 数量，不新增 Workspace 操作／clone／claim，Call 结清。为排除原消息触发的背景 Agent 写入，文件不变断言前显式暂停并结清测试来源成员。
- 预检后测试显式移除基线或改变原生账号，创建后的验证拒绝，并保留可查询的部分结果。
- 旧部分 Room 在仓库为空时仍返回原 Room；测试外显式建立可用基线后，原 ID／输入可沿原 owner 接续至 dispatch_enabled，保留人工暂停／结束行为。
- 首次空库预检未接纳时，按来源查询无记录；测试外显式建立基线后，同一 ID／输入只创建一个 Room 和一个 Workspace 操作。
- 超时及取消保留因果链和独立 reason，验证有截止时间且不持有管理锁；实际仓库读取子进程阻塞后，取消／超时均在预算内结清 Call。Scion 原读取测试继续覆盖响应上限、截断、CLI 不可用及严格 schema 判定。
- 非预期本地错误仍保留 `errors.Is/As` 因果链，但错误正文／路径不进入 plan blocker、CLI 或 HTTP 错误文本。

已通过相关核心包测试和 e2e 标签编译：

```sh
make test TEST_PACKAGES='./internal/platform/scion ./internal/app/builtinplatforms/scion ./internal/app/platforms ./internal/app/collaboration/... ./internal/platform/tool ./internal/architecture'
make test-e2e-check TEST_PACKAGES=./internal/room
```

最终 L1b 定向 race 回归通过（29.894 秒），包含真实 parser／HTTP、原部分结果恢复、帮助及缺失 Workspace 能力保护：

```sh
go test -race -tags=integration ./internal/room \
  -run 'TestCollaborationPlanRepository|TestCollaborationLaunchRechecks|TestCollaborationRepositoryPreflight|TestCollaborationEmptyRepository|TestCollaborationLaunchPartial|TestCollaborationLaunchPreflightRetry|TestCollaborationStdinHelp|TestSelectedWorkspace' \
  -count=1 -timeout=2m
```

首次扩大 race 回归运行 268.980 秒后失败，另一次定向 race 运行 31.923 秒后报告夹具竞争，不能记为通过。已定位并修正测试设置：替换 access 配置和 catalog 时使用原管理锁；移除 Workspace 的缺能力组合同时移除依赖它的 TaskSource。成功派发后的 Call 数量断言也已收窄，因为 dispatch owner 可以合法开始读取；预检失败／取消时的零 Call 断言继续保留。以上仅调整测试夹具和断言，不放宽产品的生命周期或缺能力拒绝。

最终扩大 race 回归通过（261.033 秒）：

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaboration|TestScionWorkspace|TestPreparation|TestSelectedWorkspace|TestScopedHelp|TestAPIDiagnostics|TestUsageSkill'
```

共用夹具的其余平台引用／飞书使用方定向 race 通过（13.771 秒）：

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestSelectedReference|TestSelectedLark'
```

`git diff --check` 通过。以上是本地组件／隔离服务和原生 subprocess fixture 证据，未执行浏览器或真实 DSH。

## 边界

本次不包含 L2b 同来源跨 ID 去重、L3 浏览器／真实 DSH 组合验收、L4 plan 输入便利投影或 schema 7；不将本地 fixture 证据当作真实平台或部署验收。未修改运行配置、初始化正式仓库、恢复历史失败操作、清理历史 Room 或升级服务。
