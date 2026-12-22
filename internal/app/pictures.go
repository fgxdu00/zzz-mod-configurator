package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
)

const maxPictures = 6

// pictures saves the mod's pictures under the names FlairX uses. A picture that fails is skipped.
func (a *App) pictures(ctx context.Context, dir string, list []gamebanana.Picture) {
	n := 0
	for _, p := range list {
		if n == maxPictures || ctx.Err() != nil {
			return
		}
		b, err := a.GB.Picture(ctx, p.Large)
		if err != nil {
			continue
		}
		conf, kind, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || conf.Width*conf.Height > 100e6 {
			continue
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			continue
		}
		if kind != "jpeg" {
			if b, err = encode(img, img.Bounds(), img.Bounds().Dx(), img.Bounds().Dy()); err != nil {
				continue
			}
		}
		name := "preview.jpg"
		if n > 0 {
			name = fmt.Sprintf("preview-%02d.jpg", n)
		}
		if os.WriteFile(filepath.Join(dir, name), b, 0o644) != nil {
			return
		}
		if n == 0 {
			if b, err := encode(img, crop(img.Bounds(), 600, 722), 600, 722); err == nil {
				os.WriteFile(filepath.Join(dir, "minitile.jpg"), b, 0o644)
			}
		}
		n++
	}
}

// crop is the largest part with the shape w:h, centered.
func crop(r image.Rectangle, w, h int) image.Rectangle {
	cw, ch := r.Dx(), r.Dx()*h/w
	if ch > r.Dy() {
		cw, ch = r.Dy()*w/h, r.Dy()
	}
	x, y := r.Min.X+(r.Dx()-cw)/2, r.Min.Y+(r.Dy()-ch)/2
	return image.Rect(x, y, x+cw, y+ch)
}

func encode(img image.Image, part image.Rectangle, w, h int) ([]byte, error) {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(out, out.Bounds(), img, part, draw.Over, nil)
	var b bytes.Buffer
	err := jpeg.Encode(&b, out, &jpeg.Options{Quality: 90})
	return b.Bytes(), err
}
