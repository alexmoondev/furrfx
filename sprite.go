package main

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"time"

	scale "golang.org/x/image/draw"
)

type animation struct {
	frames []*image.RGBA
	ends   []time.Duration
}

func (a *animation) at(t time.Duration) *image.RGBA {
	if len(a.frames) == 1 {
		return a.frames[0]
	}
	t %= a.ends[len(a.ends)-1]
	for i, end := range a.ends {
		if t < end {
			return a.frames[i]
		}
	}
	return a.frames[0]
}

var invalid = errors.New("Не удалось открыть изображение. Выберите PNG, JPEG или GIF.")
var tooLarge = errors.New("Изображение слишком большое. Попробуйте уменьшить размер или число кадров.")

// Limit work before gif.DecodeAll allocates the decoded frames.
func checkGIF(b []byte, pixels int) error {
	if len(b) < 13 {
		return invalid
	}
	skipTable := func(flags byte) int {
		if flags&128 == 0 {
			return 0
		}
		return 3 << (1 + int(flags&7))
	}
	pos := 13 + skipTable(b[10])
	frames := 0
	for pos < len(b) {
		switch b[pos] {
		case 0x3b:
			return nil
		case 0x21:
			pos += 2
		case 0x2c:
			if pos+10 > len(b) {
				return invalid
			}
			frames++
			if frames > 400 || pixels*frames > 48_000_000 {
				return tooLarge
			}
			pos += 11 + skipTable(b[pos+9])
		default:
			return invalid
		}
		for {
			if pos >= len(b) {
				return invalid
			}
			n := int(b[pos])
			pos++
			if n == 0 {
				break
			}
			pos += n
		}
	}
	return invalid
}

func decode(b []byte) (*animation, error) {
	return decodeSize(b, 96, 64<<20)
}

func decodeSize(b []byte, size, budget int) (*animation, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, invalid
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 12_000_000 {
		return nil, tooLarge
	}
	a := new(animation)
	if size*size*4 > budget {
		return nil, tooLarge
	}
	if format != "gif" {
		img, _, e := image.Decode(bytes.NewReader(b))
		if e != nil {
			return nil, invalid
		}
		a.frames = append(a.frames, thumbnail(img, size))
		return a, nil
	}
	if err := checkGIF(b, cfg.Width*cfg.Height); err != nil {
		return nil, err
	}
	g, e := gif.DecodeAll(bytes.NewReader(b))
	if e != nil {
		return nil, invalid
	}
	if len(g.Image)*size*size*4 > budget {
		return nil, tooLarge
	}
	full := image.NewRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	var elapsed time.Duration
	for i, f := range g.Image {
		r := f.Bounds()
		var saved *image.RGBA
		if g.Disposal[i] == gif.DisposalPrevious {
			saved = image.NewRGBA(r)
			draw.Draw(saved, r, full, r.Min, draw.Src)
		}
		draw.Draw(full, r, f, r.Min, draw.Over)
		a.frames = append(a.frames, thumbnail(full, size))
		delay := g.Delay[i]
		if delay < 2 {
			delay = 10
		}
		elapsed += time.Duration(delay) * 10 * time.Millisecond
		a.ends = append(a.ends, elapsed)
		switch g.Disposal[i] {
		case gif.DisposalBackground:
			draw.Draw(full, r, image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			draw.Draw(full, r, saved, r.Min, draw.Src)
		}
	}
	return a, nil
}

func thumbnailSize(w, h, size int) (int, int) {
	ratio := float64(size) / float64(max(w, h))
	return max(1, int(float64(w)*ratio+.5)), max(1, int(float64(h)*ratio+.5))
}
func thumbnail(src image.Image, size int) *image.RGBA {
	w, h := thumbnailSize(src.Bounds().Dx(), src.Bounds().Dy(), size)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	scale.ApproxBiLinear.Scale(out, out.Bounds(), src, src.Bounds(), draw.Src, nil)
	bgra(out)
	return out
}

// Both native backends take little-endian, premultiplied ARGB.
func bgra(img *image.RGBA) {
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
	}
}
