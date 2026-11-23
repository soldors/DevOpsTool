# G563/G564 · URL 光标模型（V802）

- 字段：`apiState.urlCaret`（rune 下标 int32）、`urlView`（可见窗口起始 rune）。
- 映射：`urlCaretFromX(dc, font, url, relX)` —— 逐 rune 累计 GDI 宽度，取最近边界；测试用真实内存 DC。
- 绘制：`urlVisibleText`（横向窗口）+ 光标竖线在 `urlCaretX`；同 code 字体同 DPI。
- 编辑：`apiAppendAPI`（url）在光标处插入；`apiBackspace` 删光标前一 rune；Delete=apiURLDeleteAt。
- 移动：apiURLCaretMove/Home/End；参数写回 clampCaretAfterURLRewrite。
- 每请求恢复：apiWorkingDraft 保存/恢复 urlCaret/urlView（V802/G569）。
- 共享字段 diff：apiState += {urlCaret, urlView}（2 字段）。
