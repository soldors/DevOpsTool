package main

// ct_shot_windows_test.go · 新建表设计器截图（显式开关：CT_DESIGNER_SHOT=<目录>）。

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core/sqlident"
)

func TestCTDesignerShot(t *testing.T) {
	out := os.Getenv("CT_DESIGNER_SHOT")
	if out == "" {
		t.Skip("CT_DESIGNER_SHOT 未设置")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		dark    bool
		dpi     int32
		width   int32
		height  int32
		tab     int
		preview bool
		filter  string
		extra   func(*ctDraft)
	}{
		{name: "light-fields", dpi: 96, width: 1180, height: 760, preview: true, extra: ctShotSample},
		{name: "dark-fields", dark: true, dpi: 96, width: 1180, height: 760, preview: true, extra: ctShotSample},
		{name: "light-144", dpi: 144, width: 1180, height: 760, preview: true, extra: ctShotSample},
		{name: "light-192", dpi: 192, width: 1180, height: 760, preview: true, extra: ctShotSample},
		{name: "narrow-1024", dpi: 96, width: 980, height: 620, preview: false, extra: ctShotSample},
		{name: "filtered", dpi: 96, width: 1180, height: 760, filter: "user", preview: true, extra: ctShotSample},
		{name: "indexes", dpi: 96, width: 1180, height: 760, tab: ctTabIndexes, preview: true, extra: ctShotSample},
		{name: "triggers", dpi: 96, width: 1180, height: 760, tab: ctTabTriggers, preview: true, extra: ctShotSample},
	}
	for _, tc := range cases {
		d := &nativeWindow{dpi: tc.dpi, app: newAppState()}
		d.app.theme = newThemeAccent(tc.dark, AccentIndigo)
		d.painter = newNativePainter(tc.dpi, d.app.theme)
		d.app.module = moduleSQL
		draft := ctNewDraft(&ctTarget{AssetID: "ms1", AssetName: "SQL Server_1sjz", Database: "IcsHis6",
			Schema: "dbo", Dialect: sqlident.MSSQL, Driver: "SQL Server", ReadOnly: false})
		if tc.extra != nil {
			tc.extra(draft)
		}
		draft.ActiveTab = tc.tab
		draft.PreviewOpen = tc.preview
		draft.Filter = tc.filter
		s := &session{id: 1, name: "新建表", view: defaultView(), ct: draft}
		w, h := d.px(tc.width), d.px(tc.height)
		buf := popupBackBuffer(0, w, h)
		if buf == nil {
			d.painter.release()
			t.Skip("no memory DIB")
		}
		d.hits.reset()
		d.ctPaintPage(buf.mem, s, box(0, 0, w, h))
		pixels := popupPixels(buf)
		img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
		bg := color.RGBA{R: 0xEC, G: 0xEF, B: 0xF4, A: 0xFF}
		if tc.dark {
			bg = color.RGBA{R: 0x0E, G: 0x12, B: 0x18, A: 0xFF}
		}
		for y := 0; y < int(h); y++ {
			for x := 0; x < int(w); x++ {
				v := pixels[y*int(w)+x]
				a := int(v >> 24)
				// 设计页大量使用 GDI 绘制：32bpp DIB 的 alpha 字节为 0，
				// 语义上是"不透明"，不能按 0 透明合成。
				if a == 0 {
					a = 255
				}
				r := int(v>>16&0xFF) + int(bg.R)*(255-a)/255
				g := int(v>>8&0xFF) + int(bg.G)*(255-a)/255
				b := int(v&0xFF) + int(bg.B)*(255-a)/255
				img.Set(x, y, color.RGBA{R: uint8(min(255, r)), G: uint8(min(255, g)), B: uint8(min(255, b)), A: 0xFF})
			}
		}
		releasePopupBuffer(0)
		d.painter.release()
		f, err := os.Create(filepath.Join(out, tc.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
		t.Logf("wrote %s (%dx%d)", tc.name, w, h)
	}
}

// ctShotSample 填充一组有代表性的字段/索引/外键/触发器。
func ctShotSample(d *ctDraft) {
	d.TableName = "biz_visit_info"
	d.Comment = "业务访问记录"
	d.Fields = []ctField{
		{Name: "id", Type: "BIGINT", Identity: true, PKOrder: 1, Comment: "主键"},
		{Name: "user_name", Type: "NVARCHAR", Length: "64", Comment: "登录名"},
		{Name: "visit_at", Type: "DATETIME2", Length: "0", Default: "SYSUTCDATETIME()", Comment: "访问时间"},
		{Name: "amount", Type: "DECIMAL", Length: "18", Scale: "2", Default: "0", Comment: "金额"},
		{Name: "remark", Type: "NVARCHAR", Length: "500", Nullable: true, Comment: "备注"},
	}
	d.Indexes = []ctIndex{{Name: "ix_visit_user", Columns: []string{"user_name"}},
		{Name: "ux_visit_at_user", Unique: true, Columns: []string{"visit_at", "user_name"}}}
	d.FKs = []ctForeignKey{{Name: "fk_visit_user", Columns: []string{"user_name"}, RefTable: "sys_user",
		RefColumns: []string{"name"}, OnDelete: "CASCADE"}}
	d.Triggers = []ctTrigger{{Name: "trg_visit_audit", Timing: "AFTER", Events: []string{"INSERT", "UPDATE"},
		Body: "-- 记录审计\nINSERT INTO audit_log(op, at) VALUES ('visit', SYSUTCDATETIME());"}}
	ctMarkBaseline(d)
	d.Fields[4].Comment = "备注（已修改）"
}
