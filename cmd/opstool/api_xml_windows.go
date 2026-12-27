package main

// api_xml_windows.go · 完整 XML/SOAP 支持（纯标准库 encoding/xml，零新增依赖）。
//
// 四个纯函数：isXMLPayload / validateAPIXML / apiXMLPretty / apiXMLMinify，
// 以及 parseAPIXMLTree。所有解析均带深度与节点数保护，防畸形文档 OOM。

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	apiXMLMaxDepth = 128
	apiXMLMaxNodes = 50000
)

type apiXMLKind int

const (
	apiXMLElement apiXMLKind = iota
	apiXMLChars
	apiXMLCData
	apiXMLComment
	apiXMLProcInst
	apiXMLDirective
)

// apiSOAPVersion 识别 SOAP 信封版本（1.1 / 1.2 / 空）。
func apiSOAPVersion(raw string) string {
	roots, err := decodeAPIXML(raw)
	if err != nil {
		return ""
	}
	var root *apiXMLNode
	for _, n := range roots {
		if n.kind == apiXMLElement {
			if root != nil {
				return "" // 多根
			}
			root = n
		}
	}
	if root == nil {
		return ""
	}
	ns := root.name.Space
	if ns == "" {
		prefix := ""
		if i := strings.IndexByte(root.rawName, ':'); i >= 0 {
			prefix = root.rawName[:i]
		}
		want := "xmlns"
		if prefix != "" {
			want = "xmlns:" + prefix
		}
		for _, a := range root.attrs {
			name := a.Name.Local
			if a.Name.Space == "xmlns" {
				name = "xmlns:" + a.Name.Local
			}
			if name == want {
				ns = a.Value
				break
			}
		}
	}
	switch ns {
	case "http://schemas.xmlsoap.org/soap/envelope/":
		return "1.1"
	case "http://www.w3.org/2003/05/soap-envelope":
		return "1.2"
	}
	return ""
}

// apiXMLContentType 按 SOAP 版本给出推荐默认 Content-Type。
func apiXMLContentType(raw string) string {
	switch apiSOAPVersion(raw) {
	case "1.1":
		return "text/xml; charset=utf-8"
	case "1.2":
		return "application/soap+xml; charset=utf-8"
	}
	return "application/xml; charset=utf-8"
}

// apiSOAPTemplate 返回可直接编辑的 SOAP 信封模板。
func apiSOAPTemplate(version string) string {
	if version == "1.1" {
		return `<?xml version="1.0" encoding="UTF-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"
               xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
               xmlns:xsd="http://www.w3.org/2001/XMLSchema">
  <soap:Header/>
  <soap:Body>
    <Request xmlns="http://example.com/soap">
      <Value></Value>
    </Request>
  </soap:Body>
</soap:Envelope>`
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope">
  <soap:Header/>
  <soap:Body>
    <Request xmlns="http://example.com/soap">
      <Value></Value>
    </Request>
  </soap:Body>
</soap:Envelope>`
}

// isXMLPayload 依据 Content-Type 或正文开头判断是否 XML/SOAP。
func isXMLPayload(contentType, body string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "xml") || strings.Contains(ct, "soap") {
		return true
	}
	trimmed := strings.TrimSpace(strings.TrimPrefix(body, "\ufeff"))
	return strings.HasPrefix(trimmed, "<")
}

type apiXMLNode struct {
	kind      apiXMLKind
	raw       string
	rawName   string // 原始标签名（保留 soap: 等前缀，encoding/xml 的 Name 只含 URI）
	attrNames []string
	name      xml.Name
	attrs     []xml.Attr
	text      string
	children  []*apiXMLNode
}

// parseXMLTagNames 从原始起始标签文本中提取标签名与属性名（保留命名空间前缀）。
func parseXMLTagNames(seg string) (string, []string) {
	if !strings.HasPrefix(seg, "<") || strings.HasPrefix(seg, "</") {
		return "", nil
	}
	i := 1
	nameStart := i
	for i < len(seg) && !strings.ContainsRune(" \t\r\n/>", rune(seg[i])) {
		i++
	}
	name := seg[nameStart:i]
	var attrs []string
	for i < len(seg) {
		for i < len(seg) && (seg[i] == ' ' || seg[i] == '\t' || seg[i] == '\r' || seg[i] == '\n') {
			i++
		}
		if i >= len(seg) || seg[i] == '>' || strings.HasPrefix(seg[i:], "/>") {
			break
		}
		start := i
		for i < len(seg) && !strings.ContainsRune(" \t\r\n=/>", rune(seg[i])) {
			i++
		}
		if i > start {
			attrs = append(attrs, seg[start:i])
		}
		q := byte(0)
		for i < len(seg) && seg[i] != '=' && seg[i] != '>' {
			i++
		}
		if i < len(seg) && seg[i] == '=' {
			i++
			for i < len(seg) && (seg[i] == ' ' || seg[i] == '\t') {
				i++
			}
			if i < len(seg) && (seg[i] == '"' || seg[i] == '\'') {
				q = seg[i]
				i++
				for i < len(seg) && seg[i] != q {
					i++
				}
				if i < len(seg) {
					i++
				}
			}
		}
		if q == 0 && i <= start {
			break
		}
	}
	return name, attrs
}

// apiXMLCDataRanges 记录原文中 CDATA 段的字节区间，供解码时还原 CDATA 形态。
func apiXMLCDataRanges(raw string) [][2]int {
	var ranges [][2]int
	for i := 0; i < len(raw); {
		start := strings.Index(raw[i:], "<![CDATA[")
		if start < 0 {
			break
		}
		start += i
		end := strings.Index(raw[start+9:], "]]>")
		if end < 0 {
			break
		}
		end += start + 9 + 3
		ranges = append(ranges, [2]int{start, end})
		i = end
	}
	return ranges
}

func apiXMLInCData(ranges [][2]int, pos int64) bool {
	for _, r := range ranges {
		if pos >= int64(r[0]) && pos < int64(r[1]) {
			return true
		}
	}
	return false
}

// decodeAPIXML 用严格解码器完整消费文档，返回根元素列表与解析节点。
func decodeAPIXML(raw string) ([]*apiXMLNode, error) {
	raw = strings.TrimPrefix(raw, "\ufeff")
	cdata := apiXMLCDataRanges(raw)
	dec := xml.NewDecoder(strings.NewReader(raw))
	dec.Strict = true
	var roots []*apiXMLNode
	var stack []*apiXMLNode
	rootElements, nodes := 0, 0
	var prev int64
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		end := dec.InputOffset()
		seg := ""
		if prev >= 0 && end >= prev && end <= int64(len(raw)) {
			seg = raw[prev:end]
		}
		prev = end
		switch v := tok.(type) {
		case xml.StartElement:
			nodes++
			if len(stack)+1 > apiXMLMaxDepth || nodes > apiXMLMaxNodes {
				return nil, errors.New("XML 超过解析限制（128 层或 5 万节点）")
			}
			rawName, attrNames := parseXMLTagNames(seg)
			node := &apiXMLNode{kind: apiXMLElement, rawName: rawName, attrNames: attrNames, name: v.Name, attrs: append([]xml.Attr(nil), v.Attr...)}
			if len(stack) == 0 {
				rootElements++
				if rootElements > 1 {
					return nil, errors.New("XML 不允许多个顶级根元素")
				}
				roots = append(roots, node)
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, node)
			}
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, errors.New("XML 结束标签多余")
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			kind := apiXMLChars
			if apiXMLInCData(cdata, dec.InputOffset()-int64(len(v))) {
				kind = apiXMLCData
			}
			if len(stack) == 0 {
				if strings.TrimSpace(string(v)) != "" {
					return nil, errors.New("XML 根元素外存在文本")
				}
				continue
			}
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, &apiXMLNode{kind: kind, text: string(v)})
		case xml.Comment:
			node := &apiXMLNode{kind: apiXMLComment, raw: string(v)}
			if len(stack) > 0 {
				stack[len(stack)-1].children = append(stack[len(stack)-1].children, node)
			} else {
				roots = append(roots, node)
			}
		case xml.ProcInst:
			node := &apiXMLNode{kind: apiXMLProcInst, name: xml.Name{Local: v.Target}, raw: string(v.Inst)}
			if len(stack) > 0 {
				stack[len(stack)-1].children = append(stack[len(stack)-1].children, node)
			} else {
				roots = append(roots, node)
			}
		case xml.Directive:
			if len(stack) > 0 {
				stack[len(stack)-1].children = append(stack[len(stack)-1].children,
					&apiXMLNode{kind: apiXMLDirective, raw: string(v)})
			}
		}
	}
	if len(stack) != 0 {
		return nil, errors.New("XML 元素未闭合")
	}
	if rootElements == 0 {
		return nil, errors.New("XML 缺少根元素")
	}
	return roots, nil
}

func xmlSyntaxMessage(err error) (int, string) {
	var se *xml.SyntaxError
	if errors.As(err, &se) {
		line := int(se.Line)
		if line < 1 {
			line = 1
		}
		return line, fmt.Sprintf("XML 错误 · 第 %d 行：%s", line, se.Msg)
	}
	return 0, fmt.Sprintf("XML 错误：%s", err.Error())
}

// validateAPIXML 校验完整 XML 文档；非法时返回行号与中文错误描述。
func validateAPIXML(raw string) (line int, err error) {
	if _, e := decodeAPIXML(raw); e != nil {
		line, msg := xmlSyntaxMessage(e)
		return line, errors.New(msg)
	}
	return 0, nil
}

// escapeXMLText 转义元素文本中的 XML 特殊字符。
func escapeXMLText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// escapeXMLAttr 转义双引号属性值。
func escapeXMLAttr(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '"':
			b.WriteString("&quot;")
		case '\t':
			b.WriteString("&#x9;")
		case '\n':
			b.WriteString("&#xA;")
		case '\r':
			b.WriteString("&#xD;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func xmlTagName(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

func xmlNodeName(n *apiXMLNode) string {
	if n.rawName != "" {
		return n.rawName
	}
	return xmlTagName(n.name)
}

func xmlOpenTag(n *apiXMLNode) string {
	var b strings.Builder
	b.WriteByte('<')
	b.WriteString(xmlNodeName(n))
	for i, a := range n.attrs {
		name := xmlTagName(a.Name)
		if i < len(n.attrNames) && n.attrNames[i] != "" {
			name = n.attrNames[i]
		}
		b.WriteByte(' ')
		b.WriteString(name)
		b.WriteString(`="`)
		b.WriteString(escapeXMLAttr(a.Value))
		b.WriteByte('"')
	}
	return b.String()
}

func xmlNodeText(n *apiXMLNode) (string, bool) {
	var b strings.Builder
	hasText := false
	for _, ch := range n.children {
		if ch.kind == apiXMLChars || ch.kind == apiXMLCData {
			b.WriteString(ch.text)
			hasText = true
		}
	}
	return b.String(), hasText
}

func xmlPathLocalName(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		s = s[i+1:]
	}
	return s
}

func xmlPathText(n *apiXMLNode) string {
	var b strings.Builder
	var walk func(*apiXMLNode)
	walk = func(cur *apiXMLNode) {
		if cur == nil {
			return
		}
		if cur.kind == apiXMLChars || cur.kind == apiXMLCData {
			b.WriteString(cur.text)
			return
		}
		for _, ch := range cur.children {
			walk(ch)
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}

func xmlPathCollect(n *apiXMLNode, name string, out *[]*apiXMLNode) {
	if n == nil || n.kind != apiXMLElement {
		return
	}
	if xmlPathLocalName(n.name.Local) == name {
		*out = append(*out, n)
	}
	for _, ch := range n.children {
		if ch.kind == apiXMLElement {
			xmlPathCollect(ch, name, out)
		}
	}
}

func xmlPathStep(part string) (name string, index int, attr bool, ok bool) {
	part = strings.TrimSpace(part)
	index = -1
	if strings.HasPrefix(part, "@") {
		name = xmlPathLocalName(part[1:])
		return name, -1, true, name != ""
	}
	if i := strings.IndexByte(part, '['); i >= 0 && strings.HasSuffix(part, "]") {
		n, err := strconv.Atoi(strings.TrimSpace(part[i+1 : len(part)-1]))
		if err != nil || n < 0 {
			return "", -1, false, false
		}
		index = n
		part = part[:i]
	}
	name = xmlPathLocalName(part)
	return name, index, false, name != ""
}

// xmlPathLookup 按简化 XML 路径取值（忽略命名空间前缀）。
// 支持 Envelope.Body.Resp.Code、//Code、//Item[0].Name、//Result/@status。
func xmlPathLookup(raw string, expr string) (string, bool) {
	if len(expr) > 1<<20 || strings.IndexByte(expr, 0) >= 0 {
		return "", false // 畸形/超长路径表达式直接拒绝
	}
	roots, err := decodeAPIXML(raw)
	if err != nil {
		return "", false
	}
	var elems []*apiXMLNode
	for _, r := range roots {
		if r.kind == apiXMLElement {
			elems = append(elems, r)
		}
	}
	if len(elems) == 0 {
		return "", false
	}
	path := strings.TrimSpace(expr)
	path = strings.TrimPrefix(path, "$")
	deep := strings.HasPrefix(path, "//")
	path = strings.TrimLeft(path, "/")
	path = strings.ReplaceAll(path, "/", ".")
	parts := strings.Split(path, ".")
	cur := elems
	for i, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}
		name, idx, attr, ok := xmlPathStep(part)
		if !ok {
			return "", false
		}
		if attr {
			for _, n := range cur {
				for _, a := range n.attrs {
					if xmlPathLocalName(a.Name.Local) == name {
						return strings.TrimSpace(a.Value), true
					}
				}
			}
			return "", false
		}
		var next []*apiXMLNode
		if i == 0 && !deep {
			for _, n := range cur {
				if n.name.Local == name {
					next = append(next, n)
				}
			}
		} else if i == 0 && deep {
			for _, n := range cur {
				xmlPathCollect(n, name, &next)
			}
		} else {
			for _, n := range cur {
				for _, ch := range n.children {
					if ch.kind == apiXMLElement && ch.name.Local == name {
						next = append(next, ch)
					}
				}
			}
		}
		if len(next) == 0 {
			return "", false
		}
		if idx >= 0 {
			if idx >= len(next) {
				return "", false
			}
			next = next[idx : idx+1]
		}
		cur = next
	}
	if len(cur) == 0 {
		return "", false
	}
	return xmlPathText(cur[0]), true
}

func xmlHasMarkup(n *apiXMLNode) bool {
	for _, ch := range n.children {
		if ch.kind != apiXMLChars && ch.kind != apiXMLCData {
			return true
		}
	}
	return false
}

func xmlWriteText(b *strings.Builder, ch *apiXMLNode) {
	if ch.kind == apiXMLCData {
		b.WriteString("<![CDATA[")
		b.WriteString(ch.text)
		b.WriteString("]]>")
		return
	}
	b.WriteString(escapeXMLText(ch.text))
}

// encodeAPIXML 按 pretty 开关序列化已校验的 XML 树。
// pretty 时采用 2 空格缩进；短纯文本叶子保持 <tag attr="v">text</tag> 紧凑形态；
// 处理指令、命名空间前缀与属性顺序、注释和 CDATA 全部保留。
func encodeAPIXML(roots []*apiXMLNode, pretty bool) string {
	var b strings.Builder
	indent := func(depth int) {
		if pretty {
			for i := 0; i < depth; i++ {
				b.WriteString("  ")
			}
		}
	}
	newline := func() {
		if pretty {
			b.WriteByte('\n')
		}
	}
	var writeNode func(*apiXMLNode, int)
	writeNode = func(n *apiXMLNode, depth int) {
		switch n.kind {
		case apiXMLProcInst:
			indent(depth)
			b.WriteString("<?")
			b.WriteString(xmlNodeName(n))
			if n.raw != "" {
				b.WriteByte(' ')
				b.WriteString(n.raw)
			}
			b.WriteString("?>")
			newline()
		case apiXMLComment:
			indent(depth)
			b.WriteString("<!--")
			b.WriteString(n.raw)
			b.WriteString("-->")
			newline()
		case apiXMLDirective:
			indent(depth)
			b.WriteString("<![")
			b.WriteString(n.raw)
			b.WriteString("]>")
			newline()
		case apiXMLChars, apiXMLCData:
			// 标签间纯空白缩进一律不保留；元素内文本由父节点统一处理。
			return
		case apiXMLElement:
			indent(depth)
			text, hasText := xmlNodeText(n)
			markup := xmlHasMarkup(n)
			hasCData := false
			for _, ch := range n.children {
				if ch.kind == apiXMLCData {
					hasCData = true
					break
				}
			}
			compact := pretty && !markup && !hasCData && hasText && len(text) <= 80 && !strings.ContainsAny(text, "\r\n")
			if compact {
				b.WriteString(xmlOpenTag(n))
				b.WriteByte('>')
				b.WriteString(escapeXMLText(text))
				b.WriteString("</")
				b.WriteString(xmlNodeName(n))
				b.WriteByte('>')
				newline()
				return
			}
			if !markup && !hasCData && (!hasText || strings.TrimSpace(text) == "") {
				b.WriteString(xmlOpenTag(n))
				b.WriteString("/>")
				newline()
				return
			}
			b.WriteString(xmlOpenTag(n))
			b.WriteByte('>')
			if !markup {
				for _, ch := range n.children {
					xmlWriteText(&b, ch)
				}
				b.WriteString("</")
				b.WriteString(xmlNodeName(n))
				b.WriteByte('>')
				newline()
				return
			}
			newline()
			for _, ch := range n.children {
				if ch.kind == apiXMLChars || ch.kind == apiXMLCData {
					if strings.TrimSpace(ch.text) != "" {
						indent(depth + 1)
						xmlWriteText(&b, ch)
						newline()
					}
					continue
				}
				writeNode(ch, depth+1)
			}
			indent(depth)
			b.WriteString("</")
			b.WriteString(xmlNodeName(n))
			b.WriteByte('>')
			newline()
		}
	}
	for _, root := range roots {
		writeNode(root, 0)
	}
	return strings.TrimRight(b.String(), "\r\n")
}

// apiXMLPretty 校验后以 2 空格缩进美化 XML；非法返回 "", false。
func apiXMLPretty(raw string) (string, bool) {
	roots, err := decodeAPIXML(raw)
	if err != nil {
		return "", false
	}
	return encodeAPIXML(roots, true), true
}

// apiXMLMinify 校验后去除标签间空白缩进与换行，保留元素文本与 CDATA。
func apiXMLMinify(raw string) (string, bool) {
	roots, err := decodeAPIXML(raw)
	if err != nil {
		return "", false
	}
	return encodeAPIXML(roots, false), true
}

// parseAPIXMLTree 将合法 XML 解析为与 parseAPIJSONTree 同构的节点序列。
// 元素标签名（含前缀）放 key；属性展开为 @attr 子节点；叶子文本作为 value。
func parseAPIXMLTree(raw string) ([]apiJSONNode, error) {
	roots, err := decodeAPIXML(raw)
	if err != nil {
		return nil, errors.New("XML 格式无效")
	}
	var nodes []apiJSONNode
	var walk func(*apiXMLNode, int) error
	walk = func(n *apiXMLNode, depth int) error {
		if depth > apiXMLMaxDepth || len(nodes) >= apiXMLMaxNodes {
			return errors.New("XML 超过树视图限制（128 层或 5 万节点）")
		}
		i := len(nodes)
		text, _ := xmlNodeText(n)
		summary := ""
		if len(n.attrs) > 0 {
			summary = fmt.Sprintf("%d 个属性", len(n.attrs))
		}
		nodes = append(nodes, apiJSONNode{depth: depth, key: xmlNodeName(n), value: summary, end: i + 1})
		for _, a := range n.attrs {
			if len(nodes) >= apiXMLMaxNodes {
				return errors.New("XML 超过树视图限制（128 层或 5 万节点）")
			}
			nodes = append(nodes, apiJSONNode{
				depth: depth + 1,
				key:   "@" + xmlTagName(a.Name),
				value: a.Value,
				end:   len(nodes) + 1,
			})
		}
		for _, ch := range n.children {
			if ch.kind == apiXMLElement {
				if err := walk(ch, depth+1); err != nil {
					return err
				}
			}
		}
		if !xmlHasMarkup(n) {
			trimmed := strings.TrimSpace(text)
			if trimmed != "" {
				nodes[i].value = trimmed
			}
		}
		nodes[i].end = len(nodes)
		return nil
	}
	for _, root := range roots {
		if err := walk(root, 0); err != nil {
			return nil, err
		}
	}
	return nodes, nil
}
