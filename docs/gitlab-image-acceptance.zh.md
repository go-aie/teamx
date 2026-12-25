# GitLab 图片理解验收

分别验证私有附件下载、ACP 图片能力、模型识别、Session 恢复和浏览器预览。每项保留独立结果。当前 Inbox 使用 [HTTP MCP 输入](agent-runtime.zh.md)，材料准备探针只覆盖其中一部分，完整验收还需核对实际工具返回和消费回执。

## 配置与运行边界

使用隔离 Room 和支持图片的实际模型，设置 `input_modalities = ["text", "image"]`。材料和独立像素测试使用 `openai-completions`，`max_tokens` 控制模型输出长度。图片数量、大小和准备时限由服务的 [`server.image_materials`](../.teamx/config.example.toml) 控制。保留旧 Session 的 `backend.json` 和恢复指纹。

缺省纯文本模式会标明图片未读，且不下载图片。显式启用图片后，ACP 握手缺少图片能力时不启动 Session。仍需用真实模型确认网关接收和识别结果。

只使用固定当前回合范围内已保存的 GitLab 通知文字和完整图片引用。正文实际截断时保留“正文已截断，内容可能不完整”；不重新抓取原评论，不猜测被截断的图片地址，也不保证发现截断之外的图片。Todos 的目标摘要不能当成完整评论。预算、权限、格式和超时导致的未读状态随文字一起提交；不承诺下一轮自动补齐。

材料预览不确认 Room 已读、不消费 Inbox、不创建或完成 matters，不授予 GitLab 操作权限。TeamX 在有界内存中准备图片，页面下载和模型输入复用来源与凭据校验；图片提交后由 DSH 的私有 Session 附件机制持久保存。验收目录也可能保留私有 Session、模型输出和测试图片，应按私有数据管理，不提交到仓库。

## 按验收项准备

从仓库根目录运行，每次指定一个尚不存在的绝对输出目录。调用模型的项目按 [DSH 真实验收](agent-runtime.zh.md#真实验收)准备安装程序、`MODEL_BASE_URL`、`MODEL_ID` 和模型密钥。独立像素挑战无需 GitLab。下载、覆盖和浏览器预览无需模型。

涉及 GitLab 的项目使用[专用 OAuth 测试连接](testing.zh.md#gitlab-测试账号与写入范围)。从获准使用的私有收件箱中选一条带完整图片引用的 GitLab Events 通知，实例和项目必须与测试账号可访问的目标一致。若要送入模型，先确认该模型可以接收这份私有材料。

```sh
export TEAMX_REAL_OAUTH_SNAPSHOT=/absolute/private/platform-connections.json
export TEAMX_REAL_OAUTH_CONNECTION=TEST_CONNECTION_ID
export TEAMX_GITLAB_IMAGE_NOTICE=/absolute/private/gitlab-event.json
```

[`TEAMX_GITLAB_IMAGE_NOTICE` 的读取入口](../internal/room/dsh_image_real_test.go)要求文件中只有一条 [`InboxEntry`](../internal/room/inbox_protocol.go) JSON，保留原 `item.source` 和 `item.text`。当前[收件箱存储](storage-architecture.zh.md#磁盘布局)使用分段 JSONL。若从一致备份制备样本，选取分区已发布范围内的单条 `StoredRecord`，通过 [`gitlab.InputCapability().DecodeStoredInput`](../internal/platform/gitlab/input_stream.go) 还原通知，将结果放入 `InboxEntry.Item` 并单独序列化。不要直接传入分段文件、页面预览或 Todos 摘要。

夹具只读样本，在临时 Room 中核验账号和项目，替换订阅 ID 与投递目标。它不会修改原通知或远端评论，也不启动 Events 轮询。

## 各项入口

1. 独立像素挑战与原 Session 恢复：

   ```sh
   TEAMX_DSH_IMAGE_REAL=1 TEAMX_DSH_IMAGE_RESUME=1 \
   TEAMX_DSH_OUTPUT=/absolute/new-independent-evidence \
   go test -tags=e2e ./internal/agent/dsh -run '^TestRealDSHImage$' -count=1 -v -timeout 7m
   ```

   随机八位数字和红／蓝图形仅在 PNG 像素中，工作区和 prompt 不包含答案。须准确读出数字和布局、无工具调用、正常关闭；恢复检查另要求相同 Session ID 和原图上下文。误读或 429 均如实失败，不重放业务动作。

2. 真实 GitLab 下载与成员 Inbox 材料准备：

   ```sh
   TEAMX_GITLAB_IMAGE_REAL=1 \
   TEAMX_DSH_OUTPUT=/absolute/new-download-evidence \
   go test -tags e2e ./internal/room -run '^TestRealGitLabImageMaterials$' -count=1 -v -timeout 10m
   ```

   从隔离成员的 Inbox 准备图片材料。下载不使用浏览器 Cookie；报告同时记录无凭据状态、OAuth 请求的状态／耗时、图片字节数和摘要。无凭据对照须返回 401／403／404；公开附件或未知服务器故障不计为私有图片验收。纯文本准备不发起下载。检查前后 Room／Agent／Inbox 状态一致，且没有创建 matters。

3. 真实模型识别：在上条命令增加 `TEAMX_GITLAB_IMAGE_MODEL=1`，并设置 `TEAMX_GITLAB_IMAGE_EXPECT` 为 JSON 字符串数组，例如 `'["只出现在选中截图像素中的完整错误句"]'`。期待值仅供测试核对，绝不放入模型 prompt；应先人工看图，选择正文与来源标题没有泄露的内容。

   实际调用生产 `dshSession.Run`、材料准备及安装的 DSH，不模拟下载响应或模型输出。模型须正常结束、无工具调用，并给出 `channel`（Inbox）、`visible_error`、`error_region`、`marked_region`、`coverage`。程序核对来源与错误文字；空间描述还须人工对照像素，不能仅凭非空字段判为正确。

   增加 `TEAMX_GITLAB_IMAGE_VARIANT=partial` 可对只有一张真实图片的通知构造本地截断／缺图变体：原图片与正文仍在，新增带真实截断提示的测试文字，以及原附件目录下不存在的测试文件名。远端评论不变。模型必须同时承认正文截断和图片未读。

   选择带英文错误和红色标注的截图，增加 `TEAMX_GITLAB_IMAGE_RESUME=1` 可在正常回答后关闭、恢复同一 DSH Session，随后仅发送文本追问截图错误和标注颜色。核对 Session ID、错误、标注以及无工具调用，不重新发图；报告中的 `after_resume` 和 `resume_status` 单独判断。这个检查不覆盖整个 TeamX 服务重启或调度恢复。

   这些入口明确设置固定运行回合和通知范围，验证“已保存交付→材料→ACP→模型”；没有验收 Events 自动到达、调度器唤醒或工具业务闭环。临时 Room／凭据存储自动清理，DSH 证据单独保留；测试的组件开启观察点仅调整证据目录，实际调用仍是 `dsh.Open`。

4. 同评论两图、缺图、截断和预算：选择**恰有两张受支持图片**的已有通知，执行：

   ```sh
   TEAMX_GITLAB_IMAGE_COVERAGE=1 \
   TEAMX_DSH_OUTPUT=/absolute/new-coverage-evidence \
   go test -tags e2e ./internal/room -run '^TestRealGitLabImageCoverage$' -count=1 -v -timeout 5m
   ```

   在临时 Room 的原文字后添加本地测试截断段和不存在的图片文件名；分别验证两张成功／一张未读、数量预算只传一张、单图字节预算不传图，且原状态不变。此项调用真实 GitLab，**不调用模型**；不能用它证明模型在超限时不会编造。

5. 浏览器预览：

   ```sh
   TEAMX_GITLAB_IMAGE_BROWSER=1 \
   TEAMX_DSH_OUTPUT=/absolute/new-browser-evidence \
   go test -tags e2e ./internal/room -run '^TestRealGitLabImagePreview$' -count=1 -v -timeout 5m
   ```

   测试将真实页面和附件 handler 暴露在临时 loopback 服务，写出 `browser-ready.json`，其中有页面和 Inbox 图片地址。浏览器驱动打开页面和图片地址，确认真实图片显示并保留截图后，才在证据目录写入 `browser-done`。三分钟内没有确认即失败；该文件只是驱动确认，仍须检查截图，不能把程序退出成功当成视觉验收。不要在浏览器不可用时创建确认文件。

## 判读结果与正式收件

按目录检查 `report.json`，保留失败报告。对照模型路由、ACP 图片能力、实际提交的图像块、回答和终态。DSH 可能缩放附件，原图、提交字节与 Session 附件的摘要要分别核对。模型描述不能作为尺寸或摘要的依据。限流、误读、输出截断和未执行的恢复检查分别记录。

验收正式收件时，另在实际成员回合核对 [`inbox_read` 的输出和确认](storage-architecture.zh.md#正式读取与确认)。记录匹配的流、页和调用，检查 MCP 结果中的图片块或逐图未读原因，再核对 Session 的完整接收证明和对应消费进度。材料准备、浏览器预览或模型识别成功都不能单独证明这条链路已完成。
