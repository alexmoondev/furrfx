package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"time"

	scale "golang.org/x/image/draw"
)

type settings struct {
	Mode, Color                 string
	Speed, Density              int
	Eco, Active                 bool
	Direction, Lang, TrailColor string
	Trail, Pet                  bool
	TrailLength                 int
}

func (s settings) valid() bool {
	if s.Direction != "" && s.Direction != "left" && s.Direction != "right" && s.Direction != "down" {
		return false
	}
	if s.Trail {
		if len(s.TrailColor) != 7 || s.TrailColor[0] != '#' || s.TrailLength < 5 || s.TrailLength > 40 {
			return false
		}
		if _, err := strconv.ParseUint(s.TrailColor[1:], 16, 24); err != nil {
			return false
		}
	}
	if len(s.Color) != 7 || s.Color[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(s.Color[1:], 16, 24)
	return err == nil && (s.Mode == "snow" || s.Mode == "rain" || s.Mode == "image") &&
		s.Speed >= 25 && s.Speed <= 200 && s.Density >= 1 && s.Density <= 100
}
func (s settings) fps() int {
	if s.Eco {
		return 15
	}
	return 30
}
func (s settings) count(w, h int) int {
	n := min(360, max(12, int(float64(w*h)/2073600*float64(s.Density)*2.8)))
	switch s.Mode {
	case "rain":
		n = n * 3 / 2
	case "image":
		n = 1 + (s.Density-1)/10
	}
	if s.Eco {
		n = (n + 1) / 2
	}
	return n
}

// RGBA blending is channel independent. Store the buffer and stamps
// in BGRA order to avoid converting every pixel of a full desktop each frame.
type stampPosition struct {
	img  *image.RGBA
	x, y int
}
type canvas struct {
	previous, current []stampPosition
	track             bool
	hit               image.Rectangle
	w, h              int
	buffer            *image.RGBA
	dirty             []image.Rectangle
}

func (c *canvas) begin() {
	clear(c.previous)
	c.previous, c.current = c.current, c.previous[:0]
	if c.buffer == nil {
		c.buffer = image.NewRGBA(image.Rect(0, 0, c.w, c.h))
	}
	for _, r := range c.dirty {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			i := c.buffer.PixOffset(r.Min.X, y)
			clear(c.buffer.Pix[i : i+r.Dx()*4])
		}
	}
	c.dirty = c.dirty[:0]
}
func (c *canvas) stamp(img *image.RGBA, x, y int) {
	pt := image.Pt(x, y)
	r := img.Bounds().Add(pt).Intersect(c.buffer.Rect)
	if r.Empty() {
		return
	}
	draw.Draw(c.buffer, r, img, r.Min.Sub(pt), draw.Over)
	if c.track {
		c.current = append(c.current, stampPosition{img, x, y})
	}
	c.dirty = append(c.dirty, r)
}
func (c *canvas) unchanged() bool { return c.track && slices.Equal(c.previous, c.current) }

type particle struct {
	x, y, speed, phase float64
	kind               int
}
type scene struct {
	settings
	objects []particle
	shapes  [4]*image.RGBA
	sprite  *animation
	elapsed float64
}

func (s *scene) configure(cfg settings, sprite *animation, w, h int) {
	if cfg.Mode != s.Mode || cfg.Direction != s.Direction || cfg.Mode == "image" && (cfg.Active != s.Active || sprite != s.sprite) {
		s.objects = nil
		s.elapsed = 0
	}
	if cfg.Mode != "image" && (cfg.Mode != s.Mode || s.Color != cfg.Color) {
		v, _ := strconv.ParseUint(cfg.Color[1:], 16, 24)
		for i := range s.shapes {
			s.shapes[i] = weather(cfg.Mode, i, color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), uint8(130 + 40*i)})
		}
	}
	s.settings = cfg
	s.sprite = sprite
	n := s.count(w, h)
	if len(s.objects) > n {
		s.objects = s.objects[:n]
	}
	for len(s.objects) < n {
		p := particle{rand.Float64() * float64(w), rand.Float64() * float64(h), .65 + rand.Float64()*.65, rand.Float64() * math.Pi * 2, rand.IntN(4)}
		if s.Mode == "image" {
			p.y = rand.Float64()*float64(max(1, h-112)) + 8
			// Start at the selected edge, staggering the entrances.
			gap := float64(len(s.objects)) * 56
			switch s.Direction {
			case "right":
				p.x = float64(w) - 2 + gap
			case "down":
				p.x = rand.Float64() * float64(max(1, w-96))
				p.y = -float64(sprite.frames[0].Rect.Dy()) + 2 - gap
			default:
				p.x = -float64(sprite.frames[0].Rect.Dx()) + 2 - gap
			}
		}
		s.objects = append(s.objects, p)
	}
}

func (s *scene) draw(c *canvas, dt float64) {
	c.begin()
	delta := dt * float64(s.Speed) / 100
	s.elapsed += delta
	for i := range s.objects {
		p := &s.objects[i]
		d := delta * p.speed
		var img *image.RGBA
		var offsetX, offsetY float64
		switch s.Mode {
		case "snow":
			img = s.shapes[p.kind]
			p.y += d * (40 + float64(p.kind)*12)
			offsetX = 24 * math.Sin(s.elapsed*1.1+p.phase)
		case "rain":
			img = s.shapes[p.kind]
			p.y += d * 540
			p.x -= d * 94
		case "image":
			img = s.sprite.at(time.Duration((s.elapsed + p.phase) * float64(time.Second)))
			switch s.Direction {
			case "down":
				p.y += d * 145
				if p.y > float64(c.h) {
					p.y = -float64(img.Rect.Dy())
					p.x = rand.Float64() * float64(max(1, c.w-img.Rect.Dx()))
				}
			case "right":
				p.x -= d * 145
				if p.x < -float64(img.Rect.Dx()) {
					p.x = float64(c.w)
				}
			default:
				p.x += d * 145
				if p.x > float64(c.w) {
					p.x = -float64(img.Rect.Dx())
				}
			}
			if s.Direction != "down" {
				offsetY = 6 * math.Sin(s.elapsed*7+p.phase)
			}
			c.stamp(img, int(p.x), int(p.y+offsetY))
			continue
		}
		if p.y > float64(c.h) {
			p.y = -float64(img.Rect.Dy())
			p.x = rand.Float64() * float64(c.w)
		}
		if p.x < -float64(img.Rect.Dx()) {
			p.x = float64(c.w)
		}
		if p.x > float64(c.w) {
			p.x = -float64(img.Rect.Dx())
		}
		c.stamp(img, int(p.x+offsetX), int(p.y+offsetY))
	}
}

// Rasterize four reusable sizes at 4x resolution for smooth edges.
func weather(mode string, k int, col color.NRGBA) *image.RGBA {
	w, h := 5+k*5, 5+k*5
	if mode == "rain" {
		h = 12 + k*5
		w = 8
	}
	src := image.NewRGBA(image.Rect(0, 0, w*4, h*4))
	line := func(x, y, u, v, r float64) {
		steps := int(math.Ceil(math.Hypot(u-x, v-y) * 4))
		for i := 0; i <= steps; i++ {
			f := float64(i) / float64(max(1, steps))
			cx, cy := (x+(u-x)*f)*4, (y+(v-y)*f)*4
			for a := int(cx - 4*r); a <= int(cx+4*r); a++ {
				for b := int(cy - 4*r); b <= int(cy+4*r); b++ {
					if math.Hypot(float64(a)+.5-cx, float64(b)+.5-cy) < r*4 {
						src.Set(a, b, col)
					}
				}
			}
		}
	}
	if mode == "rain" {
		line(1.5+float64(h)*.174, 1, 1.5, float64(h)-1, .55+.13*float64(k))
	} else if k == 0 {
		line(2.5, 2.5, 2.5, 2.5, 1.65)
	} else {
		c := float64(w) / 2
		for i := 0; i < 6; i++ {
			a := float64(i)*math.Pi/3 + math.Pi/6
			dx, dy := (c-1)*math.Cos(a), (c-1)*math.Sin(a)
			r := .5 + .11*float64(k)
			line(c, c, c+dx, c+dy, r)
			for _, side := range []float64{-.24, .24} {
				line(c+.5*dx, c+.5*dy, c+.72*dx-side*dy, c+.72*dy+side*dx, r*.86)
			}
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	scale.BiLinear.Scale(out, out.Bounds(), src, src.Bounds(), draw.Src, nil)
	bgra(out)
	return out
}
