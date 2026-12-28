// Package gfx supplies window-independent drawing operations in physical pixels.
package gfx

import "github.com/soldors/winui/internal/win32"

type Rect = win32.Rect
type Point = win32.Point
type Color = win32.Color
type Surface = win32.Surface

// NewDIB creates a top-down, 32-bit offscreen buffer, or nil on failure.
func NewDIB(target uintptr, w, h int32) *Surface { return win32.NewSurface(target, w, h, true) }

// NewCompatible preserves the target's device format for frame presentation.
func NewCompatible(target uintptr, w, h int32) *Surface { return win32.NewSurface(target, w, h, false) }
func Flush()                                            { win32.Flush() }
