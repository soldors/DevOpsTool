# D34-01 · INTEGRATION
- 改动文件：`cmd/opstool/ui_v34_sql_preview_windows.go`（新增）、`cmd/opstool/paint_inspector_windows.go`（对象详情段）。
- 未改共享入口：dispatch、窗口过程、全局状态、依赖均未动。
- 新增测试：`ui_v34_sql_detail_windows_test.go`、`ui_v34_sql_preview2_windows_test.go`、`ui_v34_sql_scope2_windows_test.go`、`ui_v34_sql_detail2_windows_test.go`。
- 需要 Codex 的接线（一行）：`interaction_windows.go` 的 dispatch 末尾增加 `default: if d.dispatchV34SQL(a) { return }`；建议实现：
  ```go
  func (d *nativeWindow) dispatchV34SQL(a action) bool {
      switch a.kind {
      case "insp-preview":
          // 展开/聚焦预览区（保持只读）
      case "insp-preview-copy":
          return d.v34CopyPreview()
      case "insp-preview-insert":
          _, _, ok := d.v34InsertPreview(false); return ok
      case "insp-preview-newtab":
          _, _, ok := d.v34InsertPreview(true); return ok
      }
      return false
  }
  ```
- Core C34-01 接通后：把 `v34ObjectMetaFor` 的列来源从 `s.catalog.columns` 换成 Core 契约字段即可，UI 无需改动。
