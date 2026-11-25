# D32-04 · INTEGRATION

## 所有权与改动
- 本包**未改产品代码**，新增内容为驱动与测试证据：
  `tasks/long-run-v32/drivers/deepseek/{uia_receiver.cpp,uia_fixture.cpp,uia_coords_probe.ps1,gdi_probe.ps1}`、
  `cmd/opstool/ui_v32_a11y_*_windows_test.go`（自有测试）。
- `ui_v11_a11y_*`/`ui_v20_a11y_*` 仅被测试调用，未改行为。

## 跨线发现（交 Codex）
- 内嵌 Scintilla 原生子窗的 UIA Pane 名称 = 文档正文（`--dump-tree` 实证）。修复涉及主窗口结构与原生子窗托管，
  建议包裹层窗口 + 稳定名称，或拦截 legacy IAccessible 桥。本线 provider 视图已验证不含草稿/凭据（D3528/D3526）。
- `GetGuiResources` 在本机对本产品返回 0（POSITIVE_COUNT=0），资源判定改用进程内正计数（`-paintprobe` 104→103）。

## 复跑入口
```powershell
# 1) 正向/负向外部对照（fixture + receiver）
dist\drivers\uia_fixture_x64.exe            # 记下 pid
dist\drivers\uia_receiver_x64.exe OpsToolDay22UiaFixture <pid>
dist\drivers\uia_receiver_x64.exe OpsToolDay22UiaFixture <错误pid>   # 期望 exit=4
# 2) 产品实验树外部枚举
dist\v32-x64.exe -size 1200x800 -uia-experimental
dist\drivers\uia_receiver_x64.exe --dump-tree <product-pid>
dist\drivers\uia_receiver_x64.exe --from-point <product-pid> <x> <y>
# 3) 坐标与 GDI
pwsh -NoProfile -File tasks\long-run-v32\drivers\deepseek\uia_coords_probe.ps1 -Exe dist\v32-x64.exe -Receiver dist\drivers\uia_receiver_x64.exe -OutDir <dir>
pwsh -NoProfile -File tasks\long-run-v32\drivers\deepseek\gdi_probe.ps1 -Exe dist\v32-x64.exe -OutFile <file>
```

## 交接
- 下一包 D32-05 从本包 end 继续；候选统一在 D32-05 出四份（x64/x86/Win7x64/Win7x86）并逐份冒烟。
