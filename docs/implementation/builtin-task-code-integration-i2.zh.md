# 内置任务自动集成 I2 执行与结清

2026-12-22，基线 `821df79a` 加工作区 I1、I2 改动。[方案](../BUILTIN-TASK-CODE-INTEGRATION-PLAN.zh.md)的两条交付路径已在受控 Room 跑到结清。启动和进展界面留给 I3，真实 Agent、Scion 与部署联合验收留给 I4。

## 责任与交付

- [任务库](../../internal/app/localtasks/execution.go)从 Room 冻结定义取得最终身份。ReadScope 和 Ready 从原包复用 CodeScope。用户任务全部完成且没有占用时才可领取派生步骤。[领取与恢复](../../internal/app/localtasks/authority.go)沿用原版本、Room 实例、成员任期、Assignment、目标和请求回执。只从 complete 回执识别集成完成，详细结果由 Execution 保存。原 Results、计数、ZIP 和手动操作范围不变。
- [Room 装配](../../internal/room/collaboration_code_services.go)只对内置派生最终任务允许交付准备版本。原有派发、前置交付与结清证明、版本包含检查、最终授权、独立验收及合入回执沿用已有流程。修复走原受管提交。
- [受管交付](../../internal/app/collaboration/code_submission.go)对无修改的首次集成要求准确的准备基线、干净工作区、匹配的检查摘要、至少一项通过的必需检查及证据。失败、未完成的必需检查或未验证项会阻塞。沿用原交付入口，空 paths，省略 message。普通任务首次交付仍要求修改。
- [候选来源](../../internal/app/collaboration/code_publication.go)在原记录中以 prepared 和 prepared_from 标明准备请求。核实准确远端分支和版本，不调用提交和发布。重启后重新读分支，未知 Review 按原请求核对。[Scion](../../internal/app/builtinplatforms/scion/code_review.go)在创建此类 Review 前读取准确目标与来源的文件差异。同版本或不同版本但文件相同均返回 no_target_diff，未创建 Review，需先核对已有合入结果。无法验证差异时同样停止。

## 验收证据

| 层次 | 已检查的边界 |
|---|---|
| [任务库](../../internal/app/localtasks/execution_test.go) | 未冻结、前置不足、并发争抢、错误任期、释放后旧代操作、Review 交接后重开、换候选、落盘后应答丢失、完成回执恢复及重复领取 |
| [真实 Git 与受控 Review](../../internal/app/collaboration/code_commit_test.go) | 普通首次空交付、缺少检查和恢复时缺少许可均被拒。准备版本交付后模拟 Review 应答丢失，重建 Runner 并按原请求恢复。零提交、零发布、一次 Review 创建 |
| [Scion 适配测试](../../internal/app/builtinplatforms/scion/code_review_test.go) | 不同版本空差异、错配版本均未进入下一道门禁。有效差异继续核对目标权限，撤权时零写入 |
| [受控 Room](../../internal/room/collaboration_builtin_test.go) | 三项用户任务，首项归档后重开。子任务自动合入配无修改集成，Lead 审核配集成修复。两条路径均验证最终两个直接前置、独立验收、用户授权、准确目标和四次合入后归档。最终 3 条用户结果，集成已完成且无占用，ZIP 字节不变 |

首次跑两条 Room 路径时未授予最终合入权限，均停在 authorize_final_merge。夹具保留这一停点，核对尚未合入后模拟原用户授权。首次定向 race 在 lead_review 的最终结清阶段超时，清理时记录 local_cleanup cancelled，未放宽等待时间。单独复跑两个模式通过。随后将受控目标、各任务提交、各次合入结果分开建模，核对最后一次独立验收绑定实际合入版本，普通和定向 race 再次通过。首次超时的具体原因未确认。

本机 `.local/i2/` 保留整包回归 apps.log、packages.log，定向回归 final.log、versions.log，以及 race.log、race-room.log 和 race-final.log。协作包整包回归后调整了准备版本检查的拒绝提示，相关交付、缺失前置、换目标、授权和未知合入恢复用例已定向复测。

```sh
go test -count=1 ./internal/app/{localtasks,collaboration,builtinplatforms/scion} ./internal/architecture
go test -race -count=1 ./internal/app/{localtasks,collaboration,builtinplatforms/scion} ./internal/room \
  -run '^Test(BuiltinDerivedIntegration|BuiltinCollaborationRoom|AuthorityRecovery|FrozenScope|CodeSubmissionManagedCommit|PreparedReviewDiff|CollaborationSubmissionWireAndOfflineHelp)$'
```

本轮未在真实 Scion 上运行修改后的 TeamX。I0的原生试验只证明平台可行性。以上受控任务不衡量真实模型质量，也未部署。
