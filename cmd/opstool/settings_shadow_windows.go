package main

// settings_shadow_windows.go · 设置卡片的 3-Pass Box Blur 双层阴影。
//
// 阴影只依赖卡片尺寸、DPI、主题；页签/悬停重绘直接复用缓存 overlay。
// overlay 是预乘 Alpha 的整窗像素，卡片区域留 0，由不透明卡片覆盖。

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
	settingsShadowMu         sync.Mutex
	settingsShadowLastKey    settingsShadowKey
	settingsShadowLastPixels []uint32
	settingsShadowBuilds     int
)

func settingsScale(v, dpi int32) int32 {
	if dpi <= 0 {
		dpi = 96
	}
	return (v*dpi + 48) / 96
}

// settingsShadowOverlay 返回整窗预乘 PARGB；卡片内部为 0。
func settingsShadowOverlay(card wapi.RECT, w, h, radius, dpi int32, dark bool) []uint32 {
	key := settingsShadowKey{w: w, h: h, left: card.Left, top: card.Top, right: card.Right,
		bottom: card.Bottom, radius: radius, dpi: dpi, dark: dark}
	settingsShadowMu.Lock()
	defer settingsShadowMu.Unlock()
	if settingsShadowLastPixels != nil && settingsShadowLastKey == key {
		return settingsShadowLastPixels
	}

	baseA := 56 // rgba(15,23,42,0.22)
	bgR, bgG, bgB := 15, 23, 42
	shadowR, shadowG, shadowB := 15, 23, 42
	if dark {
		baseA = 128 // rgba(0,0,0,0.50)
		bgR, bgG, bgB = 0, 0, 0
		shadowR, shadowG, shadowB = 0, 0, 0
	}
	shadow, sw, sh, pad := settingsShadowBitmap(card.Right-card.Left, card.Bottom-card.Top, radius, dpi, dark)
	pixels := make([]uint32, int(w*h))
	for y := int32(0); y < h; y++ {
		for x := int32(0); x < w; x++ {
			if insideRoundRect(card, x, y, radius) {
				continue
			}
			sa := 0
			sx, sy := x-(card.Left-pad), y-(card.Top-pad)
			if sx >= 0 && sx < sw && sy >= 0 && sy < sh {
				sa = int(shadow[sy*sw+sx])
			}
			outA := sa + baseA*(255-sa)/255
			if outA <= 0 {
				continue
			}
			// 预乘 RGB：阴影 + 遮罩底色。
			r := shadowR*sa/255 + bgR*baseA*(255-sa)/(255*255)
			g := shadowG*sa/255 + bgG*baseA*(255-sa)/(255*255)
			b := shadowB*sa/255 + bgB*baseA*(255-sa)/(255*255)
			pixels[y*w+x] = uint32(outA)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
		}
	}
	settingsShadowLastKey, settingsShadowLastPixels = key, pixels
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
	pad := farBlur*3 + farOff + 2 // 3 轮 box blur 的支持半径为 3*farBlur
	sw, sh := cardW+pad*2, cardH+pad*2
	mask := make([]uint8, int(sw*sh))
	card := wapi.RECT{Left: pad, Top: pad, Right: pad + cardW, Bottom: pad + cardH}
	for y := int32(0); y < sh; y++ {
		for x := int32(0); x < sw; x++ {
			if insideRoundRect(card, x, y, radius) {
				mask[y*sw+x] = 255
			}
		}
	}
	near := boxBlur3Alpha(mask, sw, sh, int(nearBlur))
	far := boxBlur3Alpha(mask, sw, sh, int(farBlur))
	peakNear, peakFar := 15, 38 // 6% / 15%
	if dark {
		peakNear, peakFar = 46, 102 // 18% / 40%
	}
	out := make([]uint8, int(sw*sh))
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
	cur := append([]uint8(nil), src...)
	for pass := 0; pass < 3; pass++ {
		cur = boxBlurH(cur, w, h, radius)
		cur = boxBlurV(cur, w, h, radius)
	}
	return cur
}

func boxBlurH(src []uint8, w, h int32, radius int) []uint8 {
	dst := make([]uint8, len(src))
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
	return dst
}

func boxBlurV(src []uint8, w, h int32, radius int) []uint8 {
	dst := make([]uint8, len(src))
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
	return dst
}
