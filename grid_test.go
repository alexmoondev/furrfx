package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func compareAnimations(t *testing.T, first, second *pack) {
	t.Helper()
	for _, action := range actions {
		a, b := first.pose(action), second.pose(action)
		if !slices.Equal(a.ends, b.ends) || len(a.frames) != len(b.frames) {
			t.Fatalf("timing for %s", action)
		}
		for i, f := range a.frames {
			if f.Rect != b.frames[i].Rect || !bytes.Equal(f.Pix, b.frames[i].Pix) {
				t.Fatalf("%s[%d] differs", action, i)
			}
		}
	}
}
func TestGridRoundTrip(t *testing.T) {
	a, e := openPack("wing-grid")
	if e != nil {
		t.Fatal(e)
	}
	b, e := openPack("wing")
	if e != nil {
		t.Fatal(e)
	}
	compareAnimations(t, a, b)
	if a.pose("idle").frames[0] != a.pose("speaking").frames[0] {
		t.Fatal("shared cell not cached")
	}
	dir := t.TempDir()
	for _, want := range []string{"demo-pictures", "demo-pictures-2"} {
		id, err := a.exportPictures(dir, "demo")
		if err != nil || id != want {
			t.Fatal(id, err)
		}
		copy, err := loadPack(os.DirFS(filepath.Join(dir, id)))
		if err != nil {
			t.Fatal(err)
		}
		if copy.AssetsType != "pictures" || copy.Grid != nil || !bytes.Equal(copy.dialogYAML, a.dialogYAML) {
			t.Fatal("metadata mismatch")
		}
		if copy.Assets["idle"][0] == copy.Assets["speaking"][0] {
			t.Fatal("poses should be independently editable")
		}
		compareAnimations(t, a, copy)
	}
	if _, err := b.exportPictures(dir, "wing"); err == nil {
		t.Fatal("pictures export should be disabled")
	}
}
func TestGridDimensions(t *testing.T) {
	sheet := image.NewNRGBA(image.Rect(0, 0, 9, 7))
	for y := 4; y < 6; y++ {
		for x := 5; x < 8; x++ {
			sheet.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 128})
		}
	}
	var pngData bytes.Buffer
	if e := png.Encode(&pngData, sheet); e != nil {
		t.Fatal(e)
	}
	for _, shape := range []string{"frame_width: 3, frame_height: 2", "columns: 2, rows: 2"} {
		conf := "name: test\nsize: 48\nassets_type: grid\ngrid: {file: x.png, margin: 1, spacing: 1, " + shape + "}\nassets: {idle: 3, walk-left: [0, 3, 0]}"
		p, err := loadPack(fstest.MapFS{"conf.yml": {Data: []byte(conf)}, "x.png": {Data: pngData.Bytes()}})
		if err != nil {
			t.Fatal(err)
		}
		f := p.pose("idle").frames[0]
		if f.Rect.Size() != image.Pt(48, 32) || f.RGBAAt(10, 10) != (color.RGBA{0, 0, 128, 128}) {
			t.Fatalf("cell %v %v", f.Rect, f.RGBAAt(10, 10))
		}
		files, err := p.pictureFiles()
		if err != nil {
			t.Fatal(err)
		}
		out, err := png.Decode(bytes.NewReader(files["assets/idle.png"]))
		if err != nil || out.Bounds().Size() != image.Pt(3, 2) {
			t.Fatal("export must retain source dimensions", err)
		}
	}
}
func TestGridErrors(t *testing.T) {
	conf, err := bundled.ReadFile("chibis/wing-grid/conf.yml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := bundled.ReadFile("chibis/wing-grid/assets/sheet.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{{"assets_type: grid", "assets_type: invalid"}, {"columns: 5", "columns: 0"}, {"columns: 5", "columns: 3"}, {"rows: 2", "rows: -1"}, {"idle: 0", "idle: 10"}, {"idle: 0", "idle: -1"}, {"idle: 0", "idle: x.png"}, {"assets/sheet.png", "../sheet.png"}, {"assets/sheet.png", "missing.png"}, {"rows: 2", "rows: 2\n  frame_width: 128\n  frame_height: 128"}} {
		data := strings.Replace(string(conf), change[0], change[1], 1)
		if _, e := loadPack(fstest.MapFS{"conf.yml": {Data: []byte(data)}, "assets/sheet.png": {Data: b}}); e == nil {
			t.Errorf("accepted %q", change[1])
		}
	}
}

func TestOriginalAtlasExample(t *testing.T) {
	// Recreate the 12x8 layout in the guide with the bundled owl frames.
	sheet, err := bundled.ReadFile("chibis/wing-grid/assets/sheet.png")
	if err != nil {
		t.Fatal(err)
	}
	tiles, err := png.Decode(bytes.NewReader(sheet))
	if err != nil {
		t.Fatal(err)
	}
	atlas := image.NewNRGBA(image.Rect(0, 0, 1536, 1024))
	for i, cell := range []int{49, 4, 3, 5, 60, 61, 62, 72, 73, 74} {
		dst := image.Rect(0, 0, 128, 128).Add(image.Pt(cell%12, cell/12).Mul(128))
		draw.Draw(atlas, dst, tiles, image.Pt(i%5, i/5).Mul(128), draw.Src)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, atlas); err != nil {
		t.Fatal(err)
	}
	source := data.Bytes()
	doc, err := os.ReadFile("CHIBIS.md")
	if err != nil {
		t.Fatal(err)
	}
	_, tail, ok := strings.Cut(strings.ReplaceAll(string(doc), "\r\n", "\n"), "grid:\n  file: assets/05.png")
	if !ok {
		t.Fatal("missing atlas example")
	}
	fields, _, _ := strings.Cut(tail, "```")
	conf := "name: Test\nassets_type: grid\nframe_ms: 170\ngrid:\n  file: assets/05.png" + fields
	p, err := loadPack(fstest.MapFS{"conf.yml": {Data: []byte(conf)}, "assets/05.png": {Data: source}})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := openPack("wing")
	if err != nil {
		t.Fatal(err)
	}
	compareAnimations(t, p, ref)
}
