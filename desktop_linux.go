package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"runtime"
	"strings"

	"github.com/ebitengine/purego"
)

// Use the system GTK 3 and WebKitGTK libraries without requiring a C toolchain
// on the build host. GTK widgets are only accessed on the main thread.
var (
	gtk, webkit                      uintptr
	quit                             func()
	destroy                          func(uintptr)
	show                             func(uintptr)
	queueArea                        func(uintptr, int32, int32, int32, int32)
	createSurface                    func(*byte, int32, int32, int32, int32) uintptr
	setSource                        func(uintptr, uintptr, float64, float64)
	setOperator                      func(uintptr, int32)
	paint                            func(uintptr)
	release                          func(uintptr)
	connect                          func(uintptr, string, uintptr, uintptr, uintptr, int32) uint64
	drawCallback                     uintptr
	mouseCallback                    uintptr
	toggleCallback, menuDoneCallback uintptr
	devicePosition                   func(uintptr, uintptr, *int32, *int32)
	inputShape                       func(uintptr, uintptr, int32, int32)
	regionRect                       func(*[4]int32) uintptr
	regionFree                       func(uintptr)
)

func bind[T any](lib uintptr, name string) T {
	var fn T
	purego.RegisterLibFunc(&fn, lib, name)
	return fn
}
func reportError(string) {} // The launcher writes diagnostics to stderr.

func run() error {
	if os.Getenv("DISPLAY") == "" || strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland") {
		return errors.New("Для прозрачного слоя нужен сеанс X11. Выберите Xfce (X11) при входе.")
	}
	os.Setenv("GDK_BACKEND", "x11")
	var err error
	gtk, err = purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("Для FurrFX нужен GTK 3: %w", err)
	}
	webkit, err = purego.Dlopen("libwebkit2gtk-4.1.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("Для FurrFX нужен WebKitGTK 4.1: %w", err)
	}
	if bind[func(uintptr, uintptr) int32](gtk, "gtk_init_check")(0, 0) == 0 {
		return errors.New("Не удалось открыть дисплей X11.")
	}
	destroy = bind[func(uintptr)](gtk, "gtk_widget_destroy")
	show = bind[func(uintptr)](gtk, "gtk_widget_show_all")
	quit = bind[func()](gtk, "gtk_main_quit")
	connect = bind[func(uintptr, string, uintptr, uintptr, uintptr, int32) uint64](gtk, "g_signal_connect_data")
	queueArea = bind[func(uintptr, int32, int32, int32, int32)](gtk, "gtk_widget_queue_draw_area")
	createSurface = bind[func(*byte, int32, int32, int32, int32) uintptr](gtk, "cairo_image_surface_create_for_data")
	setSource = bind[func(uintptr, uintptr, float64, float64)](gtk, "cairo_set_source_surface")
	setOperator = bind[func(uintptr, int32)](gtk, "cairo_set_operator")
	paint = bind[func(uintptr)](gtk, "cairo_paint")
	release = bind[func(uintptr)](gtk, "cairo_surface_destroy")
	idle := bind[func(int32, uintptr, uintptr, uintptr) uint32](gtk, "g_idle_add_full")
	jobs := make(chan func(), 8)
	doJob := purego.NewCallback(func(_ uintptr) uintptr { (<-jobs)(); return 0 })
	l := new(layer)
	mouseCallback = purego.NewCallback(l.button)
	devicePosition = bind[func(uintptr, uintptr, *int32, *int32)](gtk, "gdk_device_get_position")
	inputShape = bind[func(uintptr, uintptr, int32, int32)](gtk, "gdk_window_input_shape_combine_region")
	regionRect = bind[func(*[4]int32) uintptr](gtk, "cairo_region_create_rectangle")
	regionFree = bind[func(uintptr)](gtk, "cairo_region_destroy")
	drawCallback = purego.NewCallback(l.draw)
	// Use default event priority so a stream of window events cannot starve frames.
	p := &player{desktop: l, dispatch: func(fn func()) { jobs <- fn; idle(0, doJob, 0, 0) }}
	l.pet = &p.pet
	toggleCallback = purego.NewCallback(l.followToggled)
	menuDoneCallback = purego.NewCallback(l.menuDone)
	defer p.stop()

	win := bind[func(int32) uintptr](gtk, "gtk_window_new")(0)
	bind[func(uintptr, int32, int32)](gtk, "gtk_window_set_default_size")(win, 960, 680)
	bind[func(uintptr, int32)](gtk, "gtk_window_set_position")(win, 1)
	connect(win, "destroy", purego.NewCallback(func(_ uintptr, _ uintptr) uintptr { quit(); return 0 }), 0, 0, 0)
	view := bind[func() uintptr](webkit, "webkit_web_view_new")()
	bind[func(uintptr, uintptr)](gtk, "gtk_container_add")(win, view)
	p.panel.dispatch = p.dispatch
	cleanup := attachTray(&p.panel, win, view)
	defer cleanup()
	url, stop, err := serve(p)
	if err != nil {
		return err
	}
	defer stop()
	bind[func(uintptr, string)](webkit, "webkit_web_view_load_uri")(view, url)
	show(win)
	bind[func()](gtk, "gtk_main")()
	return nil
}

type layer struct {
	pet            *companion
	menu           uintptr
	device, gdkwin uintptr
	mouse          pointer
	hit            image.Rectangle
	win            uintptr
	frame          *canvas
	previous       []image.Rectangle
}

func (l *layer) open() (*canvas, error) {
	screen := bind[func() uintptr](gtk, "gdk_screen_get_default")()
	visual := bind[func(uintptr) uintptr](gtk, "gdk_screen_get_rgba_visual")(screen)
	if visual == 0 || bind[func(uintptr) int32](gtk, "gdk_screen_is_composited")(screen) == 0 {
		return nil, errors.New("Включите композитинг в настройках диспетчера окон Xfce.")
	}
	w := bind[func(uintptr) int32](gtk, "gdk_screen_get_width")(screen)
	h := bind[func(uintptr) int32](gtk, "gdk_screen_get_height")(screen)
	if w <= 0 || h <= 0 || int64(w)*int64(h) > 64000000 {
		return nil, errors.New("Недопустимый размер рабочего стола.")
	}
	l.frame = &canvas{w: int(w), h: int(h)}
	l.win = bind[func(int32) uintptr](gtk, "gtk_window_new")(1) // GTK_WINDOW_POPUP
	bind[func(uintptr, uintptr)](gtk, "gtk_widget_set_visual")(l.win, visual)
	bind[func(uintptr, int32)](gtk, "gtk_widget_set_app_paintable")(l.win, 1)
	bind[func(uintptr, int32)](gtk, "gtk_window_set_accept_focus")(l.win, 0)
	bind[func(uintptr, int32)](gtk, "gtk_window_set_keep_above")(l.win, 1)
	bind[func(uintptr, int32, int32)](gtk, "gtk_window_move")(l.win, 0, 0)
	bind[func(uintptr, int32, int32)](gtk, "gtk_window_set_default_size")(l.win, w, h)
	connect(l.win, "draw", drawCallback, 0, 0, 0)
	display := bind[func() uintptr](gtk, "gdk_display_get_default")()
	seat := bind[func(uintptr) uintptr](gtk, "gdk_display_get_default_seat")(display)
	l.device = bind[func(uintptr) uintptr](gtk, "gdk_seat_get_pointer")(seat)
	bind[func(uintptr, int32)](gtk, "gtk_widget_add_events")(l.win, (1<<8)|(1<<9))
	connect(l.win, "button-press-event", mouseCallback, 1, 0, 0)
	connect(l.win, "button-release-event", mouseCallback, 0, 0, 0)
	bind[func(uintptr)](gtk, "gtk_widget_realize")(l.win)
	gdkWin := bind[func(uintptr) uintptr](gtk, "gtk_widget_get_window")(l.win)
	l.gdkwin = gdkWin
	// Explicitly empty the input region of this top-level X11 window too.
	region := bind[func() uintptr](gtk, "cairo_region_create")()
	bind[func(uintptr, uintptr, int32, int32)](gtk, "gdk_window_input_shape_combine_region")(gdkWin, region, 0, 0)
	bind[func(uintptr)](gtk, "cairo_region_destroy")(region)
	show(l.win)
	return l.frame, nil
}
func (l *layer) draw(_, cr, _ uintptr) uintptr {
	if l.frame == nil || l.frame.buffer == nil {
		return 1
	}
	b := l.frame.buffer
	surface := createSurface(&b.Pix[0], 0, int32(b.Rect.Dx()), int32(b.Rect.Dy()), int32(b.Stride))
	setOperator(cr, 1) // CAIRO_OPERATOR_SOURCE clears old pixels in the damage region.
	setSource(cr, surface, 0, 0)
	paint(cr)
	release(surface)
	runtime.KeepAlive(b)
	return 1
}
func (l *layer) button(_, event, down uintptr) uintptr {
	var button uint32
	bind[func(uintptr, *uint32) int32](gtk, "gdk_event_get_button")(event, &button)
	if button == 3 {
		if down != 0 && l.pet.pack != nil && !l.pet.hold && !l.mouse.pressed && l.menu == 0 {
			l.petMenu(event)
		}
		return 1
	}
	if button != 1 {
		return 0
	}
	var x, y float64
	bind[func(uintptr, *float64, *float64) int32](gtk, "gdk_event_get_root_coords")(event, &x, &y)
	pos := image.Pt(int(x), int(y))
	if down != 0 {
		l.mouse.press = pos
		l.mouse.pressed = true
	} else {
		l.mouse.release = pos
		l.mouse.released = true
	}
	return 1
}

func (l *layer) petMenu(event uintptr) {
	l.pet.menuOpen = true
	l.menu = bind[func() uintptr](gtk, "gtk_menu_new")()
	bind[func(uintptr, uintptr, uintptr)](gtk, "gtk_menu_attach_to_widget")(l.menu, l.win, 0)
	item := bind[func(string) uintptr](gtk, "gtk_check_menu_item_new_with_label")(l.pet.followLabel())
	if l.pet.follow {
		bind[func(uintptr, int32)](gtk, "gtk_check_menu_item_set_active")(item, 1)
	}
	bind[func(uintptr, uintptr)](gtk, "gtk_menu_shell_append")(l.menu, item)
	connect(item, "toggled", toggleCallback, l.menu, 0, 0)
	connect(l.menu, "selection-done", menuDoneCallback, 0, 0, 0)
	show(l.menu)
	bind[func(uintptr, uintptr)](gtk, "gtk_menu_popup_at_pointer")(l.menu, event)
}
func (l *layer) followToggled(_, menu uintptr) uintptr {
	if l.menu == menu && l.pet.menuOpen && l.pet.pack != nil {
		l.pet.toggleFollow()
	}
	return 0
}
func (l *layer) menuDone(menu, _ uintptr) uintptr {
	if menu != 0 && menu == l.menu {
		l.menu = 0
		l.pet.menuOpen = false
		destroy(menu)
	}
	return 0
}
func (l *layer) input() pointer {
	var x, y int32
	devicePosition(l.device, 0, &x, &y)
	return l.mouse.sample(image.Pt(int(x), int(y)))
}
func (l *layer) present(c *canvas) {
	if l.menu != 0 && !l.pet.menuOpen {
		l.menuDone(l.menu, 0)
	}
	if c.hit != l.hit {
		r := c.hit
		l.hit = r
		reg := regionRect(&[4]int32{int32(r.Min.X), int32(r.Min.Y), int32(r.Dx()), int32(r.Dy())})
		inputShape(l.gdkwin, reg, 0, 0)
		regionFree(reg)
		if r.Empty() {
			l.mouse = pointer{}
		}
	}
	// Invalidate both old and new locations, including on effect changes.
	for _, list := range [][]image.Rectangle{l.previous, c.dirty} {
		for _, r := range list {
			queueArea(l.win, int32(r.Min.X), int32(r.Min.Y), int32(r.Dx()), int32(r.Dy()))
		}
	}
	l.previous = append(l.previous[:0], c.dirty...)
}
func (l *layer) close() {
	l.menuDone(l.menu, 0)
	destroy(l.win)
	*l = layer{pet: l.pet}
}
