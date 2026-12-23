package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The platform backend sends button events only from the pet's hit area.
// A short click between two renders retains both edges.
type pointer struct {
	pos, press, release image.Point
	pressed, released   bool
}

func (m *pointer) sample(pos image.Point) pointer {
	m.pos = pos
	result := *m
	m.pressed = false
	m.released = false
	return result
}

type trail struct {
	dots   []*image.RGBA
	points []image.Point
	last   image.Point
	ready  bool
}

func (t *trail) reset(cfg settings) {
	*t = trail{}
	if !cfg.Trail {
		return
	}
	v, _ := strconv.ParseUint(cfg.TrailColor[1:], 16, 24)
	n := cfg.TrailLength
	if cfg.Eco {
		n = (n + 1) / 2
	}
	for i := range n {
		ratio := float64(i+1) / float64(n)
		radius := 1 + ratio*5
		sz := int(math.Ceil(radius)) * 2
		f := image.NewRGBA(image.Rect(0, 0, sz, sz))
		for y := range sz {
			for x := range sz {
				d := math.Hypot(float64(x-sz/2)+.5, float64(y-sz/2)+.5)
				alpha := max(0., min(1., radius+.5-d)) * ratio * 230
				f.Set(x, y, color.NRGBA{uint8(v), uint8(v >> 8), uint8(v >> 16), uint8(alpha)})
			}
		}
		t.dots = append(t.dots, f)
	}
}
func (t *trail) draw(c *canvas, pos image.Point) {
	n := len(t.dots)
	if !t.ready {
		t.last = pos
		t.ready = true
	}
	delta := pos.Sub(t.last)
	steps := min(n, int(math.Ceil(math.Hypot(float64(delta.X), float64(delta.Y))/7)))
	if steps == 0 && len(t.points) > 0 {
		t.points = t.points[1:]
	}
	if steps > 0 {
		if len(t.points)+steps > n {
			t.points = t.points[len(t.points)+steps-n:]
		}
		for i := range steps {
			t.points = append(t.points, t.last.Add(delta.Mul(i).Div(steps)))
		}
	}
	t.last = pos
	for i, p := range t.points {
		index := i
		if steps > 0 {
			index += n - len(t.points)
		}
		f := t.dots[index]
		c.stamp(f, p.X-f.Rect.Dx()/2, p.Y-f.Rect.Dy()/2)
	}
}

type companion struct {
	*pack
	follow, menuOpen                    bool
	vx                                  float64
	lang                                string
	lines                               dialogue
	x, y, vy                            float64
	hold, drag                          bool
	grab, origin                        image.Point
	nextMove, nextLine, speaking, clock float64
	direction                           int
	action                              string
	clicks                              int
	story                               []string
	bubble                              *image.RGBA
}

// This preference belongs to the current desktop character, never to its YAML.
func (a *companion) toggleFollow() bool {
	a.follow = !a.follow
	a.vx = 0
	a.direction = 0
	a.nextMove = 2
	return a.follow
}

func (a *companion) followLabel() string {
	switch a.lang {
	case "EU":
		return "Follow cursor (lite)"
	case "PL":
		return "Podążaj za kursorem (lite)"
	case "ES":
		return "Seguir el cursor (lite)"
	case "DE":
		return "Mauszeiger folgen (lite)"
	default:
		return "Следовать за курсором (lite)"
	}
}

// Chase only the horizontal projection of the cursor onto the ground.
// The braking speed for distance d is sqrt(2*a*d). Use pixels per second
// throughout so the 15 and 30 fps modes follow the same trajectory.
func (a *companion) chase(cursorX int, right, dt float64) string {
	target := min(right, max(0., float64(cursorX)-float64(a.Size)/2))
	delta := target - a.x
	distance := math.Abs(delta)
	if distance <= 4 {
		a.vx = 0
		return "idle"
	}
	limit := min(900., 5*float64(a.Speed))
	accel := limit * 2
	desired := math.Copysign(min(limit, math.Sqrt(2*accel*distance)), delta)
	next := a.vx + max(-accel*dt, min(accel*dt, desired-a.vx))
	step := (a.vx + next) * .5 * dt
	a.vx = next
	if step*delta > 0 && math.Abs(step) >= distance {
		a.x = target
		a.vx = 0
		return "idle"
	}
	a.x = min(right, max(0., a.x+step))
	if a.x == 0 || a.x == right {
		a.vx = 0
	}
	if step < 0 {
		return "walk-left"
	}
	if step > 0 {
		return "walk-right"
	}
	return "idle"
}

func (a *companion) configure(p *pack, lang string, w, h int) {
	if a.pack != p {
		*a = companion{pack: p}
		if p == nil {
			return
		}
		a.x = float64(max(0, (w-p.Size)*2/3))
		a.y = float64(a.floor(h))
		a.nextMove = 3
		a.schedule()
	} else if p == nil || a.lang == lang {
		return
	}
	a.lang = lang
	a.lines = p.lines.dialogue
	if lines, ok := p.lines.Locales[lang]; ok {
		a.lines = lines
	}
	a.bubble = nil
	a.story = nil
	a.clicks = 0
	a.speaking = 0
}
func (a *companion) floor(h int) int { return max(0, h-a.Size-54) }
func (a *companion) schedule() {
	r := a.pack.lines.Interval
	a.nextLine = float64(r[0]) + rand.Float64()*float64(r[1]-r[0])
}
func (a *companion) say(text string) {
	a.schedule()
	if strings.TrimSpace(text) == "" {
		return
	}
	a.speaking = float64(a.pack.lines.Duration)
	a.bubble = speech(text)
}
func (a *companion) click() {
	if len(a.story) == 0 {
		n := len(a.lines.Click) + len(a.lines.Stories)
		if n == 0 {
			return
		}
		index := a.clicks % n
		a.clicks++
		if index < len(a.lines.Click) {
			a.say(a.lines.Click[index])
			return
		}
		a.story = a.lines.Stories[index-len(a.lines.Click)]
	}
	if len(a.story) > 0 {
		a.say(a.story[0])
		a.story = a.story[1:]
	}
}
func (a *companion) draw(c *canvas, m pointer, dt float64) {
	ground := float64(a.floor(c.h))
	right := float64(max(0, c.w-a.Size))
	a.nextLine -= dt
	a.speaking -= dt
	if m.pressed {
		a.hold = true
		a.drag = false
		a.origin = m.press
		a.grab = m.press.Sub(image.Pt(int(a.x), int(a.y)))
	}
	if a.hold {
		pos := m.pos
		if m.released {
			pos = m.release
		}
		delta := pos.Sub(a.origin)
		if delta.X*delta.X+delta.Y*delta.Y > 16 {
			a.drag = true
		}
		if a.drag {
			target := pos.Sub(a.grab)
			a.x = min(right, max(0., float64(target.X)))
			a.y = min(ground, max(0., float64(target.Y)))
			a.speaking = 0
			a.vy = 0
		}
		if m.released {
			a.hold = false
			if !a.drag {
				a.click()
			}
			a.drag = false
			a.direction = 0
			a.nextMove = 2
		}
	}
	if !a.hold && !a.menuOpen && a.y >= ground && a.nextLine <= 0 && a.speaking <= 0 && len(a.story) == 0 {
		a.schedule()
		if len(a.lines.Random) > 0 {
			a.say(a.lines.Random[rand.IntN(len(a.lines.Random))])
		}
	}
	action := "idle"
	if a.hold || a.menuOpen || a.y < ground || a.speaking > 0 {
		a.vx = 0
	}
	switch {
	case a.drag:
		action = "drag"
	case a.y < ground && !a.hold:
		a.vy += 1250 * dt
		a.y = min(ground, a.y+a.vy*dt)
		action = "fall"
	case a.speaking > 0:
		action = "speaking"
	case a.hold || a.menuOpen:
		// Wait for the user to finish interacting.
	case a.follow:
		action = a.chase(m.pos.X, right, dt)
	default:
		a.nextMove -= dt
		if a.nextMove <= 0 {
			if a.direction != 0 {
				a.direction = 0
				a.nextMove = 2 + rand.Float64()*4
			} else {
				a.direction = 1
				if a.x >= right-1 || a.x > 0 && rand.IntN(2) == 0 {
					a.direction = -1
				}
				a.nextMove = 2 + rand.Float64()*5
			}
		}
		if a.direction != 0 {
			a.x = min(right, max(0., a.x+float64(a.direction*a.Speed)*dt))
			action = "walk-right"
			if a.direction < 0 {
				action = "walk-left"
			}
			if a.x == 0 || a.x == right {
				a.nextMove = 0
			}
		}
	}
	if action != a.action {
		a.action = action
		a.clock = 0
	}
	f := a.pose(action).at(time.Duration(a.clock * float64(time.Second)))
	// Speed up the stride without speeding up speech, gravity or idle poses.
	a.clock += dt * min(2.5, max(1., math.Abs(a.vx)/float64(a.Speed)))
	x, y := int(a.x)+(a.Size-f.Rect.Dx())/2, int(a.y)+a.Size-f.Rect.Dy()
	c.stamp(f, x, y)
	c.hit = image.Rect(x, y, x+f.Rect.Dx(), y+f.Rect.Dy()).Inset(min(f.Rect.Dx(), f.Rect.Dy()) / 8)
	if action == "speaking" && a.bubble != nil {
		b := a.bubble
		bx := max(0, min(c.w-b.Rect.Dx(), int(a.x)+a.Size/2-b.Rect.Dx()/2))
		c.stamp(b, bx, max(0, y-b.Rect.Dy()-5))
	}
}

var dialogueFont font.Face

func speech(text string) *image.RGBA {
	if dialogueFont == nil {
		dialogueFont = basicfont.Face7x13
		data, _ := web.ReadFile("dist/Nunito.ttf")
		if tt, e := opentype.Parse(data); e == nil {
			if f, e := opentype.NewFace(tt, &opentype.FaceOptions{Size: 17, DPI: 72, Hinting: font.HintingFull}); e == nil {
				dialogueFont = f
			}
		}
	}
	measure := func(s string) int { return font.MeasureString(dialogueFont, s).Ceil() }
	lines := []string{""}
	for _, word := range strings.Fields(text) {
		i := len(lines) - 1
		if lines[i] != "" {
			if measure(lines[i]+" "+word) > 260 {
				lines = append(lines, "")
				i++
			} else {
				lines[i] += " "
			}
		}
		for _, r := range word {
			if measure(lines[i]+string(r)) > 260 {
				lines = append(lines, "")
				i++
			}
			lines[i] += string(r)
			if len(lines) > 5 {
				break
			}
		}
		if len(lines) > 5 {
			lines = lines[:5]
			lines[4] += "…"
			break
		}
	}
	width := 0
	for _, s := range lines {
		width = max(width, measure(s))
	}
	img := image.NewRGBA(image.Rect(0, 0, width+30, 22*len(lines)+20))
	for i, col := range []color.RGBA{{14, 8, 11, 255}, {255, 236, 236, 255}} {
		r := img.Rect.Inset(i * 2)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			dy := float64(max(0, 10-min(y-r.Min.Y, r.Max.Y-1-y)))
			dx := 10 - int(math.Sqrt(100-dy*dy))
			draw.Draw(img, image.Rect(r.Min.X+dx, y, r.Max.X-dx, y+1), image.NewUniform(col), image.Point{}, draw.Src)
		}
	}
	d := font.Drawer{Dst: img, Src: image.NewUniform(color.RGBA{42, 26, 34, 255}), Face: dialogueFont}
	for i, line := range lines {
		d.Dot = fixed.P(15, 26+22*i)
		d.DrawString(line)
	}
	bgra(img)
	return img
}
