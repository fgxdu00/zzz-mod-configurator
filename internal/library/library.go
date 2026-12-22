// Package library reads the whole mods folder and works out what every mod offers.
package library

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fgxdu00/zzz-mod-configurator/internal/ini"
	"github.com/fgxdu00/zzz-mod-configurator/internal/keys"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

type Option struct {
	Var     string   `json:"var"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"` // "choice" or "number"
	Values  []string `json:"values"`
	Value   string   `json:"value"`           // start value written in the config
	Saved   string   `json:"saved,omitempty"` // what the game saved last time
	Current string   `json:"current"`         // what the game shows
	Menu    bool     `json:"menu"`            // shows or moves an in-game menu, not part of the look
	Line    int      `json:"line"`
	Persist bool     `json:"persist"`
}

type Binding struct {
	Line  int    `json:"line"`
	Kind  string `json:"kind"`
	Raw   string `json:"raw"`
	Label string `json:"label"`
	Error string `json:"error,omitempty"`
}

type Hotkey struct {
	Line      int       `json:"line"`
	Section   string    `json:"section"`
	Label     string    `json:"label"`
	On        bool      `json:"on"`
	Type      string    `json:"type"`
	Condition string    `json:"condition"`
	Bindings  []Binding `json:"bindings"`
	Vars      []string  `json:"vars"`
}

type File struct {
	Rel        string   `json:"rel"` // inside the mod folder
	Hash       string   `json:"hash"`
	Off        bool     `json:"off"`   // switched off by its author or by another tool
	Baked      string   `json:"baked"` // "", "app" or "zzbm"
	Edited     bool     `json:"edited"`
	Options    []Option `json:"options"`
	Hotkeys    []Hotkey `json:"hotkeys"`
	Credits    []string `json:"credits"` // "Created by" texts still shown
	Hidden     int      `json:"hidden"`  // messages this app hid
	OldBackup  bool     `json:"oldBackup"`
	Missing    []string `json:"missing"`
	LeftoverOn []string `json:"leftoverOn"` // baked, but the game can still restore old values

	path  string
	doc   *ini.Doc
	model *ini.Model
}

type Mod struct {
	ID       string  `json:"id"`  // Category/Folder as it is on disk
	Key      string  `json:"key"` // the same without the DISABLED_ prefix, lower case
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Active   bool    `json:"active"`
	Author   string  `json:"author"`
	URL      string  `json:"url"`
	NSFW     bool    `json:"nsfw"`
	Image    bool    `json:"image"`
	ImageVer string  `json:"imageVersion"` // changes when the picture does
	Status   string  `json:"status"`       // baked, partial, open, none
	Lost     bool    `json:"lost"`         // was baked by this app, but an update replaced the file
	Files    []*File `json:"files"`
	Parts    []Part  `json:"parts"` // none if the mod is in one piece

	Added   time.Time `json:"added"`
	Changed time.Time `json:"changed"` // the newest config, or the update date from the mod manager
	Updated string    `json:"updated"` // the day the mod manager or this app installed this version
	Posted  int64     `json:"posted"`  // when that version was posted, if this app installed it
	Picked  []int     `json:"picked"`  // the files of its page that it was made from, if this app installed it

	dir string
}

type Library struct {
	Dir   string // the Mods folder
	Mods  []*Mod
	Saved map[string]string // contents of d3dx_user.ini
}

var (
	reDisabled = regexp.MustCompile(`(?i)^DISABLED[_ ]*`)
	reMenuVar  = regexp.MustCompile(`(?i)menu|help|gui\b|hud|^toggles$|scale$|_lock$|^lock$|^m?[xyzw]$|^swapkey\d+_`)
	reMenuShow = regexp.MustCompile(`(?i)menu|help|gui\b|hud|^toggles$`)
)

// OffPrefix at the start of a folder name makes the mod loader skip the folder.
const OffPrefix = "DISABLED_"

// Clean takes the prefix of a disabled folder away.
func Clean(folder string) string { return reDisabled.ReplaceAllString(folder, "") }

func ModKey(id string) string {
	cat, name, _ := strings.Cut(id, "/")
	return strings.ToLower(cat + "/" + Clean(name))
}

func text(b string) string { return strings.ToValidUTF8(b, "?") }

// Scan reads the mods folder. It only reads.
func Scan(dir string) (*Library, error) {
	lib := &Library{Dir: dir, Mods: []*Mod{}, Saved: loadSaved(filepath.Join(filepath.Dir(dir), "d3dx_user.ini"))}
	cats, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("the mods folder cannot be read: %w", err)
	}
	for _, c := range cats {
		if !c.IsDir() {
			continue
		}
		mods, err := os.ReadDir(filepath.Join(dir, c.Name()))
		if err != nil {
			continue
		}
		for _, e := range mods {
			if !e.IsDir() || strings.HasPrefix(e.Name(), OffPrefix+"zmc-") { // being moved by this app
				continue
			}
			m := lib.readMod(c.Name(), e.Name())
			if len(m.Files) > 0 {
				lib.Mods = append(lib.Mods, m)
			}
		}
	}
	sort.SliceStable(lib.Mods, func(i, j int) bool {
		a, b := lib.Mods[i], lib.Mods[j]
		if a.Category != b.Category {
			return strings.ToLower(a.Category) < strings.ToLower(b.Category)
		}
		if a.Active != b.Active {
			return a.Active
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return lib, nil
}

// Version changes whenever something the app shows changes on disk: a mod is added,
// removed, renamed or edited, gets another picture, or the game saves new values.
func Version(dir string) string {
	h := fnv.New64a()
	add := func(p string, e fs.DirEntry) {
		if i, err := e.Info(); err == nil && !e.IsDir() {
			fmt.Fprintln(h, p, i.Size(), i.ModTime().UnixNano())
		} else {
			fmt.Fprintln(h, p)
		}
	}
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil {
			add(p, e)
		}
		return nil
	})
	if st, err := os.Stat(filepath.Join(filepath.Dir(dir), "d3dx_user.ini")); err == nil {
		add("d3dx_user.ini", fs.FileInfoToDirEntry(st))
	}
	return strconv.FormatUint(h.Sum64(), 36)
}

func (lib *Library) readMod(cat, folder string) *Mod {
	m := &Mod{
		ID: cat + "/" + folder, Key: ModKey(cat + "/" + folder), Name: text(Clean(folder)), Category: cat,
		Active: !reDisabled.MatchString(folder) && !reDisabled.MatchString(cat),
		dir:    filepath.Join(lib.Dir, cat, folder), Files: []*File{},
	}
	var meta struct {
		Author, URL            string
		IsNSFW                 bool
		DateAdded, DateUpdated string
		GBUpdated              int64
		GBFiles                []int
	}
	if b, err := os.ReadFile(filepath.Join(m.dir, "mod.json")); err == nil && json.Unmarshal(b, &meta) == nil {
		m.Author, m.NSFW = meta.Author, meta.IsNSFW
		if strings.HasPrefix(meta.URL, "https://") {
			m.URL = meta.URL
		}
	}
	m.Updated, m.Posted, m.Picked = meta.DateUpdated, meta.GBUpdated, meta.GBFiles
	m.dates(meta.DateAdded, meta.DateUpdated)
	if p := m.ImagePath(); p != "" {
		m.Image = true
		if st, err := os.Stat(p); err == nil {
			m.ImageVer = fmt.Sprintf("%s-%x-%x", filepath.Base(p), st.ModTime().UnixNano(), st.Size())
		}
	}
	filepath.WalkDir(m.dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(p), ".ini") && !strings.EqualFold(e.Name(), "desktop.ini") {
			if f := readFile(m.dir, p); f != nil {
				m.Files = append(m.Files, f)
				if i, err := e.Info(); err == nil && i.ModTime().After(m.Changed) {
					m.Changed = i.ModTime()
				}
			}
		}
		return nil
	})
	for _, f := range m.Files {
		lib.describe(m, f)
	}
	m.Status, m.Parts = status(m), parts(m.Files)
	return m
}

// dates prefers the days the mod manager wrote down, and takes the time of day from the
// folder if it is from the same day.
func (m *Mod) dates(added, updated string) {
	if st, err := os.Stat(m.dir); err == nil {
		m.Added = created(st)
	}
	if t, err := time.ParseInLocation(time.DateOnly, added, time.Local); err == nil && m.Added.Local().Format(time.DateOnly) != added {
		m.Added = t
	}
	if t, err := time.ParseInLocation(time.DateOnly, updated, time.Local); err == nil {
		m.Changed = t
	}
}

func readFile(root, p string) *File {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	rel, _ := filepath.Rel(root, p)
	f := &File{
		Rel: filepath.ToSlash(rel), Hash: store.Hash(b), path: p, doc: ini.Parse(b),
		Options: []Option{}, Hotkeys: []Hotkey{}, Credits: []string{}, Missing: []string{}, LeftoverOn: []string{},
	}
	for _, part := range strings.Split(f.Rel, "/") {
		f.Off = f.Off || off(part)
	}
	f.model = f.doc.Model()
	f.Edited = f.doc.Edited()
	switch {
	case f.doc.ZZBMHeader != "":
		f.Baked = "zzbm"
	case f.doc.Baked:
		f.Baked = "app"
	}
	return f
}

func status(m *Mod) string {
	open, baked, any := 0, 0, 0
	for _, f := range m.Files {
		if f.Off || len(f.Hotkeys) == 0 && len(f.Options) == 0 {
			continue
		}
		any++
		if f.Baked != "" {
			baked++
		} else {
			open++
		}
	}
	switch {
	case any == 0:
		return "none"
	case open == 0:
		return "baked"
	case baked == 0:
		return "open"
	}
	return "partial"
}

// Backup finds the copy ZZ Bind Manager made before it baked a file.
func (f *File) Backup() *ini.Doc {
	want := strings.ToLower(filepath.Base(f.path)) + ".zzbm.bak"
	es, err := os.ReadDir(filepath.Dir(f.path))
	if err != nil {
		return nil
	}
	for _, e := range es {
		if strings.ToLower(e.Name()) == want {
			if b, err := os.ReadFile(filepath.Join(filepath.Dir(f.path), e.Name())); err == nil {
				return ini.Parse(b)
			}
		}
	}
	return nil
}

func (f *File) Path() string  { return f.path }
func (f *File) Doc() *ini.Doc { return f.doc }

func (lib *Library) describe(m *Mod, f *File) {
	remembered := map[string]bool{} // variables the mod's author wanted the game to save
	if f.Baked == "zzbm" {
		if b := f.Backup(); b != nil {
			f.OldBackup = true
			for _, v := range b.Model().Vars {
				remembered[strings.ToLower(v.Name)] = v.Persist
			}
		}
	}
	cycles := map[string][]string{}
	keyed := map[string]bool{}
	for _, k := range f.model.Keys {
		h := Hotkey{
			Line: k.Line, Section: text(k.Section), Label: label(trimKey(k.Section)), On: k.State == ini.Live,
			Type: k.Type, Condition: text(k.Condition), Bindings: []Binding{}, Vars: []string{},
		}
		for _, b := range k.Bindings {
			c, err := keys.Parse(b.Keys)
			x := Binding{Line: b.Line, Kind: b.Kind, Raw: text(b.Keys), Label: c.String()}
			if err != nil {
				x.Error, x.Label = err.Error(), text(b.Keys)
			}
			h.Bindings = append(h.Bindings, x)
		}
		for _, s := range k.Sets {
			h.Vars = append(h.Vars, s.Var)
			if k.Type == "hold" {
				continue
			}
			keyed[s.Var] = true
			if len(s.Values) > len(cycles[s.Var]) {
				cycles[s.Var] = s.Values
			}
		}
		if !strings.ContainsFunc(h.Label, unicode.IsLetter) && len(h.Vars) > 0 {
			names := []string{} // "KeySwap3" says nothing, so name what it changes
			for _, v := range unique(h.Vars) {
				names = append(names, label(v))
			}
			h.Label = strings.Join(names, ", ")
		}
		f.Hotkeys = append(f.Hotkeys, h)
	}
	for _, v := range f.model.Vars {
		name := strings.ToLower(v.Name)
		wanted := v.Persist || v.WasPersist || remembered[name]
		if !wanted && len(cycles[name]) < 2 {
			continue
		}
		val := v.Value
		if val == "" {
			val = "0"
		}
		o := Option{Var: name, Label: label(v.Name), Kind: "choice", Value: val, Current: val, Line: v.Line,
			Persist: v.Persist, Menu: reMenuVar.MatchString(v.Name)}
		if v.Persist {
			if s, ok := lib.saved(m, f, name); ok {
				o.Saved, o.Current = s, s
				if f.Baked != "" && !sameNumber(s, val) {
					f.LeftoverOn = append(f.LeftoverOn, o.Label)
				}
			}
		}
		o.Values = unique(cycles[name])
		if len(o.Values) < 2 {
			o.Values = m.compared(f, v.Name)
			if slices.Equal(o.Values, []string{"1"}) {
				o.Values = []string{"0", "1"}
			}
		}
		if len(o.Values) < 2 || strings.ContainsAny(val, ".eE") {
			o.Kind = "number"
		}
		if !slices.Contains(o.Values, val) {
			o.Values = append(o.Values, val)
		}
		f.Options = append(f.Options, o)
	}
	for _, c := range f.model.Credits {
		if !c.Hidden {
			f.Credits = append(f.Credits, text(c.Text))
		} else {
			f.Hidden++
		}
	}
	if !f.Off {
		f.Missing = f.missing()
	}
}

// compared collects the values the mod's own code reacts to.
func (m *Mod) compared(f *File, name string) []string {
	out := []string{}
	for _, o := range m.Files {
		if o == f || f.model.Namespace != "" && strings.EqualFold(o.model.Namespace, f.model.Namespace) {
			out = append(out, o.doc.Compared(name)...)
		}
	}
	return unique(out)
}

// missing lists resource files the config needs that are not in the mod folder.
func (f *File) missing() []string {
	out := []string{}
	dirs := map[string]map[string]bool{}
	for _, name := range f.model.Files {
		p := filepath.Join(filepath.Dir(f.path), filepath.FromSlash(strings.ReplaceAll(name, `\`, "/")))
		if filepath.IsAbs(name) || exists(p, dirs) {
			continue
		}
		if t := text(name); !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// exists is a case-insensitive check, like on Windows.
func exists(p string, dirs map[string]map[string]bool) bool {
	if _, err := os.Stat(p); err == nil {
		return true
	}
	d := filepath.Dir(p)
	if dirs[d] == nil {
		dirs[d] = map[string]bool{}
		es, _ := os.ReadDir(d)
		for _, e := range es {
			dirs[d][strings.ToLower(e.Name())] = true
		}
	}
	return dirs[d][strings.ToLower(filepath.Base(p))]
}

// Picture is a file in the mod's folder that shows what the mod looks like.
type Picture struct {
	Name    string `json:"name"`
	Version int64  `json:"version"`
}

// Pictures lists the pictures that the mod manager or the author put next to the mod. Other
// pictures there can be textures. The small one for the card only counts if there is nothing else.
func (m *Mod) Pictures() []Picture {
	out := []Picture{}
	es, _ := os.ReadDir(m.Dir())
	add := func(want func(name string) bool) {
		for _, e := range es {
			n := strings.ToLower(e.Name())
			if !e.Type().IsRegular() || !slices.Contains([]string{".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp"}, filepath.Ext(n)) || !want(n) {
				continue
			}
			if i, err := e.Info(); err == nil && i.Size() > 0 {
				out = append(out, Picture{e.Name(), i.ModTime().UnixMilli()})
			}
		}
	}
	first := func(n string) bool { return strings.TrimSuffix(n, filepath.Ext(n)) == "preview" }
	add(first)
	add(func(n string) bool {
		return !first(n) && (strings.Contains(n, "preview") || strings.Contains(n, "screenshot"))
	})
	if p := m.ImagePath(); len(out) == 0 && p != "" {
		add(func(n string) bool { return n == strings.ToLower(filepath.Base(p)) })
	}
	return out
}

func (m *Mod) ImagePath() string {
	for _, n := range []string{"minitile.jpg", "preview.jpg", "minitile-wide.jpg", "preview.png", "preview-01.jpg"} {
		p := filepath.Join(m.dir, n)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// HasImage tells whether a mod in this folder would show a picture.
func HasImage(dir string) bool { return (&Mod{dir: dir}).ImagePath() != "" }

func (m *Mod) Dir() string { return m.dir }

// Folder is the name of the mod's folder when it is switched on.
func (m *Mod) Folder() string { return Clean(filepath.Base(m.dir)) }

func (m *Mod) File(rel string) *File {
	for _, f := range m.Files {
		if strings.EqualFold(f.Rel, rel) {
			return f
		}
	}
	for _, f := range m.Files { // its part was switched since
		if strings.EqualFold(CleanRel(f.Rel), CleanRel(rel)) {
			return f
		}
	}
	return nil
}

// Find looks a mod up by its folder, and also finds it after it was enabled or disabled.
func (lib *Library) Find(id string) *Mod {
	for _, m := range lib.Mods {
		if m.ID == id {
			return m
		}
	}
	k := ModKey(id)
	for _, m := range lib.Mods {
		if m.Key == k {
			return m
		}
	}
	return nil
}

// loadSaved reads the values the loader saved for "persist" variables.
func loadSaved(p string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(p)
	if err != nil {
		return out
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, `$\`) {
			if k, v, ok := strings.Cut(l, "="); ok {
				out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
			}
		}
	}
	return out
}

func (lib *Library) saved(m *Mod, f *File, name string) (string, bool) {
	scope := f.model.Namespace
	if scope == "" {
		scope = `mods\` + m.Category + `\` + filepath.Base(m.dir) + `\` + strings.ReplaceAll(f.Rel, "/", `\`)
	}
	v, ok := lib.Saved[strings.ToLower(`$\`+scope+`\`+name)]
	if !ok && !m.Active && f.model.Namespace == "" {
		on := `mods\` + m.Category + `\` + Clean(filepath.Base(m.dir)) + `\` + strings.ReplaceAll(f.Rel, "/", `\`)
		v, ok = lib.Saved[strings.ToLower(`$\`+on+`\`+name)]
	}
	return v, ok && ini.IsNumber(v)
}

func sameNumber(a, b string) bool {
	var x, y float64
	_, e1 := fmt.Sscan(a, &x)
	_, e2 := fmt.Sscan(b, &y)
	return a == b || e1 == nil && e2 == nil && x == y
}

func unique(in []string) []string {
	out := []string{}
	for _, v := range in {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func trimKey(s string) string {
	t := s[3:]
	if len(t) > 4 && strings.EqualFold(t[:4], "swap") {
		t = t[4:]
	}
	if t = strings.Trim(t, " ._-"); t == "" {
		return "Toggle"
	}
	return t
}

// label turns a variable name such as "SidePieces" into "Side pieces".
func label(s string) string {
	s = text(s)
	var b strings.Builder
	var prev rune
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case r == '_' || r == '.' || r == '-':
			r = ' '
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(prev) || unicode.IsUpper(prev) && i+1 < len(rs) && unicode.IsLower(rs[i+1])),
			unicode.IsDigit(r) && unicode.IsLetter(prev) && unicode.IsLower(prev):
			b.WriteByte(' ')
		}
		b.WriteRune(r)
		prev = r
	}
	words := strings.Fields(b.String())
	for i, w := range words {
		if r, _ := utf8.DecodeRuneInString(w); w == strings.ToUpper(w) && utf8.RuneCountInString(w) > 1 && !unicode.IsDigit(r) {
			continue
		}
		words[i] = strings.ToLower(w)
	}
	out := strings.Join(words, " ")
	r, n := utf8.DecodeRuneInString(out)
	return string(unicode.ToUpper(r)) + out[n:]
}

// ShowsMenu reports whether a variable opens an in-game menu. Those are baked closed.
func (o Option) ShowsMenu() bool {
	return reMenuShow.MatchString(o.Var) && slices.Contains(o.Values, "0") && len(o.Values) == 2 && o.Kind == "choice"
}
