package main

import (
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestOracleProtocolAndTestOutcome(t *testing.T) {
	d, c := connGeoTarget(t, 96)
	d.conn = c
	c.tlsMode = core.TLSPrefer
	connSelectDriver(c, "Oracle")
	d.connRebuildForDriverChange()
	d.connSetPortText(c.port)
	b, _, ok := newIconBitmap(0, d.modal.width)
	if !ok {
		t.Fatal("bitmap")
	}
	defer b.release()
	d.paintModal(b.dc)
	segments := d.modal.connSegRects["tls"]
	if len(segments) != 4 || segments[0].Top < d.modal.connBodyRect.Top || segments[0].Bottom > d.modal.connBodyRect.Bottom {
		t.Fatal("protocol must be visible without scrolling")
	}
	click := func() {
		r := segments[0]
		if !d.connModalClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2) {
			t.Fatal("protocol click")
		}
	}
	c.envProd, c.tlsMode = true, core.TLSVerifyFull
	click()
	if c.tlsMode != core.TLSVerifyFull {
		t.Fatal("production TLS weakened")
	}
	c.envProd, c.tlsMode, c.tested = false, core.TLSPrefer, "EOF"
	click()
	if c.tlsMode != core.TLSDisable || c.tested != "" {
		t.Fatal("TCP not selected or stale test result")
	}
	rec, _, err := c.connectionInput()
	if err != nil || rec.Target().TLSMode != core.TLSDisable || rec.Port != 1521 {
		t.Fatalf("TCP target: %v", err)
	}
	for _, ro := range []bool{true, false} {
		c.testID, c.readOnly = "oracle-test", ro
		d.onLiveConnectionTest(core.Event{ID: "oracle-test", State: string(core.TestSucceeded), Payload: &core.TestOutcome{Info: &core.ServerInfo{Permission: core.PermissionReadWrite}}})
		if strings.HasPrefix(c.tested, "连接成功") == ro {
			t.Fatalf("readOnly=%t result=%s", ro, c.tested)
		}
	}
}
