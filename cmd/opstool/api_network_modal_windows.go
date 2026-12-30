package main

// api_network_modal_windows.go · API 请求级网络设置的数据定义与纯辅助。
// 直连 / HTTP·SOCKS5 代理 / SSH 隧道三选一；TLS 校验默认严格，
// 跳过校验仅作为按次请求选项，以琥珀警示明确风险，绝不污染共享 Transport。
// WinUI 视图与“先校验、先持久化、后原子更新运行态”的保存逻辑位于
// winui_api_network_windows.go。

import (
	"strings"

	"opstool/internal/core/apicfg"
)

const (
	apiNetModalWidth  = 560
	apiNetModalHeight = 690
	apiNetHeaderH     = 60
	apiNetFooterH     = 68
	apiNetPadX        = 24
	apiNetFieldH      = 36
)

var apiNetModeOrder = []string{"direct", "proxy", "ssh"}
var apiNetModeLabels = []string{"直连", "HTTP / SOCKS5 代理", "SSH 隧道"}

// apiNetworkForm 是弹窗内的可回滚草稿。
type apiNetworkForm struct {
	mode              string
	proxyURL          string
	insecureTLS       bool
	sshRoute          string
	noFollowRedirects bool
	clientCertPath    string
	clientKeyPath     string
	clientKeyPassRef  string
	err               string
}

func apiNetModeIndex(mode string) int {
	for i, m := range apiNetModeOrder {
		if m == mode {
			return i
		}
	}
	return 0
}

// apiNetworkExportLabel 生成请求详情里的出口摘要。
func apiNetworkExportLabel(a *apiState) string {
	if a == nil {
		return "直连"
	}
	if strings.TrimSpace(a.proxyURL) != "" {
		return "代理 · " + truncateStr(strings.TrimSpace(a.proxyURL), 42)
	}
	if strings.TrimSpace(a.sshRoute) != "" {
		return "SSH 隧道 · " + strings.TrimSpace(a.sshRoute)
	}
	return "直连"
}

func (d *nativeWindow) apiNetworkDraftFromState() apiNetworkForm {
	a := &d.app.api
	f := apiNetworkForm{
		mode:              "direct",
		proxyURL:          a.proxyURL,
		insecureTLS:       a.insecureTLS,
		sshRoute:          a.sshRoute,
		noFollowRedirects: a.noFollowRedirects,
		clientCertPath:    a.clientCertPath,
		clientKeyPath:     a.clientKeyPath,
		clientKeyPassRef:  a.clientKeyPassRef,
	}
	switch {
	case strings.TrimSpace(a.proxyURL) != "":
		f.mode = "proxy"
	case strings.TrimSpace(a.sshRoute) != "":
		f.mode = "ssh"
	}
	return f
}

var apiNetworkPickFile = pickLocalUploadFile

// apiNetworkValidateDraft 校验已同步的草稿并返回应聚焦的字段下标
// (0 代理、1 证书、2 私钥、3 口令引用，-1 表示无特定字段)。
func apiNetworkValidateDraft(f *apiNetworkForm, hosts []sshHost) (int, bool) {
	if f == nil {
		return -1, false
	}
	f.err = ""
	if f.mode != "direct" && f.mode != "proxy" && f.mode != "ssh" {
		f.mode = "direct"
	}
	switch f.mode {
	case "proxy":
		proxy := strings.TrimSpace(f.proxyURL)
		if proxy == "" {
			f.err = "请填写代理地址，例如 http://127.0.0.1:7890"
			return 0, false
		}
		if !strings.Contains(proxy, "{{") {
			if msg := apicfg.ValidateProxyAddress(proxy); msg != "" {
				f.err = msg
				return 0, false
			}
		}
	case "ssh":
		if strings.TrimSpace(f.sshRoute) == "" && len(hosts) > 0 {
			f.sshRoute = hosts[0].id
		}
		if strings.TrimSpace(f.sshRoute) == "" {
			f.err = "请选择 SSH 隧道主机，或改用直连/代理"
			return -1, false
		}
	}
	certPath, keyPath := strings.TrimSpace(f.clientCertPath), strings.TrimSpace(f.clientKeyPath)
	if (certPath == "") != (keyPath == "") {
		f.err = "客户端证书与私钥必须成对填写"
		if certPath == "" {
			return 1, false
		}
		return 2, false
	}
	for _, p := range []string{certPath, keyPath} {
		for i := 0; i < len(p); i++ {
			if p[i] < 0x20 || p[i] == 0x7f {
				f.err = "客户端证书路径不得包含控制字符"
				if p == certPath {
					return 1, false
				}
				return 2, false
			}
		}
	}
	return -1, true
}
