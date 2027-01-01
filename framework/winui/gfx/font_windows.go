package gfx

import (
	"maps"
	"strings"
	"sync"

	"github.com/soldors/winui/internal/win32"
)

const (
	Regular         int32 = 400
	Bold            int32 = 700
	QualitySoft     byte  = 4
	QualitySharp    byte  = 5
	QualityStandard byte  = 6
)

func FontQuality(q byte) byte {
	if q == QualitySharp || q == QualitySoft {
		return q
	}
	return QualityStandard
}

// FontSpec describes a 96 DPI size in tenths of a pixel and a logical line
// height in whole pixels. SizeTenths=125 keeps fractional table typography.
type FontSpec struct {
	SizeTenths, LineHeight, Weight int32
}

type FontRole int

const (
	FontEmptyTitle FontRole = iota
	FontModalTitle
	FontNav
	FontNavActive
	FontPanelTitle
	FontBody
	FontBodyBold
	FontSub
	FontGroup
	FontBadge
	FontKeycap
	FontMono
	FontTable
	FontTableMono
	fontRoleCount
)

// RoleSpec 返回语义角色对应的字号 / 行高 / 字重（96 DPI 逻辑像素）。
func RoleSpec(role FontRole) FontSpec {
	switch role {
	case FontTable, FontTableMono:
		return FontSpec{125, 18, Regular}
	case FontEmptyTitle:
		return FontSpec{160, 22, Bold}
	case FontModalTitle:
		return FontSpec{150, 20, Bold}
	case FontNav:
		return FontSpec{130, 18, Regular}
	case FontNavActive:
		return FontSpec{130, 18, Bold}
	case FontPanelTitle:
		return FontSpec{130, 20, Bold}
	case FontBody:
		return FontSpec{130, 20, Regular}
	case FontBodyBold:
		return FontSpec{130, 20, Bold}
	case FontSub:
		return FontSpec{120, 18, Regular}
	case FontGroup:
		return FontSpec{110, 16, Regular}
	case FontBadge:
		return FontSpec{100, 14, Bold}
	case FontKeycap:
		return FontSpec{110, 16, Regular}
	case FontMono:
		return FontSpec{130, 20, Regular}
	}
	return FontSpec{130, 20, Regular}
}

func UIStack() []string   { return []string{"Microsoft YaHei UI", "Microsoft YaHei", "Segoe UI"} }
func MonoStack() []string { return []string{"Cascadia Mono", "Consolas", "Courier New"} }

// Only immutable family names are shared. HFONTs belong to a window.
var families = sync.OnceValue(win32.EnumerateFamilies)

// InstalledFamilies returns a caller-owned copy, keyed by lowercase face name.
func InstalledFamilies() map[string]bool { return maps.Clone(families()) }

// PickFamily chooses the first installed family, preserving stack order.
func PickFamily(stack []string) string {
	if len(stack) == 0 {
		return "Segoe UI"
	}
	installed := families()
	if len(installed) == 0 {
		return stack[0]
	}
	for _, name := range stack {
		if installed[strings.ToLower(name)] {
			return name
		}
	}
	// 特殊兜底：等宽栈找不到 Consolas/Courier New 时尝试常见等宽族。
	for _, name := range stack {
		lower := strings.ToLower(name)
		if strings.Contains(lower, "consol") || strings.Contains(lower, "courier") {
			for _, alt := range []string{"Courier New", "Lucida Console", "Consolas"} {
				if installed[strings.ToLower(alt)] {
					return alt
				}
			}
		}
	}
	return stack[len(stack)-1]
}

// CreateFont returns an owned HFONT or zero for invalid sizes or weights.
// Use ReleaseFont for this handle only, never for a font borrowed from a set.
func CreateFont(face string, spec FontSpec, dpi int32, quality byte) uintptr {
	if spec.Weight != Regular && spec.Weight != Bold || spec.SizeTenths <= 0 || dpi <= 0 {
		return 0
	}
	height := (int64(spec.SizeTenths)*int64(dpi) + 480) / 960
	if height < 1 || height > 1<<31-1 {
		return 0
	}
	return win32.CreateFont(face, int32(height), spec.Weight, FontQuality(quality))
}

func ReleaseFont(handle uintptr)       { win32.DeleteFont(handle) }
func ActualFace(handle uintptr) string { return win32.FontFace(handle) }

type faceKey struct {
	face         string
	size, weight int32
}

// FontSet owns fonts for one window and one DPI/quality pair. Keep it on
// the window thread. Recreate it on DPI or quality changes.
type FontSet struct {
	dpi      int32
	quality  byte
	fonts    map[faceKey]uintptr
	roles    [fontRoleCount]Font
	measures measureCache
}

func NewFontSet(dpi int32, quality byte) *FontSet {
	return &FontSet{dpi: dpi, quality: FontQuality(quality), fonts: make(map[faceKey]uintptr)}
}

// Face returns a borrowed HFONT valid until Close. Line height is a layout
// property and therefore does not require another GDI object.
func (s *FontSet) Face(face string, spec FontSpec) uintptr {
	if s == nil || s.fonts == nil {
		return 0
	}
	key := faceKey{face, spec.SizeTenths, spec.Weight}
	if h := s.fonts[key]; h != 0 {
		return h
	}
	h := CreateFont(face, spec, s.dpi, s.quality)
	if h != 0 {
		s.fonts[key] = h
		s.registerFont(h)
	}
	return h
}

// Font returns a borrowed font pair. Monospaced roles use UI glyphs for CJK.
func (s *FontSet) Font(role FontRole) Font {
	if s == nil || s.fonts == nil || role < 0 || role >= fontRoleCount {
		return Font{}
	}
	if f := s.roles[role]; f.Primary != 0 {
		return f
	}
	spec := RoleSpec(role)
	ui := s.Face(PickFamily(UIStack()), spec)
	if ui == 0 {
		return Font{}
	}
	f := Font{Primary: ui}
	if role == FontMono || role == FontKeycap || role == FontTableMono {
		f = Font{Primary: s.Face(PickFamily(MonoStack()), spec), Fallback: ui}
	}
	s.roles[role] = f
	return f
}

func (s *FontSet) Close() {
	if s == nil {
		return
	}
	s.unregisterFonts()
	for _, h := range s.fonts {
		ReleaseFont(h)
	}
	*s = FontSet{}
}
