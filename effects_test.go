package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"
)

func sampleGIF(t testing.TB) []byte {
	t.Helper()
	palette := color.Palette{color.Transparent, color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	first := image.NewPaletted(image.Rect(0, 0, 4, 4), palette)
	second := image.NewPaletted(image.Rect(2, 0, 4, 4), palette)
	third := image.NewPaletted(image.Rect(0, 0, 2, 4), palette)
	for i, f := range []*image.Paletted{first, second, third} {
		draw.Draw(f, f.Rect, image.NewUniform(palette[min(2, i+1)]), image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{first, second, third}, Delay: []int{4, 8, 12}, Disposal: []byte{gif.DisposalNone, gif.DisposalPrevious, gif.DisposalBackground}})
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGIF(t *testing.T) {
	raw := sampleGIF(t)
	a, err := decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	// Red and blue are swapped in the premultiplied native buffer.
	red, blue := color.RGBA{B: 255, A: 255}, color.RGBA{R: 255, A: 255}
	for _, tc := range []struct {
		ms          int
		left, right color.RGBA
	}{
		{0, red, red}, {39, red, red}, {40, red, blue}, {119, red, blue}, {120, blue, red}, {240, red, red},
	} {
		f := a.at(time.Duration(tc.ms) * time.Millisecond)
		if f.RGBAAt(10, 20) != tc.left || f.RGBAAt(80, 20) != tc.right {
			t.Fatalf("bad composite at %d ms", tc.ms)
		}
	}
	if checkGIF(raw, 20_000_000) != tooLarge {
		t.Fatal("excessive GIF not rejected")
	}
	for i := range raw {
		if _, err := decode(raw[:i]); err == nil {
			t.Fatalf("truncated GIF at %d", i)
		}
	}
}

func TestImages(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	src.SetNRGBA(10, 10, color.NRGBA{B: 200, A: 128})
	for _, kind := range []string{"png", "jpeg"} {
		var buf bytes.Buffer
		var err error
		if kind == "png" {
			err = png.Encode(&buf, src)
		} else {
			err = jpeg.Encode(&buf, src, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		a, err := decode(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		f := a.at(time.Second)
		if f.Bounds() != image.Rect(0, 0, 96, 48) {
			t.Fatal(f.Bounds())
		}
		if kind == "png" && f.RGBAAt(0, 0).A != 0 {
			t.Fatal("alpha lost")
		}
	}
}

func TestLayer(t *testing.T) {
	c := &canvas{w: 160, h: 120}
	var s scene
	a, err := decode(sampleGIF(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"snow", "rain", "image"} {
		cfg := settings{Mode: mode, Color: "#0080ff", Density: 80, Speed: 100}
		s.configure(cfg, a, c.w, c.h)
		n := len(s.objects)
		if s.fps() != 30 {
			t.Fatal("normal rate")
		}
		for range 100 {
			s.draw(c, .1)
		}
		cfg.Eco = true
		s.configure(cfg, a, c.w, c.h)
		if s.fps() != 15 || len(s.objects) != (n+1)/2 {
			t.Fatal("eco profile", mode)
		}
		for range 100 {
			s.draw(c, .1)
		}
		c.begin()
		if !bytes.Equal(c.buffer.Pix, make([]byte, len(c.buffer.Pix))) {
			t.Fatalf("%s left trails", mode)
		}
	}
}

type testDesktop struct{ opens, closes int }

func (d *testDesktop) open() (*canvas, error) { d.opens++; return &canvas{w: 800, h: 600}, nil }
func (d *testDesktop) present(*canvas)        {}
func (d *testDesktop) input() pointer         { return pointer{} }
func (d *testDesktop) close()                 { d.closes++ }

func TestControls(t *testing.T) {
	d := new(testDesktop)
	jobs := make(chan func(), 4)
	p := &player{desktop: d, dispatch: func(fn func()) { jobs <- fn }}
	hidden, exited := false, make(chan struct{})
	attempts := 0
	p.panel = panel{
		dispatch: func(f func()) { f() },
		hide:     func() bool { attempts++; hidden = attempts > 1; return hidden },
		quit:     func() { close(exited) },
	}
	base, closeApp, err := serve(p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeApp()
	u, _ := url.Parse(base)
	post := func(path string, data []byte, status int) {
		t.Helper()
		req, _ := http.NewRequest("POST", base+path, bytes.NewReader(data))
		req.Header.Set("Origin", u.Scheme+"://"+u.Host)
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		msg, _ := io.ReadAll(res.Body)
		if res.StatusCode != status {
			t.Fatalf("%s got %d: %s", path, res.StatusCode, msg)
		}
	}
	cfg := settings{Mode: "image", Speed: 100, Density: 50, Color: "#58a6ff", Active: true}
	send := func(status int) { data, _ := json.Marshal(cfg); post("settings", data, status) }
	post("settings", []byte("{}"), 400)
	send(400)
	post("image", sampleGIF(t), 200)
	post("image", []byte("bad file"), 400)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case job := <-jobs:
				job()
			case <-done:
				return
			}
		}
	}()
	defer close(done)
	send(204)
	cfg.Mode = "rain"
	send(204)
	cfg.Eco = true
	send(204)
	cfg.Mode = "snow"
	send(204)
	cfg.Pet = true
	send(400)
	post("chibi", []byte(`"wing"`), 200)
	send(204)
	cfg.Trail = true
	cfg.TrailLength = 20
	cfg.TrailColor = "#abc123"
	send(204)
	post("window", []byte(`"exit"`), 400)
	post("window", []byte(`"ready"`), 204)
	post("window", []byte(`"hide"`), 503)
	post("window", []byte(`"hide"`), 204)
	if !hidden || d.closes != 0 {
		t.Fatal("hiding the panel stopped the overlay")
	}
	cfg.Active = false
	send(204)
	cfg.Trail = false
	cfg.Pet = false
	send(204)
	if d.opens != 1 || d.closes != 1 {
		t.Fatal(d)
	}
	post("window", []byte(`"quit"`), 204)
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("quit not received")
	}
}

func BenchmarkWeather(b *testing.B) {
	for _, mode := range []string{"snow", "rain"} {
		for _, eco := range []bool{false, true} {
			name := mode
			if eco {
				name += "-eco"
			}
			b.Run(name, func(b *testing.B) {
				c := &canvas{w: 1920, h: 1080}
				var s scene
				s.configure(settings{Mode: mode, Color: "#58a6ff", Density: 50, Speed: 100, Eco: eco}, nil, c.w, c.h)
				dt := 1 / float64(s.fps())
				s.draw(c, dt)
				b.ResetTimer()
				for range b.N {
					s.draw(c, dt)
				}
			})
		}
	}
}
