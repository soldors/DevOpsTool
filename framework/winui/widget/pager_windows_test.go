package widget

import (
	"math"
	"testing"

	"github.com/soldors/winui/host"
)

func TestPagerBoundsAndLoading(t *testing.T) {
	for _, size := range []int{1, 20, math.MaxInt} {
		large := Pager{Total: math.MaxInt, PageSize: size, Page: math.MaxInt}
		large.Clamp()
		want := math.MaxInt / size
		if math.MaxInt%size != 0 {
			want++
		}
		if large.TotalPages() != want || large.Page != want || large.Offset() != (want-1)*size {
			t.Fatalf("overflow in pager %+v, pages=%d offset=%d", large, large.TotalPages(), large.Offset())
		}
	}
	empty := &Pager{}
	if empty.TotalPages() != 1 || empty.Offset() != 0 {
		t.Fatalf("empty pager: pages=%d offset=%d", empty.TotalPages(), empty.Offset())
	}
	empty.Clamp()
	if empty.Page != 1 || empty.PageSize != 20 {
		t.Fatalf("empty clamp: %+v", empty)
	}
	if empty.Handle(2, 1, 2) {
		t.Fatal("empty pager left boundary flipped")
	}

	p := &Pager{Page: 0, PageSize: 10, Total: 35}
	if p.TotalPages() != 4 {
		t.Fatal("pages", p.TotalPages())
	}
	p.Clamp()
	if p.Page != 1 || p.Offset() != 0 {
		t.Fatalf("first clamp: %+v", p)
	}
	if p.Handle(1, 1, 2) {
		t.Fatal("first page moved back")
	}
	for i := 0; i < 10; i++ {
		p.Handle(2, 1, 2)
	}
	if p.Page != 4 || p.Offset() != 30 {
		t.Fatalf("last page: %+v", p)
	}
	if p.Handle(2, 1, 2) {
		t.Fatal("last page moved on")
	}
	if !p.Handle(1, 1, 2) || p.Page != 3 {
		t.Fatal("previous page failed")
	}
	p.Page = 99
	p.Clamp()
	if p.Page != 4 || p.Offset() != 30 {
		t.Fatalf("clamp over page: %+v", p)
	}

	small := &Pager{Page: 2, PageSize: 0, Total: 45}
	if small.pageSize() != 20 || small.TotalPages() != 3 || small.Offset() != 20 {
		t.Fatalf("default page size: %d %d %d", small.pageSize(), small.TotalPages(), small.Offset())
	}
	loading := &Pager{Page: 2, PageSize: 10, Total: 35, Loading: true}
	if loading.Handle(2, 1, 2) || loading.Page != 2 || loading.Handle(1, 1, 2) {
		t.Fatal("loading allowed page change")
	}

	view := &pagerView{p: Pager{Page: 1, PageSize: 10, Total: 35}}
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 420, Height: 260}, view)
		if err != nil {
			return err
		}
		defer w.Close()
		for _, state := range []struct {
			page    int
			total   int
			loading bool
			width   int32
		}{
			{1, 35, false, 380},
			{4, 35, false, 380},
			{2, 35, true, 380},
			{1, 0, false, 380},
			{1, 35, false, 80},
			{2, 1000, true, 30},
		} {
			view.p.Page, view.p.Total, view.p.Loading = state.page, state.total, state.loading
			view.width = state.width
			w.Invalidate()
			if w.Snapshot() == nil {
				t.Fatalf("pager draw failed: %+v", state)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type pagerView struct {
	p     Pager
	width int32
}

func (v *pagerView) Draw(f *host.Frame) {
	w := v.width
	if w <= 0 {
		w = f.Px(380)
	}
	v.p.Draw(f, f.ID(1), 1, 2, rect(f.Px(10), f.Bounds.Top+f.Px(30), f.Px(10)+w, f.Bounds.Top+f.Px(62)))
}
func (*pagerView) Activate(*host.Window, host.WidgetID, host.CommandID) {}
