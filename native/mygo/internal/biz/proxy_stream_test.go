package biz

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/net/proxy"
	"golang.org/x/net/websocket"
)

// The client owns the handshake timeout. A stats sample must not close a
// healthy CONNECT tunnel while the upstream is slow to send its first byte.
func TestLiveSlowProxyHandshake(t *testing.T) {
	t.Parallel()
	for _, protocol := range []string{"HTTPS", "WSS"} {
		t.Run(protocol, func(t *testing.T) { slowProxyStream(t, protocol) })
	}
}

func slowProxyStream(t *testing.T, protocol string) {
	t.Parallel()
	started := make(chan struct{}, 1)
	resume := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/backend-api/ps/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: ok\n\n")
	})
	mux.Handle("/responses", websocket.Handler(func(c *websocket.Conn) {
		var v string
		for websocket.Message.Receive(c, &v) == nil {
			if websocket.Message.Send(c, "reply:"+v) != nil {
				return
			}
		}
	}))
	cert := httptest.NewUnstartedServer(mux)
	cert.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-resume
		return nil, nil
	}}
	cert.StartTLS()
	t.Cleanup(cert.Close)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "chatgpt.com:443" {
			w.WriteHeader(400)
			return
		}
		upstream, err := net.DialTimeout("tcp", cert.Listener.Addr().String(), 3*time.Second)
		if err != nil {
			t.Error(err)
			return
		}
		defer upstream.Close()
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(22 * time.Second))
		fmt.Fprint(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go func() { io.Copy(upstream, rw.Reader); upstream.(*net.TCPConn).CloseWrite() }()
		io.Copy(c, upstream)
	}))
	t.Cleanup(peer.Close)
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "proxies:\n  - {name: Local, type: http, server: 127.0.0.1, port: %d}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [Local]}\n  - {name: AI, type: select, proxies: [REJECT]}\nrules: [\"MATCH,节点选择\"]\n", peer.Listener.Addr().(*net.TCPAddr).Port)
	}))
	t.Cleanup(sub.Close)
	s, _ := realCore(t)
	seedLocalRulesets(t, s)
	// mihomo convert-ruleset domain text with +.chatgpt.com and +.openai.com
	domains, err := hex.DecodeString("28b52ffd0400e50100a4024d52530100022c8000000001000006d5555554aa156d6f632e697461706e67657470616f682e632b2e2b060034d383362b186a12602197cc6901259d2221")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(s.mihomo.workDir(), "rulesets", "OpenAI.mrs"), domains, 0600); err != nil {
		t.Fatal(err)
	}
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Strategy, st.SelectedNode = sub.URL+"/sub", "ruleset", "manual", "Local"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	groups, err := s.mihomo.readGroups(t.Context())
	if err != nil || groups["AI"].Now != "REJECT" {
		t.Fatal("imported selector was not preserved", err)
	}
	endpoint, err := url.Parse(s.proxyURL())
	if err != nil || endpoint.Hostname() != "127.0.0.1" {
		t.Fatal("expected loopback proxy")
	}
	cfg := cert.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	cfg.ServerName = "example.com"
	done := make(chan error, 1)
	go func() {
		if protocol == "WSS" {
			done <- wsRoundTrip(endpoint, cfg, s)
			return
		}
		client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(endpoint), TLSClientConfig: cfg, DisableKeepAlives: true}, Timeout: 20 * time.Second}
		res, err := client.Get("https://chatgpt.com/backend-api/ps/mcp")
		if err == nil {
			defer res.Body.Close()
			var data []byte
			data, err = io.ReadAll(res.Body)
			if err == nil && string(data) != "data: ok\n\n" {
				err = fmt.Errorf("bad stream response %q", data)
			}
		}
		done <- err
	}()
	defer func() {
		select {
		case <-resume:
		default:
			close(resume)
		}
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatal("unexpected early reply", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no client hello")
	}
	var summary json.RawMessage
	if err := s.mihomo.ctrlRequest(t.Context(), http.MethodGet, "/connections/summary?sample=1", nil, &summary); err != nil || bytes.Contains(summary, []byte("chatgpt.com")) {
		t.Fatal("expected private traffic totals without destination", err)
	}
	if err := s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		t.Fatal("premature disconnect", err)
	case <-time.After(9 * time.Second):
	}
	close(resume)
	if err := <-done; err != nil {
		t.Fatal("lost stream", err)
	}
}

// CFNetwork can select SOCKS instead of HTTPS for a WebSocket URL.
func wsRoundTrip(endpoint *url.URL, cfg *tls.Config, s *Service) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dialer, err := proxy.SOCKS5("tcp", endpoint.Host, nil, &net.Dialer{Timeout: 4 * time.Second})
	if err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	var sessions [8]*websocket.Conn
	for i := range sessions {
		raw, err := dialer.(proxy.ContextDialer).DialContext(ctx, "tcp", "chatgpt.com:443")
		if err != nil {
			return err
		}
		defer raw.Close()
		raw.SetDeadline(deadline)
		config, err := websocket.NewConfig("wss://chatgpt.com/responses", "https://chatgpt.com/")
		if err != nil {
			return err
		}
		sessions[i], err = websocket.NewClient(config, tls.Client(raw, cfg))
		if err != nil {
			return err
		}
		defer sessions[i].Close()
	}
	before := s.mihomo.tunnelTarget()
	payload := string(bytes.Repeat([]byte("response-event"), 4096))
	for i := range 32 {
		msg := strconv.Itoa(i) + payload
		for j, c := range sessions {
			if err := websocket.Message.Send(c, strconv.Itoa(j)+msg); err != nil {
				return err
			}
		}
		if i == 8 || i == 16 {
			port := before.MixedPort
			if i == 16 {
				port = 0
			}
			if _, err := s.Dispatch(ctx, "saveSettings", []byte(fmt.Sprintf(`[{"customMixedPort":%d},"advanced-save"]`, port))); err != nil {
				return err
			}
			if s.mihomo.tunnelTarget() != before {
				return fmt.Errorf("core or proxy endpoints replaced on frame %d", i)
			}
		}
		for j, c := range sessions {
			var reply string
			if err := websocket.Message.Receive(c, &reply); err != nil {
				return err
			}
			if reply != "reply:"+strconv.Itoa(j)+msg {
				return fmt.Errorf("corrupt response on session %d frame %d", j, i)
			}
		}
	}
	return nil
}
