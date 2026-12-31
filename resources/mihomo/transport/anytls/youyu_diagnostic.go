// SPDX-License-Identifier: GPL-3.0-only
package anytls

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/metacubex/mihomo/log"
)

func traceDial(started time.Time, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	stage, family := "dial", "unknown"
	var dnsErr *net.DNSError
	var op *net.OpError
	if errors.As(err, &dnsErr) {
		stage = "dns"
	} else if errors.As(err, &op) {
		if addr, ok := op.Addr.(*net.TCPAddr); ok && addr != nil {
			stage, family = "tcp", "v6"
			if addr.IP.To4() != nil {
				family = "v4"
			}
		}
	}
	log.Debugln("[AnyTLS] new %s failed family=%s ms=%d", stage, family, time.Since(started).Milliseconds())
}

func traceHandshake(started time.Time, stage string, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		log.Debugln("[AnyTLS] new %s failed ms=%d", stage, time.Since(started).Milliseconds())
	} else if stage == "preface" {
		log.Debugln("[AnyTLS] new preface sent ms=%d", time.Since(started).Milliseconds())
	}
}
