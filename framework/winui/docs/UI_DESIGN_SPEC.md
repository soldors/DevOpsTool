# WinUI 绘图与资源约定

## 坐标和主题

- 布局按 96 DPI 计算，交给绘图函数前仅转换一次。坐标使用物理像素，矩形右边界和下边界不包含在内。绘制、命中与原生子窗口使用同一份布局结果。
- 每个窗口独立持有主题、DPI 与绘图资源。`gfx.DefaultTheme(dark)` 返回可自行调整的值。新增颜色先在 `gfx/theme_windows.go` 定义语义字段，使用方通过字段取色。
- `gfx.Color` 按 RGB 保存。仅在 GDI 调用边界通过 `ColorRef()` 交换红蓝通道。圆和线段走抗锯齿绘图路径。
- 字重限 400、700，界面中文优先 Microsoft YaHei UI。用 `uitest.CheckFont` 验证实际字体、字重和质量，检查中文没有回退到宋体。

## 线程和生命周期

- 绘图和释放都在创建对象的 UI 线程完成。使用 `runtime.LockOSThread` 锁定线程，退出时先释放绘图对象再解锁。禁止复制正在使用的 Surface 或 Raster。
- `gfx.NewDIB` 和 `gfx.NewCompatible` 创建失败时返回 nil。Surface 持有内存 DC 和位图，调用方只借用句柄。关闭 Surface 后所有借用的句柄和像素切片立即失效。
- DIB 像素从上到下排列。GDI 写入后先调用 `gfx.Flush()` 再用 CPU 访问。预乘 alpha 仅用于合成来源，转存不透明 PNG 时明确写入不透明度。兼容位图没有 CPU 像素视图。
- 预热后分别核对两个真实 HWND 的位图与 GDI、USER 句柄。覆盖 96、120、144、168、192 DPI 和浅深主题，关闭其中一窗后另一窗像素应保持稳定。测试注入逻辑 DPI，跨屏行为另做实机验证。

## 文字和图标

- 字体按 `RoleSpec` 取基准规格，字号单位为十分之一逻辑像素，行高单位为逻辑像素。只在创建字体时计算物理字号。标准、锐利、柔和分别使用质量 6、5、4。更换 DPI 或质量时重建字体集，先解除旧控件的选入关系。
- UI 字体依次尝试 Microsoft YaHei UI、Microsoft YaHei、Segoe UI。等宽字体依次尝试 Cascadia Mono、Consolas、Courier New。字体目录只枚举一次，公开查询返回副本。等宽单行按文字分段测量和绘制，含中日韩字符的折行段落统一使用 UI 字体。
- `FontSet.Font` 和 `FontSet.Face` 借出句柄，调用者不得单独释放。直接用 `CreateFont` 创建的独立句柄由创建者调用 `ReleaseFont`。每个窗口的 `FontSet`、`Raster`、`IconCache` 均不得按值复制。
- 新图标基于 16 单位设计网格，基本线宽 1.5。已有 24 单位图形可以直接使用对应网格。图标缓存最多保留 128 张位图，最大缓存边长为 64 物理像素，超过时直接绘制。缓存采用四倍采样和预乘透明度。变更图形时使用新的编号或清空缓存。主题切换及 DPI 变化时调用 `IconCache.Close`，之后可复用同一缓存。
- 添加主题时在 `gfx/theme_windows.go` 维护基础色与派生关系。普通画布和内嵌面板的文字对比度不同，分别使用 `Theme` 主色字段和 `Layers` 配对字段。
