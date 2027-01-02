package host

// Window-scoped keyboard shortcuts and deterministic conflict detection.
// - Combos use raw virtual keys. Letter input is normalized explicitly.
// - Conflict detection is per (Scope, normalized combo): conflicts are rejected
//   with *ShortcutConflictError and never overwrite the existing binding.
// - At dispatch time ONLY the active scope is consulted; one key press can never
//   fire two commands (registration rejects ambiguity and dispatch consumes once).
// - Each Window owns its own ShortcutTable in unexported input state: cross-window
//   bindings are completely independent.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/soldors/winui/internal/win32"
)

// ShortcutScope names a shortcut context (default window, overlay, modal or custom).
type ShortcutScope string

const (
	ShortcutScopeWindow  ShortcutScope = "window"
	ShortcutScopeOverlay ShortcutScope = "overlay"
	ShortcutScopeModal   ShortcutScope = "modal"
)

// ShortcutCombo identifies a Win32 virtual key plus modifiers. Use an
// uppercase letter constant or ShortcutLetter for user-entered letters.
type ShortcutCombo struct {
	Key              uint32
	Ctrl, Shift, Alt bool
}

// ShortcutLetter converts an ASCII letter to its virtual key, or zero for
// invalid input. Never fold raw VK codes: 'a' is VK_NUMPAD1, 't' is VK_F5.
func ShortcutLetter(letter rune) uint32 {
	if letter >= 'a' && letter <= 'z' {
		letter -= 'a' - 'A'
	}
	if letter < 'A' || letter > 'Z' {
		return 0
	}
	return uint32(letter)
}

// Valid reports whether Key is a usable non-modifier virtual key.
func (c ShortcutCombo) Valid() bool {
	if c.Key == 0 || c.Key > 254 {
		return false
	}
	// Bare modifier keys cannot themselves be shortcut chords.
	switch c.Key {
	case 0x10, 0x11, 0x12, 0xA0, 0xA1, 0xA2, 0xA3, 0xA4, 0xA5:
		return false
	}
	return true
}

// String returns a readable normalized chord label such as "Ctrl+Shift+K" or "F5".
func (c ShortcutCombo) String() string {
	parts := make([]string, 0, 4)
	if c.Ctrl {
		parts = append(parts, "Ctrl")
	}
	if c.Alt {
		parts = append(parts, "Alt")
	}
	if c.Shift {
		parts = append(parts, "Shift")
	}
	parts = append(parts, shortcutKeyName(c.Key))
	return strings.Join(parts, "+")
}

func shortcutKeyName(key uint32) string {
	switch key {
	case 8:
		return "Backspace"
	case 9:
		return "Tab"
	case 13:
		return "Enter"
	case 27:
		return "Esc"
	case 32:
		return "Space"
	case 33:
		return "PageUp"
	case 34:
		return "PageDown"
	case 35:
		return "End"
	case 36:
		return "Home"
	case 37:
		return "Left"
	case 38:
		return "Up"
	case 39:
		return "Right"
	case 40:
		return "Down"
	case 45:
		return "Insert"
	case 46:
		return "Delete"
	}
	if key >= 0x70 && key <= 0x87 {
		return "F" + strconv.Itoa(int(key-0x70+1))
	}
	if key >= 0x30 && key <= 0x39 || key >= 0x41 && key <= 0x5A {
		return string(rune(key))
	}
	return "VK" + strconv.Itoa(int(key))
}

func isFunctionVK(key uint32) bool { return key >= 0x70 && key <= 0x87 }

// ShortcutBinding binds a normalized combo in a scope to a single command activation.
type ShortcutBinding struct {
	Scope   ShortcutScope
	Combo   ShortcutCombo
	Label   string
	Target  WidgetID
	Command CommandID
}

type shortcutKey struct {
	scope            ShortcutScope
	key              uint32
	ctrl, shift, alt bool
}

func shortcutKeyOf(scope ShortcutScope, c ShortcutCombo) shortcutKey {
	if scope == "" {
		scope = ShortcutScopeWindow
	}
	return shortcutKey{scope: scope, key: c.Key, ctrl: c.Ctrl, shift: c.Shift, alt: c.Alt}
}

// ShortcutConflictError describes a rejected duplicate binding in the same scope.
type ShortcutConflictError struct {
	Scope                   ShortcutScope
	Combo                   ShortcutCombo
	ExistingLabel, NewLabel string
}

func (e *ShortcutConflictError) Error() string {
	if e == nil {
		return "shortcut conflict"
	}
	return fmt.Sprintf("shortcut conflict in scope %q on %s: existing %q conflicts with %q",
		string(e.Scope), e.Combo.String(), e.ExistingLabel, e.NewLabel)
}

// ShortcutTable holds scoped shortcut bindings. Zero value is ready to use.
type ShortcutTable struct {
	entries map[shortcutKey]ShortcutBinding
}

// Register adds a binding, or returns *ShortcutConflictError without replacing an
// existing different binding in the same scope. Re-registering the exact same
// Target+Command in the same scope is idempotent and updates Label. Missing Command
// or invalid modifier-only Combo returns an error.
func (t *ShortcutTable) Register(b ShortcutBinding) error {
	if t == nil {
		return fmt.Errorf("nil shortcut table")
	}
	if b.Command == 0 {
		return fmt.Errorf("shortcut %s command must be non-zero", b.Combo.String())
	}
	if !b.Combo.Valid() {
		return fmt.Errorf("invalid shortcut combo %s", b.Combo.String())
	}
	if b.Scope == "" {
		b.Scope = ShortcutScopeWindow
	}
	if t.entries == nil {
		t.entries = make(map[shortcutKey]ShortcutBinding, 8)
	}
	k := shortcutKeyOf(b.Scope, b.Combo)
	if old, exists := t.entries[k]; exists {
		if old.Command == b.Command && old.Target == b.Target {
			t.entries[k] = b
			return nil
		}
		return &ShortcutConflictError{
			Scope: k.scope, Combo: b.Combo,
			ExistingLabel: shortcutBindingLabel(old), NewLabel: shortcutBindingLabel(b),
		}
	}
	t.entries[k] = b
	return nil
}

func shortcutBindingLabel(b ShortcutBinding) string {
	if b.Label != "" {
		return b.Label
	}
	return fmt.Sprintf("cmd:%d", b.Command)
}

// Unregister removes one scoped binding (no-op when absent).
func (t *ShortcutTable) Unregister(scope ShortcutScope, c ShortcutCombo) {
	if t == nil || t.entries == nil {
		return
	}
	delete(t.entries, shortcutKeyOf(scope, c))
}

// ClearScope removes all bindings for scope (empty scope clears whole table).
func (t *ShortcutTable) ClearScope(scope ShortcutScope) {
	if t == nil || t.entries == nil {
		return
	}
	if scope == "" {
		clear(t.entries)
		return
	}
	for k := range t.entries {
		if k.scope == scope {
			delete(t.entries, k)
		}
	}
}

// Lookup resolves a binding within exactly one scope.
func (t *ShortcutTable) Lookup(scope ShortcutScope, c ShortcutCombo) (ShortcutBinding, bool) {
	if t == nil || t.entries == nil {
		return ShortcutBinding{}, false
	}
	b, ok := t.entries[shortcutKeyOf(scope, c)]
	return b, ok
}

// Bindings returns a value slice copy of bindings registered for scope.
func (t *ShortcutTable) Bindings(scope ShortcutScope) []ShortcutBinding {
	if t == nil || t.entries == nil {
		return nil
	}
	out := make([]ShortcutBinding, 0)
	for k, b := range t.entries {
		if scope == "" || k.scope == scope {
			out = append(out, b)
		}
	}
	return out
}

// ActiveShortcutScope returns the current input scope: overlay first, then modal
// (owned modal window or open dialog blocking owner), otherwise window scope.
func (w *Window) ActiveShortcutScope() ShortcutScope {
	if w == nil {
		return ShortcutScopeWindow
	}
	if w.overlay.view != nil {
		return ShortcutScopeOverlay
	}
	if w.modal() || w.dialog != nil {
		return ShortcutScopeModal
	}
	return ShortcutScopeWindow
}

// RegisterShortcut registers a shortcut on this window. Empty Scope registers into
// the current active scope. Conflict errors preserve existing bindings.
func (w *Window) RegisterShortcut(b ShortcutBinding) error {
	if w == nil {
		return fmt.Errorf("nil window")
	}
	if b.Scope == "" {
		b.Scope = w.ActiveShortcutScope()
	}
	return w.input.shortcuts.Register(b)
}

// UnregisterShortcut removes a window shortcut binding.
func (w *Window) UnregisterShortcut(scope ShortcutScope, c ShortcutCombo) {
	if w == nil {
		return
	}
	w.input.shortcuts.Unregister(scope, c)
}

// ClearShortcuts clears window shortcuts for scope (empty scope clears all scopes).
func (w *Window) ClearShortcuts(scope ShortcutScope) {
	if w == nil {
		return
	}
	w.input.shortcuts.ClearScope(scope)
}

// DispatchShortcut resolves and activates at most one binding in the current active
// scope. Non-active scopes are never consulted. Returns true iff a command fired.
func (w *Window) DispatchShortcut(c ShortcutCombo) bool {
	return w.routeShortcut(c, false)
}

func (w *Window) routeShortcut(c ShortcutCombo, repeat bool) bool {
	if w == nil || w.hwnd == 0 || w.view == nil || w.choosingFile || w.input.sessionSuspended || w.dialog != nil {
		return false
	}
	b, ok := w.input.shortcuts.Lookup(w.ActiveShortcutScope(), c)
	if !ok || b.Command == 0 {
		return false
	}
	if repeat {
		return true
	}
	prev := w.input.activation
	w.input.activation = Activation{Ctrl: b.Combo.Ctrl, Shift: b.Combo.Shift}
	defer func() { w.input.activation = prev }()
	w.view.Activate(w, b.Target, b.Command)
	w.Invalidate()
	return true
}

// handleShortcutKey consumes registered chords (including repeats) before
// modifier or function chords. Plain unmodified character/navigation keys never enter
// shortcut dispatch so text input and normal navigation are untouched.
func (w *Window) handleShortcutKey(wp, lp uintptr) bool {
	if len(w.input.shortcuts.entries) == 0 {
		return false
	}
	ctrl, shift, alt := win32.Control(), win32.Shift(), lp&(1<<29) != 0 || win32.Alt()
	if !ctrl && !alt && !isFunctionVK(uint32(wp)) {
		return false
	}
	for _, slot := range w.children {
		if slot.composing {
			return false
		}
	}
	return w.routeShortcut(ShortcutCombo{Key: uint32(wp), Ctrl: ctrl, Shift: shift, Alt: alt}, lp&(1<<30) != 0)
}
