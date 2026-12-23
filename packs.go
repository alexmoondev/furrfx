package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

//go:embed chibis/wing chibis/wing-grid
var bundled embed.FS
var demos = []string{"wing", "wing-grid"}

var actions = []string{"nofile", "idle", "walk-left", "walk-right", "speaking", "drag", "fall"}

type paths []string

func (p *paths) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*p = paths{n.Value}
		return nil
	}
	return n.Decode((*[]string)(p))
}

type manifest struct {
	Name        string
	Author      string
	Description string
	Size        int
	Speed       int
	FrameMS     int       `yaml:"frame_ms"`
	AssetsType  string    `yaml:"assets_type"`
	Grid        *gridSpec `yaml:"grid,omitempty"`
	Assets      map[string]paths
}
type dialogue struct {
	Click   []string
	Random  []string
	Stories [][]string
}
type script struct {
	dialogue `yaml:",inline"`
	Interval [2]int
	Duration int
	Locales  map[string]dialogue
}
type pack struct {
	manifest
	lines                script
	poses                map[string]*animation
	sheetPNG, dialogYAML []byte
}

func readBounded(root fs.FS, path string, limit int64) ([]byte, error) {
	if !fs.ValidPath(path) || strings.ContainsAny(path, "\\:") {
		return nil, fs.ErrInvalid
	}
	stat, err := fs.Stat(root, path)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > limit {
		return nil, tooLarge
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, tooLarge
	}
	return data, err
}

func readYAML(root fs.FS, name string, out any) error {
	data, err := readBounded(root, name, 64<<10)
	if err != nil {
		return err
	}
	return decodeYAML(data, out)
}
func decodeYAML(data []byte, out any) error {
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if err := d.Decode(out); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fs.ErrInvalid
	}
	return nil
}

func loadPack(root fs.FS) (*pack, error) {
	p := &pack{manifest: manifest{Size: 128, Speed: 70, FrameMS: 160, AssetsType: "pictures"},
		lines: script{Interval: [2]int{35, 85}, Duration: 5}, poses: map[string]*animation{}}
	if err := readYAML(root, "conf.yml", &p.manifest); err != nil {
		return nil, fmt.Errorf("conf.yml: %w", err)
	}
	if p.Name == "" || p.Size < 48 || p.Size > 240 || p.Speed < 10 || p.Speed > 400 || p.FrameMS < 30 || p.FrameMS > 3000 {
		return nil, errors.New("conf.yml")
	}
	raw, err := readBounded(root, "dialogs.yml", 64<<10)
	if err == nil {
		p.dialogYAML = raw
		err = decodeYAML(raw, &p.lines)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("dialogs.yml: %w", err)
	}
	lo, hi := p.lines.Interval[0], p.lines.Interval[1]
	if lo < 3 || hi < lo || hi > 86400 || p.lines.Duration < 1 || p.lines.Duration > 60 {
		return nil, errors.New("dialogs.yml")
	}
	for name, refs := range p.Assets {
		if !slices.Contains(actions, name) {
			return nil, fmt.Errorf("conf.yml: %s", name)
		}
		if len(refs) > 64 {
			return nil, fmt.Errorf("assets.%s: %w", name, tooLarge)
		}
	}
	switch p.AssetsType {
	case "grid":
		err = p.loadGrid(root)
	case "pictures":
		err = p.loadPictures(root)
	default:
		return nil, errors.New("conf.yml: assets_type → pictures / grid")
	}
	if err != nil {
		return nil, err
	}
	if p.poses["idle"] == nil && p.poses["nofile"] == nil {
		return nil, errors.New("idle / nofile")
	}
	return p, nil
}

func (p *pack) loadPictures(root fs.FS) error {
	budget := int64(32 << 20)
	memory := 64 << 20
	cache := map[string]*animation{}
	for _, name := range actions {
		files := p.Assets[name]
		if len(files) == 0 {
			files = paths{"assets/" + name + ".png"}
		}
		seq := new(animation)
		var elapsed time.Duration
		for _, path := range files {
			a := cache[path]
			if a == nil {
				b, err := readBounded(root, path, min(maxFile, budget))
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return fmt.Errorf("%s: %w", path, err)
				}
				budget -= int64(len(b))
				a, err = decodeSize(b, p.Size, memory)
				if err != nil {
					return fmt.Errorf("%s: %w", path, err)
				}
				for _, f := range a.frames {
					memory -= len(f.Pix)
				}
				cache[path] = a
			}
			for i, f := range a.frames {
				dt := time.Duration(p.FrameMS) * time.Millisecond
				if len(a.ends) > 0 {
					dt = a.ends[i]
					if i > 0 {
						dt -= a.ends[i-1]
					}
				}
				elapsed += dt
				seq.frames = append(seq.frames, f)
				seq.ends = append(seq.ends, elapsed)
			}
		}
		if len(seq.frames) > 0 {
			p.poses[name] = seq
		}
	}
	return nil
}
func (p *pack) pose(action string) *animation {
	for _, key := range []string{action, "nofile", "idle"} {
		if a := p.poses[key]; a != nil {
			return a
		}
	}
	return nil
}
func packDir() string {
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "chibis")
}
func packIDs() []string {
	ids := slices.Clone(demos)
	dirs, _ := os.ReadDir(packDir())
	for _, d := range dirs {
		if d.IsDir() && !slices.Contains(demos, d.Name()) {
			ids = append(ids, d.Name())
		}
	}
	return ids
}
func openPack(id string) (*pack, error) {
	if id == "" || !slices.Contains(packIDs(), id) {
		return nil, fs.ErrInvalid
	}
	root, err := os.OpenRoot(filepath.Join(packDir(), id))
	if slices.Contains(demos, id) && errors.Is(err, fs.ErrNotExist) {
		fsys, _ := fs.Sub(bundled, "chibis/"+id)
		return loadPack(fsys)
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return loadPack(root.FS())
}
func (c *control) choosePack(w http.ResponseWriter, r *http.Request) error {
	var id string
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&id) != nil {
		return fs.ErrInvalid
	}
	p, err := openPack(id)
	if err != nil {
		return err
	}
	first := p.pose("idle").frames[0]
	var buf bytes.Buffer
	bgra(first)
	err = png.Encode(&buf, first)
	bgra(first)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	c.pack = p
	c.packID = id
	return json.NewEncoder(w).Encode(map[string]any{"name": p.Name, "author": p.Author, "description": p.Description, "preview": buf.Bytes(), "assets_type": p.AssetsType})
}
