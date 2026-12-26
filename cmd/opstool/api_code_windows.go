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
	apiTokXMLAttrName
	apiTokXMLComment
	apiTokXMLCData
	apiTokXMLDecl
	apiTokXMLPunct
	apiTokXMLEntity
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

// apiXMLSpans 对单行 XML 片段做轻量着色：
// 标签名 / 属性名 / 属性值 / 注释 / CDATA / 声明 / 实体 / 尖括号均分色。
// 输出片段按顺序拼接必须严格等于输入行，保证搜索命中区间切分不偏移。
func apiXMLSpans(line string) []apiJSONSpan {
	var out []apiJSONSpan
	add := func(s string, k apiJSONTokenKind) {
		if s != "" {
			out = append(out, apiJSONSpan{text: s, kind: k})
		}
	}
	i := 0
	for i < len(line) {
		if line[i] != '<' {
			j := i + 1
			for j < len(line) && line[j] != '<' {
				if line[j] == '&' {
					if semi := strings.IndexByte(line[j:], ';'); semi > 1 && semi <= 12 {
						j += semi + 1
						continue
					}
				}
				j++
			}
			// 文本段内的实体引用单独着色。
			seg := line[i:j]
			for {
				amp := strings.IndexByte(seg, '&')
				if amp < 0 {
					add(seg, apiJSONPlain)
					break
				}
				semi := strings.IndexByte(seg[amp:], ';')
				if semi < 2 || semi > 12 {
					add(seg, apiJSONPlain)
					break
				}
				add(seg[:amp], apiJSONPlain)
				add(seg[amp:amp+semi+1], apiTokXMLEntity)
				seg = seg[amp+semi+1:]
			}
			i = j
			continue
		}
		switch {
		case strings.HasPrefix(line[i:], "<!--"):
			end := strings.Index(line[i+4:], "-->")
			if end >= 0 {
				end += i + 4 + 3
			} else {
				end = len(line)
			}
			add(line[i:end], apiTokXMLComment)
			i = end
			continue
		case strings.HasPrefix(line[i:], "<![CDATA["):
			end := strings.Index(line[i+9:], "]]>")
			if end >= 0 {
				end += i + 9 + 3
			} else {
				end = len(line)
			}
			add(line[i:end], apiTokXMLCData)
			i = end
			continue
		case strings.HasPrefix(line[i:], "<?"), strings.HasPrefix(line[i:], "<!"):
			end := strings.IndexByte(line[i:], '>')
			if end >= 0 {
				end += i + 1
			} else {
				end = len(line)
			}
			add(line[i:end], apiTokXMLDecl)
			i = end
			continue
		}
		// 起始/结束标签：尖括号与斜杠着弱色，标签名着键色。
		j := i + 1
		if j < len(line) && line[j] == '/' {
			j++
		}
		add(line[i:j], apiTokXMLPunct)
		nameStart := j
		for j < len(line) && !strings.ContainsRune(" \t\r\n/>?", rune(line[j])) {
			j++
		}
		add(line[nameStart:j], apiJSONKey)
		for j < len(line) {
			ws := j
			for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			if j > ws {
				add(line[ws:j], apiJSONPlain)
			}
			if j >= len(line) {
				break
			}
			if line[j] == '/' || line[j] == '>' || line[j] == '?' {
				end := j + 1
				add(line[j:end], apiTokXMLPunct)
				j = end
				break
			}
			attrStart := j
			for j < len(line) && !strings.ContainsRune(" \t\r\n=/>", rune(line[j])) {
				j++
			}
			add(line[attrStart:j], apiTokXMLAttrName)
			if j < len(line) && line[j] == '=' {
				add("=", apiTokXMLPunct)
				j++
				for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
					j++
				}
				q := byte(0)
				if j < len(line) && (line[j] == '"' || line[j] == '\'') {
					q = line[j]
				}
				if q != 0 {
					valStart := j
					j++
					for j < len(line) && line[j] != q {
						j++
					}
					if j < len(line) {
						j++
					}
					add(line[valStart:j], apiJSONString)
				}
			}
		}
		i = j
	}
	return out
}

// apiXMLSpanRows 跨显示行维护注释/CDATA 状态，用于多行 XML 的连续着色。
func apiXMLSpanRows(rows []apiCodeRow) [][]apiJSONSpan {
	out := make([][]apiJSONSpan, len(rows))
	inComment, inCData := false, false
	for idx, row := range rows {
		line := row.text
		if !inComment && !inCData {
			out[idx] = apiXMLSpans(line)
			if end := strings.LastIndex(line, "-->"); strings.LastIndex(line, "<!--") > end {
				inComment = true
			}
			if end := strings.LastIndex(line, "]]>"); strings.LastIndex(line, "<![CDATA[") > end {
				inCData = true
			}
			continue
		}
		marker, kind := "]]>", apiTokXMLCData
		if inComment {
			marker, kind = "-->", apiTokXMLComment
		}
		end := strings.Index(line, marker)
		if end < 0 {
			out[idx] = []apiJSONSpan{{text: line, kind: kind}}
			continue
		}
		end += len(marker)
		var spans []apiJSONSpan
		if end > 0 {
			spans = append(spans, apiJSONSpan{text: line[:end], kind: kind})
		}
		spans = append(spans, apiXMLSpans(line[end:])...)
		out[idx] = spans
		if inComment {
			inComment = false
		} else {
			inCData = false
		}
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
	case apiJSONNumber, apiTokXMLAttrName, apiTokXMLEntity:
		return c.Warning
	case apiJSONLiteral, apiTokXMLDecl:
		return c.Danger
	case apiTokXMLCData:
		return c.Success
	case apiTokXMLComment, apiTokXMLPunct:
		return c.Muted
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
	var rowSpans [][]apiJSONSpan
	if strings.HasPrefix(strings.TrimSpace(text), "<") {
		rowSpans = apiXMLSpanRows(rows)
	}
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
		spans := apiCodeSpans(text, row.text)
		if rowSpans != nil {
			spans = rowSpans[i]
		}
		for _, span := range spans {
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

// formatAPIRequestBody 按体类型美化 JSON/XML；非法正文保留原文并提示。
func (d *nativeWindow) formatAPIRequestBody() bool {
	a := &d.app.api
	kind := normalizeAPIBodyKind(a.bodyType)
	if kind != apiBodyJSON && kind != apiBodyXML {
		d.setToast("仅 JSON/XML 请求体支持格式化")
		return false
	}
	var out string
	var ok bool
	if kind == apiBodyXML {
		out, ok = apiXMLPretty(a.body)
	} else {
		out, ok = apiJSONPretty(a.body)
	}
	if !ok {
		d.validateBody()
		return false
	}
	if out != a.body {
		a.replaceBody(0, len(a.body), out)
	}
	d.setToast("已格式化请求体 " + apiBodyKindLabel(kind))
	d.invalidate()
	return true
}

func (d *nativeWindow) minifyAPIRequestBody() bool {
	a := &d.app.api
	kind := normalizeAPIBodyKind(a.bodyType)
	if kind != apiBodyJSON && kind != apiBodyXML {
		d.setToast("仅 JSON/XML 请求体支持压缩")
		return false
	}
	var out string
	var ok bool
	if kind == apiBodyXML {
		out, ok = apiXMLMinify(a.body)
	} else {
		out, ok = apiJSONMinify(a.body)
	}
	if !ok {
		d.validateBody()
		return false
	}
	a.replaceBody(0, len(a.body), out)
	d.setToast("已压缩请求体 " + apiBodyKindLabel(kind))
	d.invalidate()
	return true
}

// apiResponseContentType 返回响应头中的 Content-Type（大小写不敏感）。
func apiResponseContentType(resp *apiResponse) string {
	if resp == nil {
		return ""
	}
	for _, h := range resp.headers {
		if strings.EqualFold(strings.TrimSpace(h.key), "Content-Type") {
			return h.value
		}
	}
	return ""
}

func (d *nativeWindow) formatAPIResponseJSON() bool { return d.setResponseMode("格式化") }
func (d *nativeWindow) minifyAPIResponseJSON() bool { return d.setResponseMode("压缩") }

// Keep exactly one original regardless of how many view changes are made.
func (d *nativeWindow) setResponseMode(mode string) bool {
	a := &d.app.api
	if a.response != nil && a.response.isBinary {
		return false
	}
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
	xml := isXMLPayload(apiResponseContentType(a.response), raw)
	label := "JSON"
	if xml {
		label = "XML"
	}
	out, ok := raw, true
	switch mode {
	case "树形":
		if a.response.truncate {
			d.setToast("响应已截断，无法构建完整 " + label + " 树")
			return false
		}
		var nodes []apiJSONNode
		var err error
		if xml {
			nodes, err = parseAPIXMLTree(raw)
		} else {
			nodes, err = parseAPIJSONTree(raw)
		}
		if err != nil {
			d.setToast(err.Error())
			return false
		}
		a.response.tree = nodes
		a.respFindOpen = false
		a.respTab = 0
	case "格式化":
		if xml {
			out, ok = apiXMLPretty(raw)
		} else {
			out, ok = apiJSONPretty(raw)
		}
	case "压缩":
		if xml {
			out, ok = apiXMLMinify(raw)
		} else {
			out, ok = apiJSONMinify(raw)
		}
	case "":
	default:
		return false
	}
	if !ok {
		d.setToast("响应不是合法 " + label + "，已保留当前视图")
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
