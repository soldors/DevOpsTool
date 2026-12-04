package main

// V41 API 代码视图：JSON 格式化、轻量语法着色、行号/换行与响应工具动作。

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

type apiJSONTokenKind int

const (
	apiJSONPlain apiJSONTokenKind = iota
	apiJSONKey
	apiJSONString
	apiJSONNumber
	apiJSONLiteral
)

type apiJSONSpan struct {
	text string
	kind apiJSONTokenKind
}

// apiJSONSpans 对单行文本做轻量 JSON 词法拆分；非法 JSON 也可安全着色。
func apiJSONSpans(line string) []apiJSONSpan {
	var out []apiJSONSpan
	flushPlain := func(s string) {
		if s != "" {
			out = append(out, apiJSONSpan{text: s, kind: apiJSONPlain})
		}
	}
	i := 0
	for i < len(line) {
		ch := line[i]
		if ch == '"' {
			j := i + 1
			for j < len(line) {
				if line[j] == '\\' {
					j += 2
					continue
				}
				if line[j] == '"' {
					j++
					break
				}
				j++
			}
			k := j
			for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
				k++
			}
			kind := apiJSONString
			if k < len(line) && line[k] == ':' {
				kind = apiJSONKey
			}
			out = append(out, apiJSONSpan{text: line[i:j], kind: kind})
			i = j
			continue
		}
		if (ch >= '0' && ch <= '9') || ch == '-' {
			j := i + 1
			for j < len(line) && (line[j] >= '0' && line[j] <= '9' || strings.ContainsRune(".eE+-", rune(line[j]))) {
				j++
			}
			out = append(out, apiJSONSpan{text: line[i:j], kind: apiJSONNumber})
			i = j
			continue
		}
		matched := false
		for _, lit := range []string{"true", "false", "null"} {
			if strings.HasPrefix(line[i:], lit) {
				out = append(out, apiJSONSpan{text: lit, kind: apiJSONLiteral})
				i += len(lit)
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		j := i + 1
		for j < len(line) {
			if line[j] == '"' || (line[j] >= '0' && line[j] <= '9') || line[j] == '-' {
				break
			}
			stop := false
			for _, lit := range []string{"true", "false", "null"} {
				if strings.HasPrefix(line[j:], lit) {
					stop = true
					break
				}
			}
			if stop {
				break
			}
			j++
		}
		flushPlain(line[i:j])
		i = j
	}
	return out
}

// apiXMLSpans 对单行 XML 做轻量着色：标签名/属性值/注释。
func apiXMLSpans(line string) []apiJSONSpan {
	var out []apiJSONSpan
	i := 0
	for i < len(line) {
		if line[i] != '<' {
			j := i + 1
			for j < len(line) && line[j] != '<' {
				j++
			}
			out = append(out, apiJSONSpan{text: line[i:j], kind: apiJSONPlain})
			i = j
			continue
		}
		j := i + 1
		for j < len(line) && line[j] != '>' {
			j++
		}
		if j < len(line) {
			j++
		}
		raw := line[i:j]
		if strings.HasPrefix(raw, "<!--") {
			out = append(out, apiJSONSpan{text: raw, kind: apiJSONPlain})
			i = j
			continue
		}
		// 标签名着键色，引号内属性值着字符串色。
		k := 1
		for k < len(raw) && !strings.ContainsRune(" \t/>", rune(raw[k])) {
			k++
		}
		out = append(out, apiJSONSpan{text: raw[:k], kind: apiJSONKey})
		rest := raw[k:]
		for len(rest) > 0 {
			q := strings.IndexByte(rest, '"')
			if q < 0 {
				out = append(out, apiJSONSpan{text: rest, kind: apiJSONPlain})
				break
			}
			if q > 0 {
				out = append(out, apiJSONSpan{text: rest[:q], kind: apiJSONPlain})
			}
			e := q + 1
			for e < len(rest) && rest[e] != '"' {
				e++
			}
			if e < len(rest) {
				e++
			}
			out = append(out, apiJSONSpan{text: rest[q:e], kind: apiJSONString})
			rest = rest[e:]
		}
		i = j
	}
	return out
}

func apiCodeSpans(text, line string) []apiJSONSpan {
	if strings.HasPrefix(strings.TrimSpace(text), "<") {
		return apiXMLSpans(line)
	}
	return apiJSONSpans(line)
}

func apiJSONColor(c colorToken, kind apiJSONTokenKind) uint32 {
	switch kind {
	case apiJSONKey:
		return c.Accent
	case apiJSONString:
		return c.Success
	case apiJSONNumber:
		return c.Warning
	case apiJSONLiteral:
		return c.Danger
	}
	return c.Text
}

// drawAPIJSONCodeBlock 绘制带行号/换行开关的代码块。
func drawAPIJSONCodeBlock(d *nativeWindow, dc uintptr, p nativePainter, c colorToken, r wapi.RECT, text string, scroll int, lineNo, wrap bool) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	px := d.px
	lineH := px(18)
	lines := splitLines(text)
	if wrap && r.Right-r.Left > px(60) {
		width := r.Right - r.Left - px(46)
		wrapped := make([]string, 0, len(lines))
		for _, line := range lines {
			if textWidth(dc, p.code, line) <= width {
				wrapped = append(wrapped, line)
				continue
			}
			for len(line) > 0 {
				n := 1
				for n < len(line) && textWidth(dc, p.code, line[:n+1]) <= width {
					n++
				}
				wrapped = append(wrapped, line[:n])
				line = line[n:]
			}
		}
		lines = wrapped
	}
	if scroll < 0 {
		scroll = 0
	}
	if scroll >= len(lines) {
		scroll = max(0, len(lines)-1)
	}
	y := r.Top
	numW := int32(0)
	if lineNo {
		numW = px(44)
	}
	for i := scroll; i < len(lines) && y+lineH <= r.Bottom; i++ {
		if lineNo {
			p.textRight(dc, box(r.Left, y, numW-px(8), lineH), p.status, c.Text3, itoa(i+1))
		}
		x := r.Left + numW
		for _, span := range apiCodeSpans(text, lines[i]) {
			w := textWidth(dc, p.code, span.text)
			if x+w > r.Right {
				break
			}
			p.textLeft(dc, box(x, y, w+px(2), lineH), p.code, apiJSONColor(c, span.kind), span.text)
			x += w
		}
		y += lineH
	}
}

// formatAPIRequestBody 美化当前请求体；非法 JSON 保留原文并提示。
func (d *nativeWindow) formatAPIRequestBody() bool {
	a := &d.app.api
	out, ok := apiJSONPretty(a.body)
	if !ok {
		d.setToast("请求体不是合法 JSON，已保留原文")
		return false
	}
	if out != a.body {
		a.body = out
	}
	d.setToast("已格式化请求体 JSON")
	d.invalidate()
	return true
}

func (d *nativeWindow) minifyAPIRequestBody() bool {
	a := &d.app.api
	out, ok := apiJSONMinify(a.body)
	if !ok {
		d.setToast("请求体不是合法 JSON，已保留原文")
		return false
	}
	a.body = out
	d.setToast("已压缩请求体 JSON")
	d.invalidate()
	return true
}

// formatAPIResponseJSON 在原始/美化视图之间切换响应正文。
func (d *nativeWindow) formatAPIResponseJSON() bool {
	a := &d.app.api
	if a.response == nil || a.response.body == "" {
		d.setToast("暂无可格式化的响应正文")
		return false
	}
	if !a.respPretty {
		out, ok := apiJSONPretty(a.response.body)
		if !ok {
			d.setToast("响应不是合法 JSON，已保留原文")
			return false
		}
		a.respRawBody = a.response.body
		a.response.body = out
		a.respPretty = true
		d.setToast("已格式化响应 JSON")
	} else {
		if a.respRawBody != "" {
			a.response.body = a.respRawBody
		} else if out, ok := apiJSONMinify(a.response.body); ok {
			a.response.body = out
		}
		a.respPretty = false
		d.setToast("已恢复原始响应")
	}
	d.invalidate()
	return true
}

func (d *nativeWindow) minifyAPIResponseJSON() bool {
	a := &d.app.api
	if a.response == nil || a.response.body == "" {
		d.setToast("暂无可压缩的响应正文")
		return false
	}
	out, ok := apiJSONMinify(a.response.body)
	if !ok {
		d.setToast("响应不是合法 JSON，已保留原文")
		return false
	}
	a.respRawBody = a.response.body
	a.response.body = out
	a.respPretty = false
	d.setToast("已压缩响应 JSON")
	d.invalidate()
	return true
}

func (d *nativeWindow) copyAPIResponseBody() bool {
	a := &d.app.api
	if a.response == nil || a.response.body == "" {
		d.setToast("暂无可复制的响应正文")
		return false
	}
	if clipboardWriter(d.hwnd, a.response.body) {
		d.setToast("已复制响应正文")
		return true
	}
	d.setToast("无法写入剪贴板，请重试")
	return false
}

// apiWriteBodyAtomic 原子写响应正文（同目录临时文件 + rename）。
func apiWriteBodyAtomic(path, body string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".api-resp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.WriteString(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// exportAPIResponseBody 供 UI 与单测共用；扩展名决定 .json/.txt。
func (d *nativeWindow) exportAPIResponseBody(path string) error {
	a := &d.app.api
	if a.response == nil {
		return os.ErrNotExist
	}
	if err := apiWriteBodyAtomic(path, a.response.body); err != nil {
		return err
	}
	d.setToast("已导出响应正文")
	return nil
}

// exportAPIResponse 通过另存为对话框导出；取消返回 false。
func (d *nativeWindow) exportAPIResponse() bool {
	a := &d.app.api
	if a.response == nil || a.response.body == "" {
		d.setToast("暂无可导出的响应正文")
		return false
	}
	ext := ".txt"
	if apiJSONLooksJSON(a.response.body) {
		ext = ".json"
	}
	path := d.saveFileDialog("导出响应正文", "response"+ext)
	if path == "" {
		return false
	}
	if err := d.exportAPIResponseBody(path); err != nil {
		d.setToast("导出失败：" + err.Error())
		return false
	}
	return true
}

func (d *nativeWindow) formatAPIResponseForTest() bool { return d.formatAPIResponseJSON() }

// apiStatusBadgeKind 返回状态码语义分组，供徽章与测试共用。
func apiStatusBadgeKind(code int) string {
	switch {
	case code >= 200 && code < 300:
		return "2xx"
	case code >= 300 && code < 400:
		return "3xx"
	case code >= 400 && code < 500:
		return "4xx"
	case code >= 500:
		return "5xx"
	}
	return "unknown"
}
