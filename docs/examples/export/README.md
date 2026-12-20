---
title: 导出筛选结果
---

用户需要从列表下载当前筛选结果。复用列表的权限校验和查询逻辑。

```mermaid
flowchart LR
  API[导出接口] --> Verify[联调与验收]
  UI[下载按钮] --> Verify
```

[导出接口](tasks/001-api.md)和[下载按钮](tasks/002-ui.md)可以并行开发，完成后再[联调](tasks/003-verify.md)。

## 验收标准

下载内容与列表一致，空结果和失败重试均有测试。
