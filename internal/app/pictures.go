package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
	"github.com/fgxdu00/zzz-mod-configurator/internal/library"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

const maxPictures = 6

// pictures loads the pictures of a mod's page, under the names FlairX uses. One that is not there or
// can't be read is skipped. With an error, some may be missing that are there.
func (a *App) pictures(ctx context.Context, list []gamebanana.Picture) (map[string][]byte, error) {
	out, n := map[string][]byte{}, 0
	var failed error
	for _, p := range list {
		if n == maxPictures {
			break
		}
		b, err := a.GB.Picture(ctx, p.Large)
		if err != nil && !errors.Is(err, gamebanana.ErrGone) && ctx.Err() == nil {
			b, err = a.GB.Picture(ctx, p.Large) // a second try
		}
		if err != nil {
			if !errors.Is(err, gamebanana.ErrGone) {
				failed = err
			}
			continue
		}
		if files, err := pictureFiles(n, b); err == nil {
			maps.Copy(out, files)
			n++
		}
	}
	return out, failed
}

// pictureFiles makes the files for picture n of a mod. The first one also gets a small version for the card.
func pictureFiles(n int, b []byte) (map[string][]byte, error) {
	conf, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if conf.Width*conf.Height > 100e6 {
		return nil, errors.New("it is too large")
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if kind != "jpeg" {
		if b, err = encode(img, img.Bounds(), img.Bounds().Dx(), img.Bounds().Dy()); err != nil {
			return nil, err
		}
	}
	if n > 0 {
		return map[string][]byte{fmt.Sprintf("preview-%02d.jpg", n): b}, nil
	}
	small, err := encode(img, crop(img.Bounds(), 600, 722), 600, 722)
	return map[string][]byte{"preview.jpg": b, "minitile.jpg": small}, err
}

func savePictures(dir string, files map[string][]byte) error {
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// savePicture makes b the only picture of a mod.
func savePicture(dir string, b []byte) error {
	files, err := pictureFiles(0, b)
	if err != nil {
		return err
	}
	return savePictures(dir, files)
}

// rePicture matches the pictures that this app and FlairX save. An author's own files have other names.
var rePicture = regexp.MustCompile(`(?i)^(preview(-\d+)?|minitile[\w-]*)\.jpg$`)

// NewPictures is the result of UpdatePictures.
type NewPictures struct {
	Changed bool   `json:"changed"`
	Entry   string `json:"entry,omitempty"` // to undo it
}

// UpdatePictures replaces the pictures of an installed mod with the ones that its page has now.
// Nothing else in the mod changes.
func (a *App) UpdatePictures(ctx context.Context, key string) (*NewPictures, error) {
	if _, err := a.Library(); err != nil {
		return nil, err
	}
	m := a.Mod(key)
	if m == nil {
		return nil, errNotThere
	}
	id := gamebanana.ModID(m.URL)
	if id == 0 {
		return nil, errors.New("this mod did not come from GameBanana, so there is no page to take a preview from")
	}
	page, err := a.GB.Mod(ctx, id, true)
	if err != nil {
		return nil, err
	}
	files, err := a.pictures(ctx, page.Pictures)
	if err != nil {
		return nil, fmt.Errorf("the new preview could not be loaded, so the old one stays: %w", err)
	}
	if len(files) == 0 {
		return nil, errors.New("the page of this mod has no pictures")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.scan(); err != nil { // the folder may have another name by now
		return nil, err
	}
	if m = a.lib.Find(library.ModKey(m.ID)); m == nil {
		return nil, errNotThere
	}
	es, err := os.ReadDir(m.Dir())
	if err != nil {
		return nil, err
	}
	for _, e := range es {
		if name := e.Name(); e.Type().IsRegular() && rePicture.MatchString(name) && files[strings.ToLower(name)] == nil {
			files[name] = nil // from before, and not on the page any more
		}
	}
	set, err := a.Store.Settings()
	if err != nil {
		return nil, err
	}
	e, err := a.setPictures("Updated the preview of "+m.Name, m, files, !set.NoModBackups)
	if e == nil || err != nil {
		return &NewPictures{}, err
	}
	return &NewPictures{Changed: true, Entry: e.ID}, a.scan()
}

var errNotThere = errors.New("that mod is not in the mods folder any more")

// setPictures writes pictures into a mod's folder and deletes those that are nil. If keep is set, the
// ones from before are kept and it can be undone. It returns nil if they are like that already. The
// caller holds the lock.
func (a *App) setPictures(title string, m *library.Mod, files map[string][]byte, keep bool) (*store.Entry, error) {
	if set, err := a.Store.Settings(); err != nil || !filepath.IsLocal(mustRel(set.ModsDir, m.Dir())) {
		return nil, errors.Join(err, errNotThere)
	}
	e, was := &store.Entry{Title: title}, map[string][]byte{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if !rePicture.MatchString(name) {
			return nil, fmt.Errorf("%s is not a picture of a mod", name)
		}
		old, err := os.ReadFile(filepath.Join(m.Dir(), name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if err == nil {
			was[name] = old
		}
		if (err == nil) == (files[name] != nil) && bytes.Equal(old, files[name]) {
			continue
		}
		s := store.Snapshot{Key: m.Key + "|" + name, Path: m.ID + "/" + name}
		if files[name] != nil {
			s.After = store.Hash(files[name])
		}
		if err == nil && keep {
			if s.Before, err = a.Store.Keep(old); err != nil {
				return nil, fmt.Errorf("the backup could not be saved, so nothing was changed: %w", err)
			}
		}
		e.Pictures = append(e.Pictures, s)
	}
	if len(e.Pictures) == 0 {
		return nil, nil
	}
	if keep {
		if err := a.Store.SaveEntry(e); err != nil {
			return nil, fmt.Errorf("the history could not be saved, so nothing was changed: %w", err)
		}
	}
	put := func(name string, b []byte) error {
		p := filepath.Join(m.Dir(), name)
		if b != nil {
			return os.WriteFile(p, b, 0o644)
		}
		if err := os.Remove(p); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	for i, s := range e.Pictures {
		name := filepath.Base(s.Path)
		err := put(name, files[name])
		if err == nil {
			continue
		}
		for _, x := range e.Pictures[:i+1] {
			n := filepath.Base(x.Path)
			err = errors.Join(err, put(n, was[n]))
		}
		err = fmt.Errorf("the pictures could not be saved, so the old ones were put back: %w", err)
		if keep {
			e.Undone = true
			err = errors.Join(err, a.Store.SaveEntry(e))
		}
		return nil, err
	}
	return e, nil
}

func mustRel(base, path string) string {
	r, err := filepath.Rel(base, path)
	if err != nil {
		return ".."
	}
	return r
}

// undoPictures brings the pictures from before back. The caller holds the lock.
func (a *App) undoPictures(e *store.Entry, force bool) error {
	key, _, _ := strings.Cut(e.Pictures[0].Key, "|")
	m := a.lib.Find(key)
	if m == nil {
		return fmt.Errorf("%s is not in the mods folder any more", e.Pictures[0].Path)
	}
	files := map[string][]byte{}
	for _, s := range e.Pictures {
		name := filepath.Base(s.Path)
		now := ""
		if b, err := os.ReadFile(filepath.Join(m.Dir(), name)); err == nil {
			now = store.Hash(b)
		}
		if now != s.After && now != s.Before && !force {
			return fmt.Errorf("%s: %w", s.Path, ErrChanged)
		}
		files[name] = nil
		if s.Before != "" {
			b, err := a.Store.Blob(s.Before)
			if err != nil {
				return err
			}
			files[name] = b
		}
	}
	if _, err := a.setPictures("Undid: "+strings.TrimPrefix(e.Title, "Undid: "), m, files, true); err != nil {
		return err
	}
	e.Undone = true
	return a.Store.SaveEntry(e)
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
