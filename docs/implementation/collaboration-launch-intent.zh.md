# 协作同来源跨 ID 防重复

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 L2b，在已有 C1、L1a、L2a、L1b 工作区改动之上实施。

## 已交付行为

创建协作继续使用原 `createCollaboration`、创建锁和 catalog 初始化记录。服务在创建前及远程任务／仓库准备完成后，各自在原管理锁内扫描当前 Space 的已受理创建记录，以原来源 Room identity（包含 instance）、human source seq、准确平台 ID 和完整任务根 TaskRef 识别同一启动意图。第二次复查与原 catalog 初始化记录保存处于同一个临界区；并发不同 ID 只能接纳一个 Room。没有新增协调器、去重文件、持久唯一索引或第二套恢复 owner。

同一来源换 ID、改 name、显式展开默认值，或改变 integration／范围／平台观察版本，均不会形成新的启动授权。单个已受理结果返回 HTTP 409、`reason=launch_intent_already_accepted`，附带原 `operation_id`、`launch.launch_id`、Room 引用和已保存阶段，`failed_stage=launch_admission`。沿用错误信封的 `outcome=partial` 表示原意图已有 Room，不表示被拒的新 ID 创建了 Room；响应正文明确没有新建 launch。CLI 保留原引用和结构化结果。该冲突仅查询耐久记录，不执行远程准备，不恢复初始化、Workspace 或 control，不自动使用原请求继续执行。

原 ID 的精确重试仍先经过 `collaborationCreateReceipt` 核对完整不可变请求，由原创建 owner 接续；同 ID 改 integration 或其他业务输入仍返回冲突。同源跨 ID 判断不包含 name、默认值展开、范围或平台观察版本，不能用这些变化绕过原意图。来自新明确 human 消息的同平台、同任务根启动仍执行原权限、任务及仓库准入，不受全局 Epic 唯一限制。来源作者、Room instance 和 human 消息先校验，不通过时不返回已有协作引用。

历史多个候选仍由 `launch-status --source-seq SEQ` 列出至多 20 项并返回警示／截断标志。遇到多个同意图记录的新建请求返回 `reason=multiple_launches_for_source`、`outcome=not_applied` 和 `query.source_seq`，要求检查每个原结果；不会自动选择某一间、合并、删除或继续任何候选。原查询的权限和无副作用合同保持。

CLI 实际帮助及本地帮助投影继续共享固定操作描述；公共 Agent guide 和 usage Skill 同步说明冲突的恢复方式及新 human 消息边界。

## 验证

新增／扩展测试覆盖：

- 两个不同 ID／name 同时通过首次准入和远程预检，在原保存锁内只接纳一个 Room；另一请求返回准确原引用，不新增 Workspace／claim。
- 真实 CLI parser、execution credential 和隔离 HTTP 下，换 name、默认值展开、integration、范围或平台版本都返回原结果。仓库此时已被测试显式改为空库，重复请求仍不重新读取远端。
- 无关 human、缺失 human 消息、错误 Room instance、另一个平台或任务根均不能取得原引用；同 ID 改入参继续冲突。
- 新 human 消息对同平台／任务根的合法启动建立另一间 Room；既有 conversation launch fixture 改为使用独立的新 human 请求。
- 已保存初始化失败、目标目录缺失、manager 重启后反复换 ID：catalog、目标目录和原生 fixture 文件保持不变；原 ID／冻结输入仍恢复同一 Room。
- 人工 pause_dispatch／end 后，换 ID 冲突准确投影原控制，catalog、Workspace 和控制记录不变；原 ID 重放仍保留人工控制。
- 历史两个同源候选仍分别查询并警示，第三个 ID 被拒，两个原记录不变；历史夹具通过测试内显式恢复旧 source seq 构造，不绕过产品新准入。

首轮定向集成测试通过（8.587 秒）：

```sh
go test -tags=integration ./internal/room \
  -run 'TestCollaborationLaunchIntent|TestCollaborationLaunchStatusSource|TestCollaborationConversationLaunch' \
  -count=1 -timeout=2m
```

核心包测试与 e2e 标签编译通过：

```sh
make test TEST_PACKAGES='./internal/app/collaboration/... ./internal/platform/tool ./internal/architecture'
make test-e2e-check TEST_PACKAGES=./internal/room
```

最终扩大 race 回归通过（267.635 秒），包括新增防重复测试、历史多候选、原 ID 恢复、人工暂停／结束及原协作／Workspace／帮助／诊断回归：

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaboration|TestScionWorkspace|TestPreparation|TestSelectedWorkspace|TestScopedHelp|TestAPIDiagnostics|TestUsageSkill'
```

`git diff --check` 通过。未执行浏览器或真实 DSH。

## 边界

本次仅交付 L2b。L3 的浏览器／真实 DSH 组合验收、真实平台及产物升级证据仍分别验收，本地组件、隔离 HTTP 和原生 subprocess fixture 不替代这些门槛。未修改运行配置、初始化正式仓库、恢复历史失败操作、清理历史 Room 或部署服务；未引入 schema 7 或 L4 输入便利投影。
