package main

import "github.com/ebitengine/purego"

func newStatusIcon() uintptr {
	if png, _ := web.ReadFile("dist/logo.png"); len(png) > 0 {
		loader := bind[func() uintptr](gtk, "gdk_pixbuf_loader_new")()
		defer bind[func(uintptr)](gtk, "g_object_unref")(loader)
		bind[func(uintptr, int32, int32)](gtk, "gdk_pixbuf_loader_set_size")(loader, 32, 32)
		bind[func(uintptr, *byte, uintptr, uintptr) int32](gtk, "gdk_pixbuf_loader_write")(loader, &png[0], uintptr(len(png)), 0)
		if bind[func(uintptr, uintptr) int32](gtk, "gdk_pixbuf_loader_close")(loader, 0) != 0 {
			if pixbuf := bind[func(uintptr) uintptr](gtk, "gdk_pixbuf_loader_get_pixbuf")(loader); pixbuf != 0 {
				return bind[func(uintptr) uintptr](gtk, "gtk_status_icon_new_from_pixbuf")(pixbuf)
			}
		}
	}
	return bind[func(string) uintptr](gtk, "gtk_status_icon_new_from_icon_name")("weather-snow")
}

func attachTray(u *panel, win, view uintptr) func() {
	icon := newStatusIcon()
	embedded := bind[func(uintptr) int32](gtk, "gtk_status_icon_is_embedded")
	visible := bind[func(uintptr, int32)](gtk, "gtk_status_icon_set_visible")
	present := bind[func(uintptr)](gtk, "gtk_window_present")
	hide := bind[func(uintptr)](gtk, "gtk_widget_hide")
	titleBar := bind[func(uintptr, string)](gtk, "gtk_window_set_title")
	eval := bind[func(uintptr, string, uintptr, uintptr, uintptr)](webkit, "webkit_web_view_run_javascript")
	hidden := false
	lang := "RU"
	u.setLang = func(code string) { lang = code; titleBar(win, titles[code]) }
	u.setLang(lang)
	u.quit = func() { destroy(win) }
	restore := func() { hidden = false; present(win) }
	u.hide = func() bool {
		// X11 desktops may have no notification area. Keep the panel reachable.
		if embedded(icon) == 0 {
			return false
		}
		hidden = true
		hide(win)
		return true
	}
	connect(win, "delete-event", purego.NewCallback(func(_, _, _ uintptr) uintptr {
		if !u.ready {
			return 0
		}
		restore()
		eval(view, requestClose, 0, 0, 0)
		return 1
	}), 0, 0, 0)
	open := purego.NewCallback(func(_, _ uintptr) uintptr { restore(); return 0 })
	exit := purego.NewCallback(func(_, _ uintptr) uintptr { u.quit(); return 0 })
	connect(icon, "activate", open, 0, 0, 0)
	connect(icon, "notify::embedded", purego.NewCallback(func(_, _, _ uintptr) uintptr {
		if hidden && embedded(icon) == 0 {
			restore()
		}
		return 0
	}), 0, 0, 0)
	menu := bind[func() uintptr](gtk, "gtk_menu_new")()
	bind[func(uintptr) uintptr](gtk, "g_object_ref_sink")(menu)
	var items [2]uintptr
	for i, cb := range []uintptr{open, exit} {
		item := bind[func(string) uintptr](gtk, "gtk_menu_item_new_with_label")("")
		connect(item, "activate", cb, 0, 0, 0)
		bind[func(uintptr, uintptr)](gtk, "gtk_menu_shell_append")(menu, item)
		items[i] = item
	}
	position, _ := purego.Dlsym(gtk, "gtk_status_icon_position_menu")
	popup := bind[func(uintptr, uintptr, uintptr, uintptr, uintptr, uint32, uint32)](gtk, "gtk_menu_popup")
	setLabel := bind[func(uintptr, string)](gtk, "gtk_menu_item_set_label")
	connect(icon, "popup-menu", purego.NewCallback(func(_ uintptr, button, stamp uint32, _ uintptr) uintptr {
		for i, s := range trayLabels[lang] {
			setLabel(items[i], s)
		}
		show(menu)
		popup(menu, 0, 0, position, icon, button, stamp)
		return 0
	}), 0, 0, 0)
	bind[func(uintptr, string)](gtk, "gtk_status_icon_set_tooltip_text")(icon, "FurrFX")
	visible(icon, 1)
	return func() {
		hidden = false
		visible(icon, 0)
		destroy(menu)
		unref := bind[func(uintptr)](gtk, "g_object_unref")
		unref(menu)
		unref(icon)
	}
}
