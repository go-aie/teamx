# P9：Git 初始仓库复用

2026-12-16，本机 macOS 验证。

`newPreparationGit` 改为复用测试进程内的一份初始仓库。`sync.OnceValues` 只构建一次裸仓、工作仓、两个提交和初始分支，并缓存初始提交 ID；初始化结束后只读取这份模板。每次调用通过 `os.CopyFS` 完整复制两个仓库，再用真实 Git 将 `origin` 绑定到当前用例的裸仓。

模板由 `TestMain` 管理生命周期，不依附第一个使用它的 `t.TempDir`；测试结束后统一清理。同一进程中的 `-count` 重复执行继续复用模板。各用例仍有独立临时目录、配置、工作文件、对象和远端，不使用硬链接或 Git alternates。

业务代码、作者及独立合并者的真实 Git 操作、远端变化、提交历史、恢复与结清流程均保留。新增的 `TestPreparationGitIsolation` 修改一个副本的文件、身份和提交，推送新引用并删除原分支；该副本清理后，同时检查已有副本和随后创建的副本仍保留原始配置、干净工作区、两次提交及远端基线。

## 三轮交替测量

基线使用修改前的 `code_preparation_test.go` 快照，其余文件均来自本轮同一工作区，包含此前已有的未提交改动。通过 Go overlay 分别构建两个测试程序，编译不计入执行耗时。三轮顺序为原始／复用、复用／原始、原始／复用；测量期间不并发执行其他回归。

建仓测量每个进程调用夹具 21 次，逐次计时包含新版本首次冷初始化，累计不含用例清理。流程测量使用下列相同的 5 项顶层测试，计时为测试程序墙钟，包含清理：

- `TestCodePreparationAccurateGitAndBaseline`
- `TestCodePreparationPersistenceFailureRecoversOriginalIntent`
- `TestCodeAutomaticFullClosureAndDependencyBasis`
- `TestCodeMergeActualGitInputsAndNoEarlyCompletion`
- `TestCodeMergeLostResponseSaveAndReadOnlyRecovery`

| 轮次 | 21 次建仓：原始 → 复用 | 减少 | 5 项流程：原始 → 复用 | 减少 |
| --- | --- | --- | --- | --- |
| 1 | 8.060 → 1.158 秒 | 85.6% | 6.878 → 5.727 秒 | 16.7% |
| 2 | 7.131 → 0.931 秒 | 86.9% | 7.085 → 5.512 秒 | 22.2% |
| 3 | 7.225 → 1.210 秒 | 83.3% | 7.152 → 5.367 秒 | 25.0% |
| 中位数 | 7.225 → 1.158 秒 | 84.0% | 7.085 → 5.512 秒 | 22.2% |

三轮单次建仓中位数的中位数为 **341 → 32 毫秒**。本轮与历史测量的负载不同，不直接比较绝对值；以上收益也不代表整个 Collaboration 包或全仓的提速比例。

原始快照、overlay、临时 21 次建仓探针、两个测试程序、复跑脚本、逐轮日志与 `comparison.json` 保存在 `.local/reports/p9-1h9k82dh/`，不进入日常测试集。可用 `python3 .local/reports/p9-1h9k82dh/compare.py` 重跑相同测量。

## 回归入口

```sh
go test -tags=integration ./internal/app/collaboration/... -count=1 -timeout=8m
go test -race ./internal/app/collaboration \
  -run '^(TestPreparationGitIsolation|TestCodePreparationAccurateGitAndBaseline|TestCodePreparationMaintainsAuthorityWithoutHoldingLocks|TestCodePreparationPauseAndStopRejectLateSuccess|TestCodePreparationPersistenceFailureRecoversOriginalIntent|TestCodePreparationReadCannotOverwriteNewerAuthority|TestCodeMergeLostResponseSaveAndReadOnlyRecovery|TestCodeAutomaticOriginalIntentRecovery)$' \
  -count=2 -timeout=4m
go vet -tags=integration ./internal/app/collaboration/...
```

上述回归全部通过：Collaboration 及两个契约子包共 248 项顶层测试，无失败或跳过；主包执行 189.252 秒，此次为功能回归，不作为前后性能对比。8 项定向 race 测试各执行两次，通过，耗时 20.731 秒；integration vet、格式和差异检查通过。原始回归日志及 `validation-summary.json` 位于同一报告目录。

本轮不修改生产代码或日常服务，不运行完整 Room、全仓、真实模型或真实平台验收。
