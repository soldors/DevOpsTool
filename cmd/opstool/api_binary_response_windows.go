package main

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) saveAPIBinaryResponse() bool {
	r := d.app.api.response
	if r == nil || !r.isBinary {
		return false
	}
	if r.truncate || len(r.raw) == 0 {
		d.setToast("文件超出预览上限，请使用“下载到文件”重新获取完整文件")
		return false
	}
	name := strings.TrimSpace(r.suggestedFilename)
	if name == "" {
		name = "response.bin"
	}
	path := d.saveFileDialog("另存为", name)
	if path == "" {
		return false
	}
	if err := apiWriteBodyAtomic(path, string(r.raw)); err != nil {
		d.setToast("保存文件失败：" + err.Error())
		return false
	}
	d.setToast("已保存二进制响应：" + name)
	d.invalidate()
	return true
}

func (d *nativeWindow) paintAPIBinaryResponseCard(dc uintptr, r wapi.RECT, resp *apiResponse) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	if resp == nil {
		return
	}
	w := min(px(460), max(px(280), r.Right-r.Left-px(48)))
	h := min(px(250), max(px(190), r.Bottom-r.Top-px(40)))
	card := box((r.Left+r.Right-w)/2, (r.Top+r.Bottom-h)/2, w, h)
	aaFillRoundRect(dc, p, card, px(10), pal.Surface2)
	aaStrokeRoundRect(dc, p, card, px(10), pal.Border, 1)

	iconR := box(card.Left+px(24), card.Top+px(24), px(44), px(44))
	aaFillRoundRect(dc, p, iconR, px(8), pal.AccentSoft)
	p.textCenter(dc, iconR, p.panelTitle, pal.Accent, "BIN")
	mime := strings.TrimSpace(resp.contentType)
	if mime == "" {
		mime = "application/octet-stream"
	}
	p.textLeft(dc, box(iconR.Right+px(12), card.Top+px(18), card.Right-iconR.Right-px(36), px(24)), p.panelTitle, pal.Text, "二进制响应")
	p.textLeft(dc, box(iconR.Right+px(12), card.Top+px(44), card.Right-iconR.Right-px(36), px(22)), p.status, pal.Text2, mime)

	size := int64(resp.size)
	if size <= 0 {
		size = int64(len(resp.raw))
	}
	meta := formatBytesI(size)
	if name := strings.TrimSpace(resp.suggestedFilename); name != "" {
		meta += " · " + name
	}
	p.textLeft(dc, box(card.Left+px(24), card.Top+px(86), card.Right-card.Left-px(48), px(24)), p.body, pal.Text, meta)

	btn := box(card.Left+px(24), card.Bottom-px(48), px(120), px(30))
	if resp.truncate || len(resp.raw) == 0 {
		p.textLeft(dc, box(card.Left+px(24), card.Bottom-px(70), card.Right-card.Left-px(48), px(40)), p.status, c.Warning,
			"文件超出预览上限，请使用“下载到文件”重新获取完整文件")
	} else {
		aaFillRoundRect(dc, p, btn, px(6), c.Primary)
		p.textCenter(dc, btn, p.bodyStrong, c.PrimaryText, "另存为…")
		d.hits.addFocus(btn, act("api-binary-save", "", 0), "另存为…")
	}
}

var _ wapi.RECT
