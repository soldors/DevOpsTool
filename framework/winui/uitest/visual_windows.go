//go:build windows

package uitest

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// P28 visual and layout assertions.
//
// Coordinates are top-left based, physical pixels or DIP according to
// VisualScene.Units. Every VisualRect is half-open:
// [Left, Right) x [Top, Bottom). Two rectangles that only share an edge are
// adjacent, not overlapping. Images attached to a scene use the same
// coordinate origin as VisualScene.Bounds at 1:1 scale.

// VisualUnits declares the coordinate unit of every rectangle in a scene.
type VisualUnits string

const (
	VisualPixels VisualUnits = "physical-pixel"
	VisualDIP    VisualUnits = "dip"
)

// VisualRect is a half-open rectangle: [Left, Right) x [Top, Bottom).
type VisualRect struct {
	Left   int32 `json:"left"`
	Top    int32 `json:"top"`
	Right  int32 `json:"right"`
	Bottom int32 `json:"bottom"`
}

func (r VisualRect) Valid() bool { return r.Right > r.Left && r.Bottom > r.Top }

func (r VisualRect) Width() int32 { return r.Right - r.Left }

func (r VisualRect) Height() int32 { return r.Bottom - r.Top }

// IsZero reports whether every coordinate is zero (the default "inherit clip").
func (r VisualRect) IsZero() bool { return r == VisualRect{} }

func (r VisualRect) Contains(x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

// Intersect returns the positive-area intersection of two half-open rects.
func (r VisualRect) Intersect(other VisualRect) VisualRect {
	out := VisualRect{
		Left:   max(r.Left, other.Left),
		Top:    max(r.Top, other.Top),
		Right:  min(r.Right, other.Right),
		Bottom: min(r.Bottom, other.Bottom),
	}
	if !out.Valid() {
		return VisualRect{}
	}
	return out
}

// Intersects reports a positive-area overlap. Edge-touching is adjacent.
func (r VisualRect) Intersects(other VisualRect) bool {
	return r.Valid() && other.Valid() && r.Intersect(other).Valid()
}

// Inside reports whether r lies completely inside outer, endpoints included
// as half-open bounds. Edge-touching is inside.
func (r VisualRect) Inside(outer VisualRect) bool {
	return r.Valid() && outer.Valid() && r.Left >= outer.Left && r.Top >= outer.Top &&
		r.Right <= outer.Right && r.Bottom <= outer.Bottom
}

func (r VisualRect) String() string {
	return fmt.Sprintf("[%d,%d)-[%d,%d)", r.Left, r.Top, r.Right, r.Bottom)
}

type VisualPoint struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

// VisualDipToPixels matches the WinUI rounded DPI conversion used by host.Frame.Px.
func VisualDipToPixels(dip, dpi int32) int32 {
	if dip >= 0 {
		return (dip*dpi + 48) / 96
	}
	return -((-dip*dpi + 48) / 96)
}

// VisualContainer describes a parent region and whether it clips descendants.
type VisualContainer struct {
	ID     string     `json:"id"`
	Parent string     `json:"parent,omitempty"`
	Bounds VisualRect `json:"bounds"`
	Clip   bool       `json:"clip"`
}

// VisualNode is one explicit layout assertion item: a stable control ID,
// parent region, logical layout rect, visibility and clipping/overlap policy.
type VisualNode struct {
	ID        string     `json:"id"`
	Parent    string     `json:"parent,omitempty"`
	Kind      string     `json:"kind,omitempty"`
	Layout    VisualRect `json:"layout"`
	Clip      VisualRect `json:"clip,omitempty"`
	Visible   bool       `json:"visible"`
	Required  bool       `json:"required,omitempty"`
	AllowClip bool       `json:"allow_clip,omitempty"`
}

// VisualOverlap is an explicit overlap policy. Policy names the permitted
// relation, for example "overlay", "tooltip", "shadow", "icon-overlay" or
// "decoration"; A and B are control IDs. The pair is order-independent.
type VisualOverlap struct {
	A      string `json:"a"`
	B      string `json:"b"`
	Policy string `json:"policy"`
	Reason string `json:"reason,omitempty"`
}

// VisualMinGap requires at least Min scene units between two visible controls.
// Gap is the edge separation (negative penetration when overlapping).
type VisualMinGap struct {
	A   string `json:"a"`
	B   string `json:"b"`
	Min int32  `json:"min"`
}

// VisualTextPolicy controls how truncation is treated.
type VisualTextPolicy string

const (
	// VisualTextRequired (the zero value) requires the measured text to fit
	// without clipping or ellipsis.
	VisualTextRequired VisualTextPolicy = ""
	// VisualTextEllipsis explicitly allows truncation only when an ellipsis
	// marker is declared on the probe.
	VisualTextEllipsis VisualTextPolicy = "ellipsis"
)

// VisualTextMetrics must come from a real font measurement (for example
// gfx.Font.MeasureText or gfx.Font.WrappedHeight), in the scene's unit.
type VisualTextMetrics struct {
	Width  int32  `json:"width"`
	Height int32  `json:"height"`
	Lines  int32  `json:"lines,omitempty"`
	Source string `json:"source"`
}

// VisualTextProbe cross-checks real font metrics against a text rectangle
// and its effective clip. Pixels attached to the scene are checked separately
// with VisualContrastProbe and/or VisualCompareRegion.
type VisualTextProbe struct {
	ID        string            `json:"id"`
	ControlID string            `json:"control_id"`
	Text      string            `json:"text"`
	Rect      VisualRect        `json:"rect"`
	Clip      VisualRect        `json:"clip,omitempty"`
	Wrapped   bool              `json:"wrapped,omitempty"`
	Measured  VisualTextMetrics `json:"measured"`
	Policy    VisualTextPolicy  `json:"policy,omitempty"`
	Ellipsis  string            `json:"ellipsis,omitempty"`
}

// VisualContrastProbe checks actual rendered pixels for full-coverage ink and
// computes contrast from that solid foreground/background pair. Anti-aliased
// edge pixels do not count as solid ink. Kind "text" uses the theme threshold
// 4.5:1 by default; "graphic" (controls, important icons, checkmarks) uses 3:1.
// A larger MinRatio may be requested; a smaller value is rejected.
type VisualContrastProbe struct {
	ID                  string     `json:"id"`
	ControlID           string     `json:"control_id"`
	Kind                string     `json:"kind"`
	Rect                VisualRect `json:"rect"`
	Foreground          uint32     `json:"foreground"`
	Background          uint32     `json:"background"`
	MinRatio            float64    `json:"min_ratio,omitempty"`
	MinSolidPixels      int        `json:"min_solid_pixels,omitempty"`
	MinBackgroundPixels int        `json:"min_background_pixels,omitempty"`
}

// VisualHitTarget is an actual enabled hit target rectangle in topmost order
// (later entries win when rectangles overlap).
type VisualHitTarget struct {
	ControlID string     `json:"control_id"`
	Rect      VisualRect `json:"rect"`
	Disabled  bool       `json:"disabled,omitempty"`
}

// VisualHitProbe asserts the hit target at Point. WantControl empty means no
// enabled target may be hit. Points on the right/bottom edge miss half-open rects.
type VisualHitProbe struct {
	Name        string      `json:"name"`
	Point       VisualPoint `json:"point"`
	WantControl string      `json:"want_control,omitempty"`
}

// VisualCompareRegion limits optional baseline comparison to an agreed region
// of the same-environment variant. MaxDifferentPixels defaults to zero.
type VisualCompareRegion struct {
	ID                 string     `json:"id"`
	ControlID          string     `json:"control_id"`
	Rect               VisualRect `json:"rect"`
	MaxDifferentPixels int        `json:"max_different_pixels,omitempty"`
}

// VisualScene is a self-contained visual assertion input.
type VisualScene struct {
	Name           string                `json:"name"`
	Units          VisualUnits           `json:"units"`
	DPI            int32                 `json:"dpi"`
	Theme          string                `json:"theme"`
	Accent         string                `json:"accent,omitempty"`
	Bounds         VisualRect            `json:"bounds"`
	Containers     []VisualContainer     `json:"containers,omitempty"`
	Nodes          []VisualNode          `json:"nodes,omitempty"`
	AllowOverlaps  []VisualOverlap       `json:"allow_overlaps,omitempty"`
	MinGaps        []VisualMinGap        `json:"min_gaps,omitempty"`
	Texts          []VisualTextProbe     `json:"texts,omitempty"`
	Contrasts      []VisualContrastProbe `json:"contrasts,omitempty"`
	HitTargets     []VisualHitTarget     `json:"hit_targets,omitempty"`
	HitProbes      []VisualHitProbe      `json:"hit_probes,omitempty"`
	Pixels         image.Image           `json:"-"`
	Baseline       image.Image           `json:"-"`
	CompareRegions []VisualCompareRegion `json:"compare_regions,omitempty"`
}

// Defect kinds are stable strings consumed by tests and reports.
const (
	VisualDefectOverlap        = "overlap"
	VisualDefectOutOfBounds    = "out_of_bounds"
	VisualDefectMinGap         = "min_gap"
	VisualDefectHit            = "hit_misalignment"
	VisualDefectTextTruncated  = "text_truncated"
	VisualDefectContrast       = "contrast"
	VisualDefectMissing        = "missing_control"
	VisualDefectUnexpectedClip = "unexpected_clip"
	VisualDefectPixelDiff      = "pixel_diff"
	VisualDefectInvalid        = "invalid_scene"
)

type VisualDefect struct {
	Index     int          `json:"index"`
	Kind      string       `json:"kind"`
	ControlID string       `json:"control_id,omitempty"`
	RelatedID string       `json:"related_id,omitempty"`
	Message   string       `json:"message"`
	Rect      *VisualRect  `json:"rect,omitempty"`
	Clipped   *VisualRect  `json:"clipped,omitempty"`
	Point     *VisualPoint `json:"point,omitempty"`
	Expected  string       `json:"expected,omitempty"`
	Actual    string       `json:"actual,omitempty"`
	Policy    string       `json:"policy,omitempty"`
}

type VisualNodeResult struct {
	ID            string     `json:"id"`
	Parent        string     `json:"parent"`
	Kind          string     `json:"kind,omitempty"`
	Layout        VisualRect `json:"layout"`
	Clipped       VisualRect `json:"clipped"`
	Visible       bool       `json:"visible"`
	Required      bool       `json:"required,omitempty"`
	AllowClip     bool       `json:"allow_clip,omitempty"`
	ClipState     string     `json:"clip_state"`
	EffectiveClip VisualRect `json:"effective_clip"`
}

type VisualTextResult struct {
	ID        string            `json:"id"`
	ControlID string            `json:"control_id"`
	Rect      VisualRect        `json:"rect"`
	Clipped   VisualRect        `json:"clipped"`
	Measured  VisualTextMetrics `json:"measured"`
	Policy    VisualTextPolicy  `json:"policy,omitempty"`
	State     string            `json:"state"`
	Passed    bool              `json:"passed"`
}

type VisualContrastResult struct {
	ID                  string     `json:"id"`
	ControlID           string     `json:"control_id"`
	Kind                string     `json:"kind"`
	Rect                VisualRect `json:"rect"`
	Foreground          string     `json:"foreground"`
	Background          string     `json:"background"`
	Ratio               float64    `json:"ratio"`
	Threshold           float64    `json:"threshold"`
	SolidPixels         int        `json:"solid_pixels"`
	BackgroundPixels    int        `json:"background_pixels"`
	RequiredSolidPixels int        `json:"required_solid_pixels"`
	BestCoverage        float64    `json:"best_coverage"`
	Passed              bool       `json:"passed"`
}

// visualCoverage estimates how far a rendered pixel has moved from the
// background towards the foreground. GDI ClearType uses subpixel coverage, so
// a full-coverage glyph pixel may have slightly different coverage on R/G/B;
// the mean of the significant channels is used. Edge-only AA remains far
// below the high-coverage threshold and cannot satisfy solid-ink evidence.
func visualCoverage(pixel, background, foreground uint32) float64 {
	if pixel&visualRGBMask == foreground&visualRGBMask {
		return 1
	}
	if pixel&visualRGBMask == background&visualRGBMask {
		return 0
	}
	coverageSum := 0.0
	used := 0
	for shift := uint(0); shift <= 16; shift += 8 {
		pc := float64((pixel >> shift) & 0xff)
		bc := float64((background >> shift) & 0xff)
		fc := float64((foreground >> shift) & 0xff)
		delta := fc - bc
		if delta > -8 && delta < 8 {
			continue
		}
		used++
		// 1 at the intended foreground colour, 0 at the background; an
		// overshoot beyond the foreground is penalised rather than clamped up.
		t := 1 - math.Abs(pc-fc)/math.Abs(delta)
		if t < 0 {
			t = 0
		}
		if t > 1 {
			t = 1
		}
		coverageSum += t
	}
	if used == 0 {
		return 0
	}
	return coverageSum / float64(used)
}

const visualSolidCoverage = 0.85

type VisualHitResult struct {
	Name     string      `json:"name"`
	Point    VisualPoint `json:"point"`
	Expected string      `json:"expected"`
	Actual   string      `json:"actual"`
	Passed   bool        `json:"passed"`
}

type VisualCompareResult struct {
	ID                 string     `json:"id"`
	ControlID          string     `json:"control_id"`
	Rect               VisualRect `json:"rect"`
	DifferentPixels    int        `json:"different_pixels"`
	MaxDifferentPixels int        `json:"max_different_pixels"`
	Passed             bool       `json:"passed"`
}

type VisualSceneSummary struct {
	Name        string      `json:"name"`
	Arch        string      `json:"arch"`
	Units       VisualUnits `json:"units"`
	DPI         int32       `json:"dpi"`
	Theme       string      `json:"theme"`
	Accent      string      `json:"accent,omitempty"`
	Bounds      VisualRect  `json:"bounds"`
	ImageWidth  int         `json:"image_width,omitempty"`
	ImageHeight int         `json:"image_height,omitempty"`
}

type VisualArtifacts struct {
	JSON       string `json:"json,omitempty"`
	Actual     string `json:"actual_png,omitempty"`
	Reference  string `json:"reference_png,omitempty"`
	Diff       string `json:"diff_png,omitempty"`
	Annotation string `json:"annotation_png,omitempty"`
}

type VisualReport struct {
	SchemaVersion int                    `json:"schema_version"`
	Scene         VisualSceneSummary     `json:"scene"`
	Passed        bool                   `json:"passed"`
	Defects       []VisualDefect         `json:"defects"`
	Nodes         []VisualNodeResult     `json:"nodes"`
	Texts         []VisualTextResult     `json:"texts,omitempty"`
	Contrasts     []VisualContrastResult `json:"contrasts,omitempty"`
	Hits          []VisualHitResult      `json:"hits,omitempty"`
	Comparisons   []VisualCompareResult  `json:"comparisons,omitempty"`
	Artifacts     VisualArtifacts        `json:"artifacts,omitempty"`
	ArtifactError string                 `json:"artifact_error,omitempty"`
}

type visualBuilder struct {
	report VisualReport
}

func (b *visualBuilder) add(kind, control, related, msg, expected, actual, policy string, rect, clipped *VisualRect, point *VisualPoint) {
	index := len(b.report.Defects) + 1
	b.report.Defects = append(b.report.Defects, VisualDefect{
		Index: index, Kind: kind, ControlID: control, RelatedID: related,
		Message: msg, Rect: rect, Clipped: clipped, Point: point,
		Expected: expected, Actual: actual, Policy: policy,
	})
}

func rectPtr(r VisualRect) *VisualRect { return &r }

const visualRGBMask uint32 = (1 << 24) - 1

func visualRGB(c uint32) string {
	return fmt.Sprintf("#%06X", c&visualRGBMask)
}

func visualColorRGB(c uint32) (uint8, uint8, uint8) {
	return uint8((c >> 16) & 0xff), uint8((c >> 8) & 0xff), uint8(c & 0xff)
}

func visualPixelRGB(c color.Color) uint32 {
	r, g, bl, _ := c.RGBA()
	return uint32(r>>8)<<16 | uint32(g>>8)<<8 | uint32(bl>>8)
}

// VisualLuminance and VisualContrastRatio use the same sRGB formula as the
// existing OpsTool theme contrast tests.
func VisualLuminance(c uint32) float64 {
	ch := func(v uint32) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	r, g, b := (c>>16)&0xff, (c>>8)&0xff, c&0xff
	return 0.2126*ch(r) + 0.7152*ch(g) + 0.0722*ch(b)
}

func VisualContrastRatio(a, b uint32) float64 {
	la, lb := VisualLuminance(a), VisualLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func visualGap(a, b VisualRect) (int32, string) {
	if !a.Valid() || !b.Valid() {
		return 0, "invalid"
	}
	dx := max(b.Left-a.Right, a.Left-b.Right)
	dy := max(b.Top-a.Bottom, a.Top-b.Bottom)
	if dx > 0 && dy > 0 {
		return max(dx, dy), "diagonal"
	}
	if dx > 0 {
		return dx, "horizontal"
	}
	if dy > 0 {
		return dy, "vertical"
	}
	if dx == 0 || dy == 0 {
		return 0, "touching"
	}
	gap := max(dx, dy)
	if gap < 0 {
		return gap, "overlap"
	}
	return gap, "diagonal"
}

func visualDefectKindOrder(kind string) int {
	switch kind {
	case VisualDefectInvalid:
		return 0
	case VisualDefectMissing:
		return 1
	case VisualDefectOutOfBounds:
		return 2
	case VisualDefectUnexpectedClip:
		return 3
	case VisualDefectOverlap:
		return 4
	case VisualDefectMinGap:
		return 5
	case VisualDefectTextTruncated:
		return 6
	case VisualDefectContrast:
		return 7
	case VisualDefectHit:
		return 8
	case VisualDefectPixelDiff:
		return 9
	default:
		return 10
	}
}

// InspectVisualScene evaluates all checks and returns a report without
// writing artifacts.
func InspectVisualScene(scene VisualScene) VisualReport {
	b := &visualBuilder{}
	b.report.SchemaVersion = 1
	b.report.Scene = VisualSceneSummary{
		Name: scene.Name, Arch: runtime.GOARCH, Units: scene.Units, DPI: scene.DPI,
		Theme: scene.Theme, Accent: scene.Accent, Bounds: scene.Bounds,
	}
	if scene.Pixels != nil {
		b.report.Scene.ImageWidth = scene.Pixels.Bounds().Dx()
		b.report.Scene.ImageHeight = scene.Pixels.Bounds().Dy()
	}
	if scene.Name == "" {
		b.add(VisualDefectInvalid, "scene", "", "scene name must be stable and non-empty", "non-empty scene name", "empty", "", nil, nil, nil)
	}
	if scene.Units != VisualPixels && scene.Units != VisualDIP {
		b.add(VisualDefectInvalid, "scene", "", "unsupported coordinate unit", "physical-pixel or dip", string(scene.Units), "", nil, nil, nil)
	}
	if scene.DPI <= 0 {
		b.add(VisualDefectInvalid, "scene", "", "DPI must be positive", "> 0", fmt.Sprintf("%d", scene.DPI), "", nil, nil, nil)
	}
	if !scene.Bounds.Valid() {
		b.add(VisualDefectInvalid, "scene", "", "scene bounds must have positive width and height", "valid half-open rect", scene.Bounds.String(), "", rectPtr(scene.Bounds), nil, nil)
	}

	// Validate containers and build parent bounds/clips.
	containers := map[string]VisualContainer{}
	containerOrder := make([]string, 0, len(scene.Containers))
	seenContainer := map[string]bool{}
	for _, c := range scene.Containers {
		if c.ID == "" || c.ID == "root" {
			b.add(VisualDefectInvalid, c.ID, "", "container ID must be non-empty and not root", "unique container ID", c.ID, "", rectPtr(c.Bounds), nil, nil)
			continue
		}
		if seenContainer[c.ID] {
			b.add(VisualDefectInvalid, c.ID, "", "duplicate container ID", "unique container ID", c.ID, "", rectPtr(c.Bounds), nil, nil)
			continue
		}
		seenContainer[c.ID] = true
		if !c.Bounds.Valid() {
			b.add(VisualDefectInvalid, c.ID, "", "container bounds must have positive area", "valid half-open rect", c.Bounds.String(), "", rectPtr(c.Bounds), nil, nil)
		}
		if shell := struct {
			Bounds VisualRect
			Clip   bool
		}{c.Bounds, c.Clip}; shell.Bounds != (VisualRect{}) && scene.Bounds.Valid() && !c.Bounds.Inside(scene.Bounds) {
			b.add(VisualDefectOutOfBounds, c.ID, "", "parent region extends outside scene bounds", scene.Bounds.String(), c.Bounds.String(), "", rectPtr(c.Bounds), rectPtr(c.Bounds.Intersect(scene.Bounds)), nil)
		}
		containers[c.ID] = c
		containerOrder = append(containerOrder, c.ID)
	}
	// Parent cycles are invalid, and containers must be contained by their
	// declared parent (root = scene bounds).
	for _, id := range containerOrder {
		c := containers[id]
		seen := map[string]bool{id: true}
		parent := c.Parent
		for parent != "" && parent != "root" {
			if seen[parent] {
				b.add(VisualDefectInvalid, id, parent, "container parent cycle", "acyclic parent regions", parent, "", rectPtr(c.Bounds), nil, nil)
				break
			}
			seen[parent] = true
			p, ok := containers[parent]
			if !ok {
				b.add(VisualDefectInvalid, id, parent, "container parent does not exist", "declared parent container or root", parent, "", rectPtr(c.Bounds), nil, nil)
				break
			}
			if c.Bounds.Valid() && p.Bounds.Valid() && !c.Bounds.Inside(p.Bounds) {
				b.add(VisualDefectOutOfBounds, id, parent, "container extends outside parent region", p.Bounds.String(), c.Bounds.String(), "", rectPtr(c.Bounds), rectPtr(c.Bounds.Intersect(p.Bounds)), nil)
			}
			parent = p.Parent
		}
	}
	containerBounds := func(parent string) VisualRect {
		if parent == "" || parent == "root" {
			return scene.Bounds
		}
		if c, ok := containers[parent]; ok {
			return c.Bounds
		}
		return scene.Bounds
	}
	effectiveClip := func(parent string, local VisualRect) VisualRect {
		clip := scene.Bounds
		seen := map[string]bool{}
		p := parent
		for p != "" && p != "root" && !seen[p] {
			seen[p] = true
			c, ok := containers[p]
			if !ok {
				break
			}
			if c.Clip {
				clip = clip.Intersect(c.Bounds)
			}
			p = c.Parent
		}
		if !local.IsZero() {
			if !local.Valid() {
				return VisualRect{}
			}
			clip = clip.Intersect(local)
		}
		return clip
	}

	nodes := map[string]VisualNode{}
	clipped := map[string]VisualRect{}
	nodeResults := map[string]VisualNodeResult{}
	for _, n := range scene.Nodes {
		if n.ID == "" {
			b.add(VisualDefectInvalid, "", "", "node ID must be stable and non-empty", "non-empty control ID", "empty", "", rectPtr(n.Layout), nil, nil)
			continue
		}
		if _, dup := nodes[n.ID]; dup {
			b.add(VisualDefectInvalid, n.ID, "", "duplicate node ID", "unique control ID", n.ID, "", rectPtr(n.Layout), nil, nil)
			continue
		}
		nodes[n.ID] = n
		parent := n.Parent
		if parent != "" && parent != "root" {
			if _, ok := containers[parent]; !ok {
				b.add(VisualDefectInvalid, n.ID, parent, "node parent region does not exist", "declared container or root", parent, "", rectPtr(n.Layout), nil, nil)
				parent = "root"
			}
		}
		if !n.Layout.Valid() && (n.Visible || n.Required) {
			b.add(VisualDefectInvalid, n.ID, parent, "visible/required node layout must have positive area", "valid half-open rect", n.Layout.String(), "", rectPtr(n.Layout), nil, nil)
		}
		if !n.Clip.IsZero() && !n.Clip.Valid() {
			b.add(VisualDefectInvalid, n.ID, parent, "local clip must be zero or have positive area", "valid half-open rect or zero", n.Clip.String(), "", rectPtr(n.Clip), nil, nil)
		}
		eff := effectiveClip(parent, n.Clip)
		cl := n.Layout.Intersect(eff)
		clipped[n.ID] = cl
		res := VisualNodeResult{
			ID: n.ID, Parent: parent, Kind: n.Kind, Layout: n.Layout, Clipped: cl,
			Visible: n.Visible, Required: n.Required, AllowClip: n.AllowClip,
			EffectiveClip: eff, ClipState: "visible",
		}
		if !n.Visible {
			res.ClipState = "hidden"
			if n.AllowClip && (cl != n.Layout) {
				res.ClipState = "legal-hidden"
			}
			if n.Required {
				res.ClipState = "missing"
				b.add(VisualDefectMissing, n.ID, parent, "required control is not visible", "visible control with clipped area", "visible=false", "", rectPtr(n.Layout), rectPtr(cl), nil)
			}
		} else {
			parentBounds := containerBounds(parent)
			out := !n.Layout.Inside(scene.Bounds) || !n.Layout.Inside(parentBounds)
			if out && (!n.AllowClip || n.Required) {
				res.ClipState = "out-of-bounds"
				b.add(VisualDefectOutOfBounds, n.ID, parent, "control layout leaves its parent/scene bounds", parentBounds.String(), n.Layout.String(), "", rectPtr(n.Layout), rectPtr(cl), nil)
			} else if n.Required && cl != n.Layout {
				res.ClipState = "unexpected-clip"
				b.add(VisualDefectUnexpectedClip, n.ID, parent, "required control is clipped", n.Layout.String(), cl.String(), "required", rectPtr(n.Layout), rectPtr(cl), nil)
			} else if cl != n.Layout && !n.AllowClip {
				res.ClipState = "unexpected-clip"
				b.add(VisualDefectUnexpectedClip, n.ID, parent, "visible control is clipped without a legal clip policy", n.Layout.String(), cl.String(), "allow_clip=false", rectPtr(n.Layout), rectPtr(cl), nil)
			} else if cl != n.Layout && n.AllowClip {
				res.ClipState = "legal-clip"
			}
		}
		if len(b.report.Nodes) >= 0 {
			b.report.Nodes = append(b.report.Nodes, res)
			nodeResults[n.ID] = res
		}
	}

	// Overlap policy: all visible control rectangles are compared. Explicit
	// VisualOverlap entries permit overlays, tooltips, shadows, icon overlays
	// and decorations; any other positive-area intersection is a defect.
	allowedOverlap := map[string]VisualOverlap{}
	for _, a := range scene.AllowOverlaps {
		if a.A == "" || a.B == "" || a.Policy == "" {
			b.add(VisualDefectInvalid, a.A, a.B, "overlap allowance needs two IDs and a policy", "A, B and Policy", fmt.Sprintf("%+v", a), "", nil, nil, nil)
			continue
		}
		if _, ok := nodes[a.A]; !ok {
			b.add(VisualDefectInvalid, a.A, a.B, "overlap allowance references unknown A", "declared node ID", a.A, "", nil, nil, nil)
		}
		if _, ok := nodes[a.B]; !ok {
			b.add(VisualDefectInvalid, a.B, a.A, "overlap allowance references unknown B", "declared node ID", a.B, "", nil, nil, nil)
		}
		allowedOverlap[visualPairKey(a.A, a.B)] = a
	}
	for i := 0; i < len(scene.Nodes); i++ {
		a, ok := nodeResults[scene.Nodes[i].ID]
		if !ok || !a.Visible || !a.Clipped.Valid() {
			continue
		}
		for j := i + 1; j < len(scene.Nodes); j++ {
			other, ok := nodeResults[scene.Nodes[j].ID]
			if !ok || !other.Visible || !other.Clipped.Valid() {
				continue
			}
			inter := a.Clipped.Intersect(other.Clipped)
			if !inter.Valid() {
				continue
			}
			if allow, ok := allowedOverlap[visualPairKey(a.ID, other.ID)]; ok {
				_ = allow
				continue
			}
			b.add(VisualDefectOverlap, a.ID, other.ID,
				fmt.Sprintf("visible controls overlap by %d x %d scene units; no explicit overlap policy", inter.Width(), inter.Height()),
				"disjoint half-open visible rects or explicit overlap allowance",
				fmt.Sprintf("intersection %s", inter.String()), "", rectPtr(inter), rectPtr(inter), nil)
		}
	}

	for _, g := range scene.MinGaps {
		a, okA := nodeResults[g.A]
		other, okB := nodeResults[g.B]
		if g.A == "" || g.B == "" || g.Min < 0 || !okA || !okB {
			b.add(VisualDefectInvalid, g.A, g.B, "minimum-gap constraint references missing nodes or negative minimum", "existing visible nodes and min >= 0", fmt.Sprintf("%+v", g), "", nil, nil, nil)
			continue
		}
		if !a.Visible || !other.Visible || !a.Clipped.Valid() || !other.Clipped.Valid() {
			continue
		}
		gap, axis := visualGap(a.Clipped, other.Clipped)
		if gap < g.Min {
			b.add(VisualDefectMinGap, a.ID, other.ID,
				fmt.Sprintf("gap is %d scene units (%s), below minimum %d", gap, axis, g.Min),
				fmt.Sprintf(">= %d scene units", g.Min), fmt.Sprintf("%d (%s)", gap, axis), "",
				rectPtr(a.Clipped), rectPtr(other.Clipped), nil)
		}
	}

	// Text truncation: real measured metrics + ownership/clip, explicit
	// ellipsis policy only.
	seenText := map[string]bool{}
	for _, t := range scene.Texts {
		if t.ID == "" || seenText[t.ID] {
			b.add(VisualDefectInvalid, t.ControlID, t.ID, "text probe ID must be stable and unique", "unique non-empty text probe ID", t.ID, "", rectPtr(t.Rect), nil, nil)
			continue
		}
		seenText[t.ID] = true
		if _, ok := nodes[t.ControlID]; !ok {
			b.add(VisualDefectInvalid, t.ControlID, t.ID, "text probe ControlID is not a declared node", "declared control node ID", t.ControlID, "", rectPtr(t.Rect), nil, nil)
			continue
		}
		if !t.Rect.Valid() {
			b.add(VisualDefectInvalid, t.ControlID, t.ID, "text probe rect must have positive area", "valid half-open rect", t.Rect.String(), "", rectPtr(t.Rect), nil, nil)
			continue
		}
		if t.Measured.Source == "" || t.Measured.Width <= 0 || t.Measured.Height <= 0 {
			b.add(VisualDefectInvalid, t.ControlID, t.ID, "text probe requires real positive font metrics with a source", "real font measurement in scene units", fmt.Sprintf("%+v", t.Measured), "", rectPtr(t.Rect), nil, nil)
			continue
		}
		if t.Policy != VisualTextRequired && t.Policy != VisualTextEllipsis {
			b.add(VisualDefectInvalid, t.ControlID, t.ID, "unknown text policy", "required or ellipsis", string(t.Policy), "", rectPtr(t.Rect), nil, nil)
			continue
		}
		if t.Policy == VisualTextEllipsis && strings.TrimSpace(t.Ellipsis) == "" {
			b.add(VisualDefectInvalid, t.ControlID, t.ID, "ellipsis policy needs an explicit ellipsis marker", "non-empty Ellipsis", "", "", rectPtr(t.Rect), nil, nil)
			continue
		}
		clip := nodeResults[t.ControlID].EffectiveClip
		if !t.Clip.IsZero() {
			clip = clip.Intersect(t.Clip)
		}
		vis := t.Rect.Intersect(clip)
		fitW := t.Measured.Width <= t.Rect.Width()
		fitH := t.Measured.Height <= t.Rect.Height()
		state := "fits"
		passed := true
		if !fitW || !fitH || vis != t.Rect {
			if t.Policy == VisualTextEllipsis {
				state = "allowed-ellipsis"
			} else {
				state = "truncated"
				passed = false
				reason := "measured font metrics exceed the text rect"
				if !fitW && !fitH {
					reason = "measured width and height exceed the text rect"
				} else if !fitW {
					reason = "measured width exceeds the text rect (single-line/horizontal truncation)"
				} else if !fitH {
					reason = "measured height exceeds the text rect (wrapped/vertical truncation)"
				}
				if vis != t.Rect {
					reason += "; effective clip cuts the text rect"
				}
				b.add(VisualDefectTextTruncated, t.ControlID, t.ID, reason,
					fmt.Sprintf("measured %dx%d fits in %dx%d and visible rect %s", t.Measured.Width, t.Measured.Height, t.Rect.Width(), t.Rect.Height(), vis.String()),
					fmt.Sprintf("measured %dx%d in rect %s, clipped %s", t.Measured.Width, t.Measured.Height, t.Rect.String(), vis.String()),
					string(t.Policy), rectPtr(t.Rect), rectPtr(vis), nil)
			}
		}
		b.report.Texts = append(b.report.Texts, VisualTextResult{
			ID: t.ID, ControlID: t.ControlID, Rect: t.Rect, Clipped: vis,
			Measured: t.Measured, Policy: t.Policy, State: state, Passed: passed,
		})
	}

	// Content contrast on actual pixels. Exact foreground/background matches
	// are required as solid/full-coverage evidence; AA edges are ignored.
	for _, p := range scene.Contrasts {
		threshold := 0.0
		switch p.Kind {
		case "text":
			threshold = 4.5
		case "graphic":
			threshold = 3.0
		default:
			b.add(VisualDefectInvalid, p.ControlID, p.ID, "contrast probe kind must be text or graphic", "text (>=4.5) or graphic (>=3.0)", p.Kind, "", rectPtr(p.Rect), nil, nil)
			continue
		}
		if p.MinRatio == 0 {
			p.MinRatio = threshold
		}
		if p.MinRatio < threshold {
			b.add(VisualDefectInvalid, p.ControlID, p.ID, "contrast threshold below the theme floor", fmt.Sprintf(">= %.1f:1", threshold), fmt.Sprintf("%.2f:1", p.MinRatio), "", rectPtr(p.Rect), nil, nil)
			continue
		}
		if p.MinSolidPixels <= 0 {
			if p.Kind == "graphic" {
				p.MinSolidPixels = 1
			} else {
				p.MinSolidPixels = 4
			}
		}
		if p.MinBackgroundPixels <= 0 {
			p.MinBackgroundPixels = 4
		}
		if _, ok := nodes[p.ControlID]; !ok {
			b.add(VisualDefectInvalid, p.ControlID, p.ID, "contrast probe ControlID is not a declared node", "declared control node ID", p.ControlID, "", rectPtr(p.Rect), nil, nil)
			continue
		}
		if scene.Pixels == nil {
			b.add(VisualDefectInvalid, p.ControlID, p.ID, "contrast probe requires actual rendered pixels", "scene.Pixels image", "nil", "", rectPtr(p.Rect), nil, nil)
			continue
		}
		if !p.Rect.Valid() {
			b.add(VisualDefectInvalid, p.ControlID, p.ID, "contrast probe rect must have positive area", "valid half-open rect", p.Rect.String(), "", rectPtr(p.Rect), nil, nil)
			continue
		}
		region := visualImageClipRect(scene.Pixels, scene.Bounds, p.Rect)
		solid, bgCount := 0, 0
		bestCoverage := 0.0
		for y := region.Top; y < region.Bottom; y++ {
			for x := region.Left; x < region.Right; x++ {
				rgb := visualPixelRGB(scene.Pixels.At(int(x-scene.Bounds.Left)+scene.Pixels.Bounds().Min.X, int(y-scene.Bounds.Top)+scene.Pixels.Bounds().Min.Y))
				coverage := visualCoverage(rgb, p.Background, p.Foreground)
				if coverage > bestCoverage {
					bestCoverage = coverage
				}
				if coverage >= visualSolidCoverage {
					solid++
				}
				if rgb&visualRGBMask == p.Background&visualRGBMask {
					bgCount++
				}
			}
		}
		ratio := VisualContrastRatio(p.Foreground, p.Background)
		passed := true
		if ratio < p.MinRatio {
			passed = false
			b.add(VisualDefectContrast, p.ControlID, p.ID,
				fmt.Sprintf("contrast %.2f:1 is below %.2f:1", ratio, p.MinRatio),
				fmt.Sprintf(">= %.2f:1 between %s and %s with >= %d full-coverage ink pixels", p.MinRatio, visualRGB(p.Foreground), visualRGB(p.Background), p.MinSolidPixels),
				fmt.Sprintf("%.2f:1", ratio), string(p.Kind), rectPtr(p.Rect), rectPtr(region), nil)
		}
		if solid < p.MinSolidPixels || bgCount < p.MinBackgroundPixels {
			passed = false
			b.add(VisualDefectContrast, p.ControlID, p.ID,
				fmt.Sprintf("insufficient full-coverage pixels: solid ink=%d (need %d, best coverage %.2f >= %.2f required), background=%d (need %d); anti-aliased edges do not count", solid, p.MinSolidPixels, bestCoverage, visualSolidCoverage, bgCount, p.MinBackgroundPixels),
				fmt.Sprintf(">= %d exact %s ink pixels and >= %d exact %s background pixels", p.MinSolidPixels, visualRGB(p.Foreground), p.MinBackgroundPixels, visualRGB(p.Background)),
				fmt.Sprintf("solid=%d background=%d", solid, bgCount), string(p.Kind), rectPtr(p.Rect), rectPtr(region), nil)
		}
		b.report.Contrasts = append(b.report.Contrasts, VisualContrastResult{
			ID: p.ID, ControlID: p.ControlID, Kind: p.Kind, Rect: p.Rect,
			Foreground: visualRGB(p.Foreground), Background: visualRGB(p.Background),
			Ratio: ratio, Threshold: p.MinRatio, SolidPixels: solid, BackgroundPixels: bgCount,
			RequiredSolidPixels: p.MinSolidPixels, BestCoverage: bestCoverage, Passed: passed,
		})
	}

	// Hit targets: enabled later entries win; half-open containment; targets
	// must stay inside the clipped visible control when that control exists.
	for _, h := range scene.HitTargets {
		if h.ControlID == "" || !h.Rect.Valid() {
			b.add(VisualDefectInvalid, h.ControlID, "", "hit target needs a control ID and positive rect", "control ID and valid rect", fmt.Sprintf("%+v", h), "", rectPtr(h.Rect), nil, nil)
			continue
		}
		if h.Disabled {
			continue
		}
		node, ok := nodeResults[h.ControlID]
		if !ok {
			continue
		}
		if !node.Visible || !node.Clipped.Valid() {
			b.add(VisualDefectHit, node.ID, "", "enabled hit target exists for a hidden/clipped-out control", "hit target only for visible clipped control", h.Rect.String(), "", rectPtr(h.Rect), rectPtr(node.Clipped), nil)
			continue
		}
		if !h.Rect.Inside(node.Clipped) {
			b.add(VisualDefectHit, node.ID, "", "hit target is offset from the clipped visible control", node.Clipped.String(), h.Rect.String(), "", rectPtr(node.Clipped), rectPtr(h.Rect), nil)
		}
	}
	seenHitName := map[string]bool{}
	for _, p := range scene.HitProbes {
		if p.Name == "" || seenHitName[p.Name] {
			b.add(VisualDefectInvalid, p.WantControl, p.Name, "hit probe name must be stable and unique", "unique non-empty hit probe name", p.Name, "", nil, nil, &p.Point)
			continue
		}
		seenHitName[p.Name] = true
		actual := ""
		if scene.Bounds.Contains(p.Point.X, p.Point.Y) {
			for _, h := range scene.HitTargets {
				if h.Disabled || !h.Rect.Valid() {
					continue
				}
				if h.Rect.Contains(p.Point.X, p.Point.Y) {
					actual = h.ControlID
				}
			}
		}
		passed := actual == p.WantControl
		if !passed {
			rect, clip := (*VisualRect)(nil), (*VisualRect)(nil)
			if n, ok := nodeResults[p.WantControl]; ok {
				rect, clip = rectPtr(n.Layout), rectPtr(n.Clipped)
			} else if actual != "" {
				if n, ok := nodeResults[actual]; ok {
					rect, clip = rectPtr(n.Layout), rectPtr(n.Clipped)
				}
			}
			b.add(VisualDefectHit, p.WantControl, actual,
				fmt.Sprintf("hit at (%d,%d) resolved to %q, expected %q", p.Point.X, p.Point.Y, actual, p.WantControl),
				fmt.Sprintf("want %q at half-open point (%d,%d)", p.WantControl, p.Point.X, p.Point.Y),
				fmt.Sprintf("got %q", actual), "", rect, clip, &p.Point)
		}
		b.report.Hits = append(b.report.Hits, VisualHitResult{
			Name: p.Name, Point: p.Point, Expected: p.WantControl, Actual: actual, Passed: passed,
		})
	}

	// Same-environment baseline comparisons are limited to declared regions.
	if scene.Baseline != nil || len(scene.CompareRegions) > 0 {
		if scene.Baseline == nil {
			b.add(VisualDefectInvalid, "scene", "", "compare regions require a same-environment baseline image", "Baseline image", "nil", "", nil, nil, nil)
		} else if scene.Pixels == nil {
			b.add(VisualDefectInvalid, "scene", "", "baseline comparison requires actual rendered pixels", "Pixels image", "nil", "", nil, nil, nil)
		} else if len(scene.CompareRegions) == 0 {
			b.add(VisualDefectInvalid, "scene", "", "whole-image byte comparison is forbidden; declare agreed compare regions", "one or more CompareRegions", "none", "", rectPtr(scene.Bounds), nil, nil)
		} else {
			seenRegion := map[string]bool{}
			for _, reg := range scene.CompareRegions {
				if reg.ID == "" || seenRegion[reg.ID] || !reg.Rect.Valid() {
					b.add(VisualDefectInvalid, reg.ControlID, reg.ID, "compare region needs a unique ID and positive rect", "unique ID and valid rect", fmt.Sprintf("%+v", reg), "", rectPtr(reg.Rect), nil, nil)
					continue
				}
				seenRegion[reg.ID] = true
				if _, ok := nodes[reg.ControlID]; !ok && reg.ControlID != "" {
					b.add(VisualDefectInvalid, reg.ControlID, reg.ID, "compare region ControlID is not a declared node", "declared control node ID", reg.ControlID, "", rectPtr(reg.Rect), nil, nil)
					continue
				}
				if reg.MaxDifferentPixels < 0 {
					b.add(VisualDefectInvalid, reg.ControlID, reg.ID, "compare region max different pixels must be >= 0", ">= 0", fmt.Sprintf("%d", reg.MaxDifferentPixels), "", rectPtr(reg.Rect), nil, nil)
					continue
				}
				diff, total, inRange := 0, 0, true
				actualBounds, baseBounds := scene.Pixels.Bounds(), scene.Baseline.Bounds()
				for y := reg.Rect.Top; y < reg.Rect.Bottom; y++ {
					for x := reg.Rect.Left; x < reg.Rect.Right; x++ {
						total++
						ax := int(x-scene.Bounds.Left) + actualBounds.Min.X
						ay := int(y-scene.Bounds.Top) + actualBounds.Min.Y
						bx := int(x-scene.Bounds.Left) + baseBounds.Min.X
						by := int(y-scene.Bounds.Top) + baseBounds.Min.Y
						if ax < actualBounds.Min.X || ax >= actualBounds.Max.X || ay < actualBounds.Min.Y || ay >= actualBounds.Max.Y ||
							bx < baseBounds.Min.X || bx >= baseBounds.Max.X || by < baseBounds.Min.Y || by >= baseBounds.Max.Y {
							inRange = false
							continue
						}
						ar, ag, ab, aa := scene.Pixels.At(ax, ay).RGBA()
						br, bg, bb, ba := scene.Baseline.At(bx, by).RGBA()
						if ar != br || ag != bg || ab != bb || aa != ba {
							diff++
						}
					}
				}
				passed := inRange && diff <= reg.MaxDifferentPixels
				if !passed {
					b.add(VisualDefectPixelDiff, reg.ControlID, reg.ID,
						fmt.Sprintf("region differs in %d of %d pixels (allowed %d), fully in bounds=%v", diff, total, reg.MaxDifferentPixels, inRange),
						fmt.Sprintf("<= %d different pixels inside both same-environment images", reg.MaxDifferentPixels),
						fmt.Sprintf("%d different pixels", diff), "", rectPtr(reg.Rect), nil, nil)
				}
				b.report.Comparisons = append(b.report.Comparisons, VisualCompareResult{
					ID: reg.ID, ControlID: reg.ControlID, Rect: reg.Rect, DifferentPixels: diff,
					MaxDifferentPixels: reg.MaxDifferentPixels, Passed: passed,
				})
			}
		}
	}

	// Give defect indices a deterministic priority order while preserving
	// discovery order within a kind. Annotation labels use these indices.
	order := make([]int, len(b.report.Defects))
	for i := range order {
		order[i] = i
	}
	for i := 1; i < len(order); i++ {
		for j := i; j > 0; j-- {
			a, c := order[j-1], order[j]
			ka, kc := visualDefectKindOrder(b.report.Defects[a].Kind), visualDefectKindOrder(b.report.Defects[c].Kind)
			if ka < kc || (ka == kc && a < c) {
				break
			}
			order[j-1], order[j] = order[j], order[j-1]
		}
	}
	sorted := make([]VisualDefect, len(order))
	for i, idx := range order {
		sorted[i] = b.report.Defects[idx]
		sorted[i].Index = i + 1
	}
	b.report.Defects = sorted
	b.report.Passed = len(b.report.Defects) == 0
	return b.report
}

func visualPairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "\x00" + b
}

// visualImageClipRect clips a scene-coordinate rect to both scene bounds and
// the image's actual pixel bounds.
func visualImageClipRect(img image.Image, sceneBounds, r VisualRect) VisualRect {
	if img == nil {
		return VisualRect{}
	}
	ib := img.Bounds()
	imgScene := VisualRect{
		Left:   sceneBounds.Left + int32(ib.Min.X),
		Top:    sceneBounds.Top + int32(ib.Min.Y),
		Right:  sceneBounds.Left + int32(ib.Max.X),
		Bottom: sceneBounds.Top + int32(ib.Max.Y),
	}
	return r.Intersect(sceneBounds.Intersect(imgScene))
}

// VisualReportRoot returns WINUI_VISUAL_REPORT_DIR when configured, otherwise
// the test's private temporary directory. Artifacts are never committed.
func VisualReportRoot(t testing.TB) string {
	t.Helper()
	if root := strings.TrimSpace(os.Getenv("WINUI_VISUAL_REPORT_DIR")); root != "" {
		return root
	}
	return t.TempDir()
}

// CheckVisualScene inspects the scene and, only on failure, writes actual PNG
// (when pixels exist), optional same-environment reference/diff PNGs, a
// geometry annotation PNG, and a complete diagnostic JSON file. Failures are
// saved automatically; passes write nothing. Write errors are returned in
// ArtifactError and never silently ignored.
func CheckVisualScene(scene VisualScene, reportRoot string) VisualReport {
	report := InspectVisualScene(scene)
	if len(report.Defects) == 0 {
		return report
	}
	report.writeArtifacts(scene, reportRoot)
	return report
}

// RequirePass fails the calling test with all detected controls/defect kinds
// and any artifact-write error.
func (r VisualReport) RequirePass(t testing.TB, scene VisualScene) {
	t.Helper()
	if len(r.Defects) == 0 && r.ArtifactError == "" {
		return
	}
	var msg strings.Builder
	fmt.Fprintf(&msg, "P28 visual scene %q failed: %d defect(s)", scene.Name, len(r.Defects))
	for _, d := range r.Defects {
		fmt.Fprintf(&msg, "\n  [%d] %s control=%s related=%s: %s", d.Index, d.Kind, d.ControlID, d.RelatedID, d.Message)
		if d.Expected != "" || d.Actual != "" {
			fmt.Fprintf(&msg, " (expected %s; actual %s)", d.Expected, d.Actual)
		}
	}
	if r.Artifacts.JSON != "" || r.Artifacts.Actual != "" || r.Artifacts.Reference != "" ||
		r.Artifacts.Diff != "" || r.Artifacts.Annotation != "" {
		fmt.Fprintf(&msg, "\n  artifacts: json=%s actual_png=%s reference_png=%s diff_png=%s annotation_png=%s",
			r.Artifacts.JSON, r.Artifacts.Actual, r.Artifacts.Reference, r.Artifacts.Diff, r.Artifacts.Annotation)
	}
	if r.ArtifactError != "" {
		fmt.Fprintf(&msg, "\n  artifact write error: %s", r.ArtifactError)
	}
	t.Fatal(msg.String())
}

func (r *VisualReport) writeArtifacts(scene VisualScene, reportRoot string) {
	root := strings.TrimSpace(reportRoot)
	if root == "" {
		root = strings.TrimSpace(os.Getenv("WINUI_VISUAL_REPORT_DIR"))
	}
	if root == "" {
		root = os.TempDir()
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		r.ArtifactError = fmt.Sprintf("create report root %s: %v", root, err)
		return
	}
	base := visualArtifactBase(scene.Name)
	var errs []error
	writePNG := func(suffix string, img image.Image) string {
		if img == nil {
			return ""
		}
		path := filepath.Join(root, base+"."+suffix+".png")
		if err := writeVisualPNG(path, img); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
			return ""
		}
		return path
	}
	if scene.Pixels != nil {
		r.Artifacts.Actual = writePNG("actual", scene.Pixels)
	}
	if scene.Baseline != nil {
		r.Artifacts.Reference = writePNG("reference", scene.Baseline)
		r.Artifacts.Diff = writePNG("diff", visualDiffImage(scene))
	}
	r.Artifacts.Annotation = writePNG("annotation", visualAnnotationImage(scene, r.Defects))
	jsonPath := filepath.Join(root, base+".json")
	data, err := json.MarshalIndent(r, "", "  ")
	if err == nil {
		data = append(data, '\n')
		err = os.WriteFile(jsonPath, data, 0o644)
	}
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", jsonPath, err))
	} else {
		r.Artifacts.JSON = jsonPath
	}
	if len(errs) > 0 {
		r.ArtifactError = errors.Join(errs...).Error()
	}
}

func writeVisualPNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	encErr := png.Encode(f, img)
	closeErr := f.Close()
	if encErr != nil {
		return encErr
	}
	return closeErr
}

var visualArtifactSeq atomic.Uint64

func visualArtifactBase(sceneName string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(sceneName) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= 48 {
			break
		}
	}
	name := strings.Trim(b.String(), "_")
	if name == "" {
		name = "scene"
	}
	return fmt.Sprintf("p28-%s-%s-pid%d-%d-%d", name, runtime.GOARCH, os.Getpid(),
		time.Now().UTC().UnixNano(), visualArtifactSeq.Add(1))
}

func visualCanvas(scene VisualScene, base image.Image) *image.RGBA {
	w, h := int(scene.Bounds.Width()), int(scene.Bounds.Height())
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if base != nil && w > 0 && h > 0 {
		// Copy using scene coordinates; missing areas stay dark so a geometry
		// scene never pretends to be a real screenshot.
		bb := base.Bounds()
		for y := 0; y < h; y++ {
			sy := y + bb.Min.Y
			for x := 0; x < w; x++ {
				sx := x + bb.Min.X
				if image.Pt(sx, sy).In(bb) {
					dst.Set(x, y, base.At(sx, sy))
				}
			}
		}
	} else {
		draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{R: 24, G: 26, B: 32, A: 255}}, image.Point{}, draw.Src)
	}
	if base == nil {
		// Geometry annotation canvas: subtle grid makes clipping/bounds visible.
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if x%16 == 0 || y%16 == 0 {
					dst.SetRGBA(x, y, color.RGBA{R: 42, G: 45, B: 54, A: 255})
				}
			}
		}
	}
	return dst
}

func visualSet(dst *image.RGBA, x, y int, c color.RGBA) {
	if image.Pt(x, y).In(dst.Bounds()) {
		dst.SetRGBA(x, y, c)
	}
}

func visualDrawRect(dst *image.RGBA, scene VisualScene, r VisualRect, c color.RGBA, thickness int) {
	if thickness <= 0 {
		thickness = 1
	}
	x0 := int(r.Left - scene.Bounds.Left)
	y0 := int(r.Top - scene.Bounds.Top)
	x1 := int(r.Right - scene.Bounds.Left)
	y1 := int(r.Bottom - scene.Bounds.Top)
	for t := 0; t < thickness; t++ {
		for x := x0; x < x1; x++ {
			visualSet(dst, x, y0+t, c)
			visualSet(dst, x, y1-1-t, c)
		}
		for y := y0; y < y1; y++ {
			visualSet(dst, x0+t, y, c)
			visualSet(dst, x1-1-t, y, c)
		}
	}
}

func visualFillRectAlpha(dst *image.RGBA, scene VisualScene, r VisualRect, c color.RGBA, alpha uint32) {
	x0 := max(0, int(r.Left-scene.Bounds.Left))
	y0 := max(0, int(r.Top-scene.Bounds.Top))
	x1 := min(int(dst.Bounds().Dx()), int(r.Right-scene.Bounds.Left))
	y1 := min(int(dst.Bounds().Dy()), int(r.Bottom-scene.Bounds.Top))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			d := dst.RGBAAt(x, y)
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8((uint32(d.R)*(255-alpha) + uint32(c.R)*alpha) / 255),
				G: uint8((uint32(d.G)*(255-alpha) + uint32(c.G)*alpha) / 255),
				B: uint8((uint32(d.B)*(255-alpha) + uint32(c.B)*alpha) / 255),
				A: 255,
			})
		}
	}
}

func visualAnnotationImage(scene VisualScene, defects []VisualDefect) *image.RGBA {
	dst := visualCanvas(scene, scene.Pixels)
	// Containers (blue) and all nodes (green/yellow/red) make clipping visible.
	for _, c := range scene.Containers {
		visualDrawRect(dst, scene, c.Bounds, color.RGBA{R: 60, G: 150, B: 235, A: 255}, 1)
	}
	for _, n := range scene.Nodes {
		c := color.RGBA{R: 60, G: 190, B: 110, A: 255}
		if !n.Visible {
			c = color.RGBA{R: 130, G: 130, B: 130, A: 255}
		} else if n.Required {
			c = color.RGBA{R: 230, G: 190, B: 60, A: 255}
		}
		visualDrawRect(dst, scene, n.Layout, c, 1)
		if !n.Clip.IsZero() {
			visualDrawRect(dst, scene, n.Layout.Intersect(n.Clip), color.RGBA{R: 170, G: 90, B: 220, A: 255}, 2)
		}
	}
	for _, d := range defects {
		red := color.RGBA{R: 245, G: 65, B: 65, A: 255}
		mark := VisualRect{}
		if d.Rect != nil {
			mark = *d.Rect
		} else if d.Clipped != nil {
			mark = *d.Clipped
		}
		if mark.Valid() {
			visualFillRectAlpha(dst, scene, mark, red, 38)
			visualDrawRect(dst, scene, mark, red, 2)
			visualDrawIndex(dst, scene, mark.Left-scene.Bounds.Left+2, mark.Top-scene.Bounds.Top+2, d.Index)
		} else if d.Point != nil {
			x := int(d.Point.X - scene.Bounds.Left)
			y := int(d.Point.Y - scene.Bounds.Top)
			for k := -7; k <= 7; k++ {
				visualSet(dst, x+k, y, red)
				visualSet(dst, x, y+k, red)
				visualSet(dst, x+k, y+k, color.RGBA{R: 255, G: 0, B: 255, A: 255})
				visualSet(dst, x+k, y-k, color.RGBA{R: 255, G: 0, B: 255, A: 255})
			}
			visualDrawIndex(dst, scene, int32(x+9), int32(y-5), d.Index)
		}
	}
	return dst
}

// visualDrawIndex paints a compact 3x5 digit label so the annotation can be
// correlated with JSON defect indices without relying on a system font.
func visualDrawIndex(dst *image.RGBA, scene VisualScene, sceneX, sceneY int32, index int) {
	if index <= 0 {
		return
	}
	digits := fmt.Sprintf("%d", index)
	x := int(sceneX)
	y := int(sceneY)
	// Red background patch behind the digits.
	w := len(digits)*4 + 3
	for yy := 0; yy < 7; yy++ {
		for xx := 0; xx < w; xx++ {
			visualSet(dst, x+xx, y+yy, color.RGBA{R: 190, G: 25, B: 25, A: 255})
		}
	}
	start := x + 1
	for _, ch := range digits {
		if ch < '0' || ch > '9' {
			continue
		}
		rows := visualDigits[ch-'0']
		for row := 0; row < 5; row++ {
			for col := 0; col < 3; col++ {
				if rows[row]&(1<<(2-col)) != 0 {
					visualSet(dst, start+col, y+1+row, color.RGBA{R: 255, G: 255, B: 255, A: 255})
				}
			}
		}
		start += 4
	}
	_ = scene
}

var visualDigits = [10][5]byte{
	{7, 5, 5, 5, 7},
	{2, 6, 2, 2, 7},
	{7, 1, 7, 4, 7},
	{7, 1, 7, 1, 7},
	{5, 5, 7, 1, 1},
	{7, 4, 7, 1, 7},
	{7, 4, 7, 5, 7},
	{7, 1, 1, 1, 1},
	{7, 5, 7, 5, 7},
	{7, 5, 7, 1, 7},
}

func visualDiffImage(scene VisualScene) *image.RGBA {
	w, h := int(scene.Bounds.Width()), int(scene.Bounds.Height())
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// Dim neutral base for pixels outside agreed comparison regions.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetRGBA(x, y, color.RGBA{R: 20, G: 22, B: 27, A: 255})
		}
	}
	if scene.Pixels == nil {
		return dst
	}
	ab := scene.Pixels.Bounds()
	var bb image.Rectangle
	if scene.Baseline != nil {
		bb = scene.Baseline.Bounds()
	}
	for _, reg := range scene.CompareRegions {
		for y := reg.Rect.Top; y < reg.Rect.Bottom; y++ {
			for x := reg.Rect.Left; x < reg.Rect.Right; x++ {
				dx := int(x - scene.Bounds.Left)
				dy := int(y - scene.Bounds.Top)
				if dx < 0 || dx >= w || dy < 0 || dy >= h {
					continue
				}
				ax := int(x-scene.Bounds.Left) + ab.Min.X
				ay := int(y-scene.Bounds.Top) + ab.Min.Y
				if !image.Pt(ax, ay).In(ab) {
					dst.SetRGBA(dx, dy, color.RGBA{R: 255, G: 0, B: 255, A: 255})
					continue
				}
				ar, ag, abl, aa := scene.Pixels.At(ax, ay).RGBA()
				if scene.Baseline == nil {
					dst.SetRGBA(dx, dy, color.RGBA{R: uint8(ar >> 9), G: uint8(ag >> 9), B: uint8(abl >> 9), A: 255})
					continue
				}
				bx := int(x-scene.Bounds.Left) + bb.Min.X
				by := int(y-scene.Bounds.Top) + bb.Min.Y
				if !image.Pt(bx, by).In(bb) {
					dst.SetRGBA(dx, dy, color.RGBA{R: 255, G: 0, B: 255, A: 255})
					continue
				}
				br, bg, bbl, ba := scene.Baseline.At(bx, by).RGBA()
				if ar != br || ag != bg || abl != bbl || aa != ba {
					// Changed pixel: magenta over a dim actual backdrop.
					dst.SetRGBA(dx, dy, color.RGBA{R: 255, G: 45, B: 210, A: 255})
				} else {
					dst.SetRGBA(dx, dy, color.RGBA{R: uint8(ar >> 9), G: uint8(ag >> 9), B: uint8(abl >> 9), A: 255})
				}
			}
		}
		visualDrawRect(dst, scene, reg.Rect, color.RGBA{R: 245, G: 200, B: 60, A: 255}, 1)
	}
	return dst
}
