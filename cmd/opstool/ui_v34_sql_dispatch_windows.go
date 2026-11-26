package main

// v34 SQL actions that are owned by the DeepSeek UI and consume the Core
// preview contract. Keeping these actions in their own file leaves the
// existing dispatcher behavior unchanged for every other action kind.
func (d *nativeWindow) dispatchV34SQL(a action) bool {
	switch a.kind {
	case "insp-preview":
		d.setToast("只读预览已就绪")
		d.invalidate()
		return true
	case "insp-preview-copy":
		if d.v34CopyPreview() {
			d.setToast("已复制只读预览 SQL")
		} else {
			d.setToast("当前对象暂无可用预览 SQL")
		}
		d.invalidate()
		return true
	case "insp-preview-insert":
		if _, _, ok := d.v34InsertPreview(false); ok {
			d.setToast("已插入当前标签")
		} else {
			d.setToast("当前对象暂无可插入预览 SQL")
		}
		d.invalidate()
		return true
	case "insp-preview-newtab":
		if _, _, ok := d.v34InsertPreview(true); ok {
			d.setToast("已插入新标签")
		} else {
			d.setToast("当前对象暂无可插入预览 SQL")
		}
		d.invalidate()
		return true
	}
	return false
}
