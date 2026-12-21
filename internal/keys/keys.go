// Package keys understands 3DMigoto key combinations such as "no_ctrl shift VK_LEFT".
package keys

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Combo is a parsed key combination. Modifiers that are in neither Need nor
// Forbid may be held or not: the hotkey fires both ways.
type Combo struct {
	Main   []string        // canonical names of the non-modifier keys, sorted
	Need   map[string]bool // ctrl, alt, shift, win
	Forbid map[string]bool // modifiers or keys that must not be held
}

var modifiers = map[string]string{
	"CTRL": "ctrl", "CONTROL": "ctrl", "LCONTROL": "ctrl", "RCONTROL": "ctrl", "LCTRL": "ctrl", "RCTRL": "ctrl",
	"ALT": "alt", "MENU": "alt", "LMENU": "alt", "RMENU": "alt", "LALT": "alt", "RALT": "alt",
	"SHIFT": "shift", "LSHIFT": "shift", "RSHIFT": "shift",
	"WINDOWS": "win", "LWIN": "win", "RWIN": "win", "WIN": "win",
}

var alias = map[string]string{
	"OEM_1": ";", "OEM_2": "/", "OEM_3": "`", "OEM_4": "[", "OEM_5": `\`, "OEM_6": "]", "OEM_7": "'",
	"OEM_COMMA": ",", "OEM_PERIOD": ".", "OEM_MINUS": "-", "OEM_PLUS": "=",
	"RETURN": "ENTER", "BACK": "BACKSPACE", "ESCAPE": "ESC", "PRIOR": "PAGEUP", "PGUP": "PAGEUP",
	"NEXT": "PAGEDOWN", "PGDN": "PAGEDOWN", "SNAPSHOT": "PRTSC", "PRINT_SCREEN": "PRTSC",
	"DEL": "DELETE", "INS": "INSERT", "CAPITAL": "CAPSLOCK", "SCROLL": "SCROLLLOCK",
}

var known = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range strings.Fields(`ENTER BACKSPACE ESC PAGEUP PAGEDOWN PRTSC DELETE INSERT CAPSLOCK SCROLLLOCK
		NUMLOCK PAUSE TAB SPACE HOME END LEFT RIGHT UP DOWN CLEAR SELECT HELP APPS
		LBUTTON RBUTTON MBUTTON XBUTTON1 XBUTTON2
		MULTIPLY ADD SEPARATOR SUBTRACT DECIMAL DIVIDE`) {
		m[k] = true
	}
	for i := 0; i <= 9; i++ {
		m[fmt.Sprintf("NUMPAD%d", i)] = true
	}
	for i := 1; i <= 24; i++ {
		m[fmt.Sprintf("F%d", i)] = true
	}
	return m
}()

var rePad = regexp.MustCompile(`^XB[1-4]?_[A-Z_]+$`)
var reHex = regexp.MustCompile(`^0X[0-9A-F]{1,2}$`)

func canon(tok string) string {
	t := strings.TrimPrefix(strings.ToUpper(tok), "VK_")
	if a, ok := alias[t]; ok {
		return a
	}
	return t
}

func valid(name string) bool {
	return known[name] || rePad.MatchString(name) || reHex.MatchString(name) ||
		len(name) == 1 && name[0] > ' ' && name[0] < 0x7f
}

func Parse(s string) (Combo, error) {
	c := Combo{Need: map[string]bool{}, Forbid: map[string]bool{}}
	for _, tok := range strings.Fields(s) {
		u := strings.ToUpper(tok)
		if u == "NO_MODIFIERS" {
			for _, m := range []string{"ctrl", "alt", "shift", "win"} {
				c.Forbid[m] = true
			}
			continue
		}
		no := strings.HasPrefix(u, "NO_")
		name := canon(strings.TrimPrefix(u, "NO_"))
		if m, ok := modifiers[name]; ok {
			if no {
				c.Forbid[m] = true
			} else {
				c.Need[m] = true
			}
			continue
		}
		if !valid(name) {
			return c, fmt.Errorf("%q is not a key the mod loader knows", tok)
		}
		if no {
			c.Forbid[name] = true
		} else {
			c.Main = append(c.Main, name)
		}
	}
	if len(c.Main) == 0 {
		if len(c.Need) == 0 {
			return c, fmt.Errorf("a hotkey needs at least one key")
		}
	}
	for m := range c.Need {
		if c.Forbid[m] {
			return c, fmt.Errorf("%s is both required and forbidden", m)
		}
	}
	sort.Strings(c.Main)
	return c, nil
}

// Fires reports whether pressing exactly this combination triggers the hotkey c.
func (c Combo) Fires(press Combo) bool {
	for m := range c.Need {
		if !press.Need[m] {
			return false
		}
	}
	for _, k := range c.Main {
		if !slices.Contains(press.Main, k) {
			return false
		}
	}
	for x := range c.Forbid {
		if press.Need[x] || slices.Contains(press.Main, x) {
			return false
		}
	}
	return true
}

// Overlap reports whether one key press can fire both combinations.
func Overlap(a, b Combo) bool {
	for m := range a.Need {
		if b.Forbid[m] {
			return false
		}
	}
	for m := range b.Need {
		if a.Forbid[m] {
			return false
		}
	}
	for _, k := range a.Main {
		if b.Forbid[k] {
			return false
		}
	}
	for _, k := range b.Main {
		if a.Forbid[k] {
			return false
		}
	}
	if len(a.Main) == 0 || len(b.Main) == 0 {
		return false
	}
	return subset(a.Main, b.Main) || subset(b.Main, a.Main)
}

func subset(a, b []string) bool {
	in := map[string]bool{}
	for _, k := range b {
		in[k] = true
	}
	for _, k := range a {
		if !in[k] {
			return false
		}
	}
	return true
}

var pretty = map[string]string{
	"LEFT": "←", "RIGHT": "→", "UP": "↑", "DOWN": "↓", "ENTER": "Enter", "BACKSPACE": "Backspace",
	"SPACE": "Space", "PAGEUP": "Page Up", "PAGEDOWN": "Page Down", "DELETE": "Delete", "INSERT": "Insert",
	"HOME": "Home", "END": "End", "TAB": "Tab", "ESC": "Esc", "PRTSC": "Print Screen",
	"LBUTTON": "Left click", "RBUTTON": "Right click", "MBUTTON": "Middle click",
	"MULTIPLY": "Num *", "ADD": "Num +", "SUBTRACT": "Num -", "DECIMAL": "Num .", "DIVIDE": "Num /",
}

func Label(name string) string {
	if p, ok := pretty[name]; ok {
		return p
	}
	if n, ok := strings.CutPrefix(name, "NUMPAD"); ok {
		return "Num " + n
	}
	return name
}

// String is the combination the way people write it, e.g. "Ctrl + ←".
func (c Combo) String() string {
	var p []string
	for _, m := range []string{"ctrl", "alt", "shift", "win"} {
		if c.Need[m] {
			p = append(p, strings.ToUpper(m[:1])+m[1:])
		}
	}
	for _, k := range c.Main {
		p = append(p, Label(k))
	}
	return strings.Join(p, " + ")
}

// GameKeys are Zenless Zone Zero's default PC controls that a mod hotkey would
// also trigger. Clicks are left out because mod menus use them on purpose.
var GameKeys = map[string]string{
	"W": "move", "A": "move", "S": "move", "D": "move", "F": "interact", "E": "special attack", "Q": "ultimate",
	"C": "switch agent", "SPACE": "switch agent", "M": "travel", "B": "storage",
	"F1": "events", "F2": "compendium", "F3": "city fund", "F4": "signal search", "F5": "store",
}

// Free returns up to n easy combinations that nothing in used overlaps.
func Free(used []Combo, n int) []string {
	var out []string
	mains := strings.Fields("7 8 9 0 - = [ ] ; ' , . / VK_LEFT VK_RIGHT VK_UP VK_DOWN VK_HOME VK_END VK_INSERT VK_DELETE J K L U I O P H N Y G")
	for _, mod := range []string{"no_modifiers ", "alt no_ctrl no_shift ", "ctrl no_alt no_shift ", "ctrl alt no_shift "} {
	next:
		for _, k := range mains {
			s := mod + k
			c, err := Parse(s)
			if err != nil {
				continue
			}
			for _, u := range used {
				if Overlap(c, u) {
					continue next
				}
			}
			if out = append(out, s); len(out) == n {
				return out
			}
		}
	}
	return out
}
