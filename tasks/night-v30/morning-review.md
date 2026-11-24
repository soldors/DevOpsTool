# night-v30 明早联审

从同一项目读取三条夜间工作树的实际 HEAD、任务报告与证据。先运行收件摘要，再核对 `ROUND-1.md`、`ROUND-2.md`、`FINAL.md` 或 `RESUME.md`。

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v30/review-status.ps1"
```

先记录已提交且 READY 的任务和当前工作树改动。PARTIAL、BLOCKED、收件失败与尚无提交分别注明。核对证据是否覆盖正常入口及报告所称层级。再复审产品 diff，优先 Core 数据与文件边界、GLM 异步归属与文件/凭据保护、DeepSeek 焦点与绘制。day-v28 和 day-v29 的日间提交从原分支单独对账。若同一产品 hunk 与夜间修复重叠，先复现、选择可验证方案，然后在隔离联审工作树复测。

在本地集成线接收经过联审的提交和修复。复跑全量测试、静态检查、x64/x86 构建及受影响的真实回环或窗口探针，再用实际合并 SHA 编写汇总。独占前台、目标设备、工具链及数据依赖单列补测起点。候选分发由用户处理。
