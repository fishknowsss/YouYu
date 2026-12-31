package main

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func usageExecutable(name string) string {
	if !strings.EqualFold(filepath.Ext(name), ".exe") {
		return ""
	}
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, e := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+name, registry.QUERY_VALUE)
		if e != nil {
			continue
		}
		v, _, e := k.GetStringValue("")
		k.Close()
		v = strings.Trim(v, "\"")
		if e == nil && filepath.IsAbs(v) && strings.EqualFold(filepath.Base(v), name) {
			return v
		}
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(snapshot)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for e := windows.Process32First(snapshot, &p); e == nil; e = windows.Process32Next(snapshot, &p) {
		if !strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), name) {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.ProcessID)
		if err != nil {
			continue
		}
		var path [1024]uint16
		size := uint32(len(path))
		err = windows.QueryFullProcessImageName(h, 0, &path[0], &size)
		windows.CloseHandle(h)
		if err == nil {
			return windows.UTF16ToString(path[:size])
		}
	}
	return ""
}

func platformUsageIcon(name string) []byte {
	path := usageExecutable(name)
	if len(path) < 3 || path[1] != ':' || !strings.EqualFold(filepath.Base(path), name) {
		return nil
	}
	drive, e := windows.UTF16PtrFromString(path[:3])
	if e != nil || windows.GetDriveType(drive) != windows.DRIVE_FIXED {
		return nil
	}
	p, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return nil
	}
	var ico uintptr
	n, _, _ := desktopShell32.NewProc("ExtractIconExW").Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&ico)), 0, 1)
	if n != 1 || ico == 0 {
		return nil
	}
	defer desktopUser32.NewProc("DestroyIcon").Call(ico)
	dc, _, _ := petNewDC.Call(0)
	if dc == 0 {
		return nil
	}
	defer petFreeDC.Call(dc)
	const side = 32
	header := bitmapHeader{size: 40, width: side, height: -side, planes: 1, bits: 32}
	var bits *byte
	bitmap, _, _ := petBitmap.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 {
		return nil
	}
	defer petFreeBitmap.Call(bitmap)
	old, _, _ := petSelect.Call(dc, bitmap)
	if old == 0 || old == ^uintptr(0) {
		return nil
	}
	defer petSelect.Call(dc, old)
	if bits == nil {
		return nil
	}
	clear(unsafe.Slice(bits, side*side*4))
	ok, _, _ := desktopUser32.NewProc("DrawIconEx").Call(dc, 0, 0, ico, side, side, 0, 0, 3)
	if ok == 0 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	copy(img.Pix, unsafe.Slice(bits, len(img.Pix)))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}
