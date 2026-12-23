package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/library"
	"github.com/fgxdu00/zzz-mod-configurator/internal/unpack"
)

// AddRequest says where a mod from the user's own files goes.
type AddRequest struct {
	ID       string `json:"id"` // from AddStart
	Name     string `json:"name"`
	Category string `json:"category"`
	On       bool   `json:"on"`
	Replace  string `json:"replace"`
}

// incoming is a mod whose files are being copied into the app.
type incoming struct {
	dir     string // holds "mod" and maybe "picture"
	left    int64  // bytes that may still come
	files   int
	leftOut []string
}

var errAddGone = errors.New("this was cancelled. Add the mod again")

// AddStart makes room for the files of one mod.
func (a *App) AddStart() (string, error) {
	work := filepath.Join(a.Store.Dir, "downloads")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(work, "add-")
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(filepath.Join(dir, "mod"), 0o755); err != nil {
		return "", err
	}
	id := filepath.Base(dir)
	a.queue.change(func() {
		if a.queue.adding == nil {
			a.queue.adding = map[string]*incoming{}
		}
		a.queue.adding[id] = &incoming{dir: dir, left: unpack.MaxBytes}
	})
	return id, nil
}

// AddFile takes one file. An empty path stands for the picture.
func (a *App) AddFile(id, path string, body io.Reader) error {
	var in *incoming
	var left int64
	n := 0
	a.queue.change(func() {
		if in = a.queue.adding[id]; in != nil {
			in.files++
			n, left = in.files, in.left
		}
	})
	if in == nil {
		return errAddGone
	}
	if n > unpack.MaxFiles {
		return unpack.ErrTooBig
	}
	to := filepath.Join(in.dir, "picture")
	if path != "" {
		name, ok := unpack.Wanted(path)
		if name == "" {
			return nil
		}
		if !ok {
			a.queue.change(func() { in.leftOut = append(in.leftOut, name) })
			return nil
		}
		to = filepath.Join(in.dir, "mod", filepath.FromSlash(name))
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	got, err := io.Copy(out, io.LimitReader(body, left+1))
	a.queue.change(func() { in.left -= got })
	if err = errors.Join(err, out.Close()); err != nil {
		return fmt.Errorf("the file could not be copied: %w", err)
	}
	if got > left {
		return unpack.ErrTooBig
	}
	return nil
}

func (a *App) take(id string) (in *incoming) {
	a.queue.change(func() { in = a.queue.adding[id]; delete(a.queue.adding, id) })
	return in
}

// AddCancel forgets the files that came so far.
func (a *App) AddCancel(id string) {
	if in := a.take(id); in != nil {
		os.RemoveAll(in.dir)
	}
}

// AddFinish puts the mod into the mods folder, once all of its files are here.
func (a *App) AddFinish(r AddRequest) (*Download, error) {
	want := InstallRequest{Name: r.Name, Category: r.Category, On: r.On, Replace: r.Replace}
	if err := a.checkInstall(&want); err != nil {
		return nil, err
	}
	in := a.take(r.ID)
	if in == nil {
		return nil, errAddGone
	}
	q := &a.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	q.next++
	ctx, stop := context.WithCancel(context.Background())
	// It has no page, so its number is one that no page has.
	d := &Download{ID: q.next, Mod: -q.next, Name: want.Name, Category: want.Category, State: "waiting", On: r.On, Update: r.Replace != "", want: want, stop: stop}
	q.list = append(q.list, d)
	go func() {
		defer os.RemoveAll(in.dir)
		defer stop()
		a.run(ctx, d, func(ctx context.Context, set func(func())) error { return a.add(ctx, d, in, set) })
	}()
	out := *d
	return &out, nil
}

func (a *App) add(ctx context.Context, d *Download, in *incoming, set func(func())) error {
	set(func() { d.State = "unpacking" })
	dir := filepath.Join(in.dir, "mod")
	res, err := unpack.Folder(ctx, dir, func(n int64) { set(func() { d.Got = n }) })
	if err != nil {
		return err
	}
	set(func() { d.LeftOut = append(in.leftOut, res.LeftOut...) })
	return a.place(ctx, d, dir, func(old *library.Mod) error {
		if b, err := os.ReadFile(filepath.Join(in.dir, "picture")); err == nil {
			if err := savePicture(dir, 0, b); err != nil {
				return fmt.Errorf("the picture could not be read: %w", err)
			}
		} else if old == nil || !keepPictures(old.Dir(), dir) {
			ownPicture(dir)
		}
		return writeOwnMeta(dir, old, time.Now())
	}, set)
}

// ownPicture looks for a picture that came with the mod. Textures are pictures as well, so
// only one that is alone or has a telling name counts.
func ownPicture(dir string) {
	if library.HasImage(dir) {
		return
	}
	es, _ := os.ReadDir(dir)
	es = slices.DeleteFunc(es, func(e fs.DirEntry) bool {
		return !e.Type().IsRegular() || !slices.Contains([]string{".jpg", ".jpeg", ".png", ".webp", ".gif"}, strings.ToLower(filepath.Ext(e.Name())))
	})
	i := slices.IndexFunc(es, func(e fs.DirEntry) bool {
		n := strings.ToLower(e.Name())
		return slices.ContainsFunc([]string{"preview", "cover", "screenshot", "thumb"}, func(w string) bool { return strings.Contains(n, w) })
	})
	if i < 0 && len(es) == 1 {
		i = 0
	}
	if i < 0 {
		return
	}
	if b, err := os.ReadFile(filepath.Join(dir, es[i].Name())); err == nil {
		savePicture(dir, 0, b)
	}
}

// writeOwnMeta writes the mod.json of a mod that has no page. What the mod or the version
// before it already says stays.
func writeOwnMeta(dir string, old *library.Mod, now time.Time) error {
	day, p := now.Format(time.DateOnly), filepath.Join(dir, "mod.json")
	meta := map[string]any{"author": "", "url": "", "character": "other", "modBroken": false, "syncMethod": "classic", "dateAdded": day}
	b, err := os.ReadFile(p)
	if err == nil {
		if json.Unmarshal(b, &meta) != nil || meta == nil {
			return errors.New("the mod.json in this mod is damaged")
		}
	} else {
		if old != nil {
			if b, err := os.ReadFile(filepath.Join(old.Dir(), "mod.json")); err == nil {
				json.Unmarshal(b, &meta)
			}
		}
		meta["dateChecked"], meta["dateUpdated"] = day, day
		delete(meta, "gbUpdated")
		delete(meta, "gbFiles")
	}
	if b, err = json.MarshalIndent(meta, "", "  "); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}
