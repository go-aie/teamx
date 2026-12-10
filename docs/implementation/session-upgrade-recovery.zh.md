# 升级后的会话恢复与等待反馈修复

日期：2026-12-10。范围限定为现有 Session 轮换、输入续办、恢复反馈及对应升级回归，不新增恢复协调器或持久化格式，不切换日常服务。

## 已复现的缺口

1. 启动恢复在 `componentOptions()` 出错时跳过了配置核验，仍可能将原 Session 标为可恢复。使用正常关闭的后端和损坏的能力快照即可复现。
2. 已保留输入工作的恢复申请在等待生命周期准入时，维护轮询会重新启动输入检查。`continuationEligible()` 在轮询期间拒绝准入，可能反复打断同一次恢复申请。这是可以复现的竞争，不据此将原现场定性为永久死锁。
3. 纯 `max_tokens`／`max_turn_requests` 留下健康 Session 和未完成工作；公共指令升级后原 Session 不再兼容，但旧的故障历史分类不把这种结构化限额视为恢复候选。真实 DSH 的正常关闭、公共指令变化及重启用例复现了该阻断。
4. Busy／Conflict 只安排内存中的短重试，持续等待缺少持久安排和诊断；界面又隐藏恢复期间的诊断，续办提示还可能遮盖真正的恢复等待信息。

## 修复边界

- 配置构造失败明确阻断恢复，保留错误；不将其当作兼容，也不直接换代绕过。
- 有未完成工作且恢复申请在途时，沿用普通回合准入的既有做法，完成最近一次输入检查对应的申请。生命周期入口继续检查原输入交付、动作结果及后端结清。
- 仅当不兼容错误、原结构化限额结束类型和精确 WorkID／execution 对应的开放工作同时存在时，补充安全换代候选。已阻断或耗尽的工作不取得新额度。候选仍经过用户意愿、停止、模型／能力、原轮换、物理结清和未知动作等原门禁；不修改旧 backend.json 或重放旧调用栈。
- 普通准入竞争保留一次 100ms 重试；持续竞争复用现有 admission 阶段、退避、次数及持久化。后续继续从原操作及引用重新准入，不因冲突创建替代业务目标。
- 反馈直接投影既有门禁和时间：服务就绪、运行环境／任务就绪、输入／操作核验、续办时间和准入退避分别说明。核验受阻不再表现为正在推进；用户暂停与启动时内部暂停保持区分。完整错误只在折叠诊断中显示，恢复期间也可查看。

业务权威继续分别属于执行后端、Room 轮换流程和成员 Actor；UI 不决定重试或修复，不增加 Agent 侧恢复记账。

## 验证

- `TestSessionRecoveryStartupRejectsInvalidConfiguration` 与 `TestSessionRecoveryAdmissionKeepsCompletedInputInspection` 在修改前失败，修改后通过。
- 新回归覆盖 Busy／Conflict 的短竞争、持续退避、持久安排重新加载、等待中暂停、恢复后原 WorkID 保留，以及结构化限额的工作身份／代次／回合不匹配、用户停止和拒绝分支。
- 扩展 `TestWorkContinuationRecoveryStartup`：保留原中断、暂停、停止、未结清、混合硬错误和 Workspace 门禁，并补充配置变化及两种纯限额升级后安全换代；旧后端证据字节保持。
- Room 恢复／轮换／续办定向回归与相关 race、DSH／SRT／agent 组件回归及相关 vet 通过。前端 `node --test internal/web/tests/web_*_test.mjs` 共 1144 项通过。
- 冻结候选源码、macOS core 归档完整 smoke 和同候选 CLI／Node／DSH 的真实升级续办通过。真实 DSH 用受控本地模型上游执行：原正式输入已确认，原本地步骤只写一次；正常关闭后改变公共指令，自动换代并完成剩余步骤；旧后端证据不变，独立成员原工作不重复。该结果不代表真实外部模型或平台写入验收。
- 既有 integration 用例 `TestInputUpgradeRotatesSettledDSHContract` 的旧断言拒绝指令中任何 `turn_number=current_turn`，与现有协作提问指导冲突；在原 HEAD 生产代码的 overlay 基线中同样失败。本次未修改该断言，未将整套 integration 记为通过。

私有源码清单、回归日志、归档和真实运行报告位于 `.local/session-upgrade-recovery-20261210/`。候选基于 `989823587feb` 和本次明确列出的文件差异，不包含工作区其他文档改动。

## Linux 与采用状态

初次 Linux 验收受 SSH banner 超时阻断，用户确认先提交修复。连接恢复后，2026-12-10 使用干净提交 `86931e4df235329e1f3062a9172e2738001f5106` 完成补验，未使用工作区后续未提交改动。

最终产物为 `teamx-dev-86931e4df235-linux-amd64-standard.tar.gz`，SHA-256 为 `0398b69401b2ab05bf2cb7cc871848213f30f41a3ede9e7972683098ae3a680a`；组合是 GitLab＋飞书＋Scion、`legacy-full/v1`。原生 Linux 构建和完整归档 smoke 通过。

| 隔离 Linux 验收 | 结果 |
| --- | --- |
| 原安装器安装旧包、systemd 认证控制面及 SRT／DSH 初始化关闭 | 通过 |
| 旧包升级到最终新包 | 通过，安装身份和管理 token 保持；新包 SRT 检查通过 |
| 一致备份、原路径恢复及显式停止 | 通过，恢复原程序和身份，停止状态保持 |
| 最终新包的公共指令升级续办 | 真实 DSH／SRT、普通 UID 999 下通过；原 WorkID 保留，自动换代后只完成剩余步骤 |
| 原执行与业务结果核对 | 原执行先结清；旧 backend.json 字节不变，原本地效果只写一次，独立成员工作没有重复 |

安装服务与运行探针均使用普通账号、`NoNewPrivileges` 和空 capabilities。模型上游为受控本地响应，无真实模型或外部平台写入。完整 e2e 测试二进制编译成功，实际执行范围是上述安装流程与 `TestWorkContinuationRealRuntimeFailure/instructions-upgrade`，不将其他未运行的 e2e 用例记为通过。完整编译在备用限定编译任务启动前已完成；备用任务已停止，最终使用完整编译产物。

构建任务限制 CPU／内存，验收使用独立 systemd 容器、私有数据目录、关闭外部网络且不发布端口。结束后容器和本次测试镜像均已删除；原日常服务的 PID、启动时间、可执行文件和 unit 摘要前后一致。私有源码归属、包摘要、验收报告和清理审计保存在 `.local/session-upgrade-recovery-linux-86931e4/evidence/`，汇总为 `report.json`、`audit.json`。

本次修复的 Linux 隔离验收已通过；本地与 Linux 日常服务均未升级。该结果不替代真实 SSO、真实外部模型或平台账号验收，也不将先前现场最终自动恢复归因于本次尚未部署的修改。
