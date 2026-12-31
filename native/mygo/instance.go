package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
)

// Keep the packaged MyGo socket and args envelope so previous launchers
// (including the updater) can still contact the running app.
func instanceSocket(cache string) (string, error) {
	sum := sha256.Sum256([]byte(instanceIdentifier() + "\nYouYu"))
	file := fmt.Sprintf("mygo-%d-%x.sock", os.Getuid(), sum[:6])
	return instanceSocketPath(cache, file)
}

type instanceRequest struct {
	ID   string   `json:"id,omitempty"`
	Args []string `json:"args"`
}

type instanceServer struct {
	listener *net.UnixListener
	socket   os.FileInfo
	lock     *os.File
	ready    chan struct{}
	done     chan struct{}
	handle   func([]string) bool
	mu       sync.Mutex
	accepted map[string]time.Time
}

func (s *instanceServer) close() {
	close(s.done)
	path := s.listener.Addr().String()
	s.listener.Close()
	if current, err := os.Lstat(path); err == nil && s.socket != nil && os.SameFile(s.socket, current) {
		_ = os.Remove(path)
	}
	s.lock.Close()
}

func (s *instanceServer) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-s.done:
				return
			case <-time.After(100 * time.Millisecond):
				continue
			}
		}
		go s.receive(conn)
	}
}

func (s *instanceServer) receive(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	var r instanceRequest
	if json.NewDecoder(io.LimitReader(conn, 64<<10)).Decode(&r) != nil || r.Args == nil || len(r.ID) > 64 {
		return
	}
	select {
	case <-s.ready:
	case <-s.done:
		return
	case <-time.After(2 * time.Second):
		return
	}
	if s.deliver(r) && r.ID != "" {
		_ = json.NewEncoder(conn).Encode(r.ID)
	}
}

// A lost reply can race a retry. Serialize acceptance, including the
// handoff to the desktop queue, and retain only a bounded replay window.
func (s *instanceServer) deliver(r instanceRequest) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
		return false
	default:
	}
	now := time.Now()
	for id, when := range s.accepted {
		if now.Sub(when) > 10*time.Second {
			delete(s.accepted, id)
		}
	}
	if _, seen := s.accepted[r.ID]; seen {
		return true
	}
	if len(s.accepted) >= 256 || !s.handle(r.Args) {
		return false
	}
	if r.ID != "" {
		s.accepted[r.ID] = time.Now()
	}
	return true
}

var errInstanceUnconfirmed = errors.New("正在运行的 YouYu 未确认请求，请稍后重试")

func exchangeInstance(conn net.Conn, request instanceRequest, end time.Time) error {
	defer conn.Close()
	instanceForeground()
	if err := conn.SetDeadline(end); err != nil {
		return err
	}
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return err
	}
	// Old receivers wait for EOF. New receivers decode one JSON message.
	if uc, ok := conn.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	var reply string
	if json.NewDecoder(io.LimitReader(conn, 128)).Decode(&reply) != nil || reply != request.ID {
		return errInstanceUnconfirmed
	}
	return nil
}

func deliverToInstance(socket string, request instanceRequest, budget time.Duration) error {
	return deliverToOwner(nil, socket, request, budget)
}

func deliverToOwner(lock *os.File, socket string, request instanceRequest, budget time.Duration) error {
	deadline := time.Now().Add(budget)
	for attempt := 0; attempt < 3; attempt++ {
		if attempt != 0 {
			time.Sleep(budget / 30)
		}
		remaining := min(time.Until(deadline), budget/4)
		if remaining <= 0 {
			break
		}
		end := time.Now().Add(remaining)
		conn, err := net.DialTimeout("unix", registeredSocket(lock, socket), remaining)
		if err == nil && exchangeInstance(conn, request, end) == nil {
			return nil
		}
	}
	return errInstanceUnconfirmed
}

func openInstance(dir, socket string, args []string, handle func([]string) bool) (*instanceServer, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "."+filepath.Base(socket)+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	owner, err := lockInstance(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	if !owner {
		defer f.Close()
		if acceptingInstallation {
			return nil, errInstanceUnconfirmed
		}
		return nil, deliverToOwner(f, socket, instanceRequest{rand.Text(), args}, 3*time.Second)
	}
	if info, e := os.Lstat(socket); e == nil {
		if info.Mode()&os.ModeSocket == 0 {
			f.Close()
			return nil, errors.New("启动通信路径已被占用")
		}

		// An older application has no file lock. Never unlink its live socket.
		if conn, e := net.DialTimeout("unix", socket, time.Second); e == nil {
			defer f.Close()
			if acceptingInstallation {
				conn.Close()
				return nil, errInstanceUnconfirmed
			}
			return nil, exchangeInstance(conn, instanceRequest{rand.Text(), args}, time.Now().Add(time.Second))
		} else if !staleInstanceSocket(e) {
			f.Close()
			return nil, e
		}
		if current, e := os.Lstat(socket); e != nil || !os.SameFile(current, info) {
			f.Close()
			return nil, errInstanceUnconfirmed
		}
		if err = os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
			f.Close()
			return nil, err
		}
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		f.Close()
		return nil, err
	}
	// A previous launcher can still replace the path. Never unlink its endpoint.
	ln.SetUnlinkOnClose(false)
	identity, _ := os.Lstat(socket)
	registerSocket(f, socket, identity)
	s := &instanceServer{
		listener: ln, socket: identity, lock: f, ready: make(chan struct{}), done: make(chan struct{}),
		handle: handle, accepted: make(map[string]time.Time),
	}
	go s.accept()
	return s, nil
}

func startInstance() (*instanceServer, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	socket, err := instanceSocket(cache)
	if err != nil {
		return nil, err
	}
	// MyGo consumes the login flag before main. Preserve that intent across handoff.
	args := os.Args[1:]
	if mygo.App.WasOpenedAtLogin() {
		args = append(slices.Clone(args), "--mygo-opened-at-login")
	}
	s, err := openInstance(filepath.Join(cache, "YouYu"), socket, args, desktop.handleInstance)
	if s != nil {
		mygo.App.OnQuit(s.close)
	}
	return s, err
}

func (d *Desktop) handleInstance(args []string) bool {
	if d.stopping.Load() {
		return false
	}
	if slices.Contains(args, install.QuitArgument) {
		quitAppFn()
		return true
	}
	if backgroundRequest(args) || slices.Contains(args, "--mygo-opened-at-login") {
		return true
	}

	if core.quitPending.Load() {
		return false
	}
	req := desktopRequest{
		ctx: context.Background(), result: make(chan desktopResult, 1),
		fn: func() (DesktopReply, error) { d.showMain(); return DesktopReply{}, nil },
	}
	select {
	case d.requests <- req:
		return true
	case <-d.stop:
		return false
	case <-time.After(2 * time.Second):
		return false
	}
}
