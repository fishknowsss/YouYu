package biz

import (
	"context"
	"time"
)

// LiveRates reads only the loopback summary. Faster display updates must not
// trigger accounting, node changes or route recovery on the tracker's behalf.
func (s *Service) LiveRates(ctx context.Context) <-chan RuntimeStats {
	rates := make(chan RuntimeStats)
	go func() {
		timer := time.NewTimer(0)
		defer timer.Stop()
		defer close(rates)
		var previous RuntimeStats
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			timer.Reset(time.Second)
			read, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
			summary, err := s.mihomo.readStats(read, false)
			cancel()
			if err != nil && previous.SampledAt > 0 && time.Since(time.UnixMilli(previous.SampledAt)) < 3*time.Second {
				continue
			}
			current := summary.RuntimeStats
			sample := transferRates(previous, current)
			previous = current
			select {
			case <-ctx.Done():
				return
			case rates <- sample:
			}
		}
	}()
	return rates
}

func transferRates(before, after RuntimeStats) RuntimeStats {
	elapsed := after.SampledAt - before.SampledAt
	if before.SampledAt <= 0 || elapsed < 200 || elapsed > 3000 || before.UploadTotal > after.UploadTotal || before.DownloadTotal > after.DownloadTotal {
		return RuntimeStats{SampledAt: after.SampledAt}
	}
	return RuntimeStats{
		SampledAt:         after.SampledAt,
		UploadPerSecond:   (after.UploadTotal - before.UploadTotal) * 1000 / elapsed,
		DownloadPerSecond: (after.DownloadTotal - before.DownloadTotal) * 1000 / elapsed,
	}
}
