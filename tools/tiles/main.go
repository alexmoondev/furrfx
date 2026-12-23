// Command tiles extracts the selected cells of the supplied 12 x 8 atlas.
// Run from the project directory with go run ./tools/tiles PATH_TO_05.PNG.
package main

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-sheet" {
		makeSheet()
		return
	}
	if len(os.Args) != 2 {
		panic("expected a path to 05.png")
	}
	f, err := os.Open(os.Args[1])
	check(err)
	defer f.Close()
	atlas, err := png.Decode(f)
	check(err)
	if atlas.Bounds() != image.Rect(0, 0, 1536, 1024) {
		panic("expected 1536 x 1024")
	}
	cells := map[string]image.Point{
		"idle": {1, 4}, "speaking": {1, 4}, "drag": {4, 0}, "fall": {3, 0}, "nofile": {5, 0},
		"walk-left": {0, 5}, "walk-left-2": {1, 5}, "walk-left-3": {2, 5},
		"walk-right": {0, 6}, "walk-right-2": {1, 6}, "walk-right-3": {2, 6},
	}
	for name, p := range cells {
		r := image.Rect(0, 0, 128, 128).Add(p.Mul(128))
		tile := atlas.(interface {
			SubImage(image.Rectangle) image.Image
		}).SubImage(r)
		dst, err := os.Create(filepath.Join("chibis", "wing", "assets", name+".png"))
		check(err)
		check(png.Encode(dst, tile))
		check(dst.Close())
		fmt.Println(name, p)
	}
	makeSheet()
}

// Pack just the ten distinct tiles used by the demo.
func makeSheet() {
	names := []string{"idle", "drag", "fall", "nofile", "walk-left", "walk-left-2", "walk-left-3", "walk-right", "walk-right-2", "walk-right-3"}
	sheet := image.NewNRGBA(image.Rect(0, 0, 640, 256))
	for i, name := range names {
		f, err := os.Open(filepath.Join("chibis", "wing", "assets", name+".png"))
		check(err)
		img, err := png.Decode(f)
		check(f.Close())
		check(err)
		if img.Bounds().Size() != image.Pt(128, 128) {
			panic("expected 128 x 128: " + name)
		}
		r := img.Bounds().Add(image.Pt(i%5, i/5).Mul(128))
		draw.Draw(sheet, r, img, image.Point{}, draw.Src)
	}
	f, err := os.Create("chibis/wing-grid/assets/sheet.png")
	check(err)
	check(png.Encode(f, sheet))
	check(f.Close())
}
func check(err error) {
	if err != nil {
		panic(err)
	}
}
