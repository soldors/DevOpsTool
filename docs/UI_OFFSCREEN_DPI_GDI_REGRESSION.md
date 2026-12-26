# 离屏渲染、DPI 缩放与 GDI/USER 句柄回归

入口：`TestUISpecGate` 的两个子测试（`cmd/opstool/ui_offscreen_dpi_gdi_regression_windows_test.go`）：

- `OffscreenDPIMatrix`：96/144/192 DPI × Light/Dark 六组合；每组依次覆盖
  - SQL 工具栏 + 查找条（`paintSQL`，查找条命中输入/上一个/下一个/关闭）；
  - SFTP 抽屉（`paintSSH` 的 SFTP 面板，上传/隐藏/路径）；
  - API 网络与 TLS 弹窗（`openAPINetworkModal` + `paintAPINetworkModal`）；
  - API 环境变量批量编辑弹窗（`openAPIEnvBulkEditor` + `paintAPIEnvBulkModal`）；
  - 追踪表格 + 详情四页签（`paintTracer`、`paintTracerDetails`）。
  每组校验 painter 全部字体句柄（`GetObjectW(LOGFONT)`）字重只能 400/700、quality 4–6；
  `monoCJKFallback` 显式指向对应 UI 字体且 `actualFaceName` 不含 SimSun/宋体；
  命中区的中心点由 `hits.at` 取到本身（没有越界或被后登记的命中区遮挡），全部命中在渲染面内；
  弹窗几何（保存/取消按钮、视口、三选区）在弹窗内且互不重叠。
  裸色由同一 `TestUISpecGate` 的 `ASTNoMagicColors` 全局静态门禁断言（新增文件全在 `_test.go`，不改生产绘制）。
- `OffscreenHandleConvergence`：放大父窗至 2400×1600 后，在 96/144/192 × Light/Dark 的每个组合里
  重绘 SQL、开→画→关 API 网络弹窗、开→关 API 批量编辑弹窗并 `pumpMessages`；
  先跑 8 轮预热进入 Windows 窗口对象稳态，再计 3 轮净增长：
  GDI `after <= before` 严格通过；USER 允许 `after <= before + 2` 的量化噪声带（真实线性泄漏约每轮 20）。

## 定向命令（PowerShell，仓库根）

```powershell
$env:CGO_ENABLED = '0'
# 完整 UI spec 门禁（含新矩阵与句柄回归）
go test -v -count=1 -run '^TestUISpecGate$' ./cmd/opstool

# 只跑 DPI×主题离屏矩阵
go test -v -count=1 -run '^TestUISpecGate$/^OffscreenDPIMatrix$' ./cmd/opstool
# 只跑一个 DPI/主题组合（子测试名含斜杠，必须拆两段正则）
go test -v -count=1 -run '^TestUISpecGate$/^OffscreenDPIMatrix$/^192DPI/Dark$' ./cmd/opstool
# 只跑句柄收敛（进程级计数，勿并行）
go test -v -count=1 -parallel 1 -run '^TestUISpecGate$/^OffscreenHandleConvergence$' ./cmd/opstool

# 同类源码级断言
go test -v -count=1 -run '^TestUISpecGate$/^ASTFontWeights$' ./cmd/opstool
go test -v -count=1 -run '^TestUISpecGate$/^ASTNoMagicColors$' ./cmd/opstool
```

## 失败排查指引

1. **先看子测试名** `OffscreenDPIMatrix/<DPI>DPI/<Light|Dark>`，它给出缩放与主题；再用
   `-run '^TestUISpecGate$/^OffscreenDPIMatrix$/^<...>$'` 单独复现。
2. **字重/质量**：`offscreenCheckFonts` 报 `weight`/`quality`/`n`。去 `ui_tokens_windows.go`
   用 `fontWeightRegular`(400)/`fontWeightBold`(700)；不要新建 500/600；检查 `defaultFontQuality`
   与 `newNativePainterWithQuality` 的 `quality`。
3. **中文回退宋体**：报 "Songti-family face" 或 `CJK fallback=... want ...`。检查
   `fontStackUI/fontStackMono`、`registerMonoFallback` 注册对（code↔body、tableMono↔table、
   codeBold↔bodyStrong、keycap↔menuSection、countNum↔badge）；不得硬编码 SimSun/宋体。
4. **命中区越界/被遮挡**：错误里有 `scene hit[i] kind label rect area`，或
   `hit ... center is obscured by "<other kind>"`。到对应 paint 函数查 `hits.add/addFocus`；
   中心点 `hits.at` 按"后登记者优先"，确保小控件排在背景/大容器之后、矩形落在 `area` 内。
5. **弹窗布局越界/重叠**：`API network layout <field> out of modal` 或 `... controls overlap`。
   `apiNetworkModalLayout` 是唯一真源，必须用 `d.px`；测试时父窗已设为 `d.px(1200)×d.px(800)`
   防 192 DPI 被 600×400 的测试父窗截成滚动视口。若视口被截，只有 `bodyViewport` 内可见控件参与断言。
6. **GDI 净增长 > 0**：日志有两轮计数。`runtime.GC()` 后仍增长说明有真实 GDI 句柄未释放；
   看该子场景新建的 DC/BM/字体/刷子/Region，确保 `DeleteObject/DeleteDC/Release`。与
   `TestUISpecGate/ZeroGDILeakAcrossModules` 区别：新测试专查上述五个子场景和 96–192 DPI。
7. **USER 净增长 > 基线+2**：先确认是否只跑本测试（`-parallel 1 -count=1`，关并行）。
   本测试要求先 8 轮预热再看 3 轮；Windows 首次弹窗会建窗口类缓存，预热前读数不作数。
   若预热后每轮仍线性涨，优先排查 `openAPINetworkModal` 的 modal/backdrop/4 个 EDIT 子窗、
   `DestroyWindow` 与 `modalOwners/popupBuffers` 是否配对；用 Process Explorer 的 USER 句柄分类核对。
8. **偶发 ±1 USER**：`GetGuiResources(GR_USEROBJECTS)` 含窗口管理缓存，属噪声；GDI 不允许增长，
   USER 允许 2 个以内的稳态波动。测前关闭 IDE/终端等会改系统句柄数的干扰程序。
9. **Windows 无交互桌面 / 非 Windows**：本测试需 Win32 GDI + USER，只能在 Windows 桌面测试机跑；
   本环境 `CGO_ENABLED=0`，不要为它开启 cgo。所有新测试在 `_test.go` + `//go:build windows`。
