package main

// ssh_snippet_template_windows.go · SSH 命令片段模板解析与执行编排。
//
// 模板仅支持 {{name}} 与 {{name:default}} 两种占位符；名称限定为
// Unicode 字母/数字/下划线（首字符不能是数字）。无法识别的写法、未闭合的
// {{ 以及普通花括号均按字面文本保留。重复出现的变量按首次出现顺序去重，
// 默认值取自首次出现的位置；展开时替换所有同名占位符。

import (
	"strings"
	"unicode"
)

// sshSnippetVar 是模板中的一个唯一变量。
type sshSnippetVar struct {
	Name    string
	Default string
}

type sshSnippetPart struct {
	literal string
	name    string
	def     string
	isVar   bool
}

func sshSnippetValidVarName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if r != '_' && !unicode.IsLetter(r) {
				return false
			}
			continue
		}
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// sshSnippetTemplateParts 把模板拆成字面量与变量片段。无法识别的 "{{"
// 保留为字面量并继续向后扫描，因此 "{{bad-name}}" 等未知语法不会丢失。
func sshSnippetTemplateParts(src string) (parts []sshSnippetPart, vars []sshSnippetVar) {
	seen := map[string]bool{}
	addLiteral := func(s string) {
		if s == "" {
			return
		}
		if n := len(parts); n > 0 && !parts[n-1].isVar {
			parts[n-1].literal += s
			return
		}
		parts = append(parts, sshSnippetPart{literal: s})
	}
	for i := 0; i < len(src); {
		open := strings.Index(src[i:], "{{")
		if open < 0 {
			addLiteral(src[i:])
			break
		}
		open += i
		addLiteral(src[i:open])
		rest := src[open+2:]
		closeAt := strings.Index(rest, "}}")
		if closeAt < 0 {
			addLiteral(src[open:])
			break
		}
		inner := rest[:closeAt]
		name, def, hasColon := inner, "", false
		if colon := strings.IndexByte(inner, ':'); colon >= 0 {
			name, def, hasColon = inner[:colon], inner[colon+1:], true
		}
		name = strings.TrimSpace(name)
		_ = hasColon
		if !sshSnippetValidVarName(name) {
			// 未知语法：只消费 "{{"，后续字符仍可能组成合法占位符。
			addLiteral("{{")
			i = open + 2
			continue
		}
		parts = append(parts, sshSnippetPart{name: name, def: def, isVar: true})
		if !seen[name] {
			seen[name] = true
			vars = append(vars, sshSnippetVar{Name: name, Default: def})
		}
		i = open + 2 + closeAt + 2
	}
	if len(parts) == 0 && src != "" {
		parts = append(parts, sshSnippetPart{literal: src})
	}
	return parts, vars
}

// sshSnippetParseTemplate 返回去重后的模板变量列表。
func sshSnippetParseTemplate(src string) []sshSnippetVar {
	_, vars := sshSnippetTemplateParts(src)
	return vars
}

// sshSnippetHasVars 报告模板是否包含可替换变量。
func sshSnippetHasVars(src string) bool {
	return len(sshSnippetParseTemplate(src)) > 0
}

// sshSnippetExpandTemplate 用 values 展开模板；values 中缺少的变量回落到
// 模板默认值。未识别语法与普通文本原样保留。
func sshSnippetExpandTemplate(src string, values map[string]string) string {
	parts, _ := sshSnippetTemplateParts(src)
	var b strings.Builder
	for _, part := range parts {
		if !part.isVar {
			b.WriteString(part.literal)
			continue
		}
		if value, ok := values[part.name]; ok {
			b.WriteString(value)
		} else {
			b.WriteString(part.def)
		}
	}
	return b.String()
}

// sshSnippetPreviewTemplate 用模板默认值生成展开预览。
func sshSnippetPreviewTemplate(src string) string {
	parts, _ := sshSnippetTemplateParts(src)
	values := map[string]string{}
	for _, part := range parts {
		if part.isVar {
			if _, ok := values[part.name]; !ok {
				values[part.name] = part.def
			}
		}
	}
	return sshSnippetExpandTemplate(src, values)
}

// sshSnippetSessionProd 报告会话对应主机是否为生产环境。
func (d *nativeWindow) sshSnippetSessionProd(sess *sshSession) bool {
	if d == nil || sess == nil {
		return false
	}
	return d.sshBroadcastSessionIsProd(sess)
}

// sshSnippetSend 把展开后的命令发送到终端。execute=true 时追加回车并在
// 生产环境先走共用确认框（默认取消）；否则只填充不执行。没有可用终端时
// 退回剪贴板并提示。
func (d *nativeWindow) sshSnippetSend(sess *sshSession, command string, execute bool) {
	if sess == nil || sess.status != sshConnected {
		d.sshCopy(command, "已复制命令片段")
		return
	}
	pin := pinSSH(sess)
	write := func() {
		if pin.resolve(d) == nil {
			d.setToast("原会话已改变，未发送")
			return
		}
		d.sshTermFocusViewport(sess)
		payload := command
		if execute {
			payload += "\r"
		}
		d.sshWriteToSession(sess, []byte(payload))
	}
	if (execute || strings.ContainsAny(command, "\r\n")) && d.sshSnippetSessionProd(sess) {
		target := "目标主机"
		if host := d.sshHostByID(sess.hostID); host != nil {
			target = host.name + "（" + sshDisplayAddress(*host) + "）"
		}
		d.showConfirmWith("生产环境执行命令", target+"属于生产环境，确认执行？\n"+sshBroadcastPreview(command), "执行", write)
		return
	}
	write()
}

// useSSHSnippetTemplate 是片段调用的统一入口：无变量保持原有行为；有变量
// 打开变量填写弹窗。
func (d *nativeWindow) useSSHSnippetTemplate(item *sshSnippet) {
	if item == nil {
		return
	}
	// 拷贝一份，避免弹窗/确认期间切片变更导致悬空引用。
	snippet := *item
	sess := d.app.ssh.activeSession()
	if sess != nil && sess.status != sshConnected {
		sess = nil
	}
	vars := sshSnippetParseTemplate(snippet.Command)
	if len(vars) == 0 {
		d.sshSnippetSend(sess, snippet.Command, snippet.AutoEnter)
		return
	}
	d.openSSHSnippetVarsModal(snippet, sess)
}

// 确认前后必须是同一个终端连接，不能仅按活动页签或主机名重新定位。
type sshTargetPin struct {
	id, gen       int
	host, backend string
}

func pinSSH(s *sshSession) sshTargetPin {
	if s == nil {
		return sshTargetPin{}
	}
	return sshTargetPin{s.id, s.gen, s.hostID, s.sshID}
}
func (p sshTargetPin) resolve(d *nativeWindow) *sshSession {
	s := d.sshSessionByID(p.id)
	if s == nil || s.status != sshConnected || pinSSH(s) != p || !d.sshTargetCurrent(s) {
		return nil
	}
	return s
}

func (d *nativeWindow) sshTargetCurrent(s *sshSession) bool {
	h := d.sshHostByID(s.hostID)
	if h == nil {
		return false
	}
	old := s.connectedHost
	return old.id == "" || (old.id == h.id && old.host == h.host && old.port == h.port && old.user == h.user && old.JumpHostID == h.JumpHostID)
}
