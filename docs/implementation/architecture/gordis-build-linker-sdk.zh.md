# Gordis Build 链接元数据 SDK

本记录对应[选择性构建方案](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md)的 **P5a.1a，已完成**。固定 SDK 版本为 `v0.0.0-20261202100700-2752aefedf05`；P5a.1b 后续已实施，见[TeamX 配方记录](teamx-build-recipe.zh.md)；下文保留本 SDK 切片当时的范围与交接。

## 实现范围

修改位于相邻 `gordis` 仓库的独立 `build` module，基线提交为 `44c780f99320bb8e19accdc6bd5fae9c4beb9331`。TeamX 未增加构建模块、SDK 依赖、配方或生成入口，原运行时版本变量与部署准入 owner 保持。

- `Request.LinkerVariables []LinkerVariable` 只传递 `{Name, Value}` 字符串赋值，编译使用原 `go build -mod=readonly -trimpath` 路径并附加一个 `-ldflags` argv 值。
- 库只生成 Go 链接器的 `-X package.Variable=value`。Go 导入路径（包括 `main` 和标准包）加 Go 标识符必须合法，重复变量拒绝；值允许空串、空格、Unicode、引号和字面反斜线，按 Go 实际规则编码。值须为合法 UTF-8 且无控制字符；同时含空格、单引号和双引号的赋值受 Go 解析限制而拒绝。非法输入在请求 JSON 快照、依赖解析与生成前拒绝。
- 编译赋值按名字排序，原 Request 保留输入顺序；默认记录通过可选 `request.linkerVariables` 和已有 `commands` 保存意图及实际 argv。未设置该字段时保持原记录及编译命令。自定义 Record 继续由应用编码，不新增另一份记录权威。
- 保持原原生目标、空 GOFLAGS、候选检查、取消、输入重查和交付协议。这里不暴露通用编译 flags／回调，不添加运行期版本 setter。变量存在性及 Go 字符串初始化限制由原链接器和应用候选检查负责。

## 验证

在 `gordis/build` 独立执行，宿主为 macOS ARM64、Go 1.27.1：

```sh
GOWORK=off go test ./... -count=1 -timeout=180s
GOWORK=off go test -race ./... -count=1 -timeout=240s
GOWORK=off go vet ./...
git diff --check
```

普通完整模块测试、race 及 vet 全部通过。普通运行 build／native 包分别为 35.217s／11.803s，race 分别为 34.217s／10.911s；这是本轮检查耗时，不作性能比较。最小 Go fixture 从独立包中的既有 `Version／Commit／Dirty` 变量读取元数据，验证开发／发行取值，以及 shell 特殊字符被作为字面值传递；候选检查也核对实际链接结果。反例覆盖非法名字、重复／冲突、参数注入、候选拒绝不交付，原取消／超时测试改为携带实际生效的链接赋值。记录核对有效 argv、原 Request 顺序、源码输入及二进制摘要；既有输入变更拒绝与记录／交付回归仍由完整模块测试覆盖。

本批不运行 TeamX 元数据／部署准入、八组合、真实平台、资源或安装验收；这些不是最小 SDK fixture 的证据范围。

## 通用性与参数编码复核

2026-12-02 按用户要求复核是否值得修改通用库。结论为保留 Gordis **Build** 的窄增量：应用拥有版本、渠道、组合标识等值的含义，构建 SDK 只负责 Go 标准 `-X` 赋值的编码、编译和记录；Gordis core／Host／Scope 与业务运行状态无改动。TeamX 启动参数注入在设计上可行，但需要新增并维护应用启动元数据合同；隔离源码生成也可行，但需提前承担派生输入及摘要追溯。本批没有实施这两种替代方案，不能将源码比较称作其原型验收。

复核发现首版的单词值限制过窄，已按宿主 Go 1.27.1 的 `cmd/internal/quoted.Split` 和 `cmd/go/internal/load.PerPackageFlag` 实际规则调整。带空格的日期、单类引号、Windows 路径、Unicode、空字符串及带首尾空格的值均能作为原值链接；伪装成 `-X`／`-s` 的值保持字面内容，不能覆盖另一变量或增加链接选项。空格与两类引号共存的值因 Go 解析不可表达而提前拒绝，控制字符及非法 UTF-8 明确拒绝。

同时修正校验顺序：链接输入在 JSON 快照前检查，避免非法 UTF-8 被 JSON 自动替换后继续编译；编译参数只计算一次。增加调用方切片在生成期间变化的反例，确认编译结果和原请求记录均保持最初快照。未设置该字段时，实际编译 argv 不增加 `-ldflags`，原记录不出现 `linkerVariables`。SDK 中英文用法与类型注释已同步。

修正后重新执行上述独立模块完整测试、race、vet 和两仓 diff 检查，全部通过；普通 build／native 包分别为 57.870s／13.831s，race 分别为 60.290s／15.146s。普通与 race 本轮并行执行，耗时不与首次检查作性能比较。固定版本验证见下节，P5a.1b 未实施。

## 固定版本与交接

SDK 提交 `2752aefedf052f2af43a8461830952be23d75642` 已由用户推送，Go 模块下载及 `go mod verify` 通过：

```text
github.com/RussellLuo/gordis/build@v0.0.0-20261202100700-2752aefedf05
Sum: h1:EpxIwbngi/uEIBxghZ5QFk3kRp2H8J7qcyaERhLLyQs=
GoModSum: h1:qbAfwHVsOfujixECRJTNgZsbu5Dhb8i5iIPiaYwU1V0=
```

独立 consumer module 仅固定 require 上述 SDK，无 SDK 本地 replace，也不依赖相邻 checkout。最小 fixture 的本地源码映射仅指向隔离样例模块 `example.com/metadata`；开发／发行两组候选均通过元数据检查，原请求、实际编译 argv、输入记录及二进制摘要一致，产物依赖不含构建 SDK。

验证源码、模块文件、候选及 Build 记录保留在 `.local/acceptance/gordis-sdk-published-20261202-181135/`，汇总为 `summary.json`。首次 consumer 编译因临时验证程序的未使用 import 失败，修正后复验通过，首次记录保留为 `fixture-compile-attempt1.json`；该失败发生在调用 SDK 前。

P5a.1a 至此结案。P5a.1b 可消费上述固定版本，但本轮未实施 TeamX 配方、元数据接入或八组合构建。
