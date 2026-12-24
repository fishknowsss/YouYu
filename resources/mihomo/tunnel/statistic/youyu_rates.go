// SPDX-License-Identifier: GPL-3.0-only
package statistic

import "sync"

type RateSample struct {
	At   int64 `json:"at"`
	Down int64 `json:"down"`
	Up   int64 `json:"up"`
}

type rateHistory struct {
	sync.Mutex
	at, up, down int64
	next, count  int
	points       [64]RateSample
}

func (m *Manager) sampleRates(at int64) {
	h := &m.rates
	h.Lock()
	defer h.Unlock()
	up, down := m.Total()
	elapsed := at - h.at
	switch {
	case h.at == 0 || elapsed < 0 || up < h.up || down < h.down:
		h.next, h.count = 0, 0
	case elapsed < 200:
		return
	case elapsed <= 3500:
		perSecond := func(delta int64) int64 { return (delta*1000 + elapsed/2) / elapsed }
		h.points[h.next] = RateSample{At: at, Up: perSecond(up - h.up), Down: perSecond(down - h.down)}
		h.next = (h.next + 1) % len(h.points)
		h.count = min(h.count+1, len(h.points))
	}
	// After a long pause, start a new baseline without inventing the missing seconds.
	h.at, h.up, h.down = at, up, down
}

func (m *Manager) RecentRates(at int64) []RateSample {
	h := &m.rates
	h.Lock()
	defer h.Unlock()
	result := make([]RateSample, 0, h.count)
	for i := h.count; i > 0; i-- {
		p := h.points[(h.next+len(h.points)-i)%len(h.points)]
		if p.At > at-60000 && p.At <= at {
			result = append(result, p)
		}
	}
	return result
}
