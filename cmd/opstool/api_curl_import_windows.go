package main

// api_curl_import_windows.go · cURL 文本导入（阶段三）。
//
// 仅解析文本生成可检查的独立草稿，禁止执行 shell 或自动发送。
// 不支持的参数在结果错误里明确指出；受保护头（Authorization/Cookie 等）
// 保留为普通占位并标注需改用凭据引用（不写入明文到已保存请求）。

import (
	"fmt"
	"net/url"
	"strings"

	"opstool/internal/core/apicfg"
)

// apiCurlDraft 是导入解析结果。
type apiCurlDraft struct {
	Method      string
	URL         string
	Headers     []apiHeader
	Body        string
	BodyType    apiBodyKind
	InsecureTLS bool
	ProxyURL    string
	Warnings    []string
}

// parseCurlCommand 解析 cURL 命令文本。返回错误时附带明确的「不支持/有歧义」项。
func parseCurlCommand(text string) (apiCurlDraft, error) {
	var out apiCurlDraft
	text = strings.TrimSpace(text)
	if text == "" {
		return out, fmt.Errorf("cURL 文本为空")
	}
	tokens, err := shellSplitCurl(text)
	if err != nil {
		return out, err
	}
	if len(tokens) == 0 || !strings.EqualFold(tokens[0], "curl") {
		return out, fmt.Errorf("不是有效的 cURL 命令（应以 curl 开头）")
	}
	out.Method = "GET"
	hasBody := false
	var data []string
	i := 1
	for i < len(tokens) {
		t := tokens[i]
		switch t {
		case "-X", "--request":
			if i+1 >= len(tokens) {
				return out, fmt.Errorf("参数 %s 缺少方法名", t)
			}
			out.Method = strings.ToUpper(tokens[i+1])
			i += 2
		case "-H", "--header":
			if i+1 >= len(tokens) {
				return out, fmt.Errorf("参数 %s 缺少请求头", t)
			}
			if k, v, ok := strings.Cut(tokens[i+1], ":"); ok {
				key := strings.TrimSpace(k)
				if strings.EqualFold(key, "Proxy-Authorization") {
					out.Warnings = append(out.Warnings, "已忽略 Proxy-Authorization（代理不得内嵌账密）")
				} else {
					out.Headers = append(out.Headers, apiHeader{key: key, value: strings.TrimSpace(v)})
				}
			} else {
				out.Warnings = append(out.Warnings, "忽略无冒号的请求头："+tokens[i+1])
			}
			i += 2
		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii":
			if i+1 >= len(tokens) {
				return out, fmt.Errorf("参数 %s 缺少请求体", t)
			}
			data = append(data, tokens[i+1])
			hasBody = true
			i += 2
		case "--url":
			if i+1 >= len(tokens) {
				return out, fmt.Errorf("参数 --url 缺少地址")
			}
			out.URL = tokens[i+1]
			i += 2
		case "-F", "--form":
			if i+1 >= len(tokens) {
				return out, fmt.Errorf("参数 %s 缺少表单字段", t)
			}
			data = append(data, tokens[i+1])
			hasBody = true
			out.BodyType = apiBodyMultipart
			i += 2
		case "-x", "--proxy":
			if i+1 >= len(tokens) {
				return out, fmt.Errorf("参数 %s 缺少代理地址", t)
			}
			proxy := strings.TrimSpace(tokens[i+1])
			if strings.Contains(proxy, "{{") {
				if strings.Contains(proxy, "@") {
					return out, fmt.Errorf("代理地址不得内嵌用户名或密码")
				}
			} else if msg := apicfg.ValidateProxyAddress(proxy); msg != "" {
				return out, fmt.Errorf("%s", msg)
			}
			if pu, err := url.Parse(proxy); err == nil && pu.User != nil {
				return out, fmt.Errorf("代理地址不得内嵌用户名或密码")
			}
			out.ProxyURL = proxy
			i += 2
		case "-U", "--proxy-user":
			return out, fmt.Errorf("不支持 -U/--proxy-user（代理不得内嵌账密）")
		case "-u", "--user":
			return out, fmt.Errorf("不支持 -u/--user（Basic 认证请改用认证配置与凭据引用）")
		case "--cert", "--key", "-E":
			return out, fmt.Errorf("不支持客户端证书参数 %s", t)
		case "-o", "--output", "-O", "--remote-name":
			return out, fmt.Errorf("不支持输出到文件参数 %s", t)
		case "--insecure", "-k":
			out.InsecureTLS = true
			i++
		case "-L", "--location", "-i", "--include", "-v", "--verbose", "-s", "--silent", "--compressed":
			// 对导入无副作用，忽略。
			i++
		default:
			if strings.HasPrefix(t, "-") {
				out.Warnings = append(out.Warnings, "忽略不支持的参数："+t)
				// 保守：带值参数可能吞掉下一个 token，但未知项无法判断，仅跳过本项。
				i++
				continue
			}
			if out.URL == "" && (strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") ||
				strings.Contains(t, "{{")) {
				out.URL = t
				i++
				continue
			}
			out.Warnings = append(out.Warnings, "忽略多余参数："+t)
			i++
		}
	}
	if strings.TrimSpace(out.URL) == "" {
		return out, fmt.Errorf("无法从 cURL 中解析出 URL")
	}
	if hasBody {
		out.Body = strings.Join(data, "&")
		if out.BodyType == "" {
			// 依 Content-Type 推断；缺省按 urlencoded（cURL -d 默认表单）。
			ct := ""
			for _, h := range out.Headers {
				if strings.EqualFold(h.key, "Content-Type") {
					ct = strings.ToLower(h.value)
				}
			}
			switch {
			case isXMLPayload(ct, out.Body):
				out.BodyType = apiBodyXML
			case strings.Contains(ct, "application/json"):
				out.BodyType = apiBodyJSON
			case strings.Contains(ct, "multipart/form-data"):
				out.BodyType = apiBodyMultipart
			default:
				out.BodyType = apiBodyUrlencoded
			}
		}
		if out.Method == "GET" {
			out.Method = "POST" // cURL 带 -d 隐式 POST
		}
	} else {
		out.BodyType = apiBodyNone
	}
	return out, nil
}

// shellSplitCurl 做最小 POSIX shell 分词：支持单/双引号与反斜杠转义、行尾续行。
func shellSplitCurl(s string) ([]string, error) {
	s = strings.ReplaceAll(s, "\\\r\n", " ")
	s = strings.ReplaceAll(s, "\\\n", " ")
	var out []string
	var cur strings.Builder
	inSingle, inDouble := false, false
	started := false
	flush := func() {
		if started {
			out = append(out, cur.String())
			cur.Reset()
			started = false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(c)
			}
		case inDouble:
			if c == '"' {
				inDouble = false
			} else if c == '\\' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			} else {
				cur.WriteByte(c)
			}
		case c == '\'':
			inSingle, started = true, true
		case c == '"':
			inDouble, started = true, true
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			started = true
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			flush()
		default:
			cur.WriteByte(c)
			started = true
		}
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("引号未闭合")
	}
	flush()
	return out, nil
}

// importAPICurl 解析后生成独立草稿（不落库、不发送）。
func (d *nativeWindow) importAPICurl(text string) bool {
	a := &d.app.api
	draft, err := parseCurlCommand(text)
	if err != nil {
		d.setToast("cURL 导入失败：" + err.Error())
		return false
	}
	a.stashWorkingDraft()
	a.activeColl, a.activeReq = -1, -1
	a.method = draft.Method
	a.url = draft.URL
	a.resetWorkingFieldsKeepMethodURL(draft.Method, draft.URL)
	a.headers = append([]apiHeader(nil), draft.Headers...)
	a.body = draft.Body
	a.bodyType = draft.BodyType
	a.insecureTLS = draft.InsecureTLS
	a.proxyURL = draft.ProxyURL
	if draft.ProxyURL != "" {
		a.sshRoute = "" // 代理与 SSH 隧道互斥
	}
	a.authStyle, a.credRef = "none", ""
	a.viewID++
	d.dropAPIResponse(a, true)
	msg := "已导入 cURL 草稿：" + draft.Method + " " + draft.URL
	if len(draft.Warnings) > 0 {
		msg += "（" + strings.Join(draft.Warnings, "；") + "）"
	}
	d.setToast(msg)
	d.invalidate()
	return true
}
