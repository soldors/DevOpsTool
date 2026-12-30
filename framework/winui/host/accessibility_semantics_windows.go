package host

import (
	"github.com/soldors/winui/gfx"
)

// AccessibilityRole is an explicit coarse role for custom-drawn semantic nodes.
type AccessibilityRole string

const (
	AccessibilityRoleButton   AccessibilityRole = "button"
	AccessibilityRoleText     AccessibilityRole = "text"
	AccessibilityRoleLabel    AccessibilityRole = "label"
	AccessibilityRoleCheckBox AccessibilityRole = "check-box"
	AccessibilityRoleRadio    AccessibilityRole = "radio-button"
	AccessibilityRoleTab      AccessibilityRole = "tab"
	AccessibilityRoleListItem AccessibilityRole = "list-item"
	AccessibilityRoleStatus   AccessibilityRole = "status"
	AccessibilityRoleGroup    AccessibilityRole = "group"
)

// AccessibilityNode describes one custom-drawn visible node published by a view.
// Rect is in current-frame physical client pixels (already scaled via f.Px by
// the view; never logical DIP). Name must be an explicit accessible label and
// must never be copied from Edit.Value, password, IME pre-edit, clipboard,
// file path or business record fields.
type AccessibilityNode struct {
	ID      WidgetID
	Role    AccessibilityRole
	Name    string
	Enabled bool
	Rect    gfx.Rect
}

// AccessibilityContent is returned by the optional AccessibilityView interface.
// Host copies values immediately; it never retains Nodes slice or Frame refs.
type AccessibilityContent struct {
	WindowName string
	Enabled    bool
	Nodes      []AccessibilityNode
}

// AccessibilityView is the optional opt-in interface for read-only accessibility.
//
// Existing View interface and Options zero value are unchanged: a View that does
// not implement AccessibilityView has NO semantics or UIA provider and never
// allocates per-frame semantic state. Implementing this method explicitly
// enables per-window immutable snapshots and root WM_GETOBJECT handling.
type AccessibilityView interface {
	AccessibilityContent() AccessibilityContent
}

// AccessibilityNodeSnapshot is an immutable published node value snapshot.
// ScreenRect is clipped screen physical pixels; Focused reflects the current frame.
type AccessibilityNodeSnapshot struct {
	ID         WidgetID
	Role       AccessibilityRole
	Name       string
	Enabled    bool
	Focused    bool
	ScreenRect gfx.Rect
}

// AccessibilitySnapshot is an immutable value snapshot for one window.
type AccessibilitySnapshot struct {
	WindowName string
	Enabled    bool
	Focused    bool
	Nodes      []AccessibilityNodeSnapshot
}

// AccessibilitySnapshot returns a deep-enough value copy (fresh Nodes slice)
// of the current frame's published semantic snapshot. ok is false when the
// window has no enabled semantics, is hidden/minimized, or was destroyed.
func (w *Window) AccessibilitySnapshot() (AccessibilitySnapshot, bool) {
	if w == nil || w.a11y == nil {
		return AccessibilitySnapshot{}, false
	}
	p := w.a11y.snapshot.Load()
	if p == nil {
		return AccessibilitySnapshot{}, false
	}
	out := *p
	out.Nodes = append([]AccessibilityNodeSnapshot(nil), p.Nodes...)
	return out, true
}

type a11yBuildInput struct {
	WindowName string
	Enabled    bool
	Focused    bool
	Nodes      []AccessibilityNode

	// Mounted native child WidgetIDs (native EDITs are served by the system).
	NativeChildIDs []WidgetID
	// ClientRect and ClipRect are physical client coordinates.
	ClientRect  gfx.Rect
	ClipRect    gfx.Rect
	HasOverlay  bool
	OverlayRect gfx.Rect
	FocusID     WidgetID
	// Screen origin of client (0,0) in screen physical pixels.
	OriginX, OriginY int32
}

func a11yIntersect(a, b gfx.Rect) gfx.Rect {
	l, t := max(a.Left, b.Left), max(a.Top, b.Top)
	r, bt := min(a.Right, b.Right), min(a.Bottom, b.Bottom)
	if r <= l || bt <= t {
		return gfx.Rect{}
	}
	return gfx.Rect{Left: l, Top: t, Right: r, Bottom: bt}
}

func a11yRectEmpty(r gfx.Rect) bool { return r.Left >= r.Right || r.Top >= r.Bottom }

func a11yContainsInt32Rect(r gfx.Rect, x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

// buildAccessibilitySnapshot constructs an immutable value snapshot from
// already-extracted current-frame values. Pure Go (no Win32 or UI object refs).
func buildAccessibilitySnapshot(in a11yBuildInput) *AccessibilitySnapshot {
	enabled := in.Enabled
	name := in.WindowName
	out := &AccessibilitySnapshot{
		WindowName: name,
		Enabled:    enabled,
		Focused:    enabled && in.Focused,
	}

	excludedNative := make(map[WidgetID]struct{}, len(in.NativeChildIDs))
	for _, id := range in.NativeChildIDs {
		excludedNative[id] = struct{}{}
	}
	seen := make(map[WidgetID]struct{}, len(in.Nodes))
	clip := a11yIntersect(in.ClipRect, in.ClientRect)

	// Pre-size only for enabled nodes actually visible; value slice allocated fresh.
	out.Nodes = make([]AccessibilityNodeSnapshot, 0, len(in.Nodes))
	for _, n := range in.Nodes {
		if n.ID == 0 {
			continue
		}
		if _, ok := seen[n.ID]; ok {
			continue // duplicate WidgetID: first published entry wins deterministically
		}
		if _, native := excludedNative[n.ID]; native {
			continue // native EDIT / child has system accessibility; never duplicate
		}
		seen[n.ID] = struct{}{}

		vis := a11yIntersect(n.Rect, clip)
		if a11yRectEmpty(vis) {
			continue // fully outside current clip/viewport (unmounted or scrolled out)
		}
		if in.HasOverlay && !a11yRectEmpty(a11yIntersect(vis, in.OverlayRect)) {
			continue // occluded by active overlay: excluded until overlay closes
		}
		// Geometry uses physical screen translation only (no second DPI scale).
		sr := gfx.Rect{
			Left:   int32(int64(vis.Left) + int64(in.OriginX)),
			Top:    int32(int64(vis.Top) + int64(in.OriginY)),
			Right:  int32(int64(vis.Right) + int64(in.OriginX)),
			Bottom: int32(int64(vis.Bottom) + int64(in.OriginY)),
		}
		focused := enabled && n.Enabled && in.FocusID != 0 && n.ID == in.FocusID
		out.Nodes = append(out.Nodes, AccessibilityNodeSnapshot{
			ID: n.ID, Role: n.Role, Name: n.Name,
			Enabled: enabled && n.Enabled, Focused: focused, ScreenRect: sr,
		})
	}
	return out
}
