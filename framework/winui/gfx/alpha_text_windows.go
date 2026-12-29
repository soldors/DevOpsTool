package gfx

// textAlphaCoverage converts a white-on-black text pixel to a grayscale
// coverage byte. ClearType may leave colored subpixel fringes; averaging the
// three channels removes that hue before the coverage is alpha-composited.
func textAlphaCoverage(p uint32) uint8 {
	r, g, b := (p>>16)&255, (p>>8)&255, p&255
	return uint8((r + g + b + 1) / 3)
}

// textAlphaBlend composites one coverage-weighted ink pixel over a
// premultiplied AARRGGBB destination pixel. Both source and destination use
// the same premultiplied representation as Raster.Composite.
func textAlphaBlend(dst uint32, ink Color, coverage uint8) uint32 {
	a := uint32(coverage)
	inv := 255 - a
	ir, ig, ib := uint32(ink>>16)&255, uint32(ink>>8)&255, uint32(ink)&255
	sr, sg, sb := (ir*a+127)/255, (ig*a+127)/255, (ib*a+127)/255
	dr, dg, db, da := (dst>>16)&255, (dst>>8)&255, dst&255, dst>>24
	outA := a + (da*inv+127)/255
	outR := sr + (dr*inv+127)/255
	outG := sg + (dg*inv+127)/255
	outB := sb + (db*inv+127)/255
	if outA > 255 {
		outA = 255
	}
	if outR > 255 {
		outR = 255
	}
	if outG > 255 {
		outG = 255
	}
	if outB > 255 {
		outB = 255
	}
	return outA<<24 | outR<<16 | outG<<8 | outB
}

// TextAlpha draws s with the normal font run and ellipsis behavior into a
// scratch black DIB as white glyphs, converts the grayscale result into a
// coverage mask, then alpha-composites ink onto dst with correct premultiplied
// alpha. It is used only while a system backdrop is active: plain GDI text
// clears the DIB alpha byte and makes glyphs disappear on glass. Callers tie
// this to the active backdrop so the solid BackdropNone path is unchanged.
func (r *Raster) TextAlpha(dst *Surface, font Font, rect Rect, ink Color, text string, align Alignment) bool {
	return r.TextAlphaClipped(dst, font, rect, rect, ink, text, align)
}

// TextAlphaClipped keeps layout relative to rect and writes only pixels in clip.
// CPU writes to a DIB are not constrained by the destination DC's clip region.
func (r *Raster) TextAlphaClipped(dst *Surface, font Font, rect, clip Rect, ink Color, text string, align Alignment) bool {
	return r.textMask(dst, font, rect, clip, ink, text, align, false)
}

// TextWrappedAlphaClipped uses the same paragraph font and line breaks as
// Font.DrawWrapped. The viewport clips pixels without reflowing the text.
func (r *Raster) TextWrappedAlphaClipped(dst *Surface, font Font, rect, clip Rect, ink Color, text string) bool {
	return r.textMask(dst, font, rect, clip, ink, text, AlignLeft, true)
}

func (r *Raster) textMask(dst *Surface, font Font, rect, clip Rect, ink Color, text string, align Alignment, wrap bool) bool {
	if dst == nil || font.Primary == 0 || text == "" || rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return false
	}
	left, top := max(rect.Left, clip.Left, 0), max(rect.Top, clip.Top, 0)
	right, bottom := min(rect.Right, clip.Right, dst.Width()), min(rect.Bottom, clip.Bottom, dst.Height())
	if right <= left || bottom <= top {
		return true
	}
	w64, h64 := int64(rect.Right)-int64(rect.Left), int64(rect.Bottom)-int64(rect.Top)
	if w64 <= 0 || h64 <= 0 || w64 > maxMask || h64 > maxMask {
		return false
	}
	w, h := int32(w64), int32(h64)
	if !r.ensure(dst.DC(), w, h) {
		return false
	}
	Flush()
	scratch := r.scratch
	pixels := scratch.Pixels()
	stride := int(scratch.Width())
	for y := 0; y < int(h); y++ {
		clear(pixels[y*stride : y*stride+int(w)])
	}
	box := Rect{Right: w, Bottom: h}
	if wrap {
		font.DrawWrapped(scratch.DC(), box, maskWhite, text)
	} else {
		font.DrawText(scratch.DC(), box, maskWhite, text, align)
	}
	Flush()

	out := dst.Pixels()
	dw, dh := int(dst.Width()), int(dst.Height())
	if len(out) < dw*dh {
		return false
	}
	for gy := top; gy < bottom; gy++ {
		y := int(gy - rect.Top)
		for gx := left; gx < right; gx++ {
			x := int(gx - rect.Left)
			coverage := textAlphaCoverage(pixels[y*stride+x])
			if coverage == 0 {
				continue
			}
			i := int(gy)*dw + int(gx)
			out[i] = textAlphaBlend(out[i], ink, coverage)
		}
	}
	return true
}
