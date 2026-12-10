# 协作仓库验证与命令诊断

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 L1a；基于 HEAD `86931e4` 加已有工作区修改。

## 已交付行为

- Scion 仓库验证保留具体原因。成功读取完整的空分支列表才报告 `repository_empty`；目标不存在为 `branch_not_found`，目标没有有效 `c1...` changeset 为 `branch_without_changeset`。仓库身份变化、归档／删除、错误 schema、无效 JSON、缺失／null 分支列表、截断及读取失败分别诊断，不能把失败当成空库。
- Workspace 适配器不再把所有验证错误降成 `ErrRequest`。已核实的仓库／分支前置失败返回 HTTP 409；账号身份变化、经结构化错误信封核实的权限拒绝保留 HTTP 403；超时、取消、CLI 不可用和其他读取失败保留已知 reason。原始因果链可由 `errors.Is/As` 核对。
- 验证具有 15 秒总预算及 64 KiB 响应限制。沿原 isolated runner、进程树取消／物理结清与 Call 执行；失败 stdout 只在有界错误载荷中供原生信封分类，stderr 仍丢弃，未校验输出不进入 HTTP／CLI 文案或持久记录。缺分支提示只显示经过限长及字符校验的分支标签。
- 非负责人调用 `overview` 返回 `reason=not_collaboration_lead`，保持 HTTP 403，并解释角色边界。`status` 缺 `--assignment` 在 CLI 请求前明确拒绝，直接 HTTP 在身份检查后返回 `missing_assignment`／400；launch ID、Room ID 和 Assignment ID 不混用。
- `plan`、`launch`、`overview`、Assignment `status` 有独立帮助；实际 CLI 和 `cli_help_views.go` 使用同一份固定操作正文。完整 TaskRef 展开 `provider`、`instance`、`scope`、字符串 `native_id`；plan／launch 给出 stdin 示例。`--input FILE|-` 继续只读文件或 stdin，误传内联 JSON 时明确提示，缺失文件错误不回显私有路径。
- 公共 Agent guide、usage Skill 与协作发起记录引用实际子命令帮助，明确任务读取不证明仓库基线就绪、空库初始化需要授权，以及失败后应保留原 launch ID／输入。没有提前发布 `launch-status`、`plan.launch_input` 等后续能力。

本阶段保持创建顺序和原 writer／Workspace／dispatch owner。空库 launch 仍可能已经创建关联 Room；错误没有声明 `outcome=not_applied`。只读原结果查询属于 L2a，创建前预检属于 L1b，同来源跨 ID 去重属于 L2b。

## 验证

`repository_test.go` 覆盖真实判定函数的空库、缺分支、无 changeset、仓库身份、schema／JSON／空载荷、截断、权限信封及退出码一致性、超时／取消／不可用、私有正文隔离与因果链。既有 canonical changeset 校验继续保留。

`workspace_scion_integration_test.go` 沿真实账号绑定、隔离原生 subprocess 和 HTTP handler 核对状态码及 reason；失败不修改配置／Workspace 操作、不克隆且不泄露 stdout／stderr 正文。只替换远端事实，不使用正式账号或仓库。

`collaboration_diagnostics_test.go` 从帮助正文提取 plan／launch 的 stdin JSON 和 argv，以合法 fixture 值替换占位符，经过实际根 CLI parser、execution credential 和隔离 HTTP 服务，验证准确任务根及 `dispatch_enabled`。另外覆盖来源会话角色拒绝、直接 HTTP Assignment 缺参、错误输入方式、离线帮助以及空库失败仍保留一间已创建 Room、无 Workspace 操作／clone、Call 已结清的边界。

已通过：新增组件／隔离场景、Scion 与所有内置平台／平台贡献／公共 Skill／架构边界的默认测试，以及下面的协作、Workspace、preparation、离线帮助、错误安全和 usage Skill race 回归（231.427 秒）。覆盖原 launch 重放、human pause 保留、Workspace 失败重试／重启／账号轮换、进程取消及结清；没有修改原创建／派发状态机来规避断言。

```sh
make test TEST_PACKAGES='./internal/platform/scion ./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/platform/tool ./internal/architecture'

make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaboration|TestScionWorkspace|TestPreparation|TestScopedHelp|TestAPIDiagnostics|TestUsageSkill'

make test-e2e-check TEST_PACKAGES=./internal/room
```

e2e 标签编译检查通过，未执行浏览器或真实 DSH。`git diff --check` 通过。最后只将通用 Workspace 的恢复提示改为“原 operation ID”并补上分支标签脱敏断言，Scion 包定向复验通过。

## 验收边界

本次不初始化真实仓库、不清理历史部分 Room、不恢复原失败操作、不修改运行配置或部署服务。模型、浏览器、真实平台和安装升级的组合验证按 L3／C4 后续门槛执行；本地诊断及模拟平台合同不替代这些证据。C1 已记录的仓库选择权限既有回归不在本阶段范围内。
