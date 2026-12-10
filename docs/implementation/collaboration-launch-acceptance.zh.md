# 协作发起链路组合验收

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 L3，基于 HEAD `86931e4` 及已有 C1、L1a、L2a、L1b、L2b 工作区实施。验收使用隔离存储、受控 Scion 及真实 DSH；没有使用日常 Room、初始化正式仓库或部署服务。

## 本次增量

新增 `TestCollaborationLaunchRealDSH`：使用配置中同一个默认模型，对正常库、空库各执行三次独立 DSH／ACP Session。每次建立独立来源私信、原 human 消息与 execution credential，通过生产 CLI／HTTP 调用真实 TaskSource、仓库预检和耐久创建／Workspace／control owner。Scion 原生子进程及平台 HTTP 返回合成事实，不访问真实 Hub。输入只提供原人类请求、准确 source seq 和已观察的账号，不预先拼装 launch JSON。

测试保存模型工具轨迹、脱敏 HTTP 请求、公开反馈和结果报告，并检查：plan 可读；原 root／integration 不被替换；launch ID 和已提交输入保持不变；没有 JSON 类型猜测、角色入口误用、二进制扫描或 probe；空库不创建 Room／Workspace／clone，模型能解释缺少基线；正常库仅创建一间 Room、一个 Workspace 操作，最终为 `dispatch_enabled`，原 Call 已结清。模型可以直接采用 launch 返回的完整成功回执；`launch-status` 的纯读取另由明确查询及隔离恢复矩阵验证，不要求成功响应后机械再查一次。

新增 `TestCollaborationLaunchBrowser`：使用生产页面、真实管理 HTTP／原生子进程和受控执行后端，分别运行正常库与空库。空库的 `default_branch` 仍为 `main`，但完整分支列表为空；任务 preview 可读且 repository readiness 明确 blocked，首次创建被拒，catalog、clone 和 claim 不增加。随后由测试代码**显式**建立模拟基线，再继续原创建；正常和空库两例均在服务已保存 Room 后丢弃一次创建响应，沿相同 ID／输入核对重试，只新增一间 Room。最后实际开始单任务，再通过原停止 owner 归档结清。桌面和 `390×844` 视口截图保留在私有输出目录；移动视口不代表实体手机验收。

首轮真实模型暴露了原帮助遗漏的字段类型：`branch_scope`／`operation_scope` 只有名称，导致模型猜成字符串，随后改 payload 重试；另一次把集成任务替换为 root。现有共享 launch 示例已补足两个字符串数组及默认值，正文明确准确 root 与最终集成任务的区别、默认 `task/*`／`publish-task-branch` 与不可猜权限名称。公共 Agent guide 和 usage Skill 同步引用该合同。原帮助示例继续经真实 parser、execution credential 和隔离 HTTP 验证。没有增加 L4 投影或新产品入口。

## 分层证据

| 验收层 | 覆盖与证据 |
| --- | --- |
| 仓库事实及失败分类 | `TestCollaborationPlanRepositoryReadinessAndLaunchPreflight` 覆盖正常、空库、目标分支缺失、无 changeset、错误 schema、仓库身份变化、权限拒绝和读取失败；`TestCollaborationRepositoryPreflight*` 覆盖超时／取消及真实子进程 Call 结清；底层 Scion 测试保留原诊断与脱敏验证 |
| 创建前／创建后恢复 | `TestCollaborationLaunchPreflightRetryAfterExplicitBaseline` 验证创建前未接纳后用原 ID 继续；`TestCollaborationLaunchPartialErrorAndOriginalRecovery` 验证已有 Room 的 partial、纯查询及原 ID 恢复；`TestCollaborationLaunchRechecksRepositoryAfterPreflight` 验证预检后的仓库／账号变化仍被最终检查拒绝 |
| 中断、重启与只读 | `TestCollaborationLaunchStatusPendingInitializationIsReadOnlyAndRecoverable` 检查初始化中／失败时反复查询的目录、文件内容与 mtime、runtime、Workspace、Call 不变；`TestCollaborationLaunchStatusWorkspaceFailureRunningAndRestart` 检查原 Workspace 和重启；`TestCollaborationLaunchIntentPendingReservationAndRestart` 检查原创建 owner 接续 |
| 去重及来源权限 | `TestCollaborationLaunchIntent*` 检查同消息并发换 ID、原锁内复查、新 human 消息、历史多候选和 pause／end 保留；`TestCollaborationLaunchStatusSourceSearchAndAdmission` 及来源角色测试保留无关来源、worker 和 control 准入限制 |
| 原执行／结清 | 扩大 race 回归包含原成员、单任务执行、恢复、人工 pause／end、claim 释放、工具准入和 Workspace 测试；不以新的启动成功回执代替执行完成 |
| 浏览器 | 正常库／空库 → 显式模拟基线 → 原创建重试 → 响应丢失 → 同 ID 恢复 → 单任务开始／停止结清；桌面与移动视口 |
| 真实模型 | 同一个配置模型，正常库与空库各三次独立 Session；正常库验证启动准入及反馈，空库准确解释并停止；不代表真实平台或真实代码交付 |

最终真实 DSH 验收通过（91.26 秒）：同一模型 `deepseek-v4.1-flash-1017`，正常库和空库各三次，六次均通过；正常库三次都使用原 launch-status 确认，空库三次均准确说明基线缺失并停止。独立浏览器两例通过（41.67 秒），并目视核对阻塞桌面及同步后的移动任务详情。最终证据目录为本地 `.local/collaboration-launch-acceptance-20261210-complete/` 与 `.local/collaboration-launch-browser-20261210-verified/`。

核心协作、Scion、tool 与 architecture 包测试通过；`e2e` 标签编译检查通过。扩大 race 回归通过（305.329 秒），覆盖本节列出的原创建／Workspace／控制／执行／恢复／帮助测试。`git diff --check` 通过。

首轮模型失败材料及后续夹具调试材料保留在本地，未覆盖。第二轮发现两条夹具额外限制过严：成功回执后强制额外状态查询，以及把模型自写消息临时文件当作无关文件读取；已按实际合同修正。JSON 类型／任务范围、换 ID、角色及副作用断言保持。另一次复核将合法的 `overview --help` 错算为角色误用，断言已改为检查实际 HTTP 角色请求，并对可执行命令而非帮助选择器／消息正文中的单词检查二进制扫描。纯查询文件比较前先取消并 join fixture 的后台派发轮询，避免把独立轮询写日志误算为查询副作用。浏览器首轮空库的异步重试等待过早导致 Node 关闭上下文，已改为有界等待原操作。

## 复验

日常组件／集成回归不启动浏览器或模型：

```sh
make test TEST_PACKAGES='./internal/app/collaboration/... ./internal/platform/scion ./internal/platform/tool ./internal/architecture'
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaboration|TestScionWorkspace|TestPreparation|TestSelectedWorkspace|TestScopedHelp|TestAPIDiagnostics|TestUsageSkill'
make test-e2e-check TEST_PACKAGES=./internal/room
```

浏览器需已安装 Playwright／Chromium，输出路径必须全新：

```sh
TEAMX_COLLABORATION_LAUNCH_BROWSER_OUTPUT=/absolute/new-browser-output \
go test -tags=e2e ./internal/room -run '^TestCollaborationLaunchBrowser$' \
  -count=1 -timeout=8m -v
```

真实 DSH 读取现有模型／凭据配置，使用全新的输出目录，不改源配置。配置需包含 runtime、models 默认模型及其可读取的受管凭据：

```sh
TEAMX_COLLABORATION_LAUNCH_MODEL_CONFIG=/absolute/config.toml \
TEAMX_COLLABORATION_LAUNCH_OUTPUT=/absolute/new-model-output \
go test -tags=e2e ./internal/room -run '^TestCollaborationLaunchRealDSH$' \
  -count=1 -timeout=25m -v
```

输出包含各场景独立 `report.json`、`result.json` 和 DSH Session 材料。日志、截图和 JSON 不纳入版本控制。

## 交付边界

L3 只验证已交付协作链路和必要帮助修正。不引入 schema 7、`plan.launch_input`、第二套 writer、launch journal 或恢复执行器。真实平台写入及产物安装／升级仍分别属于 C4b／C4c；全方案主线尚未完成。本轮不修改运行配置、不恢复历史失败协作、不清理历史 Room，也不初始化正式仓库或升级服务。
