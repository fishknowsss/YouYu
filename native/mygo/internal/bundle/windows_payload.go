package bundle

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"

	"github.com/klauspost/compress/zstd"
)

const (
	windowsMarker = "YouYuWinZstd1\n"
	windowsHeader = len(windowsMarker) + 8
	maxTarSize    = maxExpanded + 8<<20
)

var errPayload = errors.New("安装包压缩数据无效")

func windowsLengths(b []byte) (int64, int64) {
	if len(b) < windowsHeader+4 || !bytes.HasPrefix(b, []byte(windowsMarker)) || binary.LittleEndian.Uint32(b[windowsHeader:]) != 0xfd2fb528 {
		return 0, 0
	}
	n := int64(binary.LittleEndian.Uint32(b[len(windowsMarker):]))
	size := int64(binary.LittleEndian.Uint32(b[len(windowsMarker)+4:]))
	if n < 4 || n > MaxDownload || size < 1024 || size > maxTarSize || size%512 != 0 {
		return 0, 0
	}
	return n, size
}

func unpackWindows(in io.Reader, n, size int64, consume func(io.Reader) error) error {
	body := &io.LimitedReader{R: in, N: n}
	d, err := zstd.NewReader(body, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(8<<20), zstd.WithDecoderLowmem(true))
	if err != nil {
		return err
	}
	defer d.Close()
	tar := &io.LimitedReader{R: d, N: size + 1}
	if err := consume(tar); err != nil {
		return err
	}
	if tar.N != 1 || body.N != 0 {
		return errPayload
	}
	return nil
}

// WindowsFrame locates the exact embedded string on the build or test
// host. The executable may contain another string constant for the marker.
func WindowsFrame(data []byte) ([]byte, error) {
	var frame []byte
	for {
		at := bytes.Index(data, []byte(windowsMarker))
		if at < 0 {
			break
		}
		data = data[at:]
		n, _ := windowsLengths(data)
		if n > 0 {
			if frame != nil || int64(len(data)) < int64(windowsHeader)+n {
				return nil, errPayload
			}
			frame = data[:int64(windowsHeader)+n]
		}
		data = data[len(windowsMarker):]
	}
	return frame, nil
}

func WindowsPayload(data []byte) ([]byte, bool, error) {
	frame, err := WindowsFrame(data)
	if err != nil || frame == nil {
		return nil, err != nil, err
	}
	n, size := windowsLengths(frame)
	var out bytes.Buffer
	out.Grow(int(size))
	err = unpackWindows(bytes.NewReader(frame[windowsHeader:]), n, size, func(r io.Reader) error { _, err := out.ReadFrom(r); return err })
	return out.Bytes(), true, err
}

// The installer consumes just its embedded string, never scans an input EXE.
func extractWindows(ctx context.Context, in *bufio.Reader, dir, version string) error {
	b, err := in.Peek(windowsHeader + 4)
	if err != nil {
		return errPayload
	}
	n, size := windowsLengths(b)
	if n == 0 {
		return errPayload
	}
	if _, err = in.Discard(windowsHeader); err != nil {
		return err
	}
	err = unpackWindows(in, n, size, func(raw io.Reader) error { return ExtractTar(ctx, raw, dir, Windows, version) })
	if err != nil {
		return err
	}
	if _, err = in.ReadByte(); err != io.EOF {
		return errPayload
	}
	return ctx.Err()
}
