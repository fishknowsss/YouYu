// SPDX-License-Identifier: GPL-3.0-only
package route

import (
	"context"
	"strings"
	"time"

	"github.com/metacubex/http"
	N "github.com/metacubex/mihomo/common/net"
	C "github.com/metacubex/mihomo/constant"
)

func officialUpdateHost(host string) bool {
	switch host {
	case "dl.fishknowsss.com", "github.com", "release-assets.githubusercontent.com", "youyu.fishknowsss.com", "fishknowsss.github.io":
		return true
	}
	return false
}

// Only the authenticated desktop controller can upgrade a connection. TLS,
// redirect checks and signature verification stay in the update client.
func openDesktopUpdate(w http.ResponseWriter, r *http.Request) {
	host := r.Header.Get("YouYu-Update-Host")
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer || token == "" || r.ContentLength != 0 || r.Header.Get("Upgrade") != "youyu-update" ||
		!strings.EqualFold(r.Header.Get("Connection"), "upgrade") || !officialUpdateHost(host) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	md := &C.Metadata{NetWork: C.TCP, Type: C.INNER, Host: host, DstPort: 443}
	out, err := dialNamedOutbound(ctx, r.Context().Value(CtxKeyProxy).(C.Proxy), md, true)
	cancel()
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	remote := &probeConn{Conn: out}
	defer remote.Close()
	client, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	if rw.Reader.Buffered() != 0 {
		return
	}
	if _, err := rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: youyu-update\r\n\r\n"); err != nil || rw.Flush() != nil {
		return
	}
	N.Relay(client, remote)
}
