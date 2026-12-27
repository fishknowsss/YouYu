package delta

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/klauspost/compress/zstd"
)

// Generate is used only by the release builder. It replays each patch against
// a fresh installation of the previous version before publishing any output.
func Generate(ctx context.Context, target, from, oldPath, newPath, outPath string) error {
	return generate(ctx, target, from, oldPath, newPath, outPath, nil)
}

type ContentInfo struct {
	Size      int64  `json:"contentSize"`
	SHA256    string `json:"contentSHA256"`
	Algorithm string `json:"algorithm"`
}

func GenerateContent(ctx context.Context, target, from, oldPath, newPath, outPath string) (ContentInfo, error) {
	var info ContentInfo
	err := generate(ctx, target, from, oldPath, newPath, outPath, &info)
	return info, err
}

func generate(ctx context.Context, target, from, oldPath, newPath, outPath string, info *ContentInfo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !bundle.DesktopVersion(from) || (target != bundle.Windows && target != bundle.Mac) {
		return errInvalid
	}
	tmp, err := os.MkdirTemp(filepath.Dir(outPath), ".youyu-check-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	installed := filepath.Join(tmp, "previous")
	if err = os.Mkdir(installed, 0700); err != nil {
		return err
	}
	old, err := readImage(ctx, oldPath, target)
	if err != nil {
		return err
	}
	if err = bundle.ExtractTar(ctx, bytes.NewReader(old.raw), installed, target, from); err != nil {
		return err
	}
	next, err := readImage(ctx, newPath, target)
	if err != nil {
		return err
	}

	patch, restored := filepath.Join(tmp, "patch"), filepath.Join(tmp, "restored")
	if info == nil {
		if err = makePatch(ctx, old.raw, next, patch); err != nil {
			return err
		}
		if err = Apply(ctx, target, from, installed, patch, restored, int64(len(next.all))); err != nil {
			return err
		}
	} else {
		if patch, err = makeContent(ctx, tmp, old.raw, next.raw, info); err != nil {
			return err
		}
		if err = ApplyContent(ctx, target, from, installed, patch, restored, info.Size, info.Algorithm); err != nil {
			return err
		}
	}
	in, err := os.Open(patch)
	if err != nil {
		return err
	}
	defer in.Close()
	return exclusive(outPath, func(out *os.File) error {
		_, err := io.Copy(&limitedWriter{ctx, out, bundle.MaxDownload}, in)
		return err
	})
}

func makeContent(ctx context.Context, tmp string, base, next []byte, info *ContentInfo) (string, error) {
	h := contentHeader{Base: sha256.Sum256(base), Output: sha256.Sum256(next), Size: uint32(len(next))}
	copy(h.Magic[:], contentMagic)
	var best string
	var size int64
	for _, method := range []uint32{copyMethod, addMethod} {
		h.Method = method
		candidate := filepath.Join(tmp, h.algorithm())
		err := exclusive(candidate, func(out *os.File) error {
			w := &limitedWriter{ctx, out, bundle.MaxDownload}
			if err := binary.Write(w, binary.LittleEndian, h); err != nil {
				return err
			}
			z, err := zstd.NewWriter(w, zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(maxWindow), zstd.WithEncoderLevel(zstd.SpeedBestCompression))
			if err != nil {
				return err
			}
			encodeCandidate := encode
			if method == addMethod {
				encodeCandidate = encodeAdd
			}
			return errors.Join(encodeCandidate(ctx, z, base, next), z.Close())
		})
		if err != nil {
			return "", err
		}
		st, err := os.Stat(candidate)
		if err != nil {
			return "", err
		}
		if best == "" || st.Size() < size {
			best, size = candidate, st.Size()
			*info = ContentInfo{int64(h.Size), hex.EncodeToString(h.Output[:]), h.algorithm()}
		}
	}
	return best, nil
}

type image struct {
	all, prefix, payload, suffix, raw []byte
}

func readImage(ctx context.Context, name, target string) (image, error) {
	var i image
	st, err := os.Lstat(name)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > bundle.MaxDownload {
		return i, errInvalid
	}
	f, err := os.Open(name)
	if err != nil {
		return i, err
	}
	defer f.Close()
	i.all = make([]byte, st.Size())
	if _, err = io.ReadFull(f, i.all); err != nil {
		return i, err
	}
	if target == bundle.Windows {
		if raw, found, err := bundle.WindowsPayload(i.all); found {
			i.raw = raw
			return i, err
		}
	}
	// Mac updates and legacy Windows installers use Go gzip at best compression.
	marker := []byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 2, 0xff}
	start := bytes.Index(i.all, marker)
	if start < 0 || (target == bundle.Mac && start != 0) || (target == bundle.Windows && start == 0) {
		return i, errInvalid
	}
	in := bytes.NewReader(i.all[start:])
	gz, err := gzip.NewReader(in)
	if err != nil {
		return i, err
	}
	gz.Multistream(false)
	var raw bytes.Buffer
	raw.Grow(min(3*len(i.all), 128<<20))
	_, err = io.Copy(&limitedWriter{ctx, &raw, maxTar}, gz)
	if err = errors.Join(err, gz.Close()); err != nil {
		return i, err
	}
	if target == bundle.Mac && in.Len() != 0 {
		return i, errInvalid
	}
	end := len(i.all) - in.Len()
	i.prefix, i.payload, i.suffix, i.raw = i.all[:start], i.all[start:end], i.all[end:], raw.Bytes()
	return i, nil
}

func makePatch(ctx context.Context, base []byte, next image, patch string) error {
	if len(next.payload) == 0 {
		return errInvalid
	}
	h := header{
		Base: sha256.Sum256(base), Output: sha256.Sum256(next.all),
		Prefix: uint32(len(next.prefix)), Payload: uint32(len(next.raw)), Suffix: uint32(len(next.suffix)),
	}
	copy(h.Magic[:], magic)
	return exclusive(patch, func(f *os.File) error {
		out := &limitedWriter{ctx, f, bundle.MaxDownload}
		if err := binary.Write(out, binary.LittleEndian, h); err != nil {
			return err
		}
		z, err := zstd.NewWriter(out, zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(maxWindow), zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
		if err != nil {
			return err
		}
		if _, err = z.Write(next.prefix); err == nil {
			err = encode(ctx, z, base, next.raw)
		}
		if err == nil {
			_, err = z.Write(next.suffix)
		}
		return errors.Join(err, z.Close())
	})
}

func hashBlock(data []byte) uint64 {
	return (binary.LittleEndian.Uint64(data) * 0x9e3779b97f4a7c15) >> (64 - 22)
}

func prefix(a, b []byte) int {
	end := min(len(a), len(b))
	i := 0
	for ; i <= end-8 && binary.LittleEndian.Uint64(a[i:]) == binary.LittleEndian.Uint64(b[i:]); i += 8 {
	}
	for ; i < end && a[i] == b[i]; i++ {
	}
	return i
}

func indexBlocks(ctx context.Context, base []byte, stride int) ([][2]uint32, error) {
	table := make([][2]uint32, 1<<22)
	for i := 0; i <= len(base)-8; i += stride {
		if i%(1<<20) == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		k := hashBlock(base[i:])
		table[k] = [2]uint32{uint32(i), table[k][0]}
	}
	return table, nil
}

func encode(ctx context.Context, w io.Writer, base, next []byte) error {
	// Fixed indexing cost on the build host. Match one aligned block and
	// extend in both directions so insertions need not follow block boundaries.
	table, err := indexBlocks(ctx, base, 8)
	if err != nil {
		return err
	}
	var buf [2 * binary.MaxVarintLen64]byte
	literal := func(data []byte) error {
		if len(data) == 0 {
			return nil
		}
		n := binary.PutUvarint(buf[:], uint64(len(data))<<1)
		if _, err := w.Write(buf[:n]); err != nil {
			return err
		}
		_, err := w.Write(data)
		return err
	}
	// Each match emits at most a literal and a copy. Keep one command
	// for the literal tail even if the two releases differ substantially.
	last, prev, matches := 0, 0, 0
	for i := 0; i <= len(next)-8 && matches < (maxCommands-1)/2; {
		if i%(1<<16) == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		hits := table[hashBlock(next[i:])]
		off, n := 0, 0
		for _, pos := range [...]int{prev + i - last, int(hits[0]), int(hits[1])} {
			if pos <= len(base)-8 && binary.LittleEndian.Uint64(base[pos:]) == binary.LittleEndian.Uint64(next[i:]) {
				if size := prefix(base[pos:], next[i:]); size > n {
					off, n = pos, size
				}
			}
		}
		if n < 16 {
			i++
			continue
		}
		for i > last && off > 0 && base[off-1] == next[i-1] {
			i--
			off--
			n++
		}
		if err := literal(next[last:i]); err != nil {
			return err
		}
		k := binary.PutUvarint(buf[:], uint64(n)<<1|1)
		k += binary.PutVarint(buf[k:], int64(off-prev))
		if _, err := w.Write(buf[:k]); err != nil {
			return err
		}
		matches++
		i += n
		last, prev = i, off+n
	}
	return literal(next[last:])
}
