package main

import (
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

type measuredLayer struct {
	layer
	frames atomic.Uint32
}

func (l *measuredLayer) present(c *canvas) {
	l.layer.present(c)
	l.frames.Add(1)
}

// Opt-in end-to-end smoke test with its own WebView, timer and native overlay.
// All input is sent directly to the disposable test window.
func TestWindowLifecycle(t *testing.T) {
	if os.Getenv("FURRFX_WEBVIEW_TEST") != "1" {
		t.Skip("requires an interactive WebView2 desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	view := webview.NewWithOptions(webview.WebViewOptions{WindowOptions: webview.WindowOptions{Title: "FurrFX · Test", Width: 720, Height: 560}})
	if view == nil {
		t.Fatal("WebView2")
	}
	h := uintptr(view.Window())
	l := new(measuredLayer)
	l.proc = windows.NewCallback(l.handleMouse)
	p := &player{desktop: l}
	l.pet = &p.pet
	if err := attachTray(&p.panel, h, view.Eval, view.SetTitle); err != nil {
		t.Fatal(err)
	}
	stop, err := startRenderer(p)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	url, shutdown, err := serve(p)
	if err != nil {
		t.Fatal(err)
	}
	defer shutdown()
	// Wait for React to commit the dialog, even if the previous timer tick
	// blocked the panel long enough for the next timer message to queue.
	clickDialog := func(selector string) {
		view.Eval(`(() => {
			const timer = setInterval(() => {
				const button = document.querySelector('[role=alertdialog] ` + selector + `')
				if (button && !button.disabled) { clearInterval(timer); button.click() }
			}, 30)
		})()`)
	}
	motion := make(chan string, 1)
	if err := view.Bind("reportMotion", func(result string) { motion <- result }); err != nil {
		t.Fatal(err)
	}
	view.Navigate(url)
	send := user.NewProc("SendMessageW")
	start := time.Now()
	phase := 0
	var before uint32
	cb := windows.NewCallback(func(hwnd, msg, id, now uintptr) uintptr {
		if time.Since(start) > 10*time.Second {
			t.Errorf("timeout at step %d, frames %d", phase, l.frames.Load())
			p.panel.quit()
			return 0
		}
		visible, _, _ := user.NewProc("IsWindowVisible").Call(h)
		switch phase {
		case 0:
			if !p.panel.ready {
				return 0
			}
			// Exercise CSS in the embedded engine, including a real Radix exit.
			view.Eval(`(async () => {
				const button = document.querySelectorAll('.nav-item')[1]
				const box = button.getBoundingClientRect()
				const animations = el => Promise.all(el.getAnimations().map(a => a.finished))
				await animations(document.querySelector('main'))
				const names = []
				const record = e => {
					if (e.target.matches('.press-wave,main,[role=dialog]')) names.push(e.animationName)
				}
				document.addEventListener('animationstart',record)
				button.dispatchEvent(new PointerEvent('pointerdown',{bubbles:true,isPrimary:true,
					clientX:box.left+10,clientY:box.top+10}))
				button.click()
				await new Promise(requestAnimationFrame)
				await Promise.all([animations(button.querySelector('.press-wave') || button),animations(document.querySelector('main'))])
				document.querySelector('.lang').click()
				await new Promise(requestAnimationFrame)
				const dialog = document.querySelector('[role=dialog]')
				await animations(dialog)
				dialog.querySelector('button').click()
				await new Promise(requestAnimationFrame)
				await animations(dialog)
				document.removeEventListener('animationstart',record)
				const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches
				await reportMotion(reduced && !names.length ? 'reduced' : names.sort().join(','))
				document.querySelector('main .action').click()
			})().catch(err => reportMotion(String(err)))`)
		case 1:
			if l.frames.Load() < 3 {
				return 0
			}
			before = l.frames.Load()
			send.Call(h, 0x231, 0, 0) // WM_ENTERSIZEMOVE
			time.Sleep(260 * time.Millisecond)
			send.Call(h, 0x232, 0, 0)
			if l.frames.Load() < before+2 {
				t.Error("rendering stalled during move")
			}
			send.Call(h, 0x10, 0, 0)
		case 2:
			clickDialog(".action")
		case 3:
			if visible != 0 {
				return 0
			}
			before = l.frames.Load()
		case 4:
			if l.frames.Load() < before+5 {
				return 0
			}
			send.Call(h, trayEvent, 1, 0x202)
		case 5:
			if visible == 0 {
				return 0
			}
			send.Call(h, 0x10, 0, 0)
		case 6:
			clickDialog("button.text-accent")
		}
		if phase < 7 {
			phase++
		}
		return 0
	})
	if id, _, _ := user.NewProc("SetTimer").Call(h, 0x3945, 130, cb); id == 0 {
		t.Fatal("timer failed")
	}
	view.Run()
	if phase != 7 {
		t.Fatalf("window closed prematurely at step %d", phase)
	}
	select {
	case names := <-motion:
		t.Logf("UI motion: %s", names)
		if names != "reduced" && names != "button-ripple,dialog-fade-out,page-fade-in,page-fade-in" {
			t.Errorf("unexpected UI animations: %s", names)
		}
	default:
		t.Error("missing UI motion report")
	}
	t.Logf("rendered %d frames through move, hide and restore", l.frames.Load())
}
