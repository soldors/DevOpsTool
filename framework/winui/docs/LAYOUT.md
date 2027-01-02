# WinUI 通用布局

`widget.Arranger` 在现有即时绘制模型上提供可组合的纯几何布局：调用方在视图中持有一个零值可用的实例，每帧把 `Frame`、物理父矩形和可复用的 `[]gfx.Rect` 传入 `Row`、`Column`、`Grid`、`Stack` 或 `SplitPane`。它不启动消息循环，不使用全局可变状态、反射或每帧闭包树；原有 `Layout`、`Track{Min,Grow}`、`Split.Draw/Drag` 与表格 `Column` 保持不变。

## 坐标与换算

- 输入 `Padding`、`Gap` 和 `CellSpec` 的 `Min/Max` 均为 96 DPI 逻辑像素；`b` 与返回的 `[]gfx.Rect` 均为物理像素。
- 内部只经 `f.Px` 换算一次，按窗口各自的 `Frame.DPI` 独立计算。同帧同输入必得同结果，不同窗口不同 DPI 互不串值。
- 内缩先把矩形限制在父矩形内（负内边距归零），再按间隔与最小尺寸分配；即使负原点、极窄、空矩形或反向矩形，也不会产生负尺寸、越界写或溢出分配。

## 尺寸约束与分配策略

`CellSpec{Min, Max, Grow}`：

- `Grow=0` 固定在 `Min`；`Max=0` 表示无上限；正 `Max < Min` 按 `Min` 处理；负尺寸归零。
- `Stack` 的竖向尺寸取 `MinY/MaxY/GrowY`；三项全零时回退到 `Min/Max/Grow`。`Align`、`VAlign` 只作用于 `Stack`。
- 间隔过大时先压缩间隔，为最小内容留出空间。空间仍不足时内容按 `Min` 宽整数比例收缩，舍入余量按稳定索引补齐，总和不超过可用空间。
- 空间充足时先满足全部 `Min`，剩余按 `Grow` 权重分配；命中 `Max` 的轨道饱和后，余额交给未饱和的有权重轨道；舍入余像素按稳定顺序消化。全部饱和时允许尾部留空。
- 所有中间量用 `int64`，并对乘法、坐标、行列数做溢出保护。单次调用输出上限 `1 << 20` 个矩形，超限时返回空切片；`Grid` 额外检查 `len(rows)*len(cols)`。

## 方法与输出寿命

| 方法 | 输出 |
|---|---|
| `Row(f, b, dst, pad, gap, cells)` | `len(cells)` 个水平相邻矩形，交叉轴铺满内框 |
| `Column(...)` | `len(cells)` 个垂直相邻矩形，交叉轴铺满内框；这是 `Arranger` 的方法，与包级表格列类型 `Column` 不冲突 |
| `Grid(f, b, dst, pad, rowGap, colGap, rows, cols)` | `len(rows)*len(cols)` 个矩形，按行优先输出，行列轨道与间隔独立 |
| `Stack(f, b, dst, pad, cells)` | `len(cells)` 个共享同一内框的叠放矩形，按 `Align`/`VAlign` 定位 |
| `SplitPane(f, s, id, cmd, b, pad, axis)` | 调用 `Split.Draw`，返回两个内容矩形，分隔条命中与光标只登记一次 |

- 返回的 `dst` 归调用方所有，可跨帧持有；它不借用 `Arranger` 的内部暂存，后续 `Arranger` 调用不会覆盖旧结果。传入 `dst[:0]` 可复用容量。
- `Arranger` 的暂存切片随最大布局增长，应每视图一个、不要并发共享；稳态 `Row`/`Column` 纯几何路径在预热后为 `0 allocs/op`。
- 输入 `cells`、`rows`、`cols`、`pad`、`b` 不会被修改。空父矩形时为每项输出零矩形，复用 `dst` 不会残留上帧坐标。
- `Stack` 每层独享完整内框，独立计算尺寸。`SplitPane` 遇到超过有符号 32 位拖动范围的跨度时返回空矩形并取消拖动。`Stack` 仅计算几何；绘制与点击优先级由现有 `Frame` 决定（后登记的 `Hit` 胜出）。
- `SplitPane` 复用 `Split` 的持久 `Fraction`、`MinFirst/MinSecond` 与拖动协议：在 `DragView.Drag` 中匹配 `cmd` 时转发 `s.Drag(pt, start)`。为每个分隔条分配稳定且唯一的 `WidgetID`，不要重复登记命中；`Split` 不提供键盘激活行为。

## 最小示例

```go
type formView struct {
    arr  widget.Arranger
    side widget.Split
    dst  []gfx.Rect
    edit host.Edit
    name host.CommandID
}

var (
    bodyRows = []widget.CellSpec{{Min: 36}, {Grow: 1}}
    formRows = []widget.CellSpec{{Min: 32}, {Min: 32}}
    formCols = []widget.CellSpec{{Min: 64}, {Grow: 1}}
)

func (v *formView) Draw(f *host.Frame) {
    v.dst = v.arr.Column(f, f.Bounds, v.dst[:0], widget.Padding{Left: 10, Top: 8, Right: 10, Bottom: 8}, 8, bodyRows)
    first, main := v.arr.SplitPane(f, &v.side, f.ID(1), v.name, v.dst[1], widget.Padding{}, widget.Horizontal)
    cells := v.arr.Grid(f, main, nil, widget.Padding{Left: 8, Top: 8}, 6, 8, formRows, formCols)
    f.Text(cells[0], gfx.FontBody, f.Theme.Muted, "名称", gfx.AlignLeft)
    _, _ = widget.TextFieldIn(f, f.ID(10), &v.edit, cells[1], main)
    _ = first
}

func (v *formView) Drag(_ host.WidgetID, cmd host.CommandID, pt gfx.Point, start bool) bool {
    return cmd == v.name && v.side.Drag(pt, start)
}
```

动态调宽或切换 DPI 时，绘制、原生编辑框的 `TextFieldIn` 裁剪视口与命中区务必使用同一组返回矩形，避免点击与显示错位。完整可运行示例见 [examples/layout](../examples/layout/main_windows.go)，含工具栏、侧栏分隔、Grid 表单、托管 `Edit` 与 Stack 状态叠层；`-smoke` 在隔离桌面验证输入交互与关闭。
