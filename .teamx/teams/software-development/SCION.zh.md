# 软件开发团队的 Scion 配置

首次使用 Scion，按 [Scion 使用说明](../../../docs/scion.zh.md)完成登录、连接、成员工具和 Workspace 配置，再发送需求。

## Scion 开发与评审

Scion 使用 `.scion` 和完整原生 ObjectId，不能执行 Git fetch/checkout 或使用 MR refs、40 位 SHA。先核对实际仓库、目标分支、基线、文件状态与测试入口。

- developer 从核实的目标基线建立含 Room、membership 和任务标识的任务分支，修改并测试；明确作者、显式文件路径 commit，再 `land` 发布任务分支。发布后重取实际 head，代码树变化时补测；先查已有任务 Review，再创建并回读对象。
- reviewer 读取 Review 和完整讨论，从对应 revision 核对完整 base/head。在自己的副本检查 dirty、pending 和冲突后 `switch --detach FULL_HEAD`，核实 base=head、detached=true、pending 为空，独立读代码并测试。发布前再核对版本，以 `--revision` 发表普通评审评论，回读真实评论 ID、作者和正文后交 Room。
- developer 修正后在原分支 commit/land，用 `review push NUMBER FULL_HEAD` 更新同一个 Review，再读新 revision，发送 [待复审]；reviewer 对新版本复审。旧版本通过不等于新版本通过。

Room 交接包含实例、canonical repo、真实 Review 链接与编号、target、revision、完整 base/head、实际测试及未验项。三个独立 Workspace 可以共用一个平台账号，平台评论作者相同不代表没有独立检出和测试。

`land` 发布任务分支；`review land` 合入目标分支。当前 Scion 流程只用普通版本化评论，不自动 approve、request-changes、合入或关闭。模板要支持自动合入，须先解决原子版本校验和排队结果限制。未知写入先查远端，不重发或改用 REST 重试。

首次 Scion 协作使用新 Room，保留原 GitLab Room。验证记录见 [Scion 验证与待验项](../../../docs/scion.zh.md#验证与待验项)。
