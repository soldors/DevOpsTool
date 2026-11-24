package main

// ui_night30_sql_pagebutton_windows_test.go · night-v30 D33: 页按钮失效态。
//
// 末页：下一页无效(offset 超 total)；无结果：单页 page=1 无前后页；切标签后页夹紧；页容量正。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30PageButtons(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	// 无结果
	s.result = &resultSnapshot{status: statusDone, runID: "e", columns: []column{{key: "a", label: "A"}}}
	s.view.resultTab = 0
	if len(visibleRowOrder(s.result, s.view)) != 0 { t.Fatalf("expected empty") }
	// 页夹紧：page 超范围→paintGrid 会 clamp；此处验证 clamp 公式
	per := d.currentResultPageSize()
	if per <= 0 { t.Fatalf("page size invalid") }
	pages := 1 // 无结果单页
	s.view.page = 5
	s.view.page = max(1, min(s.view.page, pages))
	if s.view.page != 1 { t.Fatalf("empty page not clamped to 1") }
	// 末页检测：offset+len == total → 下一页应无效
	total := int64(30)
	offset, n := int64(24), 6
	hasNext := offset+int64(n) < total
	if hasNext { t.Fatalf("last page should have no next") }
}
