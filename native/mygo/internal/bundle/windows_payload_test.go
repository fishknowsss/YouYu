package bundle

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestWindowsInstallerFrame(t *testing.T) {
	gz, err := gzip.NewReader(bytes.NewReader(buildSyntheticBundleArchive(t, Windows, "2.4.10", nil)))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	gz.Close()
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	packed := enc.EncodeAll(raw, nil)
	b := binary.LittleEndian.AppendUint32([]byte(windowsMarker), uint32(len(packed)))
	b = binary.LittleEndian.AppendUint32(b, uint32(len(raw)))
	frame := append(b, packed...)
	image := bytes.Join([][]byte{[]byte("MZ" + windowsMarker), make([]byte, 12), frame, []byte("tail")}, nil)
	result, found, err := WindowsPayload(image)
	if err != nil || !found || !bytes.Equal(result, raw) {
		t.Fatal("frame", err)
	}
	if err = Extract(t.Context(), bytes.NewReader(frame), t.TempDir(), Windows, "2.4.10"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = WindowsPayload(append(image, frame...)); err == nil {
		t.Fatal("duplicate frame")
	}
	for _, mode := range []string{"short", "surplus", "corrupt", "expanded", "forged-length"} {
		data := bytes.Clone(frame)
		switch mode {
		case "short":
			data = data[:len(data)-1]
		case "surplus":
			data = append(data, 'x')
		case "corrupt":
			data[len(data)-1] ^= 1
		case "expanded":
			binary.LittleEndian.PutUint32(data[windowsHeader-4:], uint32(len(raw))+512)
		case "forged-length":
			binary.LittleEndian.PutUint32(data[windowsHeader-8:], 0xffffffff)
		}
		if Extract(t.Context(), bytes.NewReader(data), t.TempDir(), Windows, "2.4.10") == nil {
			t.Fatal("accepted " + mode)
		}
	}
}
