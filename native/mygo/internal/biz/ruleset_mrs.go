package biz

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

// MRS v1 is a zstd frame containing a typed header and a binary trie or
// merged IP ranges. Bound the frame before trusting any of its array sizes.
func readMRS(data []byte, behavior, host string, addr netip.Addr) (valid, matched bool) {
	if len(data) < 12 || !bytes.HasPrefix(data, zstdFrameMagic[:]) {
		return false, false
	}
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(32<<20))
	if err != nil {
		return false, false
	}
	defer decoder.Close()
	body, err := decoder.DecodeAll(data, nil)
	if err != nil || len(body) < 22 || string(body[:4]) != "MRS\x01" || body[4] > 1 || int64(binary.BigEndian.Uint64(body[5:])) <= 0 {
		return false, false
	}
	domain := body[4] == 0
	if behavior != "" && (domain && behavior != "domain" || !domain && behavior != "ipcidr") {
		return false, false
	}
	extra := binary.BigEndian.Uint64(body[13:])
	if extra > uint64(len(body)-22) || body[21+extra] != 1 {
		return false, false
	}
	raw := body[22+extra:]
	take := func(width int) []byte {
		if len(raw) < 8 {
			return nil
		}
		count := binary.BigEndian.Uint64(raw)
		raw = raw[8:]
		if count == 0 || count > uint64(len(raw)/width) {
			return nil
		}
		size := int(count) * width
		block := raw[:size]
		raw = raw[size:]
		return block
	}
	if !domain {
		ranges := take(32)
		if len(ranges) == 0 || len(raw) != 0 {
			return false, false
		}
		var last netip.Addr
		for len(ranges) > 0 {
			start := netip.AddrFrom16([16]byte(ranges)).Unmap()
			end := netip.AddrFrom16([16]byte(ranges[16:])).Unmap()
			if start.BitLen() != end.BitLen() || end.Less(start) || last.IsValid() && !last.Less(start) {
				return false, false
			}
			if addr.IsValid() && !addr.Less(start) && !end.Less(addr) {
				matched = true
			}
			ranges, last = ranges[32:], end
		}
		return true, matched
	}
	leaves, bitmap, labels := take(8), take(8), take(1)
	if len(raw) != 0 || len(labels) == 0 {
		return false, false
	}
	nodes := len(labels) + 1
	if !mrsBitmapSize(leaves, nodes) || !mrsBitmapSize(bitmap, nodes*2-1) {
		return false, false
	}
	// Each zero is a child in breadth-first order, each one terminates a
	// parent's list. Track only branches that can still match the query.
	reverse := []rune(strings.ToLower(host))
	slices.Reverse(reverse)
	query := string(reverse)
	candidates := make(map[int]int)
	if query != "" {
		candidates[0] = 0
	}
	edge := 0
	for parent := range nodes {
		if parent > edge {
			return false, false
		}
		offset, possible := 0, false
		if len(candidates) > 0 {
			offset, possible = candidates[parent]
			if possible {
				delete(candidates, parent)
				if offset == len(query) && mrsBit(leaves, parent) {
					matched = true
				}
			}
		}
		first := edge
		for !mrsBit(bitmap, parent+edge) {
			if edge >= len(labels) {
				return false, false
			}
			label := labels[edge]
			if edge > first && labels[edge-1] >= label {
				return false, false
			}
			edge++
			if !possible || offset >= len(query) {
				continue
			}
			switch label {
			case '+':
				matched = true
			case '*':
				n := strings.IndexByte(query[offset:], '.')
				if n < 0 {
					n = len(query) - offset
				}
				if n > 0 {
					candidates[edge] = offset + n
				}
			default:
				if label == query[offset] {
					candidates[edge] = offset + 1
				}
			}
		}
		if edge == first && !mrsBit(leaves, parent) {
			return false, false
		}
	}
	return edge == len(labels), matched
}

func mrsBitmapSize(data []byte, count int) bool {
	if len(data) != (count+63)/64*8 {
		return false
	}
	tail := uint(count % 64)
	return tail == 0 || binary.BigEndian.Uint64(data[len(data)-8:])>>tail == 0
}

func mrsBit(data []byte, index int) bool {
	// The words are big endian; bits are numbered from the low bit.
	return data[index/8^7]&(1<<uint(index%8)) != 0
}

// Conversion uses the bundled core's real MRS loader. Only a user-initiated
// repair needs this second check. Do not download or apply any policy here.
func (m *MihomoProcess) verifyRuleLoad(ctx context.Context, dir string, def ruleSetDef, data []byte) error {
	source := filepath.Join(dir, "source.mrs")
	if err := os.WriteFile(source, data, 0600); err != nil {
		return err
	}
	timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, m.binaryPath, "convert-ruleset", def.Behavior, "mrs", source, os.DevNull)
	cmd.Dir = dir
	cmd.Env = m.mihomoEnv()
	cleanup, err := m.startCoreProcess(cmd)
	if err == nil {
		err = cmd.Wait()
		cleanup()
	}
	if timeout.Err() != nil {
		return timeout.Err()
	}
	if err != nil {
		return errors.New(def.Name + " 规则无法由内核加载")
	}
	return nil
}
