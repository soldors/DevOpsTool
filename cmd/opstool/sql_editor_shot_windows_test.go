package main

// SQL 编辑器截图：真实窗口 + 真实 Scintilla 缓冲区 + GDI 绘制，PrintWindow 抓取。
// GLM_EDITOR_SHOT=目录 时启用；浅色/深色、常规/窄窗各一张。

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

const editorShotSQL = `-- 订单汇总（脱敏示例）
WITH recent AS (
  SELECT order_id, customer_id, amount, created_at
  FROM sales.orders
  WHERE created_at >= now() - interval '7 days'
)
SELECT c.名称, COUNT(*) AS 订单数, SUM(r.amount) AS 金额
FROM recent r
JOIN sales.customers c ON c.id = r.customer_id
WHERE r.amount > 0
GROUP BY c.名称
ORDER BY 金额 DESC
LIMIT 50;`

func TestSQLEditorShot(t *testing.T) {
	out := os.Getenv("GLM_EDITOR_SHOT")
	if out == "" {
		t.Skip("GLM_EDITOR_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cases := []struct {
		name  string
		dark  bool
		width int32
		high  bool
	}{
		{"light-1440", false, 1440, false},
		{"dark-1440", true, 1440, false},
		{"light-760", false, 760, false},
		{"light-1440-150dpi", false, 1440, true},
	}
	for _, tc := range cases {
		d, _, pane := completionTestWindow(t)
		d.app.theme = newTheme(tc.dark)
		d.painter = newNativePainter(d.dpi, d.app.theme)
		if tc.high {
			d.dpi = 144
			d.painter = newNativePainter(144, d.app.theme)
		}
		pane.SetText(editorShotSQL)
		pane.SetCaret(paneLenLine(pane, 9))
		startLine := paneLenLine(pane, 6)
		pane.SetSelection(startLine, startLine+12)
		d.sqlFindOpen()
		d.find.query = "amount"
		d.drainPending()
		wapi.ShowWindow(d.hwnd, 1)
		wapi.SetWindowPos(d.hwnd, 0, 20, 20, d.px(tc.width), d.px(560), 0x0004|0x0010)
		d.invalidate()
		wapi.UpdateWindow(d.hwnd)
		time.Sleep(150 * time.Millisecond)
		img := captureWindow(t, d.hwnd)
		f, err := os.Create(filepath.Join(out, tc.name+".png"))
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("encode: %v", err)
		}
		f.Close()
		t.Logf("saved %s (%dx%d)", tc.name, img.Bounds().Dx(), img.Bounds().Dy())
	}
}

// paneLenLine 返回第 line 行（0 基）行首的字符偏移。
func paneLenLine(pane interface{ GetText() string }, line int) int {
	text := pane.GetText()
	offset, current := 0, 0
	for offset < len(text) {
		if current == line {
			return offset
		}
		if text[offset] == '\n' {
			current++
		}
		offset++
	}
	return offset
}

// captureWindow 用 PrintWindow 把窗口客户区渲染到内存 DIB 并转成 RGBA。
func captureWindow(t *testing.T, hwnd uintptr) *image.RGBA {
	t.Helper()
	var rect wapi.RECT
	if !wapi.GetClientRect(hwnd, &rect) {
		t.Fatal("GetClientRect failed")
	}
	w, h := int(rect.Right), int(rect.Bottom)
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		t.Skip("no screen dc")
	}
	defer releaseDC.Call(0, screen)
	mem, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(screen)
	if mem == 0 {
		t.Fatal("CreateCompatibleDC failed")
	}
	defer gdi32.NewProc("DeleteDC").Call(mem)
	bitmap, _, _ := createCompatibleBitmap.Call(screen, uintptr(w), uintptr(h))
	if bitmap == 0 {
		t.Fatal("CreateCompatibleBitmap failed")
	}
	defer gdi32.NewProc("DeleteObject").Call(bitmap)
	gdi32.NewProc("SelectObject").Call(mem, bitmap)
	// 抓取窗口在屏幕上的实际像素（PrintWindow 对自绘窗口不可靠）。
	var win wapi.RECT
	wapi.GetWindowRect(hwnd, &win)
	bitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen, uintptr(win.Left), uintptr(win.Top), 0x00CC0020)
	bmi := make([]byte, 40)
	binary.LittleEndian.PutUint32(bmi[0:], 40)
	binary.LittleEndian.PutUint32(bmi[4:], uint32(w))
	binary.LittleEndian.PutUint32(bmi[8:], uint32(int32(-h)))
	binary.LittleEndian.PutUint16(bmi[12:], 1)
	binary.LittleEndian.PutUint16(bmi[14:], 32)
	pixels := make([]byte, w*h*4)
	getDIBits := gdi32.NewProc("GetDIBits")
	if ok, _, _ := getDIBits.Call(mem, bitmap, 0, uintptr(h), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&bmi[0])), 0); ok == 0 {
		t.Fatal("GetDIBits failed")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			img.Set(x, y, color.RGBA{R: pixels[i+2], G: pixels[i+1], B: pixels[i], A: 0xFF})
		}
	}
	return img
}
