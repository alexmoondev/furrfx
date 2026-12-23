package main

import (
	"image"
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type frameCounter struct {
	testDesktop
	frames chan uint32
}

func (c *frameCounter) present(*canvas) {
	select {
	case c.frames <- windows.GetCurrentThreadId():
	default:
	}
}

func TestRendererWhilePanelBlocked(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := &frameCounter{frames: make(chan uint32, 8)}
	p := &player{desktop: d}
	stop, err := startRenderer(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop()
		if d.closes != 1 || p.timer != nil {
			t.Error("overlay was not stopped")
		}
	}()
	pack, err := openPack("wing")
	if err != nil {
		t.Fatal(err)
	}
	p.dispatch(func() {
		err := p.apply(settings{Mode: "snow", Speed: 100, Density: 40, Color: "#58a6ff", Active: true, Pet: true, Lang: "RU"}, nil, pack)
		if err != nil {
			t.Error(err)
		}
	})
	// No message pump on this thread, as when dragging the settings panel.
	timeout := time.After(3 * time.Second)
	var renderer uint32
	for range 6 {
		select {
		case id := <-d.frames:
			if id == windows.GetCurrentThreadId() || renderer != 0 && id != renderer {
				t.Fatal("wrong render thread")
			}
			renderer = id
		case <-timeout:
			t.Fatal("frames stopped while the panel was busy")
		}
	}
}

func TestNativeTray(t *testing.T) {
	if os.Getenv("FURRFX_NATIVE_TEST") != "1" {
		t.Skip("requires a Windows notification area")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hwnd, _, _ := user.NewProc("CreateWindowExW").Call(0x80, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("STATIC"))), 0, 0x90000000, 0, 0, 1, 1, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal("no test window")
	}
	defer user.NewProc("DestroyWindow").Call(hwnd)
	var u panel
	var script string
	if err := attachTray(&u, hwnd, func(js string) { script = js }, func(string) {}); err != nil {
		t.Fatal(err)
	}
	u.ready = true
	visible := func() bool { v, _, _ := user.NewProc("IsWindowVisible").Call(hwnd); return v != 0 }
	send := user.NewProc("SendMessageW")
	send.Call(hwnd, 0x10, 0, 0)
	if script != requestClose || !visible() {
		t.Fatal("close did not prompt")
	}
	if !u.hide() || visible() {
		t.Fatal("tray hide failed")
	}
	send.Call(hwnd, trayEvent, 1, 0x202)
	if !visible() {
		t.Fatal("tray click did not restore panel")
	}
	if !u.hide() {
		t.Fatal("second hide failed")
	}
	if os.Getenv("FURRFX_MENU_TEST") == "1" {
		// Choose the last entry in our own native tray menu (Quit).
		cancel := windows.NewCallback(func(_, _, _, _ uintptr) uintptr {
			user.NewProc("EndMenu").Call()
			return 0
		})
		if id, _, _ := user.NewProc("SetTimer").Call(hwnd, 1, 1000, cancel); id == 0 {
			t.Fatal("menu timeout unavailable")
		}
		post := user.NewProc("PostMessageW")
		post.Call(hwnd, 0x100, 0x28, 1) // VK_DOWN
		post.Call(hwnd, 0x100, 0x28, 1)
		post.Call(hwnd, 0x100, 0x0d, 1) // VK_RETURN
		send.Call(hwnd, trayEvent, 1, 0x205)
	} else {
		u.quit()
	}
	if exists, _, _ := user.NewProc("IsWindow").Call(hwnd); exists != 0 {
		t.Fatalf("quit kept window alive (visible=%v)", visible())
	}
}

// Exercise the application's own window procedure with synthetic button
// messages. No global pointer movement or clicks in other windows.
func TestNativeTarget(t *testing.T) {
	if os.Getenv("FURRFX_NATIVE_TEST") != "1" {
		t.Skip("requires a Windows desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	l := new(layer)
	l.proc = windows.NewCallback(l.handleMouse)
	c, err := l.open()
	if err != nil {
		t.Fatal(err)
	}
	defer l.close()
	p, err := openPack("wing")
	if err != nil {
		t.Fatal(err)
	}
	var a companion
	a.configure(p, "RU", c.w, c.h)
	l.pet = &a
	c.begin()
	a.draw(c, pointer{}, .01)
	l.present(c)
	if l.target == 0 || l.original == 0 {
		t.Fatal("failed to attach the interactive target")
	}
	center := c.hit.Min.Add(c.hit.Size().Div(2)).Add(image.Pt(int(l.pos[0]), int(l.pos[1])))
	point := uintptr(uint32(center.X)) | uintptr(uint32(center.Y))<<32
	hit, _, _ := user.NewProc("WindowFromPoint").Call(point)
	if hit != l.target {
		t.Fatalf("Windows did not route the character hit to our target: %x vs %x", hit, l.target)
	}
	for _, want := range []bool{false, true, false} {
		if a.follow != want {
			a.toggleFollow()
		}
		menu := l.newPetMenu()
		if menu == 0 {
			t.Fatal("failed to create pet menu")
		}
		flags, _, _ := user.NewProc("GetMenuState").Call(menu, 1, 0)
		var label [80]uint16
		user.NewProc("GetMenuStringW").Call(menu, 1, uintptr(unsafe.Pointer(&label[0])), uintptr(len(label)), 0)
		user.NewProc("DestroyMenu").Call(menu)
		if (flags&8 != 0) != want || windows.UTF16ToString(label[:]) != "Следовать за курсором (lite)" {
			t.Fatalf("incorrect menu state %x, %q", flags, windows.UTF16ToString(label[:]))
		}
	}
	send := user.NewProc("SendMessageW")
	if os.Getenv("FURRFX_MENU_TEST") == "1" {
		// Exercise the real right-click handler and its nested menu loop.
		// Keys go exclusively to the test's own disposable window. The
		// thread timer cancels the menu if the selection is not delivered.
		callback := windows.NewCallback(func(hwnd, msg, id, now uintptr) uintptr {
			user.NewProc("EndMenu").Call()
			return 0
		})
		for _, want := range []bool{true, false} {
			timer, _, _ := user.NewProc("SetTimer").Call(l.target, 1, 700, callback)
			if timer == 0 {
				t.Fatal("menu timeout unavailable")
			}
			post := user.NewProc("PostMessageW")
			post.Call(l.target, 0x100, 0x28, 1) // WM_KEYDOWN, VK_DOWN
			post.Call(l.target, 0x100, 0x0d, 1) // WM_KEYDOWN, VK_RETURN
			send.Call(l.target, 0x204, 2, 0)
			user.NewProc("KillTimer").Call(l.target, timer)
			if a.menuOpen || a.follow != want || l.mouse.pressed || l.mouse.released {
				t.Fatalf("menu toggle: follow=%v want=%v, mouse=%v", a.follow, want, l.mouse)
			}
		}
	}
	send.Call(l.target, 0x201, 1, 0)
	send.Call(l.target, 0x202, 0, 0)
	m := l.input()
	if !m.pressed || !m.released {
		t.Fatal("click not received")
	}
	c.begin()
	a.draw(c, m, .03)
	l.present(c)
	if a.action != "speaking" {
		t.Fatal(a.action)
	}
	c.hit = image.Rectangle{}
	l.present(c)
	hit, _, _ = user.NewProc("WindowFromPoint").Call(point)
	if hit == l.target || hit == l.hwnd {
		t.Fatal("overlay blocked input")
	}
}
