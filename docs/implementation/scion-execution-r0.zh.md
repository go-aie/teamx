# Scion 执行 R0：兼容性与基线

日期：2026-11-30。对应[执行方案 R0](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md)。**短验证已完成，固定 `scn 0.1.13`＋SRT 的网络兼容性不通过；R1 尚不能按原组合交付。** 本轮只增加[独立探针](../../scripts/scion_execution_probe/README.zh.md)，没有正式执行主体或产品能力改动。

## 环境与证据边界

在现有 Linux 主机的新建独立目录，串行、nice 15、普通服务 UID 运行。宿主为 Ubuntu 22.04／Linux 5.15.0-101／amd64；effective、bounding、ambient capabilities 清空，no-new-privileges 开启。复用已安装 standard release 的只读程序，未安装系统依赖。Node `24.22.2`、SRT `0.0.83`、scn `0.1.13`、bwrap `0.6.1`、socat `1.7.4.1`、rg `13.0.0`，对应现有 Ubuntu 22.04 组合。

源码基线 HEAD `134a980b89aa2c8640a223f1a226236f1df5042f`，探针使用当前工作区；其他工作区改动未纳入本任务。所复用 release 为 `dev-f33d8735c209`，manifest 中 `profile.go`、`tool/process.go`、wrapper 源码／lock 和 DSH supervisor 的摘要与当前源码一致。scn 二进制 SHA-256 为 `183f8c5cd2bc518e6ee0cf95831249765b832f3d6e79b3c71fdf78c56dd9eca0`；SRT npm lock SHA-256 为 `96a2de952c50dd41fd0547ff05bef1bcce90fc46a16186745f7e8ecf23862cd5`。

只使用合成凭据、临时 TLS 证书及最小 gRPC fixture；没有复制现有用户的连接或凭据，没有访问真实 Scion 实例／仓库。fixture 的 protobuf 根据 Scion tag `v0.1.13`（commit `3820ffd1d3a00b82c4c798e1ecc377753b05b499`）核对。它验证原生客户端的传输与目录行为，不代表真实平台业务权限或非空仓库检出。

本地证据位于 `.local/scion-execution-r0/`：`report-04.json` 为最终探针原始结果，`final-evidence.json` 汇总源码／程序摘要、对照和服务／清理回执。中间报告保留定位过程：首轮 TLS 证书误带 CA 属性，第二轮域名代理授权缺少解析后的 IP:port；修正夹具后，最终 TLS 和代理正对照均通过。旧失败不计入最终结论。JSON／日志依仓库约定不提交。

## 网络兼容性：不通过

| 对照 | 最终结果 |
| --- | --- |
| native scn → HTTP gRPC fixture | whoami 返回正确合成 subject；认证头由 fixture 核实 |
| native scn → TLS gRPC fixture | 未信任证书返回 4；指定 `SCION_TLS_CA_FILE` 后通过 |
| native scn，设置 HTTP_PROXY／HTTPS_PROXY／ALL_PROXY | loopback 查询成功但 CONNECT 次数为 0；代理专有测试域名因直接 DNS 失败返回 4 |
| curl → 同一个独立 CONNECT fixture | CONNECT 次数为 1，可信 TLS 和 HTTP2 到达 fixture，排除代理夹具失效 |
| SRT → curl → 代理专有域名／TLS fixture | 返回 0，fixture 新增 1 个请求；域名和解析后的精确 loopback:port 均获授权 |
| SRT → scn → HTTP／TLS／代理专有域名 | 均返回 4：loopback 直连被拒，代理专有域名直接 DNS 失败 |
| SRT → 未授权域名 | 请求被拒，fixture 未收到请求 |

Scion 固定版本的 SDK 经 `tonic::transport::Endpoint::connect()` 建立 gRPC 连接；core 与 hub 均复用该连接方式，没有代理 connector。真实二进制的 CONNECT 计数和正反对照确认：**仅设置 SRT 的代理环境不能让这个版本的 scn 接通服务。** 本轮没有关闭 network namespace、启用 weaker 模式、开放任意出口或回退宿主执行。

R1 前先解决这个前置：首选让所选 Scion 客户端的 core／hub gRPC 连接支持受控代理，并重新固定、验证该程序；如果仍要求固定 0.1.13，则需另行证明保持现有 SRT 边界的最小传输适配。本轮未实现或假定该适配可行，不能把普通命令执行框架当作已经解决平台兼容性。也不采用 daemon 或更换平台凭据机制绕过当前约束。

## 当前调用基线

同机、同目标 `--json repo ls`，三种路径交替，每种 6 次。第一列为该轮首次样本，后 5 次计算中位数／范围／总体标准差。未清内核缓存；“首次”不是磁盘冷启动。业务与 whoami 都使用本机 gRPC fixture，不代表真实网络耗时。

| 路径 | 每次 native version／whoami／业务 | 首次 ms | 连续中位数 ms | 连续范围 ms | 连续标准差 ms |
| --- | --- | --- | --- | --- | --- |
| 现有 Prepare → wrapper | 4／1／1 | 63.963 | 49.635 | 44.690–65.120 | 8.398 |
| 现有 Prepare → native scn | 1／1／1 | 25.350 | 25.448 | 20.651–30.213 | 3.419 |
| 单次 native 业务，经 Process、不执行 Prepare | 0／0／1 | 8.393 | 8.683 | 7.863–10.297 | 0.836 |

前两行直接调用当前 `scion.Prepare` 和 `tool.Process`，wrapper 使用安装产物；第三行仅为单次业务调用成本参照，**没有实现账号验证证据或正式轻量路径**。计数 shim 只记录 version／whoami／business 类别，不记录任意参数或凭据。wrapper 自检合同保持。

SRT `/bin/true` 另测 6 次：首次 **350.158 ms**，连续中位数 **452.294 ms**，范围 **344.621–483.555 ms**，标准差 **56.653 ms**。结果包含 Python 观察、进程启动、SRT 初始化／wrap／代理与退出清理；不是纯 SRT 内核启动时间。私有回执中的 initialize 为约 22–128 ms，wrap 为约 30–35 ms；不同轮有波动，不据此承诺固定开销或线性收益。

目录检查单独测量与当前 admission 相同的 Go WalkDir＋普通文件 Info 操作，每档 6 次：

| 普通文件数 | 首次 ms | 连续中位数 ms | 连续范围 ms |
| --- | --- | --- | --- |
| 0 | 0.054 | 0.011 | 0.009–0.024 |
| 1,000 | 3.714 | 3.361 | 3.181–3.573 |
| 10,000 | 37.394 | 40.146 | 35.337–43.462 |

这项是扫描成本样本，不是完整 `Factory.policy`、硬链接／挂载／符号链接和 100,000-entry 上限的验收。当前样本不支持引入跨调用长期缓存；R1 保留逐次目录准入，再按真实工作副本观察。

8 秒核验预算：启动和上述扫描样本未发现明显数量级障碍，但 SRT whoami 因传输不兼容在约 362 ms 返回失败，**没有成功冷核验样本，预算验收未通过**。先修代理兼容性，再测冷路 whoami；扩大超时不能解决本轮问题。

## 目录与生命周期

原生 scn 对不存在目录、预建空目录均完成 clone 并生成 `.scion/state.json`；非空目录被拒，已有文件保留。fixture 明确返回 `REF_NOT_FOUND`，所得 `base=null`，这是空仓库的目录兼容性验证。R2 可由核心先创建成员独占的空目标，只授权该目录，无须为了初次 clone 授权共享父目录。正式非空仓库及 SRT 下 clone 仍须在代理问题解决后验证。

SRT 薄 supervisor 与独立观察器验证了：

- 退出码 0／1／5／127 原样保留；stdout 为 `out`、stderr 为 `err`，不混入执行元数据。
- 缺失 runtime 通过私有回执报告 initialize 失败，区别于业务退出 1；业务程序未继承配置 fd 3／结果 fd 4。
- stdin 的 NUL 与换行字节保持；不消费 stdin 的命令在管道保持打开时仍可取消。
- 合成凭据副本可读；同 UID 另一目录、宿主观察进程的 `/proc` 环境／FD 被拒；子命令无法读取结果 fd。
- 父命令正常退出后，后台 sleep 被结清；取消带后代的命令返回 130，约 1.54 秒结束（1.5 秒时发取消）。观察到的存活进程为 0，均未触发外层强杀。

这些只是 R0 基础行为。原生命令自发 SIGTERM 被外层 shell 折算为 143，回执没有原始 signal；R1 必须增加可信的原生终止状态回报，不能将任意退出 143 反推为信号。完整反压／HTTP 断流、逃逸后代、故障／强杀、双 Space、准备持久记录及重启恢复继续按 R1–R3 验证，当前原型不能替代正式合同。

## 收尾与下一阶段

测试前后服务 MainPID 相同、NRestarts 均为 0、ActiveState 保持 active，release 未切换。没有停服、重启、配置修改或产品入口开放；仅确认进程连续性，不将其扩大为真实用户业务无延迟变化的证明。取回报告、确认探针进程和 fixture 监听均已结清后，删除本次新建测试目录；原服务与 Space 数据保持。

本地四个受影响包的完整 integration 检查通过：`internal/platform/tool`、`internal/platform/scion`、`tools/scion`、`internal/agent/srt`。探针 Go vet、Linux 交叉构建、Python／Node 语法与 diff 检查通过。DSH supervisor 源码摘要仍为 `77919e32bcbb0c38e185b3b2f712a50a8cb4d96a43280e377fd0b94a66298e78`；没有修改 DSH 策略、兼容摘要或 Session 恢复代码。

后续仍按小型命令主体与一条 Scion 正式工具链共同交付；本轮没有引入 `internal/execution`、账号成功表或其他平台的预留接口。R1 增加两个明确前置：受控 gRPC 代理兼容性和可信原生终止状态。原 6–10 人日估算须在代理方案及固定依赖复验后更新，不能以本轮普通命令通过宣称已收敛为确定排期。真实平台、正式 Room、模型、浏览器和部署验收均未执行。
