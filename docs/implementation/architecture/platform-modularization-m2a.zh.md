# M2a：Scion 完整平台边界

日期：2026-12-04。基线：`6b4dce0afe28156b06344cda28918a34930947cc` 加开工工作树。对应[完整模块化方案 M2a](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。本批基于已有 M1 继续实施，保留并行文档、测试改造及其他未提交改动；没有提交、部署或修改日常服务，也没有改变产品默认配方。

## 边界与具体职责

| 调用族／实际入口 | 准入与执行 | 提交、实际完成与恢复 |
| --- | --- | --- |
| `/v1/platform/scion/repositories`、已有仓库选择卡片 | Catalog 的 `Queries`／`Selection`；Scion 应用严格解释请求；`queryAccount`／`querySelection` 保留主体、目标成员、账号快照与版本围栏；复用 `Accounts.SelectionQuery`、`ListRepositories` 和已准入 Execute | 核心在返回前复查完整账号快照和目标；Call 在原生查询与凭据清理返回后 Finish；普通读取不创建 selection 记录 |
| `/v1/platforms/scion/{discover,login,status,cancel,logout}` | 固定 human-only Authentication 贡献；`serveAuthentication` 解释 epoch／Caller、关闭与 Store 门；Scion 的 Space 私有应用持有原生会话、PAT、状态和过期时间 | 核心只登记共同 Cancel／Done 句柄；重复 session ID 不启动第二次登录；状态查询保留原 ID；shutdown 取消后在锁外等待真实完成，超时保留 owner |
| logout／账号替换 | 平台严格校验 profile、origin、affected；`invalidateAuthenticationLocked` 核对完整引用及版本，沿原 registry writer 使账号失效，再结清 Calls／Workspace 查询 | 结清门内调用所选应用的本地 `Cleanup`；保留原有互斥，重新验证不能插入凭据删除之前；未结清时不删除凭据；失败可按原状态核对重试 |
| 通知 configure／verify／sync、成员通知／工具 | 复用 `NotificationApplication`、Settings、MemberConfig 和来源 BindExecution；平台提供严格解码、repository 规范化、binding／patch／receipt 校验；`configureSelectedNotification` 保留原目标、版本、账号与成员准入 | 原 notifications owner 唯一保存；初次远端 repository 核验在锁外，发布前复查；Changed／附件取消后的等待在锁外；sync 保留 Scion 原有重新配置、版本递增与 Wake；unknown 和原 ResultVersion 保持 |
| 人类 Workspace 选择、原 retry 路径与后台推进 | 所选贡献解释 repository identity、构造 native target、提供正常化及 CLI flags；`notification_workspace.go` 保留原 intent／workspace operation owner；`WorkspaceApplication` 执行原生核验、凭据快照和 clone | 原配置提交、Session 更新、进程完成、目录权限及关闭顺序保持；后台只推进已保存的人类意图，不重放通知写入；失败观察原 operation，重试仍是显式请求 |

平台会话锁不跨宿主回调；网络／CLI 和完成等待不在 Room gate 内。logout 的凭据删除是原有的本地操作，仍在 registry 结清后的原 catalog 门内执行。授权宿主绑定原始请求的 session ID、profile 与 affected 版本，平台不能替换这些提交目标。完成句柄覆盖原生调用、清理与授权更新通知；取消不能代替物理完成，取消后迟到成功不发布 profile。

## 类型、持久数据与装配

成员字段 `scion`、`scion_notification_config`、`scion_notifications` 及 schema 4、`scion-workspace-intents` 的路径与 JSON 字段不变。只有实际共享的历史值结构移动到 notification 的纯记录文件；字段、指针、omitempty／omitzero、显式 false／0 和空数组保持原表示。Scion 的业务验证仍由所选 codec 完成，不把规则放入这些中立值类型，也不新增 provider-state writer。

原通知来源、WorkspaceApplication、唯一 Catalog、connection binding 和 selection 查询继续使用。新接点限于实际消费者：固定授权入口及 Space 应用、仓库查询的目标／执行快照、单一 repository settings 的原生转换、旧成员回执校验及现有人类 Workspace 意图。Catalog 验证完整性和重复声明，返回拷贝；纯声明不访问 profile、目录或 CLI。Workspace 正常化、团队模板、doctor、Space 初始化／重置和旧模型迁移均传递同一所选 Catalog，避免通过离线校验路径重新引入原生实现。

后续有限收敛明确：仓库普通列表经 `BindAccountQuery` 仅传递搜索／分页及候选，不公开 Selection 草稿、提交或选择证据；原生查询和已准入 Execute 继续复用。`LegacyMember` 是现有 Scion schema 4 成员参数与回执的读写适配，`Authentication` 是固定的原生 CLI 授权入口；两者不作为后续所有平台的通用模型。当前通知关联 Workspace 只允许一份贡献、前端 `repository` 指向 Scion；此为阶段性接点，后续相关调用族按 Provider／Source 显式查找，再在 M3 验证扩展性。本次没有改写 Workspace 意图或访问执行机制。

未选 Scion 时，Room 生产包不再导入 Scion 的应用、原生实现、settings／types、scionauth 或 workspace/scion/config。没有相应 API、原生 CLI flag／help、原生应用／客户端符号。旧字段可作为中立历史 envelope 存在；需要所属 codec 的恢复仍按现有缺能力围栏拒绝，不删除或改写记录。共同 Git Workspace、受限进程执行与服务关闭不随 Scion 无条件删除。

## 删除与新增成本

删除 Room 中 `platform_scion_auth/accounts/authorization_runtime/repositories/reads`、`platform_member_scion`、`platform_notification_scion`、`scion_notification_workspace` 和 `workspace_scion` 的生产路径。旧专属 handler、原生运行时断言、会话表和 shutdown 引用同时替换；普通管理路由、成员 CLI 和实际独立入口消费贡献。

保留在核心的 `platform_authentication`、`platform_member_repository`、`notification_workspace`、`platform_selection_execute` 和通用 preparation 是原准入、存储／操作与生命周期协调，不持有 native client。平台不持有 manager、Store、mutex 或任意提交回调。测试中的旧词汇辅助函数只调用这些实际生产边界，不参与产品构建。

前端沿现有静态贡献模板组合，Scion 模块提供 repository 协调参数、原生后端规则、文案和授权 reader。共享连接、成员、通知、Workspace、onboarding 不再解释 Scion Provider 分支。原生 HTML 选项由所选模块添加；专属资源继续使用既有 resources.json 所有权。默认全集资源生成文件同步更新，selected/v1 实际字节与 HTTP 排除另验；不改变 legacy-full/v1 的含义。

同时修正 M1 的公共路由围栏：`notifications` 是公共 API 路径，不是 Provider；`/v1/platform/notifications/configure` 等不能因没有名为 notifications 的平台而返回 404。共同认证和 same-origin 检查保留。

## 验证范围

证据根：`/tmp/teamx-m2a.pAUZuo/`。最终四组合分别在 `final-scion`、`final-without`、`final-default`、`final-empty`，各自的 `summary.json`、`m2a-scion-probe.json`、SDK 记录、`accepted.json` 和 `browser/report.json` 关联同一个实际候选。Scion／排除／默认／空组合均通过依赖闭包、未 strip 符号、固定 API 和 native CLI flag／help、selected/v1 字节及 HTTP 排除、桌面／手机 Chromium、包输入接纳。已目视复核 Scion 单选手机和默认组合桌面截图；浏览器 API 是受控夹具，原生连接未成功不伪装为真实账号通过。

| 验证 | 结果 |
| --- | --- |
| `go test ./internal/app/... ./extension ./platform/... ./internal/platform/scion/... ./internal/workspace/scion/... ./internal/architecture ./internal/delivery` | 通过；Room 生产源码不能导入任何 Scion 包，包括原 settings／types／auth／Workspace config |
| Room 普通相关族：Scion、Selected、Workspace、PlatformMember／Connect／Call、NotificationObservation／Operation、ModelMigration、TeamTemplate／SpaceReset、CLIHelp | 通过，114.651 秒；新增声明依赖后，测试移除 Workspace 时同时移除依赖的人类 intent 贡献，保留缺能力拒绝与无副作用断言 |
| Room integration：Scion、NotificationWorkspace、PlatformConnect、PlatformMemberCurrent、PlatformCallRevocation、PlatformMatrixPopulatedRecovery、SpaceRuntimeShutdownTimeout | 通过，284.748 秒；覆盖旧状态、正常提交、unknown、账号／成员变化、取消与实际结清、关闭与重开 |
| 最后收紧授权宿主绑定后的授权／logout／Space／SelectedWorkspace 定向 integration | 通过，33.255 秒；Invalidate 不接收平台传入的目标／版本，核心绑定原始 profile／affected；登录 Register 也核对原 session ID |
| 定向 race：ScionAuth、ScionNotificationCancel、WorkspaceCloneCancel／Partial、MemberUnknown、PlatformCallRevocation、SpaceRuntimeShutdownTimeout | 通过，16.216 秒；取消用例按 collector 既有重试合同推进 admission-only step，仍等待真正阻塞的原生进程并核对凭据释放 |
| 通知取消专项 `-race -count=3` | 三次通过，18.626 秒；每次包含 cancel／pause／logout／revoke，检查实际阻塞进程及凭据释放 |
| `node --test internal/web/tests/web*_test.mjs` | 1082 项通过；Scion 卡片、连接、通知／Workspace 子集另有 62 项通过 |
| `go -C build test ./...`、交付 policy check、packaging check | 通过；产品默认配方、helper 供应策略和安装合同未改变 |

初次全量 `go test ./internal/room -count=1 -timeout=10m` 在 600.710 秒超时，结束时仍有普通用例排队／执行，不能声明全仓全绿。该轮也暴露了移除 Workspace 时仍保留依赖声明的旧测试构造，已修正并在上表相关族复验；没有删除场景。早期 race 中“查询未启动”的样本也保留：失败时初始 verify 已提交，状态仍为 initializing、verify=false、calls=1；原测试只调用固定两次 Step。现按生产 collector 的返回 delay 继续推进到原生 started 屏障，不再假定查询必定在第二步进入阻塞，取消后的 Done／凭据释放断言保持。

这些验证使用受控 CLI／平台／模型夹具及私有目录；不代表真实 Scion 账号、远端业务写入、正式归档发布或 Linux 服务验收。M2b—M4／G 不因 M2a 完成而视为已实施。
