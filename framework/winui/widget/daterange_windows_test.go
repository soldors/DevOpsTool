package widget

import (
	"testing"
	"time"

	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

func TestDateRangePresetsAndOrder(t *testing.T) {
	zone := time.FixedZone("range", 8*3600)
	now := time.Date(2024, 3, 15, 15, 30, 0, 0, zone)
	day := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, zone)
	}
	for i := 0; i < 4; i++ {
		r := dateRangePreset(i, now)
		if r.End.Before(r.Start) || r.Start.Hour() != 0 || r.End.Hour() != 0 {
			t.Fatalf("preset %d invalid: %+v", i, r)
		}
	}
	if r := dateRangePreset(0, now); !r.Start.Equal(day(2024, 3, 15)) || !r.End.Equal(r.Start) {
		t.Fatal("today preset", r)
	}
	if r := dateRangePreset(1, now); !r.Start.Equal(day(2024, 3, 9)) || !r.End.Equal(day(2024, 3, 15)) {
		t.Fatal("7 day preset", r)
	}
	if r := dateRangePreset(2, now); !r.Start.Equal(day(2024, 2, 15)) || !r.End.Equal(day(2024, 3, 15)) {
		t.Fatal("30 day preset", r)
	}
	if r := dateRangePreset(3, now); !r.Start.Equal(day(2024, 3, 1)) || !r.End.Equal(day(2024, 3, 15)) {
		t.Fatal("month preset", r)
	}
	n := normalizeDateRange(DateRange{
		Start: time.Date(2024, 4, 10, 23, 50, 0, 0, zone),
		End:   time.Date(2024, 4, 2, 1, 2, 0, 0, zone),
	})
	if !n.Start.Equal(day(2024, 4, 2)) || !n.End.Equal(day(2024, 4, 10)) {
		t.Fatal("reverse range was not normalized", n)
	}

	v := &dateRangeView{month: day(2024, 3, 1), start: day(2024, 3, 8), end: day(2024, 3, 12), now: now}
	v.Activate(nil, 0, 120) // 20
	if !v.awaiting || !v.start.Equal(day(2024, 3, 20)) || !v.end.Equal(v.start) {
		t.Fatal("first click did not start a new range", v.start, v.end, v.awaiting)
	}
	v.Activate(nil, 0, 105) // 5: reverse order is corrected
	if v.awaiting || !v.start.Equal(day(2024, 3, 5)) || !v.end.Equal(day(2024, 3, 20)) {
		t.Fatal("second click did not order the range", v.start, v.end)
	}
	v.Activate(nil, 0, 3)
	if !sameDateRange(DateRange{Start: v.start, End: v.end}, dateRangePreset(2, now)) {
		t.Fatal("preset activation did not set the range")
	}
	v.Activate(nil, 0, 8) // next year
	if v.month.Year() != 2025 {
		t.Fatal("year navigation", v.month)
	}

	var chosen DateRange
	count := 0
	err := host.Run(func(a *host.App) error {
		owner, err := a.Open(host.Options{Width: 600, Height: 500}, &page{})
		if err != nil {
			return err
		}
		defer owner.Close()
		if _, err := OpenDateRangePicker(nil, DateRange{}, nil); err == nil {
			t.Fatal("nil owner accepted")
		}
		if !owner.Post(func() {
			initial := DateRange{Start: day(2024, 3, 10), End: day(2024, 3, 20)}
			picker, e := OpenDateRangePicker(owner, initial, func(r DateRange) {
				chosen, count = r, count+1
			})
			if e != nil {
				t.Error(e)
				return
			}
			if picker.Snapshot() == nil {
				t.Error("empty date range frame")
			}
			h := win32.Active()
			box := win32.Client(h)
			x, y := box.Right-50*picker.DPI()/96, box.Bottom-28*picker.DPI()/96
			pt := uintptr(y)<<16 | uintptr(x)
			win32.Send(h, 0x201, 1, pt)
			win32.Send(h, 0x202, 0, pt)
			picker.Snapshot()
		}) {
			t.Fatal("post failed")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || !sameDateRange(chosen, DateRange{Start: day(2024, 3, 10), End: day(2024, 3, 20)}) {
		t.Fatalf("apply callback = %+v x%d", chosen, count)
	}

	err = host.Run(func(a *host.App) error {
		fieldPage := &dateRangeFieldPage{}
		w, err := a.Open(host.Options{Width: 420, Height: 250}, fieldPage)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("missing date range field frame")
		}
		if fieldPage.disabled != (host.State{}) {
			t.Fatalf("disabled date range field has state %+v", fieldPage.disabled)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type dateRangeFieldPage struct {
	state, disabled host.State
	value           DateRange
}

func (p *dateRangeFieldPage) Draw(f *host.Frame) {
	r := rect(f.Px(10), f.Px(40), f.Px(380), f.Px(74))
	p.value = DateRange{
		Start: time.Date(2024, 5, 1, 0, 0, 0, 0, time.Local),
		End:   time.Date(2024, 5, 9, 0, 0, 0, 0, time.Local),
	}
	p.state = DateRangeField(f, f.ID(1), 61, r, p.value, "选择日期范围", false)
	p.disabled = DateRangeField(f, f.ID(2), 62, r, DateRange{}, "选择日期范围", true)
}

func (p *dateRangeFieldPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}
