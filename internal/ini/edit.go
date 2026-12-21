package ini

import (
	"fmt"
	"strings"
)

// Change is a set of edits to one file. Line numbers refer to Doc.Lines.
type Change struct {
	Values   map[string]string // variable (lower case) -> new value
	Pin      map[string]bool   // variables whose value the loader must not restore
	Bindings map[int]string    // line -> new key combination
	HotkeyOn map[int]bool      // section header line -> on or off
	Bake     *bool
	Hide     *bool // hide "Created by" messages
	Reset    bool  // first undo everything this app ever did to the file
}

// Apply edits the document. backup is the file ZZ Bind Manager saved before it baked
// this one, or nil; it is only used to unbake those files.
func (d *Doc) Apply(c Change, backup *Doc) error {
	if c.Reset {
		d.reset()
		if len(c.Bindings)+len(c.HotkeyOn) > 0 {
			return fmt.Errorf("hotkey edits cannot be combined with a reset")
		}
	}
	m := d.Model()
	for line, keys := range c.Bindings {
		if err := d.setBinding(m, line, keys); err != nil {
			return err
		}
	}
	for line, on := range c.HotkeyOn {
		k := findKey(m, line)
		if k == nil {
			return fmt.Errorf("line %d is not a hotkey", line+1)
		}
		if on {
			d.section(line, func(l *Line) { l.State = Live })
		} else {
			d.section(line, func(l *Line) {
				if l.State == Live {
					l.State = OffUser
				}
			})
		}
	}
	bake := c.Bake != nil && *c.Bake
	for _, v := range m.Vars {
		name := strings.ToLower(v.Name)
		val, set := c.Values[name]
		if set && !IsNumber(val) {
			return fmt.Errorf("%q is not a number, so it cannot be the value of $%s", val, v.Name)
		}
		if !set {
			val = v.Value
		}
		if set || bake || c.Pin[name] {
			d.replace(v.Line, globalLine(d.Lines[v.Line].Text, val, v.Persist && !bake && !c.Pin[name]))
		}
	}
	if c.Bake != nil {
		if bake {
			for _, k := range m.Keys {
				if _, chosen := c.HotkeyOn[k.Line]; chosen {
					continue
				}
				d.section(k.Line, func(l *Line) {
					if l.State == Live {
						l.State = OffBake
					}
				})
			}
			d.Baked = d.Baked || d.ZZBMHeader == ""
		} else {
			d.unbake(backup)
		}
	}
	if c.Hide != nil {
		for _, cr := range d.Model().Credits {
			l := &d.Lines[cr.Line]
			if *c.Hide && l.State == Live {
				l.State = OffCredit
			} else if !*c.Hide && l.State == OffCredit {
				l.State = Live
			}
		}
	}
	return nil
}

func findKey(m *Model, line int) *Key {
	for i := range m.Keys {
		if m.Keys[i].Line == line {
			return &m.Keys[i]
		}
	}
	return nil
}

func (d *Doc) setBinding(m *Model, line int, keys string) error {
	keys = strings.TrimSpace(keys)
	if keys == "" || strings.ContainsAny(keys, "\r\n") {
		return fmt.Errorf("a hotkey needs at least one key")
	}
	for _, k := range m.Keys {
		for _, b := range k.Bindings {
			if b.Line == line {
				t := d.Lines[line].Text
				eq := strings.Index(t, "=")
				d.replace(line, strings.TrimRight(t[:eq], " \t")+" = "+keys)
				return nil
			}
		}
	}
	return fmt.Errorf("line %d is not a hotkey", line+1)
}

// section calls f for every code line of the section whose header is at line i.
func (d *Doc) section(i int, f func(*Line)) {
	f(&d.Lines[i])
	for j := i + 1; j < len(d.Lines); j++ {
		if !isCode(d.Lines[j].Text) {
			continue
		}
		if reSection.MatchString(d.Lines[j].Text) {
			return
		}
		f(&d.Lines[j])
	}
}

// globalLine rewrites a "global" declaration and leaves its spacing alone.
func globalLine(text, value string, persist bool) string {
	g := reGlobal.FindStringSubmatchIndex(text)
	if g == nil {
		return text
	}
	decl := text[g[2]:g[3]]
	if hasPersist(decl) && !persist {
		lead := decl[:len(decl)-len(strings.TrimLeft(decl, " \t"))]
		decl = lead + "global $" + text[g[4]:g[5]]
	}
	if value == "" {
		return decl + text[g[3]:]
	}
	if g[8] >= 0 {
		return decl + text[g[3]:g[8]] + value + text[g[9]:]
	}
	return decl + " = " + value
}

func (d *Doc) unbake(backup *Doc) {
	d.Baked = false
	for i := range d.Lines {
		l := &d.Lines[i]
		if l.State == OffBake {
			l.State = Live
		}
		if !l.HasWas {
			continue
		}
		// The chosen value stays; only "persist" comes back.
		w := reGlobal.FindStringSubmatch(l.Was)
		g := reGlobal.FindStringSubmatch(l.Text)
		if w != nil && g != nil && hasPersist(w[1]) && !hasPersist(g[1]) {
			d.replace(i, globalLine(l.Was, g[4], true))
		}
	}
	if d.ZZBMHeader == "" {
		return
	}
	d.ZZBMHeader = ""
	known := map[string]bool{}
	persist := map[string]string{}
	if backup != nil {
		for _, l := range backup.Lines {
			known[strings.TrimSpace(l.Text)] = true
		}
		for _, v := range backup.Model().Vars {
			if v.Persist {
				persist[strings.ToLower(v.Name)] = backup.Lines[v.Line].Text
			}
		}
	}
	for i := range d.Lines {
		l := &d.Lines[i]
		if l.State == OffZZBM {
			// Lines the backup does not have were comments before the bake.
			text := l.Text
			if l.HasWas {
				text = strings.TrimPrefix(l.Was, "; ")
			}
			if backup == nil || known[strings.TrimSpace(text)] {
				l.State = Live
			}
		}
	}
	for _, v := range d.Model().Vars {
		if orig, ok := persist[strings.ToLower(v.Name)]; ok && !v.Persist {
			// This removes the older app's edit, so it is not noted as one of ours.
			d.Lines[v.Line].Text = globalLine(orig, v.Value, true)
		}
	}
}

// reset undoes every edit this app made. A ZZ Bind Manager bake is left as it was.
func (d *Doc) reset() {
	d.Baked = false
	for i := range d.Lines {
		l := &d.Lines[i]
		if l.HasWas {
			l.Text, l.Was, l.HasWas = l.Was, "", false
		}
		if l.State != OffZZBM {
			l.State = Live
		}
	}
}
