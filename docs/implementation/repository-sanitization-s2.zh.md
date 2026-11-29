# 仓库脱敏 S2：隔离历史重写与本地复核

日期：2026-11-29。状态：**S2 已完成；S3、S4 未实施**。依据[脱敏方案](../REPOSITORY-SANITIZATION-PLAN.zh.md)和 [S0 分类](repository-sanitization-s0.zh.md)，在仓库外完成有限范围的历史重写、全引用复扫和结构核对，交付可供 S3 切换的本地候选。原工作仓库、现有 worktree 和远端均未改写。

## 冻结输入与交付位置

- 过滤输入包含 S1 修正提交 `a4efe11d1edb5be7ccade2fbcc32a947303062ea`，main 为 251 个提交；保存本次引用、未提交开发文件、补丁、哈希和独立 bundle，保留其他任务的修改。
- 除普通引用外，补齐两个 detached worktree HEAD，包括一个已失效 worktree 的残留 HEAD；另纳入 S0 已抓取的远端公布引用及两个远端独有提交。最终冻结 22 条引用、262 个可达提交。本阶段没有刷新或修改远端，S0 的远端观察不代表 S3 执行时仍无漂移。
- 私有目录为 `~/.local/share/teamx-sanitization/20261129-193227-S2/`，目录 0700、普通材料 0600。精确规则、原始备份、完整提交映射、逐引用旧新值、扫描和检查日志均留在此处，不提交到 Git。
- `clean.git` 保存全部 22 条已复核引用，供完整核对；`candidate.git` 仅保留清理后的 main 和四个旧 tag，供后续切换。`candidate.bundle` 是后者的独立可恢复备份，SHA-256 和最终 main 见私有 `candidate-manifest.json`。不能发布整个私有目录或 `clean.git` 的审计／备份引用。
- 过滤后的 main 为 `477f27a9cab1e9e4d370048032a13520fef198bb`，源码树与 S1 冻结树完全一致。在此基础上单独新增一个仅包含本记录和方案状态更新的文档提交；最终候选 main 不等于这个过滤后 SHA，其准确值由私有清单记录。

## 过滤范围与提交核对

使用固定 [git-filter-repo v2.47.0](https://github.com/newren/git-filter-repo/tree/v2.47.0)，记录工具版本标识及源码 SHA-256；本地帮助确认支持 `--sensitive-data-removal`。实际使用精确文本规则、空消息规则、`--prune-empty auto`、`--prune-degenerate auto` 和 `--preserve-commit-encoding`，仅过滤确认敏感边界之后的范围，没有使用 `--force`。

边界仍为 `621409bc322d959c9caafc4cb67275052e314df2` 的父提交 `f7226dbb3c4bc3974454965514ba16a06930a40f`，没有跨越旧版本边界。6 条引用需要更新：main、两条远端跟踪引用、两条远端 main 审计引用，以及一个包含敏感链的 detached worktree 审计引用。其余 16 条引用对象完全不变。

历史只替换已冻结的服务器地址、部署域名、私有部署根目录和部署 UID 上下文；未将 GitLab／飞书等获准保留的历史非凭证身份信息加入规则。空消息清单和空删除路径清单经扫描确认，不删除整份历史文档或图片。

实际改变 17 个历史 blob，涉及 S0 确认的以下 9 个文件及其旧版本：

- `docs/casdoor-login.zh.md`
- `docs/implementation/opencsg-auth-preflight.zh.md`
- `docs/implementation/platform-program-dependencies.zh.md`
- `docs/implementation/space-deployment.zh.md`
- `docs/installation.zh.md`
- `docs/linux-deployment.zh.md`
- `docs/opencsg-login.zh.md`
- `internal/room/service_hosted_test.go`
- `internal/room/service_initial_config_test.go`

逐提交核对结果：

| 项目 | 结果 |
| --- | --- |
| 全部冻结引用的提交数 | 过滤前 262，过滤后 262；60 个提交改变 SHA |
| main 提交数 | 过滤前 251，过滤后 251；其中 59 个提交改变 SHA |
| 删除清单 | 0；未删除、压缩、合并或重排普通提交 |
| 保留提交的元数据 | 262 个逐一核对作者／提交者、邮箱、两种时间及原时区，均一致 |
| 父子关系与合并 | 逐一符合提交映射；3 个 merge 的父关系均保留 |
| 提交和 tag 消息 | 敏感值零命中，消息未变；未出现签名移除或编码差异 |
| 文件集合与内容 | 每个提交的完整文件树均等于原树应用精确规则的结果，路径、模式及其他内容不变 |
| 边界前历史 | 192 个提交对象完全不变 |
| `v0.0.1`～`v0.0.4` | tag 对象及目标提交均完全不变 |
| 新增记录提交 | 过滤完成后另加 1 个文档提交，故完整复核库共 263 个提交、候选 main 共 252 个提交 |

完整映射和删除空清单分别保存在私有 `commit-map.json`、`removed-commits.json`；逐引用数量及元数据证据另存。文档提交与 S1 分开计数，没有重置原提交时间。

检查当前源码中的 commit URL，只有两处虚构 GitLab fixture 链接，无需更新真实仓库提交链接。普通历史验收 SHA、依赖和产物摘要保留原意，未机械替换为新 SHA。

## 扫描与本地验收

- 固定 Gitleaks v8.24.3，核对其 SHA-256，扫描完整已复核引用的全部历史，启用解码检查且不采纳行内忽略。117 条候选全部对应 S0 已审查位置，关联行的字节逐一相同；均为已分类的摘要、fixture、字符校验或表达式，没有新增未解决凭据项。退出码 1 表示发现这些候选，不写作扫描零发现。
- 独立扫描全部唯一 blob、commit/tag 消息和树路径，并对冻结敏感值的原文、Base64、URL 编码做精确比较，命中 0；凭证模式扫描没有新增未分类值。已接受公开的历史平台身份信息不计作失败。
- 从原五个本地私有来源仅在内存提取 32 个去重凭证候选，其原文及上述编码形式在全部候选对象中零命中；未复制凭据来源文件，也未使用凭据调用平台。
- 42 个历史二进制图片对象与 S0 已逐项决定保留的集合完全一致，没有新增或修改图片。本结论限于本轮冻结敏感项，不表示所有业务隐私均已完成逐像素审查。
- 在隔离库中清除 reflog 和不可达旧对象，将 filter-repo 元数据移到库外，删除私有 origin 配置；完整 `git fsck --full --strict --unreachable --no-reflogs` 通过。另按磁盘中的全部对象复扫，确认敏感值零命中、全部对象可达、60 个被替换的旧提交均不存在，无 alternates、旧对象保留包或可发布的原始备份。
- 从清理库建立独立源码 clone，发行资源清单检查通过；按 Makefile 的 `test-e2e-check` 编译 Room e2e 测试通过；应用、Markdown、Room 事件三组前端回归共 245 项通过。过滤后的源码树与 S1 相同，这些检查不宣称新环境的真实平台或模型验收。
- 新增文档和方案状态更新仅改变两份 Markdown，另行检查链接、差异和敏感值；候选 bundle 校验通过，最终引用、对象统计及文件 SHA-256 留在私有清单。

首轮 mirror 没有包含 detached worktree HEAD，扫描候选数量与 S0 存在差异；复核定位后补齐输入并重做候选，最终恢复为上述完整 117 条已审查候选。首次准备时也发现移除 mirror 的 remote 会删除跟踪引用，已改为仅移除配置并恢复所有冻结引用后重做。中间候选留作私有排查材料，不作为交付或成功证据。

## S3 接续边界

S2 交付的是本地候选，尚未完成目标仓库清理。原仓库和现有开发 worktree 仍能访问旧历史，不能再次把旧链推到清理后的仓库。原工作区只更新本记录与方案状态，未提交或改写其 Git 引用；候选中的记录提交已独立形成，后续从清理后的仓库接续开发。

私有 `remote-switch-plan-private.json` 保存 S0 观察的远端旧 SHA、旧 tip 的重写映射，以及拟切换的候选 main；没有执行任何 push。S3 必须重新选择实际目标、读取完整引用、核对保护和并发变化，以明确旧值的 lease 更新；不得直接执行工具日志中的通用强推建议，不推送审计／备份引用。

本阶段没有推送或移动 tag、创建 Release、部署服务、轮换凭据或调用真实平台写操作。远端内部引用、缓存、fork、Release 附件和 CI 产物不在本地清理结论内；S3／S4 按方案继续，不将其标记为已清理。
