// Package win32 contains the private Windows ABI used by WinUI.
package win32

// Rect uses physical pixels. Right and Bottom are exclusive.
type Rect struct{ Left, Top, Right, Bottom int32 }
type Point struct{ X, Y int32 }

// Color stores RGB. COLORREF is deliberately a distinct type used only at GDI boundaries.
type Color uint32
type COLORREF uint32

func swapRedBlue(c uint32) uint32  { return (c&255)<<16 | c&0xff00 | c>>16&255 }
func (c Color) ColorRef() COLORREF { return COLORREF(swapRedBlue(uint32(c))) }
func (c COLORREF) RGB() Color      { return Color(swapRedBlue(uint32(c))) }
