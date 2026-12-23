package app

import (
	"sync"
	"sync/atomic"
	"time"
)

// Traffic is what happened in one second, in bytes.
type Traffic struct {
	Net  int64 `json:"net"`
	Disk int64 `json:"disk"`
}

const span = 60 // seconds that are kept

// meter measures how fast installs download and write. It rests while there is nothing to measure.
type meter struct {
	net, disk atomic.Int64

	mu   sync.Mutex
	list []Traffic
	on   bool
}

func (m *meter) start() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.on {
		return
	}
	m.on, m.list = true, nil
	m.net.Store(0)
	m.disk.Store(0)
	go func() {
		last, quiet := time.Now(), 0
		for range time.Tick(time.Second) {
			now := time.Now()
			s := now.Sub(last).Seconds()
			last = now
			t := Traffic{Net: int64(float64(m.net.Swap(0)) / s), Disk: int64(float64(m.disk.Swap(0)) / s)}
			if quiet++; t.Net+t.Disk > 0 {
				quiet = 0
			}
			m.mu.Lock()
			if m.list = append(m.list, t); len(m.list) > span {
				m.list = m.list[1:]
			}
			if quiet >= span {
				m.on = false
				m.mu.Unlock()
				return
			}
			m.mu.Unlock()
		}
	}()
}

// Traffic returns the last minute, the oldest second first.
func (a *App) Traffic() []Traffic {
	a.meter.mu.Lock()
	defer a.meter.mu.Unlock()
	return append([]Traffic{}, a.meter.list...)
}
