package main

import (
	"image"
	"math"
	"os"
	"testing"
)

func TestFollowMovement(t *testing.T) {
	for _, fps := range []int{15, 30} {
		a := companion{pack: &pack{manifest: manifest{Size: 128, Speed: 70}}, x: 0}
		if a.follow || !a.toggleFollow() {
			t.Fatal("expected opt-in")
		}
		dt := 1 / float64(fps)
		a.chase(1064, 1400, dt)
		first := a.vx
		a.chase(1064, 1400, dt)
		if first <= 0 || a.vx <= first {
			t.Fatal("no acceleration")
		}
		slowed := false
		for range 4 * fps {
			prev := a.vx
			a.chase(1064, 1400, dt)
			if a.vx > 0 && a.vx < prev {
				slowed = true
			}
			if a.vx > 350 || a.vx < 0 || a.x > 1000 {
				t.Fatal("speed or overshoot", fps, a.x, a.vx)
			}
		}
		if !slowed || a.vx != 0 || math.Abs(a.x-1000) > 4 {
			t.Fatal("failed to brake", fps, a.x, a.vx)
		}
		if a.chase(0, 1400, dt) != "walk-left" {
			t.Fatal("wrong direction")
		}
		for range 4 * fps {
			a.chase(-200, 1400, dt)
		}
		if a.x < 0 || a.x > 4 {
			t.Fatal("left boundary")
		}
		for range 5 * fps {
			a.chase(1900, 1400, dt)
		}
		if a.x < 1396 || a.x > 1400 {
			t.Fatal("right boundary")
		}
		a.chase(0, 1400, dt)
		if a.toggleFollow() || a.vx != 0 || a.direction != 0 {
			t.Fatal("failed to stop")
		}
	}
}
func TestFollowInteractions(t *testing.T) {
	for _, id := range demos {
		p, err := openPack(id)
		if err != nil {
			t.Fatal(err)
		}
		var a companion
		c := &canvas{w: 1024, h: 768}
		a.configure(p, "RU", c.w, c.h)
		a.toggleFollow()
		move := func(m pointer) { c.begin(); a.draw(c, m, 1./30) }
		cursor := pointer{pos: image.Pt(1000, 1)}
		move(cursor)
		if a.action != "walk-right" || a.y != float64(a.floor(c.h)) {
			t.Fatal(a.action, a.y)
		}
		start := a.x
		a.menuOpen = true
		move(cursor)
		a.menuOpen = false
		if a.x != start || a.vx != 0 {
			t.Fatal("moved while selecting a menu item")
		}
		pt := image.Pt(int(a.x)+64, int(a.y)+64)
		move(pointer{pressed: true, released: true, press: pt, release: pt})
		move(cursor)
		if a.action != "speaking" || a.x != start {
			t.Fatal("speech interrupted")
		}
		high := pt.Sub(image.Pt(0, 300))
		move(pointer{pressed: true, press: pt, pos: high})
		if a.action != "drag" {
			t.Fatal("failed to drag")
		}
		move(pointer{released: true, release: high})
		if a.action != "fall" {
			t.Fatal("failed to fall")
		}
		for range 32 {
			move(cursor)
		}
		if a.action != "walk-right" || a.x <= start || !a.follow {
			t.Fatal("did not resume")
		}
		a.configure(p, "DE", c.w, c.h)
		if !a.follow || a.followLabel() != "Mauszeiger folgen (lite)" {
			t.Fatal("language change")
		}
		a.configure(nil, "DE", c.w, c.h)
		if a.follow {
			t.Fatal("follow survived deactivation")
		}
	}
}

// Validate a locally edited example without embedding personal edits in releases.
func TestLocalGridConfig(t *testing.T) {
	dir := os.Getenv("FURRFX_TEST_GRID_DIR")
	if dir == "" {
		t.Skip("no local grid selected")
	}
	p, err := loadPack(os.DirFS(dir))
	if err != nil {
		t.Fatal(err)
	}
	if p.AssetsType != "grid" || p.Grid.Rows != 2 || p.Grid.Columns != 5 || p.FrameMS != 170 {
		t.Fatal("unexpected demo configuration")
	}
	demo, err := openPack("wing-grid")
	if err != nil {
		t.Fatal(err)
	}
	compareAnimations(t, demo, p)
}
