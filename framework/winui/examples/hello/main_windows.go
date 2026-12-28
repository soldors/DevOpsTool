// Command hello renders a small chart into a new PNG using only public APIs.
package main

import (
	"flag"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"runtime"

	"github.com/soldors/winui/gfx"
)

func main() {
	dark := flag.Bool("dark", false, "use dark theme")
	out := flag.String("out", "hello.png", "new PNG file")
	flag.Parse()
	img := render(gfx.NewTheme(*dark, gfx.Indigo))
	f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if err != nil {
		log.Fatal(err)
	}
	err = png.Encode(f, img)
	closeErr := f.Close()
	if err != nil {
		log.Fatal(err)
	}
	if closeErr != nil {
		log.Fatal(closeErr)
	}
}

func render(theme gfx.Theme) *image.RGBA {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const w, h = 320, 128
	frame := gfx.NewDIB(0, w, h)
	if frame == nil {
		panic("cannot create offscreen surface")
	}
	defer frame.Close()
	var brush gfx.Raster
	defer brush.Close()
	pixels := frame.Pixels()
	for i := range pixels {
		pixels[i] = uint32(theme.CardSurface)
	}
	points := []gfx.Point{
		{X: 20, Y: 96}, {X: 76, Y: 62}, {X: 132, Y: 78},
		{X: 188, Y: 36}, {X: 244, Y: 52}, {X: 300, Y: 20},
	}
	for i, p := range points[1:] {
		brush.Line(frame.DC(), points[i], p, theme.Accent, 3)
	}
	brush.Circle(frame.DC(), points[len(points)-1], 6, theme.Success, 0)
	// Layout can measure text without an active WM_PAINT or a borrowed DC.
	fonts := gfx.NewFontSet(96, gfx.QualityStandard)
	defer fonts.Close()
	label := fonts.Font(gfx.FontBodyBold)
	title := "资源趋势"
	width, _ := label.MeasureText(0, title)
	label.DrawText(frame.DC(), gfx.Rect{Left: 40, Top: 10, Right: 40 + width + 2, Bottom: 34}, theme.Text, title, gfx.AlignLeft)
	var icons gfx.IconCache
	defer icons.Close()
	icons.Draw(frame.DC(), gfx.Rect{Left: 16, Top: 14, Right: 32, Bottom: 30}, 1, theme.Accent, func(dc uintptr, box gfx.Rect, ink gfx.Color) {
		brush.Glyph(dc, box, gfx.GlyphArrowUp, ink)
	})
	gfx.Flush()

	// The top-down DIB stores B,G,R in the low three bytes. Its fourth
	// byte isn't an opacity guarantee. Export an explicitly opaque image.
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, p := range pixels {
		img.SetRGBA(i%w, i/w, color.RGBA{R: byte(p >> 16), G: byte(p >> 8), B: byte(p), A: 255})
	}
	return img
}
