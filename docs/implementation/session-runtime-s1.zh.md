# Session 运行环境兼容：阶段 1

实施范围见[方案](../SESSION-RUNTIME-COMPATIBILITY-PLAN.zh.md#阶段-1新规则与新会话闭环)。阶段 1 建立新格式的验证、模型发布和新会话恢复链路；旧空间修复与线上采用分别属于阶段 2、3。

## 实现

- `srt.InstalledConfig` 生成 `schema_version = 2` 描述。`read_only` 只固定 release 程序树，`host_libraries` 保存由固定 Node／helper 实际链接闭包取得的物理库路径和原观测摘要。
- 受管格式 2 启动时重新核验发布契约、固定程序、宿主发行版／glibc、库物理路径集合、属主／写入保护及真实 sandbox。完整运行摘要仍按原 artifact 顺序与 supervisor 合成，使用当前库摘要；兼容摘要使用 `srt-session-compat-v1`，排除库内容摘要。有效策略的路径和序列化保持原状。
- `agent.CheckExecutionCompatibility` 和 `CheckRuntimeCompatibility` 统一模型两处检查及 DSH 恢复。kind／版本／policy 保持严格比较；两侧兼容摘要都存在时必须一致，缺失时只允许原完整摘要相同。native 零身份不匹配其他执行身份，自定义 SRT 不进入宿主库兼容分支。
- 正常模型 probe 的原子收据新增 `execution_runtime`，保留 `result` 验证事实。读取拒绝未知字段、显式 null 和不兼容的新字段；新身份必须保留原固定程序、CLI 和 ACP Agent 关联。构造快照时深拷贝指针与切片。
- Space 激活和模型发布准备在管理／配置提交锁外核验 launcher；按启动路径、参数与 Artifact 保存当前进程的只读投影。失败让目标明确不可用，不把未准备状态或损坏的新字段解释为需要自动重验模型。加载收据只做本地读取；构造新目标不启动进程、不重写收据。
- Room／默认助理、模型应用、轮换和工作区切换通过原同步入口取得当前身份。已有 generation 和已经准备的操作目标保持冻结；正常恢复后 `backend.json` 记录实际当前完整身份。

格式 0／1、自定义配置仍严格固定全部原依赖。缺少执行字段的旧 SRT 模型收据明确等待维护适配；不从原 `result` 猜补新身份、不重验或覆盖旧模型。没有引入旧摘要映射、备份导入、历史错误解除或新的 Factory 接口。

## 验证入口

本地定向检查：

```sh
go test -tags=integration ./agent ./internal/agent/srt ./internal/agent/dsh ./internal/room -timeout=8m
go test -race -tags=integration ./agent ./internal/agent/srt ./internal/agent/dsh ./internal/room \
  -run 'TestExecution|TestRuntime|TestVersionReuse|TestModel|TestInstalled|TestMemberReasoning|TestDSH.*(Recover|Resume|Rotat|Pending|Stop|Close)|TestWorkspaceSession' -timeout=8m
make test-e2e-check
```

真实 Linux 验收入口为 `internal/room:TestSessionRuntimeLinuxReal`（`-tags=e2e`），必须在带 init／子进程回收器的一次性 Linux 容器或虚机中运行，不在生产宿主更新／降级库。要求固定 release 位于 `/opt/session-release`，完整 Node／SRT／DSH 安装、`bin/teamx` 与 `share/teamx/srt-runtime.json` 来自受控候选；宿主 helper 必须匹配发布契约。`/acceptance/input.json` 是 0600 私有输入，仅包含 `Entry`（模型目录条目）与 `Key`（模型密钥），不可提交。

1. 容器管理员运行 `TEAMX_SESSION_RUNTIME_S1_STAGE=descriptor`，生成格式 2 描述。
2. 降为普通服务账号，清空 capabilities 并设置 no-new-privileges，运行 `before`：真实模型文本／工具 probe、保存新收据、创建新 generation、记住随机私有标记后正常关闭。
3. 在同一一次性容器内更新实际宿主库包，保留程序、发布契约和原描述；不要重新生成描述或模型收据。
4. 新测试进程以同一服务账号运行 `after`：完整摘要变化、兼容摘要相同；恢复原 Session ID／generation，从私有历史回答标记；原模型快照字节不变。随后沿原轮换／pending 协议创建新 generation，核对新身份与正常关闭证据；给该真实已关闭 generation 配置暂停意图，再通过实际 MemberAgent 投递 unread，检查没有启动或消费关闭证据。
5. 在已关闭状态下分别制造程序变化、库缺失和库可写，运行 `reject` 必须在环境检查处拒绝；恢复每项隔离文件修改后再继续。`reject` 不调用模型、不启动 Session。

示例执行方式（测试二进制已经放入隔离容器）：

```sh
docker exec -e TEAMX_SESSION_RUNTIME_S1_STAGE=before CONTAINER \
  setpriv --reuid=65534 --regid=65534 --clear-groups --bounding-set=-all --no-new-privs \
  /opt/acceptance.test -test.run='^TestSessionRuntimeLinuxReal$' -test.v -test.timeout=9m
```

输出中的 `before-report.json`、`after-report.json` 分别记录真实验证结果，`expected.json` 含随机私有标记，全部留在私有证据目录。失败不自动重跑业务 prompt；先核对原关闭／启动状态与剩余资源。

## 本轮结果

2026-11-29 完成阶段 1 的行为闭环。证据保存在本机私有 `.local/session-runtime-s1-20261129/`：

| 检查 | 结果 |
| --- | --- |
| 受影响的模型、Space、Workspace、DSH、恢复／轮换集成 | 通过，Room 包约 217.5 秒；DSH 包完整集成另行通过 |
| 新收据校验、不可用状态、模型比较与同步目标构造 | 核心及定向 integration／race 通过；损坏字段没有触发额外 probe |
| 暂停、Stop、unknown、未结清与自动轮换门禁 | 定向 race 通过，约 19.7 秒 |
| 相关包 `go vet`、全仓 e2e 编译 | 通过 |
| Linux SRT 核心及模型执行身份用例 | 通过，包括服务账号属主／写入保护；其他独立真实验收入口未自动启用 |
| 真实库更新后的原 Session 恢复 | 通过，原 ID／generation 和私有随机记忆保留，原模型快照字节不变 |
| 真实轮换、pending 与暂停 | 通过，新 generation 使用当前身份，pending 不提前启动；实际 MemberAgent 在暂停时接收 unread 后没有启动该真实 generation，也未消费其关闭证据 |
| 程序／helper 权限／库权限／属主／缺失／物理路径／闭包变化 | 七项拒绝检查全部通过，无模型调用或 ACP Session 启动 |

真实环境使用一次性 Ubuntu 22.04 amd64 容器、普通 UID 65534、空 capabilities 与 no-new-privileges。四个 Kerberos 库包由 `1.19.2-2ubuntu0.10` 实际更新到 `.12`；未修改发布程序或原描述。完整摘要从 `55b762e1e935…` 变为 `6472106d8c76…`，兼容摘要保持 `3881b5bc99cd…`。`before-accepted.log`、`after.log`、两份成功 report、`runtime-comparison.json` 和 `negative-report.json` 记录最终结果；新 generation 使用更新后的完整摘要，恢复仍严格检查 policy。随机标记没有放入恢复 prompt，也未通过工具读取。

宽范围 `go test -tags=integration ./agent ./internal/agent/srt ./internal/agent/dsh ./internal/room -timeout=8m` 没有全绿：`TestCancelEndpointBindsOperatorMemberAndExecution`、`TestDiscussionRestartSettlesWholeTeamBeforeClearing` 失败，并在 `TestLarkImagesIndependentProcessRecovery` 运行期间达到包级 8 分钟上限。前两项已从未修改的 HEAD 归档独立复现，见 `baseline-recheck.log`；没有借本阶段修改这些既有行为或放宽断言。本阶段涉及的 DSH 版本缓存夹具缺少完整执行身份，已补正，相关完整 DSH 集成随后通过。

早期验收夹具的失败记录单独保留；这些尝试均未进入记忆验收 prompt，已核对启动／关闭状态，最终成功记录来自新的隔离数据根。阶段 2、3 未实施，没有修改线上描述、收据或 Session；本记录不代表安装产物升级或线上旧空间恢复通过。
