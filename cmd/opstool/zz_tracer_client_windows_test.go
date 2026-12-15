package main

import (
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
	"os"
	"testing"
)

func TestTracerDropdownEdge(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := nativeWindow{dpi: dpi}
		p := d.px
		for _, left := range []int32{0, -p(1280)} {
			work := box(left, 0, p(1280), p(720))
			button := box(work.Right-p(112), p(105), p(100), p(28))
			r := fitDropdownMenu(button, p(240), p(640), work, p(8), p(2))
			if r.Right != button.Right || r.Top != button.Bottom+p(2) || r.Bottom > work.Bottom-p(8) {
				t.Fatalf("wrong dropdown %+v", r)
			}
			button.Top, button.Bottom = p(660), p(688)
			r = fitDropdownMenu(button, p(240), p(490), work, p(8), p(2))
			if r.Bottom != button.Top-p(2) || r.Right != button.Right {
				t.Fatalf("above %+v", r)
			}
		}
	}
}

func TestTracerClientFilterFields(t *testing.T) {
	d := tracerTestWindow(t)
	d.hwnd = newFilterHostWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	defer d.closeModal()
	for _, field := range []string{"client", "ip"} {
		d.dispatch(act("tracer-adv-edit-"+field, "", 0))
		m := &d.modal
		if !m.open || m.edit == 0 {
			t.Fatal("missing edit", field)
		}
		r := d.traceLocalRect()
		if r.Left <= m.editRect.Right || blockedRect(r) {
			t.Fatal("button overlap")
		}
		pos := uintptr((r.Left+r.Right)/2) | uintptr((r.Top+r.Bottom)/2)<<16
		wapi.SendMessageW(m.hwnd, 0x201, 1, pos)
		wapi.SendMessageW(m.hwnd, 0x202, 0, pos)
		if !m.open {
			t.Fatal("refresh closed modal")
		}
		if field == "client" {
			name, err := os.Hostname()
			if err != nil || d.modalValue() != name {
				t.Fatal("host not filled")
			}
		} else if len(traceLocalIPs()) > 0 {
			if d.modalValue() == "" || validateTracerIP(d.modalValue()) != "" {
				t.Fatal("address not filled")
			}
		} else if m.inlineErr == "" {
			t.Fatal("missing no address feedback")
		}
		d.closeModal()
	}
	if d.app.tracer.filter.ClientHost != "" || d.app.tracer.filter.ClientIP != "" {
		t.Fatal("refresh auto applied")
	}
	for _, bad := range []string{"example", "10.0.0.999", "10.0.0.1:22"} {
		if d.tracerSetAdvancedField("ip", bad) {
			t.Fatal(bad)
		}
	}
	if !d.tracerSetAdvancedField("ip", "192.0.2.1") {
		t.Fatal("valid ip")
	}
	d.tracerDispatch(act("tracer-advanced-apply", "", 0))
	f := d.app.tracer.filter
	if !f.Match(tracer.TraceEvent{ClientIP: "::ffff:192.0.2.1"}) || f.Match(tracer.TraceEvent{ClientIP: "192.0.2.10"}) || f.Match(tracer.TraceEvent{ClientHost: "remote"}) {
		t.Fatal("IP match")
	}
	f.ClientIP = "2001:db8::1"
	if !f.Match(tracer.TraceEvent{ClientIP: "2001:db8:0::1"}) {
		t.Fatal("IPv6")
	}
}
