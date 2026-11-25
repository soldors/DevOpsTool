# D3521 · 真实窗体客户区与屏幕坐标对照 UIA Bounds — PASS(LOCAL)
凑试：`uia_coords_probe.ps1`（自有进程，仅移动/最小化自己的窗口，不注入键鼠）
实测（checks/D3521-3525-coords.log）：
- 窗口 `GetWindowRect = [287,176,1420,843]`，客户区 1133x666；UIA `ROOT bounds = [287,176,1420,843]` → 完全一致。
- ROOT RuntimeID `[42,1509620]`（hwnd 派生），控件类型 50032（Window）。
结论：外部 UIA Bounds 与真实窗口屏幕矩形对齐。
<!-- reopen-group5 -->
