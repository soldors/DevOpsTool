package main

import (
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

var trackMouseEvent = user32.NewProc("TrackMouseEvent")

const (
	wmMouseLeave   = 0x02A3
	trackMouseExit = 0x00000002
)

type mouseTrackRequest struct {
	size, flags uint32
	hwnd        uintptr
	hoverTime   uint32
}

// hoverState tracks the rectangles actually used for hover visuals, including
// nested ones such as an asset row and its action buttons.
type hoverState struct {
	regions          []wapi.RECT
	x, y             int32
	active, tracking bool
}

func (h *hoverState) move(hwnd uintptr, x, y int32) {
	if !h.tracking {
		req := mouseTrackRequest{flags: trackMouseExit, hwnd: hwnd}
		req.size = uint32(unsafe.Sizeof(req))
		ok, _, _ := trackMouseEvent.Call(uintptr(unsafe.Pointer(&req)))
		h.tracking = ok != 0
	}
	if damage, changed := h.update(x, y, true); changed {
		invalidateRegion(hwnd, &damage)
	}
}

func (h *hoverState) leave(hwnd uintptr) {
	h.tracking = false
	if damage, changed := h.update(0, 0, false); changed {
		invalidateRegion(hwnd, &damage)
	}
}

func (h *hoverState) update(x, y int32, active bool) (wapi.RECT, bool) {
	var damage wapi.RECT
	if h.active == active && h.x == x && h.y == y {
		return damage, false
	}
	changed := false
	for _, r := range h.regions {
		was := h.active && inside(r, h.x, h.y)
		now := active && inside(r, x, y)
		if was == now {
			continue
		}
		if changed {
			damage.Left, damage.Top = min(damage.Left, r.Left), min(damage.Top, r.Top)
			damage.Right, damage.Bottom = max(damage.Right, r.Right), max(damage.Bottom, r.Bottom)
		} else {
			damage, changed = r, true
		}
	}
	h.x, h.y, h.active = x, y, active
	return damage, changed
}
