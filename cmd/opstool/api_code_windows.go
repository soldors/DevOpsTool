package main

// V41 API 代码视图：JSON 格式化、轻量语法着色、行号/换行与响应工具动作。

import (
	"errors"
	"opstool/internal/core/atomicfile"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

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

// apiCodeRow 是一行可绘制文本及其在原文中的起始字节偏移。
// 换行会把一行切成多个显示行，保留偏移才能把原文命中区间映射回显示位置。
type apiCodeRow struct {
	text  string
	start int
}

// apiCodeRange 是显示行内的一段高亮区间（行内字节偏移），cur 标记当前命中。
type apiCodeRange struct {
	lo, hi int
	cur    bool
}

// apiCodeSeg 是 span 按高亮区间切分后的可绘制片段。
type apiCodeSeg struct {
	text string
	kind apiJSONTokenKind
	hit  bool
	cur  bool
}

// apiCodeRows 按换行拆分文本，并在 wrap 时按可用宽度折行；
// 每个显示行都记录其在原文中的起始字节偏移。
func apiCodeRows(d *nativeWindow, dc uintptr, p nativePainter, r wapi.RECT, text string, wrap bool) []apiCodeRow {
	var idx apiLineIndex
	idx.prepare(d, dc, p, r, text, wrap)
	return idx.window(0, len(idx.starts))
}

// 响应只缓存行起点，文本切片按可见范围创建。折行宽度、字体或正文改变即失效。
type apiLineIndex struct {
	text       string
	starts     []int
	width, dpi int32
	font       uintptr
}

func (idx *apiLineIndex) prepare(d *nativeWindow, dc uintptr, p nativePainter, r wapi.RECT, text string, wrap bool) {
	var width int32
	if wrap && r.Right-r.Left > d.px(60) {
		width = r.Right - r.Left - d.px(46)
	}
	if len(idx.starts) > 0 && idx.text == text && idx.width == width && idx.dpi == d.dpi && idx.font == p.code {
		return
	}
	*idx = apiLineIndex{text: text, width: width, dpi: d.dpi, font: p.code, starts: make([]int, 1, strings.Count(text, "\n")+1)}
	start := 0
	for start < len(text) {
		end := strings.IndexByte(text[start:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += start
		}
		if width > 0 {
			for start < end {
				n := start
				for n < end {
					_, size := utf8.DecodeRuneInString(text[n:end])
					if n > start && textWidth(dc, p.code, text[start:n+size]) > width {
						break
					}
					n += size
				}
				if n < end {
					idx.starts = append(idx.starts, n)
				}
				start = n
			}
		}
		if end == len(text) {
			break
		}
		start = end + 1
		idx.starts = append(idx.starts, start)
	}
}
func (idx *apiLineIndex) window(start, count int) []apiCodeRow {
	end := min(len(idx.starts), start+count)
	rows := make([]apiCodeRow, 0, end-start)
	for i := start; i < end; i++ {
		lo, hi := idx.starts[i], len(idx.text)
		if i+1 < len(idx.starts) {
			hi = idx.starts[i+1]
			if hi > lo && idx.text[hi-1] == '\n' {
				hi--
			}
		}
		rows = append(rows, apiCodeRow{text: idx.text[lo:hi], start: lo})
	}
	return rows
}
func (idx *apiLineIndex) matchRow(a *apiState) int {
	if a.respFindCurrent < 0 || a.respFindCurrent >= len(a.respFindMatches) {
		return -1
	}
	pos := a.respFindMatches[a.respFindCurrent][0]
	return sort.Search(len(idx.starts), func(i int) bool { return idx.starts[i] > pos }) - 1
}

// apiCodeSplitSpan 把一个语法 span 按行内高亮区间切成可绘制片段。
// ranges 需按 lo 升序且互不重叠（findMatchesCase 的输出满足）。
func apiCodeSplitSpan(span apiJSONSpan, spanStart int, ranges []apiCodeRange) []apiCodeSeg {
	if len(ranges) == 0 {
		return []apiCodeSeg{{text: span.text, kind: span.kind}}
	}
	var out []apiCodeSeg
	pos := 0
	for _, rg := range ranges {
		lo, hi := rg.lo-spanStart, rg.hi-spanStart
		if hi <= 0 || lo >= len(span.text) {
			continue
		}
		if lo < 0 {
			lo = 0
		}
		if hi > len(span.text) {
			hi = len(span.text)
		}
		if lo > pos {
			out = append(out, apiCodeSeg{text: span.text[pos:lo], kind: span.kind})
		}
		if hi > lo {
			out = append(out, apiCodeSeg{text: span.text[lo:hi], kind: span.kind, hit: true, cur: rg.cur})
		}
		pos = hi
	}
	if pos < len(span.text) {
		out = append(out, apiCodeSeg{text: span.text[pos:], kind: span.kind})
	}
	return out
}

// apiFindHitColor 返回命中底色：两者都由调色板混合而来，随主题自适应。
func apiFindHitColor(pal wsPalette, current bool) uint32 {
	if current {
		return blendColor(pal.Surface, pal.Accent, 0.42)
	}
	return blendColor(pal.Surface, pal.Accent, 0.18)
}

// drawAPIJSONCodeRows 绘制已切分好的显示行；rowRanges 给出每行的高亮区间（可为 nil）。
func drawAPIJSONCodeRows(d *nativeWindow, dc uintptr, p nativePainter, c colorToken, r wapi.RECT, text string,
	rows []apiCodeRow, scroll, base int, lineNo bool, rowRanges func(start, end int) []apiCodeRange) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	px := d.px
	lineH := px(18)
	if scroll < 0 {
		scroll = 0
	}
	if scroll >= len(rows) {
		scroll = max(0, len(rows)-1)
	}
	pal := d.ws()
	y := r.Top
	numW := int32(0)
	if lineNo {
		numW = px(44)
	}
	for i := scroll; i < len(rows) && y+lineH <= r.Bottom; i++ {
		row := rows[i]
		if lineNo {
			p.textRight(dc, box(r.Left, y, numW-px(8), lineH), p.status, c.Text3, itoa(base+i+1))
		}
		var ranges []apiCodeRange
		if rowRanges != nil {
			ranges = rowRanges(row.start, row.start+len(row.text))
		}
		x := r.Left + numW
		off := 0
		for _, span := range apiCodeSpans(text, row.text) {
			clipped := false
			for _, seg := range apiCodeSplitSpan(span, off, ranges) {
				w := textWidth(dc, p.code, seg.text)
				if x+w > r.Right {
					p.textLeft(dc, box(x, y, max(0, r.Right-x), lineH), p.code, apiJSONColor(c, seg.kind), seg.text)
					clipped = true
					break
				}
				if seg.hit {
					p.fillRect(dc, box(x, y+px(1), w, lineH-px(2)), apiFindHitColor(pal, seg.cur))
				}
				p.textLeft(dc, box(x, y, w+px(2), lineH), p.code, apiJSONColor(c, seg.kind), seg.text)
				x += w
			}
			if clipped {
				break
			}
			off += len(span.text)
		}
		y += lineH
	}
}

// drawAPIJSONCodeBlock 绘制带行号/换行开关的代码块（无命中高亮）。
func drawAPIJSONCodeBlock(d *nativeWindow, dc uintptr, p nativePainter, c colorToken, r wapi.RECT, text string, scroll int, lineNo, wrap bool) {
	drawAPIJSONCodeRows(d, dc, p, c, r, text, apiCodeRows(d, dc, p, r, text, wrap), scroll, 0, lineNo, nil)
}

// formatAPIRequestBody 美化当前请求体；非法 JSON 保留原文并提示。
func (d *nativeWindow) formatAPIRequestBody() bool {
	a := &d.app.api
	out, ok := apiJSONPretty(a.body)
	if !ok {
		d.validateBody()
		return false
	}
	if out != a.body {
		a.replaceBody(0, len(a.body), out)
	}
	d.setToast("已格式化请求体 JSON")
	d.invalidate()
	return true
}

func (d *nativeWindow) minifyAPIRequestBody() bool {
	a := &d.app.api
	out, ok := apiJSONMinify(a.body)
	if !ok {
		d.validateBody()
		return false
	}
	a.replaceBody(0, len(a.body), out)
	d.setToast("已压缩请求体 JSON")
	d.invalidate()
	return true
}

func (d *nativeWindow) formatAPIResponseJSON() bool { return d.setResponseMode("格式化") }
func (d *nativeWindow) minifyAPIResponseJSON() bool { return d.setResponseMode("压缩") }

// Keep exactly one original regardless of how many view changes are made.
func (d *nativeWindow) setResponseMode(mode string) bool {
	a := &d.app.api
	if a.pending || a.response == nil || a.response.body == "" {
		return false
	}
	if a.respMode == mode {
		return true
	}
	raw := a.response.body
	if a.respMode != "" {
		raw = a.respRawBody
	}
	out, ok := raw, true
	switch mode {
	case "树形":
		if a.response.truncate {
			d.setToast("响应已截断，无法构建完整 JSON 树")
			return false
		}
		nodes, err := parseAPIJSONTree(raw)
		if err != nil {
			d.setToast(err.Error())
			return false
		}
		a.response.tree = nodes
		a.respFindOpen = false
		a.respTab = 0
	case "格式化":
		out, ok = apiJSONPretty(raw)
	case "压缩":
		out, ok = apiJSONMinify(raw)
	case "":
	default:
		return false
	}
	if !ok {
		d.setToast("响应不是合法 JSON，已保留当前视图")
		return false
	}
	if mode == "" {
		a.respRawBody = ""
	} else {
		a.respRawBody = raw
	}
	if mode != "树形" {
		a.response.tree = nil
	}
	a.respMode, a.response.body, a.respScroll = mode, out, 0
	a.response.lineIndex = apiLineIndex{}
	d.apiFindRefresh()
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
		if a.response.truncate {
			d.setToast("仅复制了截断预览")
		} else {
			d.setToast("已复制响应正文")
		}
		return true
	}
	d.setToast("无法写入剪贴板，请重试")
	return false
}

// apiWriteBodyAtomic 原子写响应正文（同目录临时文件 + rename）。
func apiWriteBodyAtomic(path, body string) error { return apiPublishText(path, body, true) }
func apiPublishText(path, body string, overwrite bool) error {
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
	return atomicfile.Publish(name, path, overwrite)
}

// 默认禁止将截断预览作为完整正文保存。
func (d *nativeWindow) exportAPIResponseBody(path string) error {
	return d.writeAPIResponse(path, d.app.api.response, false)
}

func (d *nativeWindow) writeAPIResponse(path string, r *apiResponse, preview bool) error {
	if r == nil {
		return os.ErrNotExist
	}
	if r.truncate && !preview {
		return errors.New("正文已截断，只能导出预览")
	}
	if err := apiWriteBodyAtomic(path, r.body); err != nil {
		return err
	}
	if r.truncate {
		d.setToast("已导出截断预览，文件不包含完整响应")
	} else {
		d.setToast("已导出响应正文")
	}
	return nil
}

func (d *nativeWindow) exportAPIResponse() bool {
	// 保存对话框可能处理新消息，固定本次选择的响应。
	r := d.app.api.response
	if r == nil || r.body == "" {
		d.setToast("暂无可导出的响应正文")
		return false
	}
	title, name := "导出响应正文", "response.txt"
	if r.truncate {
		title, name = "仅导出截断预览（非完整响应）", "response-preview.txt"
	} else if apiJSONLooksJSON(r.body) {
		name = "response.json"
	}
	path := d.saveFileDialog(title, name)
	if path == "" {
		return false
	}
	if err := d.writeAPIResponse(path, r, r.truncate); err != nil {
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
