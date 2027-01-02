// SPDX-License-Identifier: GPL-3.0-only
//go:build darwin && cgo

package pet

/*
#cgo LDFLAGS: -framework CoreGraphics -framework ImageIO -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <CoreGraphics/CoreGraphics.h>
#include <ImageIO/ImageIO.h>

static CFDataRef readPetRGBA(const UInt8 *bytes, CFIndex n, size_t width, size_t height) {
    CFDataRef data = CFDataCreate(NULL, bytes, n);
    if (!data) return NULL;
    CGImageSourceRef source = CGImageSourceCreateWithData(data, NULL);
    CFRelease(data);
    if (!source) return NULL;
    CGImageRef image = CGImageSourceCreateImageAtIndex(source, 0, NULL);
    CFRelease(source);
    if (!image) return NULL;
    CFDataRef rgba = NULL;
    if (CGImageGetWidth(image) == width && CGImageGetHeight(image) == height &&
        CGImageGetBitsPerComponent(image) == 8 && CGImageGetBitsPerPixel(image) == 32 &&
        CGImageGetBitmapInfo(image) == kCGImageAlphaLast && CGImageGetBytesPerRow(image) == 4 * width) {
        CGDataProviderRef provider = CGImageGetDataProvider(image);
        if (provider) rgba = CGDataProviderCopyData(provider);
    }
    CGImageRelease(image);
    return rgba;
}
*/
import "C"
import (
	"bytes"
	"context"
	"image"
	"io/fs"
	"unsafe"

	"golang.org/x/image/webp"
)

// OpenNative uses ImageIO where it can preserve the original sheet bytes.
func OpenNative(ctx context.Context, web fs.FS, order PixelOrder) (*Art, error) {
	return openArt(ctx, web, order, decodeNative)
}

// Accept only the lossless WebP layout shipped with the app and unmodified
// RGBA bytes. loadFrames reads these pixels and owns all resulting copies.
func decodeNative(web fs.FS, name string) (*image.NRGBA, func()) {
	data, err := fs.ReadFile(web, name)
	if err != nil || len(data) < 25 || string(data[8:16]) != "WEBPVP8L" {
		return nil, nil
	}
	cfg, err := webp.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > 4<<20 {
		return nil, nil
	}
	rgba := C.readPetRGBA((*C.UInt8)(&data[0]), C.CFIndex(len(data)), C.size_t(cfg.Width), C.size_t(cfg.Height))
	if rgba == 0 {
		return nil, nil
	}
	release := func() { C.CFRelease(C.CFTypeRef(rgba)) }
	n := 4 * cfg.Width * cfg.Height
	ptr := C.CFDataGetBytePtr(rgba)
	if int(C.CFDataGetLength(rgba)) != n || ptr == nil {
		release()
		return nil, nil
	}
	return &image.NRGBA{Pix: unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n), Stride: cfg.Width * 4, Rect: image.Rect(0, 0, cfg.Width, cfg.Height)}, release
}
