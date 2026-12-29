package win32

var (
	saveDCProc        = gdi.NewProc("SaveDC")
	restoreDCProc     = gdi.NewProc("RestoreDC")
	intersectClipProc = gdi.NewProc("IntersectClipRect")
)

// SaveDC returns an opaque saved-state token for the GDI device context.
func SaveDC(dc uintptr) int {
	if dc == 0 {
		return 0
	}
	n, _, _ := saveDCProc.Call(dc)
	return int(n)
}

func RestoreDC(dc uintptr, saved int) bool {
	if dc == 0 || saved == 0 {
		return false
	}
	ok, _, _ := restoreDCProc.Call(dc, uintptr(saved))
	return ok != 0
}

// IntersectClipRect narrows dc's clipping region to r. It returns false only
// when GDI reports an error (a NULLREGION is still a successful intersection).
func IntersectClipRect(dc uintptr, r Rect) bool {
	if dc == 0 {
		return false
	}
	n, _, _ := intersectClipProc.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	return n != 0
}
