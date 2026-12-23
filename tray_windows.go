package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const trayEvent = 0x8000 + 27

type notifyIconData struct {
	size               uint32
	hwnd               uintptr
	id, flags, message uint32
	icon               uintptr
	tip                [128]uint16
	state, mask        uint32
	info               [256]uint16
	version            uint32
	infoTitle          [64]uint16
	infoFlags          uint32
	guid               windows.GUID
	balloon            uintptr
}

func attachTray(u *panel, hwnd uintptr, eval, setTitle func(string)) error {
	lang := "RU"
	u.setLang = func(code string) { lang = code; setTitle(titles[code]) }
	u.quit = func() { user.NewProc("DestroyWindow").Call(hwnd) }
	data := notifyIconData{hwnd: hwnd, id: 1, flags: 7, message: trayEvent}
	data.size = uint32(unsafe.Sizeof(data))
	copy(data.tip[:], windows.StringToUTF16("FurrFX"))
	notify := windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	hidden, ownIcon := false, false
	add := func() bool {
		if data.icon == 0 {
			if png, _ := web.ReadFile("dist/logo.png"); len(png) > 0 {
				data.icon, _, _ = user.NewProc("CreateIconFromResourceEx").Call(uintptr(unsafe.Pointer(&png[0])), uintptr(len(png)), 1, 0x30000, 32, 32, 0)
				ownIcon = data.icon != 0
			}
			if !ownIcon {
				data.icon, _, _ = user.NewProc("LoadIconW").Call(0, 32512)
			}
		}
		ok, _, _ := notify.Call(0, uintptr(unsafe.Pointer(&data)))
		return ok != 0
	}
	remove := func() {
		if hidden {
			notify.Call(2, uintptr(unsafe.Pointer(&data)))
			hidden = false
		}
	}
	u.hide = func() bool {
		if !hidden && !add() {
			return false
		}
		hidden = true
		user.NewProc("ShowWindow").Call(hwnd, 0)
		return true
	}
	restore := func() {
		remove()
		how := uintptr(5) // SW_SHOW preserves maximized windows.
		if iconic, _, _ := user.NewProc("IsIconic").Call(hwnd); iconic != 0 {
			how = 9
		}
		user.NewProc("ShowWindow").Call(hwnd, how)
		user.NewProc("SetForegroundWindow").Call(hwnd)
	}
	taskbar, _, _ := user.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TaskbarCreated"))))
	var err error
	u.dispatch, err = attachQueue(hwnd, func(msg, wp, lp uintptr) bool {
		switch msg {
		case 0x10: // WM_CLOSE, including Alt+F4
			if u.ready {
				restore()
				eval(requestClose)
				return true
			}
		case 2: // WM_DESTROY: let the original procedure end the WebView loop.
			remove()
			if ownIcon {
				user.NewProc("DestroyIcon").Call(data.icon)
			}
		case trayEvent:
			if !hidden || wp != 1 {
				return true
			}
			switch lp {
			case 0x202, 0x203:
				restore()
			case 0x205:
				switch trayMenu(hwnd, trayLabels[lang]) {
				case 1:
					restore()
				case 2:
					u.quit()
				}
			}
			return true
		case taskbar:
			if taskbar != 0 && hidden && !add() {
				restore()
			}
		}
		return false
	})
	return err
}

func trayMenu(hwnd uintptr, labels [2]string) uintptr {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, label := range labels {
		user.NewProc("AppendMenuW").Call(menu, 0, uintptr(i+1), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(label))))
	}
	var pt [2]int32
	cursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	user.NewProc("SetForegroundWindow").Call(hwnd)
	cmd, _, _ := user.NewProc("TrackPopupMenuEx").Call(menu, 0x182, uintptr(pt[0]), uintptr(pt[1]), hwnd, 0)
	user.NewProc("PostMessageW").Call(hwnd, 0, 0, 0)
	return cmd
}
