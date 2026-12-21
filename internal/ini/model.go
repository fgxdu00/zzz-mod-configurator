package ini

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Var is a variable declared with "global" in the file.
type Var struct {
	Name       string
	Line       int
	Persist    bool // the loader saves and restores it between sessions
	WasPersist bool // it did before this app edited the line
	Value      string
}

type Binding struct {
	Line int
	Kind string // "key" or "back"
	Keys string
}

type Set struct {
	Var    string // lower case, without "$"
	Values []string
}

// Key is a [Key...] section: one hotkey and what it does.
type Key struct {
	Section   string
	Line      int
	State     State
	Type      string
	Condition string
	Bindings  []Binding
	Sets      []Set
	Runs      []string
}

// Credit is a line that shows a "Created by ..." message on screen.
type Credit struct {
	Line   int
	Text   string
	Hidden bool
}

// Override is a [TextureOverride...] or [ShaderOverride...] section.
type Override struct {
	Section    string
	Hash       string
	FirstIndex string
	Shared     bool // the author allows other mods to use the same hash
}

type Model struct {
	Namespace string
	Vars      []Var
	Keys      []Key
	Credits   []Credit
	Overrides []Override
	Files     []string // resource files the config refers to
}

var (
	reGlobal = regexp.MustCompile(`(?i)^(\s*(?:global\s+persist|persist\s+global|global)\s+\$([^\s=]+))\s*(?:(=\s*)(.*?))?\s*$`)
	reNS     = regexp.MustCompile(`(?i)^\s*namespace\s*=\s*(.+?)\s*$`)
	reShow   = regexp.MustCompile(`(?i)^\s*(?:pre\s+|post\s+)?Resource\\(?:ShaderFixes\\help\.ini\\Notification|ZZMIv1\\Text)\s*=\s*(?:ref\s+|copy\s+)*(Resource\S+)`)
	reCredit = regexp.MustCompile(`(?i)credit|author|watermark`)
	reBy     = regexp.MustCompile(`(?i)\b(created|made|mod|modded|ported|edited|recolou?r)\s+by\b`)
	reNum    = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$`)
)

func IsNumber(s string) bool { return reNum.MatchString(s) }

func splitProp(t string) (string, string, bool) {
	k, v, ok := strings.Cut(t, "=")
	return strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v), ok
}

func (d *Doc) Model() *Model {
	m := &Model{}
	type res struct{ data, file string }
	resources := map[string]*res{}
	type show struct {
		line int
		res  string
	}
	var shows []show
	section, lower := "", ""
	var key *Key
	var ov *Override
	flush := func() {
		if key != nil {
			m.Keys = append(m.Keys, *key)
			key = nil
		}
		if ov != nil && ov.Hash != "" {
			m.Overrides = append(m.Overrides, *ov)
		}
		ov = nil
	}
	for i, l := range d.Lines {
		if !isCode(l.Text) {
			continue
		}
		if s := reSection.FindStringSubmatch(l.Text); s != nil {
			flush()
			section, lower = s[1], strings.ToLower(s[1])
			switch {
			case strings.HasPrefix(lower, "key"):
				key = &Key{Section: section, Line: i, State: l.State}
			case !l.Off() && (strings.HasPrefix(lower, "textureoverride") || strings.HasPrefix(lower, "shaderoverride")):
				ov = &Override{Section: section}
			case strings.HasPrefix(lower, "resource"):
				resources[lower] = &res{}
			}
			continue
		}
		if section == "" {
			if n := reNS.FindStringSubmatch(l.Text); n != nil {
				m.Namespace = n[1]
			}
			continue
		}
		if s := reShow.FindStringSubmatch(l.Text); s != nil {
			shows = append(shows, show{i, strings.ToLower(s[1])})
		}
		if g := reGlobal.FindStringSubmatch(l.Text); g != nil && lower == "constants" {
			v := Var{Name: g[2], Line: i, Value: g[4], Persist: hasPersist(g[1])}
			if l.HasWas {
				if w := reGlobal.FindStringSubmatch(l.Was); w != nil {
					v.WasPersist = hasPersist(w[1])
				}
			}
			m.Vars = append(m.Vars, v)
			continue
		}
		k, v, ok := splitProp(l.Text)
		if !ok {
			continue
		}
		if key != nil {
			switch {
			case k == "key" || k == "back":
				key.Bindings = append(key.Bindings, Binding{i, k, v})
			case k == "type":
				key.Type = strings.ToLower(v)
			case k == "condition":
				key.Condition = v
			case strings.HasPrefix(k, "$"):
				var vals []string
				for _, x := range strings.Split(v, ",") {
					if x = strings.TrimSpace(x); x != "" {
						vals = append(vals, x)
					}
				}
				key.Sets = append(key.Sets, Set{k[1:], vals})
			case k == "run":
				key.Runs = append(key.Runs, v)
			}
		}
		if ov != nil {
			switch k {
			case "hash":
				ov.Hash = strings.ToLower(v)
			case "match_first_index":
				ov.FirstIndex = v
			case "allow_duplicate_hash", "match_priority":
				ov.Shared = true
			}
		}
		if r := resources[lower]; r != nil {
			switch k {
			case "data":
				r.data = strings.Trim(v, `"`)
			case "filename":
				r.file = v
				m.Files = append(m.Files, v)
			}
		}
	}
	flush()
	for _, s := range shows {
		r := resources[s.res]
		text := ""
		if r != nil {
			text = r.data
			if text == "" {
				text = r.file
			}
		}
		if reCredit.MatchString(s.res) || reBy.MatchString(text) {
			m.Credits = append(m.Credits, Credit{s.line, text, d.Lines[s.line].Off()})
		}
	}
	return m
}

func hasPersist(s string) bool { return strings.Contains(strings.ToLower(s), "persist") }

// Compared returns the whole numbers a variable is compared with, which are the
// values a mod reacts to when no hotkey lists them.
func (d *Doc) Compared(name string) []string {
	re := regexp.MustCompile(`(?i)\$` + regexp.QuoteMeta(name) + `\s*(?:==|!=|<=|>=|<|>)\s*(-?\d+)(?:[^\d.]|$)`)
	seen := map[int]bool{}
	for _, l := range d.Lines {
		if l.Off() || !isCode(l.Text) {
			continue
		}
		for _, x := range re.FindAllStringSubmatch(l.Text, -1) {
			if n, err := strconv.Atoi(x[1]); err == nil {
				seen[n] = true
			}
		}
	}
	var ns []int
	for n := range seen {
		ns = append(ns, n)
	}
	sort.Ints(ns)
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = strconv.Itoa(n)
	}
	return out
}
