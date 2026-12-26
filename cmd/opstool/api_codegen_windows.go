package main

import (
	"fmt"
	"strings"
)

func apiCodegenMethod(a *apiState) string {
	m := strings.ToUpper(strings.TrimSpace(a.method))
	if m == "" {
		return "GET"
	}
	return m
}

func apiCodegenHeaders(a *apiState) []apiHeader {
	var out []apiHeader
	for _, h := range a.headers {
		if h.disabled || isProtectedAPIHeader(h) {
			continue
		}
		if strings.TrimSpace(h.key) == "" || strings.ContainsAny(h.key+h.value, "\r\n") {
			continue
		}
		out = append(out, h)
	}
	return out
}

func apiCodegenTimeout(a *apiState) int {
	sec := apiTimeoutSec(a)
	if sec < 0 {
		return 0
	}
	return sec
}

func apiCodegenGo(a *apiState) string {
	method, url := apiCodegenMethod(a), strings.TrimSpace(a.url)
	headers := apiCodegenHeaders(a)
	var b strings.Builder
	b.WriteString("// 已忽略禁用请求头，并已剔除受保护请求头与凭据；如需认证请自行补充。\n")
	b.WriteString("package main\n\nimport (\n")
	if a.insecureTLS {
		b.WriteString("\t\"crypto/tls\"\n")
	}
	if strings.TrimSpace(a.proxyURL) != "" {
		b.WriteString("\t\"net/url\"\n")
	}
	b.WriteString("\t\"net/http\"\n\t\"strings\"\n\t\"time\"\n)\n\n")
	b.WriteString("func main() {\n")
	fmt.Fprintf(&b, "\treq, err := http.NewRequest(%q, %q, strings.NewReader(%q))\n", method, url, a.body)
	b.WriteString("\tif err != nil {\n\t\tpanic(err)\n\t}\n")
	for _, h := range headers {
		fmt.Fprintf(&b, "\treq.Header.Set(%q, %q)\n", strings.TrimSpace(h.key), h.value)
	}
	b.WriteString("\ttransport := &http.Transport{}\n")
	if p := strings.TrimSpace(a.proxyURL); p != "" {
		fmt.Fprintf(&b, "\tproxyURL, _ := url.Parse(%q)\n\ttransport.Proxy = http.ProxyURL(proxyURL)\n", p)
	}
	if a.insecureTLS {
		b.WriteString("\ttransport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // 仅调试：跳过 TLS 证书校验\n")
	} else {
		b.WriteString("\t// 如需跳过 TLS 证书校验，可改用 TLSClientConfig: &tls.Config{InsecureSkipVerify: true}（需 import crypto/tls）\n")
	}
	fmt.Fprintf(&b, "\tclient := &http.Client{Timeout: %d * time.Second, Transport: transport}\n", apiCodegenTimeout(a))
	b.WriteString("\tresp, err := client.Do(req)\n\tif err != nil {\n\t\tpanic(err)\n\t}\n\tdefer resp.Body.Close()\n")
	b.WriteString("}\n")
	return b.String()
}

func apiCodegenPythonString(s string) string {
	return fmt.Sprintf("%q", s)
}

func apiCodegenPython(a *apiState) string {
	method, url := apiCodegenMethod(a), strings.TrimSpace(a.url)
	headers := apiCodegenHeaders(a)
	var b strings.Builder
	b.WriteString("# 已忽略禁用请求头，并已剔除受保护请求头与凭据；如需认证请自行补充。\n")
	b.WriteString("import requests\n\n")
	fmt.Fprintf(&b, "url = %s\n", apiCodegenPythonString(url))
	b.WriteString("headers = {\n")
	for _, h := range headers {
		fmt.Fprintf(&b, "    %s: %s,\n", apiCodegenPythonString(strings.TrimSpace(h.key)), apiCodegenPythonString(h.value))
	}
	b.WriteString("}\n")
	payloadUsed := strings.TrimSpace(a.body) != ""
	jsonBody := normalizeAPIBodyKind(a.bodyType) == apiBodyJSON
	if payloadUsed {
		if jsonBody {
			fmt.Fprintf(&b, "payload = %s\n", a.body)
			b.WriteString("# 若为表单或文本正文，请改用 data=payload。\n")
		} else {
			fmt.Fprintf(&b, "payload = %s\n", apiCodegenPythonString(a.body))
			b.WriteString("# JSON 请求体请改用 json=payload。\n")
		}
	}
	if p := strings.TrimSpace(a.proxyURL); p != "" {
		fmt.Fprintf(&b, "proxies = {\"http\": %s, \"https\": %s}\n", apiCodegenPythonString(p), apiCodegenPythonString(p))
	} else {
		b.WriteString("proxies = None\n")
	}
	if a.insecureTLS {
		b.WriteString("verify = False  # 仅调试：verify=False 跳过 TLS 证书校验\n")
	} else {
		b.WriteString("verify = True  # 如需跳过证书校验可设 verify=False\n")
	}
	args := []string{"headers=headers"}
	if payloadUsed {
		if jsonBody {
			args = append(args, "json=payload")
		} else {
			args = append(args, "data=payload")
		}
	}
	args = append(args, "proxies=proxies", "verify=verify")
	if t := apiCodegenTimeout(a); t > 0 {
		args = append(args, fmt.Sprintf("timeout=%d", t))
	}
	fmt.Fprintf(&b, "\nresponse = requests.request(%s, url, %s)\nprint(response.status_code)\nprint(response.text)\n", apiCodegenPythonString(method), strings.Join(args, ", "))
	return b.String()
}

func apiCodegenPowerShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func apiCodegenPowerShell(a *apiState) string {
	method, url := apiCodegenMethod(a), strings.TrimSpace(a.url)
	headers := apiCodegenHeaders(a)
	var b strings.Builder
	b.WriteString("# 已忽略禁用请求头，并已剔除受保护请求头与凭据；如需认证请自行补充。\n")
	b.WriteString("$headers = @{\n")
	for _, h := range headers {
		fmt.Fprintf(&b, "    %s = %s\n", apiCodegenPowerShellQuote(strings.TrimSpace(h.key)), apiCodegenPowerShellQuote(h.value))
	}
	b.WriteString("}\n")
	if strings.TrimSpace(a.body) != "" {
		b.WriteString("$body = @'\n" + a.body + "\n'@\n")
	}
	args := []string{"-Method " + apiCodegenPowerShellQuote(method), "-Uri " + apiCodegenPowerShellQuote(url), "-Headers $headers"}
	if strings.TrimSpace(a.body) != "" {
		args = append(args, "-Body $body")
	}
	if p := strings.TrimSpace(a.proxyURL); p != "" {
		fmt.Fprintf(&b, "$proxy = %s\n", apiCodegenPowerShellQuote(p))
		args = append(args, "-Proxy $proxy")
	}
	if t := apiCodegenTimeout(a); t > 0 {
		args = append(args, fmt.Sprintf("-TimeoutSec %d", t))
	}
	if a.insecureTLS {
		b.WriteString("# Windows PowerShell 5.1 无 -SkipCertificateCheck：临时忽略 TLS 证书校验（仅调试）\n")
		b.WriteString("[System.Net.ServicePointManager]::ServerCertificateValidationCallback = { $true }\n")
	}
	fmt.Fprintf(&b, "$response = Invoke-RestMethod %s\n$response | ConvertTo-Json -Depth 20\n", strings.Join(args, " "))
	return b.String()
}

// apiGenerateCode 生成脱敏请求代码：curl / go / python / powershell。
func apiGenerateCode(a *apiState, lang string) string {
	if a == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "curl":
		return apiCurlCommand(a)
	case "go":
		return apiCodegenGo(a)
	case "python":
		return apiCodegenPython(a)
	case "powershell":
		return apiCodegenPowerShell(a)
	}
	return ""
}

func (d *nativeWindow) copyAPICode(lang string) bool {
	code := apiGenerateCode(&d.app.api, lang)
	if strings.TrimSpace(code) == "" {
		d.setToast("当前请求无法生成代码")
		return false
	}
	if clipboardWriter(d.hwnd, code) {
		name := map[string]string{"go": "Go (net/http)", "python": "Python (requests)", "powershell": "PowerShell", "curl": "cURL"}[strings.ToLower(lang)]
		d.setToast("已复制为 " + name + " 代码（已忽略禁用请求头并剔除受保护头与凭据）")
		return true
	}
	d.setToast("无法写入剪贴板，请重试")
	return false
}
