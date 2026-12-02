# P2r.2e.3：飞书编译边界闭合

日期：2026-12-02。基线为 `eba6b6886fd5498fa5f8d2ea7e46335871f0848d` 加既有工作树，包含 2d、2e.1／2e.2；其他改动保留。**2e.3 已完成；2e.4 八组合完整联合出口及 P5 尚未完成。**

## 类型闭包与所选运行实现

`internal/platform/lark/types` 承接实际跨边界的 Chat、ConversationRelation、ChatPage、ChatSearchRequest／Warning、MessagesRequest、ChatQuery 和原确定性校验。原生包保留类型别名，保存字段、JSON tag、omitzero／空值、分页与错误语义保持。消息实体和原生查询／解码仍留在飞书实现，没有把整套 SDK 或无约束原生命令搬入公共合同。

实际检查发现，`larkauth` 的工具配置经 `platform/tool` 引入 `os/exec`，新 types 不能反向依赖它。因此 Origin 与 NativeID 的原规则下移 types，larkauth／settings 保留委托；关系校验仍使用同一品牌来源、账号、tenant／instance／应用 namespace 与 peer 非本人证明。新 types 的 TeamX 传递闭包只有中立 `internal/platform`、`internal/identity`，没有原生运行、账号执行器、通知／工具进程、OAuth、网络或后端适配。中立 platform 合同及标准库中已有的 OS 支持不被解释为 types 执行 I/O。

Room 账号观察、权限和 Agent 能力展示使用已有 larkauth 值。人工聊天浏览、成员群／人员私聊候选与精确 ID 重查，通过所选 ConnectionRuntime.QueryChats；groups Selection 共用同一实现。Audience 由核心在原人工／成员接纳后固定，HTTP 不能自行指定；人工 all／p2p 元数据不要求成员关系证明，成员私聊仍独立补查成员与原生 P2P 映射，拒绝本人、机器人、未验证关系及跨账号证据。原搜索 warning、人员名称、目录分页及工作量上限保留。

原生客户端构造、搜索／目录、精确重查、NotificationChat 与错误分类已归飞书适配。Room 保留原接纳、固定账号／成员身份、Call、锁外查询、账号／成员／订阅版本复查、原 writer 与冻结回执。平台不能保存结果、替换账号或扩大准入；迟到结果仍在核心丢弃。registry 的请求／冲突错误映射回原核心错误，群选择误选私聊仍为 HTTP 400。

旧 messages／message 入口使用可选 `platformtools.Reads.Messages`，共享请求仅携带 MessageID 或有界 RawMessage，两者恰有一个。外层仍严格解析飞书纯 MessagesRequest；适配再次严格解码，拒绝未知字段、null、多值、错误 ID、时间、页数与 cursor。返回 JSON 形状保持。缺回调直接拒绝，不回退原生接口或默认全集；saved-target／Document 的原合同和账号、精确工具入口及读取后复查保持。

原 `writeLarkReadError` 退场；飞书原生 DocumentError 和读错误经所选 Reads.Diagnostic 投影，HTTP 状态、JSON 与 Cause 保留。共享 Selection／成员错误出口只处理已有中立 ReadError、请求／冲突和取消／超时，不将 GitLab 错误交给飞书解释。

删除 `roomManager.larkClients`、`bindLarkNativeConsumers`、两处装配桥调用和 `Clients() *lark.ClientFactory`。`lark_managed_program` 观察同一所选运行对象的 ManagedProgram，无程序解析、CLI／凭据探测或新工厂。平台内部通知绑定改取该对象的原生 MessageReader，仍共享同一个工厂、账号队列、存储与关闭协议。

没有修改持久 schema 或迁移格式。原群／人员成员回执、Selection 严格 RawMessage、历史关系快照和未知结果重开沿既有样本验证；没有重写历史正文、身份、Seq、消费或接续证明。

## 验证与证据

架构检查覆盖 boot 和全部 Room 生产依赖，拒绝三平台原生运行及 builtin／应用适配；新增 types 只允许实际核对过的中立闭包。矩阵验收器仅增加精确的 lark/types 例外，未放宽整个平台前缀；platformtools 不依赖飞书类型。

| 公开入口 | 独立 module 构建／依赖／新根启动 | 本地证据 |
| --- | --- | --- |
| GitLab＋Scion（排除飞书） | 通过；没有飞书原生运行、builtin 或应用适配 | `.local/acceptance/platform-matrix-2e3-lark-excluded-final/` |
| GitLab＋飞书＋Scion | 通过 | `.local/acceptance/platform-matrix-2e3-full-final/` |

两组均通过静态声明、离线 help、启动、Room 创建／打开、平台／工具发现及进程关闭；没有平台 CLI 执行，排除组合没有飞书私有凭据目录。`go list -deps ./boot` 已不含三平台原生运行包及 GitLab OAuth／Scion Workspace 后端。

组件验证包括飞书原生查询与协议解析、关系校验、保存内容、账号／权限及原适配。新增验证覆盖 ChatQuery 的用途／ID／分页边界、旧消息再次严格解码、诊断状态／JSON／Cause、只提供 QueryChats 的所选实现、固定 Audience、锁外 Call、账号版本变化后的迟到结果和缺消息／聊天能力拒绝。

定向 integration 覆盖账号检查／授权及共享订阅恢复、人工聊天／群／人员私聊、精确查询、成员／Selection 并发变化、不可变回执重开、旧消息、saved-target／文档、精确入口、Agent 能力展示、原生／Space 程序与凭据隔离、通知升级和查询结清。组件与 Room 的最终输出分别保留在 `.local/acceptance/platform-lark-2e3-components.jsonl`、`.local/acceptance/platform-lark-2e3-room.jsonl`。

账号、聊天查询、旧消息撤权、文档撤权、成员人员验证、Selection 草稿变化及通知取消／关闭结清另经定向 race 验证通过。

回归中修复测试夹具的既有装配差异：composeLarkSearch 曾在账号测试运行对象替换后继续保留旧通知绑定，导致升级后从旧程序路径读取并记录 cli_unavailable。现在只在无状态／无 worker 的夹具装配阶段按实际所选运行对象重新绑定；原通知升级、身份及回执断言保留，生产生命周期未改。

代表复验命令（输出目录须尚不存在）：

```sh
go test ./internal/platform/lark/... ./internal/platform/larkauth ./internal/app/builtinplatforms/lark ./internal/architecture -count=1 -timeout=180s
go test -tags=integration ./internal/room -run '^Test(SelectedLark.*|LarkChatPicker.*|LarkPlatformAndMembershipReadBoundary|LarkDocumentTool.*|LarkSavedTargetExactEntryRead|PlatformMember.*|PlatformSelection.*|ManagedLark.*|UnselectedConnectionRuntimeDoesNotAcquireLarkResources)$' -count=1 -timeout=300s
go test -race -tags=integration ./internal/room -run '^Test(SelectedLark.*|SelectedAccountVerification.*|SelectedConnectionRuntimeConsumesAccountFamily|UnselectedConnectionRuntimeDoesNotAcquireLarkResources|LarkChatPicker.*|LarkPlatformAndMembershipReadBoundary|LarkDocumentToolRejectsUnboundMembersAndRevokesInFlightRead|PlatformMemberPrivateRejectsChangesDuringVerification|PlatformSelection(GroupCandidatesRecheckDraftAfterNativeRead|RejectsDraftChangedDuringGroupVerification)|Messages(DisableTimeoutKeepsDurableVersionAndWaitsForSearchSettlement|ShutdownRetainsStoreUntilSearchSettlementAndSupportsRetry))$' -count=1 -timeout=180s
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output .local/acceptance/platform-matrix-lark-excluded-new --platforms gitlab scion
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output .local/acceptance/platform-matrix-full-new --platforms gitlab lark scion
```

## 停止点

三个平台的编译排除批次已分别闭合；下一步为 2e.4 八组合完整联合复验。两组公开入口 smoke 与定向业务／race 证据不代替八种能力集合全部适用的有状态业务验收；原初次八组合失败记录保留。

未选／未绑定飞书的受控检查使用非法程序覆盖验证不进入程序解析，并核对无飞书私有根及账号执行 Call；真实二进制 CLI 哨兵只证明无程序执行，不追踪所有 stat／LookPath。有账号 worker、共享资源、旧数据缺必要能力链的完整组合证据仍留 2e.4。产品资源字节、辅助程序、归档与安装继续由 P5 证明。

本批没有真实平台／模型／浏览器、Linux 或发行包验收，没有部署、迁移日常数据或远端业务写入。
