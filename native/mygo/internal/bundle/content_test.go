package bundle

import (
	"bytes"
	"compress/gzip"
	"io"
	"testing"
)

func TestContentAndFullShareArchiveBoundary(t *testing.T) {
	t.Parallel()
	for _, target := range []string{Windows, Mac} {
		const version = "2.4.10"
		full := buildSyntheticBundleArchive(t, target, version, nil)
		gz, err := gzip.NewReader(bytes.NewReader(full))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(gz)
		if err != nil {
			t.Fatal(err)
		}
		if err = gz.Close(); err != nil {
			t.Fatal(err)
		}
		if err = ExtractTar(t.Context(), bytes.NewReader(raw), t.TempDir(), target, version); err != nil {
			t.Fatal(err)
		}
		raw = append(raw, 'x')
		if ExtractTar(t.Context(), bytes.NewReader(raw), t.TempDir(), target, version) == nil {
			t.Fatal("accepted trailing content in application tar")
		}
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		if _, err = w.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		if Extract(t.Context(), &buf, t.TempDir(), target, version) == nil {
			t.Fatal("accepted trailing content in compressed application tar")
		}
	}
}
