// Command updatedelta generates and verifies a patch for a desktop release.
package main

import (
	"context"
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
	out := flag.String("out", "", "destination patch (must not exist)")
	flag.Parse()
	if flag.NArg() != 0 || *target == "" || *from == "" || *old == "" || *next == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := delta.Generate(context.Background(), *target, *from, *old, *next, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
