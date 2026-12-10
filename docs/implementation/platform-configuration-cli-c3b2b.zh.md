# GitLab 项目选择 CLI 薄入口 C3b.2b

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 C3b.2b；按本次明确选择实施，保留已有 C2／其他 C3 单元及工作区改动。

## 使用与范围

原 human 请求授权后续通知配置、项目卡片已确认后，可使用：

```sh
teamx platforms member notifications \
  --gitlab-from-selection PICK_ID --result-version RESULT_VERSION \
  --source-seq ORIGINAL_HUMAN_SEQ --notification-version N \
  --events-enabled true
```

`N` 为准确成员／账号通知的原观察；显式 `0` 才表示未配置，读取失败或缺失不能按 0 处理，冲突后不能自动刷新观察。CLI 共用原选择读取，核对原 Room instance、成员、human 来源、确认者、完成状态和准确结果版本；GitLab 贡献验证项目 ID／路径及平台读取证据，生成原项目／过滤补丁。账号、平台版本和项目来自不可变选择结果，操作 ID 沿用 `selectionApplicationID`。

项目活动仍为每成员／账号一个项目，选择新项目按原规则替换旧项目，需要原 human 意图支持。选择本身不启用任何来源；例中 `--events-enabled true` 是显式启用请求。省略则保留 Events 开关，暂停的 Todos 亦保持。允许合并原 `--enabled`、`--events-enabled`、`--todos-enabled`、`--todo-reason` 和 `--todo-type`，总开关和休眠来源仍由原 owner 校验。

卡片未提供 Events 过滤时保留已有过滤；明确空过滤表示全部活动。空项目／账号选择、未完成／取消／过期或错配结果均拒绝，不能借空选择清除原配置。不能覆盖卡片项目、事件过滤、账号、平台版本或操作 ID；其他编辑继续使用原完整命令。跨平台字段、旧选择绑定、完整原生配置参数与新入口互斥。必需参数及互斥检查在环境／HTTP 读取前完成。

## 原链路、聚合状态与恢复

最终仍提交原 `/v1/platforms/member/notifications` 请求，由 `configurePlatformMember` 及原 GitLab 聚合 writer 处理；与对应完整命令逐字段相同，生成原 schema 1 通知回执。未增加 HTTP 分支、持久字段／版本、选择应用状态或另一套 writer；原 Call／lease、来源 fence、项目独立验证及最终观察复查保持。

Events／Todos 共享 desired version；配置未变化时保留原 `preserved` 结果，版本不递增。collector 应用状态、pending／errors 及各来源采集进度仍由原聚合 owner 维护。desired 保存不等于 collector 已生效；部分应用沿原 Settings retry-apply 恢复，不能新建成员操作重放未知结果。

相同选择、观察和选项重建原稳定请求，恢复 completed／unknown 等原回执；改变选项按原输入比较冲突。旧完整命令占用同来源时返回包含旧操作 ID 的冲突，不绕过原记录。丢失应答保留原操作 ID／source seq；完成回执落盘失败需重开／重载存储再查询。历史回执恢复不覆盖后来另行保存的权威设置。

本入口保留原直接编辑的服务端保障，不新增 Gmail 式持久选择绑定。选择卡片不等于后续配置授权，仍须核对原请求及最新 human 意图；稳定 ID 不是授权证明。不消费 Inbox、不 acknowledge 选择，不附带工具／Workspace／远端业务写入。

## 帮助与验证

GitLab configuration／selection 正文与 provider 帮助已更新，新命令示例来自同一 `MemberExample` 声明，经真实 parser、隔离 HTTP 和原 writer 验证。仅编入 GitLab 原聚合转换贡献时注册新参数；其他 provider 帮助不显示它。帮助无需环境、凭据或网络，参数前后位置不影响过滤。

平台 Catalog、全部内置平台、architecture、guidance 和 extension 默认测试通过：

```sh
make test TEST_PACKAGES='./internal/app/platforms ./internal/app/builtinplatforms/... ./internal/architecture ./guidance ./extension'
```

以下静态检查通过；`-composites=false` 明确排除既有 unkeyed literal 检查，不代表完整 vet 零告警：

```sh
go vet -tags=integration -composites=false \
  ./internal/room ./internal/app/platforms ./internal/app/builtinplatforms/gitlab
```

当前工作区直接执行的定向 race 集合通过（31.798 秒）：

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestGitLabSelectionShortCLI|TestPlatformMemberDeclaredExamplesThroughParserAndWriter|TestPlatformMemberProviderHelp|TestTaskGuidance|TestSelectedGuidance|TestSelectedProvider'
```

覆盖新旧命令逐字段 HTTP／回执等价、原 schema 1、显式观察 0、无变化 `preserved`、省略／明确空／非空过滤、项目替换、暂停 Events／Todos、未修改 Todos 的完整持久状态、同项目 Events 的订阅身份／基线／水位、轮询间隔／接收起点、旧观察和旧完整命令来源冲突、变更选项冲突、无 I/O 参数拒绝及错误结果证据。另覆盖丢失应答、完成回执落盘失败、collector 部分应用的 pending／errors、重开后的稳定恢复，以及历史回执不覆盖后来设置。HTTP 路由检查拒绝附带 acknowledge／工具等写入。

扩大 race 集合在临时源码快照中通过（148.182 秒），包含原成员配置、各平台选择和新旧薄入口、原 GitLab 聚合版本／部分应用及指引资源组合读取：

```sh
# C3B2B_OVERLAY 指向下述冻结源文件的临时 Go overlay。
GOFLAGS="-overlay=$C3B2B_OVERLAY" make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestGitLabSelectionShortCLI|TestPlatformMember|TestPlatformSelection|TestGitLabProjectSelection|TestGitLabMember|TestGitLabPartial|TestGmailSelection|TestLarkSelectionShortCLI|TestScionSelectionShortCLI|TestSelectedGuidance|TestSelectedProvider|TestTaskGuidance'
```

`gofmt -l`（本次涉及的 Go 文件）无输出，`git diff --check` 通过。

工作区存在同步进行的其他修改。直接扩大回归期间，协作模块曾缺少 `Runner.CheckProgress`，随后协作 UI 的 `collaborationUIView` 返回分支使用 `PostReceipt{}`，阻塞编译及部分集成测试的生产 CLI 构建。未修改这些现场；后续使用临时 Go overlay 冻结源文件，仅在快照中把该错误返回值修正为已有的 `v`。快照包含本阶段最终代码、帮助和测试，子进程构建亦继承相同 overlay。随后该错误由工作区其他修改修正，以上定向集合直接在当前工作区通过，静态检查亦重新通过；扩大集合仍明确记作隔离快照证据，不宣称当前工作区全量测试通过。

首轮新增测试曾错误假定 GitLab 通知回执为 schema 3、无变化也递增版本，以及落盘失败后无需重开即可查询；已按原 schema 1、`preserved` 和存储恢复合同修正。持久水位夹具亦补全原有校验要求，不改变生产校验。新增指引最初超过完整资源 64 KiB 上限，已压缩 GitLab 正文重复说明并保留原业务与恢复规则，未扩大资源限制。

## 阶段边界

本阶段使用隔离持久状态和模拟 GitLab HTTP，不修改正式账号、通知配置或部署服务。真实模型、真实平台接收与打包升级分别留在 C4 对应轨道；其他平台的既有模型证据不替代本入口验收。
