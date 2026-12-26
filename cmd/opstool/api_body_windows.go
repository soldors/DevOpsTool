package main

// api_body_windows.go · 请求体类型（无/JSON/XML/Raw/form-urlencoded/multipart）与编码（阶段三）。
//
// 复用现有 HTTP 发送链路：bodyType 只在构造实际发送快照时决定
// Content-Type 与请求体字节；正文与请求头仍按既有冻结/脱敏/预览机制处理。
// 兼容旧版本：bodyType 为空视为 JSON/Raw 直传（旧请求 body 原样发送）。

import (
	"encoding/json"
	"fmt"
	"strings"
)

// apiBodyKind 是请求体类型。
type apiBodyKind string

const (
	apiBodyNone       apiBodyKind = "none"
	apiBodyJSON       apiBodyKind = "json"
	apiBodyXML        apiBodyKind = "xml"
	apiBodyRaw        apiBodyKind = "raw"
	apiBodyUrlencoded apiBodyKind = "urlencoded"
	apiBodyMultipart  apiBodyKind = "multipart"
)

// apiBodyKindLabel 返回体类型的展示名。
func apiBodyKindLabel(k apiBodyKind) string {
	switch k {
	case apiBodyNone:
		return "无"
	case apiBodyJSON:
		return "JSON"
	case apiBodyXML:
		return "XML"
	case apiBodyRaw:
		return "Raw"
	case apiBodyUrlencoded:
		return "表单"
	case apiBodyMultipart:
		return "multipart"
	}
	return "JSON"
}

// normalizeAPIBodyKind 兼容旧请求（空视为 json）。
func normalizeAPIBodyKind(k apiBodyKind) apiBodyKind {
	switch k {
	case "", apiBodyJSON:
		return apiBodyJSON
	case apiBodyNone, apiBodyXML, apiBodyRaw, apiBodyUrlencoded, apiBodyMultipart:
		return k
	}
	return apiBodyJSON
}

// hasHeaderKey 报告是否已存在某请求头（大小写不敏感）。
func hasHeaderKey(headers []apiHeader, key string) bool {
	for _, h := range headers {
		if h.disabled {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(h.key), key) {
			return true
		}
	}
	return false
}

// apiBodyContentType 返回体类型对应的默认 Content-Type（未设置返回空）。
func apiBodyContentType(k apiBodyKind, boundary string) string {
	switch k {
	case apiBodyJSON:
		return "application/json"
	case apiBodyXML:
		return apiXMLContentType("")
	case apiBodyUrlencoded:
		return "application/x-www-form-urlencoded"
	case apiBodyMultipart:
		return "multipart/form-data; boundary=" + boundary
	}
	return ""
}

// encodeAPIFormBody 把 "k=v&k2=v2" 风格的正文规范化（去空白行、保留顺序）。
func encodeAPIFormBody(body string) string {
	var parts []string
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, "&")
}

// encodeAPIMultipartBody 把 "k=v" 逐行编码为 multipart 正文，返回正文与 boundary。
// 仅做文本字段（不含文件上传，文件场景提示用户改用原始正文）。
func encodeAPIMultipartBody(body, boundary string) (string, string) {
	var b strings.Builder
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "--%s\r\n", boundary)
		fmt.Fprintf(&b, "Content-Disposition: form-data; name=%q\r\n\r\n", strings.TrimSpace(key))
		fmt.Fprintf(&b, "%s\r\n", val)
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.String(), boundary
}

// prepareAPIBody 依据体类型返回实际发送的 Content-Type（若需注入）与请求体。
// existingHeaders 用于判断用户是否已手工设置 Content-Type（不覆盖用户值）。
func prepareAPIBody(kind apiBodyKind, body string, headers []apiHeader) (contentType, encoded string) {
	kind = normalizeAPIBodyKind(kind)
	switch kind {
	case apiBodyNone:
		return "", ""
	case apiBodyRaw:
		return "", body
	case apiBodyUrlencoded:
		ct := apiBodyContentType(kind, "")
		if hasHeaderKey(headers, "Content-Type") {
			ct = ""
		}
		return ct, encodeAPIFormBody(body)
	case apiBodyMultipart:
		boundary := "----OpsToolBoundary" + shortHashHex(body)
		encoded, b := encodeAPIMultipartBody(body, boundary)
		ct := apiBodyContentType(kind, b)
		if hasHeaderKey(headers, "Content-Type") {
			ct = ""
		}
		return ct, encoded
	case apiBodyXML:
		ct := apiXMLContentType(body)
		if hasHeaderKey(headers, "Content-Type") {
			ct = ""
		}
		return ct, body
	default: // json
		ct := apiBodyContentType(apiBodyJSON, "")
		if hasHeaderKey(headers, "Content-Type") {
			ct = ""
		}
		return ct, body
	}
}

// validateAPIJSONBody 在发送前校验 JSON 体（仅 json 类型且非空时）。
func validateAPIJSONBody(kind apiBodyKind, body string) error {
	if normalizeAPIBodyKind(kind) != apiBodyJSON || strings.TrimSpace(body) == "" {
		return nil
	}
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		return fmt.Errorf("JSON 正文格式有误：%v", err)
	}
	return nil
}

// validateAPIBody 依请求体类型在发送前校验正文（仅 json/xml 且非空时）。
func validateAPIBody(kind apiBodyKind, body string) error {
	switch normalizeAPIBodyKind(kind) {
	case apiBodyJSON:
		return validateAPIJSONBody(kind, body)
	case apiBodyXML:
		if strings.TrimSpace(body) == "" {
			return nil
		}
		line, err := validateAPIXML(body)
		if err != nil {
			if line > 0 {
				return fmt.Errorf("XML 正文格式有误 · 第 %d 行：%v", line, err)
			}
			return fmt.Errorf("XML 正文格式有误：%v", err)
		}
	}
	return nil
}

// shortHashHex 生成稳定的短散列（用于 multipart boundary，不需要加密强度）。
func shortHashHex(s string) string {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return fmt.Sprintf("%08x", h)
}
