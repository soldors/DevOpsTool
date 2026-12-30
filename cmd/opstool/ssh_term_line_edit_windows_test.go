package main

import "testing"

func TestSSHTermLiveLineEditReplaysInOrder(t *testing.T) {
	for _, tc := range []struct {
		name   string
		chunks []string
		want   string
		col    int
	}{
		{"bash backspace", []string{"probe> abc\b\x1b[K"}, "probe> ab", 9},
		{"split delete count", []string{"probe> aXYz\b\b\b\x1b[", "2", "P"}, "probe> az", 8},
		{"history recall redraw", []string{"probe> recall\r\x1b[7C\x1b[K"}, "probe>", 7},
		{"overwrite at home and restore", []string{"abc\x1b7\rZ\x1b8!"}, "Zbc!", 4},
		{"erase wide character", []string{"probe> a中\b\b\x1b[K"}, "probe> a", 8},
		{"move at right margin", []string{"01234567890123456789\x1b[2DX"}, "01234567890123456X89", 18},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, sess := gridWindow(t)
			t.Cleanup(func() { p17ReleaseWindowGDI(d) })
			for _, chunk := range tc.chunks {
				d.onLiveSSHOutput(sess.id, sess.gen, []byte(chunk))
			}
			if got := sess.grid.rowText(0); got != tc.want || sess.grid.curCol != tc.col {
				t.Fatalf("terminal row = %q at column %d, want %q at column %d", got, sess.grid.curCol, tc.want, tc.col)
			}
		})
	}
}

func TestSSHTermCursorPaintsOnlyVerticalStroke(t *testing.T) {
	for _, dpi := range []int32{96, 120} {
		d, sess := gridWindow(t)
		d.dpi = dpi
		d.app.settings.SSHCursorStyle = "bar"
		t.Cleanup(func() { p17ReleaseWindowGDI(d) })
		if !d.sshTermFocusViewport(sess) {
			t.Fatal("terminal never received focus")
		}
		const width = 240
		surface, pixels, ok := newIconBitmap(0, width)
		if !ok {
			t.Fatal("cannot allocate terminal bitmap")
		}
		defer surface.release()
		paint := func(on bool) {
			d.app.ssh.cursorOn = on
			d.painter.fillRect(surface.dc, box(0, 0, width, width), d.ws().Surface)
			d.paintTermGridArea(surface.dc, sess, 10, 10, 16, 8, 20, 6, d.painter.col(), d.painter.code,
				sshTermThemeFor(d.preferences().SSHBackground, d.app.theme.dark))
		}
		paint(false)
		off := append([]uint32(nil), pixels...)
		paint(true)
		for x := 0; x < width; x++ {
			i := 16*width + x
			want := x >= 10 && x < 10+int(d.px(2))
			if (pixels[i] != off[i]) != want {
				t.Fatalf("DPI %d: cursor altered wrong pixel at x=%d", dpi, x)
			}
		}
	}
}
