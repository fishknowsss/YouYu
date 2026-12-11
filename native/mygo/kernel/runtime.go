// Package kernel owns only the isolated development Mihomo child. It never
// changes system proxy settings, TUN, DNS settings, or another app's processes.
package kernel

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

type Settings struct {
	SubscriptionPath string `json:"subscriptionPath"`
	Mode             string `json:"mode"`
}
type Node struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Active bool   `json:"active"`
}
type Snapshot struct {
	Status         string   `json:"status"`
	Version        string   `json:"version,omitempty"`
	MixedPort      int      `json:"mixedPort,omitempty"`
	ControllerPort int      `json:"controllerPort,omitempty"`
	CurrentNode    string   `json:"currentNode,omitempty"`
	Nodes          []Node   `json:"nodes"`
	Settings       Settings `json:"settings"`
	Failure        string   `json:"failure,omitempty"`
}
type Options struct {
	Binary       string
	BinarySHA256 string
	Version      string
	WorkDir      string
	// ConfigBuilder receives the private controller secret on stdin. It must
	// never include that input or the generated config in user-facing logs.
	ConfigBuilder func(context.Context, Settings, Ports, string) ([]byte, error)
}
type Ports struct {
	MixedPort      int `json:"mixedPort"`
	ControllerPort int `json:"controllerPort"`
	DNSPort        int `json:"dnsPort"`
}
type child struct {
	cmd    *exec.Cmd
	done   chan struct{}
	exited bool
}
type Runtime struct {
	options Options
	op      sync.Mutex // serialize settings, starts, stops and controller mutations
	mu      sync.Mutex
	state   Snapshot
	child   *child
	secret  string
	cancel  context.CancelFunc
	closed  bool
	client  *http.Client
}

func New(options Options) (*Runtime, error) {
	if !filepath.IsAbs(options.Binary) || !filepath.IsAbs(options.WorkDir) || options.ConfigBuilder == nil {
		return nil, errors.New("absolute binary/work directory and config builder required")
	}
	if err := os.MkdirAll(options.WorkDir, 0700); err != nil {
		return nil, err
	}
	settings := Settings{Mode: "rule"}
	data, err := os.ReadFile(filepath.Join(options.WorkDir, "settings.json"))
	if err == nil {
		if err = json.Unmarshal(data, &settings); err != nil {
			return nil, errors.New("invalid development settings file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := validateSettings(settings); err != nil {
		return nil, err
	}
	return &Runtime{options: options, state: Snapshot{Status: "stopped", Nodes: []Node{}, Settings: settings}, client: &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 2 * time.Second}}, nil
}
func validateSettings(s Settings) error {
	if s.Mode != "rule" && s.Mode != "global" && s.Mode != "direct" {
		return errors.New("invalid Mihomo mode")
	}
	if s.SubscriptionPath != "" && !filepath.IsAbs(s.SubscriptionPath) {
		return errors.New("local subscription path must be absolute")
	}
	return nil
}
func (r *Runtime) Snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.state
	s.Nodes = append([]Node{}, s.Nodes...)
	return s
}
func (r *Runtime) SaveSettings(s Settings) (Snapshot, error) {
	r.op.Lock()
	defer r.op.Unlock()
	if err := validateSettings(s); err != nil {
		return r.Snapshot(), err
	}
	r.mu.Lock()
	closed, running := r.closed, r.child != nil
	r.mu.Unlock()
	if closed {
		return r.Snapshot(), errors.New("core closed")
	}
	if running {
		return r.Snapshot(), errors.New("stop core before changing local settings")
	}
	if s.SubscriptionPath != "" {
		info, err := os.Stat(s.SubscriptionPath)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 8*1024*1024 {
			return r.Snapshot(), errors.New("local subscription must be a readable file of at most 8 MiB")
		}
	}
	if err := r.writeSettings(s); err != nil {
		return r.Snapshot(), err
	}
	r.mu.Lock()
	r.state.Settings = s
	r.mu.Unlock()
	return r.Snapshot(), nil
}
func (r *Runtime) writeSettings(s Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(r.options.WorkDir, ".settings-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(append(data, '\n')); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(name, filepath.Join(r.options.WorkDir, "settings.json"))
}

func allocatePorts() (Ports, error) {
	listeners := []net.Listener{}
	defer func() {
		for _, l := range listeners {
			l.Close()
		}
	}()
	ports := []int{}
	for i := 0; i < 3; i++ {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return Ports{}, err
		}
		listeners = append(listeners, l)
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	return Ports{ports[0], ports[1], ports[2]}, nil
}
func (r *Runtime) verifyBinary() error {
	f, err := os.Open(r.options.Binary)
	if err != nil {
		return errors.New("verified Mihomo binary unavailable; run core:prepare")
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != r.options.BinarySHA256 {
		return errors.New("Mihomo binary SHA256 mismatch")
	}
	return nil
}
func (r *Runtime) Start(ctx context.Context) (snapshot Snapshot, resultErr error) {
	r.op.Lock()
	defer r.op.Unlock()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return r.Snapshot(), errors.New("core closed")
	}
	if r.child != nil {
		r.mu.Unlock()
		return r.Snapshot(), errors.New("core already started")
	}
	startCtx, cancel := context.WithCancel(ctx)
	r.cancel = cancel
	r.state.Status = "starting"
	r.state.Failure = ""
	settings := r.state.Settings
	r.mu.Unlock()
	defer cancel()
	defer func() {
		if resultErr != nil {
			cleanupErr := r.stopChild()
			if cleanupErr != nil {
				resultErr = errors.Join(resultErr, cleanupErr)
			}
			r.mu.Lock()
			r.state.Status = "error"
			r.state.Failure = resultErr.Error()
			r.mu.Unlock()
			snapshot = r.Snapshot()
		}
	}()
	if settings.SubscriptionPath == "" {
		return r.Snapshot(), errors.New("select a local subscription file before starting core")
	}
	if err := r.verifyBinary(); err != nil {
		return r.Snapshot(), err
	}
	ports, err := allocatePorts()
	if err != nil {
		return r.Snapshot(), err
	}
	secretBytes := make([]byte, 32)
	if _, err := rand.Read(secretBytes); err != nil {
		return r.Snapshot(), err
	}
	secret := hex.EncodeToString(secretBytes)
	config, err := r.options.ConfigBuilder(startCtx, settings, ports, secret)
	if err != nil {
		return r.Snapshot(), errors.New("local configuration generation failed")
	}
	candidate := filepath.Join(r.options.WorkDir, "config.candidate.yaml")
	if err := os.WriteFile(candidate, config, 0600); err != nil {
		return r.Snapshot(), err
	}
	defer os.Remove(candidate)
	validationCtx, validationCancel := context.WithTimeout(startCtx, 10*time.Second)
	validation := exec.CommandContext(validationCtx, r.options.Binary, "-t", "-d", r.options.WorkDir, "-f", candidate)
	// Subscription errors may contain credentials; keep process output private.
	err = validation.Run()
	validationCancel()
	if err != nil {
		return r.Snapshot(), errors.New("Mihomo rejected local configuration")
	}
	if err := startCtx.Err(); err != nil {
		return r.Snapshot(), err
	}
	configPath := filepath.Join(r.options.WorkDir, "config.yaml")
	if err := os.Rename(candidate, configPath); err != nil {
		return r.Snapshot(), err
	}
	cmd := exec.Command(r.options.Binary, "-d", r.options.WorkDir, "-f", configPath)
	if err := cmd.Start(); err != nil {
		return r.Snapshot(), errors.New("could not start Mihomo child")
	}
	c := &child{cmd: cmd, done: make(chan struct{})}
	r.mu.Lock()
	r.child = c
	r.secret = secret
	r.state.MixedPort = ports.MixedPort
	r.state.ControllerPort = ports.ControllerPort
	r.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		r.mu.Lock()
		c.exited = true
		if r.child == c && r.state.Status == "running" {
			r.state.Status = "error"
			r.state.Failure = "Mihomo child exited unexpectedly"
		}
		r.mu.Unlock()
		close(c.done)
	}()
	readyCtx, readyCancel := context.WithTimeout(startCtx, 15*time.Second)
	defer readyCancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		var version struct {
			Version string `json:"version"`
		}
		if err := r.request(readyCtx, "GET", "/version", nil, &version); err == nil {
			if version.Version != "v"+r.options.Version {
				return r.Snapshot(), errors.New("unexpected Mihomo controller version")
			}
			if err := r.readNodes(readyCtx); err != nil {
				return r.Snapshot(), err
			}
			if err := startCtx.Err(); err != nil {
				return r.Snapshot(), err
			}
			r.mu.Lock()
			if c.exited {
				r.mu.Unlock()
				return r.Snapshot(), errors.New("Mihomo exited during startup")
			}
			r.state.Status = "running"
			r.state.Version = version.Version
			r.mu.Unlock()
			return r.Snapshot(), nil
		}
		select {
		case <-c.done:
			return r.Snapshot(), errors.New("Mihomo exited before controller readiness")
		case <-readyCtx.Done():
			return r.Snapshot(), errors.New("Mihomo controller readiness canceled or timed out")
		case <-ticker.C:
		}
	}
}
func (r *Runtime) Stop() (Snapshot, error) {
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Unlock()
	r.op.Lock()
	defer r.op.Unlock()
	if err := r.stopChild(); err != nil {
		return r.Snapshot(), err
	}
	r.mu.Lock()
	r.state.Status = "stopped"
	r.state.Failure = ""
	r.mu.Unlock()
	return r.Snapshot(), nil
}
func (r *Runtime) Close() error {
	r.mu.Lock()
	r.closed = true
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Unlock()
	_, err := r.Stop()
	r.client.CloseIdleConnections()
	return err
}
func (r *Runtime) stopChild() error {
	r.mu.Lock()
	c := r.child
	r.mu.Unlock()
	if c == nil {
		return nil
	}
	select {
	case <-c.done:
	default:
		// This prototype never elevates or launches helpers; reap only its child.
		if err := c.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return errors.New("could not stop owned Mihomo child")
		}
		select {
		case <-c.done:
		case <-time.After(5 * time.Second):
			return errors.New("Mihomo child did not terminate")
		}
	}
	r.mu.Lock()
	r.child = nil
	r.secret = ""
	r.state.MixedPort = 0
	r.state.ControllerPort = 0
	r.state.Nodes = []Node{}
	r.state.CurrentNode = ""
	r.mu.Unlock()
	return nil
}
func (r *Runtime) request(ctx context.Context, method, path string, body any, target any) error {
	r.mu.Lock()
	port, secret := r.state.ControllerPort, r.secret
	r.mu.Unlock()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	response, err := r.client.Do(req)
	if err != nil {
		return errors.New("local Mihomo controller unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Mihomo controller returned %d", response.StatusCode)
	}
	if target == nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 2*1024*1024+1))
	if err != nil {
		return err
	}
	if len(data) > 2*1024*1024 {
		return errors.New("Mihomo controller response too large")
	}
	if err := json.Unmarshal(data, target); err != nil {
		return errors.New("invalid Mihomo controller response")
	}
	return nil
}

type proxyItem struct {
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}

func (r *Runtime) readNodes(ctx context.Context) error {
	var response struct {
		Proxies map[string]proxyItem `json:"proxies"`
	}
	if err := r.request(ctx, "GET", "/proxies", nil, &response); err != nil {
		return err
	}
	selector, ok := response.Proxies["节点选择"]
	if !ok {
		return errors.New("Mihomo node selector missing")
	}
	nodes := []Node{}
	for _, name := range selector.All {
		p, ok := response.Proxies[name]
		if !ok {
			continue
		}
		nodes = append(nodes, Node{Name: name, Type: p.Type, Active: name == selector.Now})
	}
	r.mu.Lock()
	r.state.Nodes = nodes
	r.state.CurrentNode = selector.Now
	r.mu.Unlock()
	return nil
}
func (r *Runtime) SelectNode(ctx context.Context, name string) (Snapshot, error) {
	r.op.Lock()
	defer r.op.Unlock()
	if r.Snapshot().Status != "running" {
		return r.Snapshot(), errors.New("core is not running")
	}
	if err := r.readNodes(ctx); err != nil {
		return r.Snapshot(), err
	}
	found := false
	for _, n := range r.Snapshot().Nodes {
		if n.Name == name {
			found = true
		}
	}
	if !found {
		return r.Snapshot(), errors.New("node does not belong to the current selector")
	}
	if err := r.request(ctx, "PUT", "/proxies/"+url.PathEscape("节点选择"), map[string]string{"name": name}, nil); err != nil {
		return r.Snapshot(), err
	}
	if err := r.readNodes(ctx); err != nil {
		return r.Snapshot(), err
	}
	if r.Snapshot().CurrentNode != name {
		return r.Snapshot(), errors.New("Mihomo node selection was not applied")
	}
	return r.Snapshot(), nil
}
func (r *Runtime) SetMode(ctx context.Context, mode string) (Snapshot, error) {
	r.op.Lock()
	defer r.op.Unlock()
	s := r.Snapshot().Settings
	s.Mode = mode
	if err := validateSettings(s); err != nil {
		return r.Snapshot(), err
	}
	if r.Snapshot().Status != "running" {
		return r.Snapshot(), errors.New("core is not running")
	}
	if err := r.request(ctx, "PATCH", "/configs", map[string]string{"mode": mode}, nil); err != nil {
		return r.Snapshot(), err
	}
	if err := r.writeSettings(s); err != nil {
		return r.Snapshot(), err
	}
	r.mu.Lock()
	r.state.Settings = s
	r.mu.Unlock()
	return r.Snapshot(), nil
}
