package main

// Effective read-only policy combines the app setting, connection default,
// and per-tab temporary unlock.

import (
	"opstool/internal/core/sqltext"
)

type EffectiveReadOnlyPolicy uint8

const (
	PolicyWritable EffectiveReadOnlyPolicy = iota
	PolicyDefaultReadOnly
	PolicyLockedReadOnly
)

func (p EffectiveReadOnlyPolicy) String() string {
	switch p {
	case PolicyWritable:
		return "writable"
	case PolicyLockedReadOnly:
		return "locked-read-only"
	default:
		return "default-read-only"
	}
}

// ResolveEffectiveReadOnly is the single policy decision used by execution,
// status text, and the procedure call entry.
func (d *nativeWindow) ResolveEffectiveReadOnly(s *session, rec connRecord) EffectiveReadOnlyPolicy {
	if d == nil || d.app == nil || rec.Locked {
		return PolicyLockedReadOnly
	}
	switch d.app.settings.ReadOnlyPolicy {
	case ReadOnlyForceLocked:
		return PolicyLockedReadOnly
	case ReadOnlyProtectionOff:
		return PolicyWritable
	}
	if s != nil && s.readOnlyOverride {
		return PolicyWritable
	}
	if !rec.ReadOnly {
		return PolicyWritable
	}
	return PolicyDefaultReadOnly
}

func (d *nativeWindow) readOnlyPolicyForSession(s *session) EffectiveReadOnlyPolicy {
	if s == nil {
		return PolicyLockedReadOnly
	}
	rec, ok := d.connections().Get(s.assetID)
	if !ok {
		return PolicyLockedReadOnly
	}
	return d.ResolveEffectiveReadOnly(s, rec)
}

// ToggleReadOnlyOverride temporarily unlocks the current tab. A globally
// locked profile can never be unlocked from the UI.
func (d *nativeWindow) ToggleReadOnlyOverride(s *session) bool {
	if s == nil {
		return false
	}
	rec, ok := d.connections().Get(s.assetID)
	if !ok {
		return false
	}
	if d.app.settings.ReadOnlyPolicy == ReadOnlyProtectionOff {
		d.setToast("应用只读保护已关闭，可在设置中恢复")
		return false
	}
	switch d.ResolveEffectiveReadOnly(s, rec) {
	case PolicyLockedReadOnly:
		d.setToast("当前配置强制锁定只读，无法临时解锁")
		return false
	case PolicyWritable:
		if rec.ReadOnly {
			s.readOnlyOverride = false
			d.setToast("已恢复默认只读")
		} else {
			d.setToast("该连接本身可写")
		}
	default:
		s.readOnlyOverride = true
		d.setToast("已临时解锁当前标签；执行写入/PL/SQL前请确认目标")
	}
	d.refreshConnectionStatusBar()
	d.invalidate()
	return true
}

func policyDeniedMessage(policy EffectiveReadOnlyPolicy) string {
	if policy == PolicyLockedReadOnly {
		return "当前连接被强制锁定只读，已拦截写入/PL/SQL；可生成脚本到新标签查看"
	}
	return "当前标签默认只读，已拦截写入/PL/SQL；可临时解锁当前标签或生成脚本到新标签"
}

func (d *nativeWindow) allowWriteSQL(s *session, sqlText, dialect string) bool {
	write, _ := sqltext.ClassifySQLWriteRisk(sqlText, dialect)
	if !write {
		return true
	}
	policy := d.readOnlyPolicyForSession(s)
	if policy == PolicyWritable {
		return true
	}
	d.setToast(policyDeniedMessage(policy))
	d.invalidate()
	return false
}

// executionTargetReadOnly applies the effective policy to a frozen target.
func (d *nativeWindow) executionTargetReadOnly(s *session, recReadOnly bool) bool {
	var rec connRecord
	rec.ReadOnly = recReadOnly
	if s != nil && d != nil && d.app != nil {
		if a := d.app.assetFor(s.assetID); a != nil {
			rec.Locked = a.policy == ReadOnlyForceLocked
		}
	}
	return d.ResolveEffectiveReadOnly(s, rec) != PolicyWritable
}

func savedAssetPolicy(readOnly, locked bool) ReadOnlyPolicy {
	if locked {
		return ReadOnlyForceLocked
	}
	if readOnly {
		return ReadOnlyDefaultReadOnly
	}
	return ReadOnlyDefaultWritable
}
func assetPermission(a asset) string {
	p := a.policy
	if p == "" {
		p = savedAssetPolicy(a.readOnly, false)
	}
	switch p {
	case ReadOnlyForceLocked:
		return "只读"
	case ReadOnlyDefaultReadOnly:
		return "确认可写"
	default:
		return "直接可写"
	}
}
