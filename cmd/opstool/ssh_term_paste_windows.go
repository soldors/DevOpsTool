package main

// ssh_term_paste_windows.go · 终端粘贴安全管线（Ctrl+Shift+V 与右键无选区共用）。
//
// 行为：
//   - 单行直接发送；换行规范化为 \r；
//   - 启用 Bracketed Paste（远端 ?2004h）时包裹 ESC[200~ … ESC[201~，
//     并剥离文本内部自带的 200~/201~ 标记防止逃逸注入；
//   - 含任意 \r / \n 的多行内容先弹共用确认框（默认焦点取消），确认后
//     校验会话 uiID + gen 再发送；取消/Esc 不发送任何字节。

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// sshTermNormalizePaste 把粘贴文本的换行规范化为 \r，并剥离内部 Bracketed
// Paste 控制标记，避免剪贴板内容提前关闭远端括号粘贴区间。
func sshTermNormalizePaste(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\r")
	text = strings.ReplaceAll(text, "\n", "\r")
	text = strings.ReplaceAll(text, "\x1b[200~", "")
	text = strings.ReplaceAll(text, "\x1b[201~", "")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\r' && r != '\t' {
			return -1
		}
		return r
	}, text)
}

// sshTermPastePayload 生成发往 PTY 的最终字节内容。
func sshTermPastePayload(text string, bracketed bool) []byte {
	body := sshTermNormalizePaste(text)
	if bracketed {
		return []byte("\x1b[200~" + body + "\x1b[201~")
	}
	return []byte(body)
}

// sshTermPasteHasLineBreak 报告文本是否包含回车/换行（高风险：可能立即执行）。
func sshTermPasteHasLineBreak(text string) bool {
	return strings.ContainsAny(text, "\r\n")
}

// sshTermPasteLineCount 返回文本逻辑行数（按 \r\n、\r、\n 计）。
func sshTermPasteLineCount(text string) int {
	if text == "" {
		return 0
	}
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	n := strings.Count(norm, "\n") + 1
	if strings.HasSuffix(norm, "\n") {
		n--
		if n < 1 {
			n = 1
		}
	}
	return n
}

// 隐藏整个预览，避免多行凭据、密钥正文或续行参数外泄。
var sensitivePaste = regexp.MustCompile("(?i)pass(word|wd|phrase)?|secret|token|authorization|bearer|cookie|api[-_]?key|private key|://[^/\\s]+@|(?:^|\\s)-[pu]\\S*|密码|密钥")

// sshTermPastePreview 返回确认框正文：总行数 + 前 3 行脱敏截断预览。
func sshTermPastePreview(text string) (string, int) {
	lines := sshTermPasteLineCount(text)
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	if sensitivePaste.MatchString(norm) {
		return fmt.Sprintf("将粘贴 %d 行文本，可能立即执行。检测到敏感内容，已隐藏预览。", lines), lines
	}
	raw := strings.SplitN(norm, "\n", 4)
	const maxPreviewLines = 3
	const maxRunes = 44
	var b strings.Builder
	fmt.Fprintf(&b, "将粘贴 %d 行文本（含回车，可能导致命令立即执行）：\n", lines)
	shown := 0
	for _, ln := range raw {
		if shown >= maxPreviewLines {
			break
		}
		if strings.TrimSpace(ln) == "" && shown == 0 {
			continue
		}
		b.WriteString("  ")
		b.WriteString(sshTermPastePreviewLine(ln, maxRunes))
		b.WriteByte('\n')
		shown++
	}
	if len(raw) > shown || shown == 0 {
		b.WriteString("  …")
	}
	return strings.TrimRight(b.String(), "\n"), lines
}

// sshTermPastePreviewLine 脱敏/截断单行预览：控制字符替换为空格，超长加省略号。
func sshTermPastePreviewLine(ln string, maxRunes int) string {
	var b strings.Builder
	n := 0
	for _, r := range ln {
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		if n >= maxRunes {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// sshTermPasteClipboard 读取剪贴板并经统一安全管线粘贴。
func (d *nativeWindow) sshTermPasteClipboard() bool {
	text := clipboardTextReader(d.hwnd)
	if text == "" {
		return false
	}
	return d.sshTermPasteText(text)
}

// sshTermPasteText 统一粘贴入口（单行直接发送，多行走确认框）。
func (d *nativeWindow) sshTermPasteText(text string) bool {
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected || d.app.module != moduleSSH {
		return false
	}
	if text == "" {
		return false
	}
	if !sshTermPasteHasLineBreak(text) {
		d.sshTermFocusViewport(sess)
		return d.sshWriteToSession(sess, sshTermPastePayload(text, sess.bracketedPaste))
	}
	uiID, gen, hostID := sess.id, sess.gen, sess.hostID
	message, _ := sshTermPastePreview(text)
	d.showConfirmWith("确认粘贴多行文本", message, "粘贴并发送", func() {
		cur := d.sshSessionByID(uiID)
		if cur != sess || cur.hostID != hostID || cur.gen != gen || cur.status != sshConnected || d.closed {
			return
		}
		if d.app.module != moduleSSH || d.app.ssh.activeSession() != cur {
			return
		}
		d.sshTermFocusViewport(cur)
		d.sshWriteToSession(cur, sshTermPastePayload(text, cur.bracketedPaste))
	})
	return true
}
