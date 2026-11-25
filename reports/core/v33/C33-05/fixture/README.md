# C33-05 只读查询联合夹具

本目录可整体复制到其他线的独立工作目录。脚本不依赖调用时的当前目录，只要求显式提供 Core 工作树和输出目录。

## 前置

- Windows、PowerShell 7、Go 1.26.1。
- PostgreSQL 15.3/16.3 二进制可用；默认路径见 `PERMISSIONS.md`，可用环境变量覆盖。
- 仅使用合成回环数据；不得指向生产数据库。

## 正常运行

```text
pwsh -NoProfile -File "<fixture>/run.ps1" -CoreRoot "D:/Codes/DevOpsTool/.cache/long-run-v33/core" -OutputDir "<independent-output>"
```

脚本运行启动配置、权限读回、生命周期、池恢复、结果/导出路径、资源指标和消费者契约七组用例，保存 `readonly-joint.jsonl`，并在有失败事件或非零退出码时抛错。成功时输出命名 pass 数、唯一测试数和失败数。

## 失败复现

当前代码：

```text
pwsh -NoProfile -File "<fixture>/reproduce.ps1" -CoreRoot "D:/Codes/DevOpsTool/.cache/long-run-v33/core" -OutputDir "<independent-output>"
```

脚本分别复现错库、断线、角色不符、坏参数、写拒绝、密码脱敏及五种执行终态。这里的“失败”是被正常断言的服务器/取消错误，不等于测试失败。

已知 `connecting` 漏发缺陷的修前源码是 `ea43748525f66f103becc34058503cda280a4b0b`，修复提交是 `e6b73f815f43762123b6cf1bfc16968acb370f8e`。在已有、只读的修前工作树副本中可运行：

```text
pwsh -NoProfile -File "<fixture>/reproduce.ps1" -CoreRoot "<pre-fix-copy>" -OutputDir "<independent-output>" -ExpectConnectingFailure
```

该开关只接受生命周期用例失败，用于证明修前复现；不要在当前工作树切换或覆盖提交。

## 可复用数据

- `consumer-contract.json`：目录身份、UTF-8 语句范围、结果单元格、导出事件和关闭错误的最小形状。
- `PERMISSIONS.md`：角色矩阵、只读边界、脱敏规则和未验条件。
- 原始修前/修后证据位于 Core 工作树 `reports/core/v33/C33-05/checks/`。
