package main

// V41 API 阶段一占位：阶段二在同一文件替换为完整 JSON 代码视图/导出实现。

import "github.com/twgh/xcgui/wapi"

func drawAPIJSONCodeBlock(d *nativeWindow, dc uintptr, p nativePainter, c colorToken, r wapi.RECT, text string, scroll int, lineNo, wrap bool) {
	drawCodeBlockScroll(d, dc, p, c, r, text, scroll)
}

func (d *nativeWindow) formatAPIRequestBody() bool {
	d.setToast("JSON 格式化将在阶段二提供")
	return false
}

func (d *nativeWindow) formatAPIResponseJSON() bool {
	d.setToast("JSON 格式化将在阶段二提供")
	return false
}

func (d *nativeWindow) copyAPIResponseBody() bool {
	d.setToast("复制功能将在阶段二提供")
	return false
}

func (d *nativeWindow) exportAPIResponseBody(string) error {
	return errAPICodeStage2
}

func (d *nativeWindow) exportAPIResponse() bool {
	d.setToast("导出功能将在阶段二提供")
	return false
}

func apiStatusBadgeKind(int) string { return "unknown" }

var errAPICodeStage2 = &apiStage2Error{}

type apiStage2Error struct{}

func (*apiStage2Error) Error() string { return "阶段二功能" }