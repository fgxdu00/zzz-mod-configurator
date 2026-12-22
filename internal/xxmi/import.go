package xxmi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/fgxdu00/zzz-mod-configurator/internal/library"
)

// Source is what another mod manager's Mods folder holds that is not here yet.
type Source struct {
	Dir   string `json:"dir"`
	Mods  int    `json:"mods"`  // folders to copy
	Have  int    `json:"have"`  // left out, because a mod of that name is here already
	Bytes int64  `json:"bytes"` // size of what is to be copied
	Free  int64  `json:"free"`  // room on the drive, -1 if unknown

	items []string // category/folder, or a single file
}

// Look measures a Mods folder. Nothing in it is ever changed.
func (h *Home) Look(ctx context.Context, mods string) (*Source, error) {
	s := &Source{Dir: mods, Free: free(h.Dir)}
	if inside(mods, h.Dir) || inside(h.Dir, mods) {
		return nil, errors.New("this is the app's own folder")
	}
	top, err := os.ReadDir(mods)
	if err != nil {
		return nil, err
	}
	have := func(dir, name string) bool {
		es, _ := os.ReadDir(filepath.Join(h.Mods(), dir))
		for _, e := range es {
			if strings.EqualFold(library.CleanRel(e.Name()), library.CleanRel(name)) {
				return true
			}
		}
		return false
	}
	add := func(dir, name string, mod bool) error {
		if have(dir, name) {
			if mod {
				s.Have++
			}
			return nil
		}
		n, err := measure(ctx, filepath.Join(mods, dir, name))
		if err != nil {
			return err
		}
		if mod {
			s.Mods++
		}
		s.Bytes += n
		s.items = append(s.items, filepath.Join(dir, name))
		return nil
	}
	for _, c := range top {
		if !isDir(filepath.Join(mods, c.Name())) {
			if err := add("", c.Name(), false); err != nil {
				return nil, err
			}
			continue
		}
		es, err := os.ReadDir(filepath.Join(mods, c.Name()))
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			if err := add(c.Name(), e.Name(), isDir(filepath.Join(mods, c.Name(), e.Name()))); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func inside(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && filepath.IsLocal(rel)
}

// each calls f for a file, or for everything inside a folder. Links are followed once at
// the top, where people link whole mods, but not below.
func each(ctx context.Context, root string, f func(rel string, e os.FileInfo) error) error {
	st, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return f(".", st)
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	return filepath.WalkDir(real, func(p string, e os.DirEntry, err error) error {
		if err = errors.Join(err, ctx.Err()); err != nil {
			return err
		}
		i, err := os.Lstat(p) // what Windows lists for a folder can be out of date
		if err != nil {
			return err
		}
		if !e.IsDir() && !i.Mode().IsRegular() {
			return fmt.Errorf("%s is a link and cannot be copied", p)
		}
		rel, err := filepath.Rel(real, p)
		if err != nil {
			return err
		}
		return f(rel, i)
	})
}

func measure(ctx context.Context, root string) (n int64, err error) {
	return n, each(ctx, root, func(_ string, i os.FileInfo) error {
		if !i.IsDir() {
			n += i.Size()
		}
		return nil
	})
}

// Import copies what Look found, with the state of every mod, then the looks saved in game and the
// launcher's settings. A mod appears here only once it is complete, so after a stop the
// next import goes on where this one ended.
func (h *Home) Import(ctx context.Context, s *Source, say Progress) error {
	if s.Free >= 0 && s.Bytes+500<<20 > s.Free {
		return fmt.Errorf("the drive has too little free space: %d MB are needed", (s.Bytes+500<<20)>>20)
	}
	tmp := h.path(".import")
	defer os.RemoveAll(tmp)
	var done int64
	for i, item := range s.items {
		if err := os.RemoveAll(tmp); err != nil {
			return err
		}
		part := filepath.Join(tmp, "mod")
		stage := fmt.Sprintf("Copying mods, %d of %d", i+1, len(s.items))
		say(stage, done, s.Bytes)
		if err := copyTree(ctx, filepath.Join(s.Dir, item), part, func(n int64) { done += n; say(stage, done, s.Bytes) }); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%s could not be copied: %w", item, err)
		}
		dst := filepath.Join(h.Mods(), item)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.Rename(part, dst); err != nil {
			return err
		}
	}
	// Categories without a mod stay visible too.
	top, _ := os.ReadDir(s.Dir)
	for _, c := range top {
		if isDir(filepath.Join(s.Dir, c.Name())) {
			if err := os.MkdirAll(filepath.Join(h.Mods(), c.Name()), 0o755); err != nil {
				return err
			}
		}
	}
	other := filepath.Dir(s.Dir)
	if looks := h.path("ZZMI/d3dx_user.ini"); !exists(looks) {
		if err := copyTree(ctx, filepath.Join(other, "d3dx_user.ini"), looks, func(int64) {}); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if h.GameDir() == "" { // else the settings here are in use already
		if b, err := os.ReadFile(filepath.Join(filepath.Dir(other), configFile)); err == nil {
			h.firstConfig(b) // without them the launcher asks for the game itself
		}
	}
	return nil
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// copyTree copies a file or folder with its dates and checks that all of it arrived.
func copyTree(ctx context.Context, from, to string, add func(int64)) error {
	type dir struct {
		path string
		info os.FileInfo
	}
	var dirs []dir
	root := from
	if r, err := filepath.EvalSymlinks(from); err == nil {
		root = r
	}
	err := each(ctx, from, func(rel string, i os.FileInfo) error {
		dst := filepath.Join(to, rel)
		if i.IsDir() {
			dirs = append(dirs, dir{dst, i})
			return os.MkdirAll(dst, 0o755)
		}
		in, err := os.Open(filepath.Join(root, rel))
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		last := int64(0)
		c := &counter{ctx: ctx, say: func(n int64) { add(n - last); last = n }}
		n, err := io.Copy(out, io.TeeReader(in, c))
		if err = errors.Join(err, out.Close()); err != nil {
			return err
		}
		if n != i.Size() {
			return errors.New("the file changed while it was copied")
		}
		return setTimes(dst, i)
	})
	if err != nil {
		return err
	}
	for _, d := range dirs { // after the files, because adding files changes a folder's date
		if err := setTimes(d.path, d.info); err != nil {
			return err
		}
	}
	return nil
}
