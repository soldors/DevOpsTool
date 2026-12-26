package main

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/twgh/xcgui/wapi"
)

// openExternalURL 可测试注入：生产只通过 ShellExecuteW 打开已通过白名单校验的 URL。
var openExternalURL = func(hwnd uintptr, u string) {
	wapi.ShellExecuteW(hwnd, "open", u, "", "", 1)
}

func termURLTrimTrailing(s string) string {
	for len(s) > 0 {
		r, size := utf8.DecodeLastRuneInString(s)
		trim := false
		switch r {
		case ')':
			trim = strings.Count(s, ")") > strings.Count(s, "(")
		case ']':
			trim = strings.Count(s, "]") > strings.Count(s, "[")
		case '}':
			trim = strings.Count(s, "}") > strings.Count(s, "{")
		default:
			if r == '>' || r == '"' || r == '\'' || r == ',' || r == '.' || r == ';' || r == '!' ||
				strings.ContainsRune("，。；：、！？…）】》」』", r) {
				trim = true
			}
		}
		if !trim {
			break
		}
		s = s[:len(s)-size]
	}
	return s
}

func validateTerminalURL(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", false
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if u.Host == "" {
		return "", false
	}
	return s, true
}

// termFindURLAt 在行文本中查找显示列 col 命中的 http/https URL（尾标点剥离、括号成对平衡）。
func termFindURLAt(line string, col int) (rawURL string, startCol, endCol int, ok bool) {
	if col < 0 || line == "" {
		return "", 0, 0, false
	}
	lower := strings.ToLower(line)
	for from := 0; from < len(line); {
		idx := -1
		for _, p := range []string{"http://", "https://"} {
			if i := strings.Index(lower[from:], p); i >= 0 && (idx < 0 || from+i < idx) {
				idx = from + i
			}
		}
		if idx < 0 {
			break
		}
		end := idx
		for end < len(line) && line[end] > 0x20 && line[end] < 0x7f {
			end++
		}
		cand := termURLTrimTrailing(line[idx:end])
		if u, valid := validateTerminalURL(cand); valid {
			sCol := sshTermTextWidth(line[:idx])
			eCol := sCol + sshTermTextWidth(u)
			if col >= sCol && col < eCol {
				return u, sCol, eCol, true
			}
			from = end
			continue
		}
		from = idx + 1
	}
	return "", 0, 0, false
}

func (d *nativeWindow) sshTermSessionMetrics(sess *sshSession) sshTermMetrics {
	m := d.app.ssh.termMetrics
	if d.app.ssh.splitActive() {
		pane := d.app.ssh.splitPaneIndexOfSession(sess.id)
		if pane >= 0 && pane < len(d.app.ssh.splitMetrics) {
			m = d.app.ssh.splitMetrics[pane]
		}
	}
	return m
}

func (d *nativeWindow) sshTermURLAtPoint(x, y int32, sess *sshSession) (string, bool) {
	if sess == nil || sess.grid == nil {
		return "", false
	}
	visRow, col, ok := d.sshTermCoordinates(x, y, sess, true)
	if !ok {
		return "", false
	}
	m := d.sshTermSessionMetrics(sess)
	rows, _ := sshTermViewRows(sess, m.rows)
	if visRow < 0 || visRow >= len(rows) {
		return "", false
	}
	line := sshTermCellsText(rows[visRow].cells)
	if line == "" {
		line = rows[visRow].text
	}
	raw, _, _, ok := termFindURLAt(line, col)
	if !ok {
		return "", false
	}
	return validateTerminalURL(raw)
}

func (d *nativeWindow) sshTermClearURLHover() bool {
	s := &d.app.ssh
	if s.hoverURL == "" && s.hoverURLRow == 0 && s.hoverURLStart == 0 && s.hoverURLEnd == 0 {
		return false
	}
	s.hoverURL, s.hoverURLRow, s.hoverURLStart, s.hoverURLEnd = "", 0, 0, 0
	return true
}

func (d *nativeWindow) sshTermUpdateURLHover(x, y int32) bool {
	if d.app.module != moduleSSH || !ctrlDown() {
		if d.sshTermClearURLHover() {
			d.invalidate()
		}
		return false
	}
	sess := d.sshFocusedPaneSession()
	if sess == nil || sess.status != sshConnected || sess.grid == nil {
		if d.sshTermClearURLHover() {
			d.invalidate()
		}
		return false
	}
	visRow, col, ok := d.sshTermCoordinates(x, y, sess, true)
	if !ok {
		if d.sshTermClearURLHover() {
			d.invalidate()
		}
		return false
	}
	m := d.sshTermSessionMetrics(sess)
	rows, _ := sshTermViewRows(sess, m.rows)
	if visRow < 0 || visRow >= len(rows) {
		if d.sshTermClearURLHover() {
			d.invalidate()
		}
		return false
	}
	line := sshTermCellsText(rows[visRow].cells)
	if line == "" {
		line = rows[visRow].text
	}
	raw, start, end, hit := termFindURLAt(line, col)
	if !hit {
		if d.sshTermClearURLHover() {
			d.invalidate()
		}
		return false
	}
	u, valid := validateTerminalURL(raw)
	if !valid {
		if d.sshTermClearURLHover() {
			d.invalidate()
		}
		return false
	}
	s := &d.app.ssh
	if s.hoverURL != u || s.hoverURLRow != rows[visRow].abs || s.hoverURLStart != start || s.hoverURLEnd != end {
		s.hoverURL, s.hoverURLRow, s.hoverURLStart, s.hoverURLEnd = u, rows[visRow].abs, start, end
		d.invalidate()
	}
	return true
}

func (d *nativeWindow) sshTermOpenURLAt(x, y int32, sess *sshSession) bool {
	u, ok := d.sshTermURLAtPoint(x, y, sess)
	if !ok {
		return false
	}
	openExternalURL(d.hwnd, u)
	d.setToast("已在浏览器打开链接")
	return true
}
