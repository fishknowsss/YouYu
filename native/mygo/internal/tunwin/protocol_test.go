package tunwin

import (
	"errors"
	"testing"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func TestFramedProtocolRoundTripAndValidation(t *testing.T) {
	want := biz.TunnelTarget{ProcessID: 4242, MixedPort: 28080, DNSPort: 28053}
	startFrame, err := encodeStartFrame(want)
	if err != nil {
		t.Fatalf("encodeStartFrame failed: %v", err)
	}
	if startFrame[0] != opStart {
		t.Fatalf("unexpected start opcode: %d", startFrame[0])
	}
	cmd, err := decodeCommandFrame(startFrame[:])
	if err != nil {
		t.Fatalf("decodeCommandFrame(start) failed: %v", err)
	}
	if cmd.op != opStart || cmd.target != want {
		t.Fatalf("decoded start command = %+v, want op=%d target=%+v", cmd, opStart, want)
	}

	stopFrame := encodeStopFrame()
	cmd, err = decodeCommandFrame(stopFrame[:])
	if err != nil {
		t.Fatalf("decodeCommandFrame(stop) failed: %v", err)
	}
	if cmd.op != opStop || cmd.target != (biz.TunnelTarget{}) {
		t.Fatalf("decoded stop command = %+v, want opStop with zero target", cmd)
	}

	for _, bad := range []biz.TunnelTarget{
		{},
		{ProcessID: 0, MixedPort: 20000, DNSPort: 20001},
		{ProcessID: 1, MixedPort: 80, DNSPort: 20001},
		{ProcessID: 1, MixedPort: 20000, DNSPort: 53},
		{ProcessID: 1, MixedPort: 70000, DNSPort: 20001},
		{ProcessID: 1, MixedPort: 20000, DNSPort: 20000},
	} {
		if _, err := encodeStartFrame(bad); !errors.Is(err, errPeer) {
			t.Fatalf("expected invalid target %+v rejected with errPeer, got %v", bad, err)
		}
	}

	for _, raw := range [][]byte{
		nil,
		{},
		{0},
		{99},
		{opStart, 1, 2, 3},
		{opStop, 0},
	} {
		if _, err := decodeCommandFrame(raw); !errors.Is(err, errPeer) {
			t.Fatalf("expected invalid raw frame %v rejected with errPeer, got %v", raw, err)
		}
	}
}
