package library

import (
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Part is a folder or config file in a mod that can be switched off alone, because the mod
// loader skips every name that starts with DISABLED, at any depth.
type Part struct {
	Path string `json:"path"` // inside the mod folder, as it is on disk
	Name string `json:"name"`
	On   bool   `json:"on"`
}

var (
	reBackup = regexp.MustCompile(`(?i)backup|\bbak\b`)
	reSuffix = regexp.MustCompile(`_[0-9a-f]{5}$`) // GameBanana adds one to a file name that is taken
)

// CleanRel takes the prefix away from every step of a path inside a mod.
func CleanRel(rel string) string {
	steps := strings.Split(rel, "/")
	for i, s := range steps {
		if c := Clean(s); c != "" {
			steps[i] = c
		}
	}
	return strings.Join(steps, "/")
}

// PartKey recognizes a part again in another version of the mod.
func PartKey(rel string) string {
	rel = strings.ToLower(CleanRel(rel))
	if !strings.HasSuffix(rel, ".ini") {
		rel = reSuffix.ReplaceAllString(rel, "")
	}
	return rel
}

// parts goes down to the first folder where the configs are in more than one place.
func parts(files []*File) []Part {
	base := ""
	for {
		var list []Part
		seen := map[string]bool{}
		for _, f := range files {
			rest, ok := strings.CutPrefix(f.Rel, base)
			if !ok {
				continue
			}
			step, _, folder := strings.Cut(rest, "/")
			if seen[step] {
				continue
			}
			seen[step] = true
			p := Part{Path: base + step, On: !off(step), Name: Clean(step)}
			if !folder {
				p.Name = p.Name[:max(0, len(p.Name)-len(path.Ext(p.Name)))]
			}
			if p.Name = tidy(p.Name); p.Name != "" && (p.On || !reBackup.MatchString(step)) {
				list = append(list, p)
			}
		}
		if len(list) == 1 && len(seen) == 1 && list[0].On && !strings.HasSuffix(strings.ToLower(list[0].Path), ".ini") {
			base = list[0].Path + "/"
			continue
		}
		// A config that is off beside its twin that is on is an old copy, not a part.
		on := map[string]bool{}
		for _, p := range list {
			if p.On {
				on[PartKey(p.Path)] = true
			}
		}
		out := []Part{}
		for _, p := range list {
			if p.On || !on[PartKey(p.Path)] {
				out = append(out, p)
			}
		}
		if len(out) < 2 {
			return []Part{}
		}
		slices.SortStableFunc(out, func(a, b Part) int { return strings.Compare(PartKey(a.Path), PartKey(b.Path)) }) // not by the prefix
		return out
	}
}

func off(name string) bool { return len(name) >= 8 && strings.EqualFold(name[:8], "DISABLED") }

func tidy(name string) string {
	name = strings.Join(strings.Fields(strings.ReplaceAll(reSuffix.ReplaceAllString(name, ""), "_", " ")), " ")
	if name != "" && name[0] >= 'a' && name[0] <= 'z' {
		name = strings.ToUpper(name[:1]) + name[1:]
	}
	return text(name)
}

// Part finds the part a config belongs to.
func (m *Mod) Part(rel string) *Part {
	for i, p := range m.Parts {
		if rel == p.Path || strings.HasPrefix(rel, p.Path+"/") {
			return &m.Parts[i]
		}
	}
	return nil
}

// Parts reads the parts of a mod that is not in the mods folder yet.
func Parts(dir string) []Part {
	files := []*File{}
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() && strings.EqualFold(filepath.Ext(p), ".ini") && !strings.EqualFold(e.Name(), "desktop.ini") {
			if rel, err := filepath.Rel(dir, p); err == nil {
				files = append(files, &File{Rel: filepath.ToSlash(rel)})
			}
		}
		return nil
	})
	return parts(files)
}
