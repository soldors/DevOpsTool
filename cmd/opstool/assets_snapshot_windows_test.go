//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func assetsLayoutSamples() []asset {
	return []asset{
		{id: "orders", name: "订单中心", kind: moduleSQL, env: envProd, driver: "PostgreSQL", host: "orders.db.example.org", port: "5432", db: "orders", user: "report_reader", tlsMode: "require", readOnly: true, policy: ReadOnlyForceLocked},
		{id: "catalog", name: "商品目录", kind: moduleSQL, env: envTest, driver: "MySQL", host: "catalog.test.example.org", port: "3306", db: "catalog", user: "developer", tlsMode: "prefer"},
		{id: "finance", name: "财务结算与对账报表", kind: moduleSQL, env: envProd, driver: "SQL Server", host: "finance-replica.db.example.org", port: "1433", db: "finance", user: "analyst", tlsMode: "require", readOnly: true},
		{id: "warehouse", name: "仓储管理", kind: moduleSQL, env: envTest, driver: "Oracle", host: "warehouse.test.example.org", port: "1521", db: "ORCL", user: "warehouse", tlsMode: "disable"},
		{id: "gateway", name: "订单服务", kind: moduleAPI, env: envTest, driver: "API 集合", host: "7 个请求", baseURL: "https://api.example.org", methods: "GET ×4 · POST ×2 · PUT ×1"},
		{id: "worker", name: "应用服务器", kind: moduleSSH, env: envProd, driver: "SSH 私钥", host: "worker.example.org", port: "22", user: "ops"},
	}
}

func checkAssetsLayoutHits(t *testing.T, d *nativeWindow) {
	t.Helper()
	side, main := d.assetsFrame(d.layout.workArea)
	var cards, statuses, creates int
	for _, h := range d.hits.regions {
		kind, id := h.action.kind, h.action.a
		switch kind {
		case "asset-new", "inv-status-pick":
			if !assetsVisualInside(h.rect, side) {
				t.Fatalf("%s hit %+v outside sidebar %+v", kind, h.rect, side)
			}
			if kind == "asset-new" {
				creates++
			} else {
				statuses++
			}
		case "asset-select":
			cards++
			if !assetsVisualInside(h.rect, main) {
				t.Fatalf("card %s %+v outside main %+v", id, h.rect, main)
			}
			for _, action := range []string{"asset-open", "asset-more", "asset-copy"} {
				if _, ok := assetsVisualHit(d, action, id); !ok {
					t.Fatalf("missing %s on card %s", action, id)
				}
			}
		case "asset-open", "asset-more", "asset-copy":
			card, ok := assetsVisualHit(d, "asset-select", id)
			if !ok || !assetsVisualInside(h.rect, card.rect) {
				t.Fatalf("%s hit %+v outside card %s %+v", kind, h.rect, id, card.rect)
			}
		}
	}
	if creates != 1 || statuses != 2 || cards == 0 {
		t.Fatalf("new=%d status filters=%d visible cards=%d", creates, statuses, cards)
	}
}

func TestAssetsLayoutSnapshots(t *testing.T) {
	dir := os.Getenv("OPSTOOL_ASSET_SHOTS")
	if dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, dpi := range []int32{96, 144, 192} {
		for _, theme := range []string{"light", "dark"} {
			for _, width := range []int32{1024, 1440, 1920} {
				t.Run(fmt.Sprintf("%ddpi/%s/%d", dpi, theme, width), func(t *testing.T) {
					runtime.LockOSThread()
					defer runtime.UnlockOSThread()
					d := uiGateWindow(dpi, theme == "dark")
					defer p17ReleaseWindowGDI(d, d.painter)
					d.app.module = moduleAssets
					d.app.assets = assetsLayoutSamples()
					d.live = &liveWorkbench{}
					d.app.assetSelection = "orders"
					d.sharedHealth()["orders"] = explorerHealth{ok: true, identity: d.connectionIdentity("orders")}
					client := box(0, 0, d.px(width), d.px(1100))
					edge := max(client.Right, client.Bottom)
					buf, pixels, ok := newIconBitmap(0, edge)
					if !ok {
						t.Fatalf("allocate %dpx asset DIB", edge)
					}
					defer buf.release()
					d.paintFrame(buf.dc, client, false)
					checkAssetsLayoutHits(t, d)
					if dir != "" && dpi == 144 {
						// The portrait viewport has padding at the end of each square DIB row.
						if client.Right < edge {
							flushIconGDI.Call()
							for y := int32(0); y < client.Bottom; y++ {
								copy(pixels[y*client.Right:(y+1)*client.Right], pixels[y*edge:y*edge+client.Right])
							}
						}
						name := fmt.Sprintf("assets-%s-%d.png", theme, width)
						writeAuditLayoutPNG(t, filepath.Join(dir, name), pixels, client.Right, client.Bottom)
					}
				})
			}
		}
	}
}
