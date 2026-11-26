package main

import "testing"

func TestV34PreviewDispatchActions(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)

	if !d.dispatchV34SQL(v34PreviewAction("insp-preview")) {
		t.Fatal("preview action was not handled")
	}
	if d.app.toast != "只读预览已就绪" {
		t.Fatalf("preview toast=%q", d.app.toast)
	}

	if !d.dispatchV34SQL(v34PreviewAction("insp-preview-insert")) {
		t.Fatal("insert action was not handled")
	}
	if d.app.currentSession().text == "" {
		t.Fatal("current tab did not receive preview SQL")
	}
}
