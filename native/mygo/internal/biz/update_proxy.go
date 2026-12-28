package biz

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type updateController struct {
	port         int
	done         <-chan struct{}
	generation   uint64
	secret, mode string
}

// A restart can reuse a port and credential. Check the process lifetime and
// configuration generation before sending credentials and accepting the tunnel.
func (s *Service) updateController() (updateController, error) {
	if err := s.checkMutation(); err != nil {
		return updateController{}, err
	}
	m := s.mihomo
	if m == nil || s.stopRequested.Load() || !s.isRunning() {
		return updateController{}, errors.New("仅代理更新需要先连接代理")
	}
	m.mu.Lock()
	c := updateController{port: m.ports.ControllerPort, secret: m.secret, mode: m.liveMode, done: m.done}
	m.mu.Unlock()
	if c.secret == "" || c.port == 0 {
		return updateController{}, errors.New("仅代理更新需要先连接代理")
	}
	if c.mode != "rule" && c.mode != "global" {
		return updateController{}, errors.New("仅代理更新需要先切换到规则或全局模式")
	}
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.replacing != nil {
		return updateController{}, errors.New("正在更新订阅")
	}
	c.generation = m.generation
	return c, nil
}

func (s *Service) CheckUpdateProxy() error {
	_, err := s.updateController()
	return err
}

func (s *Service) DialUpdateProxy(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || network != "tcp" || port != "443" || addr != host+":443" {
		return nil, errors.New("无效的更新目标")
	}
	switch host {
	case "dl.fishknowsss.com", "github.com", "release-assets.githubusercontent.com", "youyu.fishknowsss.com", "fishknowsss.github.io":
	default:
		return nil, errors.New("无效的更新目标")
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	endpoint, err := s.updateController()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	path, err := s.mihomo.outboundRoute(ctx, "")
	if err != nil || path == "/proxies/DIRECT" {
		return nil, errors.New("当前代理线路不可用")
	}
	address := "127.0.0.1:" + strconv.Itoa(endpoint.port)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+address+path+"/update", nil)
	if err != nil {
		return nil, errors.New("无法连接更新代理")
	}
	req.Header.Set("Authorization", "Bearer "+endpoint.secret)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "youyu-update")
	req.Header.Set("YouYu-Update-Host", host)

	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, errors.New("无法连接更新代理")
	}
	if current, err := s.updateController(); err != nil || current != endpoint {
		_ = conn.Close()
		return nil, errors.New("代理线路已切换，请重试")
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	err = upgradeUpdateProxy(conn, req)
	stopped := stop()
	current, stateErr := s.updateController()
	if !stopped || ctx.Err() != nil || err != nil || stateErr != nil || current != endpoint {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if stopped && stateErr == nil && current == endpoint && err == errUpdateTarget {
			return nil, errUpdateTarget
		}
		return nil, errors.New("无法通过当前代理下载更新")
	}
	return conn, nil
}

// The authenticated controller uses 502 only when its outbound dial failed.
// Other controller errors cannot establish that the proxy itself is usable.
var errUpdateTarget = &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("无法通过当前代理下载更新")}

// No HTTP redirect, fallback or buffered server data is valid before the
// updater starts TLS. Only the authenticated loopback connection is returned.
func upgradeUpdateProxy(conn net.Conn, req *http.Request) error {
	if err := req.Write(conn); err != nil {
		return err
	}
	reader := bufio.NewReader(io.LimitReader(conn, 8192))
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusBadGateway {
		return errUpdateTarget
	}
	if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Upgrade") != "youyu-update" ||
		!strings.EqualFold(resp.Header.Get("Connection"), "upgrade") || reader.Buffered() != 0 {
		return errors.New("无效的代理响应")
	}
	return nil
}
