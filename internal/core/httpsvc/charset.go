package httpsvc

import (
	"bytes"
	"mime"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

var xmlEncodingRE = regexp.MustCompile(`(?i)encoding\s*=\s*["']\s*([A-Za-z0-9._-]+)\s*["']`)

func contentTypeCharset(contentType string) string {
	if strings.TrimSpace(contentType) == "" {
		return ""
	}
	if _, params, err := mime.ParseMediaType(contentType); err == nil {
		if cs := strings.TrimSpace(params["charset"]); cs != "" {
			return cs
		}
	}
	// Tolerate a malformed Content-Type that still carries a plain charset token.
	lower := strings.ToLower(contentType)
	if i := strings.Index(lower, "charset="); i >= 0 {
		// 必须在 lower 上切片：非法 UTF-8 字节经 ToLower 变为 3 字节 U+FFFD 后，
		// lower 字节下标与原始 contentType 不再一一对应（直接切原串会 slice 越界 panic）。
		v := strings.TrimSpace(lower[i+len("charset="):])
		if j := strings.IndexAny(v, ";,"); j >= 0 {
			v = v[:j]
		}
		return strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return ""
}

func xmlDeclaredCharset(raw []byte) string {
	head := raw
	if len(head) > 256 {
		head = head[:256]
	}
	trimmed := bytes.TrimLeftFunc(head, unicode.IsSpace)
	if len(trimmed) == 0 || trimmed[0] != '<' {
		return ""
	}
	m := xmlEncodingRE.FindSubmatch(head)
	if len(m) < 2 {
		return ""
	}
	return string(m[1])
}

func isGBCharset(cs string) bool {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(cs), `"'`)) {
	case "gbk", "gb2312", "gb18030", "cp936":
		return true
	}
	return false
}

// plausibleGB18030Text rejects arbitrary non-UTF-8 bytes decoded by the very
// permissive GB18030 codec when the result is mostly replacement/control text.
func plausibleGB18030Text(decoded []byte) bool {
	if len(decoded) == 0 {
		return false
	}
	han, other := 0, 0
	for _, r := range string(decoded) {
		if r == utf8.RuneError {
			return false
		}
		if unicode.Is(unicode.Han, r) {
			han++
			continue
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsDigit(r) || unicode.IsLetter(r) {
			continue
		}
		other++
	}
	if han == 0 || other > han {
		return false
	}
	return float64(han)/float64(han+other) >= 0.5
}

// decodeResponsePreview converts a legacy Chinese response body (GBK / GB2312 /
// GB18030) to UTF-8 before truncation. It returns the detected source charset
// name for user-visible metadata, or "" for ordinary UTF-8 / unknown bytes.
func decodeResponsePreview(contentType string, raw []byte) (text string, charset string) {
	declared := contentTypeCharset(contentType)
	if declared == "" {
		declared = xmlDeclaredCharset(raw)
	}
	if isGBCharset(declared) {
		if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); err == nil {
			return safeTruncateUTF8(string(decoded), len(decoded)), "GB18030"
		}
	}
	if declared == "" && !utf8.Valid(raw) && !bytes.Contains(raw, []byte{0}) {
		if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); err == nil && plausibleGB18030Text(decoded) {
			return safeTruncateUTF8(string(decoded), len(decoded)), "GB18030"
		}
	}
	return safeTruncateUTF8(string(raw), len(raw)), ""
}
