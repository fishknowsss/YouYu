// Command updatedelta generates and verifies patches for a desktop release.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/fishknowsss/YouYu/native/mygo/internal/delta"
)

func main() {
	target := flag.String("target", "", "windows-x64 or mac-arm64")
	from := flag.String("from", "", "installed version")
	old := flag.String("old", "", "previous release update asset")
	next := flag.String("new", "", "new release update asset")
	out := flag.String("out", "", "destination legacy patch (must not exist)")
	content := flag.String("content", "", "destination content patch (must not exist)")
	info := flag.String("info", "", "destination content descriptor (must not exist)")
	flag.Parse()
	if flag.NArg() != 0 || *target == "" || *from == "" || *old == "" || *next == "" || (*out == "" && *content == "") || (*content == "") != (*info == "") {
		flag.Usage()
		os.Exit(2)
	}
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx := context.Background()
	if *out != "" {
		if err := delta.Generate(ctx, *target, *from, *old, *next, *out); err != nil {
			fail(err)
		}
	}
	if *content != "" {
		meta, err := delta.GenerateContent(ctx, *target, *from, *old, *next, *content)
		if err != nil {
			fail(err)
		}
		f, err := os.OpenFile(*info, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			fail(err)
		}
		if err = errors.Join(json.NewEncoder(f).Encode(meta), f.Close()); err != nil {
			fail(err)
		}
	}
}
