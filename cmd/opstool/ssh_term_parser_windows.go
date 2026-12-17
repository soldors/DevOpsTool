package main

import (
	"net/url"
	"strings"
)

// ssh_term_parser_windows.go · 终端输出 VT100/ANSI 流式解析。
//
// 旧实现 `sanitizeTerminalOutput` 逐字符丢弃控制字符，但 ESC 被丢掉后 CSI 的
// 参数字节（`[?2004h` 等）仍作为可见文本输出，且跨包切分时无法续接。
// 这里用带状态的状态机按标准吞掉：
//   - CSI：ESC [ 参数字节(0x30–0x3F, 含 ? > = <) 中间字节(0x20–0x2F) 终结字节(0x40–0x7E)
//   - OSC：ESC ] … BEL 或 ESC \
//   - 其它双字节转义：ESC + 单字节
//
// 状态在会话上持有，因此 "\x1b[" 与 "?2004h" 分两帧到达也能正确吞掉。

type sshTermState int

const (
	termGround sshTermState = iota
	termEsc
	termCSI
	termOSC
	termOSCEsc
	termDCS // ESC P / ESC ^ / ESC _ … ST
	termDCSEsc
)

// sshTermParser 保存跨数据包延续的解析状态。
type sshTermParser struct {
	state    sshTermState
	params   [128]byte
	paramLen int // -1 表示参数过长，此时丢弃整个 CSI。
	// OSC 缓存：最多 512 字节，超长丢弃整条，避免恶意远端造成内存膨胀。
	osc     [512]byte
	oscLen  int
	oscDrop bool
	onOSC   func(payload string)
}

// feed 提取仅供显示的文本，保持旧调用方的过滤规则。
func (p *sshTermParser) feed(s string) string {
	var b strings.Builder
	p.feedVT(s, func(text string) {
		for _, r := range text {
			if r != '\r' && r != '\b' {
				b.WriteRune(r)
			}
		}
	}, nil, nil)
	return b.String()
}

// feedVT 按接收顺序分发文本、CSI 和 ESC。文本含网格处理的 CR、LF、BS 和 TAB。
func (p *sshTermParser) feedVT(s string, onText func(string), onCSI func(params string, final byte), onESC func(ch byte)) {
	var b strings.Builder
	flush := func() {
		if b.Len() != 0 {
			onText(b.String())
			b.Reset()
		}
	}
	for _, r := range s {
		switch p.state {
		case termGround:
			switch {
			case r == '\x1b':
				flush()
				p.state = termEsc
			case r == '\n' || r == '\t' || r == '\r' || r == '\b':
				b.WriteRune(r)
			case r >= 0x20 && r != 0x7f:
				b.WriteRune(r)
			}
		case termEsc:
			switch r {
			case '[':
				p.paramLen = 0
				p.state = termCSI
			case ']':
				p.oscLen = 0
				p.oscDrop = false
				p.state = termOSC
			case 'P', '^', '_':
				p.state = termDCS
			default:
				// ESC + 单字节：D/M/E/7/8 交由此回调处理，其余（字符集选择等）丢弃。
				if onESC != nil {
					onESC(byte(r))
				}
				p.state = termGround
			}
		case termCSI:
			switch {
			case r == '\x1b':
				p.state = termEsc
			case r >= 0x30 && r <= 0x3f: // 参数字节（含 ? > = <）
				if p.paramLen == len(p.params) {
					p.paramLen = -1
				} else if p.paramLen >= 0 {
					p.params[p.paramLen] = byte(r)
					p.paramLen++
				}
			case r >= 0x20 && r <= 0x2f: // 中间字节
			case r >= 0x40 && r <= 0x7e: // 终结字节
				if onCSI != nil && p.paramLen >= 0 {
					onCSI(string(p.params[:p.paramLen]), byte(r))
				}
				p.state = termGround
			default:
				p.state = termGround // 非法字节：结束本次 CSI
			}
		case termOSC:
			switch r {
			case '\x07': // BEL 终结
				p.finishOSC()
				p.state = termGround
			case '\x1b':
				p.state = termOSCEsc
			default:
				p.appendOSC(r)
			}
		case termOSCEsc:
			if r == '\\' { // ST（ESC \）
				p.finishOSC()
				p.state = termGround
			} else if r == '\x1b' {
				p.state = termOSCEsc
			} else {
				p.appendOSC(r)
				p.state = termOSC
			}
		case termDCS:
			if r == '\x1b' {
				p.state = termDCSEsc
			}
		case termDCSEsc:
			if r == '\\' {
				p.state = termGround
			} else {
				p.state = termDCS
			}
		}
	}
	flush()
}

func (p *sshTermParser) appendOSC(r rune) {
	if p.oscDrop {
		return
	}
	if r < 0x20 || r > 0x7e {
		p.oscDrop = true
		return
	}
	if p.oscLen >= len(p.osc) {
		p.oscDrop = true
		return
	}
	p.osc[p.oscLen] = byte(r)
	p.oscLen++
}

func (p *sshTermParser) finishOSC() {
	if !p.oscDrop && p.oscLen > 0 && p.onOSC != nil {
		p.onOSC(string(p.osc[:p.oscLen]))
	}
	p.oscLen = 0
	p.oscDrop = false
}

// parseOSC7Path 解析标准 OSC 7（7;file://<hostname><percent-encoded-path>），
// 返回解码后的远端绝对路径；非 OSC 7 或格式非法返回空串。
func parseOSC7Path(payload string) string {
	if !strings.HasPrefix(payload, "7;") {
		return ""
	}
	raw := strings.TrimPrefix(payload, "7;")
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return ""
	}
	path := u.EscapedPath()
	if path == "" {
		return ""
	}
	decoded, err := url.PathUnescape(path)
	if err != nil {
		return ""
	}
	if !strings.HasPrefix(decoded, "/") {
		return ""
	}
	return decoded
}

// sanitizeTerminalOutput 无状态便捷入口（用于一次性字符串；跨包请用 sshTermParser）。
func sanitizeTerminalOutput(s string) string {
	p := sshTermParser{}
	return p.feed(s)
}

// sshTerminalPrompt 依据活动主机生成输入行提示符：root 用 #，普通用户用 $。
// 无主机时返回中性占位「$ 」。
func sshTerminalPrompt(host *sshHost) string {
	if host == nil {
		return "$ "
	}
	user := host.user
	if user == "" {
		user = "user"
	}
	hostName := host.host
	if hostName == "" {
		hostName = "host"
	}
	sym := "$"
	if user == "root" {
		sym = "#"
	}
	return user + "@" + hostName + ":~" + sym + " "
}
