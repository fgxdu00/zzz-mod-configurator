package library

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/fgxdu00/zzz-mod-configurator/internal/ini"
	"github.com/fgxdu00/zzz-mod-configurator/internal/keys"
)

type Party struct {
	Mod      string `json:"mod"`
	Name     string `json:"name"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	What     string `json:"what"`
	Hotkey   string `json:"hotkey"`
	Part     string `json:"part,omitempty"` // the only part of the mod that is in the way
	PartName string `json:"partName,omitempty"`
	Always   bool   `json:"always"` // works even when its character is not on screen
}

type Issue struct {
	Kind     string   `json:"kind"`     // hotkey, loader, game, part, leftover, missing, lost
	Severity string   `json:"severity"` // high, low
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Parties  []Party  `json:"parties"`
	Items    []string `json:"items"`
}

type usedKey struct {
	mod    *Mod
	file   *File
	hk     Hotkey
	b      Binding
	combo  keys.Combo
	always bool // works even when its character is not on screen
	menu   bool // only works while an in-game menu is open
}

var (
	reShown  = regexp.MustCompile(`(?i)\$\w*active\w*\s*(==\s*1\b|>\s*0|!=\s*0)`)
	reShown2 = regexp.MustCompile(`(?i)\$\w*active\w*\s*($|&&|\|\||\))`)
	reInMenu = regexp.MustCompile(`(?i)\$\w*(menu|help|hover|gui|navigat)`)
)

func (lib *Library) used(all bool) []usedKey {
	var out []usedKey
	for _, m := range lib.Mods {
		if !m.Active && !all {
			continue
		}
		for _, f := range m.Files {
			if f.Off {
				continue
			}
			for _, h := range f.Hotkeys {
				if !h.On {
					continue
				}
				for _, b := range h.Bindings {
					c, err := keys.Parse(b.Raw)
					if err != nil {
						continue
					}
					shown := reShown.MatchString(h.Condition) || reShown2.MatchString(h.Condition)
					out = append(out, usedKey{m, f, h, b, c, !shown, reInMenu.MatchString(h.Condition)})
				}
			}
		}
	}
	return out
}

type loaderKey struct {
	name  string
	combo keys.Combo
}

var loaderNames = map[string]string{
	"reload_config": "reload mods", "reload_fixes": "reload mods", "show_original": "show the game without mods",
	"wipe_user_config": "wipe saved mod settings", "monitor_performance": "performance monitor",
	"freeze_performance_monitor": "freeze performance monitor", "toggle_input": "switch mod hotkeys on or off",
	"take_screenshot": "3D screenshot", "togglemods": "switch costume mods on or off",
	"toggleuserguide": "user guide", "togglehuntingmodeguide": "hunting guide",
}

// loaderKeys reads the mod loader's own hotkeys.
func (lib *Library) loaderKeys() []loaderKey {
	var out []loaderKey
	root := filepath.Dir(lib.Dir)
	add := func(name, combo string) {
		c, err := keys.Parse(combo)
		if err != nil {
			return
		}
		for _, k := range out {
			if k.name == name && k.combo.String() == c.String() {
				return
			}
		}
		out = append(out, loaderKey{name, c})
	}
	if b, err := os.ReadFile(filepath.Join(root, "d3dx.ini")); err == nil {
		hunting := false
		for _, l := range strings.Split(string(b), "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
			k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
			if !ok || strings.HasPrefix(k, ";") {
				continue
			}
			if k == "hunting" {
				hunting = v != "0"
			}
			if n, ok := loaderNames[k]; ok && (k != "take_screenshot" || hunting) {
				add(n, v)
			} else if hunting && (k == "toggle_hunting" || k == "done_hunting" || strings.HasPrefix(k, "previous_") || strings.HasPrefix(k, "next_") || strings.HasPrefix(k, "mark_")) {
				add("shader hunting", v)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "Core", "ZZMI", "main.ini")); err == nil {
		for _, k := range ini.Parse(b).Model().Keys {
			n := strings.ToLower(k.Section[3:])
			if nice, ok := loaderNames[n]; ok {
				n = nice
			}
			for _, x := range k.Bindings {
				add(n, x.Keys)
			}
		}
	}
	return out
}

// Free suggests key combinations nothing else uses, not even mods that are off.
func (lib *Library) Free(n int) []string {
	var cs []keys.Combo
	for _, u := range lib.used(true) {
		cs = append(cs, u.combo)
	}
	for _, k := range lib.loaderKeys() {
		cs = append(cs, k.combo)
	}
	return keys.Free(cs, n)
}

func (u usedKey) party() Party {
	return Party{Mod: u.mod.ID, Name: u.mod.Name, File: u.file.Rel, Line: u.hk.Line, What: u.hk.Label, Hotkey: u.b.Label}
}

func (lib *Library) Conflicts() []Issue {
	out := []Issue{}
	us := lib.used(false)
	out = append(out, hotkeyIssues(us)...)

	loader := lib.loaderKeys()
	for _, k := range loader {
		is := Issue{Kind: "loader", Severity: "high", Title: k.combo.String() + " is also the mod loader's key to " + k.name,
			Detail: "Pressing it does both. Give the mod another key."}
		for _, u := range us {
			if keys.Overlap(u.combo, k.combo) {
				is.Parties = append(is.Parties, u.party())
			}
		}
		if len(is.Parties) > 0 {
			out = append(out, is)
		}
	}

	game := map[string]*Issue{}
	for _, u := range us {
		if len(u.combo.Main) != 1 || len(u.combo.Need) > 0 {
			continue
		}
		k := u.combo.Main[0]
		if does, ok := keys.GameKeys[k]; ok {
			if game[k] == nil {
				game[k] = &Issue{Kind: "game", Severity: "low", Title: keys.Label(k) + " is also a game key (" + does + ")",
					Detail: "Based on the game's default PC controls. Ignore this if you changed them."}
			}
			game[k].Parties = append(game[k].Parties, u.party())
		}
	}
	for _, k := range sortedKeys(game) {
		out = append(out, *game[k])
	}

	out = append(out, lib.partIssues()...)

	for _, m := range lib.Mods {
		if m.Lost {
			out = append(out, Issue{Kind: "lost", Severity: "high", Title: m.Name + " lost its bake",
				Detail:  "Its config changed outside this app, probably in a mod update. You can put your look back.",
				Parties: []Party{{Mod: m.ID, Name: m.Name}}})
		}
		for _, f := range m.Files {
			if f.Off || !m.Active {
				continue
			}
			p := []Party{{Mod: m.ID, Name: m.Name, File: f.Rel, Line: -1}}
			if len(f.LeftoverOn) > 0 {
				out = append(out, Issue{Kind: "leftover", Severity: "high", Title: m.Name + " is baked, but the game still loads old values",
					Detail: "The bake left these options saveable, so the game's saved values win. Finishing the bake fixes it.", Parties: p, Items: f.LeftoverOn})
			}
			if len(f.Missing) > 0 {
				out = append(out, Issue{Kind: "missing", Severity: "low", Title: fmt.Sprintf("%s refers to %d missing file%s", m.Name, len(f.Missing), plural(len(f.Missing))),
					Detail: "The config names files that are not in the mod folder. Reinstall the mod if something looks wrong in game.", Parties: p, Items: f.Missing})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Severity == "high" && out[j].Severity != "high" })
	for i := range out {
		if out[i].Items == nil {
			out[i].Items = []string{}
		}
	}
	return out
}

// hotkeyIssues lists, for every key press the mods use, the hotkeys of different mods
// that it triggers together.
func hotkeyIssues(us []usedKey) []Issue {
	var out []Issue
	done := map[string]bool{}
	for _, press := range us {
		name := press.combo.String()
		if done[name] {
			continue
		}
		done[name] = true
		var hit []usedKey
		mods, own := map[*Mod]bool{}, false
		for _, u := range us {
			if u.combo.Fires(press.combo) {
				hit = append(hit, u)
				mods[u.mod] = true
			}
		}
		if len(mods) < 2 {
			continue
		}
		high := false
		for i, a := range hit {
			for _, b := range hit[i+1:] {
				if a.mod == b.mod {
					continue
				}
				own = own || a.combo.String() == name || b.combo.String() == name
				high = high || !a.menu && !b.menu && (a.always || b.always || a.mod.Category == b.mod.Category)
			}
		}
		if !own {
			continue
		}
		is := Issue{Kind: "hotkey", Severity: "low", Title: fmt.Sprintf("%s is used by %d mods", name, len(mods)),
			Detail: "These only clash while both characters are on screen, or while a mod menu is open."}
		if high {
			is.Severity = "high"
			is.Detail = "One press can change several mods. The ones marked \"always on\" react even when you cannot see that character."
		}
		for _, u := range hit {
			p := u.party()
			p.Always = u.always && !u.menu
			is.Parties = append(is.Parties, p)
		}
		out = append(out, is)
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].Parties) > len(out[j].Parties) })
	return out
}

// partIssues finds active mods that replace the same model part or texture.
func (lib *Library) partIssues() []Issue {
	type use struct {
		m *Mod
		f *File
		o ini.Override
	}
	parts := map[string][]use{}
	total := map[*Mod]map[string]bool{} // every hash a mod touches
	for _, m := range lib.Mods {
		if !m.Active {
			continue
		}
		for _, f := range m.Files {
			if f.Off {
				continue
			}
			for _, o := range f.model.Overrides {
				if total[m] == nil {
					total[m] = map[string]bool{}
				}
				total[m][o.Hash] = true
				k := o.Hash + "/" + o.FirstIndex
				parts[k] = append(parts[k], use{m, f, o})
			}
		}
	}
	type pair struct{ a, b string }
	found := map[pair]*Issue{}
	shared := map[pair]map[string]bool{}
	var order []pair
	touched := map[pair][2]map[*Part]bool{}
	for _, k := range sortedKeys(parts) {
		us := parts[k]
		for i := range us {
			for j := i + 1; j < len(us); j++ {
				a, b := us[i], us[j]
				if a.m == b.m {
					continue
				}
				if a.m.ID > b.m.ID {
					a, b = b, a
				}
				p := pair{a.m.ID, b.m.ID}
				is := found[p]
				if is == nil {
					is = &Issue{Kind: "part", Severity: "low", Title: a.m.Name + " and " + b.m.Name + " change the same thing",
						Detail:  "Both authors allow sharing, so this usually works. Check it in game if something looks wrong.",
						Parties: []Party{{Mod: a.m.ID, Name: a.m.Name, File: a.f.Rel, Line: -1}, {Mod: b.m.ID, Name: b.m.Name, File: b.f.Rel, Line: -1}}}
					found[p] = is
					shared[p] = map[string]bool{}
					order = append(order, p)
					touched[p] = [2]map[*Part]bool{{}, {}}
				}
				if !(a.o.Shared && b.o.Shared) {
					touched[p][0][a.m.Part(a.f.Rel)] = true
					touched[p][1][b.m.Part(b.f.Rel)] = true
				}
				if !a.o.Shared && !b.o.Shared {
					h := shared[p]
					h[a.o.Hash] = true
					// Two costumes of one character often share only the hair or the face.
					if 3*len(h) > 2*min(len(total[a.m]), len(total[b.m])) {
						is.Severity = "high"
						is.Title = a.m.Name + " and " + b.m.Name + " change the same thing"
						is.Detail = "Only one of them can win, or parts of both show up mixed. Disable one of them."
					} else {
						is.Title = a.m.Name + " and " + b.m.Name + " share some parts"
						is.Detail = "This is normal for two outfits of one character with the same hair or face. If they are for the same outfit, disable one."
					}
				}
				item := text(a.o.Section) + " / " + text(b.o.Section)
				if len(is.Items) < 40 && !contains(is.Items, item) {
					is.Items = append(is.Items, item)
				}
			}
		}
	}
	var out []Issue
	for _, p := range order {
		is := found[p]
		for i, ps := range touched[p] {
			for part := range ps {
				if part != nil && len(ps) == 1 {
					is.Parties[i].Part, is.Parties[i].PartName = part.Path, part.Name
					if is.Severity == "high" {
						is.Detail = "Only one of them can win, or parts of both show up mixed. Disable one of them, or only the part that is in the way."
					}
				}
			}
		}
		out = append(out, *is)
	}
	return out
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Check lists what a new key combination would clash with. The hotkey being edited
// is skipped, and so are other hotkeys of the same mod.
func (lib *Library) Check(combo, mod string) ([]string, error) {
	c, err := keys.Parse(combo)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, k := range lib.loaderKeys() {
		if keys.Overlap(c, k.combo) {
			out = append(out, "Mod loader: "+k.name)
		}
	}
	if len(c.Main) == 1 && len(c.Need) == 0 {
		if does, ok := keys.GameKeys[c.Main[0]]; ok {
			out = append(out, "Game: "+does)
		}
	}
	for _, u := range lib.used(false) {
		if u.mod.ID != mod && keys.Overlap(c, u.combo) {
			if s := u.mod.Name + ": " + u.hk.Label; !contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out, nil
}
