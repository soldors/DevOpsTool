package gfx

import (
	"errors"
	"image"
	"image/draw"

	"github.com/soldors/winui/internal/win32"
)

// Image owns a premultiplied top-down 32-bit DIB built from a Go image.
// Call Close to release its GDI surface.
type Image struct {
	surface *Surface
	width   int32
	height  int32
}

// NewImage converts any Go image.Image to premultiplied BGRA DIB pixels.
func NewImage(src image.Image) (*Image, error) {
	if src == nil {
		return nil, errors.New("gfx: nil image")
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("gfx: empty image")
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)
	s := NewDIB(0, int32(w), int32(h))
	if s == nil {
		return nil, errors.New("gfx: cannot allocate image DIB")
	}
	pixels := s.Pixels()
	for i := range pixels {
		o := i * 4
		pixels[i] = uint32(rgba.Pix[o+3])<<24 | uint32(rgba.Pix[o])<<16 | uint32(rgba.Pix[o+1])<<8 | uint32(rgba.Pix[o+2])
	}
	Flush()
	return &Image{surface: s, width: int32(w), height: int32(h)}, nil
}

func (img *Image) Width() int32 {
	if img == nil {
		return 0
	}
	return img.width
}

func (img *Image) Height() int32 {
	if img == nil {
		return 0
	}
	return img.height
}

func (img *Image) Close() {
	if img == nil {
		return
	}
	img.surface.Close()
	img.surface = nil
	img.width, img.height = 0, 0
}

// Draw blends the whole image into dst. The source is premultiplied, so
// AlphaBlend preserves transparency and scales to any destination size.
func (img *Image) Draw(dc uintptr, dst Rect) bool {
	if img == nil || img.surface == nil || img.width <= 0 || img.height <= 0 {
		return false
	}
	return win32.BlendStretch(img.surface, dc, dst, img.width, img.height)
}
