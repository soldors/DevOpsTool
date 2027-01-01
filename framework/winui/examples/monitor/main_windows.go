// Command monitor is a standalone, database-independent WinUI consumer.
package main

import (
	"flag"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	pause host.CommandID = iota + 1
	toggleTheme
	newWindow
	overview
	processList
	settings
	clearSearch
	previous
	nextPage
	byMemory
	byName
	byPID
	byThreads
	intervalOne
	intervalTwo
	intervalFive
	cancelSettings
	applySettings
	chooseRate
	scrollList
)

type dashboard struct {
	app       *host.App
	workers   *sync.WaitGroup
	dark      bool
	stop      chan struct{}
	history   []sample
	plot      widget.Plot
	rateID    host.WidgetID
	notice    string
	title     string
	interval  time.Duration
	processes bool
	list      processTable
	inspect   func(*host.Window, *dashboard)

	hoverClient   gfx.Rect
	hoverControls [8]gfx.Rect
	hoverControlN int
	hoverCards    [4]gfx.Rect
	hoverCardN    int
	hoverReady    bool
}

func main() {
	smoke := flag.Bool("smoke", false, "check two live windows on an isolated desktop")
	dark := flag.Bool("dark", false, "start in dark mode")
	flag.Parse()
	if *smoke {
		os.Exit(host.RunChecks(20*time.Second, func() int { return run(*dark, true) }))
	}
	os.Exit(run(*dark, false))
}

func run(dark, smoke bool) int {
	var workers sync.WaitGroup
	defer workers.Wait()
	verified := 0
	err := host.Run(func(a *host.App) error {
		d := &dashboard{app: a, workers: &workers, dark: dark}
		if smoke {
			d.inspect = func(w *host.Window, m *dashboard) {
				if len(m.history) < 2 {
					return
				}
				last := m.history[len(m.history)-1]
				if m.processes && m.list.when.IsZero() && !m.list.failed {
					return
				}
				img := w.Snapshot()
				ready := img != nil && last.valid[cpu] && last.valid[memory] && last.valid[disk]
				if m.processes {
					ready = ready && len(m.list.rows) > 0
					ready = ready && m.openRates(w) && w.Snapshot() != nil
					w.CloseOverlay()
					popup, err := m.showSettings(w)
					if err != nil {
						ready = false
					} else {
						ready = ready && popup.Snapshot() != nil
						popup.Close()
					}
				}
				if ready {
					verified++
				}
				m.inspect = nil
				w.Close()
			}
			peer := &dashboard{app: a, workers: &workers, dark: !dark, processes: true, inspect: d.inspect}
			if err := peer.open(); err != nil {
				return err
			}
		}
		return d.open()
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if smoke && verified != 2 {
		return 2
	}
	return 0
}

func (d *dashboard) open() error {
	d.title = "资源监控    ·    WinUI"
	w, err := d.app.Open(host.Options{Title: d.title, Theme: gfx.DefaultTheme(d.dark), Width: 880, Height: 600, MinWidth: 640, MinHeight: 450}, d)
	if err == nil {
		d.start(w)
	}
	return err
}

// Every resume gets a fresh baseline. Old deliveries are ignored even if
// pause and resume were both clicked while a system query was in flight.
func (d *dashboard) start(w *host.Window) {
	stop := make(chan struct{})
	d.stop = stop
	interval := d.rate()
	d.refreshProcesses(w)
	d.workers.Add(1)
	go func() {
		defer d.workers.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		var prev counters
		for {
			c := measure()
			next := differenceAt(prev, c, interval)
			prev = c
			w.Post(func() {
				if d.stop != stop {
					return
				}
				d.appendSample(next)
				w.Invalidate()
				if d.inspect != nil {
					d.inspect(w, d)
				}
			})
			select {
			case <-stop:
				return
			case <-w.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

const span = time.Minute

func (d *dashboard) appendSample(s sample) {
	cut := 0
	for cut < len(d.history) && (s.when.Sub(d.history[cut].when) > span || len(d.history)-cut >= 61) {
		cut++
	}
	if cut > 0 {
		d.history = d.history[:copy(d.history, d.history[cut:])]
	}
	d.history = append(d.history, s)
}

func (d *dashboard) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	d.notice = ""
	switch cmd {
	case pause:
		if d.stop != nil {
			close(d.stop)
			d.stop = nil
			d.list.cancel()
		} else {
			d.start(w)
		}
	case toggleTheme:
		d.dark = !d.dark
		w.SetTheme(gfx.DefaultTheme(d.dark))
	case newWindow:
		other := &dashboard{app: d.app, workers: d.workers, dark: d.dark}
		if err := other.open(); err != nil {
			d.notice = "无法新建窗口"
		}
	case overview, processList:
		if d.processes != (cmd == processList) {
			d.processes = cmd == processList
			if d.processes {
				d.list.query.RequestFocus()
			}
			d.refreshProcesses(w)
		}
	case chooseRate:
		if !d.openRates(w) {
			d.notice = "无法打开刷新菜单"
		}
	case intervalOne, intervalTwo, intervalFive:
		d.setRate(w, chosenRate(cmd))
	case scrollList:
		d.list.scroll(d.list.capacity)
	case settings:
		if _, err := d.showSettings(w); err != nil {
			d.notice = "无法打开设置"
		}
	default:
		d.list.activate(cmd)
	}
}

func (d *dashboard) rate() time.Duration {
	if d.interval == 0 {
		return time.Second
	}
	return d.interval
}
