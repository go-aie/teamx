# Linux 服务关键差异补验（P5b.4）

日期：2026-12-03。**实际部署组合的 Linux 关键差异功能验收已通过。** 补验范围按**实际部署组合及必要排除场景**收敛；平台选择、资源生成的通用八组合逻辑复用前阶段证据，不要求在 Linux 重跑完整矩阵。

## 目标与隔离

目标为 GitLab＋飞书＋Scion、standard、`selected/v1`、Linux amd64／Ubuntu 22.04.5／glibc 2.35，多用户 SRT。原生构建使用 Go 1.27.1、Node 24.22.2，沿用原打包器、安装器、systemd、升级和备份入口。

安装在独立 Ubuntu systemd 容器中进行，运行原固定名称 `teamx.service` 和普通账号 UID 999，不挂载日常安装或业务 Home，不发布端口，外部网络关闭。容器限制为 1.5 CPU、2 GiB 内存和 256 个进程；外层 privileged／private cgroup namespace 提供既有验收所需的内核条件，不代表正式部署方式的安全建议。

宿主现有服务仅做只读盘点，比较 PID、启动时间、物理 executable 和单元摘要。没有对现有服务执行安装、升级、重启、恢复或停止。

## 实际产物与输入

两份实际组合的开发归档均已通过完整 smoke：

| 用途 | 版本 | SHA-256 |
| --- | --- | --- |
| 初始版本 | `dev-a88203da971f-dirty` | `df18dbe0312f6c4953adaf2d9ae719d32912c4aaef25f54c382d2dccfa32bbee` |
| 同组合第二版本 | `dev-e014c36575a4-dirty` | `ba42b6b328722b4d9e0a0c461c8b009d5e2b5dc5b9e9bc24a4118abecf67d59a` |

第二版本只在独立 checkout 创建空提交，没有修改日常分支。两份组合身份相同，程序及 manifest／SDK record 摘要分别核对；主程序和辅助程序的实际编译／打包输入与各自源码逐项核对，见 `focused-input-audit.json`。

缓存预热在隔离快照中补齐了根 module 的 10 条和 build module 的 2 条 `go.sum` 校验记录。`go.mod`、`packaging/dependencies.lock.json` 及业务源码未变；分别保留原始快照、`warmup-checksums.diff` 和 `effective-source.json`，实际打包输入以归档所记录摘要为准。没有修改日常工作树的依赖文件。

## 关键验收

实际组合的 systemd 安装、认证状态、普通 UID、物理程序路径、停止保持停止，以及 SRT 的 `NoNewPrivileges=yes`、空 bounding／ambient capabilities 已通过。安装后的同一二进制使用独立离线上下文提供主界面资源和实际成员 Skill，资源字节与随包 SDK 输入一致；桌面／手机 Chromium 消费这些字节，后台业务使用受控夹具。

跨组合替换使用真实排除归档，经原升级入口拒绝；服务 PID、`current` 和 Home 内容保持不变，不创建拒绝操作的备份。一致备份及原路径恢复已验证安装身份、认证令牌和原程序路径。

最终独立完整一轮已通过实际组合的真实版本升级：升级前后通过同一生产 SRT Factory 检查宿主依赖和命名空间，执行真实 DSH 版本查询、ACP 建立及正常退出，不发送模型 turn。探针工作区使用容器自身文件系统，报告单独导出，保留原挂载别名保护。

验收入口只需两份实际组合归档，不依赖八组合打包：

```sh
go build -o /PRIVATE/tools/srt-installed-probe ./testdata/linux-delivery

sudo python3 build/linux_delivery_matrix.py \
  --archive /PRIVATE/initial/INITIAL-standard.tar.gz \
  --next-archive /PRIVATE/next/NEXT-standard.tar.gz \
  --deployment-only --srt-probe /PRIVATE/tools/srt-installed-probe \
  --source /PRIVATE/frozen/source --output /PRIVATE/evidence \
  --image EXISTING_SYSTEMD_IMAGE
```

镜像需有 systemd、Python 3、curl、CA certificates、固定的 bubblewrap／socat／ripgrep 和普通 `teamx` 账号；本轮复用已有镜像并记录 image ID。源码为冻结验收材料，普通账号须能读取离线 ACP 夹具。归档旁保留 SHA-256 与完整 smoke 收据。输出必须全新；恢复已完成验收时使用 `--resume`，先确认旧容器已清理。

## 旧数据与补充证据

Linux 上 16 项顶层兼容回归通过，覆盖保存正文／消费／回执、缺 codec、未结 unknown、交付组合及备份恢复保护；旧的原生 CLI 测试在 Linux 主动跳过，其生命周期由实际 systemd 验收覆盖。独立 build module 测试通过。历史缺少组合字段的真实全集归档也由当前校验器接受，SHA-256 为 `a58e8d0baf6ab80da34e29d6e3e00600eaad4eef7f772e0412455548c3f9ce95`。

范围收敛前已完成 Linux 八组合 standard、两份 core 代表及空平台第二版本共 11 份归档；七组非空平台原生安装与全集 SRT 安装，以及五组桌面／手机共 10 个页面也已有收据。这些作为补充证据保留；没有继续要求空平台安装及完整 Linux 服务矩阵作为本轮必需门槛。

本地证据为 `.local/acceptance/teamx-p5b4-linux/`，原始归档、SDK／manifest、冻结源码和日志在本轮远端私有目录保留。核心收据为实际组合的 `focused-service/summary.json`、每格 `report.json` 和 `focused-input-audit.json`。夹具配置权限、显式模式、ACP 源脚本读取权限、第二归档挂载路径及工作区挂载别名等失败收据分别保留；不修改生产保护来通过测试。

## 完成边界

最终 `focused-service/summary.json` 为 `passed`，升级前后真实 ACP 与正常退出均通过，恢复回初始程序并保持原安装身份和认证令牌。临时容器已删除，宿主服务盘点完全一致。

早期一个隔离实例曾出现 SRT `execution exit status 1` 并未取得 ready，保留原 journal，原因未单独定性；后续同包及最终独立完整轮通过，没有据此修改生产实现或放宽保护。该结果限定功能补验，不扩大为完整稳定性验证。

本轮限定实际 Linux amd64 开发组合的服务关键差异，复用通用矩阵证据。真实 SSO／模型调用、第三方写入、宿主重启、其他目标和完整正式发行仍保持各自门槛。现有 Linux 服务保持原版本。
