package main

import (
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/apicfg"
)

func TestAPIRow3UnifiedNetworkButtonStates(t *testing.T) {
	cases := []struct {
		name  string
		setup func(d *nativeWindow)
		want  string
	}{
		{"direct", func(d *nativeWindow) {
			d.app.api.proxyURL, d.app.api.sshRoute, d.app.api.insecureTLS = "", "", false
		}, "直连"},
		{"proxy", func(d *nativeWindow) {
			d.app.api.proxyURL, d.app.api.sshRoute, d.app.api.insecureTLS = "http://127.0.0.1:7890", "", false
		}, "代理"},
		{"ssh", func(d *nativeWindow) {
			d.app.ssh.hosts = []sshHost{{id: "ssh-p0", name: "跳板机-A", host: "10.0.0.1", port: "22", user: "ops"}}
			d.app.api.proxyURL, d.app.api.sshRoute, d.app.api.insecureTLS = "", "ssh-p0", false
		}, "SSH · 跳板机-A"},
		{"insecure-tls", func(d *nativeWindow) {
			d.app.api.proxyURL, d.app.api.sshRoute, d.app.api.insecureTLS = "", "", true
		}, "TLS!"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := apiUXWindow(t)
			d.app.api = newAPIState()
			d.app.module = moduleAPI
			tc.setup(d)
			area := v5WorkArea(1000, 720)
			surface := testOffscreenSurface(t, d.px(1000))
			d.hits.reset()
			d.paintAPIRequest(surface.dc, area)
			var net *hitRegion
			networkCount, sshCount, reqTabCount := 0, 0, 0
			var reqTabRight int32 = -1
			for i := range d.hits.regions {
				h := &d.hits.regions[i]
				switch h.action.kind {
				case "api-network":
					networkCount++
					net = h
				case "api-ssh-route":
					sshCount++
				case "api-reqtab":
					reqTabCount++
					if h.rect.Right > reqTabRight {
						reqTabRight = h.rect.Right
					}
				}
			}
			if networkCount != 1 || sshCount != 0 {
				t.Fatalf("network entries: api-network=%d api-ssh-route=%d, want 1/0", networkCount, sshCount)
			}
			if reqTabCount != 4 {
				t.Fatalf("left request tabs missing: %d", reqTabCount)
			}
			if net == nil || !strings.Contains(net.label, tc.want) {
				t.Fatalf("network label = %q, want contains %q", hitLabel(net), tc.want)
			}
			if net.rect.Left < reqTabRight {
				t.Fatalf("network entry overlaps left sub-tabs: net=%+v subRight=%d", net.rect, reqTabRight)
			}
			if d.app.api.networkAnchor != net.rect {
				t.Fatalf("networkAnchor not synced: %+v vs %+v", d.app.api.networkAnchor, net.rect)
			}
			surface.release()
		})
	}
}

func hitLabel(h *hitRegion) string {
	if h == nil {
		return "<nil>"
	}
	return h.label
}

func apiP0TabFixture(t *testing.T) (*nativeWindow, []apiRequestTab) {
	t.Helper()
	d, _ := polishModalWindow(t)
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	a := &d.app.api
	reqs := make([]apiRequestSpec, 0, 5)
	for i := 1; i <= 5; i++ {
		reqs = append(reqs, apiRequestSpec{id: "r" + itoa(i), name: "请求" + itoa(i), method: "GET", url: "https://example.test/" + itoa(i)})
	}
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: reqs}}
	a.activeColl, a.activeReq = -1, -1
	a.openTabs, a.activeTabIndex = nil, -1
	a.draftsByID, a.fileDrafts, a.fileScopes = nil, nil, nil
	for i := 1; i <= 5; i++ {
		d.selectAPIRequest("c1", "r"+itoa(i))
	}
	a.draftsByID["r2"].spec.url += "/dirty"
	a.draftsByID["r4"].spec.url += "/dirty"
	orig := append([]apiRequestTab(nil), a.openTabs...)
	dirty := 0
	for _, tab := range a.openTabs {
		if a.apiTabDirty(tab) {
			dirty++
		}
	}
	if dirty != 2 {
		t.Fatalf("fixture dirty tabs=%d, want 2", dirty)
	}
	return d, orig
}

func TestAPITabBatchCloseDirtySingleConfirmNoLoop(t *testing.T) {
	modes := []struct {
		name string
		run  func(d *nativeWindow)
		// kept is the number of surviving tabs after confirmation.
		kept      int
		wantDirty string
	}{
		{"close-others", func(d *nativeWindow) { d.apiCloseTabsBatch("关闭其他标签", []int{1, 2, 3, 4}) }, 1, "2 个"},
		{"close-right", func(d *nativeWindow) { d.apiCloseTabsBatch("关闭右侧标签", []int{2, 3, 4}) }, 2, "1 个"},
		{"close-all", func(d *nativeWindow) { d.apiCloseTabsBatch("关闭全部标签", []int{0, 1, 2, 3, 4}) }, 0, "2 个"},
	}
	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			d, orig := apiP0TabFixture(t)
			start := time.Now()
			mode.run(d)
			if time.Since(start) >= time.Second {
				t.Fatal("api batch close took too long (possible loop)")
			}
			if !d.confirm.open {
				t.Fatal("dirty batch close did not open one aggregate confirmation")
			}
			if !strings.Contains(d.confirm.message, mode.wantDirty) || !strings.Contains(d.confirm.message, "未保存") {
				t.Fatalf("aggregate message = %q", d.confirm.message)
			}
			if len(d.app.api.openTabs) != 5 {
				t.Fatal("tabs changed before confirm")
			}
			d.confirmAccepted()
			if len(d.app.api.openTabs) != mode.kept {
				t.Fatalf("%s kept %d tabs, want %d", mode.name, len(d.app.api.openTabs), mode.kept)
			}
			for i := 0; i < mode.kept; i++ {
				if d.app.api.openTabs[i] != orig[i] {
					t.Fatalf("%s kept wrong tab at %d", mode.name, i)
				}
			}
		})
	}
	// All-clean tabs close directly without a confirm.
	d, _ := apiP0TabFixture(t)
	d.app.api.draftsByID["r2"].spec.url = strings.TrimSuffix(d.app.api.draftsByID["r2"].spec.url, "/dirty")
	d.app.api.draftsByID["r4"].spec.url = strings.TrimSuffix(d.app.api.draftsByID["r4"].spec.url, "/dirty")
	start := time.Now()
	d.apiCloseTabsBatch("关闭全部标签", []int{0, 1, 2, 3, 4})
	if time.Since(start) >= time.Second || d.confirm.open || len(d.app.api.openTabs) != 0 {
		t.Fatalf("clean close-all should clear directly: confirm=%v tabs=%d", d.confirm.open, len(d.app.api.openTabs))
	}
	// Right-click routing: a tab hit opens the four-item API tab menu.
	d2, _ := apiP0TabFixture(t)
	area := wapi.RECT{Left: 0, Top: 0, Right: d2.px(1200), Bottom: d2.px(800)}
	d2.layout = d2.computeLayout(area)
	_, _, work, _ := d2.apiLayout(d2.layout.workArea)
	row1, _, _ := d2.apiWorkRows(work)
	surface := testOffscreenSurface(t, d2.px(1200))
	d2.hits.reset()
	d2.paintAPIRequestTabs(surface.dc, row1)
	var tabPoint wapi.POINT
	for _, h := range d2.hits.regions {
		if h.action.kind == "api-request-tab" && h.action.n == 1 {
			tabPoint = wapi.POINT{X: (h.rect.Left + h.rect.Right) / 2, Y: (h.rect.Top + h.rect.Bottom) / 2}
		}
	}
	if tabPoint.X == 0 && tabPoint.Y == 0 {
		t.Fatal("api tab hit not painted")
	}
	if !d2.showAPITabContextMenu(tabPoint.X, tabPoint.Y) || !d2.explorerMenu.open || len(d2.explorerMenu.items) != 4 {
		t.Fatalf("api tab context menu not opened: %+v", d2.explorerMenu)
	}
	d2.closeContextMenu()
	surface.release()
}

func TestAPIHeaderToggleSkipsSendAndCurl(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.headers = []apiHeader{
		{key: "X-Skip-Me", value: "should-not-go"},
		{key: "Content-Type", value: "text/plain"},
	}
	a.url = "https://example.test/api"
	a.bodyType = apiBodyJSON
	a.body = `{"a":1}`
	if !hasHeaderKey(a.headers, "Content-Type") {
		t.Fatal("enabled Content-Type not detected")
	}
	before := apiCurlCommand(a)
	if !strings.Contains(before, "X-Skip-Me") {
		t.Fatal("before toggle cURL missing header")
	}
	d.dispatch(act("api-htoggle", "", 0))
	if !a.headers[0].disabled {
		t.Fatal("api-htoggle did not disable header 0")
	}
	d.dispatch(act("api-htoggle", "", 1))
	if !a.headers[1].disabled {
		t.Fatal("api-htoggle did not disable header 1")
	}
	if hasHeaderKey(a.headers, "X-Skip-Me") || hasHeaderKey(a.headers, "Content-Type") {
		t.Fatal("hasHeaderKey did not ignore disabled headers")
	}
	cmd := apiCurlCommand(a)
	if strings.Contains(cmd, "X-Skip-Me") || strings.Contains(cmd, "should-not-go") {
		t.Fatalf("disabled header leaked into cURL: %s", cmd)
	}
	req := a.snapshotAPIRequest().request()
	frozen, err := apicfg.FreezeRequest(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range frozen.Headers {
		if h.Key == "X-Skip-Me" || h.Key == "Content-Type" && h.Value == "text/plain" {
			t.Fatalf("disabled header reached frozen request: %+v", frozen.Headers)
		}
	}
	// Disabled Content-Type lets the JSON body's default Content-Type apply.
	foundDefault := false
	for _, h := range frozen.Headers {
		if h.Key == "Content-Type" && h.Value == "application/json" {
			foundDefault = true
		}
	}
	if !foundDefault {
		t.Fatalf("default Content-Type did not take effect after disabling handwritten one: %+v", frozen.Headers)
	}
}
