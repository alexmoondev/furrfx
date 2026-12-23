package main

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const runJob = 0x8000 + 26

// Post to a real HWND. Thread-only messages can disappear inside Windows'
// nested modal loops for moving, resizing and popup menus.
func attachQueue(hwnd uintptr, handle func(uintptr, uintptr, uintptr) bool) (func(func()), error) {
	jobs := make(chan func(), 16)
	var previous uintptr
	proc := windows.NewCallback(func(h, msg, wp, lp uintptr) uintptr {
		if msg == runJob {
			select {
			case job := <-jobs:
				job()
			default:
			}
			return 0
		}
		if handle != nil && handle(msg, wp, lp) {
			return 0
		}
		result, _, _ := callProc.Call(previous, h, msg, wp, lp)
		return result
	})
	var err error
	previous, _, err = user.NewProc("SetWindowLongPtrW").Call(hwnd, ^uintptr(3), proc)
	if previous == 0 {
		return nil, fmt.Errorf("FurrFX: SetWindowLongPtrW: %w", err)
	}
	post := user.NewProc("PostMessageW")
	return func(job func()) {
		jobs <- job
		post.Call(hwnd, runJob, 0, 0)
	}, nil
}

type nativeMessage struct {
	window  uintptr
	id      uint32
	wp, lp  uintptr
	time    uint32
	x, y    int32
	private uint32
}

// The effects own their native windows and run independently of WebView2.
func startRenderer(p *player) (func(), error) {
	ready := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		hwnd, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("STATIC"))), 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, 0, 0) // HWND_MESSAGE
		if hwnd == 0 {
			ready <- err
			return
		}
		defer user.NewProc("DestroyWindow").Call(hwnd)
		p.dispatch, err = attachQueue(hwnd, nil)
		ready <- err
		if err != nil {
			return
		}
		defer p.stop()
		get := user.NewProc("GetMessageW")
		translate := user.NewProc("TranslateMessage")
		dispatch := user.NewProc("DispatchMessageW")
		var msg nativeMessage
		for {
			r, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			translate.Call(uintptr(unsafe.Pointer(&msg)))
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	return func() {
		p.dispatch(func() {
			if p.pet.menuOpen {
				user.NewProc("EndMenu").Call()
			}
			user.NewProc("PostQuitMessage").Call(0)
		})
		<-done
	}, nil
}
