package delta

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

const (
	contentMagic = "YYDELTA2"
	copyMethod   = 1
	addMethod    = 2
	replayBlock  = 32 << 10
)

type contentHeader struct {
	Magic        [8]byte
	Base, Output [sha256.Size]byte
	Method, Size uint32
}

func (h contentHeader) algorithm() string {
	switch h.Method {
	case copyMethod:
		return "copy"
	case addMethod:
		return "add"
	default:
		return ""
	}
}

// ApplyContent reconstructs only the canonical application tar. The caller
// verifies its signed digest before passing it to the existing installer.
func ApplyContent(ctx context.Context, target, from, installedDir, patchPath, destPath string, expectedSize int64, algorithm string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !bundle.DesktopVersion(from) || target != bundle.Windows && target != bundle.Mac || expectedSize < 1024 || expectedSize > maxTar || expectedSize%512 != 0 || algorithm == "" {
		return errInvalid
	}
	patch, err := openPatch(patchPath)
	if err != nil {
		return err
	}
	defer patch.Close()
	var h contentHeader
	if err = binary.Read(patch, binary.LittleEndian, &h); err != nil || string(h.Magic[:]) != contentMagic || h.algorithm() != algorithm || int64(h.Size) != expectedSize {
		return errInvalid
	}
	return apply(ctx, target, from, installedDir, destPath, io.LimitReader(patch, bundle.MaxDownload), expectedSize, h.Base, h.Output,
		func(src *bufio.Reader, dst *limitedWriter, base io.ReaderAt, size int64) error {
			return replay(src, dst, base, size, h.Method == addMethod)
		})
}

// Each replayBlock contains zero runs and the following nonzero byte
// difference, modulo 256. A final run may end at the block boundary.
func addChanges(src *bufio.Reader, data []byte) error {
	for len(data) > 0 {
		skip, err := binary.ReadUvarint(src)
		if err != nil || skip > uint64(len(data)) {
			return errInvalid
		}
		data = data[skip:]
		if len(data) == 0 {
			return nil
		}
		d, err := src.ReadByte()
		if err != nil || d == 0 {
			return errInvalid
		}
		data[0] += d
		data = data[1:]
	}
	return nil
}
