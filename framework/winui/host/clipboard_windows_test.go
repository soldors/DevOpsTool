package host

import (
	"errors"
	"testing"
	"time"
)

type fakeClip struct {
	fails, opens, writes, closes int
	value                        string
	err                          error
	wait                         chan struct{}
}

func (c *fakeClip) Open(uintptr) bool { c.opens++; return c.opens > c.fails }
func (c *fakeClip) Read() (string, error) {
	if c.wait != nil {
		<-c.wait
	}
	return c.value, c.err
}
func (c *fakeClip) Write(s string) error { c.writes++; c.value = s; return c.err }
func (c *fakeClip) Close()               { c.closes++ }
func TestClipboardRetry(t *testing.T) {
	c := &fakeClip{fails: 2, err: errors.New("failed transfer")}
	s := "测试🔎"
	if r := useClipboard(c, 1, &s, nil); r.err != c.err || c.opens != 3 || c.writes != 1 || c.value != s || c.closes != 1 {
		t.Fatal(r, c)
	}
	c = &fakeClip{fails: 99}
	if r := useClipboard(c, 1, nil, nil); r.err != ErrClipboardBusy || c.opens != 6 || c.closes != 0 {
		t.Fatal(r, c)
	}
	stop := make(chan struct{})
	close(stop)
	if r := useClipboard(c, 1, nil, stop); r.err != nil || c.opens != 6 {
		t.Fatal("opened after close")
	}
}

func TestClipboardClose(t *testing.T) {
	gate := make(chan struct{})
	callback := make(chan struct{}, 1)
	finished := make(chan struct{})
	defer close(gate)
	withEdit(t, func(w *Window, _ *editPage, _ uintptr) {
		c := &blockingRead{fakeClip: fakeClip{wait: gate}, entered: make(chan struct{}), finished: finished}
		w.clip = c
		if err := w.ReadText(func(string, error) { callback <- struct{}{} }); err != nil {
			t.Fatal(err)
		}
		select {
		case <-c.entered:
		case <-time.After(time.Second):
			t.Fatal("worker not started")
		}
	})
	gate <- struct{}{}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("worker not released")
	}
	select {
	case <-callback:
		t.Fatal("callback after close")
	default:
	}
}

type blockingRead struct {
	fakeClip
	entered, finished chan struct{}
}

func (c *blockingRead) Read() (string, error) { close(c.entered); return c.fakeClip.Read() }
func (c *blockingRead) Close()                { close(c.finished) }
func TestClipboardAsync(t *testing.T) {
	withEdit(t, func(w *Window, _ *editPage, _ uintptr) {
		if err := w.ReadText(func(string, error) {}); err == nil {
			t.Fatal("shared station access")
		}
		if _, ok, err := w.ChooseFile(FileDialog{}); ok || err == nil {
			t.Fatal("interactive dialog in checks")
		}
		wait := func(fn func() bool) {
			t.Helper()
			end := time.Now().Add(2 * time.Second)
			for !fn() {
				if time.Now().After(end) {
					t.Fatal("completion stalled")
				}
				time.Sleep(time.Millisecond)
				w.drain()
			}
		}
		c := &fakeClip{fails: 1}
		w.clip = c
		for range 64 {
			if !w.Post(func() {}) {
				t.Fatal("queue")
			}
		}
		var n int
		if e := w.CopyText("中文", func(err error) {
			if err != nil {
				t.Fatal(err)
			}
			n++
		}); e != nil {
			t.Fatal(e)
		}
		if w.ReadText(func(string, error) {}) != ErrClipboardBusy {
			t.Fatal("second pending job")
		}
		time.Sleep(25 * time.Millisecond)
		wait(func() bool { return !w.clipPending })
		if e := w.ReadText(func(s string, e error) {
			if s != "中文" || e != nil {
				t.Fatal(s, e)
			}
			n++
		}); e != nil {
			t.Fatal(e)
		}
		wait(func() bool { return !w.clipPending })
		c.wait = make(chan struct{})
		if e := w.clipJob(nil, func(s string, e error) {
			if e != ErrClipboardTimeout {
				t.Fatal(e)
			}
			n++
		}, 10*time.Millisecond); e != nil {
			t.Fatal(e)
		}
		wait(func() bool { return n == 3 })
		if !w.clipPending {
			t.Fatal("timeout must not free the worker slot early")
		}
		close(c.wait)
		wait(func() bool { return !w.clipPending })
		if n != 3 || c.closes != 3 || c.writes != 1 {
			t.Fatal(n, c)
		}
	})
}
