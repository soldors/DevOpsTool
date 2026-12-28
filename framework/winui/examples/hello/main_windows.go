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
	img := render(gfx.DefaultTheme(*dark))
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
	gfx.Flush()

	// The top-down DIB stores B,G,R in the low three bytes. Its fourth
	// byte isn't an opacity guarantee. Export an explicitly opaque image.
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, p := range pixels {
		img.SetRGBA(i%w, i/w, color.RGBA{R: byte(p >> 16), G: byte(p >> 8), B: byte(p), A: 255})
	}
	return img
}
