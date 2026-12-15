package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func main() {
	src := flag.String("dir", "", "application directory")
	target := flag.String("target", "", "windows-x64 or mac-arm64")
	version := flag.String("version", "", "expected application version")
	dest := flag.String("out", "", "optional new compressed payload")
	flag.Parse()
	if err := run(*src, *target, *version, *dest); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(dir, target, version, dest string) error {
	if dir == "" || !bundle.ValidVersion(version) {
		return errors.New("missing directory or version")
	}
	if dest == "" {
		p, err := bundle.Inspect(dir, target, version)
		if err == nil {
			fmt.Printf("YouYu %s %s verified, Mihomo SHA256 %s\n", version, target, p.Core)
		}
		return err
	}
	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = errors.Join(bundle.Pack(dir, target, version, file), file.Sync(), file.Close())
	if err != nil {
		_ = os.Remove(dest)
	}
	return err
}
