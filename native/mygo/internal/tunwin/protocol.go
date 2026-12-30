package tunwin

import (
	"encoding/binary"
	"errors"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

const (
	opStart byte = 1
	opStop  byte = 2

	respErr              byte = 0
	respOK               byte = 1
	respDiscoveryWarning byte = 2

	targetFrameSize = 12
	startFrameSize  = 1 + targetFrameSize
)

var errPeer = errors.New("无法确认 TUN 会话身份")

type pipeCommand struct {
	op     byte
	target biz.TunnelTarget
}

func encodeTarget(target biz.TunnelTarget) ([targetFrameSize]byte, error) {
	var frame [targetFrameSize]byte
	if target.ProcessID == 0 || target.MixedPort < 1024 || target.MixedPort > 65535 || target.DNSPort < 1024 || target.DNSPort > 65535 || target.MixedPort == target.DNSPort {
		return frame, errPeer
	}
	binary.LittleEndian.PutUint32(frame[:], target.ProcessID)
	binary.LittleEndian.PutUint32(frame[4:], uint32(target.MixedPort))
	binary.LittleEndian.PutUint32(frame[8:], uint32(target.DNSPort))
	return frame, nil
}

func decodeTarget(frame [targetFrameSize]byte) (biz.TunnelTarget, error) {
	target := biz.TunnelTarget{
		ProcessID: binary.LittleEndian.Uint32(frame[:]),
		MixedPort: int(binary.LittleEndian.Uint32(frame[4:])),
		DNSPort:   int(binary.LittleEndian.Uint32(frame[8:])),
	}
	if _, err := encodeTarget(target); err != nil {
		return biz.TunnelTarget{}, err
	}
	return target, nil
}

func encodeStartFrame(target biz.TunnelTarget) ([startFrameSize]byte, error) {
	var frame [startFrameSize]byte
	payload, err := encodeTarget(target)
	if err != nil {
		return frame, err
	}
	frame[0] = opStart
	copy(frame[1:], payload[:])
	return frame, nil
}

func encodeStopFrame() [1]byte {
	return [1]byte{opStop}
}

func decodeCommandFrame(raw []byte) (pipeCommand, error) {
	if len(raw) == 0 {
		return pipeCommand{}, errPeer
	}
	switch raw[0] {
	case opStart:
		if len(raw) != startFrameSize {
			return pipeCommand{}, errPeer
		}
		var payload [targetFrameSize]byte
		copy(payload[:], raw[1:])
		target, err := decodeTarget(payload)
		if err != nil {
			return pipeCommand{}, err
		}
		return pipeCommand{op: opStart, target: target}, nil
	case opStop:
		if len(raw) != 1 {
			return pipeCommand{}, errPeer
		}
		return pipeCommand{op: opStop}, nil
	default:
		return pipeCommand{}, errPeer
	}
}
