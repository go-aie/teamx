# Session 运行环境兼容：阶段 2

本阶段覆盖[方案](../SESSION-RUNTIME-COMPATIBILITY-PLAN.zh.md#阶段-2旧空间恢复闭环)中的两类旧数据：原受管描述仍在，以及描述已更新、需要同实例一致备份补齐证据。正式安装产物升级和线上采用属于阶段 3。

## 实现

- SRT 对旧格式 0（未写 schema）／1 重新核验物理 release、发布契约、Node／helper／程序树和实际库闭包；只有固定程序、原 artifact 顺序和库物理路径集合完全匹配时才拆分。原完整摘要仍由原顺序和当前内嵌 supervisor 精确重建，不按路径前缀或扩展名降级文件。
- 部署装配从私有 `execution/baselines/<release>/<旧摘要>.json` 有界加载原描述。启动成功后，工厂仅保留只读旧摘要证明；三处共用兼容检查通过一个可选 `ExecutionCompatibilityChecker` 读取该投影，运行中不查文件、不扩权。实际当前身份、kind／版本、policy 和两个新兼容摘要的优先级仍严格核对。额外保护其他 Space 的私有根不会改变旧摘要证明；实际 Session 的完整有效 policy 仍须匹配。
- 模型激活／发布准备复用已经测量的 launcher。缺少 `execution_runtime` 的旧 SRT 收据只有经精确旧证明且原固定程序、CLI 和 Agent 关联一致时才原子补齐；原 `result`、执行摘要及凭据关联保留，不调用模型。持久成功后更新同一内存投影；不确定提交不发布猜测结果。已有新字段损坏不回退。
- 新 generation 继续读取阶段 1 的当前已准备身份；旧快照和已准备操作目标不改写。规范化收据保留旧 probe 审计，但新 generation 的正常恢复不再加载旧映射。
- 历史 failed turn 只识别完整匹配的已知启动前身份错误链。当前模型／执行配置、原正常关闭证据或 pending 原操作授权、enabled 意图、Stop、rotation／模型 gate 及业务动作结果均核验后，恢复普通调度；不进入自动轮换、不设置 retry、不重放旧 prompt。failed 事实、累计使用量和输入位置保持。其他错误、混合清理错误、unknown、未结清和损坏继续阻断。
- `service upgrade --execution-baseline-backup ABS_BACKUP_DIR` 先复用完整备份校验确认同 installation、UID 和原路径，再有界读取需要的原描述；不解包覆盖 Home。旧备份 1／2／3 走已有完整校验，归档路径、重复项和类型继续由原归档读取器拒绝，提取额外限制描述大小／权限并复核归档摘要。
- 沿用运行中准备、停服结清、一致备份和维护锁。提交前重算可执行引用并复核原描述内容，基线先于描述规范化；目录私有、文件原子、属主和同步均在维护路径完成。同内容可重试，不同内容拒绝；中断后重新运行准备，不伪造整体完成。没有新的迁移队列、常驻登记库或 Factory 接口。

## 盘点、退场与回滚

`service inspect --execution-compatibility` 只读列出当前 Session／pending、仍可用收据、未决模型／轮换／工作区／创建目标，以及尚未规范化的受管描述。清单携带 Space ID 和状态，暂停和可恢复归档对象同样覆盖；缺失或损坏的必要元数据会拒绝盘点。旧代目录和规范化收据的原 Result 不作为可执行旧身份依赖。

程序版本留存继续使用原算法，不能以保留的旧 release 数或旧文件总数判断旧兼容分支能否退场。映射退场还需维护锁内复核、未决操作处理，以及无映射的新建／模型应用／轮换／归档恢复／新备份恢复验证。本阶段不自动删除映射或批量转换旧备份；退场后旧备份先通过保留的过渡版本，在隔离原路径环境维护后再生成新备份，不重复执行生产业务。

旧版本可能拒绝新 JSON 字段；回滚使用可读取新字段的版本或一致备份。备份不会还原宿主动态库，数据恢复成功不代表旧服务可启动。维护命令详见 [Linux 部署说明](../linux-deployment.zh.md)。

## 验证入口

```sh
go test -tags=integration ./agent ./internal/agent/srt ./internal/agent/dsh ./internal/room \
  -run 'TestExecution|TestRuntime|TestCompatibility|TestLegacy|TestModel|TestService.*(Execution|Upgrade|Backup|Restore)|TestDSH.*(Recover|Resume|Rotat|Pending|Stop|Close)|TestWorkspaceSession|TestSessionRecovery|TestAutomaticRecovery' -timeout=8m

go test -race -tags=integration ./agent ./internal/agent/srt ./internal/agent/dsh ./internal/room \
  -run 'TestLegacy|TestRuntimePreflight|TestExecutionMaintenance|TestExecutionBaseline|TestExecutionDependencies|TestExecutionCompatibility|TestModelExecution|TestDSH.*(Recover|Pending|Stop)|TestAutomaticRecovery|TestOnlineModelsRestartPending' -timeout=8m
make test-e2e-check
```

真实入口为 `internal/room:TestSessionRuntimeLegacyLinuxReal`，要求原生 amd64 Linux、带 init 的一次性容器／虚机，以及受保护的固定 Node／DSH／SRT 组合。运行时组合放在 `/opt/teamx/releases/session-release`，私有输入沿用阶段 1 的 `/acceptance/input.json`（0600），包含 `Entry` 和 `Key`，不提交。两组数据分别位于 `/acceptance/direct` 和 `/acceptance/backup`，验证程序位于 release 外。

1. 管理员运行 `TEAMX_SESSION_RUNTIME_S2_STAGE=descriptor`；生成两组原格式描述。
2. 降为 UID 65534、清空 capabilities 并设置 no-new-privileges，运行 `before`。真实文本／工具 probe 和正常 Session 写入随机私有记忆；历史执行适配器只去掉当时不存在的兼容字段，保留原 SRT 路由及执行规则。保存旧收据、冻结快照、正常关闭证据、已知前置 failed 事实和带原轮换授权的旧 pending。backup 组生成包含原描述的一致版本 2 归档；这验证兼容维护边界，不代表正式安装产物验收。
3. 仅在容器内实际更新 Kerberos 库包。运行管理员 `updated-descriptor`，只覆盖 backup 组当前描述，保留 direct 组原描述与一致备份。
4. 普通服务账号运行 `after`：backup 组没有证据时须先拒绝，随后两组经正式维护函数导入／规范化并重试；真实恢复原 ID／generation，从私有历史回答随机标记，恢复 prompt 不带标记且不准工具读取。检查历史 failed 选择、原 pending 续接、收据事实及冻结快照不变；正常换代后用不加载基线的工厂恢复新代；保留实际旧当前代，归档盘点须报告依赖。

新字段和恢复安全边界由核心／integration／race 与真实路径共同覆盖。执行失败先核对 Session、正常关闭和剩余资源，再决定是否继续；不自动重跑模型或业务 prompt。ARM 上的 amd64 仿真不支持 SRT 所需 seccomp 时，只能判环境不可用，不能关闭检查后当作真实验收。

## 本轮结果

2026-11-29 完成阶段 2。证据保存在私有 `.local/session-runtime-s2-20261129/`，最终机器可读汇总见 `acceptance.json` 和 `evidence/comparison-report.json`。

| 检查 | 结果 |
| --- | --- |
| 精确旧描述分类、旧摘要与统一比较 | 通过，程序／路径／顺序／损坏摘要及未验证工厂不能放行 |
| 旧收据规范化、合法执行摘要复用与原事实保留 | 通过；EntryID／Revision 不限制合法复用，新字段和原 Result 损坏不会回退或触发 probe |
| 一致备份归属、有界导入、权限／大小、冲突及输入复核 | 核心、integration、race 和 Linux 组件检查通过 |
| 已知前置失败、混合错误与原调度边界 | 通过；混合错误不进入通用自动轮换，failed 事实、输入位置、计数和暂停／Stop 门禁保留，unknown／未结清沿原检查阻断 |
| 两类旧 Session 的真实库更新恢复 | 原描述和备份补齐两组均通过；原 ID／generation 和随机私有记忆保持，原模型快照不改写 |
| 原 pending、规范化收据及无旧映射的新代 | 两组均通过；pending 采用原目标，新代使用当前身份并在不加载旧基线的工厂中恢复原新代 ID |
| 暂停／归档 | 实际 MemberAgent 在暂停时不启动已关闭真实 generation；为保留的旧当前代建立归档目录记录后，维护盘点明确报告旧依赖；未验公共归档／恢复 API 的完整安装组合 |
| 真实拒绝检查 | 缺失旧基线、损坏基线、不兼容固定程序证明、物理程序变化均拒绝；无模型调用或 Session 启动，所有业务／会话文件字节保持 |
| 定向集成、race、vet、全仓 e2e 编译 | 通过；未将这组定向检查描述为全仓 integration 通过 |

真实环境为原生 amd64 Linux 上带 init 的一次性 Ubuntu 22.04 容器，执行 UID 65534、空 capabilities、no-new-privileges。只在该容器中将四个 Kerberos 库包从 `1.19.2-2ubuntu0.10` 更新到 `.12`；固定程序、supervisor、发行版／glibc、端点和有效权限保持。backup 组在更新后重写当前描述，确实依赖原一致归档；direct 组保留原描述。两组从原 Session 私有历史回答随机标记，恢复 prompt 不含标记，且没有使用工具读取。

本轮保留了失败夹具记录并按已确认状态续验：最初本机 ARM 仿真被 SRT 的 proc／seccomp 检查拒绝，未调用模型；随后改在阶段 1 使用的原生 Linux 主机的新容器中运行。首次造景在真实 probe、记忆写入及正常 Close 后，因夹具 Room 历史少于模拟 failed turn 的进度而失败；`before-finalize` 核验原关闭证据后补齐元数据和备份，没有再次调用模型。库更新后的两组私有记忆已经通过，后续独立调度夹具默认启用了原会话没有的 MCP，严格配置检查正确拒绝；补正夹具为原 CLI 模式后，`after-continue` 复用已经保存的记忆成功证据，不重复该 prompt，继续原 pending、换代和独立恢复，最终两组全部通过。`before-linux.log`、`before-finalize-linux.log`、`after-linux.log` 和 `after-continue-linux.log` 区分这些结果；最终 continuation 约 225.2 秒。随后暂停夹具改为从已有 Agent checkpoint 初始化，`final-safety` 在不调用模型、不启动 Session 的情况下复核暂停准入、原 failed 事实、累计 `used = 1` 和新代基线；最新 Linux 组件检查补验混合错误不会选择通用自动轮换。

运行时使用受控固定组合，归档为维护验收夹具；它不代替同一候选 standard 包的正式升级／恢复及多用户组合。线上服务、描述、收据和 Session 未修改；阶段 3 未实施，不能把本阶段的修复能力验证统计为线上旧空间已恢复。
