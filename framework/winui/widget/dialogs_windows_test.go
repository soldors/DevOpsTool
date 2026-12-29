package widget

import (
	"testing"
	"time"

	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

func TestCalendarAndMessage(t *testing.T) {
	zone := time.FixedZone("test", 8*3600)
	date := time.Date(2024, 1, 31, 14, 58, 12, 0, zone)
	v := dateView{date: date, clock: true}
	v.shift(1)
	if v.date.Day() != 29 || v.date.Month() != 2 {
		t.Fatal(v.date)
	}
	v.shift(12)
	if v.date.Day() != 28 || v.date.Year() != 2025 {
		t.Fatal(v.date)
	}
	v.Activate(nil, 0, 103)
	v.Activate(nil, 0, 212)
	if v.date.Hour() != 3 || v.date.Minute() != 12 || v.date.Location() != zone {
		t.Fatal(v.date)
	}
	if _, err := OpenMessage(nil, "", "", nil, nil); err == nil {
		t.Fatal("accepted empty actions")
	}
	var result time.Time
	err := host.Run(func(app *host.App) error {
		owner, err := app.Open(host.Options{Width: 540, Height: 500}, &page{})
		if err != nil {
			return err
		}
		defer owner.Close()
		if _, ok, err := owner.ChooseFolder("目录"); ok || err == nil {
			t.Error("folder dialog not isolated")
		}
		count := 0
		msg, err := OpenMessage(owner, "确认", "第一行\n第二行", []string{"取消", "确定"}, func(i int) { count += i })
		if err != nil {
			return err
		}
		if msg.Snapshot() == nil {
			t.Error("empty message frame")
		}
		clickApply := func(w *host.Window) {
			h := win32.Active()
			box := win32.Client(h)
			x, y := box.Right-50*w.DPI()/96, box.Bottom-28*w.DPI()/96
			pt := uintptr(y)<<16 | uintptr(x)
			win32.Send(h, 0x201, 1, pt)
			win32.Send(h, 0x202, 0, pt)
		}
		clickApply(msg)
		clickApply(msg)
		if count != 1 {
			t.Error("duplicate confirmation")
		}
		if !owner.Post(func() {
			picker, e := OpenDatePicker(owner, v.date, false, func(d time.Time) { result = d })
			if e != nil {
				t.Error(e)
				return
			}
			if picker.Snapshot() == nil {
				t.Error("empty date frame")
			}
			clickApply(picker)
		}) {
			t.Error("post failed")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if result != time.Date(2025, 2, 28, 0, 0, 0, 0, zone) {
		t.Error(result)
	}
}
