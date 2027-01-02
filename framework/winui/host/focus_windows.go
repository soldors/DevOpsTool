package host

// Directional and linear focus navigation plus session (lock/RDP) recovery.
// Priorities preserved: IME composition and focused native EDITs, overlays,
// modal/dialog windows, then custom drawn focus regions. Spatial focus never wraps
// at boundaries; linear MoveFocus(FocusNext/FocusPrevious) wraps like Tab.

import (
	"github.com/soldors/winui/internal/win32"
)

// FocusDirection selects linear (Tab-like) or spatial movement.
type FocusDirection uint8

const (
	FocusNext FocusDirection = iota + 1
	FocusPrevious
	FocusLeft
	FocusRight
	FocusUp
	FocusDown
)

type focusCandidate struct {
	who target
	cx  int64
	cy  int64
	r   rectShape
}

type rectShape struct{ l, t, r, b int32 }

func focusAbs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (w *Window) focusCandidates() []focusCandidate {
	client := win32.Client(w.hwnd)
	out := make([]focusCandidate, 0, len(w.input.regions))
	seen := make(map[uint64]bool, len(w.input.regions))
	for _, rg := range w.input.regions {
		id := rg.who.id
		if id == 0 || seen[uint64(id)] {
			continue
		}
		seen[uint64(id)] = true
		if cs := w.children[id]; cs != nil && (!cs.visible || cs.parked) {
			continue
		}
		rc := intersect(rg.rect, client)
		if rc.Right <= rc.Left || rc.Top >= rc.Bottom {
			continue
		}
		cx := int64(rc.Left) + int64(rc.Right-rc.Left)/2
		cy := int64(rc.Top) + int64(rc.Bottom-rc.Top)/2
		if w.overlay.view != nil {
			ov := w.overlay.bounds
			if cx < int64(ov.Left) || cx >= int64(ov.Right) || cy < int64(ov.Top) || cy >= int64(ov.Bottom) {
				continue
			}
		}
		out = append(out, focusCandidate{
			who: rg.who, cx: cx, cy: cy,
			r: rectShape{l: rc.Left, t: rc.Top, r: rc.Right, b: rc.Bottom},
		})
	}
	return out
}

// MoveFocus moves keyboard focus among currently focusable controls, skipping
// disabled (unregistered), removed, offscreen or parked native edits. Overlays and
// modal state limit candidates to the active scope. Returns true iff focus moved
// (or focused an already valid target). Never calls View.Activate.
func (w *Window) MoveFocus(dir FocusDirection) bool {
	if w == nil || w.hwnd == 0 || w.view == nil || w.dialog != nil || w.choosingFile || w.input.sessionSuspended {
		return false
	}
	// Use the latest committed frame's regions; never re-enter win32.Update/wmPaint
	// from inside keyboard message handling.
	cands := w.focusCandidates()
	n := len(cands)
	if n == 0 {
		return false
	}
	curID := w.input.focus.id
	switch dir {
	case FocusNext, FocusPrevious:
		idx := -1
		for i := range cands {
			if cands[i].who.id == curID {
				idx = i
				break
			}
		}
		var next int
		if dir == FocusNext {
			if idx < 0 {
				next = 0
			} else {
				next = (idx + 1) % n
			}
		} else {
			if idx < 0 {
				next = n - 1
			} else {
				next = (idx - 1 + n) % n
			}
		}
		w.applyFocusTarget(cands[next].who)
		return true
	case FocusLeft, FocusRight, FocusUp, FocusDown:
		var best int = -1
		bestScore := int64(0)
		var curX, curY int64
		hasCur := false
		for i := range cands {
			if cands[i].who.id == curID && curID != 0 {
				curX, curY = cands[i].cx, cands[i].cy
				hasCur = true
				break
			}
		}
		if !hasCur {
			// Start spatial navigation from the nearest sensible entry (first candidate).
			w.applyFocusTarget(cands[0].who)
			return true
		}
		for i := range cands {
			c := cands[i]
			if c.who.id == curID {
				continue
			}
			var primary, cross int32
			switch dir {
			case FocusLeft:
				if c.cx >= curX {
					continue
				}
				primary = int32(curX - c.cx)
				cross = focusAbs32(int32(c.cy - curY))
			case FocusRight:
				if c.cx <= curX {
					continue
				}
				primary = int32(c.cx - curX)
				cross = focusAbs32(int32(c.cy - curY))
			case FocusUp:
				if c.cy >= curY {
					continue
				}
				primary = int32(curY - c.cy)
				cross = focusAbs32(int32(c.cx - curX))
			case FocusDown:
				if c.cy <= curY {
					continue
				}
				primary = int32(c.cy - curY)
				cross = focusAbs32(int32(c.cx - curX))
			}
			// Primary axis distance plus cross-axis alignment penalty.
			score := int64(primary) + 2*int64(cross)
			if best < 0 || score < bestScore {
				best = i
				bestScore = score
			}
		}
		if best < 0 {
			return false
		}
		w.applyFocusTarget(cands[best].who)
		return true
	default:
		return false
	}
}

func (w *Window) applyFocusTarget(t target) {
	w.input.focus = t
	w.focusTarget()
	w.Invalidate()
}

// SessionEvent models a Windows session notification code (matches WTS codes).
// Tests inject these via HandleSessionEvent or WM_WTSSESSION_CHANGE messages on an
// isolated desktop; the host never locks/unlocks or disconnects a real session.
type SessionEvent uint32

const (
	SessionEventConsoleConnect    SessionEvent = 1
	SessionEventConsoleDisconnect SessionEvent = 2
	SessionEventRemoteConnect     SessionEvent = 3
	SessionEventRemoteDisconnect  SessionEvent = 4
	SessionEventLock              SessionEvent = 7
	SessionEventUnlock            SessionEvent = 8
)

// HandleSessionEvent applies session lock/unlock or RDP disconnect/reconnect handling.
//   - On lock/disconnect: pointer presses are canceled, native IME pre-edit buffers are
//     frozen back to last committed text WITHOUT committing pre-edit or writing to
//     ReadOnly HWNDs, and the prior focus target is remembered.
//   - On unlock/reconnect: suspension clears and focus is restored ONLY when this window
//     is already the active window (never stealing foreground from another application)
//     and only to targets that still exist and are visible/unparked.
//
// Returns true when the event code was recognized and handled.
func (w *Window) HandleSessionEvent(ev SessionEvent) bool {
	if w == nil {
		return false
	}
	return w.handleSessionEventCode(uint32(ev))
}

// SessionSuspended reports whether session lock/disconnect input suspension is active.
func (w *Window) SessionSuspended() bool {
	return w != nil && w.input.sessionSuspended
}

func (w *Window) handleSessionEventCode(code uint32) bool {
	s := &w.input
	switch SessionEvent(code) {
	case SessionEventLock, SessionEventRemoteDisconnect, SessionEventConsoleDisconnect:
		if SessionEvent(code) == SessionEventLock {
			s.sessionLocked = true
		} else {
			s.sessionDisconnected = true
		}
		if s.sessionSuspended {
			return true
		}
		if s.focus.id != 0 {
			s.sessionSavedFocus = s.focus
		}
		s.sessionSuspended = true
		w.cancelPress()
		for _, slot := range w.children {
			if slot == nil || !slot.composing {
				continue
			}
			wasWriting := slot.writing
			slot.writing = true
			win32.CancelIME(slot.hwnd)
			slot.composing = false
			if !slot.mode.ReadOnly && win32.ControlText(slot.hwnd) != slot.last {
				win32.SetText(slot.hwnd, slot.last)
			}
			slot.writing = wasWriting
		}
		w.Invalidate()
		return true
	case SessionEventUnlock, SessionEventRemoteConnect, SessionEventConsoleConnect:
		if SessionEvent(code) == SessionEventUnlock {
			s.sessionLocked = false
		} else {
			s.sessionDisconnected = false
		}
		if s.sessionLocked || s.sessionDisconnected {
			return true
		}
		was := s.sessionSuspended
		s.sessionSuspended = false
		w.Invalidate()
		if !was {
			return true
		}
		saved := s.sessionSavedFocus
		s.sessionSavedFocus = target{}
		// Only restore when this window is already active; never steal foreground.
		if w.hwnd == 0 || win32.Active() != w.hwnd || saved.id == 0 || w.dialog != nil || w.choosingFile || w.overlay.view != nil {
			return true
		}
		if cs := w.children[saved.id]; cs != nil && cs.edit != nil {
			if cs.visible && !cs.parked && cs.mounted {
				s.focus = target{id: saved.id}
				win32.SetFocus(cs.hwnd)
				w.Invalidate()
			}
			return true
		}
		if !w.drawing {
			w.Invalidate()
			win32.Update(w.hwnd)
		}
		for _, rg := range w.input.regions {
			if rg.who.id == saved.id {
				s.focus = rg.who
				w.focusTarget()
				w.Invalidate()
				break
			}
		}
		return true
	default:
		return false
	}
}
