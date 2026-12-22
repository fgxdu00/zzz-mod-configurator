package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fgxdu00/zzz-mod-configurator/internal/library"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

const coat = "; made for tests\r\n[Constants]\r\nglobal persist $coat = 0\r\nglobal persist $menu = 1\r\nglobal $active\r\n\r\n" +
	"[KeySwap1]\r\ncondition = $active == 1\r\nkey = no_modifiers 1\r\ntype = cycle\r\n$coat = 0,1,2\r\n\r\n" +
	"[KeyMenu]\r\nkey = F10\r\ntype = cycle\r\n$menu = 0,1\r\n\r\n" +
	"[Present]\r\npost $active = 0\r\nrun = CommandListCredit\r\n\r\n" +
	"[CommandListCredit]\r\npre Resource\\ShaderFixes\\help.ini\\Notification = ResourceCreditInfo\r\n\r\n" +
	"[ResourceCreditInfo]\r\ntype = Buffer\r\ndata = \"Created by Somebody\"\r\n\r\n" +
	"[TextureOverrideBody]\r\nhash = 11111111\r\n$active = 1\r\n"

const hat = "[Constants]\nglobal persist $hat = 0\n\n[KeyHat]\nkey = 1\ntype = cycle\n$hat = 0,1\n\n[TextureOverrideHat]\nhash = 11111111\n"

type lab struct {
	*App
	t     *testing.T
	root  string
	coat  string
	other string
}

func newLab(t *testing.T) *lab {
	root := filepath.Join(t.TempDir(), "ZZMI")
	l := &lab{t: t, root: root, coat: filepath.Join(root, "Mods", "Anna", "Coat", "coat.ini"), other: filepath.Join(root, "Mods", "Anna", "Coat", "hotkeys.json")}
	l.put(l.coat, coat)
	l.put(l.other, "{}")
	l.put(filepath.Join(root, "Mods", "Bella", "Hat", "hat.ini"), hat)
	l.put(filepath.Join(root, "Mods", "Bella", "DISABLED_Old hat", "hat.ini"), hat)
	l.put(filepath.Join(root, "d3dx.ini"), "[Hunting]\nhunting = 0\nreload_config = no_modifiers VK_F10\n")
	l.put(filepath.Join(root, "d3dx_user.ini"), "[Constants]\n$\\mods\\anna\\coat\\coat.ini\\coat = 2\n")
	st, err := store.Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	l.App = New(st)
	if err := l.SetFolder(root); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *lab) put(p, s string) {
	l.t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(s), 0o644)); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lab) read() string {
	b, err := os.ReadFile(l.coat)
	if err != nil {
		l.t.Fatal(err)
	}
	return string(b)
}

func (l *lab) apply(c ModChange) {
	l.t.Helper()
	c.Mod = "Anna/Coat"
	if _, err := l.Apply([]ModChange{c}); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lab) option(name string) library.Option {
	l.t.Helper()
	if _, err := l.Library(); err != nil {
		l.t.Fatal(err)
	}
	for _, o := range l.Mod("Anna/Coat").Files[0].Options {
		if o.Var == name {
			return o
		}
	}
	l.t.Fatalf("no option %s", name)
	return library.Option{}
}

func (l *lab) has(text string, want bool) {
	l.t.Helper()
	if strings.Contains(l.read(), text) != want {
		l.t.Errorf("%q in the file: want %v\n%s", text, want, l.read())
	}
}

var on, off = true, false

func TestBakeUsesTheSavedLookAndUndoRestoresEveryByte(t *testing.T) {
	l := newLab(t)
	l.apply(ModChange{Bake: &on})
	l.has("\r\nglobal $coat = 2\r\n", true)
	l.has("\r\nglobal $menu = 0\r\n", true)
	l.has("\r\nglobal persist", false)
	l.has("\r\n[KeySwap1]", false)
	if s := l.Mod("Anna/Coat").Status; s != "baked" {
		t.Errorf("status is %s", s)
	}
	h, err := l.Store.History()
	if err != nil || len(h) != 1 {
		t.Fatal(h, err)
	}
	if err := l.Undo(h[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if l.read() != coat {
		t.Error("undo did not restore the file")
	}
}

func TestUnbakeKeepsTheChosenLook(t *testing.T) {
	l := newLab(t)
	l.apply(ModChange{Bake: &on, Files: map[string]FileEdit{"coat.ini": {Values: map[string]string{"coat": "1"}}}})
	l.apply(ModChange{Bake: &off})
	l.has("\r\nglobal persist $coat = 1\r\n", true)
	l.has("\r\n[KeySwap1]\r\n", true)
	l.apply(ModChange{Reset: true})
	if l.read() != coat {
		t.Error("reset did not restore the file")
	}
}

func TestHideCredit(t *testing.T) {
	l := newLab(t)
	if c := l.Mod("Anna/Coat").Files[0].Credits; len(c) != 1 || c[0] != "Created by Somebody" {
		t.Fatalf("credits: %q", c)
	}
	l.apply(ModChange{Hide: &on})
	l.has("\r\npre Resource\\ShaderFixes", false)
	l.has("Created by Somebody", true) // nothing is deleted
	l.has("\r\n[KeySwap1]", true)
	l.apply(ModChange{Hide: &off})
	if l.read() != coat {
		t.Error("showing it again did not restore the file")
	}
}

func TestChangeHotkey(t *testing.T) {
	l := newLab(t)
	b := l.Mod("Anna/Coat").Files[0].Hotkeys[0].Bindings[0]
	l.apply(ModChange{Files: map[string]FileEdit{"coat.ini": {Bindings: map[int]string{b.Line: "ctrl VK_F7"}}}})
	l.has("\r\nkey = ctrl VK_F7\r\n", true)
	l.has("no_modifiers 1", true)
	_, err := l.Apply([]ModChange{{Mod: "Anna/Coat", Files: map[string]FileEdit{"coat.ini": {Bindings: map[int]string{b.Line: "banana"}}}}})
	if err == nil {
		t.Error("an unknown key was accepted")
	}
}

func TestRestoreAfterAModUpdate(t *testing.T) {
	l := newLab(t)
	l.apply(ModChange{Bake: &on, Hide: &on, Files: map[string]FileEdit{"coat.ini": {Values: map[string]string{"coat": "1"}}}})
	l.put(l.coat, strings.Replace(coat, "0,1,2", "0,1,2,3", 1))
	l.option("coat")
	if !l.Mod("Anna/Coat").Lost {
		t.Fatal("the lost bake was not noticed")
	}
	l.apply(ModChange{Restore: true})
	l.has("\r\nglobal $coat = 1\r\n", true)
	l.has("\r\npre Resource\\ShaderFixes", false)
}

func TestStaleFileIsNotOverwritten(t *testing.T) {
	l := newLab(t)
	old := l.Mod("Anna/Coat").Files[0].Hash
	l.put(l.coat, coat+"; newer\r\n")
	_, err := l.Apply([]ModChange{{Mod: "Anna/Coat", Files: map[string]FileEdit{"coat.ini": {Hash: old, Values: map[string]string{"coat": "1"}}}}})
	if err == nil || l.read() != coat+"; newer\r\n" {
		t.Error("a newer file was overwritten")
	}
}

func TestOnlyConfigsInsideTheModsFolderAreWritten(t *testing.T) {
	l := newLab(t)
	for _, p := range []string{filepath.Join(l.root, "d3dx.ini"), l.other} {
		if l.inside(p) == nil {
			t.Errorf("%s could be written", p)
		}
	}
	if err := l.inside(l.coat); err != nil {
		t.Error(err)
	}
}

func TestConflicts(t *testing.T) {
	l := newLab(t)
	is, err := l.Conflicts()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]library.Issue{}
	for _, i := range is {
		got[i.Kind] = i
	}
	if i := got["hotkey"]; i.Severity != "high" || len(i.Parties) != 2 {
		t.Errorf("hotkey 1: %+v", i)
	}
	if i := got["loader"]; len(i.Parties) != 1 || i.Parties[0].Mod != "Anna/Coat" {
		t.Errorf("F10: %+v", i)
	}
	if i := got["part"]; i.Severity != "high" {
		t.Errorf("same part: %+v", i)
	}
	l.apply(ModChange{Bake: &on})
	is, _ = l.Conflicts()
	for _, i := range is {
		if i.Kind == "hotkey" || i.Kind == "loader" {
			t.Errorf("still there after baking: %+v", i)
		}
	}
}

func TestVersionFollowsTheModManager(t *testing.T) {
	l := newLab(t)
	last := ""
	step := func(what string, change func() error) {
		t.Helper()
		if err := change(); err != nil {
			t.Fatal(err)
		}
		v, err := l.Version()
		if err != nil || v == last {
			t.Errorf("%s was not noticed (%v)", what, err)
		}
		if again, _ := l.Version(); again != v {
			t.Errorf("%s: the version changes by itself", what)
		}
		last = v
	}
	hat := filepath.Join(l.root, "Mods", "Bella", "Hat")
	step("start", func() error { return nil })
	step("a new mod", func() error { l.put(filepath.Join(l.root, "Mods", "Cora", "Bag", "bag.ini"), coat); return nil })
	step("a new picture", func() error { l.put(filepath.Join(hat, "minitile.jpg"), "x"); return nil })
	step("turning a mod off", func() error { return os.Rename(hat, filepath.Join(filepath.Dir(hat), "DISABLED_Hat")) })
	step("a removed mod", func() error { return os.RemoveAll(filepath.Join(l.root, "Mods", "Cora")) })
}

func TestSwitchModsOnAndOff(t *testing.T) {
	l := newLab(t)
	l.apply(ModChange{Bake: &on})
	if err := l.SetActive([]string{"Anna/Coat"}, false); err != nil {
		t.Fatal(err)
	}
	if m := l.Mod("Anna/Coat"); m == nil || m.Active || m.ID != "Anna/DISABLED_Coat" {
		t.Fatalf("not switched off: %+v", m)
	}
	h, _ := l.Store.History()
	if err := l.Undo(h[0].ID, false); err != nil { // the history still finds the mod
		t.Fatal(err)
	}
	if err := l.SetActive([]string{"Anna/DISABLED_Coat"}, true); err != nil {
		t.Fatal(err)
	}
	if !l.Mod("Anna/Coat").Active || l.read() != coat {
		t.Error("switching a mod changed more than its folder name")
	}
	l.put(filepath.Join(l.root, "Mods", "Bella", "DISABLED_Hat", "hat.ini"), hat)
	if l.SetActive([]string{"Bella/Hat"}, false) == nil {
		t.Error("a folder with the same name was not noticed")
	}
}

func TestDatesComeFromTheModManager(t *testing.T) {
	l := newLab(t)
	l.put(filepath.Join(l.root, "Mods", "Bella", "Hat", "mod.json"), `{"dateAdded":"2025-02-10","dateUpdated":"2099-01-02"}`)
	l.option("coat")
	m := l.Mod("Bella/Hat")
	if a, c := m.Added.Format("2006-01-02"), m.Changed.Format("2006-01-02"); a != "2025-02-10" || c != "2099-01-02" {
		t.Errorf("added %s, changed %s", a, c)
	}
	if m := l.Mod("Anna/Coat"); m.Added.IsZero() || m.Changed.IsZero() {
		t.Error("a mod without mod.json has no dates")
	}
}

func TestPicturesOfAMod(t *testing.T) {
	l := newLab(t)
	dir := filepath.Dir(l.coat)
	names := func() (out []string) {
		for _, p := range l.Mod("Anna/Coat").Pictures() {
			out = append(out, p.Name)
		}
		return
	}
	l.put(filepath.Join(dir, "minitile.jpg"), "x")
	l.put(filepath.Join(dir, "CoatNormalMap.jpg"), "x")
	if got := names(); !slices.Equal(got, []string{"minitile.jpg"}) {
		t.Error(got)
	}
	for _, n := range []string{"preview-02.jpg", "preview-01.jpg", "Preview.PNG", "empty preview.jpg", "preview.txt"} {
		l.put(filepath.Join(dir, n), "x")
	}
	os.Truncate(filepath.Join(dir, "empty preview.jpg"), 0)
	if got := names(); !slices.Equal(got, []string{"Preview.PNG", "preview-01.jpg", "preview-02.jpg"}) {
		t.Error(got)
	}
}

func TestSwitchOnePart(t *testing.T) {
	l := newLab(t)
	set := filepath.Join(l.root, "Mods", "Trio", "Set")
	skin := func(hash string) string {
		return "[TextureOverrideBody" + hash + "]\nhash = " + hash + "\nib = ResourceB\n"
	}
	l.put(filepath.Join(set, "ann", "a.ini"), skin("aaaaaaaa")+hat)
	l.put(filepath.Join(set, "bea", "b.ini"), skin("bbbbbbbb"))
	l.put(filepath.Join(l.root, "Mods", "Anna", "Other", "o.ini"), skin("aaaaaaaa"))
	find := func() *library.Issue {
		is, err := l.Conflicts()
		if err != nil {
			t.Fatal(err)
		}
		for i := range is {
			if is[i].Kind == "part" && strings.Contains(is[i].Title, "Set") {
				return &is[i]
			}
		}
		return nil
	}
	is := find()
	if is == nil || is.Severity != "high" || is.Parties[1].Part != "ann" || is.Parties[1].PartName != "Ann" || is.Parties[0].Part != "" {
		t.Fatalf("%+v", is)
	}
	// Bake first: switching the baked part off must not look like a lost bake, and undo must still find the file.
	yes := true
	if _, err := l.Apply([]ModChange{{Mod: "Trio/Set", Bake: &yes}}); err != nil {
		t.Fatal(err)
	}
	if err := l.SetPart("Trio/Set", "ann", false); err != nil {
		t.Fatal(err)
	}
	if !gone(filepath.Join(set, "ann")) || gone(filepath.Join(set, "DISABLED_ann", "a.ini")) || find() != nil {
		t.Error("the part is not off")
	}
	if m := l.Mod("Trio/Set"); m.Lost || !m.Active || len(m.Parts) != 2 || m.Parts[0].On || !m.Parts[1].On {
		t.Errorf("%+v", m)
	}
	es, _ := l.Store.History()
	if err := l.Undo(es[0].ID, false); err != nil {
		t.Error("undo while the part is off:", err)
	}
	if err := l.SetPart("Trio/Set", "ann", true); err != nil || gone(filepath.Join(set, "ann", "a.ini")) {
		t.Error("not on again", err)
	}
	// A new version keeps the switch.
	if err := l.SetPart("Trio/Set", "bea", false); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(t.TempDir(), "new")
	l.put(filepath.Join(fresh, "ann", "a.ini"), "x")
	l.put(filepath.Join(fresh, "bea_12ab3", "b.ini"), "x")
	if err := keepSwitches(l.Mod("Trio/Set"), fresh); err != nil || gone(filepath.Join(fresh, "DISABLED_bea_12ab3", "b.ini")) || gone(filepath.Join(fresh, "ann")) {
		t.Error("the update forgot the switch", err)
	}
}
