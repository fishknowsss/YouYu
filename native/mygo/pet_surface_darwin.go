//go:build darwin

package main

/*
#cgo LDFLAGS: -framework AppKit -framework QuartzCore -framework CoreGraphics -framework ColorSync -framework IOSurface
#include <stdint.h>
void YYPetMenuCorners(uintptr_t handle);
void YYPetDisplayID(uint32_t display, char *out, int size);
uintptr_t YYPetOpen(int x, int y, int width, int height);
void YYPetClose(uintptr_t handle);
void YYPetShow(uintptr_t handle, int visible);
void YYPetMove(uintptr_t handle, int x, int y, int width, int height);
void YYPetIgnore(uintptr_t handle, int ignore);
double YYPetDoubleClickInterval(void);
int YYPetReduceMotion(void);
int YYPetPresent(uintptr_t handle, const void *rgba, int width, int height, int animated);
*/
import "C"
import (
	"errors"
	"image"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/pet"
)

const surfaceOrder = pet.RGBA

func displayDeviceID(display mygo.Display) string {
	var id [37]C.char
	C.YYPetDisplayID(C.uint32_t(display.ID), &id[0], C.int(len(id)))
	return C.GoString(&id[0])
}

// The panel owns a copy of its last frame. AppKit never retains a Go pointer.
type petSurface struct{ handle uintptr }

func (*petSurface) setDisplay(mygo.Display) {}
func (*petSurface) cancelCapture()          {}

func (s *petSurface) open(b mygo.Rectangle, _ float64) error {
	s.handle = uintptr(C.YYPetOpen(C.int(b.X), C.int(b.Y), C.int(b.Width), C.int(b.Height)))
	if s.handle == 0 {
		return errors.New("无法创建桌宠窗口")
	}
	return nil
}

func (s *petSurface) close() {
	C.YYPetClose(C.uintptr_t(s.handle))
	s.handle = 0
}

func petDoubleClickInterval() time.Duration {
	return time.Duration(float64(C.YYPetDoubleClickInterval()) * float64(time.Second))
}

func (s *petSurface) reducedMotion() bool { return C.YYPetReduceMotion() != 0 }

func panelFlag(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

func (s *petSurface) show(visible bool)  { C.YYPetShow(C.uintptr_t(s.handle), panelFlag(visible)) }
func (s *petSurface) ignore(ignore bool) { C.YYPetIgnore(C.uintptr_t(s.handle), panelFlag(ignore)) }
func (s *petSurface) move(b mygo.Rectangle, _ float64) {
	C.YYPetMove(C.uintptr_t(s.handle), C.int(b.X), C.int(b.Y), C.int(b.Width), C.int(b.Height))
}

func (*petSurface) pointer() mygo.Point { return mygo.Screen.CursorScreenPoint() }
func pointerScale(mygo.Display) float64 { return 1 }
func pointerScreen(p mygo.Point, screens []mygo.Display, _ mygo.Display) mygo.Display {
	for _, display := range screens {
		b := display.Bounds
		if p.X >= b.X && p.X < b.X+b.Width && p.Y >= b.Y && p.Y < b.Y+b.Height {
			return display
		}
	}
	return mygo.Screen.DisplayNearestPoint(p)
}

func (s *petSurface) present(frame *image.RGBA, animated bool) error {
	if C.YYPetPresent(C.uintptr_t(s.handle), unsafe.Pointer(&frame.Pix[0]), C.int(frame.Rect.Dx()), C.int(frame.Rect.Dy()), panelFlag(animated)) == 0 {
		return errors.New("无法更新桌宠画面")
	}
	return nil
}

//export YYPetPointerAt
func YYPetPointerAt(handle C.uintptr_t, x, y C.int) {
	if w := shownPet; w != nil && w.surface.handle == uintptr(handle) {
		// Only AppKit writes here. Coalesce movement without displacing a mouse-up.
		select {
		case <-desktop.petPointer:
		default:
		}
		desktop.petPointer <- petInput{owner: w, op: "pointer", cursor: mygo.Point{X: int(x), Y: int(y)}}
	}
}

//export YYPetInputAt
func YYPetInputAt(handle C.uintptr_t, op *C.char, x, y C.int) {
	if w := shownPet; w != nil && w.surface.handle == uintptr(handle) {
		queuePetInput(petInput{owner: w, op: C.GoString(op), cursor: mygo.Point{X: int(x), Y: int(y)}})
	}
}

//export YYPetInput
func YYPetInput(handle C.uintptr_t, op *C.char) {
	if shownPet != nil && shownPet.surface.handle == uintptr(handle) {
		petEvent(C.GoString(op))
	}
}

func configurePetMenu(menu *mygo.Window, theme string) {
	applyNativeWindowAppearance(menu, theme)
	C.YYPetMenuCorners(C.uintptr_t(menu.NativeHandle()))
}
