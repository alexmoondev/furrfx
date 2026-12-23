package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"
)

type gridSpec struct {
	File        string
	Columns     int
	Rows        int
	FrameWidth  int `yaml:"frame_width"`
	FrameHeight int `yaml:"frame_height"`
	Margin      int
	Spacing     int
}

type sheet struct {
	gridSpec
	src interface {
		SubImage(image.Rectangle) image.Image
	}
}

// Exactly one of count and size is supplied. Include a gutter only between cells.
func axis(length, margin, gap, count, size int) (int, int, error) {
	if margin < 0 || gap < 0 || margin > 8192 || gap > 8192 || count < 0 || size < 0 || count > 8192 || size > 8192 ||
		(count == 0) == (size == 0) {
		return 0, 0, fs.ErrInvalid
	}
	span := length - 2*margin + gap
	if size == 0 {
		size = span/count - gap
	} else {
		count = span / (size + gap)
	}
	if size <= 0 || count <= 0 || span != count*(size+gap) {
		return 0, 0, fs.ErrInvalid
	}
	return count, size, nil
}

func parseSheet(data []byte, g gridSpec) (*sheet, error) {
	if (g.Columns == 0) != (g.Rows == 0) || (g.FrameWidth == 0) != (g.FrameHeight == 0) {
		return nil, errors.New("grid: columns + rows / frame_width + frame_height")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("grid.file: PNG")
	}
	if cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 12_000_000 {
		return nil, tooLarge
	}
	g.Columns, g.FrameWidth, err = axis(cfg.Width, g.Margin, g.Spacing, g.Columns, g.FrameWidth)
	if err != nil {
		return nil, fmt.Errorf("grid: columns / frame_width (%d px)", cfg.Width)
	}
	g.Rows, g.FrameHeight, err = axis(cfg.Height, g.Margin, g.Spacing, g.Rows, g.FrameHeight)
	if err != nil {
		return nil, fmt.Errorf("grid: rows / frame_height (%d px)", cfg.Height)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("grid.file: %w", err)
	}
	src, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil, invalid
	}
	return &sheet{g, src}, nil
}

func (s *sheet) tile(ref string) (image.Image, error) {
	i, err := strconv.Atoi(ref)
	if err != nil || i < 0 || i >= s.Columns*s.Rows || strconv.Itoa(i) != ref {
		return nil, fmt.Errorf("%q (0…%d)", ref, s.Columns*s.Rows-1)
	}
	x := s.Margin + (i%s.Columns)*(s.FrameWidth+s.Spacing)
	y := s.Margin + (i/s.Columns)*(s.FrameHeight+s.Spacing)
	return s.src.SubImage(image.Rect(x, y, x+s.FrameWidth, y+s.FrameHeight)), nil
}

func (p *pack) loadGrid(root fs.FS) error {
	if p.Grid == nil || p.Grid.File == "" {
		return errors.New("conf.yml: grid.file")
	}
	data, err := readBounded(root, p.Grid.File, maxFile)
	if err != nil {
		return fmt.Errorf("grid.file %q: %w", p.Grid.File, err)
	}
	s, err := parseSheet(data, *p.Grid)
	if err != nil {
		return err
	}
	cache := map[string]*image.RGBA{}
	remaining := 64 << 20
	for _, action := range actions {
		refs, ok := p.Assets[action]
		if !ok {
			continue
		}
		if len(refs) == 0 {
			return fmt.Errorf("assets.%s: []", action)
		}
		seq := new(animation)
		for i, ref := range refs {
			f := cache[ref]
			if f == nil {
				tile, err := s.tile(ref)
				if err != nil {
					return fmt.Errorf("assets.%s: %w", action, err)
				}
				if p.Size*p.Size*4 > remaining {
					return tooLarge
				}
				f = thumbnail(tile, p.Size)
				remaining -= len(f.Pix)
				cache[ref] = f
			}
			seq.frames = append(seq.frames, f)
			seq.ends = append(seq.ends, time.Duration(i+1)*time.Duration(p.FrameMS)*time.Millisecond)
		}
		p.poses[action] = seq
	}
	// Keep only the compressed source for a possible full-resolution export.
	p.sheetPNG = data
	return nil
}

// Export the loaded snapshot. The user may already be editing its files on disk.
func (p *pack) pictureFiles() (map[string][]byte, error) {
	if p.AssetsType != "grid" || p.Grid == nil {
		return nil, errors.New("assets_type: grid")
	}
	s, err := parseSheet(p.sheetPNG, *p.Grid)
	if err != nil {
		return nil, err
	}
	out := p.manifest
	out.Grid = nil
	out.AssetsType = "pictures"
	out.Assets = make(map[string]paths)
	files := map[string][]byte{}
	remaining := 32 << 20
	decoded := 64 << 20
	width, height := thumbnailSize(s.FrameWidth, s.FrameHeight, p.Size)
	// Each action gets its own editable files. Repeats within one action share a PNG.
	for _, action := range actions {
		saved := map[string]string{}
		for _, ref := range p.Assets[action] {
			path := saved[ref]
			if path == "" {
				// Separate actions may use the same cell. The pictures loader
				// will cache their exported PNGs as independent frames.
				if p.Size*p.Size*4 > decoded {
					return nil, tooLarge
				}
				decoded -= width * height * 4
				path = "assets/" + action + ".png"
				if len(saved) > 0 {
					path = fmt.Sprintf("assets/%s-%d.png", action, len(saved)+1)
				}
				tile, err := s.tile(ref)
				if err != nil {
					return nil, err
				}
				var b bytes.Buffer
				if err := png.Encode(&b, tile); err != nil {
					return nil, err
				}
				if b.Len() > min(maxFile, remaining) {
					return nil, tooLarge
				}
				remaining -= b.Len()
				files[path] = b.Bytes()
				saved[ref] = path
			}
			out.Assets[action] = append(out.Assets[action], path)
		}
	}
	files["conf.yml"], err = yaml.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(files["conf.yml"]) > 64<<10 {
		return nil, tooLarge
	}
	if p.dialogYAML != nil {
		files["dialogs.yml"] = p.dialogYAML
	}
	return files, nil
}

func (p *pack) exportPictures(dir, id string) (string, error) {
	if !filepath.IsLocal(id) || filepath.Base(id) != id || id == "." {
		return "", fs.ErrInvalid
	}
	files, err := p.pictureFiles()
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	base := id + "-pictures"
	name := base
	for n := 2; ; n++ {
		if err = os.Mkdir(filepath.Join(dir, name), 0755); !errors.Is(err, fs.ErrExist) {
			break
		}
		name = base + "-" + strconv.Itoa(n)
	}
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, name)
	root, err := os.OpenRoot(dest)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err = root.Mkdir("assets", 0755); err != nil {
		return "", err
	}
	// Create the manifest last. Never replace an existing file.
	write := func(path string, data []byte) error {
		f, e := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if e != nil {
			return e
		}
		_, e = f.Write(data)
		return errors.Join(e, f.Close())
	}
	for path, data := range files {
		if path != "conf.yml" {
			if err = write(path, data); err != nil {
				return "", err
			}
		}
	}
	if err = write("conf.yml", files["conf.yml"]); err != nil {
		return "", err
	}
	return name, nil
}
