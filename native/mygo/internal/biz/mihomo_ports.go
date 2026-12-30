package biz

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
)

const (
	firstMixedPort   = 7890
	preferredPortMin = 10240
	preferredPortMax = 32000
)

func isAvoidedAutoPort(port int) bool {
	switch port {
	case 10808, 10809, 10810, 11434, 15672, 20170, 20171, 20172, 27017:
		return true
	default:
		return false
	}
}

func isPreferredAutoPort(port int) bool {
	return port >= preferredPortMin && port <= preferredPortMax && !isAvoidedAutoPort(port)
}

func randomPreferredPort(exclude []int) int {
	span := preferredPortMax - preferredPortMin + 1
	for range 32 {
		p := preferredPortMin + rand.IntN(span)
		if !isAvoidedAutoPort(p) && !slices.Contains(exclude, p) {
			return p
		}
	}
	return preferredPortMin + rand.IntN(span)
}

func AllocateDistinctRuntimePorts() (RuntimePorts, error) {
	return AllocateRuntimePorts(0, false)
}

func listenRuntimePortOn(ip net.IP, network string, port int) (io.Closer, int, error) {
	if strings.HasPrefix(network, "udp") {
		conn, err := net.ListenUDP(network, &net.UDPAddr{IP: ip, Port: port})
		if err != nil {
			return nil, 0, err
		}
		return conn, conn.LocalAddr().(*net.UDPAddr).Port, nil
	}
	l, err := net.ListenTCP(network, &net.TCPAddr{IP: ip, Port: port})
	if err != nil {
		return nil, 0, err
	}
	return l, l.Addr().(*net.TCPAddr).Port, nil
}

func listenRuntimePort(network string, port int) (io.Closer, int, error) {
	return listenRuntimePortOn(net.IPv4(127, 0, 0, 1), network, port)
}

func probePortPair(ip net.IP, tcpNet, udpNet string, port int, allowUnsupported bool) error {
	tcpL, _, err := listenRuntimePortOn(ip, tcpNet, port)
	if err != nil {
		if allowUnsupported && isAddrFamilyUnsupported(err) {
			return nil
		}
		return err
	}
	_ = tcpL.Close()
	udpL, _, err := listenRuntimePortOn(ip, udpNet, port)
	if err != nil {
		if allowUnsupported && isAddrFamilyUnsupported(err) {
			return nil
		}
		return err
	}
	_ = udpL.Close()
	return nil
}

type occupiedPort int

func (p occupiedPort) Error() string {
	return fmt.Sprintf("端口 %d 已被占用，请更换其他端口", int(p))
}

func checkMixedPortAvailable(port int, allowLan bool) error {
	if port == 0 {
		return nil
	}
	if !validCustomPort(port) {
		return errors.New("自定义端口须为 0（自动）或 1024-65535")
	}
	occupiedErr := occupiedPort(port)
	if err := probePortPair(net.IPv4(127, 0, 0, 1), "tcp4", "udp4", port, false); err != nil {
		return occupiedErr
	}
	if allowLan {
		if hasLoopbackShadowListener(port) {
			return occupiedErr
		}
		if err := probePortPair(net.IPv4zero, "tcp4", "udp4", port, false); err != nil {
			return occupiedErr
		}
		if err := probePortPair(net.IPv6unspecified, "tcp6", "udp6", port, true); err != nil {
			return occupiedErr
		}
	}
	return nil
}

type runtimePortBinder func(string, int) (io.Closer, int, error)

type portSlot struct {
	paired bool
}

func allocatePortSlots(slots []portSlot, used []int, alternate bool, choose, match runtimePortBinder) ([]int, error) {
	var listeners []io.Closer
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	reserve := func(bind runtimePortBinder, network string, hint int) (int, error) {
		l, port, err := bind(network, hint)
		if err == nil {
			listeners = append(listeners, l)
		}
		return port, err
	}
	assigned := make([]int, 0, len(slots))
	exclude := slices.Clone(used)
	primary, other := "tcp4", "udp4"
	conflicts := 0
	for attempts := 0; len(assigned) < len(slots); attempts++ {
		if attempts >= 32 {
			return nil, errors.New("本地端口被占用")
		}
		paired := slots[len(assigned)].paired
		network := "tcp4"
		if paired {
			network = primary
		}
		// Prefer 10240-32000 to stay clear of OS ephemeral / Hyper-V ranges
		// and mainstream dev/proxy ports. Fall back to OS assignment (0)
		// only after repeated conflicts in the preferred range.
		hint := randomPreferredPort(exclude)
		if conflicts >= 8 && (!alternate || conflicts%4 < 2) {
			hint = 0
		}
		port, err := reserve(choose, network, hint)
		if err != nil {
			if hint == 0 || !isPortRetryableError(err) {
				return nil, err
			}
			conflicts++
			if alternate && paired {
				primary, other = other, primary
			}
			continue
		}
		if slices.Contains(exclude, port) {
			conflicts++
			if alternate && paired {
				primary, other = other, primary
			}
			continue
		}
		if paired {
			_, err = reserve(match, other, port)
			if err != nil {
				conflicts++
				if alternate && paired {
					primary, other = other, primary
				}
				continue
			}
		}
		conflicts = 0
		assigned = append(assigned, port)
		exclude = append(exclude, port)
	}
	return assigned, nil
}

// Probes close before the child binds. Keep other launches in the same
// process from probing these ports until ownership and authentication finish.
type startPortLease [3]int

var launching = struct {
	sync.Mutex
	active map[*startPortLease]struct{}
}{active: make(map[*startPortLease]struct{})}

func (lease *startPortLease) release() {
	launching.Lock()
	delete(launching.active, lease)
	launching.Unlock()
}

func (lease *startPortLease) allocate(custom int, lan bool) (RuntimePorts, error) {
	launching.Lock()
	defer launching.Unlock()
	delete(launching.active, lease)
	var used []int
	for pending := range launching.active {
		used = append(used, pending[:]...)
	}
	ports, err := allocateStartupPorts(custom, lan, used...)
	if err == nil {
		*lease = startPortLease{ports.MixedPort, ports.ControllerPort, ports.DNSPort}
		launching.active[lease] = struct{}{}
	}
	return ports, err
}

func (lease *startPortLease) automatic(preferred int, lan bool) (RuntimePorts, error) {
	ports, err := lease.allocate(preferred, lan)
	// A controller or DNS allocation failure is not a reason to move the client port.
	if errors.Is(err, occupiedPort(preferred)) {
		return lease.allocate(0, lan)
	}
	return ports, err
}

func AllocateRuntimePorts(customMixedPort int, allowLan bool) (RuntimePorts, error) {
	var lease startPortLease
	defer lease.release()
	return lease.allocate(customMixedPort, allowLan)
}

func allocateAvailablePorts(customMixedPort int, allowLan bool, used ...int) (RuntimePorts, error) {
	if customMixedPort == 0 {
		return allocateRuntimePorts(runtime.GOOS == "windows", listenRuntimePort, listenRuntimePort, used...)
	}
	if slices.Contains(used, customMixedPort) {
		return RuntimePorts{}, occupiedPort(customMixedPort)
	}
	if err := checkMixedPortAvailable(customMixedPort, allowLan); err != nil {
		return RuntimePorts{}, err
	}
	ip := net.IPv4(127, 0, 0, 1)
	if allowLan {
		ip = net.IPv4zero
	}
	tcpL, _, err := listenRuntimePortOn(ip, "tcp4", customMixedPort)
	if err != nil {
		return RuntimePorts{}, occupiedPort(customMixedPort)
	}
	defer tcpL.Close()
	udpL, _, err := listenRuntimePortOn(ip, "udp4", customMixedPort)
	if err != nil {
		return RuntimePorts{}, occupiedPort(customMixedPort)
	}
	defer udpL.Close()

	ports, err := allocatePortSlots(
		[]portSlot{{paired: false}, {paired: true}},
		append(used, customMixedPort),
		runtime.GOOS == "windows",
		listenRuntimePort,
		listenRuntimePort,
	)
	if err != nil {
		return RuntimePorts{}, err
	}
	return RuntimePorts{MixedPort: customMixedPort, ControllerPort: ports[0], DNSPort: ports[1]}, nil
}

func allocateRuntimePorts(alternate bool, choose, match runtimePortBinder, used ...int) (RuntimePorts, error) {
	ports, err := allocatePortSlots(
		[]portSlot{{paired: true}, {paired: false}, {paired: true}},
		used,
		alternate,
		choose,
		match,
	)
	if err != nil {
		return RuntimePorts{}, err
	}
	return RuntimePorts{MixedPort: ports[0], ControllerPort: ports[1], DNSPort: ports[2]}, nil
}
