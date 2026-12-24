package app

import (
	"cmp"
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
	State    string   `json:"state"` // waiting, downloading, paused, unpacking, done, failed
	Got      int64    `json:"got"`
	Total    int64    `json:"total"`
	Error    string   `json:"error,omitempty"`
	Key      string   `json:"key,omitempty"` // the installed mod
	On       bool     `json:"on"`
	Update   bool     `json:"update"`
	Again    bool     `json:"again"`
	Entry    string   `json:"entry,omitempty"` // in the history
	LeftOut  []string `json:"leftOut,omitempty"`
	Picture  string   `json:"picture,omitempty"`
	Adult    bool     `json:"adult"`
	Size     int64    `json:"size"`          // of all its files
	Written  int64    `json:"written"`       // to the disk, unpacked files included
	Told     bool     `json:"told"`          // the user knows that it is done
	Quiet    int      `json:"quiet"`         // seconds without data while it downloads
	Retry    int      `json:"retry"`         // seconds until the next try, while it waits for the server
	Old      string   `json:"old,omitempty"` // the key of the installed mod that it replaces

	want   InstallRequest
	stop   context.CancelFunc
	paused bool          // the user wants it to pause
	moved  time.Time     // the last data
	next   time.Time     // the next try
	wake   chan struct{} // closed to try right now
	turn   chan struct{} // closed when it may load; nil if it does not wait for that
	cut    func()        // stops it so that another one can go first
	gives  bool          // it was stopped for that
	fresh  bool          // what is loaded has to go, and it starts over
}

type queue struct {
	mu     sync.Mutex
	next   int
	list   []*Download
	busy   *Download       // the one that loads. There is only one at a time.
	breaks []time.Duration // before each new try, when GameBanana does not answer

	closing bool           // the app is about to end, and the downloads go on next time
	active  sync.WaitGroup // installs from GameBanana that are not at rest

	adding map[string]*incoming
}

func (q *queue) change(f func()) { q.mu.Lock(); defer q.mu.Unlock(); f() }

func (a *App) Downloads() []Download {
	a.queue.mu.Lock()
	defer a.queue.mu.Unlock()
	out := []Download{}
	for _, d := range a.queue.list {
		c := *d
		if d.State == "downloading" && !d.moved.IsZero() {
			c.Quiet = int(time.Since(d.moved).Seconds())
		}
		if d.State == "waiting" && !d.next.IsZero() {
			c.Retry = max(1, int(time.Until(d.next).Seconds()+0.5))
		}
		out = append(out, c)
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
	d := q.add(r)
	a.start(d)
	out := *d
	return &out, a.saveQueue()
}

func (q *queue) add(r InstallRequest) *Download {
	q.next++
	d := &Download{ID: q.next, Mod: r.Mod, Name: r.Name, Category: r.Category, State: "paused", On: r.On, Update: r.Replace != "", Again: r.Again && r.Replace != "", Old: replaced(r), want: r, stop: func() {}}
	q.list = append(q.list, d)
	return d
}

func replaced(r InstallRequest) string {
	if r.Replace == "" {
		return ""
	}
	return library.ModKey(r.Replace)
}

// start lets a download run. The caller holds the lock of the queue.
func (a *App) start(d *Download) {
	ctx, stop := context.WithCancel(context.Background())
	d.State, d.Error, d.paused, d.stop = "waiting", "", false, stop
	a.queue.active.Add(1)
	go func() {
		defer a.queue.active.Done()
		defer stop()
		a.show(ctx, d)
		a.run(ctx, d, func(ctx context.Context, set func(func())) error { return a.install(ctx, d, set) })
		a.queue.change(func() { a.saveQueue() })
	}()
}

// show gets the picture early, for a download that waits.
func (a *App) show(ctx context.Context, d *Download) {
	if mod, err := a.GB.Mod(ctx, d.want.Mod, false); err == nil {
		a.queue.change(func() { d.look(mod) })
	}
}

func (d *Download) look(mod *gamebanana.Mod) {
	d.Adult = mod.Adult
	if len(mod.Pictures) > 0 {
		d.Picture = cmp.Or(mod.Pictures[0].Small, mod.Pictures[0].Large)
	}
}

// saveQueue writes down what is not done yet. The caller holds the lock of the queue.
func (a *App) saveQueue() error {
	if a.queue.closing {
		return nil
	}
	list := []store.Queued{}
	for _, d := range a.queue.list {
		if w := d.want; d.Mod > 0 && d.State != "done" && d.State != "failed" {
			list = append(list, store.Queued{Mod: w.Mod, Files: w.Files, Name: w.Name, Category: w.Category, On: w.On, Replace: w.Replace, Again: w.Again, Paused: d.paused || d.State == "paused"})
		}
	}
	return a.Store.SaveQueue(list)
}

// GoOn takes up the downloads that were not done when the app was closed.
func (a *App) GoOn() error {
	list, err := a.Store.Queue()
	if err != nil {
		return err
	}
	a.queue.change(func() {
		for _, w := range list {
			d := a.queue.add(InstallRequest{Mod: w.Mod, Files: w.Files, Name: w.Name, Category: w.Category, On: w.On, Replace: w.Replace, Again: w.Again})
			if !w.Paused {
				a.start(d)
			}
		}
	})
	return nil
}

// Close stops the downloads so that they can go on at the next start.
func (a *App) Close() {
	a.queue.change(func() {
		a.saveQueue()
		a.queue.closing = true
		for _, d := range a.queue.list {
			d.stop()
		}
	})
	done := make(chan struct{})
	go func() { a.queue.active.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

// Pause stops a download and keeps what is there. With an ID of 0 it does so with all.
func (a *App) Pause(id int) error {
	var err error
	a.queue.change(func() {
		for _, d := range a.queue.list {
			if d.ID != id && id != 0 || d.Mod < 0 || d.State != "waiting" && d.State != "downloading" {
				continue
			}
			d.paused = true
			d.stop()
		}
		err = a.saveQueue()
	})
	return err
}

// Resume lets paused downloads go on.
func (a *App) Resume(id int) error {
	var err error
	a.queue.change(func() {
		for _, d := range a.queue.list {
			if (d.ID == id || id == 0) && d.State == "paused" {
				a.start(d)
			}
		}
		err = a.saveQueue()
	})
	return err
}

// Tell notes that the user saw that an install is done.
func (a *App) Tell(id int) {
	a.queue.change(func() {
		for _, d := range a.queue.list {
			if d.ID == id {
				d.Told = true
			}
		}
	})
}

// ClearDone takes everything that is done or failed off the list.
func (a *App) ClearDone() {
	a.queue.change(func() {
		a.queue.list = slices.DeleteFunc(a.queue.list, func(d *Download) bool { return d.State == "done" || d.State == "failed" })
	})
}

// Want says if a mod is to be enabled once it is installed.
func (a *App) Want(id int, on bool) error {
	q := &a.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, d := range q.list {
		if d.ID == id && d.State != "done" {
			d.On, d.want.On = on, on
			return a.saveQueue()
		}
	}
	return errors.New("that install is done already")
}

// StartOver throws away what is loaded and loads it again. The download keeps its place.
func (a *App) StartOver(id int) error {
	failed := false
	err := errors.New("that download cannot start over now")
	a.queue.change(func() {
		for _, d := range a.queue.list {
			if d.ID != id || d.Mod < 0 {
				continue
			}
			switch d.State {
			case "failed":
				a.discard(d)
				failed = true
			case "paused":
				d.fresh = true
				a.start(d)
			case "waiting":
				d.fresh = true
				if d.wake != nil {
					close(d.wake)
					d.wake = nil
				}
			case "downloading":
				if d.cut == nil || d.paused {
					return
				}
				d.fresh, d.gives = true, true
				d.cut()
			default:
				return
			}
			d.Got, d.Written = 0, 0
			err = a.saveQueue()
		}
	})
	if failed {
		_, err = a.Retry(id)
	}
	return err
}

// discard deletes what is loaded for d. Only archives from GameBanana are there, no mods.
func (a *App) discard(d *Download) {
	for _, f := range d.want.Files {
		gamebanana.Discard(a.partFile(f))
	}
}

// Drop cancels a running install, or takes a finished one off the list.
func (a *App) Drop(id int) {
	a.queue.change(func() {
		a.queue.list = slices.DeleteFunc(a.queue.list, func(d *Download) bool {
			if d.ID == id {
				d.stop()
				if d.State == "paused" || d.State == "failed" || !d.next.IsZero() {
					a.discard(d)
				}
				d.paused = false
			}
			return d.ID == id
		})
		a.saveQueue()
	})
}

func (a *App) Retry(id int) (*Download, error) {
	var r *InstallRequest
	var now *Download // it waits for its next try anyway
	a.queue.change(func() {
		for _, d := range a.queue.list {
			if d.ID == id && d.State == "failed" {
				r = &d.want
			}
			if d.ID == id && d.State == "done" && d.Mod > 0 { // it was removed since then
				r = &InstallRequest{Mod: d.Mod, Files: d.want.Files, Name: d.Name, Category: d.Category, On: d.On}
			}
			if d.ID == id && d.wake != nil {
				close(d.wake)
				c := *d
				d.wake, now = nil, &c
			}
		}
	})
	if now != nil {
		return now, nil
	}
	if r == nil {
		return nil, errors.New("that install is not on the list any more")
	}
	return a.Install(*r)
}

// begin lets the first download that waits for its turn begin, if none is loading. The caller holds
// the lock of the queue.
func (q *queue) begin() {
	if q.busy != nil {
		return
	}
	for _, d := range q.list {
		if d.turn != nil {
			q.busy = d
			close(d.turn)
			d.turn = nil
			return
		}
	}
}

// wait returns true when it is the turn of d. Then free has to be called at the end. Mods from the
// user's own files do not load anything, so they do not wait.
func (q *queue) wait(ctx context.Context, d *Download) bool {
	if d.Mod < 0 {
		return true
	}
	turn := make(chan struct{})
	q.change(func() { d.turn = turn; q.begin() })
	select {
	case <-turn:
		return true
	case <-ctx.Done():
		q.change(func() { d.turn = nil; q.free(d) })
		return false
	}
}

func (q *queue) free(d *Download) {
	if q.busy == d {
		q.busy = nil
	}
	q.begin()
}

// Move puts a download right before another one, or at the end if before is 0. If it is now ahead of
// the one that loads, that one stops, keeps what it has and goes on later.
func (a *App) Move(id, before int) error {
	q := &a.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.IndexFunc(q.list, func(d *Download) bool { return d.ID == id })
	if i < 0 {
		return errors.New("that download is not on the list any more")
	}
	if id == before {
		return nil
	}
	d := q.list[i]
	q.list = slices.Delete(q.list, i, i+1)
	to := slices.IndexFunc(q.list, func(d *Download) bool { return d.ID == before })
	if to < 0 {
		to = len(q.list)
	}
	q.list = slices.Insert(q.list, to, d)
	if b := q.busy; b != nil && b.State == "downloading" && b.cut != nil {
		first := slices.IndexFunc(q.list, func(d *Download) bool { return d.turn != nil })
		if first >= 0 && first < slices.Index(q.list, b) && (q.list[first] == d || b == d) {
			b.gives = true
			b.cut()
		}
	}
	return a.saveQueue()
}

// partFile is where a file is until it is unpacked.
func (a *App) partFile(id int) string {
	return filepath.Join(a.Store.Dir, "downloads", strconv.Itoa(id)+".part")
}

// run waits for its turn and then does the work.
func (a *App) run(ctx context.Context, d *Download, work func(ctx context.Context, set func(func())) error) {
	a.meter.start()
	set := func(f func()) { a.queue.change(f) }
	rest := func() {
		if d.paused || a.queue.closing {
			d.State = "paused"
		}
	}
	var err error
	mine := false // it is still its turn
	for try := 0; ; try++ {
		if !mine && !a.queue.wait(ctx, d) {
			set(rest)
			return
		}
		now, cut := context.WithCancel(ctx)
		set(func() { d.cut = cut })
		err = work(now, set)
		cut()
		again := false
		set(func() {
			again = d.gives && err != nil && ctx.Err() == nil
			if d.gives, d.cut = false, nil; again {
				d.State = "waiting"
			}
			if mine = again && d.fresh; !mine {
				a.queue.free(d)
			}
		})
		if again {
			try--
			continue
		}
		// GameBanana has breaks. Others get their turn while this one waits.
		if d.Mod < 0 || ctx.Err() != nil || try >= len(a.queue.breaks) || !gamebanana.Passing(err) {
			break
		}
		wake := make(chan struct{})
		set(func() { d.State, d.next, d.wake = "waiting", time.Now().Add(a.queue.breaks[try]), wake })
		select {
		case <-time.After(a.queue.breaks[try]):
		case <-wake:
			try = -1
		case <-ctx.Done():
		}
		set(func() { d.next, d.wake = time.Time{}, nil })
	}
	set(func() {
		if err != nil && ctx.Err() != nil && (d.paused || a.queue.closing) {
			rest()
			return
		}
		if d.State = "done"; err != nil {
			d.State, d.Error = "failed", err.Error()
		}
	})
}

func (a *App) install(ctx context.Context, d *Download, set func(func())) error {
	set(func() {
		d.State, d.moved = "downloading", time.Now()
		if d.fresh {
			d.fresh = false
			a.discard(d)
		}
	})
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
	set(func() { d.look(mod); d.Size = total })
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
		p := a.partFile(f.ID)
		last := gamebanana.Have(f, p)
		set(func() { d.Got, d.Total, d.Written, d.moved = before+last, total, before+last, time.Now() })
		archives = append(archives, unpack.Archive{Path: p, Name: strings.TrimSuffix(f.Name, filepath.Ext(f.Name))})
		err := a.GB.Download(ctx, f, p, opts.DownloadConnections(), func(got, all int64) {
			set(func() {
				if n := got - last; n > 0 {
					a.meter.net.Add(n)
					a.meter.disk.Add(n)
				}
				last, d.moved = got, time.Now()
				d.Got, d.Total, d.Written = before+got, max(total, before+all), before+got
			})
		})
		if err != nil {
			keep := false
			set(func() { keep = d.paused || d.gives || a.queue.closing })
			if ctx.Err() != nil && !keep {
				remove(archives)
			}
			return err
		}
		before += f.Size
	}
	loaded, stopped := int64(0), false
	set(func() {
		if stopped = ctx.Err() != nil && (d.paused || d.gives || a.queue.closing); !stopped {
			d.State, d.Got, d.Total, loaded = "unpacking", 0, 0, d.Written
		}
	})
	if stopped {
		return ctx.Err()
	}
	tmp, err := os.MkdirTemp(work, "unpack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	res, err := unpack.Mod(ctx, archives, tmp, func(n int64) {
		set(func() {
			a.meter.disk.Add(max(0, n-d.Got))
			d.Got, d.Written = n, loaded+n
		})
	})
	remove(archives) // unpacked, or of no use
	if err != nil {
		return err
	}
	set(func() { d.LeftOut = res.LeftOut })
	err = a.place(ctx, d, tmp, func(old *library.Mod) error {
		oldDir := ""
		if old != nil {
			oldDir = old.Dir()
		}
		// The preview belongs to the version. The old one only stays if the new one can't be loaded.
		files, err := a.pictures(ctx, mod.Pictures)
		if old == nil || err == nil && len(files) > 0 || !keepPictures(oldDir, tmp) {
			if err := savePictures(tmp, files); err != nil {
				return err
			}
		}
		return writeMeta(tmp, oldDir, mod, d.want.Files, time.Now())
	}, set)
	if err == nil {
		what := "installed"
		if d.Again {
			what = "reinstalled"
		} else if d.Update {
			what = "updated"
		}
		a.saw(visit(mod, what)) // the mod is installed, with or without this note
	}
	return err
}

func remove(list []unpack.Archive) {
	for _, a := range list {
		gamebanana.Discard(a.Path)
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
		a.mu.Lock()
		old = a.toReplace(r.Replace)
		a.mu.Unlock()
		if old == nil {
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
	set(func() { r.On = d.want.On }) // the user may have changed it in the meantime
	category, name, on := r.Category, r.Name, r.On
	swap := &store.Swap{}
	title := "Installed "
	if old != nil {
		if old = a.toReplace(r.Replace); old == nil {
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
	if old != nil {
		a.dropIfOff(e)
	}
	set(func() { d.Key, d.Name, d.Category, d.On, d.Entry = library.ModKey(swap.In), name, category, on, e.ID })
	if on {
		a.changed()
	}
	return a.scan()
}

// toReplace finds a mod also if it was switched on or off since, which changes its folder name. The
// caller holds the lock.
func (a *App) toReplace(id string) *library.Mod {
	if m := a.lib.Find(id); m != nil {
		return m
	}
	for _, m := range a.lib.Mods {
		if library.ModKey(m.ID) == library.ModKey(id) {
			return m
		}
	}
	return nil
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
	if m.Active {
		a.changed()
	}
	a.dropIfOff(e)
	return e, a.scan()
}

// dropIfOff deletes the folder that went out if the user wants no backups of mods. It goes out as a
// whole first, so a folder that is in use is never half deleted. The entry loses its ID when it is gone.
func (a *App) dropIfOff(e *store.Entry) {
	set, err := a.Store.Settings()
	if err != nil || !set.NoModBackups {
		return
	}
	kept := filepath.Join(a.Store.Dir, filepath.FromSlash(e.Swap.Kept))
	if a.forget([]Backup{{ID: e.ID, kept: kept}}) == nil { // else it stays on the list of backups
		e.ID = ""
	}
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
	a.changed()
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

// keepPictures takes the pictures of the version that is replaced.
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
	wanted := map[string]bool{} // by downloads that go on
	list, _ := a.Store.Queue()
	for _, w := range list {
		for _, f := range w.Files {
			wanted[strconv.Itoa(f)] = true
		}
	}
	for _, e := range es {
		if i, err := e.Info(); err == nil && (e.IsDir() || time.Since(i.ModTime()) > 3*24*time.Hour && !wanted[strings.SplitN(e.Name(), ".", 2)[0]]) {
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
