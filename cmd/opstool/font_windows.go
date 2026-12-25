package main

// 原生字体选择与回退（ui-detail-refinement 字体落实）。
//
// GDI 的 CreateFontW 总是返回非零句柄（映射到最接近的物理字体），因此不能以“句柄非零”
// 判断请求字体是否存在。这里在进程启动时用 EnumFontFamiliesExW 枚举已安装字体族，
// 建立可用集合；makeStackFont 只在“实际存在”的族中按栈顺序挑选，并记录请求 vs 实际
// 字体名，供诊断输出（OPS_DEBUG_FONTS=1）。

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

var enumFontFamiliesEx = gdi32.NewProc("EnumFontFamiliesExW")

type enumLogFontEx struct {
	logFont  logFontW
	fullName [64]uint16
	style    [32]uint16
	script   [32]uint16
}

type logFontW struct {
	height, width, escapement, orientation, weight                                              int32
	italic, underline, strikeOut, charSet, outPrecision, clipPrecision, quality, pitchAndFamily byte
	faceName                                                                                    [32]uint16
}

var (
	fontSetOnce sync.Once
	fontSet     map[string]bool // 小写族名
)

// loadInstalledFonts 枚举系统字体族（一次）。
func loadInstalledFonts() map[string]bool {
	fontSetOnce.Do(func() {
		fontSet = map[string]bool{}
		dc, _, _ := procGetDC.Call(0)
		if dc == 0 {
			return
		}
		defer procReleaseDC.Call(0, dc)
		var lf logFontW
		lf.charSet = 1 // DEFAULT_CHARSET，覆盖中英文
		callback := func(logFont *enumLogFontEx, textMetric, fontType, lParam uintptr) uintptr {
			name := strings.ToLower(windows.UTF16ToString(logFont.logFont.faceName[:]))
			if name != "" {
				fontSet[name] = true
			}
			return 1 // 继续枚举
		}
		cb := syscall.NewCallback(callback)
		enumFontFamiliesEx.Call(dc, uintptr(unsafe.Pointer(&lf)), cb, 0, 0)
	})
	return fontSet
}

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
func pickAvailable(stack []string) string {
	if len(stack) == 0 {
		return "Segoe UI"
	}
	installed := loadInstalledFonts()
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

// isCJKRune classifies CJK ideographs and Chinese/full-width punctuation that
// cannot be rendered by the monospaced Latin stacks.  Common typography
// symbols (· — … → ×) deliberately stay on the original monospaced path.
func isCJKRune(r rune) bool {
	return (r >= 0x2E80 && r <= 0x9FFF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE30 && r <= 0xFE4F) ||
		(r >= 0xFF00 && r <= 0xFFEF)
}

// containsCJK does a byte-level ASCII fast scan first: pure ASCII returns
// false without allocating.
func containsCJK(s string) bool {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return false
	}
	for _, r := range s {
		if isCJKRune(r) {
			return true
		}
	}
	return false
}

// forEachCJKRun splits s into consecutive non-CJK / CJK substrings without
// allocating slices.  Returning false from fn stops iteration.
func forEachCJKRun(s string, fn func(seg string, cjk bool) bool) {
	if s == "" || fn == nil {
		return
	}
	first, size := utf8.DecodeRuneInString(s)
	cur := isCJKRune(first)
	start := 0
	for i := size; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		next := isCJKRune(r)
		if next != cur {
			if !fn(s[start:i], cur) {
				return
			}
			start, cur = i, next
		}
		i += n
	}
	fn(s[start:], cur)
}
