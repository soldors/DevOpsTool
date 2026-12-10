package main

// zz_api_toolbar_test.go · 窄窗下超时选择器与 cURL 按钮位置回归。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestAPIToolbarTimeoutSurvivesCurlHidden(t *testing.T) {
	const pad = 34
	measure := func(text string, p int32) int32 { return int32(len([]rune(text)))*7 + pad }
	// 窄面板：cURL 撤回，但超时必须保留。
	narrow := wapi.RECT{Left: 0, Right: 330, Top: 0, Bottom: 200}
	authR := wapi.RECT{Left: 330 - 120, Right: 330, Top: 100, Bottom: 130}
	timeoutR, curlR := apiToolbarRects(narrow, authR, "30 秒", measure)
	if timeoutR.Right <= timeoutR.Left {
		t.Fatalf("窄窗口下超时选择器不应消失: %+v", timeoutR)
	}
	if timeoutR.Left < narrow.Left || timeoutR.Right > authR.Left {
		t.Fatalf("超时选择器越界: %+v", timeoutR)
	}
	if curlR.Right > curlR.Left {
		t.Fatalf("窄窗口下 cURL 应撤回: %+v", curlR)
	}
}

func TestAPIToolbarBothVisibleWhenWide(t *testing.T) {
	measure := func(text string, p int32) int32 { return int32(len([]rune(text)))*7 + p }
	wide := wapi.RECT{Left: 0, Right: 700, Top: 0, Bottom: 200}
	authR := wapi.RECT{Left: 700 - 120, Right: 700, Top: 100, Bottom: 130}
	timeoutR, curlR := apiToolbarRects(wide, authR, "30 秒", measure)
	if timeoutR.Right <= timeoutR.Left || curlR.Right <= curlR.Left {
		t.Fatalf("宽窗口两者都应显示: timeout=%+v curl=%+v", timeoutR, curlR)
	}
	if curlR.Right > timeoutR.Left || timeoutR.Right > authR.Left {
		t.Fatal("超时与 cURL 或认证重叠")
	}
}
