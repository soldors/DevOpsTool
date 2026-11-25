# D3545 · DevTools R07 可读名/坐标/焦点参考
参考 `D:/Codes/DevTools/db_ops_studio_ui @ 8970b93` R07（无障碍）。
| 项 | DevTools R07 | 本应用采用 | 依据 |
| 可读名 | 控件标签 + 状态后缀 | “执行查询 / 运行中（执行查询）” | ui_v6_a11y 树 + D3507 dump |
| 坐标 | UIA Bounds 取自客户区换算 | provider bounds = 屏幕矩形 | D3521 逐值一致 |
| 焦点 | FocusChanged + 焦点环 | UIA focused 与自绘焦点一致 | D3515 |
| 事件 | 属性/结构分类型 | name/enabled + ChildAdded/Removed | D3511–D3513 |
未采用：R07 的虚拟化子树懒加载（本应用一次性发布白名单节点）。
入口：`cmd/opstool/ui_v6_a11y_windows.go buildAccessibleTree`、`ui_v11_a11y_view_windows.go`、`ui_v20_a11y_publish_windows.go`。
<!-- reopen 3541 -->
