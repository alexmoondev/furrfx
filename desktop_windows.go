package main

import (
	"errors"
	"image"
	"unsafe"

	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

var (
	user          = windows.NewLazySystemDLL("user32.dll")
	gdi           = windows.NewLazySystemDLL("gdi32.dll")
	metrics       = user.NewProc("GetSystemMetrics")
	updateLayered = user.NewProc("UpdateLayeredWindow")
)

func reportError(msg string) {
	user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(msg))), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(title))), 16)
}

func run() error {
	user.NewProc("SetProcessDPIAware").Call()
	sw, _, _ := metrics.Call(0)
	sh, _, _ := metrics.Call(1)
	dpi := uintptr(96)
	if get := user.NewProc("GetDpiForSystem"); get.Find() == nil {
		dpi, _, _ = get.Call()
	}
	view := webview.NewWithOptions(webview.WebViewOptions{
		AutoFocus:     true,
		WindowOptions: webview.WindowOptions{Title: title, Width: uint(min(980*dpi/96, sw)), Height: uint(min(730*dpi/96, sh*92/100)), Center: true},
	})
	if view == nil {
		return errors.New("Не удалось открыть интерфейс. Проверьте установку Microsoft Edge WebView2 Runtime.")
	}
	view.SetSize(520, 510, webview.HintMin)
	// Match the native title bar to the Academy palette on Windows 11.
	var dark uint32 = 1
	windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute").Call(uintptr(view.Window()), 20, uintptr(unsafe.Pointer(&dark)), 4)
	l := new(layer)
	l.proc = windows.NewCallback(l.handleMouse)
	p := &player{desktop: l}
	l.pet = &p.pet
	if err := attachTray(&p.panel, uintptr(view.Window()), view.Eval, view.SetTitle); err != nil {
		return err
	}
	stopRenderer, err := startRenderer(p)
	if err != nil {
		return err
	}
	defer stopRenderer()
	url, stop, err := serve(p)
	if err != nil {
		return err
	}
	defer stop()
	view.Navigate(url)
	view.Run()
	return nil
}

type layer struct {
	pet                    *companion
	captured               bool
	proc, target, original uintptr
	mouse                  pointer
	hit                    image.Rectangle
	hwnd, dc, bitmap, old  uintptr
	pos, size              [2]int32
}

func (l *layer) open() (*canvas, error) {
	// SM_X/Y/CX/CYVIRTUALSCREEN includes displays left of the primary.
	for i := range 2 {
		x, _, _ := metrics.Call(uintptr(76 + i))
		w, _, _ := metrics.Call(uintptr(78 + i))
		l.pos[i], l.size[i] = int32(x), int32(w)
	}
	w, h := int(l.size[0]), int(l.size[1])
	if w <= 0 || h <= 0 || w*h > 64000000 {
		return nil, errors.New("Недопустимый размер рабочего стола.")
	}
	// WS_EX_LAYERED | TRANSPARENT | NOACTIVATE | TOOLWINDOW | TOPMOST.
	const flags = 0x80000 | 0x20 | 0x8000000 | 0x80 | 0x8
	l.hwnd, _, _ = user.NewProc("CreateWindowExW").Call(flags, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("STATIC"))), 0, 0x80000000,
		uintptr(l.pos[0]), uintptr(l.pos[1]), uintptr(w), uintptr(h), 0, 0, 0, 0)
	l.dc, _, _ = gdi.NewProc("CreateCompatibleDC").Call(0)
	// BITMAPINFOHEADER: negative height selects top-down rows, 32 bpp.
	header := [10]int32{40, int32(w), -int32(h), 1 | (32 << 16)}
	var bits *byte
	l.bitmap, _, _ = gdi.NewProc("CreateDIBSection").Call(l.dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if l.hwnd == 0 || l.dc == 0 || l.bitmap == 0 || bits == nil {
		l.close()
		return nil, errors.New("Windows не смогла создать прозрачный слой.")
	}
	l.old, _, _ = gdi.NewProc("SelectObject").Call(l.dc, l.bitmap)
	c := &canvas{w: w, h: h, buffer: &image.RGBA{Pix: unsafe.Slice(bits, w*h*4), Stride: w * 4, Rect: image.Rect(0, 0, w, h)}}
	if !l.paint() {
		l.close()
		return nil, errors.New("Windows не смогла отобразить эффект.")
	}
	user.NewProc("ShowWindow").Call(l.hwnd, 4) // SW_SHOWNOACTIVATE
	return c, nil
}

func (l *layer) paint() bool {
	zero := [2]int32{}
	blend := [4]byte{0, 0, 255, 1}
	ok, _, _ := updateLayered.Call(l.hwnd, 0, uintptr(unsafe.Pointer(&l.pos)), uintptr(unsafe.Pointer(&l.size)),
		l.dc, uintptr(unsafe.Pointer(&zero)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	return ok != 0
}

var cursorPos = user.NewProc("GetCursorPos")
var moveHit = user.NewProc("SetWindowPos")
var callProc = user.NewProc("CallWindowProcW")

func (l *layer) cursor() image.Point {
	var pt [2]int32
	cursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return image.Pt(int(pt[0]-l.pos[0]), int(pt[1]-l.pos[1]))
}
func (l *layer) input() pointer {
	// A non-activating window can miss button-up outside the hit area.
	// Poll only while a drag initiated on this character is in progress.
	if l.captured {
		down, _, _ := user.NewProc("GetAsyncKeyState").Call(1)
		if down&0x8000 == 0 {
			l.captured = false
			l.mouse.release = l.cursor()
			l.mouse.released = true
			user.NewProc("ReleaseCapture").Call()
		}
	}
	return l.mouse.sample(l.cursor())
}
func (l *layer) handleMouse(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x21:
		return 3 // WM_MOUSEACTIVATE: MA_NOACTIVATE
	case 0x204, 0x206: // WM_RBUTTONDOWN / WM_RBUTTONDBLCLK
		if !l.captured && l.pet != nil && l.pet.pack != nil && !l.pet.menuOpen {
			l.petMenu(hwnd)
		}
		return 0
	case 0x205, 0x7b: // WM_RBUTTONUP / WM_CONTEXTMENU
		return 0
	case 0x201, 0x203:
		l.captured = true
		l.mouse.press = l.cursor()
		l.mouse.pressed = true
		user.NewProc("SetCapture").Call(hwnd)
		return 0
	case 0x202, 0x215: // release or capture lost
		if !l.captured {
			return 0
		}
		l.captured = false
		l.mouse.release = l.cursor()
		l.mouse.released = true
		if msg == 0x202 {
			user.NewProc("ReleaseCapture").Call()
		}
		return 0
	}
	r, _, _ := callProc.Call(l.original, hwnd, msg, wp, lp)
	return r
}

func (l *layer) newPetMenu() uintptr {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0
	}
	flags := uintptr(0)
	if l.pet.follow {
		flags = 8
	} // MF_CHECKED
	label := windows.StringToUTF16Ptr(l.pet.followLabel())
	ok, _, _ := user.NewProc("AppendMenuW").Call(menu, flags, 1, uintptr(unsafe.Pointer(label)))
	if ok == 0 {
		user.NewProc("DestroyMenu").Call(menu)
		return 0
	}
	return menu
}

func (l *layer) petMenu(hwnd uintptr) {
	menu := l.newPetMenu()
	if menu == 0 {
		return
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	l.pet.menuOpen = true
	pt := l.cursor().Add(image.Pt(int(l.pos[0]), int(l.pos[1])))
	user.NewProc("SetForegroundWindow").Call(hwnd)
	// TPM_RETURNCMD | TPM_NONOTIFY. Dismissal returns zero.
	cmd, _, _ := user.NewProc("TrackPopupMenuEx").Call(menu, 0x180, uintptr(pt.X), uintptr(pt.Y), hwnd, 0)
	l.pet.menuOpen = false
	if cmd == 1 && l.target == hwnd && l.pet.pack != nil {
		l.pet.toggleFollow()
	}
}
func (l *layer) present(c *canvas) {
	l.paint()
	if c.hit == l.hit {
		return
	}
	l.hit = c.hit
	if c.hit.Empty() {
		if l.target != 0 {
			user.NewProc("ShowWindow").Call(l.target, 0)
		}
		l.mouse = pointer{}
		return
	}
	// All visual pixels stay click-through. Only a separate, almost invisible
	// mouse target follows the character. It never activates the application.
	if l.target == 0 {
		l.target, _, _ = user.NewProc("CreateWindowExW").Call(0x80000|0x8000000|0x80|8,
			uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("STATIC"))), 0, 0x80000104, 0, 0, 1, 1, 0, 0, 0, 0)
		if l.target == 0 {
			return
		}
		l.original, _, _ = user.NewProc("SetWindowLongPtrW").Call(l.target, ^uintptr(3), l.proc)
		user.NewProc("SetLayeredWindowAttributes").Call(l.target, 0, 1, 2)
	}
	r := c.hit.Add(image.Pt(int(l.pos[0]), int(l.pos[1])))
	moveHit.Call(l.target, ^uintptr(0), uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), 0x50)
}
func (l *layer) close() {
	if l.target != 0 {
		user.NewProc("DestroyWindow").Call(l.target)
	}
	if l.hwnd != 0 {
		user.NewProc("DestroyWindow").Call(l.hwnd)
	}
	if l.old != 0 {
		gdi.NewProc("SelectObject").Call(l.dc, l.old)
	}
	if l.bitmap != 0 {
		gdi.NewProc("DeleteObject").Call(l.bitmap)
	}
	if l.dc != 0 {
		gdi.NewProc("DeleteDC").Call(l.dc)
	}
	*l = layer{proc: l.proc, pet: l.pet}
}
