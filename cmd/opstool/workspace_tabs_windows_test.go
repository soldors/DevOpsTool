package main

import (
	"opstool/internal/adapters/tracer"
	"testing"
)

func TestWorkspaceTabAccent(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			func() {
				d := uiGateWindow(dpi, dark)
				defer p17ReleaseWindowGDI(d, d.painter)
				d.app.sessions = mockSessions()
				d.app.api = newAPIState()
				d.app.api.openTabs = []apiRequestTab{{reqID: "a"}, {reqID: "b"}}
				d.app.api.activeTabIndex = 0
				d.app.ssh.sessions = []*sshSession{{id: 1, title: "one", status: sshDisconnected}, {id: 2, title: "two", status: sshDisconnected}}
				d.app.ssh.active = 0
				d.tracerSessionForTest(tracer.EngineMSSQL, nil)
				d.tracerSessionForTest(tracer.EngineOracle, nil)
				d.app.tracer.active = 0
				edge := d.px(1024)
				frame, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					t.Fatal("tab frame allocation")
				}
				defer frame.release()
				work := box(0, 0, edge, d.px(500))
				bar := box(0, 0, edge, d.px(40))
				for _, kind := range []string{"tab", "api-request-tab", "ssh-sess", "tracer-tab"} {
					d.hits.reset()
					d.painter.fillRect(frame.dc, bar, d.ws().Surface2)
					switch kind {
					case "tab":
						d.paintSQLSessionTabs(frame.dc, bar)
					case "api-request-tab":
						r, _, _ := d.apiWorkRows(work)
						d.paintAPIRequestTabs(frame.dc, r)
					case "ssh-sess":
						d.paintSSHMain(frame.dc, work)
					case "tracer-tab":
						d.paintTracerTabs(frame.dc, bar)
					}
					flushIconGDI.Call()
					count := 0
					for _, hit := range d.hits.regions {
						if hit.action.kind != kind {
							continue
						}
						count++
						r := hit.rect
						if r.Bottom != bar.Bottom || r.Bottom-r.Top != d.px(31) {
							t.Fatalf("%s dpi=%d tab bounds %+v", kind, dpi, r)
						}
						x := (r.Left + r.Right) / 2
						for offset := int32(0); offset <= d.px(2)+1; offset++ {
							got := pixels[(r.Top+offset)*edge+x] & 0xffffff
							want := hit.action.n == 0 && offset >= 1 && offset <= d.px(2)
							if (got == d.ws().Accent) != want {
								t.Fatalf("%s dpi=%d dark=%v tab=%d offset=%d color=%06x", kind, dpi, dark, hit.action.n, offset, got)
							}
						}
						for y := r.Bottom - d.px(2); y < r.Bottom; y++ {
							if pixels[y*edge+x]&0xffffff == d.ws().Accent {
								t.Fatalf("%s unexpected underline", kind)
							}
						}
					}
					if count < 2 {
						t.Fatalf("%s missing active or inactive tab", kind)
					}
				}
			}()
		}
	}
}
