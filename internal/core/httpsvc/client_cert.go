package httpsvc

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"strings"

	"opstool/internal/core"
)

const clientKeyPassphraseKey = "clientKeyPassphrase"

func loadClientCertificate(certPath, keyPath string, secrets core.Secrets) (tls.Certificate, *core.Error) {
	certPath, keyPath = strings.TrimSpace(certPath), strings.TrimSpace(keyPath)
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return tls.Certificate{}, core.NewError(core.ErrTLS, "http.tls", "读取客户端证书失败", err)
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return tls.Certificate{}, core.NewError(core.ErrTLS, "http.tls", "读取客户端私钥失败", err)
	}
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return tls.Certificate{}, core.NewError(core.ErrTLS, "http.tls", "客户端私钥不是有效 PEM 文件", nil)
	}
	if x509.IsEncryptedPEMBlock(block) {
		pass := strings.TrimSpace(secrets[clientKeyPassphraseKey])
		if pass == "" {
			return tls.Certificate{}, core.NewError(core.ErrInvalid, "http.tls", "客户端私钥已加密，请提供私钥口令凭据引用", nil)
		}
		der, derr := x509.DecryptPEMBlock(block, []byte(pass))
		if derr != nil {
			return tls.Certificate{}, core.NewError(core.ErrTLS, "http.tls", "客户端私钥口令错误或私钥无法解密", derr)
		}
		keyPEM = pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: der})
	} else if strings.Contains(strings.ToUpper(block.Type), "ENCRYPTED PRIVATE KEY") {
		return tls.Certificate{}, core.NewError(core.ErrTLS, "http.tls", "客户端私钥使用不支持的加密 PKCS#8 格式，请改用传统 PEM 加密或未加密私钥", nil)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		kind := core.ErrTLS
		if errors.Is(err, os.ErrInvalid) {
			kind = core.ErrInvalid
		}
		return tls.Certificate{}, core.NewError(kind, "http.tls", "客户端证书与私钥无效或不匹配", err)
	}
	return cert, nil
}
