// SPDX-License-Identifier: GPL-3.0-only
package statistic

import (
	"sync"
	"testing"
)

func TestYouYuBackgroundRates(t *testing.T) {
	m := new(Manager)
	m.sampleRates(1000)
	for n := int64(1); n <= 125; n++ {
		m.PushDownloaded(n * 3)
		m.PushUploaded(n)
		m.sampleRates(1000 + n*1000)
	}
	got := m.RecentRates(126000)
	if len(got) != 60 || got[0].At != 67000 || got[59] != (RateSample{At: 126000, Down: 375, Up: 125}) {
		t.Fatal("lost history while no window was reading", got)
	}
	m.PushDownloaded(300)
	m.PushUploaded(150)
	m.sampleRates(126010)
	m.sampleRates(127500)
	m.PushDownloaded(6000)
	m.sampleRates(134000)
	m.sampleRates(135000)
	got = m.RecentRates(135000)
	if got[len(got)-2] != (RateSample{At: 127500, Down: 200, Up: 100}) || got[len(got)-1] != (RateSample{At: 135000}) {
		t.Fatal("clock jitter, sleep or measured zero lost", got)
	}
	if len(m.RecentRates(195000)) != 0 {
		t.Fatal("expired rates")
	}
	m.ResetStatistic()
	m.PushDownloaded(999999)
	m.sampleRates(136000)
	if len(m.RecentRates(136000)) != 0 {
		t.Fatal("old session bridged reset")
	}
	m.PushDownloaded(1)
	m.sampleRates(137001)
	if got := m.RecentRates(137001); len(got) != 1 || got[0].Down != 1 {
		t.Fatal("one byte lost to clock jitter", got)
	}
	m.sampleRates(135000)
	if len(m.RecentRates(138000)) != 0 {
		t.Fatal("clock rollback retained future points")
	}
}

func TestYouYuRateReaders(t *testing.T) {
	m := new(Manager)
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := int64(1); i <= 500; i++ {
			m.PushUploaded(1000)
			m.sampleRates(i * 1000)
		}
	})
	wg.Go(func() {
		for i := int64(1); i <= 500; i++ {
			rows := m.RecentRates(i * 1000)
			if len(rows) > 60 || len(rows) > 0 && rows[len(rows)-1].At > i*1000 {
				t.Error("invalid window", rows)
				return
			}
		}
	})
	wg.Go(func() {
		for i := 0; i < 30; i++ {
			m.ResetStatistic()
		}
	})
	wg.Wait()
}
