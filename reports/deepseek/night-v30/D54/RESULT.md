# D54 · UIA 屏幕 Bounds 与隐藏控件 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D54-env.txt

## 结论

- 外部 UIA 客户端已读 10 节点屏幕 Bounds（D20 `D20-external.log`，PID/名称/类型/坐标）；遮挡/切模块/最小化/关闭下节点与实际鼠标热区比对需可见前台窗口。
- 本会话隐藏窗外部探测坐标不一致（同 D20），**遮挡/最小化/关闭的真实 Bounds 与实际热区比对** → **PARTIAL**。

## 实际环境

- Win11 build 26300；外部 UIAutomationClient；桌面共用。

## 已验

- D20 外部 10 节点 Bounds（LOCAL）。

## 缺什么 / 补测

- 可见前台：遮挡/切模块/最小化/关闭时节点 Bounds vs 实际鼠标热区；外部测试客户端记录。

## 命令与退出码

```
pwsh reports/deepseek/night-v30/D20/checks/d20-probe.ps1 -Exe dist/n30.exe   # 节点 Bounds（隐藏/遮挡比对待前台）
```

