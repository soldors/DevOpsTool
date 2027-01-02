package win32

// Read-only system high-contrast query (SPI_GETHIGHCONTRAST + GetSysColor).
// Never calls SPI_SETHIGHCONTRAST, never writes registry keys and never changes
// system color/theme settings. Safe on Win7+ (procs guarded with Find()).

import (
	"unsafe"
)

const (
	spiGetHighContrast uint32 = 0x0042
	hcfHighContrastOn  uint32 = 1

	colorWindow        int32 = 5
	colorWindowText    int32 = 8
	colorHighlight     int32 = 13
	colorHighlightText int32 = 14
	colorBtnFace       int32 = 15
	colorGrayText      int32 = 17
	colorBtnText       int32 = 18
)

type highContrastStructW struct {
	CbSize            uint32
	DwFlags           uint32
	LpszDefaultScheme *uint16
}

// SystemHighContrastInfo is a read-only snapshot of system high-contrast state and
// system colors. Colors are packed as 0xRRGGBB uint32 values (not COLORREF BGR).
// OK is false when SystemParametersInfoW failed or required entry points are absent.
type SystemHighContrastInfo struct {
	Enabled                                bool
	OK                                     bool
	Window, Text, Highlight, HighlightText uint32
	ButtonFace, ButtonText, GrayText       uint32
}

var (
	procSystemParametersInfoW = user.NewProc("SystemParametersInfoW")
	procGetSysColor           = user.NewProc("GetSysColor")
)

func sysColorToRGB(index int32) uint32 {
	c, _, _ := procGetSysColor.Call(uintptr(uint32(index)))
	v := uint32(c)
	r := v & 0xff
	g := (v >> 8) & 0xff
	b := (v >> 16) & 0xff
	return (r << 16) | (g << 8) | b
}

// QuerySystemHighContrast performs a read-only system query. Returns OK=false on
// failure or missing DLL exports so callers can fall back to a safe theme.
func QuerySystemHighContrast() SystemHighContrastInfo {
	if procSystemParametersInfoW.Find() != nil || procGetSysColor.Find() != nil {
		return SystemHighContrastInfo{OK: false}
	}
	hc := highContrastStructW{CbSize: uint32(unsafe.Sizeof(highContrastStructW{}))}
	ok, _, _ := procSystemParametersInfoW.Call(
		uintptr(spiGetHighContrast), uintptr(hc.CbSize),
		uintptr(unsafe.Pointer(&hc)), 0)
	if ok == 0 {
		return SystemHighContrastInfo{OK: false}
	}
	return SystemHighContrastInfo{
		Enabled:       hc.DwFlags&hcfHighContrastOn != 0,
		OK:            true,
		Window:        sysColorToRGB(colorWindow),
		Text:          sysColorToRGB(colorWindowText),
		Highlight:     sysColorToRGB(colorHighlight),
		HighlightText: sysColorToRGB(colorHighlightText),
		ButtonFace:    sysColorToRGB(colorBtnFace),
		ButtonText:    sysColorToRGB(colorBtnText),
		GrayText:      sysColorToRGB(colorGrayText),
	}
}
