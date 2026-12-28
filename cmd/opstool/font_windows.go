package main

// 字体解析、测量和绘制由 WinUI 提供，应用记录诊断和已有原生句柄的配对。
import (
	"fmt"
	"os"
	"sort"
	"sync"

	"github.com/soldors/winui/gfx"
)

type logFontW struct {
	height, width, escapement, orientation, weight                                              int32
	italic, underline, strikeOut, charSet, outPrecision, clipPrecision, quality, pitchAndFamily byte
	faceName                                                                                    [32]uint16
}

var loadInstalledFonts = sync.OnceValue(gfx.InstalledFamilies)

// requestedActual 记录每个角色的请求字体与实际字体，用于诊断。
type fontResolution struct {
	requested string
	actual    string
}

var fontResolutions = map[string]fontResolution{}
var fontResMu sync.Mutex

func recordFont(role, requested, actual string) {
	fontResMu.Lock()
	fontResolutions[role] = fontResolution{requested, actual}
	fontResMu.Unlock()
}

// pickAvailable 按字体栈挑选第一个实际安装的族；都没有则返回栈末作为兜底。
func pickAvailable(stack []string) string { return gfx.PickFamily(stack) }

// dumpFontResolutions 在 OPS_DEBUG_FONTS=1 时打印请求 vs 实际字体。
func dumpFontResolutions() {
	if os.Getenv("OPS_DEBUG_FONTS") == "" {
		return
	}
	fontResMu.Lock()
	defer fontResMu.Unlock()
	roles := make([]string, 0, len(fontResolutions))
	for r := range fontResolutions {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	fmt.Println("=== FontResolutions (requested -> actual) ===")
	for _, r := range roles {
		fr := fontResolutions[r]
		fmt.Printf("%-12s %-22s -> %s\n", r, fr.requested, fr.actual)
	}
	installed := loadInstalledFonts()
	for _, probe := range []string{"segoe ui", "microsoft yahei ui", "microsoft yahei", "consolas", "courier new"} {
		fmt.Printf("installed[%s]=%v\n", probe, installed[probe])
	}
}

// monoCJKFallbacks maps a registered monospaced HFONT to the UI HFONT that
// shares its size/weight and supplies CJK glyphs.  It only stores existing
// handles owned by the same painter; no additional fonts are created.
var (
	monoFallbackMu  sync.RWMutex
	monoFallbackMap = map[uintptr]uintptr{}
)

func registerMonoFallback(mono, ui uintptr) {
	if mono == 0 || ui == 0 {
		return
	}
	monoFallbackMu.Lock()
	monoFallbackMap[mono] = ui
	monoFallbackMu.Unlock()
}

func unregisterMonoFallback(mono uintptr) {
	if mono == 0 {
		return
	}
	monoFallbackMu.Lock()
	delete(monoFallbackMap, mono)
	monoFallbackMu.Unlock()
}

func monoCJKFallback(font uintptr) uintptr {
	monoFallbackMu.RLock()
	ui := monoFallbackMap[font]
	monoFallbackMu.RUnlock()
	return ui
}

func isCJKRune(r rune) bool     { return gfx.IsCJKRune(r) }
func containsCJK(s string) bool { return gfx.ContainsCJK(s) }

func nativeFont(h uintptr) gfx.Font {
	return gfx.Font{Primary: h, Fallback: monoCJKFallback(h)}
}
