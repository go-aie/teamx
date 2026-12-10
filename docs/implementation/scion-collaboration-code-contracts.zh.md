# 协作代码准备、评审与合并：最小接口草案

日期：2026-12-10。对应[方案 P1.1](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#112-p1确认能力与边界)。实现基线为 HEAD `ae042e788106b5061764c7d1d66538a44c4e50dc` 加现有工作区；原有并行修改保留。这里只交付可编译的消费者合同与小夹具，P1.2／P1.3 和整个 P1 尚未完成。

后续反馈：P1.2 已完成[真实原生核验与能力／阻塞清单](scion-collaboration-native-review-contract.zh.md)。当前 revision／head 不保护 Review target，land 后原责任清除而 Issue 仍 open；不能兑现草案的完整 Merge／FinishTask 合同。下文“待核对”保留 P1.1 结束时的要求，已测事实及未验范围以 P1.2 记录为准；后续 P1.3 已完成[边界冻结与合同修正](scion-collaboration-boundary-freeze.zh.md)，下文保留草案时点语义；当前合同与门槛以冻结记录为准，仍不开放生产流程。

## 草案落点

| 位置 | 合同与边界 |
| --- | --- |
| [codeapi 引用](../../internal/app/collaboration/codeapi/references.go) | `Bindings` 独立保存 task／repository／review 来源；代码仓库与 Workspace kind 分开；授权引用复用 Space／现有平台账号 ID 和代次，不含凭据。内置来源可只使用 Space 权限，无需虚构平台账号或 HTTP URL |
| [代码消费者](../../internal/app/collaboration/codeapi/repository.go) | 准确 Prepare／Publish 与各自只读核对、分支观察、版本／结果树观察、包含性。准备输入显式带唯一分支、准确 base、依赖合入版本和宿主私有目录；成功合同要求干净、完整检出和真实包含性。代码适配只发布源分支，不推进 Review 目标 |
| [执行权消费者](../../internal/app/collaboration/taskapi/authority.go) | `Authority` 沿 Acquire／Observe／Maintain／Transition 表达原责任。`AuthorityObservation` 给出允许动作、有界观察窗及下一次 observe／maintain 依据；原生租约、submission 和 fencing 不进入公共合同。无租约实现仍需真实排他责任，不用无限期限代替 |
| [评审消费者](../../internal/app/collaboration/codeapi/review.go) | 同一 Review 的 Create／Update／Read、受准确快照与目标输入约束的 Merge、原请求只读核对。只允许保留来源历史与源分支的 merge commit；排队、拒绝、未知、已合入分别表示。回执区分原作者 head、目标输入与真实结果，不断言测试或任务完成 |

`TaskRef` 继续使用 taskapi 现有身份；任务 scope 不推导代码仓库或评审空间。`ReviewRef` 显式关联代码仓库，`ReviewSnapshot` 绑定来源、准确 head、target 分支及其输入版本、不透明 token、状态和观察时间。`SameVersion` 只比较结论输入，token 只作等值比较，不代替新鲜度、独立核验或合入授权。

`AuthorityObservation.Allows` 只检查当前来源动作是否在有效观察窗内；准备、暂停／停止、工具授权、未结清业务与原控制门禁仍由现有 owner 检查。进入评审不会自动允许继续编码；正式恢复编辑保留原私有引用。`FinishTask` 表达来源正式收尾或确认已完成事实，不要求合入后伪造 editing claim。

这些类型未加入 Definition／Execution，也未注册生产来源。旧 `TaskClaims`／`TaskDeliveries` 和 Runner 生命周期不变；新增合同不提供运行入口、后台维护循环、通用能力注册或新完成事务。执行权引用仍为服务私有值，观察值的 JSON 编码排除 `ClaimRef`。后续若持久化这些类型，格式与版本门禁必须在 P2 单独接入，当前 JSON 标签不表示新格式已发布。

## 小夹具及验证

[合同夹具](../../internal/app/collaboration/codeapi/contracts_test.go)仅在测试内实例化三个小实现，不注册、不访问平台、不执行子进程。任务 board、代码 repository、评审 space 分别取不同身份，仓库使用本地存储标识，评审 token 使用非整数字符串，执行权无需原生租约或 submission。覆盖：

- 准确准备／发布事实能进入同一评审；进入评审关闭编码准入，返工恢复原执行权、更新原 Review，原始 base 保持不变。
- head、token、target 输入／分支、评审空间、仓库或状态变化使旧快照不再匹配；仅观察时间变化不改变版本身份。
- 合入前拒绝陈旧目标；合入响应丢失后核对原请求，返回不同于作者 head 的结果版本，没有第二次写入；替换请求 ID 不能恢复原回执。
- 合入不自动断言任务完成；夹具的包含性方法明确 unsupported，不把假事实当成真实 Git／Scion 证明。

[执行权用例](../../internal/app/collaboration/taskapi/authority_test.go)覆盖动作分别准入、观察过期／缺失／来自未来、责任 lost／unknown／ended 的拒绝，以及私有引用不进入 JSON。架构检查允许 taskapi 依赖纯 codeapi，仍禁止两者依赖平台、Room、Session、账号或 I/O 实现；未选择 Scion 的应用闭包继续检查。

验证命令与结果：

- `go test ./internal/app/collaboration/... ./internal/architecture -count=1 -timeout=3m`：通过。
- `go test -race ./internal/app/collaboration/... -count=1 -timeout=3m`：通过。
- `go test ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/platform/scion ./internal/architecture -count=1 -timeout=3m`：通过。

以上是合同与既有组件回归，不证明夹具具备生产原子互斥、真实准备／包含性、Hub CAS、模型／浏览器旅程或归档安装能力。没有新增 HTTP／CLI 入口，因此现有 help／guidance 不宣称新增能力。Mac 与 Linux 日常服务均未采用本次草案；未提交或部署。

## P1.2／P1.3 待核对

以下仍是适配必须满足的要求，尚无目标 Hub 实测结论；不能据接口存在开放新代码流程：

1. 准确准备、同名分支原意图识别、完整检出与真实版本／结果树／包含性；dirty／pending／冲突不得破坏现场。
2. submit／resume 的原责任、观察窗、维护／失效依据，以及 Review 版本漂移和正式返工的私有映射。
3. 创建／更新 Review 的请求识别与丢响应核对；超出原生幂等期限或无法证明身份时保持 unknown。
4. land 对准确 review token／head／target 输入的原子约束、保留源分支及来源可达性、排队／失败和结果丢失只读恢复。客户端先读后写不能代替该保证。
5. land 与 Issue 完成／submission 清除的联动，或仍有原责任可用的正式收尾协议；不能随意重新认领或无句柄关闭。
6. 同源 Scion 的私有执行权桥在适配装配中绑定原身份并复用 Account Call；核心／Room 不拼原生参数。严格验证后自动合入所需的候选与落地原子绑定仍须另证；当前没有自动模式能力声明。

P1.2 用核验结果修正以上草案，P1.3 再冻结最小边界。P2 才接入独立绑定、授权、格式和生命周期，P3 才沿原链路接通代码／评审业务；本记录不提前验收这些阶段。
