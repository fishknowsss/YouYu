package biz

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

var selectionSalt = randomHex(16)

func selectionAlias(name string) string {
	if name == "" {
		return ""
	}
	id := sha256.Sum256([]byte(selectionSalt + name))
	return "节点 " + hex.EncodeToString(id[:5])
}

func (s *Service) recordSelection(e RuntimeEvent) {
	s.logs.journal.record(e)
}

func (s *Service) traceSelection(choice automaticChoice, policy NodeSelectionPolicy) func(string, string, string) {
	started := time.Now()
	s.stateMu.Lock()
	from := s.lastNode
	s.stateMu.Unlock()
	reason := "选择自动节点"
	if choice.failed != "" {
		from = choice.failed
		reason = "连续连接失败"
		if choice.jitter {
			reason = "近期连接失败率偏高"
		}
	}
	if choice.download != "" {
		from = choice.download
		reason = "GitHub 下载持续较慢"
	}
	id := randomHex(8)
	return func(stage, node, outcome string) {
		reasonText := reason
		if stage == "选点" && node != "" {
			e := policy.history[node]
			s.mihomo.cacheMu.Lock()
			d := s.mihomo.delayCache[node]
			s.mihomo.cacheMu.Unlock()
			reasonText = fmt.Sprintf("%s，延迟 %d ms，探测通过 %d/%d", reason, d.ms, d.successes, d.targets)
			if q := e.quality; q.Dials > 0 && time.Since(time.UnixMilli(q.DialAt)) < 24*time.Hour {
				reasonText += fmt.Sprintf("，近期连接 %d 次，失败 %.0f%%，超时 %.0f%%，波动 %.0f ms", q.Dials, q.Failures*100, q.Timeouts*100, q.Variation)
			}
			if e.mbps > 0 {
				reasonText += fmt.Sprintf("，带宽 %.1f Mbps", e.mbps)
			}
		}
		s.recordSelection(RuntimeEvent{ID: id, Category: "节点", Stage: stage, Message: outcome, Before: selectionAlias(from), After: selectionAlias(node), Reason: reasonText, Outcome: outcome, Attempt: 1, DurationMs: time.Since(started).Milliseconds()})
	}
}
