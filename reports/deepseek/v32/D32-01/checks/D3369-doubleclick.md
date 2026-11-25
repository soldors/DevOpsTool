# D3369 · 实体双击标题栏最大化/还原 — PARTIAL
要求层级 LOCAL（实体双击 + 独占可操作桌面）。
已覆盖（INJECT）：D3368 `TestV32MaximizeEdgeAndRestore` 验证非客户区边缘缩放方位、最大化后角落属标题栏、恢复矩形在工作区内；D3356 真实启动确认窗口类 OpsToolWorkbench 且默认居中。
缺项：实体双击空白标题栏的最/还原位置未取证。当前会话桌面与 GLM 线共用，无独占前台与确认归属，故不做实体输入。
最短复跑：
1. 独占桌面下启动 dist 候选（-size 1200x800），确认 PID 与类 OpsToolWorkbench；
2. 记录窗口矩形 R0；双击标题栏空白 → 记录最大化矩形 R1（应等于工作区）；
3. 再次双击 → 记录 R2（应等于 R0，±2px）；
4. 记录 system DPI 与工作区。
