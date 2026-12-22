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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
	"github.com/fgxdu00/zzz-mod-configurator/internal/library"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
	"github.com/fgxdu00/zzz-mod-configurator/internal/unpack"
)

// InstallRequest says which files of which mod to install, and where.
type InstallRequest struct {
	Mod      int    `json:"mod"`
	Files    []int  `json:"files"`    // several files become one mod
	Name     string `json:"name"`     // folder name
	Category string `json:"category"` // character folder
	On       bool   `json:"on"`
	Replace  string `json:"replace"` // the installed mod that this one replaces
	Again    bool   `json:"again"`   // it is a reinstall, not an update
}

// Download is one install, from waiting in line to done.
type Download struct {
	ID       int      `json:"id"`
	Mod      int      `json:"mod"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	State    string   `json:"state"` // waiting, downloading, unpacking, done, failed
	Got      int64    `json:"got"`
	Total    int64    `json:"total"`
	Error    string   `json:"error,omitempty"`
	Key      string   `json:"key,omitempty"` // the installed mod
	On       bool     `json:"on"`
	Update   bool     `json:"update"`
	Again    bool     `json:"again"`
	Entry    string   `json:"entry,omitempty"` // in the history
	LeftOut  []string `json:"leftOut,omitempty"`

	want InstallRequest
	stop context.CancelFunc
}

type queue struct {
	mu    sync.Mutex
	next  int
	list  []*Download
	slots chan struct{}

	adding map[string]*incoming
}

func (q *queue) change(f func()) { q.mu.Lock(); defer q.mu.Unlock(); f() }

func (a *App) Downloads() []Download {
	a.queue.mu.Lock()
	defer a.queue.mu.Unlock()
	out := []Download{}
	for _, d := range a.queue.list {
		out = append(out, *d)
	}
	return out
}

// checkInstall cleans the names and says what is wrong with them.
func (a *App) checkInstall(r *InstallRequest) error {
	r.Name, r.Category = folderName(r.Name), unpack.CleanName(strings.TrimSpace(strings.NewReplacer("/", "-", `\`, "-").Replace(r.Category)))
	if r.Name == "" || r.Category == "" {
		return errors.New("the mod needs a name and a character folder")
	}
	if len(r.Category) >= 8 && strings.EqualFold(r.Category[:8], "DISABLED") {
		return errors.New("the game skips folders whose name starts with DISABLED")
	}
	set, err := a.Store.Settings()
	if err == nil && set.ModsDir == "" {
		return ErrNoFolder
	}
	return err
}

func (a *App) Install(r InstallRequest) (*Download, error) {
	if r.Mod <= 0 || len(r.Files) == 0 {
		return nil, errors.New("there is nothing to install")
	}
	if err := a.checkInstall(&r); err != nil {
		return nil, err
	}
	q := &a.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	same := func(d *Download) bool {
		return d.want.Mod == r.Mod && slices.ContainsFunc(r.Files, func(f int) bool { return slices.Contains(d.want.Files, f) })
	}
	for _, d := range q.list {
		if same(d) && d.State != "done" && d.State != "failed" {
			return nil, errors.New("this file is being installed already")
		}
	}
	q.list = slices.DeleteFunc(q.list, same) // a new try replaces the failed one
	q.next++
	ctx, stop := context.WithCancel(context.Background())
	d := &Download{ID: q.next, Mod: r.Mod, Name: r.Name, Category: r.Category, State: "waiting", On: r.On, Update: r.Replace != "", Again: r.Again && r.Replace != "", want: r, stop: stop}
	q.list = append(q.list, d)
	go a.run(ctx, d, func(set func(func())) error { return a.install(ctx, d, set) })
	out := *d
	return &out, nil
}

// Drop cancels a running install, or takes a finished one off the list.
func (a *App) Drop(id int) {
	a.queue.change(func() {
		a.queue.list = slices.DeleteFunc(a.queue.list, func(d *Download) bool {
			if d.ID == id {
				d.stop()
			}
			return d.ID == id
		})
	})
}

func (a *App) Retry(id int) (*Download, error) {
	var r *InstallRequest
	a.queue.change(func() {
		for _, d := range a.queue.list {
			if d.ID == id && d.State == "failed" {
				r = &d.want
			}
		}
	})
	if r == nil {
		return nil, errors.New("that install is not on the list any more")
	}
	return a.Install(*r)
}

// run waits for its turn and then does the work.
func (a *App) run(ctx context.Context, d *Download, work func(set func(func())) error) {
	defer d.stop()
	set := func(f func()) { a.queue.change(f) }
	select {
	case a.queue.slots <- struct{}{}:
		defer func() { <-a.queue.slots }()
	case <-ctx.Done():
		return
	}
	err := work(set)
	set(func() {
		if d.State = "done"; err != nil {
			d.State, d.Error = "failed", err.Error()
		}
	})
}

func (a *App) install(ctx context.Context, d *Download, set func(func())) error {
	set(func() { d.State = "downloading" })
	mod, err := a.GB.Mod(ctx, d.want.Mod, true)
	if err != nil {
		return err
	}
	files, total := []gamebanana.File{}, int64(0)
	for _, id := range d.want.Files {
		i := slices.IndexFunc(mod.Files, func(f gamebanana.File) bool { return f.ID == id })
		if i < 0 {
			return errors.New("the author took this file down. Open the mod again to see its current files")
		}
		if f := mod.Files[i]; f.Unsafe != "" {
			return fmt.Errorf("GameBanana's virus check warns about %s (%s), so the app does not install it", f.Name, f.Unsafe)
		}
		files, total = append(files, mod.Files[i]), total+mod.Files[i].Size
	}
	opts, err := a.Store.Settings()
	if err != nil {
		return err
	}
	work := filepath.Join(a.Store.Dir, "downloads")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	archives, before := []unpack.Archive{}, int64(0)
	for _, f := range files {
		// The part of a broken download stays for the next try.
		p := filepath.Join(work, strconv.Itoa(f.ID)+".part")
		archives = append(archives, unpack.Archive{Path: p, Name: strings.TrimSuffix(f.Name, filepath.Ext(f.Name))})
		err := a.GB.Download(ctx, f, p, opts.DownloadConnections(), func(got, all int64) {
			set(func() { d.Got, d.Total = before+got, max(total, before+all) })
		})
		if err != nil {
			if ctx.Err() != nil {
				remove(archives)
			}
			return err
		}
		before += f.Size
	}
	set(func() { d.State, d.Got, d.Total = "unpacking", 0, 0 })
	tmp, err := os.MkdirTemp(work, "unpack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	res, err := unpack.Mod(ctx, archives, tmp, func(n int64) { set(func() { d.Got = n }) })
	remove(archives) // unpacked, or of no use
	if err != nil {
		return err
	}
	set(func() { d.LeftOut = res.LeftOut })
	return a.place(ctx, d, tmp, func(old *library.Mod) error {
		oldDir := ""
		if old != nil {
			oldDir = old.Dir()
		}
		if old == nil || !keepPictures(oldDir, tmp) {
			a.pictures(ctx, tmp, mod.Pictures)
		}
		return writeMeta(tmp, oldDir, mod, d.want.Files, time.Now())
	}, set)
}

func remove(list []unpack.Archive) {
	for _, a := range list {
		os.Remove(a.Path)
	}
}

// place moves the unpacked mod into the mods folder. finish adds what the mod manager needs, such
// as pictures; it gets the mod that is replaced, if any.
func (a *App) place(ctx context.Context, d *Download, tmp string, finish func(old *library.Mod) error, set func(func())) error {
	r := d.want
	var old *library.Mod
	if r.Replace != "" {
		if _, err := a.Library(); err != nil {
			return err
		}
		if old = a.Mod(r.Replace); old == nil {
			return errors.New("the mod to replace is not in the mods folder any more")
		}
	}
	if old != nil {
		if err := keepSwitches(old, tmp); err != nil {
			return err
		}
	}
	if err := finish(old); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.scan(); err != nil {
		return err
	}
	category, name, on := r.Category, r.Name, r.On
	swap := &store.Swap{}
	title := "Installed "
	if old != nil {
		if old = a.lib.Find(old.ID); old == nil {
			return errors.New("the mod to replace is not in the mods folder any more")
		}
		category, name, on = old.Category, old.Folder(), old.Active
		if title = "Updated "; r.Again {
			title = "Reinstalled "
		}
		swap.Out, swap.Kept = old.ID, a.keptName()
	} else {
		category = a.categoryFolder(category)
		name = a.freeName(category, name)
	}
	folder := name
	if !on {
		folder = library.OffPrefix + name
	}
	swap.In = category + "/" + folder
	e := &store.Entry{Title: title + name, Swap: swap}
	if err := a.swap(e, tmp); err != nil {
		return err
	}
	set(func() { d.Key, d.Name, d.Category, d.On, d.Entry = library.ModKey(swap.In), name, category, on, e.ID })
	return a.scan()
}

func (a *App) keptName() string {
	return "kept/" + time.Now().Format("20060102-150405.000000")
}

// swap writes the history entry, takes one folder out and puts another one in. from is empty
// if nothing comes in. If a step fails, everything goes back to where it was.
func (a *App) swap(e *store.Entry, from string) error {
	s := e.Swap
	if err := a.Store.SaveEntry(e); err != nil {
		return fmt.Errorf("the history could not be saved, so nothing was changed: %w", err)
	}
	fail := func(err error) error {
		e.Undone = true
		return errors.Join(err, a.Store.SaveEntry(e))
	}
	place := func(rel string) string { return filepath.Join(a.lib.Dir, filepath.FromSlash(rel)) }
	parked := ""
	if s.Out != "" {
		// First only a new name next to the old one: that shows whether Windows lets the folder go.
		parked = filepath.Join(filepath.Dir(place(s.Out)), library.OffPrefix+"zmc-"+filepath.Base(s.Kept))
		if err := rename(place(s.Out), parked); err != nil {
			return fail(fmt.Errorf("%s is in use by another program, such as the game. Close it and try again (%w)", filepath.Base(s.Out), err))
		}
	}
	if s.In != "" {
		to := place(s.In)
		err := os.MkdirAll(filepath.Dir(to), 0o755)
		if _, e := os.Lstat(to); err == nil && e == nil {
			err = fmt.Errorf("there already is a folder named %s", filepath.Base(to))
		}
		if err == nil {
			err = move(from, to)
		}
		if err != nil {
			if parked != "" {
				err = errors.Join(err, rename(parked, place(s.Out)))
			}
			return fail(fmt.Errorf("the mod could not be put into the mods folder: %w", err))
		}
	}
	if parked != "" {
		kept := filepath.Join(a.Store.Dir, filepath.FromSlash(s.Kept))
		if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
			return err
		}
		if err := move(parked, kept); err != nil {
			return fmt.Errorf("the old version is switched off, but is still in the mods folder: %w", err)
		}
	}
	return nil
}

// Remove takes a mod out of the mods folder and keeps it, so that the history can bring it back.
func (a *App) Remove(id string) (*store.Entry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.scan(); err != nil {
		return nil, err
	}
	m := a.lib.Find(id)
	if m == nil {
		return nil, errors.New("that mod is not in the mods folder any more")
	}
	e := &store.Entry{Title: "Removed " + m.Name, Swap: &store.Swap{Out: m.ID, Kept: a.keptName()}}
	if err := a.swap(e, ""); err != nil {
		return nil, err
	}
	return e, a.scan()
}

// Kept returns how many removed mods and old versions there are, and their size.
func (a *App) Kept() (n int, size int64) {
	dir := filepath.Join(a.Store.Dir, "kept")
	es, _ := os.ReadDir(dir)
	filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if i, err := e.Info(); err == nil {
				size += i.Size()
			}
		}
		return nil
	})
	return len(es), size
}

// undoSwap takes the mod that came in out again, keeps it, and brings back the one that went out.
func (a *App) undoSwap(e *store.Entry) error {
	back := &store.Entry{Title: "Undid: " + strings.TrimPrefix(e.Title, "Undid: "), Swap: &store.Swap{}}
	if e.Swap.In != "" {
		m := a.lib.Find(e.Swap.In)
		if m == nil {
			return fmt.Errorf("%s is not in the mods folder any more", e.Swap.In)
		}
		back.Swap.Out, back.Swap.Kept = m.ID, a.keptName()
	}
	from := ""
	if e.Swap.Kept != "" {
		from = filepath.Join(a.Store.Dir, filepath.FromSlash(e.Swap.Kept))
		if _, err := os.Stat(from); err != nil || !filepath.IsLocal(filepath.FromSlash(e.Swap.Kept)) {
			return errors.New("the kept copy of the old version is gone")
		}
		back.Swap.In = e.Swap.Out
		if e.Swap.In == "" && a.lib.Find(e.Swap.Out) != nil { // the same mod was installed again since
			category, folder, _ := strings.Cut(e.Swap.Out, "/")
			name := library.Clean(folder)
			back.Swap.In = category + "/" + strings.TrimSuffix(folder, name) + a.freeName(category, name)
		}
	}
	if err := a.swap(back, from); err != nil {
		return err
	}
	e.Undone = true
	return errors.Join(a.Store.SaveEntry(e), a.scan())
}

// move moves a folder, also to another drive. The folder at from is only deleted once the copy is complete.
func move(from, to string) error {
	if err := rename(from, to); err == nil {
		return nil
	}
	// The name says DISABLED, so the game and the mod manager do not load a half finished copy.
	tmp := filepath.Join(filepath.Dir(to), library.OffPrefix+"zmc-copy-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	err := copyDir(from, tmp)
	if err == nil {
		err = rename(tmp, to)
	}
	if err != nil {
		os.RemoveAll(tmp)
		return err
	}
	return os.RemoveAll(from)
}

func copyDir(from, to string) error {
	return filepath.WalkDir(from, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if e.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !e.Type().IsRegular() {
			return fmt.Errorf("%s is a link, so the folder cannot be moved", rel)
		}
		return copyFile(p, target)
	})
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if st, err := in.Stat(); err == nil {
		os.Chtimes(to, st.ModTime(), st.ModTime())
	}
	return nil
}

// folderName makes a mod's title usable as a folder name. The loader has trouble with very long paths.
func folderName(title string) string {
	s := strings.NewReplacer("/", "-", `\`, "-", ":", " -", "|", "-", `"`, "'", "?", "", "*", "").Replace(title)
	s = strings.Join(strings.Fields(library.Clean(strings.Trim(unpack.CleanName(s), " -.")+" ")), " ")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return unpack.CleanName(strings.Trim(s, " -"))
}

// categoryFolder finds the character's folder, whatever its upper and lower case.
func (a *App) categoryFolder(name string) string {
	es, _ := os.ReadDir(a.lib.Dir)
	for _, e := range es {
		if e.IsDir() && strings.EqualFold(e.Name(), name) {
			return e.Name()
		}
	}
	return name
}

// freeName adds a number if the character already has a mod of that name, on or off.
func (a *App) freeName(category, name string) string {
	taken := map[string]bool{}
	es, _ := os.ReadDir(filepath.Join(a.lib.Dir, category))
	for _, e := range es {
		taken[library.ModKey(category+"/"+e.Name())] = true
	}
	out := name
	for n := 2; taken[library.ModKey(category+"/"+out)]; n++ {
		out = fmt.Sprintf("%s (%d)", name, n)
	}
	return out
}

// keepSwitches switches the same parts off in the new version that are off in the old one.
func keepSwitches(old *library.Mod, dir string) error {
	off := map[string]bool{}
	for _, p := range old.Parts {
		off[library.PartKey(p.Path)] = !p.On
	}
	for _, p := range library.Parts(dir) {
		if p.On && off[library.PartKey(p.Path)] {
			if err := switchPart(dir, p.Path, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// keepPictures takes the pictures of the version that is replaced, because they may be the user's own.
func keepPictures(old, dir string) bool {
	found := false
	es, _ := os.ReadDir(old)
	for _, e := range es {
		n := strings.ToLower(e.Name())
		if !e.Type().IsRegular() || !strings.HasPrefix(n, "preview") && !strings.HasPrefix(n, "minitile") || !strings.HasSuffix(n, ".jpg") {
			continue
		}
		to := filepath.Join(dir, e.Name())
		os.Remove(to)
		found = copyFile(filepath.Join(old, e.Name()), to) == nil || found
	}
	return found
}

// writeMeta writes the mod.json that FlairX keeps in every mod, so it shows the author and finds updates.
func writeMeta(dir, old string, mod *gamebanana.Mod, files []int, now time.Time) error {
	day := func(t time.Time) string { return t.Format(time.DateOnly) }
	meta := map[string]any{"character": "other", "modBroken": false, "statusKeeperSync": true, "syncMethod": "classic", "dateAdded": day(now)}
	if b, err := os.ReadFile(filepath.Join(old, "mod.json")); old != "" && err == nil {
		json.Unmarshal(b, &meta)
	}
	meta["author"], meta["url"], meta["isNSFW"] = mod.Author, mod.URL, mod.Adult
	meta["dateChecked"], meta["dateUpdated"] = day(now), day(now)
	meta["gbChangeDate"], meta["gbUpdated"] = day(time.Unix(mod.Updated, 0)), mod.Updated
	meta["gbFiles"] = files
	if meta["version"] = mod.Version; mod.Version == "" {
		meta["version"] = " "
	}
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "mod.json"), b, 0o644)
}

// Recover finishes what a crash or a power cut interrupted.
func (a *App) Recover() {
	a.mu.Lock()
	defer a.mu.Unlock()
	work := filepath.Join(a.Store.Dir, "downloads")
	es, _ := os.ReadDir(work)
	for _, e := range es {
		if i, err := e.Info(); err == nil && (e.IsDir() || strings.HasSuffix(e.Name(), ".parts") || time.Since(i.ModTime()) > 3*24*time.Hour) {
			os.RemoveAll(filepath.Join(work, e.Name()))
		}
	}
	if a.scan() != nil {
		return
	}
	cats, _ := os.ReadDir(a.lib.Dir)
	for _, c := range cats {
		mods, _ := os.ReadDir(filepath.Join(a.lib.Dir, c.Name()))
		for _, m := range mods {
			p := filepath.Join(a.lib.Dir, c.Name(), m.Name())
			stamp, ok := strings.CutPrefix(m.Name(), library.OffPrefix+"zmc-")
			if !ok || !m.IsDir() {
				continue
			}
			if strings.HasPrefix(stamp, "copy-") {
				os.RemoveAll(p) // half a copy; the original is still in the data folder
				continue
			}
			a.unpark(p, "kept/"+stamp)
		}
	}
}

// unpark puts a mod that was on its way out where it belongs.
func (a *App) unpark(p, kept string) {
	es, _ := a.Store.History()
	i := slices.IndexFunc(es, func(e *store.Entry) bool { return e.Swap != nil && e.Swap.Kept == kept })
	if i < 0 {
		return
	}
	e := es[i]
	if e.Swap.In == "" || a.lib.Find(e.Swap.In) != nil {
		to := filepath.Join(a.Store.Dir, filepath.FromSlash(kept))
		if os.MkdirAll(filepath.Dir(to), 0o755) == nil {
			os.RemoveAll(to) // at most half a copy
			move(p, to)
		}
	} else if rename(p, filepath.Join(a.lib.Dir, filepath.FromSlash(e.Swap.Out))) == nil {
		e.Undone = true
		a.Store.SaveEntry(e)
	}
}
