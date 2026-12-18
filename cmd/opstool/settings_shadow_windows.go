package main

// settings_shadow_windows.go · 设置卡片的 3-Pass Box Blur 双层阴影。
//
// 阴影只依赖卡片尺寸、DPI、主题；页签/悬停重绘直接复用缓存 overlay。
// 缓存只保留卡片及边缘的单通道阴影，255 标记由卡片覆盖的区域。

import (
	"sync"

	"github.com/twgh/xcgui/wapi"
)

type settingsShadowKey struct {
	w, h, left, top, right, bottom int32
	radius, dpi                    int32
	dark                           bool
}

var (
	settingsShadowMu             sync.Mutex
	settingsShadowLastKey        settingsShadowKey
	settingsShadowLastPixels     []uint8
	settingsShadowPreviousKey    settingsShadowKey
	settingsShadowPreviousPixels []uint8
	settingsShadowBuilds         int
)

func settingsScale(v, dpi int32) int32 {
	if dpi <= 0 {
		dpi = 96
	}
	return (v*dpi + 48) / 96
}

// settingsShadowOverlay 返回局部阴影强度。最近两种尺寸共享不超过 4 MiB 的缓存。
func settingsShadowOverlay(card wapi.RECT, w, h, radius, dpi int32, dark bool) []uint8 {
	key := settingsShadowKey{w: w, h: h, left: card.Left, top: card.Top, right: card.Right,
		bottom: card.Bottom, radius: radius, dpi: dpi, dark: dark}
	settingsShadowMu.Lock()
	defer settingsShadowMu.Unlock()
	if settingsShadowLastPixels != nil && settingsShadowLastKey == key {
		return settingsShadowLastPixels
	}

	if settingsShadowPreviousPixels != nil && settingsShadowPreviousKey == key {
		settingsShadowLastKey, settingsShadowPreviousKey = settingsShadowPreviousKey, settingsShadowLastKey
		settingsShadowLastPixels, settingsShadowPreviousPixels = settingsShadowPreviousPixels, settingsShadowLastPixels
		return settingsShadowLastPixels
	}
	shadow, sw, sh, pad := settingsShadowBitmap(card.Right-card.Left, card.Bottom-card.Top, radius, dpi, dark)
	pixels := shadow
	if w != sw || h != sh || card.Left != pad || card.Top != pad {
		pixels = make([]uint8, int(w*h))
	}
	for y := int32(0); y < h; y++ {
		for x := int32(0); x < w; x++ {
			if insideRoundRect(card, x, y, radius) {
				pixels[y*w+x] = 255
				continue
			}
			sa := 0
			sx, sy := x-(card.Left-pad), y-(card.Top-pad)
			if sx >= 0 && sx < sw && sy >= 0 && sy < sh {
				sa = int(shadow[sy*sw+sx])
			}
			pixels[y*w+x] = uint8(sa)
		}
	}
	if len(pixels) <= 2<<20 {
		settingsShadowPreviousKey, settingsShadowPreviousPixels = settingsShadowLastKey, settingsShadowLastPixels
		settingsShadowLastKey, settingsShadowLastPixels = key, pixels
	}
	settingsShadowBuilds++
	return pixels
}

// settingsShadowBitmap 生成卡片外扩阴影 alpha。返回缓冲四边留足 blur+offset，
// 因此最外圈 1px 严格为 0，不会在窗口边缘硬切。
func settingsShadowBitmap(cardW, cardH, radius, dpi int32, dark bool) ([]uint8, int32, int32, int32) {
	nearBlur := max32(1, settingsScale(6, dpi))
	farBlur := max32(1, settingsScale(24, dpi))
	nearOff := settingsScale(2, dpi)
	farOff := settingsScale(10, dpi)
	pad := shadowPadding(dpi) // 3 轮 box blur 的支持半径为 3*farBlur
	sw, sh := cardW+pad*2, cardH+pad*2
	mask := make([]uint8, int(sw*sh))
	card := wapi.RECT{Left: pad, Top: pad, Right: pad + cardW, Bottom: pad + cardH}
	radius = sdfCornerRadius(card, radius)
	for y := card.Top; y < card.Bottom; y++ {
		for x := card.Left; x < card.Right; x++ {
			mask[y*sw+x] = sdfCoverage(sdfRoundedRectDistance(card, float64(x)+0.5, float64(y)+0.5, radius))
		}
	}
	near := boxBlur3Alpha(mask, sw, sh, int(nearBlur))
	far := boxBlur3Alpha(mask, sw, sh, int(farBlur))
	peakNear, peakFar := 15, 38 // 6% / 15%
	if dark {
		peakNear, peakFar = 46, 102 // 18% / 40%
	}
	out := mask // 模糊结束后复用原始掩码。
	for y := int32(0); y < sh; y++ {
		ny, fy := y-nearOff, y-farOff
		for x := int32(0); x < sw; x++ {
			na, fa := 0, 0
			if ny >= 0 && ny < sh {
				na = int(near[ny*sw+x]) * peakNear / 255
			}
			if fy >= 0 && fy < sh {
				fa = int(far[fy*sw+x]) * peakFar / 255
			}
			out[y*sw+x] = uint8(na + fa*(255-na)/255)
		}
	}
	return out, sw, sh, pad
}

// boxBlur3Alpha 做 3 轮可分离一维滑动窗口模糊；输入不被修改。
func boxBlur3Alpha(src []uint8, w, h int32, radius int) []uint8 {
	if radius < 1 {
		radius = 1
	}
	cur := src
	tmp := make([]uint8, len(src))
	dst := make([]uint8, len(src))
	for pass := 0; pass < 3; pass++ {
		boxBlurH(cur, tmp, w, h, radius)
		boxBlurV(tmp, dst, w, h, radius)
		cur = dst
	}
	return cur
}

func boxBlurH(src, dst []uint8, w, h int32, radius int) {
	div := int32(radius*2 + 1)
	for y := int32(0); y < h; y++ {
		row := int(y * w)
		sum := int32(0)
		for i := -radius; i <= radius; i++ {
			if i >= 0 && i < int(w) {
				sum += int32(src[row+int(i)])
			}
		}
		for x := int32(0); x < w; x++ {
			dst[row+int(x)] = uint8(sum / div)
			if add := x + int32(radius) + 1; add < w {
				sum += int32(src[row+int(add)])
			}
			if rem := x - int32(radius); rem >= 0 {
				sum -= int32(src[row+int(rem)])
			}
		}
	}
}

func boxBlurV(src, dst []uint8, w, h int32, radius int) {
	div := int32(radius*2 + 1)
	for x := int32(0); x < w; x++ {
		sum := int32(0)
		for i := -radius; i <= radius; i++ {
			if i >= 0 && i < int(h) {
				sum += int32(src[int(i)*int(w)+int(x)])
			}
		}
		for y := int32(0); y < h; y++ {
			dst[int(y)*int(w)+int(x)] = uint8(sum / div)
			if add := y + int32(radius) + 1; add < h {
				sum += int32(src[int(add)*int(w)+int(x)])
			}
			if rem := y - int32(radius); rem >= 0 {
				sum -= int32(src[int(rem)*int(w)+int(x)])
			}
		}
	}
}

// shadowPalette 将阴影强度映射为遮罩与阴影合成后的预乘颜色。
func shadowPalette(dark bool) [256]uint32 {
	baseA := 56 // rgba(15,23,42,0.22)
	color := themeSlate900
	if dark {
		baseA = 128 // rgba(0,0,0,0.50)
		color = themeShadow
	}
	red, green, blue := int(color>>16&0xff), int(color>>8&0xff), int(color&0xff)

	var colors [256]uint32
	for sa := range colors {
		alpha := sa + baseA*(255-sa)/255
		colors[sa] = uint32(alpha)<<24 | uint32(red*alpha/255)<<16 | uint32(green*alpha/255)<<8 | uint32(blue*alpha/255)
	}
	return colors
}

func shadowPadding(dpi int32) int32 {
	return max32(1, settingsScale(24, dpi))*3 + settingsScale(10, dpi) + 2
}
