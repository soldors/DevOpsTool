package main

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
	state sshTermState
}

// feed 消费一段输出，返回应显示为文本的内容（已剔除全部转义序列）。
func (p *sshTermParser) feed(s string) string {
	return p.feedCSI(s, nil)
}

// feedCSI 同 feed，并把「原地生效」的 CSI（如 ESC[K、光标移动）回调给调用方。
// 私有模式（参数含 '?'，如 ?2004h）一律不回调，只吞掉。
func (p *sshTermParser) feedCSI(s string, onCSI func(params string, final byte)) string {
	return p.feedVT(s, onCSI, nil)
}

// feedVT 在 feedCSI 基础上增加 ESC 单字节回调（ESC D/M/E/7/8）。
func (p *sshTermParser) feedVT(s string, onCSI func(params string, final byte), onESC func(ch byte)) string {
	var b []rune
	var params []rune
	for _, r := range s {
		switch p.state {
		case termGround:
			switch {
			case r == '\x1b':
				p.state = termEsc
			case r == '\n' || r == '\t':
				b = append(b, r)
			case r == '\r':
				// 回车：忽略（避免覆盖已绘制行）。
			case r < 0x20 || r == 0x7f:
				// 其余 C0 控制字符丢弃。
			default:
				b = append(b, r)
			}
		case termEsc:
			switch r {
			case '[':
				p.state = termCSI
			case ']':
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
				params = params[:0]
				p.state = termEsc
			case r >= 0x30 && r <= 0x3f: // 参数字节（含 ? > = <）
				params = append(params, r)
			case r >= 0x20 && r <= 0x2f: // 中间字节
			case r >= 0x40 && r <= 0x7e: // 终结字节
				if onCSI != nil {
					onCSI(string(params), byte(r))
				}
				params = params[:0]
				p.state = termGround
			default:
				params = params[:0]
				p.state = termGround // 非法字节：结束本次 CSI
			}
		case termOSC:
			switch r {
			case '\x07': // BEL 终结
				p.state = termGround
			case '\x1b':
				p.state = termOSCEsc
			}
		case termOSCEsc:
			if r == '\\' { // ST（ESC \）
				p.state = termGround
			} else if r == '\x1b' {
				p.state = termOSCEsc
			} else {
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
	return string(b)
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
