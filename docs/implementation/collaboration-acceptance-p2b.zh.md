# 协作验收、技术请求与交付修订 P2b

日期：2026-12-10。对应[协作执行与 UI 改进方案](../COLLABORATION-EXECUTION-AND-UI-REFINEMENT-PLAN.zh.md)的 P2b，依赖已有 P1 进展投影。新增接口沿用原 Runner、Execution 快照、Room 定向输入、MemberAgent、认领与完成 owner。本期不包含 P3 侧栏重构、P4 拓扑或 P5 真实模型／真实 Scion 组合验收，未操作现场房间或远端任务。

## 写入合同

- `acceptance` 仅限准确 Lead／operator，必须提供当前 `Execution.Revision`、准确 `delivery_id` 和服务端生成的 `delivery_digest`。原交付保留不变；结论追加在原 Execution 中，reviewer、时间和验收 epoch 由服务端取得。`status` 返回 `current_acceptance_id`、交付版本和验收记录。
- 结论分为 `accepted`、`ready_for_review`、`needs_verification`、`changes_requested`。检查记录准确 commit、描述、结果、实际执行者、证据引用及 `author_report`／`independent_execution`／`manual` 来源。外部引用是评审者提供的记录，不伪装为受管工具回执；代码正确性、自然语言要求和检查充分性由实际评审者负责。
- 接受或提交评审至少需要一项通过的检查；已记录失败、必需检查未通过或原未验项未逐项处理时拒绝。未验项使用零基索引和准确原文，说明 `verified` 或有理由、有证据的 `out_of_scope`；`review_pending` 仅用于 `ready_for_review`。原生独立评审限制仍在原完成路径中权威检查，不能靠范围外声明绕过。
- `finish` 必须引用当前交付和最新有效结论。`close_completed` 需要 `accepted`；`submit` 需要 `ready_for_review`，且远端返回准确 ReviewID、revision、head。版本核验仍只是远端版本存在性，不代表独立测试。原 scope／依赖、claim Inspect、fencing、物理结清和 Transition 流程保留。
- `Delivery.Notes` 保存未来交付的历史／范围外提醒，`Unverified` 继续表示真实未验项；旧字符串不自动分类。`delivery` 修订须提供 `supersedes_delivery_id` 和 Execution revision，且已有生效的技术请求。保留原 baseline、分支／操作范围和准确依赖。补充核验可使用同 commit，代码返工必须提交新准确 commit。实际作者取原 worker 身份，代记录者单独保留；Lead 不能改写作者交付。

示例以实际 `status` 返回值为准；正文通过 `--input FILE|-` 提供：

```sh
teamx collaboration acceptance --assignment ID --id REVIEW_ID --revision 7 --input - <<'JSON'
{"acceptance":{"delivery_id":"DELIVERY_ID","delivery_digest":"STATUS_DIGEST","decision":"accepted","checks":[{"commit":"EXACT_COMMIT","description":"实际检查","result":"passed","source":"manual","executor":"ACTUAL_VERIFIER","evidence":["ACTUAL_RECORD"],"required":true}],"resolutions":[],"summary":"技术结论"}}
JSON
teamx collaboration finish --assignment ID --id FINISH_ID --input - <<'JSON'
{"action":"close_completed","delivery_id":"DELIVERY_ID","acceptance_id":"REVIEW_ID"}
JSON
```

这些接口的 `--revision` 指 Execution.Revision；`pause`／`continue`／`reconcile` 继续使用 ControlRevision。完整 JSON、修订和评审示例见各子命令 `--help`。根 parser、专属 help、HTTP DTO、执行凭据路由、角色检查、公共 Agent guide／usage、默认协作指引及 Scion restricted guidance 同步更新。

## 补充核验与返工

`request_changes` 区分 `verification` 和 `rework`，引用当前交付、保存的验收结论或本 Assignment 的准确已公开原问题，使用稳定 ID 和 Execution revision。负责人自己能完成的核验不必交回 worker。

请求写入前检查准确成员／Assignment、当前 scope／依赖、原认领、原 action／input 恢复门禁和受管工具配置。请求不能解除暂停／停止、覆盖撤权、重领任务或绕过未知动作。普通定向消息继续不能开放 `delivery_ready` 的业务准入。

技术请求生效即提高原 Execution 的验收 epoch，使旧结论立即失去完成资格。原 Room 发布稳定定向输入给同一 Membership；保存与发布之间中断时，原维护恢复同一请求和原消息回执，不生成第二次认领。新消息产生正常后续输入，保留原 HandoffSeq、read proof、WorkContinuation 和 Session 引用，不重放旧回合／旧工具。

原 finish 在写入前已物理停止成员时，通过原成员装配路径恢复同一成员的运行地址。只有旧地址实际 Wait 结清后，host 才能按旧地址比较替换 Room 中的运行目标；不新增成员、不改变 Room revision／消费游标。重试检查已有目标和原发布回执，避免重复装配。服务重启继续先暂停业务，必须走原操作员恢复入口，不能因有待发技术请求自动运行模型。

## 回执、恢复与容量

交付、验收和技术请求先匹配原 ID／正文／请求 revision，再检查当前 revision。同 ID 改正文／作者／目标被拒绝；旧交付回放返回原记录，不把当前交付回滚。后续结论、技术请求和修订通过原 Runner 串行承诺，固定 Assignment 身份独立于可替换快照保存，避免无锁身份查找与快照追加竞争。

完成尝试记录原引用、`failure_stage`、`native_started`、完成与被替代状态。确定尚未进入原生 Transition 的失败，可以原 ID 重试；只有物理结清已确认，显式技术请求才能替代它。原完成回执仍保留，旧 ID 返回 `collaboration_finish_superseded`。一旦原生写入可能已发出，pending 原意图保留，只读核对结果；不能通过新 ID、修订、技术请求或启用工具重放 close。旧快照缺少新字段仍可读取，旧 pending 意图沿原 Inspect／结清恢复，不伪造验收。

每个 Assignment 最多 32 个交付版本、64 条验收、64 条技术请求及 64 个完成尝试；单条验收最多 64 项检查／处理，文本和证据引用有逐项上限。原 8 MiB 快照预算预留身份封装空间，追加前预检，超限返回 `collaboration_execution_capacity`，不发布输入、不执行原生写入、不裁剪历史。

P1 投影补充技术请求阶段、当前验收和完成写入前失败的下一动作；已保存接受／待提交评审与原生完成分别呈现，不把保存结论计为完成。Web 只补接后端 `delivery_accepted`，使已明确处理的原未验项不再误挡最终结果；仍要求原生完成、版本吻合和物理结清。侧栏、入口与完整状态呈现留 P3。

## 本地验证与边界

复验入口：

```sh
make test TEST_PACKAGES='./internal/app/collaboration/... ./internal/platform/scion ./internal/app/builtinplatforms/scion ./internal/architecture'
go test -race ./internal/app/collaboration/... -count=1 -timeout=2m
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaboration(AcceptanceTechnical|AcceptancePrewrite|Execution|Lifecycle|Recovery|Coordination|Dispatch|Progress|Lead)|TestScopedHelp|TestUsageSkill'
node --test internal/web/tests/web_app_test.mjs internal/web/tests/web_auxiliary_test.mjs \
  internal/web/tests/web_navigation_test.mjs internal/web/tests/web_update_connection_test.mjs
make test-e2e-check TEST_PACKAGES=./internal/room
```

覆盖未验项／失败检查／错误 commit、带证据的范围外处理、原结论重试、旧版本重试、真实技术准入、同成员定向输入与修订、新验收完成、原生后继解锁、Review handoff、Lead／worker 权限、暂停／未知结果、完成前失败重试与显式替代、发布间隙重启和容量预检。Room 测试使用真实 HTTP、原 Room／MemberAgent／输入／Runner 和受控平台进程；模型及 Hub 为受控组件。

本地结果：上述核心／平台／架构回归通过；应用层全包 race 通过；Room 的执行、协调、派发、恢复、进展、Lead、新增技术请求／完成前失败及 help／usage 综合 race 通过（220.589 秒），技术请求／完成前失败、真实 CLI 验收与 help／usage 的小范围 race 复验通过（28.461 秒）；最新进展投影与两条恢复链路的 Room race 再验通过（22.980 秒），最新应用层全包 race 通过（24.555 秒）。前端四组共 268 项通过；e2e-check 编译通过。测试曾发现整份快照替换与无锁身份读取竞争，以及已结清成员接续时运行地址／冻结配置／原回合恢复问题，修复后对应 race 链路与综合批次通过。e2e-check 只证明编译；本期不计真实浏览器、真实负责人模型或真实 Scion 验收。P2a 的能力准备仍需具备，P3／P4／P5 分别实施与退出；日常服务未升级。
