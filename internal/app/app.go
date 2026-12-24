// Package app turns what the user picks into safe file changes.
package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
	"github.com/fgxdu00/zzz-mod-configurator/internal/ini"
	"github.com/fgxdu00/zzz-mod-configurator/internal/keys"
	"github.com/fgxdu00/zzz-mod-configurator/internal/library"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
	"github.com/fgxdu00/zzz-mod-configurator/internal/xxmi"
)

type App struct {
	mu    sync.Mutex
	Store *store.Store
	GB    *gamebanana.Client
	XXMI  *xxmi.Home
	lib   *library.Library
	queue queue
	setup setup
	game  game
	meter meter
}

func New(s *store.Store) *App {
	a := &App{Store: s, XXMI: xxmi.At(home(s.Dir)), GB: gamebanana.New(), queue: queue{breaks: []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 5 * time.Minute, 10 * time.Minute}},
		game: game{look: xxmi.Game, press: xxmi.Press}}
	a.GB.Log = logger(filepath.Join(s.Dir, "downloads.log"))
	return a
}

// home is where XXMI and the mods go: next to the app's data folder.
func home(data string) string {
	if strings.EqualFold(filepath.Base(data), "data") {
		data = filepath.Dir(data)
	}
	return filepath.Join(data, "XXMI")
}

type FileEdit struct {
	Hash     string            `json:"hash"` // the version the user was looking at
	Values   map[string]string `json:"values"`
	Bindings map[int]string    `json:"bindings"`
	HotkeyOn map[int]bool      `json:"hotkeyOn"`
	From     string            `json:"from"` // replace the content with this backup file
}

type ModChange struct {
	Mod     string              `json:"mod"`
	Files   map[string]FileEdit `json:"files"`
	Bake    *bool               `json:"bake"`
	Hide    *bool               `json:"hide"`
	Reset   bool                `json:"reset"`
	Restore bool                `json:"restore"` // put back a look that a mod update removed
}

type FilePlan struct {
	Mod   string     `json:"mod"`
	Name  string     `json:"name"`
	File  string     `json:"file"`
	Diff  []DiffLine `json:"diff"`
	Notes []string   `json:"notes"`

	file          *library.File
	key           string
	before, after []byte
}

type Plan struct {
	Title string      `json:"title"`
	Files []*FilePlan `json:"files"`
}

var ErrNoFolder = errors.New("no mods folder chosen yet")

var errNoMods = errors.New("there is no ZZMI Mods folder at that path")

// findMods accepts the Mods folder itself or a folder above it, such as the mod manager's.
func findMods(dir string) string {
	dir = strings.Trim(strings.TrimSpace(dir), `"`)
	for _, sub := range []string{"app/XXMI/ZZMI/Mods", "XXMI/ZZMI/Mods", "ZZMI/Mods", "Mods", ""} {
		p := filepath.Join(dir, filepath.FromSlash(sub))
		st, err := os.Stat(p)
		if dir == "" || err != nil || !st.IsDir() {
			continue
		}
		if sub == "" && !strings.EqualFold(filepath.Base(p), "Mods") {
			break
		}
		return p
	}
	return ""
}

// SetFolder changes which mods the app shows.
func (a *App) SetFolder(dir string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := findMods(dir)
	if p == "" {
		return errNoMods
	}
	set, err := a.Store.Settings()
	if err != nil {
		return err
	}
	set.ModsDir = p
	if err := a.Store.SaveSettings(set); err != nil {
		return err
	}
	return a.scan()
}

func (a *App) scan() error {
	set, err := a.Store.Settings()
	if err != nil {
		return err
	}
	if set.ModsDir == "" {
		return ErrNoFolder
	}
	lib, err := library.Scan(set.ModsDir)
	if err != nil {
		return err
	}
	recs, err := a.Store.Records()
	if err != nil {
		return err
	}
	for _, m := range lib.Mods {
		m.Lost = recs[m.Key].Baked && m.Status == "open"
	}
	a.lib = lib
	return nil
}

func (a *App) Library() (*library.Library, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.scan(); err != nil {
		return nil, err
	}
	return a.lib, nil
}

// Version tells the window whether anything changed on disk since it last looked.
func (a *App) Version() (string, error) {
	set, err := a.Store.Settings()
	if err != nil {
		return "", err
	}
	if set.ModsDir == "" {
		return "", ErrNoFolder
	}
	return library.Version(set.ModsDir), nil
}

// Stop runs f when nothing is being saved or installed. If f succeeds, the app is about to
// close, and no change can start any more.
func (a *App) Stop(f func() error) error {
	if err := a.atWork(); err != nil {
		return err
	}
	a.mu.Lock()
	err := f()
	if err != nil {
		a.mu.Unlock()
	}
	return err
}

func (a *App) atWork() error {
	for _, d := range a.Downloads() {
		if d.State != "failed" && d.State != "done" && d.State != "paused" {
			return errors.New("a mod is being installed. Try again when it is ready")
		}
	}
	if a.settingUp() {
		return errors.New("the setup is still under way. Try again when it is done")
	}
	return nil
}

// Busy tells if a restart that nobody asked for would be in the way: also while the game runs, because
// the new window would open in front of it.
func (a *App) Busy() bool { return a.atWork() != nil || a.game.look().Running }

func (a *App) Mod(id string) *library.Mod {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lib == nil {
		return nil
	}
	return a.lib.Find(id)
}

// SetActive switches mods on or off the way the mod loader and FlairX do it: a folder
// whose name starts with DISABLED_ is skipped. Nothing inside the folder changes.
func (a *App) SetActive(ids []string, on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.scan(); err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		m := a.lib.Find(id)
		if m == nil {
			errs = append(errs, fmt.Errorf("%s is not in the mods folder any more", id))
			continue
		}
		if m.Active == on {
			continue
		}
		if err := a.rename(m, on); err != nil {
			errs = append(errs, err)
			continue
		}
		a.changed()
	}
	return errors.Join(append(errs, a.scan())...)
}

// SetPart switches one part of a mod on or off, with the same kind of name as a whole mod.
func (a *App) SetPart(id, part string, on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.scan(); err != nil {
		return err
	}
	m := a.lib.Find(id)
	if m == nil {
		return errors.New("that mod is not in the mods folder any more")
	}
	i := slices.IndexFunc(m.Parts, func(p library.Part) bool { return library.PartKey(p.Path) == library.PartKey(part) })
	if i < 0 {
		return errors.New("that part is not in the mod any more")
	}
	p, lost := m.Parts[i], m.Lost
	if p.On == on {
		return nil
	}
	if err := switchPart(m.Dir(), p.Path, on); err != nil {
		return fmt.Errorf("%s: %w", p.Name, err)
	}
	if m.Active {
		a.changed()
	}
	if err := a.scan(); err != nil {
		return err
	}
	// Without its baked part a mod looks as if it had lost the bake.
	recs, err := a.Store.Records()
	if err != nil {
		return err
	}
	if m = a.lib.Find(m.ID); m != nil && !lost {
		if r, ok := recs[m.Key]; ok {
			r.Baked, m.Lost = m.Status == "baked" || m.Status == "partial", false
			recs[m.Key] = r
			return a.Store.SaveRecords(recs)
		}
	}
	return nil
}

func switchPart(dir, part string, on bool) error {
	from := filepath.Join(dir, filepath.FromSlash(part))
	name := library.Clean(filepath.Base(from))
	if !on {
		name = library.OffPrefix + name
	}
	to := filepath.Join(filepath.Dir(from), name)
	if _, err := os.Lstat(to); err == nil {
		return fmt.Errorf("it cannot be switched, because there already is something named %s", name)
	}
	if err := rename(from, to); err != nil {
		return fmt.Errorf("it cannot be switched now, because another program is using its files. Try again in a moment (%w)", err)
	}
	return nil
}

func (a *App) rename(m *library.Mod, on bool) error {
	name := m.Folder()
	if !on {
		name = library.OffPrefix + name
	}
	to := filepath.Join(filepath.Dir(m.Dir()), name)
	if to == m.Dir() {
		return fmt.Errorf("%s cannot be switched on, because the whole %s folder is off", m.Name, m.Category)
	}
	if _, err := os.Lstat(to); err == nil {
		return fmt.Errorf("%s cannot be switched: there already is a folder named %s", m.Name, name)
	}
	err := rename(m.Dir(), to)
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s cannot be switched now, because another program is using its files. Try again in a moment (%w)", m.Name, err)
}

// rename tries for a moment, because Windows refuses while any file inside is open.
func rename(from, to string) (err error) {
	for range 8 {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

func (a *App) Preview(cs []ModChange) (*Plan, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.plan(cs)
}

func (a *App) plan(cs []ModChange) (*Plan, error) {
	if err := a.scan(); err != nil {
		return nil, err
	}
	p := &Plan{Files: []*FilePlan{}}
	recs, err := a.Store.Records()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, c := range cs {
		m := a.lib.Find(c.Mod)
		if m == nil {
			return nil, fmt.Errorf("%s is not in the mods folder any more", c.Mod)
		}
		if seen[m.ID] {
			return nil, fmt.Errorf("%s is listed twice", m.Name)
		}
		seen[m.ID] = true
		for rel := range c.Files {
			if m.File(rel) == nil {
				return nil, fmt.Errorf("%s is not in %s any more", rel, m.Name)
			}
		}
		for _, f := range m.Files {
			fp, err := a.planFile(m, f, c, recs[m.Key])
			if err != nil {
				return nil, fmt.Errorf("%s, %s: %w", m.Name, f.Rel, err)
			}
			if fp != nil {
				p.Files = append(p.Files, fp)
			}
		}
	}
	p.Title = title(cs, p)
	return p, nil
}

func (a *App) planFile(m *library.Mod, f *library.File, c ModChange, rec store.Record) (*FilePlan, error) {
	edit, chosen := c.Files[f.Rel]
	if chosen && edit.Hash != "" && edit.Hash != f.Hash {
		return nil, fmt.Errorf("the file changed since you opened it. Refresh and try again")
	}
	if f.Off && !chosen && !c.Reset {
		return nil, nil
	}
	before, err := os.ReadFile(f.Path())
	if err != nil {
		return nil, err
	}
	if store.Hash(before) != f.Hash {
		return nil, fmt.Errorf("the file is being changed by another program. Try again")
	}
	fp := &FilePlan{Mod: m.ID, Name: m.Name, File: f.Rel, Notes: []string{}, file: f, key: m.Key + "|" + strings.ToLower(f.Rel), before: before}
	doc := ini.Parse(before)
	if edit.From != "" {
		if !slices.Contains(OldBackups(f), edit.From) {
			return nil, fmt.Errorf("that backup does not exist")
		}
		if fp.after, err = os.ReadFile(filepath.Join(filepath.Dir(f.Path()), edit.From)); err != nil {
			return nil, err
		}
		fp.Notes = append(fp.Notes, "Replaces the config with "+edit.From+".")
	} else {
		ch := ini.Change{Values: map[string]string{}, Pin: map[string]bool{}, Bindings: edit.Bindings, HotkeyOn: edit.HotkeyOn, Bake: c.Bake, Hide: c.Hide, Reset: c.Reset}
		for k, v := range edit.Values {
			ch.Values[strings.ToLower(k)] = v
		}
		for _, k := range edit.Bindings {
			if _, err := keys.Parse(k); err != nil {
				return nil, err
			}
		}
		if c.Restore {
			yes := true
			ch.Bake = &yes
			if rec.Hidden {
				ch.Hide = &yes
			}
			for _, o := range f.Options {
				v, ok := rec.Values[strings.ToLower(library.CleanRel(f.Rel))][o.Var]
				if ok && (o.Kind == "number" || slices.Contains(o.Values, v)) {
					ch.Values[o.Var] = v
				} else if ok {
					fp.Notes = append(fp.Notes, o.Label+" no longer has the choice you had ("+v+"), so it stays as it is.")
				}
			}
		}
		baking := ch.Bake != nil && *ch.Bake
		if baking && !bakeable(f) {
			ch.Bake, baking = nil, false
		}
		for _, o := range f.Options {
			_, set := ch.Values[o.Var]
			switch {
			case baking && !set && o.ShowsMenu():
				ch.Values[o.Var] = "0"
				if o.Current != "0" {
					fp.Notes = append(fp.Notes, "Closes the in-game menu ("+o.Label+"), because its hotkey stops working.")
				}
			case baking && !set && o.Saved != "":
				ch.Values[o.Var] = o.Saved
			case !baking && set && o.Persist && o.Saved != "" && o.Saved != ch.Values[o.Var]:
				ch.Pin[o.Var] = true
				fp.Notes = append(fp.Notes, o.Label+" will always start with your choice. Its hotkey still works, but the game no longer remembers it.")
			}
		}
		var backup *ini.Doc
		if f.Baked == "zzbm" {
			backup = f.Backup()
			if ch.Bake != nil && !*ch.Bake && backup == nil {
				fp.Notes = append(fp.Notes, "ZZ Bind Manager's backup is missing, so its bake is undone from the notes in the file. Check the hotkeys afterwards.")
			}
		}
		if err := doc.Apply(ch, backup); err != nil {
			return nil, err
		}
		fp.after = doc.Bytes()
		if err := recoverable(before, fp.after, f.Baked == "zzbm"); err != nil {
			return nil, err
		}
	}
	if string(fp.after) == string(before) {
		return nil, nil
	}
	fp.Diff = Diff(string(before), string(fp.after))
	return fp, nil
}

// bakeable is false for files with nothing to lock and for files that are fully baked.
func bakeable(f *library.File) bool {
	if f.Baked != "" {
		return len(f.LeftoverOn) > 0 || slices.ContainsFunc(f.Options, func(o library.Option) bool { return o.Persist })
	}
	return len(f.Options) > 0 || len(f.Hotkeys) > 0
}

// recoverable is a safety net: the original file must still be readable from the new one.
func recoverable(before, after []byte, zzbm bool) error {
	if zzbm {
		return nil // these are recovered from the history copy
	}
	orig := func(b []byte) string {
		d := ini.Parse(b)
		_ = d.Apply(ini.Change{Reset: true}, nil)
		return string(d.Bytes())
	}
	if orig(before) != orig(after) {
		return fmt.Errorf("this change could not be undone later, so nothing was saved")
	}
	return nil
}

func title(cs []ModChange, p *Plan) string {
	what := "Changed"
	if len(cs) > 0 {
		c := cs[0]
		switch {
		case c.Restore:
			what = "Restored look of"
		case c.Reset:
			what = "Reset"
		case c.Bake != nil && *c.Bake:
			what = "Baked"
		case c.Bake != nil:
			what = "Unbaked"
		case c.Hide != nil && *c.Hide:
			what = "Hid \"Created by\" in"
		case c.Hide != nil:
			what = "Showed \"Created by\" in"
		}
	}
	names := []string{}
	for _, f := range p.Files {
		if !slices.Contains(names, f.Name) {
			names = append(names, f.Name)
		}
	}
	if len(names) == 1 {
		return what + " " + names[0]
	}
	return fmt.Sprintf("%s %d mods", what, len(names))
}

// Apply saves the change. Copies of the old files are on disk before the first write.
func (a *App) Apply(cs []ModChange) (*Plan, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, err := a.plan(cs)
	if err != nil {
		return nil, err
	}
	if len(p.Files) == 0 {
		return p, nil
	}
	if err := a.write(p.Title, p.Files); err != nil {
		return nil, err
	}
	return p, a.remember(p.Files)
}

func (a *App) write(title string, files []*FilePlan) error {
	e := &store.Entry{Title: title}
	for _, f := range files {
		if err := a.inside(f.file.Path()); err != nil {
			return err
		}
		h, err := a.Store.Keep(f.before)
		if err != nil {
			return fmt.Errorf("the backup could not be saved, so nothing was changed: %w", err)
		}
		e.Files = append(e.Files, store.Snapshot{Key: f.key, Path: f.Mod + "/" + f.File, Before: h, After: store.Hash(f.after)})
	}
	if err := a.Store.SaveEntry(e); err != nil {
		return fmt.Errorf("the history could not be saved, so nothing was changed: %w", err)
	}
	for i, f := range files {
		err := put(f.file.Path(), f.before, f.after)
		if err == nil {
			continue
		}
		for _, g := range files[:i] {
			err = errors.Join(err, put(g.file.Path(), g.after, g.before))
		}
		e.Undone = true
		return errors.Join(fmt.Errorf("%s could not be saved, so everything was put back: %w", f.File, err), a.Store.SaveEntry(e))
	}
	if len(files) > 0 {
		a.changed()
	}
	return nil
}

// put replaces a file's content if it still is what we expect, and checks the result.
func put(path string, expect, data []byte) error {
	now, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(now) != string(expect) {
		return fmt.Errorf("the file changed in the meantime")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		if now, err = os.ReadFile(path); err == nil && string(now) != string(data) {
			err = fmt.Errorf("the saved file does not match")
		}
	}
	if err != nil {
		return errors.Join(err, os.WriteFile(path, expect, 0o644))
	}
	return nil
}

// inside makes sure only .ini files inside the mods folder are ever written.
func (a *App) inside(p string) error {
	root, err := filepath.EvalSymlinks(a.lib.Dir)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || !strings.EqualFold(filepath.Ext(real), ".ini") {
		return fmt.Errorf("%s is outside the mods folder", p)
	}
	return nil
}

// remember notes each changed mod's look, so it can be put back after an update.
func (a *App) remember(files []*FilePlan) error {
	if err := a.scan(); err != nil {
		return err
	}
	recs, err := a.Store.Records()
	if err != nil {
		return err
	}
	for _, fp := range files {
		m := a.lib.Find(fp.Mod)
		if m == nil {
			continue
		}
		r := store.Record{Baked: m.Status == "baked" || m.Status == "partial", Values: map[string]map[string]string{}}
		for _, f := range m.Files {
			r.Hidden = r.Hidden || f.Hidden > 0
			vals := map[string]string{}
			for _, o := range f.Options {
				vals[o.Var] = o.Current
			}
			if len(vals) > 0 {
				k := strings.ToLower(library.CleanRel(f.Rel))
				if _, twice := r.Values[k]; !twice || !f.Off {
					r.Values[k] = vals
				}
			}
		}
		recs[m.Key] = r
		m.Lost = false
	}
	return a.Store.SaveRecords(recs)
}

var ErrChanged = errors.New("this file was changed again after that")

// Undo puts the files of one history entry back. The undo itself is in the history too.
func (a *App) Undo(id string, force bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.scan(); err != nil {
		return err
	}
	e, err := a.Store.Entry(id)
	if err != nil {
		return err
	}
	if e.Undone {
		return fmt.Errorf("that is undone already")
	}
	if e.Swap != nil {
		return a.undoSwap(e)
	}
	if len(e.Pictures) > 0 {
		return a.undoPictures(e, force)
	}
	var files []*FilePlan
	for _, s := range e.Files {
		modKey, rel, _ := strings.Cut(s.Key, "|")
		m := a.lib.Find(modKey)
		if m == nil || m.File(rel) == nil {
			return fmt.Errorf("%s is not in the mods folder any more", s.Path)
		}
		f := m.File(rel)
		if f.Hash == s.Before {
			continue
		}
		if f.Hash != s.After && !force {
			return fmt.Errorf("%s: %w", s.Path, ErrChanged)
		}
		old, err := a.Store.Blob(s.Before)
		if err != nil {
			return err
		}
		now, err := os.ReadFile(f.Path())
		if err != nil {
			return err
		}
		files = append(files, &FilePlan{Mod: m.ID, Name: m.Name, File: f.Rel, file: f, key: s.Key, before: now, after: old})
	}
	if len(files) > 0 {
		if err := a.write("Undid: "+strings.TrimPrefix(e.Title, "Undid: "), files); err != nil {
			return err
		}
	}
	e.Undone = true
	return errors.Join(a.Store.SaveEntry(e), a.remember(files))
}

func (a *App) Conflicts() ([]library.Issue, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.scan(); err != nil {
		return nil, err
	}
	return a.lib.Conflicts(), nil
}

func (a *App) CheckKeys(combo, mod string) ([]string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lib == nil {
		return nil, ErrNoFolder
	}
	return a.lib.Check(combo, mod)
}

func (a *App) FreeKeys() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lib == nil {
		return []string{}
	}
	return a.lib.Free(8)
}

// OldBackups lists older copies of a config that other tools left next to it.
func OldBackups(f *library.File) []string {
	out := []string{}
	base := strings.ToLower(filepath.Base(f.Path()))
	es, _ := os.ReadDir(filepath.Dir(f.Path()))
	for _, e := range es {
		n := strings.ToLower(e.Name())
		if e.Type().IsRegular() && strings.HasPrefix(n, base) && n != base && (strings.HasSuffix(n, ".bak") || strings.HasSuffix(n, ".msk")) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) SavePreset(mod string, p store.Preset) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("give the preset a name")
	}
	all, err := a.Store.Presets()
	if err != nil {
		return err
	}
	k := library.ModKey(mod)
	list := slices.DeleteFunc(all[k], func(o store.Preset) bool { return strings.EqualFold(o.Name, p.Name) })
	all[k] = append(list, p)
	return a.Store.SavePresets(all)
}

func (a *App) DeletePreset(mod, name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	all, err := a.Store.Presets()
	if err != nil {
		return err
	}
	k := library.ModKey(mod)
	all[k] = slices.DeleteFunc(all[k], func(o store.Preset) bool { return o.Name == name })
	return a.Store.SavePresets(all)
}
