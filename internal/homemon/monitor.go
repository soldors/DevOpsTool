// Package homemon serializes page-scoped samples. Only the UI thread calls Manager methods.
package homemon

import (
	"context"
	"sync"
	"time"
)

const Window = 5 * time.Minute

type Program struct {
	Name, Host                string
	PID, Threads              uint32
	Bytes                     uint64
	Sessions, Active, Blocked int
	Seconds                   float64
}
type Snapshot struct {
	Database                    [4]float64
	At                          time.Time
	Values                      [5]float64 // CPU, RAM, disk, send, receive. Negative means unavailable.
	MemoryUsedGB, MemoryTotalGB float64
	DiskFreeGB, DiskTotalGB     float64
	DiskDrive                   string
	Programs                    []Program
	Sessions, Active, Blocked   int
	Warning                     string
	Break                       bool
}

func Empty() Snapshot { return Snapshot{Values: [5]float64{-1, -1, -1, -1, -1}} }

type Source func(context.Context) Snapshot
type Manager struct {
	refresh    chan struct{}
	workers    sync.WaitGroup
	History    []Snapshot
	Paused     bool
	Interval   time.Duration
	cancel     context.CancelFunc
	generation uint64
	gate       chan struct{}
	Refreshing bool
}

func (m *Manager) Stop() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.generation++
	m.Refreshing = false
}
func (m *Manager) Reset()        { m.Stop(); m.History = nil }
func (m *Manager) Running() bool { return m.cancel != nil }
func (m *Manager) Start(src Source, post func(func()), changed func()) {
	if m.Paused || m.Running() {
		return
	}
	if m.gate == nil {
		m.gate = make(chan struct{}, 1)
	}
	if m.Interval == 0 {
		m.Interval = 5 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	refresh := make(chan struct{}, 1)
	m.refresh = refresh
	m.Refreshing = true
	gen, gate := m.generation, m.gate
	m.workers.Add(1)
	go func() {
		defer m.workers.Done()
		for first := true; ; first = false {
			select {
			case <-ctx.Done():
				return
			case gate <- struct{}{}:
			}
			if ctx.Err() != nil {
				<-gate
				return
			}
			call, done := context.WithTimeout(ctx, 4*time.Second)
			s := src(call)
			done()
			<-gate
			if ctx.Err() != nil {
				return
			}
			s.Break = first
			s.At = time.Now()
			// Send the UI-owned interval back with the acknowledgement. Changing
			// cadence must not restart the source or discard its rate baseline.
			ack := make(chan time.Duration, 1)
			post(func() {
				defer func() { ack <- m.Interval }()
				if gen != m.generation {
					return
				}
				m.accept(s)
				if s.Warning != "" {
					m.Paused = true
					m.Stop()
				}
				m.Refreshing = false
				changed()
			})
			select {
			case <-ctx.Done():
				return
			case interval := <-ack:
				timer := time.NewTimer(interval)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-refresh:
					timer.Stop()
				case <-timer.C:
				}
			}
		}
	}()
}
func (m *Manager) accept(s Snapshot) {
	h := m.History
	if len(h) > 0 {
		h[len(h)-1].Programs = nil
	}
	for len(h) > 0 && (len(h) >= 60 || s.At.Sub(h[0].At) >= Window) {
		h[0] = Snapshot{}
		h = h[1:]
	}
	m.History = append(h, s)
}

func (m *Manager) Close() { m.Stop(); m.workers.Wait(); m.History = nil }

func (m *Manager) SetInterval(interval time.Duration) {
	if interval <= 0 || interval == m.Interval {
		return
	}
	m.Interval = interval
	m.Refresh()
}

func (m *Manager) Refresh() {
	if m.Running() {
		select {
		case m.refresh <- struct{}{}:
		default:
		}
	}
}
