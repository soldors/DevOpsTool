package main

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAPIResponseModeRoundTrip(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	const raw = `  { "a" : [ 1, 2 ] }  `
	a.response = &apiResponse{body: raw}
	a.sent = true
	for _, i := range []int{1, 2, 1, 0, 2, 0} {
		items := d.toolPopupItems("api-resp-mode")
		d.toolPopup = toolPopup{kind: "api-resp-mode", items: items}
		d.toolPopupChoose(i)
		if !d.toolPopupItems("api-resp-mode")[i].checked {
			t.Fatal("wrong selection", i)
		}
		if i == 0 && (a.response.body != raw || a.respRawBody != "") {
			t.Fatal("lost original")
		}
		if i == 2 && a.response.body != `{"a":[1,2]}` {
			t.Fatal("compact", a.response.body)
		}
		if i == 1 && !strings.Contains(a.response.body, "\n") {
			t.Fatal("pretty", a.response.body)
		}
	}
	a.response.body = "plain"
	if d.formatAPIResponseJSON() || a.response.body != "plain" || a.respMode != "" {
		t.Fatal("invalid JSON changed")
	}
}

func TestAPIResponseBounds(t *testing.T) {
	checkAPIResponseBounds(t, false)
}

func TestAPIResponseBoundsWithAssertionsAndTruncation(t *testing.T) {
	checkAPIResponseBounds(t, true)
}

func checkAPIResponseBounds(t *testing.T, preview bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := &nativeWindow{dpi: dpi, app: newAppState(), paintHover: &hoverState{}}
			d.app.module = moduleAPI
			d.app.theme = newTheme(dark)
			d.painter = newNativePainter(dpi, d.app.theme)
			surf, _, ok := newIconBitmap(0, d.px(780))
			if !ok {
				t.Fatal("DIB")
			}
			a := &d.app.api
			a.response = &apiResponse{status: "200 OK", code: 200, body: strings.Repeat("example\n", 100), elapsed: 1924 * time.Millisecond}
			a.sent = true
			if preview {
				a.response.truncate = true
				a.response.assertResults = []apiAssertResult{{Reason: "响应被截断，JSON 断言无法可靠评估"}}
			}
			for _, width := range []int32{220, 260, 305, 360, 420, 520, 750} {
				r := box(0, 0, d.px(width), d.px(450))
				for _, find := range []bool{false, true} {
					a.respFindOpen = find
					d.hits.reset()
					d.paintAPIResponse(surf.dc, r)
					seen := map[string]bool{}
					for _, it := range d.toolPopupItems("api-resp-overflow") {
						if preview && it.value == "api-resp-export" && !strings.Contains(it.title, "预览") {
							t.Fatal("missing preview label", it.title)
						}
						seen[it.value] = true
					}
					for i, h := range d.hits.regions {
						b := h.rect
						if b.Left < 0 || b.Right > r.Right || b.Left >= b.Right {
							t.Fatalf("width %d %s %+v", width, h.action.kind, b)
						}
						if h.action.kind == "api-resp-sb-v" && b.Right != r.Right-d.px(8)+d.px(6) {
							t.Fatal("status shrank body")
						}
						for _, prev := range d.hits.regions[:i] {
							p := prev.rect
							if p.Left < b.Right && p.Right > b.Left && p.Top < b.Bottom && p.Bottom > b.Top {
								t.Fatalf("width %d overlap %s %s", width, h.action.kind, prev.action.kind)
							}
						}
						if preview && h.action.kind == "api-resp-export" && !strings.Contains(h.label, "预览") {
							t.Fatal("missing preview hint")
						}
						seen[h.action.kind] = true
					}
					if preview && !seen["api-reqtab"] {
						t.Fatal("missing assertion summary")
					}
					if seen["api-resp-mode"] {
						for _, it := range d.toolPopupItems("api-resp-mode") {
							seen[it.value] = true
						}
					}
					for _, k := range []string{"api-resp-sb-v", "api-resp-copy", "api-resp-find-open", "api-details", "api-response-clear", "api-resp-format", "api-resp-original", "api-resp-minify", "api-resp-lineno", "api-resp-wrap", "api-resp-export"} {
						if !seen[k] {
							t.Fatal("unreachable", width, k)
						}
					}
				}
			}
			surf.release()
			d.painter.release()
		}
	}
}
