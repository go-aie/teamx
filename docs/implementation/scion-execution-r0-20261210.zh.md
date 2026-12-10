# Scion 执行 R0：2026-12-10 新组合复验

日期：2026-12-10。对应[执行方案 R0](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md)。**当前 Linux amd64 standard＋scn 0.1.33＋Node 26.13.1＋SRT 0.0.83 的 R0 通过，可以进入 R1a.1。** 最终独立探针 34 项检查全部通过，成功核验满足现有 8 秒预算；正式命令后端、产品能力与 Linux 协作尚未接入。

[2026-11-30 的旧组合失败](scion-execution-r0.zh.md)保持原样。旧版 0.1.13 的代理失败不改写为通过；本次使用新版 Linux 二进制重新取得证据。

## 源码、产物与运行边界

R0 源码为 HEAD `86931e4df235329e1f3062a9172e2738001f5106` 加当前工作区。只修改独立探针及文档，不修改生产 Process、Scion Prepare、wrapper、DSH supervisor、策略／恢复摘要或准入。探针／夹具／基线及关键业务源码、锁文件在运行前形成独立快照并记录 SHA-256；运行后核对 Linux 快照与本地文件一致。基线程序另记录实际 Go 构建输入与二进制摘要。

只读复用此前 C5 通过 full smoke 的归档 `teamx-dev-1fce3a1fa548-dirty-linux-amd64-standard.tar.gz`，摘要为 `4b147643afa3ae2101c4665187cf8c9e544bfc34809352e398e765a6064d6b26`。本次先核对归档回执和摘要，再向新建目录提取所需程序、SRT 与 manifest／inventory，没有调用安装器或切换 release。归档来源与本次相关的 profile.go、tool/process.go、wrapper／原生进程处理、scn lock 及 DSH supervisor 源码逐字节一致；不把其旧的全应用源码版本称为当前工作区的全量部署。

| 项目 | 固定值或摘要 |
| --- | --- |
| scn | 0.1.33；`15a40c89446546861792f67d2cfd7b97e32656da800f3ee2ce656e8b443b460f` |
| Node | 26.13.1；`d931c649850ffa7155b8ceffb400dc916ef325866e509cc52ae36e33e8fbb9a9` |
| SRT | 0.0.83；npm lock `96a2de952c50dd41fd0547ff05bef1bcce90fc46a16186745f7e8ecf23862cd5` |
| wrapper | `5184f23fc001eaa90932b80845e3888fe386c86590511e088f11724967d601d9` |
| Go 基线程序 | `b43b42129623bf120f30b48a3aa01eaaca6fe95e69a2531e8b38456602d03561` |

宿主为 Ubuntu 22.04／Linux 5.15.0-101／amd64；复用锁定的 bwrap 0.6.1、socat 1.7.4.1、rg 13.0.0，三个 helper 的二进制摘要共同匹配锁定的 Ubuntu 22.04 组合。程序、探针与源码祖先由管理员保护，实验材料位于独立 0700 目录。通过 nice 15 串行运行，UID 997，supplementary groups 清空；inheritable／permitted／effective／bounding／ambient capabilities 全为零，NoNewPrivs=1。没有安装依赖或改变宿主 DNS／hosts。

只使用合成 PAT／subject、临时 TLS 证书及 gRPC fixture，没有读取真实用户连接、Space 数据、模型秘密或真实 Scion 仓库，没有真实平台写入或 claim。完整证据保留在本地 `.local/scion-execution-r0-20261210/`，JSON／日志不提交。

## 代理与 TLS

`r0-scion.execution.invalid` 和 `r0-hub.execution.invalid` 仅由实验代理的解析回调映射到 loopback，Core／Hub 分别监听独立 TLS 端口。native 对照使用夹具 CONNECT 代理；SRT 用自身最终生成的 HTTP_PROXY／HTTPS_PROXY。两种代理分别计数，不以累计 CONNECT 等于 1 判定后续用例。

SRT 探针仅观察其 HTTP server 的 CONNECT 事件，保留原事件分发和请求处理；不修改 SRT 依赖、转发行为、域名授权或网络 namespace。只记录目标 authority 和固定请求类别，不记录认证头、正文或完整代理凭据。TLS 保持端到端验证。

| 对照 | 最终结果 |
| --- | --- |
| native HTTP、可信 TLS、大小写 HTTP(S) 代理 | 合成 subject 正确；代理专用域名产生 CONNECT，认证请求到达 fixture |
| SRT → scn → Core 明文 gRPC | 返回 0；本项新增 1 次 CONNECT，认证 WhoAmI 到达 Core |
| SRT → scn → Core TLS | 返回 0；本项新增 1 次 CONNECT，认证 WhoAmI 到达 Core，含启停 522.046 ms |
| SRT → scn → Hub Review 列表 | 返回 0；新增 2 次 CONNECT，分别到达 Core 和独立 Hub，Hub 收到认证 ListReviews，含启停 681.052 ms |
| SRT 不信任目标证书／明确使用错误 CA | CONNECT 发生，TLS 校验失败，未向 fixture 发出 gRPC 请求 |
| SRT 代理不可用 | scn 返回连接失败，无直接连接成功或业务请求 |
| 未授权域名 | 实际 SRT 代理拒绝 CONNECT，fixture 请求增量为 0 |
| 127.0.0.1／localhost、NO_PROXY／no_proxy 命中 | scn 返回 4，CONNECT 和 fixture 请求增量均为 0；旁路在隔离内无法接通 |
| curl → 相同代理和 TLS fixture | native 与 SRT 正对照均通过 |

监督进程带有合成 SCION_PROXY=off、SCION_TOKEN 和模型秘密哨兵；命令使用 env -i 与限定环境，没有继承这些值，也不依赖 ALL_PROXY。SRT 正例、环境拒绝用例及私有文件检查共同通过。保持单 endpoint，未承诺多端点／DNS 连接池或本地 origin 透明重写。

## 调用与预算基线

每项 6 次，第一列为首次样本，连续值取后 5 次；没有清空内核缓存。所有业务与身份核验访问本地 fixture，不能据此承诺真实远端延迟或协作维护预算。

| 路径 | 首次 ms | 连续中位数 ms | 连续范围 ms |
| --- | --- | --- | --- |
| 现有 Prepare → wrapper，native | 83.474 | 95.127 | 80.555–108.936 |
| 现有 Prepare → native scn | 47.225 | 44.341 | 35.015–50.634 |
| 单次 native 业务，不执行 Prepare | 31.662 | 17.743 | 14.465–25.344 |
| SRT 整体包裹 Prepare → wrapper | 296.882 | 285.646 | 159.709–306.565 |
| 独立 SRT：wrapper version＋whoami | 1171.924 | 1159.337 | 1003.194–1339.688 |
| 独立 SRT：上述核验＋repo ls | 1756.001 | 1779.853 | 1570.657–1984.749 |
| SRT /bin/true 启动至清理 | 535.871 | 487.462 | 412.599–535.331 |

现有 Prepare／Process 使用本次源码直接构建，wrapper 使用归档中的真实程序。每次 native version／whoami／business 计数仍分别为 wrapper **4／1／1**、native Prepare **1／1／1**、仅业务 **0／0／1**，没有减少校验、绕过 wrapper 或引入缓存。整体放进 SRT 的基线保留这组计数；该行只含基线程序内部计时，不含整个包裹层的启停，不能拿它替代正式逐调用后端成本。

逐调用实验分别启动三个独立 SRT：真实 wrapper `--version`、`whoami`、`repo ls`，均保留 wrapper 自检，使用代理专用 HTTP origin。version＋whoami 包含两次 SRT 启停和清理，最大 **1339.688 ms**，低于 8 秒；完整三条最大 **1984.749 ms**。Core／Hub TLS 读取另列于上表，不能把 HTTP wrapper 样本说成自定义 CA 经 wrapper 的正式验收。

目录扫描沿原 Go WalkDir＋普通文件 Info 操作，0／1,000／10,000 文件的连续中位数分别为 0.009／5.268／53.864 ms；仍不等于完整符号链接、硬链接、挂载与扫描上限准入验收。

本轮没有发现阻断执行的超时或必须先优化的重复核验瓶颈，**不实施缓存、减少核验或个人版性能改造**。R1b 仍须在正式接通后的消费者与有界并发负载上复核；R2 准备、R4 真实维护／并行预算另证。

## 目录与基础生命周期

native clone 接受不存在目标和预建空目标，非空目标被拒且已有文件保留。SRT 下预建空目标 clone 成功，包含代理启停 847.339 ms，生成 `.scion/state.json`；状态为预期合成 endpoint／repo／main，`base=null`。这证明空仓库目录兼容，不满足正式 Workspace.Check，非空仓库及成员最小 cwd／写路径仍由 R2 交付。

基础退出码 0／1／5／127 保持，stdout／stderr 分离，NUL 与换行 stdin 字节保持；缺失 runtime 通过私有回执返回 initialize 失败 125，与业务退出区别。配置 fd 3／结果 fd 4 不传给业务命令；合成凭据副本可读，同 UID 另一目录、宿主 `/proc` 环境／FD 和宿主秘密环境不可见。

父命令退出后的后台后代被结清；未消费 stdin、保留打开管道的命令在 1.5 秒发取消，最终约 1568.100 ms 返回 130。所有用例无外层强制清理、无残留进程；除明确的 runtime 失败用例外，SRT 回执均证明命令运行到 done 且 cleanup 完成，避免将监督启动失败当作旁路拒绝通过。

自发 SIGTERM 仍被 shell 折算为 143，回执没有原生命令 signal。这是 R0 已明确保留的后续边界：R1a.1 须交付可信原生退出／signal、私有控制通道、正式 tools run 和完整资源结清。反压、HTTP 断流、逃逸后代、双 Space 组合、故障／强杀及准备记录／重启恢复也不由本原型替代。

## 证据、回归与收尾

最终报告为 `evidence/runs/run-03/report.json`，`evidence/final-evidence.json` 关联源码、归档、成功预算和服务连续性；最终探针摘要为 `6484a658a5d12db6b50bdbf3b90216dfc9bca93ce2e6fcc19304264e1a3e013a`。首轮 `run-01` 保留新版 ListRefs 缺少夹具响应、CONNECT 观察位置错误及基线显式环境遗漏代理的诊断；修订夹具／探针后 `run-02` 通过，最终收紧命令已运行及拒绝状态断言后 `run-03` 通过。没有修改产品来规避这些问题。

相关四包完整 integration 检查通过：`internal/platform/tool`、`internal/platform/scion`、`tools/scion`、`internal/agent/srt`。Go vet、Linux amd64 交叉构建、Python／Node 语法和 diff 检查通过。opt-in 真实平台／模型／浏览器用例没有执行，也不将跳过计为通过。

实验前后日常服务保持 active，MainPID、启动时间、可执行文件路径、unit 摘要一致，NRestarts=0。只证明这些服务事实保持，不扩大为用户请求延迟没有波动。取回报告并核对源码后，确认本次进程与 fixture 监听均为零、临时私钥与合成凭据已删除，再移除本次新建 Linux 目录；没有停服、重启、安装、升级或触及现有 Space 数据。

R0 的可行性前置已解除。下一单元是 R1a.1，本轮未开始实施；正式执行框架、普通 Room 开发支持、Linux 协作和发行／现场升级门禁保持各自阶段边界。
