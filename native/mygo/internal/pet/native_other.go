// SPDX-License-Identifier: GPL-3.0-only
//go:build !darwin || !cgo

package pet

import (
	"context"
	"io/fs"
)

func OpenNative(ctx context.Context, web fs.FS, order PixelOrder) (*Art, error) {
	return Open(ctx, web, order)
}
