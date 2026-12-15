package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"
)

func TestCorrespondingSource(t *testing.T) {
	src := fstest.MapFS{"go.mod": {Data: []byte("module example")}, "adapter/parser.go": {Data: []byte("patch")}}
	var a, b bytes.Buffer
	if err := archive(src, &a); err != nil {
		t.Fatal(err)
	}
	src["go.mod"].ModTime = time.Now()
	if err := archive(src, &b); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("host metadata changed source archive")
	}
	gz, err := gzip.NewReader(&a)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for _, name := range []string{"adapter/parser.go", "go.mod"} {
		h, err := tr.Next()
		if err != nil || h.Name != "mihomo/"+name {
			t.Fatal(h, err)
		}
		data, err := io.ReadAll(tr)
		if err != nil || !bytes.Equal(data, src[name].Data) {
			t.Fatal("changed source", name, err)
		}
	}
	if _, err = tr.Next(); err != io.EOF {
		t.Fatal("unexpected source contents")
	}
	src["link"] = &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("../unrelated")}
	if archive(src, io.Discard) == nil {
		t.Fatal("archived external link")
	}
}
