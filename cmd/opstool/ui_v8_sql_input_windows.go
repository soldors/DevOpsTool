package main

import "unicode/utf16"

// composeTarget identifies a self-drawn input independently of its focus index.
type composeTarget struct {
	module               module
	field                action
	sqlID                int
	apiView              uint64
	sshID, sshGeneration int
}

func (d *nativeWindow) inputTarget() composeTarget {
	m := d.app.module
	switch m {
	case moduleSQL:
		if d.find.open && (d.focusAfterPaint.kind == "sql-find-input" || d.findBarFocused()) {
			return composeTarget{module: m, field: act("sql-find-input", "", 0), sqlID: d.sessionID()}
		}
	case moduleSSH:
		if d.sshTermFocused() {
			s := d.sshFocusedPaneSession()
			return composeTarget{module: m, field: act("ssh-term-focus", "", 0), sshID: s.id, sshGeneration: s.gen}
		}
	case moduleAPI:
		if d.app.api.authModal {
			return composeTarget{module: m, field: act("api-auth-field", "", d.app.api.authField), apiView: d.app.api.viewID}
		}
	}
	hit, ok := d.hits.focusRect(d.focusIndex)
	if !ok {
		return composeTarget{}
	}
	t := composeTarget{module: m, field: hit.action}
	switch hit.action.kind {
	case "sql-obj-search", "sql-find-input", "filter":
		if m != moduleSQL {
			return composeTarget{}
		}
		t.sqlID = d.sessionID()
	case "api-url", "api-body", "api-hkey", "api-hval", "api-pkey", "api-pval", "api-sidebar-search", "api-resp-find":
		if m != moduleAPI {
			return composeTarget{}
		}
		t.apiView = d.app.api.viewID
	case "ssh-input", "ssh-form-field":
		if m != moduleSSH {
			return composeTarget{}
		}
		if s := d.app.ssh.activeSession(); s != nil {
			t.sshID, t.sshGeneration = s.id, s.gen
		}
	case "trace-search", "audit-search", "inv-search":
	default:
		return composeTarget{}
	}
	return t
}

func (d *nativeWindow) beginInputComposition() bool {
	d.ime = imeState{target: d.inputTarget()}
	d.ime.active = d.ime.target.field.kind != ""
	return d.ime.active
}

func (d *nativeWindow) applyIMECommit(text string) bool {
	if text == "" || !d.ime.active || d.ime.target != d.inputTarget() {
		return false
	}
	// Consume the target before invoking input code, which can change focus.
	d.ime.active, d.ime.comp = false, ""
	units := utf16.Encode([]rune(text))
	d.ime.echo, d.ime.charEcho = units, units
	d.ime.high = 0
	if d.ime.target.field.kind == "ssh-term-focus" {
		return d.applyTextToFocus(text)
	}
	return d.applyTextToField(text)
}
