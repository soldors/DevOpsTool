package host

import (
	"math"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
)

func p22R(l, t, w, h int32) gfx.Rect { return gfx.Rect{Left: l, Top: t, Right: l + w, Bottom: t + h} }
func p22Pl(l, t, w, h int32, maxed bool) Placement {
	return Placement{Left: l, Top: t, Width: w, Height: h, Maximized: maxed}
}

func TestP22PureWorkspaceAndScreenRectConversion(t *testing.T) {
	cases := []struct {
		name  string
		mon   gfx.Rect
		work  gfx.Rect
		wp    gfx.Rect
		tool  bool
		wantL int32
		wantT int32
		wantW int32
		wantH int32
	}{
		{"taskbar bottom non-tool", gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, gfx.Rect{Left: 100, Top: 120, Right: 800, Bottom: 620}, false, 100, 120, 700, 500},
		{"taskbar bottom tool", gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, gfx.Rect{Left: 100, Top: 120, Right: 800, Bottom: 620}, true, 100, 120, 700, 500},
		// Taskbar top 48px: non-tool wp is workspace (offset -48 Y from screen); tool wp already screen.
		{"taskbar top non-tool", gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 0, Top: 48, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 100, Top: 72, Right: 800, Bottom: 572}, false, 100, 120, 700, 500},
		{"taskbar top tool no double add", gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 0, Top: 48, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 100, Top: 120, Right: 800, Bottom: 620}, true, 100, 120, 700, 500},
		// Taskbar left 80px: non-tool wp workspace Left = screenLeft - 80; tool unchanged.
		{"taskbar left non-tool", gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 80, Top: 0, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 20, Top: 120, Right: 720, Bottom: 620}, false, 100, 120, 700, 500},
		{"taskbar left tool no double add", gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 80, Top: 0, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 100, Top: 120, Right: 800, Bottom: 620}, true, 100, 120, 700, 500},
		{"taskbar right non-tool", gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, gfx.Rect{Left: 0, Top: 0, Right: 1820, Bottom: 1080}, gfx.Rect{Left: 100, Top: 120, Right: 800, Bottom: 620}, false, 100, 120, 700, 500},
		// Secondary monitor at negative X with top taskbar: workspace keeps negative monitor X offset (NOT monitor-relative 0).
		{"secondary negative X taskbar top non-tool", gfx.Rect{Left: -1920, Top: -60, Right: 0, Bottom: 1020}, gfx.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1020}, gfx.Rect{Left: -1500, Top: 40, Right: -900, Bottom: 640}, false, -1500, 100, 600, 600},
		{"secondary negative X taskbar top tool", gfx.Rect{Left: -1920, Top: -60, Right: 0, Bottom: 1020}, gfx.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1020}, gfx.Rect{Left: -1500, Top: 100, Right: -900, Bottom: 700}, true, -1500, 100, 600, 600},
		// Secondary monitor at positive Y (below primary) with taskbar left offset: dx = work.Left - monitor.Left = 48, dy = 0.
		{"secondary below taskbar left non-tool", gfx.Rect{Left: 100, Top: 1080, Right: 2020, Bottom: 2160}, gfx.Rect{Left: 148, Top: 1080, Right: 2020, Bottom: 2160}, gfx.Rect{Left: 260, Top: 1200, Right: 860, Bottom: 1700}, false, 308, 1200, 600, 500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := workspaceToScreenRect(tc.wp, tc.mon, tc.work, tc.tool)
			if !ok {
				t.Fatalf("workspaceToScreenRect ok=false for %+v", tc.wp)
			}
			want := p22R(tc.wantL, tc.wantT, tc.wantW, tc.wantH)
			if got != want {
				t.Fatalf("workspaceToScreenRect(%+v tool=%v) = %+v, want %+v", tc.wp, tc.tool, got, want)
			}
			back, okB := screenToWorkspaceRect(got, tc.mon, tc.work, tc.tool)
			if !okB || back != tc.wp {
				t.Fatalf("inverse roundtrip mismatch: got %+v ok=%v want %+v", back, okB, tc.wp)
			}
		})
	}
	// Invalid rect inputs rejected.
	if _, ok := workspaceToScreenRect(gfx.Rect{Left: 10, Top: 10, Right: 5, Bottom: 20}, gfx.Rect{}, gfx.Rect{}, false); ok {
		t.Fatal("inverted wp rect must be rejected")
	}
}

func TestP22PurePlacementProbeRectOverflow(t *testing.T) {
	cases := []struct {
		in   Placement
		want gfx.Rect
	}{
		{p22Pl(10, 20, 300, 200, false), gfx.Rect{Left: 10, Top: 20, Right: 310, Bottom: 220}},
		{p22Pl(10, 20, 0, -5, false), gfx.Rect{Left: 10, Top: 20, Right: 11, Bottom: 21}}, // width/height floored to 1
		{p22Pl(math.MaxInt32-100, math.MaxInt32-100, 400, 400, false), gfx.Rect{Left: math.MaxInt32 - 100, Top: math.MaxInt32 - 100, Right: math.MaxInt32, Bottom: math.MaxInt32}},
		{p22Pl(math.MaxInt32-10, -300, 20, 50, false), gfx.Rect{Left: math.MaxInt32 - 10, Top: -300, Right: math.MaxInt32, Bottom: -250}},
		{p22Pl(math.MinInt32, math.MinInt32, math.MaxInt32, math.MaxInt32, false), gfx.Rect{Left: math.MinInt32, Top: math.MinInt32, Right: -1, Bottom: -1}},
		{p22Pl(math.MaxInt32, math.MaxInt32, math.MaxInt32, math.MaxInt32, false), gfx.Rect{Left: math.MaxInt32, Top: math.MaxInt32, Right: math.MaxInt32, Bottom: math.MaxInt32}},
	}
	for i, tc := range cases {
		got := placementProbeRect(tc.in)
		if got != tc.want {
			t.Errorf("case %d placementProbeRect(%+v) = %+v want %+v", i, tc.in, got, tc.want)
		}
		if got.Right < got.Left || got.Bottom < got.Top {
			t.Errorf("case %d probe rect inverted: %+v", i, got)
		}
	}
}

func TestP22PureResolveWindowStatePlacementMatrix(t *testing.T) {
	baseState := func(key string, normal Placement, refWork gfx.Rect, dpi int32, monID string) WindowState {
		return WindowState{
			Version: WindowStateVersion, Key: key, Normal: normal,
			RefWorkArea: refWork, DPI: dpi, Maximized: normal.Maximized, MonitorID: monID,
		}
	}

	t.Run("topology and priority table", func(t *testing.T) {
		// Monitors in physical pixels; work areas precomputed by hand.
		leftMon := MonitorArea{Bounds: gfx.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1080}, WorkArea: gfx.Rect{Left: -1920, Top: 60, Right: 0, Bottom: 1080}, DPI: 144, DeviceName: "LEFT", Primary: false}
		rightMon := MonitorArea{Bounds: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, WorkArea: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, DPI: 96, DeviceName: "RIGHT", Primary: true}
		topMon := MonitorArea{Bounds: gfx.Rect{Left: 0, Top: -1080, Right: 1920, Bottom: 0}, WorkArea: gfx.Rect{Left: 80, Top: -1080, Right: 1920, Bottom: -48}, DPI: 120, DeviceName: "TOP", Primary: false}

		cases := []struct {
			name   string
			st     WindowState
			mons   []MonitorArea
			minW   int32
			minH   int32
			want   Placement
			wantOK bool
		}{
			{
				name: "identity unchanged same work area and DPI",
				st:   baseState("w1", p22Pl(250, 140, 800, 600, false), rightMon.WorkArea, 96, "RIGHT"),
				mons: []MonitorArea{leftMon, rightMon}, minW: 240, minH: 120,
				want: p22Pl(250, 140, 800, 600, false), wantOK: true,
			},
			{
				// Left monitor work Left=-1920 Top=60. relX = -1700-(-1920)=220, relY = 120-60=60.
				// DPI 96 -> 144 (1.5): left = -1920+330 = -1590, top = 60+90 = 150, W = 1500, H = 900 (fits 1920x1020).
				name: "left negative monitor taskbar top DPI scale once",
				st:   baseState("w1", p22Pl(-1700, 120, 1000, 600, false), leftMon.WorkArea, 96, "LEFT"),
				mons: []MonitorArea{rightMon, leftMon}, minW: 240, minH: 120,
				want: p22Pl(-1590, 150, 1500, 900, false), wantOK: true,
			},
			{
				// Top monitor work = (80,-1080)-(1920,-48). relX = -200? Use Left = 200 -> relX = 120; Top = -900 -> relY = 180.
				// Target top monitor DPI stays 120 but offset by monitor origin: W_new Left=80 Top=-1080 -> left = 80+120=200, top = -1080+180=-900.
				name: "top negative Y monitor identity",
				st:   baseState("w1", p22Pl(200, -900, 700, 500, false), topMon.WorkArea, 120, "TOP"),
				mons: []MonitorArea{topMon, rightMon}, minW: 200, minH: 100,
				want: p22Pl(200, -900, 700, 500, false), wantOK: true,
			},
			{
				// Primary/secondary swapped: DISPLAY_A moved from (0,0) to (-1920,0); DISPLAY_B now primary at (0,0).
				// Input order puts B first; MonitorID must win over primary flag or array position.
				name: "primary secondary swapped by logical monitor ID",
				st:   baseState("editor", p22Pl(200, 100, 800, 600, false), gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, 96, "DISPLAY_A"),
				mons: []MonitorArea{
					{Bounds: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, WorkArea: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, DPI: 96, DeviceName: "DISPLAY_B", Primary: true},
					{Bounds: gfx.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1080}, WorkArea: gfx.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1040}, DPI: 96, DeviceName: "DISPLAY_A", Primary: false},
				}, minW: 240, minH: 120,
				want: p22Pl(-1720, 100, 800, 600, false), wantOK: true,
			},
			{
				// Saved on unplugged monitor at X=1920..3840, window at Left=2100 W=900 -> [2100..3000] overlaps no remaining work area.
				// Nearest work area by Manhattan gap: primary d=180 vs left monitor d=2100 -> primary.
				// relX = 2100 - 1920 = 180; relY = 200 - 0 = 200 -> primary origin (0,0) -> left=180 top=200.
				name: "unplugged secondary falls to nearest work area",
				st:   baseState("gone", p22Pl(2100, 200, 900, 600, false), gfx.Rect{Left: 1920, Top: 0, Right: 3840, Bottom: 1040}, 96, "GONE_MON"),
				mons: []MonitorArea{
					{Bounds: gfx.Rect{Left: -1280, Top: 0, Right: 0, Bottom: 1024}, WorkArea: gfx.Rect{Left: -1280, Top: 0, Right: 0, Bottom: 1000}, DPI: 96, DeviceName: "LEFT_REMAIN", Primary: false},
					{Bounds: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, WorkArea: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, DPI: 96, DeviceName: "PRIMARY_NOW", Primary: true},
				}, minW: 240, minH: 120,
				want: p22Pl(180, 200, 900, 600, false), wantOK: true,
			},
			{
				// Original monitor unplugged: RefWorkArea=(4000,0)-(5200,1040) has center (4600,520) outside both remaining work areas,
				// and MonitorID="UNPLUGGED_ORIG" absent -> Priority 1 does NOT match.
				// Saved window rect [1700..2600] overlaps M_LEFT (0..1920) by width 220 and M_RIGHT (1920..3840) by width 680 -> max intersection picks M_RIGHT.
				// relX = 1700 - 4000 = -2300 -> left = 1920 - 2300 = -380 -> clamped to [1920, 3840-900=2940] -> 1920; top = 0 + (200-0) = 200.
				name: "max visible intersection after original monitor gone",
				st:   baseState("overlap", p22Pl(1700, 200, 900, 600, false), gfx.Rect{Left: 4000, Top: 0, Right: 5200, Bottom: 1040}, 96, "UNPLUGGED_ORIG"),
				mons: []MonitorArea{
					{Bounds: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, WorkArea: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, DPI: 96, DeviceName: "M_LEFT", Primary: true},
					{Bounds: gfx.Rect{Left: 1920, Top: 0, Right: 3840, Bottom: 1080}, WorkArea: gfx.Rect{Left: 1920, Top: 0, Right: 3840, Bottom: 1040}, DPI: 96, DeviceName: "M_RIGHT", Primary: false},
				}, minW: 240, minH: 120,
				want: p22Pl(1920, 200, 900, 600, false), wantOK: true,
			},
			{
				// RDP shrink from 2560x1528 @144 DPI to 1280x720 @96 DPI; MonitorID matches same virtual display.
				// relX = 1500 -> 1500*96/144 = 1000 -> clamp to [0, 1280-800=480] -> 480; relY=800 -> 533.33 round 533 -> clamp [0,120] -> 120; W=800 H=600.
				name: "RDP shrink via MonitorID work area relative",
				st: WindowState{Version: WindowStateVersion, Key: "rdp", Normal: p22Pl(1500, 800, 1200, 900, false),
					RefWorkArea: gfx.Rect{Left: 0, Top: 0, Right: 2560, Bottom: 1528}, DPI: 144, MonitorID: "RDP_DISP"},
				mons: []MonitorArea{{Bounds: gfx.Rect{Left: 0, Top: 0, Right: 1280, Bottom: 800}, WorkArea: gfx.Rect{Left: 0, Top: 0, Right: 1280, Bottom: 720}, DPI: 96, DeviceName: "RDP_DISP", Primary: true}},
				minW: 240, minH: 120,
				want: p22Pl(480, 120, 800, 600, false), wantOK: true,
			},
			{
				// Tiny work area (40,30)-(180,110) is 140x80 smaller than min 240x120 -> fit work area so title bar & close button inside.
				name: "tiny work area smaller than minimum size",
				st: WindowState{Version: WindowStateVersion, Key: "tiny", Normal: p22Pl(100, 50, 900, 600, false),
					RefWorkArea: gfx.Rect{Left: 40, Top: 30, Right: 180, Bottom: 110}, DPI: 96, MonitorID: "TINY"},
				mons: []MonitorArea{{Bounds: gfx.Rect{Left: 40, Top: 0, Right: 200, Bottom: 140}, WorkArea: gfx.Rect{Left: 40, Top: 30, Right: 180, Bottom: 110}, DPI: 96, DeviceName: "TINY", Primary: true}},
				minW: 240, minH: 120,
				want: p22Pl(40, 30, 140, 80, false), wantOK: true,
			},
			{
				// Taskbar changes from bottom (work bottom 1040) to left (work Left=80) on same monitor without MonitorID:
				// RefWorkArea = (0,0)-(1920,1040), new WorkArea = (80,0)-(1920,1080). RefWorkArea center (960,520) inside new work area -> original monitor.
				// relX = 200, relY = 120 -> new origin (80,0) -> left = 80+200 = 280, top = 0+120 = 120.
				name: "taskbar bottom to left work area offset",
				st:   baseState("tb", p22Pl(200, 120, 800, 600, false), gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, 96, ""),
				mons: []MonitorArea{{Bounds: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, WorkArea: gfx.Rect{Left: 80, Top: 0, Right: 1920, Bottom: 1080}, DPI: 96, DeviceName: "", Primary: true}},
				minW: 0, minH: 0,
				want: p22Pl(280, 120, 800, 600, false), wantOK: true,
			},
			{
				name: "maximized flag preserved and normal rect kept",
				st: WindowState{Version: WindowStateVersion, Key: "mx", Normal: p22Pl(100, 80, 800, 600, true),
					RefWorkArea: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, DPI: 96, Maximized: true, MonitorID: "M"},
				mons: []MonitorArea{{Bounds: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, WorkArea: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, DPI: 96, DeviceName: "M", Primary: true}},
				minW: 0, minH: 0,
				want: p22Pl(100, 80, 800, 600, true), wantOK: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := ResolveWindowStatePlacement(tc.st, tc.mons, tc.minW, tc.minH)
				if ok != tc.wantOK || got != tc.want {
					t.Fatalf("ResolveWindowStatePlacement got (%+v, %v), want (%+v, %v)", got, ok, tc.want, tc.wantOK)
				}
				// Also verify output fits inside its target monitor work area (or equals expected) and int32 Left+Width safe:
				if ok && (int64(got.Left)+int64(got.Width) > math.MaxInt32 || int64(got.Top)+int64(got.Height) > math.MaxInt32) {
					t.Fatalf("output Left+Width or Top+Height overflows int32: %+v", got)
				}
				// Repeating same pure resolve with unchanged inputs 100 times never drifts:
				for r := 0; r < 100; r++ {
					again, okA := ResolveWindowStatePlacement(tc.st, tc.mons, tc.minW, tc.minH)
					if !okA || again != tc.want {
						t.Fatalf("round %d drifted: got (%+v,%v) want %+v", r, again, okA, tc.want)
					}
				}
			})
		}
	})

	t.Run("invalid states and unreliable work areas return false for default placement", func(t *testing.T) {
		validBase := WindowState{
			Version: WindowStateVersion, Key: "valid", Normal: p22Pl(10, 10, 800, 600, false),
			RefWorkArea: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, DPI: 96, MonitorID: "M",
		}
		goodMons := []MonitorArea{{Bounds: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}, WorkArea: gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}, DPI: 96, DeviceName: "M", Primary: true}}
		cases := []struct {
			name string
			mut  func(s *WindowState)
			minW int32
			minH int32
			mons []MonitorArea
		}{
			{"version zero", func(s *WindowState) { s.Version = 0 }, 0, 0, goodMons},
			{"version unknown future", func(s *WindowState) { s.Version = 2 }, 0, 0, goodMons},
			{"version negative", func(s *WindowState) { s.Version = -1 }, 0, 0, goodMons},
			{"empty logical key", func(s *WindowState) { s.Key = "" }, 0, 0, goodMons},
			{"overlong logical key", func(s *WindowState) { s.Key = strings.Repeat("k", 129) }, 0, 0, goodMons},
			{"zero width", func(s *WindowState) { s.Normal.Width = 0 }, 0, 0, goodMons},
			{"negative width", func(s *WindowState) { s.Normal.Width = -50 }, 0, 0, goodMons},
			{"zero height", func(s *WindowState) { s.Normal.Height = 0 }, 0, 0, goodMons},
			{"negative height", func(s *WindowState) { s.Normal.Height = -1 }, 0, 0, goodMons},
			{"normal int32 sum overflow", func(s *WindowState) { s.Normal.Left = math.MaxInt32 - 10; s.Normal.Width = 20 }, 0, 0, goodMons},
			{"empty ref work area", func(s *WindowState) { s.RefWorkArea = gfx.Rect{} }, 0, 0, goodMons},
			{"inverted ref work area", func(s *WindowState) { s.RefWorkArea = gfx.Rect{Left: 50, Top: 10, Right: 20, Bottom: 100} }, 0, 0, goodMons},
			{"zero DPI", func(s *WindowState) { s.DPI = 0 }, 0, 0, goodMons},
			{"negative DPI", func(s *WindowState) { s.DPI = -96 }, 0, 0, goodMons},
			{"huge invalid DPI", func(s *WindowState) { s.DPI = 5000 }, 0, 0, goodMons},
			{"negative min width param", func(s *WindowState) {}, -1, 0, goodMons},
			{"negative min height param", func(s *WindowState) {}, 0, -5, goodMons},
			{"nil monitors no reliable work area", func(s *WindowState) {}, 0, 0, nil},
			{"empty monitors slice", func(s *WindowState) {}, 0, 0, []MonitorArea{}},
			{"all work areas empty", func(s *WindowState) {}, 0, 0, []MonitorArea{{Bounds: gfx.Rect{Right: 100, Bottom: 100}, WorkArea: gfx.Rect{}, DPI: 96}}},
			{"all monitor DPI invalid", func(s *WindowState) {}, 0, 0, []MonitorArea{{Bounds: gfx.Rect{Right: 100, Bottom: 100}, WorkArea: gfx.Rect{Right: 100, Bottom: 90}, DPI: 0}}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				st := validBase
				st.Normal = validBase.Normal
				tc.mut(&st)
				got, ok := ResolveWindowStatePlacement(st, tc.mons, tc.minW, tc.minH)
				if ok {
					t.Fatalf("expected ok=false, got (%+v, true) for %+v", got, st)
				}
				if got != (Placement{}) {
					t.Fatalf("expected zero Placement on ok=false, got %+v", got)
				}
			})
		}
	})
}

func TestP22PureDPICrossMatrixAnd100RepeatNoDrift(t *testing.T) {
	dpis := []int32{96, 120, 144, 168, 192}
	// Target work area on a negative-coordinate secondary monitor so negative offsets are tested too.
	wn := gfx.Rect{Left: -2560, Top: -120, Right: 0, Bottom: 1280}
	refW := gfx.Rect{Left: -2560, Top: -120, Right: 0, Bottom: 1280}
	tgt := MonitorArea{Bounds: gfx.Rect{Left: -2560, Top: -120, Right: 0, Bottom: 1360}, WorkArea: wn, DPI: 96, DeviceName: "DPI_MON", Primary: false}
	_ = tgt

	// Independent expected helper using stdlib math.Round on exact integer products (not production mulDiv).
	roundRatio := func(v, num, den int64) int64 { return int64(math.Round(float64(v*num) / float64(den))) }

	for _, ds := range dpis {
		for _, dt := range dpis {
			// Base offset relative to work area (240, 160), size (960, 640).
			relX, relY, w0, h0 := int64(240), int64(160), int64(960), int64(640)
			st := WindowState{
				Version: WindowStateVersion, Key: "dpi-win",
				Normal:      Placement{Left: int32(int64(refW.Left) + relX), Top: int32(int64(refW.Top) + relY), Width: int32(w0), Height: int32(h0)},
				RefWorkArea: refW, DPI: ds, MonitorID: "DPI_MON",
			}
			mons := []MonitorArea{{
				Bounds: gfx.Rect{Left: -2560, Top: -120, Right: 0, Bottom: 1360}, WorkArea: wn, DPI: dt, DeviceName: "DPI_MON", Primary: true,
			}}
			// Target work area (wn) is fixed physical px; target monitor DPI is dt:
			clampExp := func(v, lo, hi int64) int64 {
				if v < lo {
					return lo
				}
				if v > hi {
					return hi
				}
				return v
			}
			wantW := roundRatio(w0, int64(dt), int64(ds))
			wantH := roundRatio(h0, int64(dt), int64(ds))
			wantL := clampExp(int64(wn.Left)+roundRatio(relX, int64(dt), int64(ds)), int64(wn.Left), int64(wn.Right)-wantW)
			wantT := clampExp(int64(wn.Top)+roundRatio(relY, int64(dt), int64(ds)), int64(wn.Top), int64(wn.Bottom)-wantH)
			want := p22Pl(int32(wantL), int32(wantT), int32(wantW), int32(wantH), false)
			got, ok := ResolveWindowStatePlacement(st, mons, 240, 120)
			if !ok || got != want {
				t.Fatalf("DPI %d->%d: got (%+v,%v) want %+v", ds, dt, got, ok, want)
			}

			// 100-round iterative recapture -> re-resolve fixed-point check on non-trivial pair:
			// Simulate capture at restored placement on target monitor and resolve again 100 times; must stay identical.
			cur := st
			first, okF := ResolveWindowStatePlacement(cur, mons, 240, 120)
			if !okF || first != want {
				t.Fatalf("initial resolve mismatch %d->%d", ds, dt)
			}
			for r := 0; r < 100; r++ {
				// Recapture at current target placement with target RefWorkArea and target DPI dt:
				cur = WindowState{
					Version: WindowStateVersion, Key: "dpi-win",
					Normal:      Placement{Left: first.Left, Top: first.Top, Width: first.Width, Height: first.Height},
					RefWorkArea: wn, DPI: dt, MonitorID: "DPI_MON",
				}
				next, okN := ResolveWindowStatePlacement(cur, mons, 240, 120)
				if !okN || next != first {
					t.Fatalf("DPI %d->%d round %d drifted: got (%+v,%v) first %+v", ds, dt, r, next, okN, first)
				}
				first = next
			}
		}
	}
}

func TestP22PureInt32ExtremesAndOverflowSafety(t *testing.T) {
	// Saturating area multiply: 4e9 * 4e9 = 1.6e19 > MaxInt64 (9.22e18) must saturate, never wrap negative.
	if got := satMulInt64(4_000_000_000, 4_000_000_000); got != math.MaxInt64 {
		t.Fatalf("satMulInt64 overflow: got %d want %d", got, int64(math.MaxInt64))
	}
	if got := satMulInt64(0, 4_000_000_000); got != 0 {
		t.Fatalf("satMulInt64 zero = %d", got)
	}

	// Manhattan gap at int32 extremes: gap from MinInt32 to +2147483000 is ~4.29e9 (squared would be ~1.8e19 > MaxInt64).
	d := manhattanGapInt64(2147483000, 0, 2147483400, 100, math.MinInt32, 0, math.MinInt32+1000, 100)
	// Horizontal gap: MinInt32+1000 - ... rect left=2147483000 > wr=(MinInt32+1000) -> dx = 2147483000 - (-2147482648) = 4294965648.
	if d != 4294965648 {
		t.Fatalf("manhattanGapInt64 extreme = %d want 4294965648", d)
	}

	// Work area placed near MaxInt32: output Left + Width must remain <= MaxInt32 and never invert.
	wExtreme := gfx.Rect{Left: 2147483000, Top: 2147483000, Right: 2147483600, Bottom: math.MaxInt32}
	st := WindowState{
		Version: WindowStateVersion, Key: "extreme",
		Normal:      Placement{Left: 2147483100, Top: 2147483100, Width: 500, Height: 500},
		RefWorkArea: wExtreme, DPI: 96, MonitorID: "EXT",
	}
	mons := []MonitorArea{{Bounds: wExtreme, WorkArea: wExtreme, DPI: 96, DeviceName: "EXT", Primary: true}}
	got, ok := ResolveWindowStatePlacement(st, mons, 100, 100)
	if !ok {
		t.Fatal("expected resolve on extreme positive work area ok=true")
	}
	// Work width = 600 -> wantW=500, minW=100 -> outW=500; left initial = 2147483000 + (2147483100-2147483000)=2147483100; clamp hi = 2147483600-500 = 2147483100 -> left = 2147483100.
	want := p22Pl(2147483100, 2147483100, 500, 500, false)
	if got != want {
		t.Fatalf("extreme positive resolve = %+v want %+v", got, want)
	}
	if int64(got.Left)+int64(got.Width) > math.MaxInt32 {
		t.Fatal("Left+Width overflowed int32")
	}

	// Work area at MinInt32 origin:
	wMin := gfx.Rect{Left: math.MinInt32, Top: math.MinInt32, Right: math.MinInt32 + 2000, Bottom: math.MinInt32 + 2000}
	stMin := st
	stMin.Normal = p22Pl(math.MinInt32+100, math.MinInt32+50, 800, 600, false)
	stMin.RefWorkArea = wMin
	gotMin, okMin := ResolveWindowStatePlacement(stMin, []MonitorArea{{Bounds: wMin, WorkArea: wMin, DPI: 96, DeviceName: "EXT", Primary: true}}, 0, 0)
	if !okMin || gotMin.Left < math.MinInt32 {
		t.Fatalf("extreme MinInt32 resolve failed: %+v ok=%v", gotMin, okMin)
	}
	if int64(gotMin.Left)+int64(gotMin.Width) > math.MaxInt32 || gotMin.Width < 1 {
		t.Fatalf("MinInt32 output invalid: %+v", gotMin)
	}

	// Two monitors with overlapping candidate rect of huge area: larger area must win even if areas saturate.
	hugeMons := []MonitorArea{
		{Bounds: gfx.Rect{Left: math.MinInt32, Top: math.MinInt32, Right: math.MinInt32 + 2_000_000_000, Bottom: math.MinInt32 + 2_000_000_000},
			WorkArea: gfx.Rect{Left: math.MinInt32, Top: math.MinInt32, Right: math.MinInt32 + 2_000_000_000, Bottom: math.MinInt32 + 2_000_000_000}, DPI: 96, DeviceName: "H1"},
		{Bounds: gfx.Rect{Left: math.MinInt32 + 1_500_000_000, Top: math.MinInt32, Right: math.MinInt32 + 1_500_000_000 + 1_000_000_000, Bottom: math.MinInt32 + 1_000_000_000},
			WorkArea: gfx.Rect{Left: math.MinInt32 + 1_500_000_000, Top: math.MinInt32, Right: math.MinInt32 + 1_500_000_000 + 1_000_000_000, Bottom: math.MinInt32 + 1_000_000_000}, DPI: 96, DeviceName: "H2"},
	}
	stHuge := WindowState{
		Version: WindowStateVersion, Key: "huge",
		Normal:      Placement{Left: math.MinInt32 + 1_800_000_000, Top: math.MinInt32 + 100, Width: 500_000_000, Height: 500_000_000},
		RefWorkArea: hugeMons[1].WorkArea, DPI: 96, MonitorID: "H2", // MonitorID H2 -> original monitor H2 preferred
	}
	if p, okH := ResolveWindowStatePlacement(stHuge, hugeMons, 0, 0); !okH || p.Width < 1 || p.Left < int32(math.MinInt32+1_500_000_000) {
		t.Fatalf("huge monitor geometry failed: %+v ok=%v", p, okH)
	}
}

func TestP22PureRecheckWindowPlacementMatrix(t *testing.T) {
	wn := gfx.Rect{Left: 0, Top: 0, Right: 1280, Bottom: 720}
	mons := []MonitorArea{{Bounds: gfx.Rect{Left: 0, Top: 0, Right: 1280, Bottom: 800}, WorkArea: wn, DPI: 96, DeviceName: "M", Primary: true}}

	cases := []struct {
		name   string
		cur    Placement
		mons   []MonitorArea
		minW   int32
		minH   int32
		want   Placement
		wantOK bool
	}{
		{
			name: "well placed window not moved",
			cur:  p22Pl(100, 50, 900, 600, false), mons: mons, minW: 240, minH: 120,
			want: p22Pl(100, 50, 900, 600, false), wantOK: false,
		},
		{
			// Straddling horizontally left edge (< work Left) with top-center inside work area and bottom inside -> not moved.
			name: "horizontal straddler not moved",
			cur:  p22Pl(-150, 20, 600, 400, false), mons: mons, minW: 240, minH: 120,
			want: p22Pl(-150, 20, 600, 400, false), wantOK: false,
		},
		{
			// Title bar above work area top (Top = -120 -> top-center point outside half-open work area) -> pulled down to Top=0.
			name: "title bar above top corrected to work top",
			cur:  p22Pl(100, -120, 800, 500, false), mons: mons, minW: 240, minH: 120,
			want: p22Pl(100, 0, 800, 500, false), wantOK: true,
		},
		{
			// Bottom hanging below work area bottom (ct=200 h=600 -> bottom=800 > 720, ch<=720, top-center inside): nudged to top = 720-600 = 120.
			name: "window bottom below work bottom nudged up",
			cur:  p22Pl(100, 200, 800, 600, false), mons: mons, minW: 240, minH: 120,
			want: p22Pl(100, 120, 800, 600, false), wantOK: true,
		},
		{
			// Off all monitors at Left=50000 -> nearest work area W=(0,0,1280,720):
			// left clamp [0, 1280-800=480] -> 480, top = 100 (inside [0, 120]) -> (480,100).
			name: "removed monitor offscreen moved to nearest work area",
			cur:  p22Pl(50000, 100, 800, 600, false), mons: mons, minW: 240, minH: 120,
			want: p22Pl(480, 100, 800, 600, false), wantOK: true,
		},
		{
			// RDP shrink: current 1920x1080 larger than 1280x720 work area -> shrunk to work area WITHOUT DPI scaling current size.
			name: "RDP shrink oversized window fit without DPI rescale",
			cur:  p22Pl(0, 0, 1920, 1080, false), mons: mons, minW: 200, minH: 100,
			want: p22Pl(0, 0, 1280, 720, false), wantOK: true,
		},
		{
			// Tiny current width 50 (< minW 240) but offscreen -> raised to minW=240 and positioned in work area; top 600 -> bottom 600+400=1000 > 720 -> top = 720-400=320.
			name: "offscreen tiny window gets min size capped by work area",
			cur:  p22Pl(900, 600, 50, 400, false), mons: mons, minW: 240, minH: 120,
			want: p22Pl(900, 320, 240, 400, false), wantOK: true,
		},
		{
			// Tiny work area 150x80 smaller than min size and window -> fits work area entirely (title bar & close button reachable).
			name: "tiny work area recheck fits whole window",
			cur:  p22Pl(500, 500, 600, 500, false),
			mons: []MonitorArea{{Bounds: gfx.Rect{Left: 10, Top: 10, Right: 200, Bottom: 150}, WorkArea: gfx.Rect{Left: 10, Top: 20, Right: 160, Bottom: 100}, DPI: 96, DeviceName: "T", Primary: true}},
			minW: 240, minH: 120,
			want: p22Pl(10, 20, 150, 80, false), wantOK: true,
		},
		{
			name: "Maximized flag never flipped on correction",
			cur:  p22Pl(50000, 100, 800, 600, true), mons: mons, minW: 0, minH: 0,
			want: p22Pl(480, 100, 800, 600, true), wantOK: true,
		},
		{
			name: "invalid zero width untouched", cur: p22Pl(50000, 100, 0, 600, false), mons: mons, minW: 0, minH: 0,
			want: p22Pl(50000, 100, 0, 600, false), wantOK: false,
		},
		{
			name: "negative min width untouched", cur: p22Pl(50000, 100, 800, 600, false), mons: mons, minW: -1, minH: 0,
			want: p22Pl(50000, 100, 800, 600, false), wantOK: false,
		},
		{
			name: "no monitors untouched", cur: p22Pl(50000, 100, 800, 600, false), mons: nil, minW: 0, minH: 0,
			want: p22Pl(50000, 100, 800, 600, false), wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := RecheckWindowPlacement(tc.cur, tc.mons, tc.minW, tc.minH)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("RecheckWindowPlacement got (%+v,%v) want (%+v,%v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
