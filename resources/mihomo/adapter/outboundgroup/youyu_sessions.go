// SPDX-License-Identifier: GPL-3.0-only
package outboundgroup

import (
	"slices"

	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

// Only a competing latency result reaches here. Explicit selection, failed
// health checks and provider replacement must never wait for a stream to end.
func (u *URLTest) keepCurrent(proxies []C.Proxy) bool {
	if !slices.Contains(proxies, u.fastNode) || !u.fastNode.AliveForTestUrl(u.testUrl) {
		return false
	}
	return activeStream(statistic.DefaultManager, u.Name(), u.fastNode.Name())
}

func activeStream(manager *statistic.Manager, group, leaf string) bool {
	found := false
	manager.Range(func(t statistic.Tracker) bool {
		info := t.Info()
		found = info.Metadata != nil && info.Metadata.NetWork == C.TCP &&
			info.UploadTotal.Load() > 0 && info.DownloadTotal.Load() > 0 &&
			slices.Contains(info.Chain, group) && slices.Contains(info.Chain, leaf)
		return !found
	})
	return found
}
