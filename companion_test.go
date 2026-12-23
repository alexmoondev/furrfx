package main

import (
	"image"
	"os"
	"testing"
	"testing/fstest"
	"time"
)

func TestPackAndInteractions(t *testing.T) {
	p, err := openPack("wing")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.poses) != 7 || len(p.pose("walk-left").frames) != 4 || len(p.lines.Click) != 3 {
		t.Fatal("demo incomplete")
	}
	for _, lang := range languages {
		var a companion
		c := &canvas{w: 800, h: 600}
		a.configure(p, lang, c.w, c.h)
		render := func(m pointer) { c.begin(); a.draw(c, m, .05) }
		render(pointer{})
		if c.hit.Empty() {
			t.Fatal("no click target")
		}
		center := c.hit.Min.Add(c.hit.Size().Div(2))
		click := pointer{pressed: true, released: true, press: center, release: center}
		render(click)
		if a.action != "speaking" || a.bubble == nil {
			t.Fatal("no speech", lang)
		}
		if _, ok := dialogueFont.GlyphAdvance('Я'); !ok {
			t.Fatal("Cyrillic font missing")
		}
		for range len(a.lines.Click) {
			render(click)
		}
		if len(a.story) != 2 {
			t.Fatal("story", lang)
		}
		render(click)
		render(click)
		if len(a.story) != 0 {
			t.Fatal("story did not end")
		}
		above := center.Sub(image.Pt(100, 300))
		render(pointer{pressed: true, press: center, pos: above})
		if a.action != "drag" {
			t.Fatal(a.action)
		}
		render(pointer{released: true, release: above})
		if a.action != "fall" {
			t.Fatal(a.action)
		}
		for range 24 {
			render(pointer{})
		}
		if a.y != float64(a.floor(c.h)) {
			t.Fatal("did not land")
		}
		a.nextLine = 0
		render(pointer{})
		if a.speaking <= 0 {
			t.Fatal("no random line")
		}
	}
}
func TestCustomPack(t *testing.T) {
	data := fstest.MapFS{"conf.yml": {Data: []byte("name: Glow\nassets:\n  nofile: art/glow.gif")}, "art/glow.gif": {Data: sampleGIF(t)}}
	p, e := loadPack(data)
	if e != nil || len(p.pose("idle").frames) != 3 {
		t.Fatal("fallback GIF", e)
	}
	if p.pose("drag").at(time.Millisecond*41) == p.pose("drag").frames[0] {
		t.Fatal("static GIF")
	}
	data["conf.yml"].Data = []byte("name: Glow\nassets:\n  idle: ../bad.png")
	if _, e := loadPack(data); e == nil {
		t.Fatal("invalid path accepted")
	}
	data["conf.yml"].Data = []byte("name: Glow\nassets:\n  idle: C:/file.png")
	if _, e := loadPack(data); e == nil {
		t.Fatal("absolute path accepted")
	}
	if _, err := loadPack(os.DirFS("chibis/wing")); err != nil {
		t.Fatal(err)
	}
}
func TestDirectionsAndTrail(t *testing.T) {
	c := &canvas{w: 800, h: 600}
	gif, err := decode(sampleGIF(t))
	if err != nil {
		t.Fatal(err)
	}
	var s scene
	for _, dir := range []string{"left", "right", "down"} {
		cfg := settings{Mode: "image", Speed: 100, Density: 1, Direction: dir}
		s.configure(cfg, gif, c.w, c.h)
		start := s.objects[0]
		s.draw(c, .1)
		after := s.objects[0]
		if dir == "left" && (start.x >= 0 || after.x <= start.x) || dir == "right" && (start.x < 790 || after.x >= start.x) || dir == "down" && (start.y >= 0 || after.y <= start.y || after.x != start.x) {
			t.Fatal(dir, start, after)
		}
	}
	var tr trail
	tr.reset(settings{Trail: true, TrailColor: "#0055FF", TrailLength: 20})
	tr.draw(c, image.Pt(10, 10))
	tr.draw(c, image.Pt(600, 150))
	if len(tr.points) != 20 {
		t.Fatal("trail")
	}
	for range 20 {
		tr.draw(c, image.Pt(600, 150))
	}
	if len(tr.points) != 0 {
		t.Fatal("stale trail")
	}
}
