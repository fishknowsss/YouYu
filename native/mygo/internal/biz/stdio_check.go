//go:build youyucheck

package biz

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"net/netip"
	"sync"
)

func init() {
	allowLoopbackInTests = true
}

// The acceptance executable exercises the real core and TLS path without
// contacting third-party diagnostics. Production has no endpoint override.
func WindowProbeFixture(server *httptest.Server, delayURL string) func() {
	// httptest's certificate also covers example.com. Exercise public URL
	// validation in the WebView without allowing DNS or off-machine traffic.
	oldLookup := subscriptionLookupNetIP
	subscriptionLookupNetIP = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host != "example.com" {
			return nil, errBlockedSubscriptionAddress
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	old := connectivityServices
	current := append([]connectivityServiceDef(nil), old...)
	for i := range current {
		current[i].ProbeURL = server.URL + "/probe/" + current[i].Key
		if current[i].CheckURL != "" {
			current[i].CheckURL = server.URL + "/probe/" + current[i].Key + "/check"
		}
	}
	connectivityServices = current
	oldDelays := delayTargets
	delayTargets = []string{delayURL + "/first", delayURL + "/second"}
	return func() {
		connectivityServices, delayTargets, subscriptionLookupNetIP = old, oldDelays, oldLookup
	}
}

// ServeStdio exposes the Go native Service over stdin/stdout JSON-RPC lines,
// enabling black-box end-to-end testing (product/check.mjs) with zero Node.js.
func ServeStdio(opts Options, in io.Reader, out io.Writer) error {
	var writeMu sync.Mutex
	sendJSON := func(v any) {
		data, err := json.Marshal(v)
		if err != nil {
			return
		}
		writeMu.Lock()
		_, _ = out.Write(append(data, '\n'))
		writeMu.Unlock()
	}

	var nativeMu sync.Mutex
	var nativeSeq uint64
	nativePending := map[uint64]chan error{}
	opts.TunnelCall = func(ctx context.Context, op string, target TunnelTarget) error {
		nativeMu.Lock()
		nativeSeq++
		id := nativeSeq
		ch := make(chan error, 1)
		nativePending[id] = ch
		nativeMu.Unlock()
		sendJSON(map[string]any{"native": op, "nativeID": id, "port": target.MixedPort})
		select {
		case err := <-ch:
			return err
		case <-ctx.Done():
			nativeMu.Lock()
			delete(nativePending, id)
			nativeMu.Unlock()
			return ctx.Err()
		}
	}

	svc, err := NewService(opts)
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	for sc.Scan() {
		var msg struct {
			ID       uint64          `json:"id"`
			Method   string          `json:"method"`
			Args     json.RawMessage `json:"args"`
			NativeID uint64          `json:"nativeID"`
			Error    string          `json:"error"`
		}
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
			continue
		}
		if msg.NativeID != 0 {
			nativeMu.Lock()
			ch := nativePending[msg.NativeID]
			delete(nativePending, msg.NativeID)
			nativeMu.Unlock()
			if ch != nil {
				if msg.Error != "" {
					ch <- errors.New(msg.Error)
				} else {
					ch <- nil
				}
			}
			continue
		}
		wg.Add(1)
		go func(id uint64, method string, args json.RawMessage) {
			defer wg.Done()
			val, err := svc.Dispatch(context.Background(), method, args)
			if err != nil {
				sendJSON(map[string]any{"id": id, "error": RedactDiagnosticText(err.Error())})
				return
			}
			sendJSON(map[string]any{"id": id, "value": val})
		}(msg.ID, msg.Method, msg.Args)
	}
	nativeMu.Lock()
	for id, ch := range nativePending {
		ch <- errors.New("应用正在退出")
		delete(nativePending, id)
	}
	nativeMu.Unlock()
	wg.Wait()
	return svc.Close()
}

// Kill only the child owned by the isolated native window. This method is
// compiled exclusively for the acceptance executable, never exposed over IPC.
func (s *Service) TerminateTestCore() error {
	m := s.mihomo
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cmd == nil || m.cmd.Process == nil || m.stopping {
		return errors.New("expected a running core")
	}
	return m.cmd.Process.Kill()
}

// Exposed only to the native fixture, never to a renderer.
func (s *Service) TestProxyURL() string { return s.proxyURL() }
