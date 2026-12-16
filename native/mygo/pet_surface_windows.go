package main

import (
	"errors"
	"image"
	"math"
	"runtime"
	"sync"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

// A single per-pixel-alpha tool window. UpdateLayeredWindow uses
// premultiplied BGRA. Do not mix it with SetLayeredWindowAttributes.
var (
	petGDI        = windows.NewLazySystemDLL("gdi32.dll")
	petRegister   = desktopUser32.NewProc("RegisterClassExW")
	petCreate     = desktopUser32.NewProc("CreateWindowExW")
	petDefProc    = desktopUser32.NewProc("DefWindowProcW")
	petUpdate     = desktopUser32.NewProc("UpdateLayeredWindow")
	petMove       = desktopUser32.NewProc("SetWindowPos")
	petShow       = desktopUser32.NewProc("ShowWindow")
	petDestroy    = desktopUser32.NewProc("DestroyWindow")
	petCapture    = desktopUser32.NewProc("SetCapture")
	petRelease    = desktopUser32.NewProc("ReleaseCapture")
	petPref       = desktopUser32.NewProc("SystemParametersInfoW")
	petNewDC      = petGDI.NewProc("CreateCompatibleDC")
	petBitmap     = petGDI.NewProc("CreateDIBSection")
	petSelect     = petGDI.NewProc("SelectObject")
	petFreeBitmap = petGDI.NewProc("DeleteObject")
	petFreeDC     = petGDI.NewProc("DeleteDC")
	petClass      = sync.OnceValues(registerPetClass)
)

type petClassInfo struct {
	size, style                   uint32
	proc                          uintptr
	classExtra, windowExtra       int32
	instance, icon, cursor, brush uintptr
	menu, name                    *uint16
	smallIcon                     uintptr
}
type bitmapHeader struct {
	size                                      uint32
	width, height                             int32
	planes, bits                              uint16
	compression, bytes, x, y, used, important uint32
}
type petPoint struct{ X, Y int32 }

func registerPetClass() (*petClassInfo, error) {
	name, _ := windows.UTF16PtrFromString("YouYu.Companion")
	module, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	hand, _, _ := desktopUser32.NewProc("LoadCursorW").Call(0, 32649)                                                      // IDC_HAND
	class := &petClassInfo{style: 8, proc: windows.NewCallback(petWindowProc), instance: module, cursor: hand, name: name} // CS_DBLCLKS
	class.size = uint32(unsafe.Sizeof(*class))
	if atom, _, err := petRegister.Call(uintptr(unsafe.Pointer(class))); atom == 0 {
		return nil, err
	}
	return class, nil
}

type petSurface struct {
	handle       uintptr
	dc, bmp, old uintptr
	pixels       []byte
	size         petPoint
	pressed      bool
}

func (s *petSurface) open(bounds mygo.Rectangle, dpi float64) error {
	class, err := petClass()
	if err != nil {
		return err
	}
	title, _ := windows.UTF16PtrFromString("YouYu 桌宠")
	px := func(x int) uintptr { return uintptr(int(math.Round(float64(x) * dpi))) }
	// WS_EX_LAYERED | WS_EX_TOOLWINDOW | WS_EX_TOPMOST, WS_POPUP
	s.handle, _, err = petCreate.Call(0x80088, uintptr(unsafe.Pointer(class.name)), uintptr(unsafe.Pointer(title)), 0x80000000, px(bounds.X), px(bounds.Y), px(bounds.Width), px(bounds.Height), 0, 0, class.instance, 0)
	if s.handle == 0 {
		return err
	}
	s.dc, _, err = petNewDC.Call(0)
	if s.dc == 0 {
		s.close()
		return err
	}
	return nil
}

func (s *petSurface) freeImage() {
	if s.bmp != 0 {
		s.pixels = nil
		petSelect.Call(s.dc, s.old)
		petFreeBitmap.Call(s.bmp)
		s.bmp, s.old = 0, 0
	}
}

func (s *petSurface) close() {
	if s.handle != 0 {
		petDestroy.Call(s.handle)
	}
	s.freeImage()
	if s.dc != 0 {
		petFreeDC.Call(s.dc)
	}
	*s = petSurface{}
}

func (s *petSurface) reducedMotion() bool {
	var enabled int32
	ok, _, _ := petPref.Call(0x1042, 0, uintptr(unsafe.Pointer(&enabled)), 0) // SPI_GETCLIENTAREAANIMATION
	return ok != 0 && enabled == 0
}

func (s *petSurface) show(visible bool) {
	var mode uintptr
	if visible {
		mode = 4
		petMove.Call(s.handle, ^uintptr(0), 0, 0, 0, 0, 0x13)
	} // SW_SHOWNOACTIVATE
	petShow.Call(s.handle, mode)
}

// Layered windows pass transparent pixels to the window below automatically.
func (s *petSurface) ignore(bool) {}

func (s *petSurface) move(bounds mygo.Rectangle, dpi float64) {
	x := int(math.Round(float64(bounds.X) * dpi))
	y := int(math.Round(float64(bounds.Y) * dpi))
	// Size comes from the bitmap, including when the monitor changes.
	petMove.Call(s.handle, 0, uintptr(x), uintptr(y), 0, 0, 0x15)
}

func (s *petSurface) allocate(size petPoint) error {
	s.freeImage()
	header := bitmapHeader{size: 40, width: size.X, height: -size.Y, planes: 1, bits: 32}
	var mem unsafe.Pointer
	bitmap, _, err := petBitmap.Call(s.dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&mem)), 0, 0)
	if bitmap == 0 {
		return err
	}
	old, _, _ := petSelect.Call(s.dc, bitmap)
	if old == 0 || old == ^uintptr(0) {
		petFreeBitmap.Call(bitmap)
		return errors.New("无法创建桌宠画布")
	}
	s.size, s.old, s.bmp = size, old, bitmap
	s.pixels = unsafe.Slice((*byte)(mem), int(size.X*size.Y*4))
	return nil
}

func (s *petSurface) present(frame *image.RGBA) error {
	size := petPoint{int32(frame.Rect.Dx()), int32(frame.Rect.Dy())}
	if s.bmp == 0 || size != s.size {
		if err := s.allocate(size); err != nil {
			return err
		}
	}
	dst, src := s.pixels, frame.Pix
	for i := 0; i < len(dst); i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], src[i+3]
	}
	origin := petPoint{}
	blend := uint32(0x01ff0000) // AC_SRC_OVER, 255, AC_SRC_ALPHA
	ok, _, err := petUpdate.Call(s.handle, 0, 0, uintptr(unsafe.Pointer(&size)), s.dc, uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	runtime.KeepAlive(s)
	if ok == 0 {
		return err
	}
	return nil
}

func petWindowProc(hwnd uintptr, msg uint32, key, info uintptr) uintptr {
	if w := shownPet; w != nil && w.surface.handle == hwnd {
		s := &w.surface
		switch msg {
		case 0x14:
			return 1 // WM_ERASEBKGND
		case 0x201: // WM_LBUTTONDOWN
			s.pressed = true
			petCapture.Call(hwnd)
			petEvent("startDrag")
			return 0
		case 0x202:
			if s.pressed {
				s.pressed = false
				petRelease.Call()
				petEvent("stopDrag")
			}
			return 0
		case 0x203: // WM_LBUTTONDBLCLK
			petEvent("showMain")
			return 0
		case 0x215, 0x1f: // capture changed or cancelled
			if s.pressed {
				s.pressed = false
				if msg == 0x1f {
					petRelease.Call()
				}
				petEvent("cancel")
			}
		case 0x7b: // WM_CONTEXTMENU
			petEvent("petMenu")
			return 0
		case 0x100:
			if info&(1<<30) == 0 {
				switch key {
				case 9:
					petEvent("focus")
				case 13, 32:
					petEvent("focus")
					petEvent("wave")
				case 27:
					petEvent("cancel")
					petEvent("blur")
				default:
					return defaultPetProc(hwnd, msg, key, info)
				}
			}
			return 0
		case 8:
			petEvent("blur")
		case 0x10:
			petEvent("hide")
			return 0
		case 0x2e0, 0x1a:
			petEvent("display") // DPI or system preferences
		}
	}
	return defaultPetProc(hwnd, msg, key, info)
}

func defaultPetProc(hwnd uintptr, msg uint32, key, info uintptr) uintptr {
	result, _, _ := petDefProc.Call(hwnd, uintptr(msg), key, info)
	return result
}
