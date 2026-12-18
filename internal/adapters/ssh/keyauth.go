package ssh

// keyauth.go · SSH 私钥认证（本地私钥文件 / 既有 cred:// 引用）。
//
// 统一入口 authMethodsFromSecrets 供「测试连接」与真实终端会话共用：
//   - secrets 含 keyPath 时走公钥认证：os 读取 → ParsePrivateKey（无口令）
//     或 ParsePrivateKeyWithPassphrase（有口令）→ gossh.PublicKeys(signer)；
//   - 否则沿用既有密码认证。
//
// 所有失败都返回明确的中文错误，绝不回退成密码认证（避免「假成功」）。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/core"
)

// expandKeyPath 展开 `~` 前缀并清理路径。
func expandKeyPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return p
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return filepath.Clean(p)
}

// loadPrivateKeySigner 读取并解析私钥；passphrase 为空表示无口令私钥。
func loadPrivateKeySigner(keyPath, passphrase string) (gossh.Signer, error) {
	path := expandKeyPath(keyPath)
	if path == "" {
		return nil, core.NewError(core.ErrInvalid, "ssh.key", "请填写私钥文件路径", nil)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, core.NewError(core.ErrInvalid, "ssh.key",
				"私钥文件不存在："+path, nil)
		case errors.Is(err, fs.ErrPermission):
			return nil, core.NewError(core.ErrInvalid, "ssh.key",
				"无权读取私钥文件："+path, nil)
		}
		return nil, core.NewError(core.ErrInvalid, "ssh.key",
			"无法读取私钥文件："+path, err)
	}
	// 先按「无口令」解析：未加密私钥直接成功，避免残留旧口令干扰
	// （用户取消了私钥加密后，旧口令不应再参与认证）。
	signer, perr := gossh.ParsePrivateKey(data)
	if perr == nil {
		return signer, nil
	}
	var missing *gossh.PassphraseMissingError
	if !errors.As(perr, &missing) {
		return nil, core.NewError(core.ErrInvalid, "ssh.key",
			"私钥格式无法识别（支持 OpenSSH / RSA / ECDSA / Ed25519）", perr)
	}
	// 私钥确实加密：只有此时才需要口令。
	if strings.TrimSpace(passphrase) == "" {
		return nil, core.NewError(core.ErrAuth, "ssh.key",
			"私钥已加密，请输入私钥口令", nil)
	}
	signer, perr = gossh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
	if perr == nil {
		return signer, nil
	}
	msg := strings.ToLower(perr.Error())
	switch {
	case strings.Contains(msg, "password incorrect"),
		strings.Contains(msg, "incorrect passphrase"),
		strings.Contains(msg, "decryption password incorrect"):
		return nil, core.NewError(core.ErrAuth, "ssh.key", "私钥口令错误，请重新输入", nil)
	case strings.Contains(msg, "passphrase") && strings.Contains(msg, "not"):
		return nil, core.NewError(core.ErrAuth, "ssh.key", "私钥口令不正确", nil)
	}
	return nil, core.NewError(core.ErrInvalid, "ssh.key",
		"私钥格式或口令不正确（支持 OpenSSH / RSA / ECDSA / Ed25519）", perr)
}

// authMethodsFromSecrets 依据 secrets 组装认证方法：
//   - 存在 keyPath → 公钥认证（可选 passphrase）；
//   - 否则 → 密码认证（保持既有行为）。
func authMethodsFromSecrets(s core.Secrets) ([]gossh.AuthMethod, error) {
	if keyPath := strings.TrimSpace(s["keyPath"]); keyPath != "" {
		signer, err := loadPrivateKeySigner(keyPath, s["passphrase"])
		if err != nil {
			return nil, err
		}
		return []gossh.AuthMethod{gossh.PublicKeys(signer)}, nil
	}
	return []gossh.AuthMethod{gossh.Password(s["password"])}, nil
}

// AuthUsesKey 报告 secrets 是否走公钥认证（供错误文案与审计分类使用）。
func AuthUsesKey(s core.Secrets) bool { return strings.TrimSpace(s["keyPath"]) != "" }

// AuthUsesAgent 报告 secrets 是否走 Windows/Unix SSH Agent 认证。
func AuthUsesAgent(s core.Secrets) bool {
	return strings.EqualFold(strings.TrimSpace(s["authMode"]), "agent") || strings.TrimSpace(s["agent"]) == "1"
}

func containsChallengeWord(text string) bool {
	lower := strings.ToLower(text)
	for _, w := range []string{"otp", "token", "验证码", "动态码", "one-time", "verification", "authenticator"} {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

// authMethodsForDial 组装一次拨号的认证方法：agent / 私钥 / 密码+交互式挑战。
func authMethodsForDial(ctx context.Context, s core.Secrets, handler ChallengeHandler) ([]gossh.AuthMethod, error) {
	if AuthUsesAgent(s) {
		method, err := agentAuthMethod(ctx)
		if err != nil {
			return nil, err
		}
		return []gossh.AuthMethod{method}, nil
	}
	if AuthUsesKey(s) {
		signer, err := loadPrivateKeySigner(s["keyPath"], s["passphrase"])
		if err != nil {
			return nil, err
		}
		return []gossh.AuthMethod{gossh.PublicKeys(signer)}, nil
	}
	password := s["password"]
	methods := []gossh.AuthMethod{gossh.Password(password)}
	methods = append(methods, gossh.KeyboardInteractive(challengeWithContext(ctx, password, handler)))
	return methods, nil
}

// keyboardInteractive 实现受控的 keyboard-interactive 应答：
//   - 单题、非回显、非 OTP/验证码的密码提示，可自动用已解析密码应答一次；
//   - 其余（多题、回显、OTP/Token/验证码）交给 UI ChallengeHandler；
//   - 最多 3 轮，防止恶意服务端死循环；错误统一脱敏。
func keyboardInteractive(password string, handler ChallengeHandler) func(user, instruction string, questions []string, echos []bool) ([]string, error) {
	return challengeWithContext(context.Background(), password, handler)
}
func challengeWithContext(ctx context.Context, password string, handler ChallengeHandler) gossh.KeyboardInteractiveChallenge {
	rounds := 0
	autoUsed := false
	return func(user, instruction string, questions []string, echos []bool) ([]string, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		rounds++
		if rounds > 3 {
			return nil, core.NewError(core.ErrAuth, "ssh.challenge", "交互式认证轮次过多，连接已中止", nil)
		}
		if len(questions) == 1 && len(echos) == 1 && !echos[0] && !autoUsed &&
			isPasswordQuestion(questions[0]) && !containsChallengeWord(instruction) {
			autoUsed = true
			return []string{password}, nil
		}
		if handler == nil {
			return nil, core.NewError(core.ErrAuth, "ssh.challenge",
				"服务器要求交互式认证（验证码/多题），当前没有可用的输入界面", nil)
		}
		answers, err := handler(ctx, user, instruction, questions, echos)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, core.NewError(core.ErrCanceled, "ssh.challenge", "交互式认证已取消", err)
			}
			return nil, core.NewError(core.ErrAuth, "ssh.challenge", "交互式认证未完成", core.ScrubError(err, nil))
		}
		if len(answers) != len(questions) {
			return nil, core.NewError(core.ErrAuth, "ssh.challenge", "交互式认证应答数量不匹配", nil)
		}
		return answers, nil
	}
}

var _ = fmt.Sprintf

func isPasswordQuestion(q string) bool {
	switch strings.ToLower(strings.TrimRight(strings.TrimSpace(q), ":：")) {
	case "password", "密码", "请输入密码", "enter password", "login password":
		return true
	}
	return false
}
