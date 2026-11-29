# 仓库脱敏 S0：范围冻结与备份

日期：2026-11-29。状态：**S0 已完成；S1～S4 未实施**。依据 [脱敏方案](../REPOSITORY-SANITIZATION-PLAN.zh.md)，本阶段仅做核查、分类、冻结和备份。未修改业务源码，未创建提交，未改写历史、推送、移动 tag 或操作运行服务。

## 冻结输入

- HEAD：`b71183d14190ac1c219ad1600e262229eda370a4`。原审计之后新增 1 个提交，涉及 59 个文件；本地全部引用共 259 个可达提交、7,904 个唯一 blob、4 个 tag 对象，HEAD 有 2,190 个文件。
- 增量核查覆盖新增 Git 对象和未提交开发文件；排除可重建的 verifier 依赖、独立且干净的发行仓库，以及隧道运行配置，排除项有私有清单。
- 私有目录：`~/.local/share/teamx-sanitization/20261129-190026-S0/`。不在 Git 仓库内；目录权限 0700，普通材料 0600。原值、替换候选、完整引用观察和提交元数据只保存在此处。
- 保存完整 `.git` 副本、全引用 bundle、工作区状态、暂存/未暂存二进制补丁及工作文件归档；79 项开发文件状态中，78 项文件已归档，1 项删除状态已记录。没有复制运行时凭据文件。
- bundle 校验、私有 `.git` 完整对象检查、从 bundle 恢复的全部引用逐项比对通过；78 个归档文件的 SHA-256 与恢复内容一致。保留原工作区的其他改动。
- 冻结后其他任务修改了 `docs/SESSION-RUNTIME-COMPATIBILITY-PLAN.zh.md` 并新增 `docs/implementation/session-runtime-retirement.zh.md`；两份文档另存旁路归档，补查未命中本轮身份模式、凭证模式或已知凭证。它们不改变已冻结的 Git 输入或原始工作区归档，后续接续时须复核这类并发变化。

## 分类与历史边界

- 原有 47 个文件候选全部纳入，补充增量、工作区和精确部署上下文后，共 70 个文件：61 个仅当前通用化，9 个涉及当前及历史清理。后者有 5 个当前已无部署原值或已删除，S1 仅复核，S2 仍覆盖其旧版本/旧名。
- 历史清理只纳入已确认的公网服务器地址、部署域名、私有部署根目录，以及与实际部署关联的 UID 上下文。通用 root/teamx 账号和不相关数字不做全局替换。
- 最早涉及提交：`621409bc322d959c9caafc4cb67275052e314df2`；父提交：`f7226dbb3c4bc3974454965514ba16a06930a40f`。冻结敏感值的原文及必要编码形式在此前可达对象中为零命中，未扩大原定历史边界。
- main 的冻结计数为 250 个提交，边界之后有 58 个提交可能改变 SHA。这是影响范围，不表示 58 个提交均需改内容；S1 提交形成后必须重新计数。
- 保留正常提交与原本为空的提交；仅允许删除因脱敏变空的提交和失去必要合并作用的新增退化空 merge，每条删除都须在 S2 核查。已保存逐提交父关系、作者/提交者、两种时间及原时区。
- GitLab/飞书旧非凭证身份记录按约定保留。Scion 旧验收目标、个人路径和局域网记录未发现独立需保密的服务器内容，亦仅当前通用化。官方产品地址、模块归属、作者、许可证、依赖/产物摘要和必要格式 fixture 保留。
- 42 个历史图片对象与原审计一致，均在上述边界之前已可达，原 OCR 未命中本轮部署禁入值，逐对象决定保留。此结论不代表完成全部业务隐私或逐像素审核。本阶段未列出历史删除路径；若后续发现图片含真实凭据等新项，须重新评估。

以下分类描述后续处理范围，不表示 S1/S2 已执行。精确行号、工作区哈希和逐项理由另存私有 `candidate-decisions.json`；历史、图片及通用保留项分别有独立清单。

| 文件 | 分类 | 处理理由 |
| --- | --- | --- |
| `.teamx/teams/scion-parallel-development/OVERLAPPING-FILES.zh.md` | 仅当前通用化 | 公开模板去除固定身份，同步说明及提示词 |
| `.teamx/teams/scion-parallel-development/README.md` | 仅当前通用化 | 公开模板去除固定身份，同步说明及提示词 |
| `.teamx/teams/scion-parallel-development/TESTING.zh.md` | 仅当前通用化 | 公开模板去除固定身份，同步说明及提示词 |
| `.teamx/teams/scion-parallel-development/overlap/prepare.py` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `.teamx/teams/scion-parallel-development/prompts/architect.md` | 仅当前通用化 | 公开模板去除固定身份，同步说明及提示词 |
| `.teamx/teams/scion-parallel-development/prompts/developer.md` | 仅当前通用化 | 公开模板去除固定身份，同步说明及提示词 |
| `docs/AGENT-INPUT-STREAMS-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/GITLAB-IMAGE-SEND-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/GITLAB-OAUTH-CONNECTION-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/MACOS-DISK-CLEANUP-REFERENCE.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/PLATFORM-INTERNAL-CAPABILITIES-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/PLATFORM-REFERENCE-AND-FOLLOWUP-REFACTOR-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/ROOM-SCHEDULING-AND-SCION-PARALLEL-DEVELOPMENT-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/SCION-ISSUE-REVIEW-NOTIFICATION-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/SCION-NOTIFICATION-INTEGRATION-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/SCION-SOFTWARE-DEVELOPMENT-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/WORKSPACE-AND-MULTI-USER-ANALYSIS-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/casdoor-login.zh.md` | 当前及历史清理 | 需保密部署入口、私有路径或部署 UID 上下文；当前仅复核 |
| `docs/gitlab-oauth-g5-acceptance.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/README.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/architecture/plugin-handoff.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/conversation-platform/GITLAB-CONNECT.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/conversation-platform/GITLAB-MEMBER.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/conversation-platform/GITLAB-SELECTIONS.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/conversation-platform/GITLAB-SETUP.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/conversation-platform/SELECTIONS.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/conversation-platform/SETTINGS-ACCEPTANCE.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/gitlab-image-send-s3.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/gitlab-image-send-s4.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/gitlab-image-send-url-write-sample.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/lark-connection-authorization-a1.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/lark-connection-authorization-a4.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/lark-image-send-s4.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/lark-search-cutover.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/legacy-agent-inbox/AGENT-POLICY-ACTION-SIMPLIFICATION-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/legacy-agent-inbox/ASSISTANT-NOTIFICATION-INBOX-PLAN.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/opencsg-auth-preflight.zh.md` | 当前及历史清理 | 需保密部署入口、私有路径或部署 UID 上下文；当前仅复核 |
| `docs/implementation/platform-program-dependencies.zh.md` | 当前及历史清理 | 需保密部署入口、私有路径或部署 UID 上下文 |
| `docs/implementation/room-image-attachments-acceptance.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/scion-parallel-acceptance.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/scion-parallel-environment.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/implementation/space-deployment.zh.md` | 当前及历史清理 | 需保密部署入口、私有路径或部署 UID 上下文 |
| `docs/installation.zh.md` | 当前及历史清理 | 需保密部署入口、私有路径或部署 UID 上下文；当前仅复核 |
| `docs/linux-deployment.zh.md` | 当前及历史清理 | 需保密部署入口、私有路径或部署 UID 上下文 |
| `docs/opencsg-login.zh.md` | 当前及历史清理 | 需保密部署入口、私有路径或部署 UID 上下文 |
| `docs/reference-followups-acceptance.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `docs/scion.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `internal/platform/lark/notification_content_test.go` | 仅当前通用化 | fixture 身份通用化，保留格式、关联与测试行为 |
| `internal/platform/scion/repositories_test.go` | 仅当前通用化 | fixture 身份通用化，保留格式、关联与测试行为 |
| `internal/room/platform_gitlab_image_send_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/platform_gitlab_oauth_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/platform_lark_reply_dsh_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/platform_lark_send_dsh_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/platform_program_scion_integration_test.go` | 仅当前通用化 | fixture 身份通用化，保留格式、关联与测试行为 |
| `internal/room/platform_scion_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/scion_collaboration_continue_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/scion_collaboration_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/scion_parallel_collaboration_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/scion_parallel_environment_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/service_hosted_test.go` | 当前及历史清理 | 需保密部署入口、私有路径或部署 UID 上下文；当前仅复核 |
| `internal/room/service_initial_config_test.go` | 当前及历史清理 | 需保密部署入口、私有路径或部署 UID 上下文；当前仅复核 |
| `internal/room/workspace_scion_real_test.go` | 仅当前通用化 | 真实操作固定身份/目标，改为显式输入或已验证连接 |
| `internal/room/workspace_scion_test.go` | 仅当前通用化 | fixture 身份通用化，保留格式、关联与测试行为 |
| `internal/web/tests/web_app_test.mjs` | 仅当前通用化 | fixture 身份通用化，保留格式、关联与测试行为 |
| `internal/web/tests/web_markdown_test.mjs` | 仅当前通用化 | fixture 身份通用化，保留格式、关联与测试行为 |
| `internal/web/tests/web_room_events_test.mjs` | 仅当前通用化 | fixture 身份通用化，保留格式、关联与测试行为 |
| `scripts/test_prepare_scion_overlap.py` | 仅当前通用化 | fixture 身份通用化，保留格式、关联与测试行为 |
| `tools/gitlab/README.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |
| `tools/scion/README.zh.md` | 仅当前通用化 | 示例/验收记录去除具体身份或环境，保留真实结果及限制 |

## 引用与远端观察

- 已在线读取 origin 与 upstream 公布的全部引用，并仅抓取到仓库外的私有审计库；没有 fetch 到当前工作仓库，也没有改变其引用。观察时 main 与本地跟踪引用一致。远端比本地多出的 2 个提交及 1 个 blob 已补查；其中提交消息包含允许保留的 GitLab 非凭证元数据。
- upstream 承载四个旧版本 tag，与 GitHub 发行工作流相符，是本轮发行目标候选；origin 为另一开发端点。两者分别冻结观察，不据此默认向两个远端推送。S3 按显式目标清单执行，开始前再次确认目标及引用无漂移。

| 引用 | 冻结旧值/决定 |
| --- | --- |
| 本地 main | `b71183d14190ac1c219ad1600e262229eda370a4`；后续在隔离候选中清理 |
| origin/main | `f5814b0e4a1c7a8ca66333907edafd5cc22fe3ab`；含敏感链，若列为切换目标则需处理 |
| upstream/main | `d61bb9d114747a287f93e3d37f827e7e3d1d6c02`；含敏感链，后续以显式旧值约束更新 |
| origin 的文档分支及两条 MR 引用 | 不包含本轮敏感边界；冻结原值并保留，不删除正常分支/MR |
| 两个本地备份引用、其他本地分支 | 不包含本轮敏感边界；保留对象不变，不把私有备份引用带入发布清单 |
| `refs/tags/v0.0.1` | `afff0a75805aed29ba5df5c87e11c349f7125099`；tag 对象及目标提交均保持不变 |
| `refs/tags/v0.0.2` | `083d477f270e1feca0bcd1b0ef8db26476b275bc`；tag 对象及目标提交均保持不变 |
| `refs/tags/v0.0.3` | `bbc58b61e63b1c2d64b4e2589eb8a3d2bc4e9e88`；tag 对象及目标提交均保持不变 |
| `refs/tags/v0.0.4` | `d627c496a006e89294eab7356c686965956a8744`；tag 对象及目标提交均保持不变 |

完整远端地址、全部引用旧值、tag 解引用值和分支计数保存在私有清单。新值只会在 S2 候选验证通过后填写；S0 没有预先推算或写入新的 SHA。未检查的 Release 附件不标记为已通过隐私审核。

## 扫描与验收结果

- 固定 Gitleaks v8.24.3，以 Go 模块构建元数据及工具 SHA-256 固定版本。全本地引用复扫 117 条候选，与原审计逐位置一致；远端审计库 111 条均属于原已核查候选；工作区快照 13 条已逐项确认是字符集校验、WebSocket fixture、业务标识 fixture 或 JavaScript 表达式。三个扫描的退出码 1 表示检出了上述候选，不作为真实凭据结论。
- 另按敏感字段模式检查工作区的 104 处字面量，逐位置保存分类；新增两个为合成会话使用的隔离 fixture，其余与原审计字面量一致。新增提交中的 14 处模式候选也已核对，没有未解决凭据候选。
- 从原五个本地私有来源只在内存提取 32 个去重凭证候选，原文/Base64/URL 编码与 8,167 个本地 blob/commit/tag 对象比对，命中 0；与 2,261 个当前开发文件快照及远端新增对象比对亦为 0。未复制凭据来源文件，未拿凭据访问平台来验证有效性。
- 文件路径、提交/tag 消息及二进制另有检查；历史内容仍能命中冻结敏感值，这是待 S2 处理的输入，不是已清理证据。当前和历史分类均可由冻结清单及备份重现。
- 覆盖范围不包括托管平台未公布/不可读取的对象、外部缓存、fork、Release 附件及 CI 产物；S3/S4 按各自阶段核查，不承诺未知副本已清除。

S0 的交付是可恢复的私有基线、分类清单和引用旧值。S1 只按当前清单修正内容；S2 必须以包含 S1 有边界提交的新快照作为输入。
