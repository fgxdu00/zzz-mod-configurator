// Package ini reads and edits 3DMigoto / XXMI mod configs without losing anything.
//
// Every edit this package makes keeps the original line next to the new one, so a
// file can always be turned back into exactly what the mod author shipped:
//
//	;zmc-head baked        the file was baked by this app
//	;zmc-was <line>        the line below replaced <line>
//	;zmc-b <line>          <line> was switched off by a bake
//	;zmc-u <line>          <line> was switched off by the user (one hotkey)
//	;zmc-c <line>          <line> was switched off to hide a "Created by" message
//
// Lines are kept as raw bytes, so unusual encodings and line endings survive.
package ini

import (
	"regexp"
	"strings"
)

type State int

const (
	Live State = iota
	OffBake
	OffUser
	OffCredit
	OffZZBM // commented out by the older "ZZ Bind Manager" app
)

const (
	headLine  = ";zmc-head baked"
	wasPrefix = ";zmc-was "
	bom       = "\xef\xbb\xbf"
)

var prefixes = map[State]string{
	Live: "", OffBake: ";zmc-b ", OffUser: ";zmc-u ", OffCredit: ";zmc-c ", OffZZBM: "; ",
}

// Line is one logical line. Text is its content without any switch-off prefix.
type Line struct {
	Text   string
	EOL    string
	State  State
	Was    string
	HasWas bool
}

// Off reports whether the loader ignores this line because a tool switched it off.
func (l Line) Off() bool { return l.State != Live }

type Doc struct {
	Lines      []Line
	Baked      bool   // baked by this app
	ZZBMHeader string // header line of ZZ Bind Manager, "" if absent
	hasBOM     bool
	eol        string
}

var (
	reSection = regexp.MustCompile(`^\s*\[([^\]]+)\]`)
	reZZBM    = regexp.MustCompile(`^;\s*\[ZZ Bind Manager\] Baked`)
	reProp    = regexp.MustCompile(`(?i)^; \s*(\$\S+|key|back|type|condition|run|smart|wrap|delay|transition\w*|release_\w+)\s*=`)
	reZZBMKey = regexp.MustCompile(`(?i)^; \s*\[key[^\]]*\]`)
)

type phys struct{ text, eol string }

func split(s string) []phys {
	var out []phys
	for len(s) > 0 {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			out = append(out, phys{s, ""})
			break
		}
		if i > 0 && s[i-1] == '\r' {
			out = append(out, phys{s[:i-1], "\r\n"})
		} else {
			out = append(out, phys{s[:i], "\n"})
		}
		s = s[i+1:]
	}
	return out
}

func Parse(data []byte) *Doc {
	s := string(data)
	d := &Doc{eol: "\n"}
	if strings.HasPrefix(s, bom) {
		d.hasBOM = true
		s = s[len(bom):]
	}
	ps := split(s)
	for _, p := range ps {
		if p.eol != "" {
			d.eol = p.eol
			break
		}
	}
	i := 0
	if i < len(ps) && ps[i].text == headLine {
		d.Baked = true
		i++
	}
	if i < len(ps) && reZZBM.MatchString(ps[i].text) {
		d.ZZBMHeader = ps[i].text
		i++
	}
	// Inside a key section that ZZ Bind Manager commented out. After an empty line,
	// only lines that look like settings still belong to it, not the author's notes.
	inOld, gap := false, false
	for ; i < len(ps); i++ {
		p := ps[i]
		l := Line{Text: p.text, EOL: p.eol}
		if strings.HasPrefix(p.text, wasPrefix) && i+1 < len(ps) {
			l.HasWas, l.Was = true, p.text[len(wasPrefix):]
			i++
			l.Text, l.EOL = ps[i].text, ps[i].eol
		}
		switch {
		case strings.HasPrefix(l.Text, prefixes[OffBake]):
			l.State = OffBake
		case strings.HasPrefix(l.Text, prefixes[OffUser]):
			l.State = OffUser
		case strings.HasPrefix(l.Text, prefixes[OffCredit]):
			l.State = OffCredit
		case d.ZZBMHeader != "" && reZZBMKey.MatchString(l.Text):
			inOld, gap = true, false
			l.State = OffZZBM
		case inOld && strings.TrimSpace(l.Text) == "":
			gap = true
		case inOld && strings.HasPrefix(l.Text, "; ") && (!gap || reProp.MatchString(l.Text)):
			l.State = OffZZBM
		default:
			inOld = false
		}
		l.Text = l.Text[len(prefixes[l.State]):]
		d.Lines = append(d.Lines, l)
	}
	return d
}

func (d *Doc) Bytes() []byte {
	var b strings.Builder
	if d.hasBOM {
		b.WriteString(bom)
	}
	if d.Baked {
		b.WriteString(headLine + d.eol)
	}
	if d.ZZBMHeader != "" {
		b.WriteString(d.ZZBMHeader + d.eol)
	}
	for _, l := range d.Lines {
		if l.HasWas {
			e := l.EOL
			if e == "" {
				e = d.eol
			}
			b.WriteString(wasPrefix + l.Was + e)
		}
		b.WriteString(prefixes[l.State] + l.Text + l.EOL)
	}
	return []byte(b.String())
}

// replace changes a line and remembers the original. Going back to the original
// text drops the note again.
func (d *Doc) replace(i int, text string) {
	l := &d.Lines[i]
	if l.Text == text {
		return
	}
	if !l.HasWas {
		l.HasWas, l.Was = true, l.Text
	}
	l.Text = text
	if l.Text == l.Was {
		l.HasWas, l.Was = false, ""
	}
}

func isCode(text string) bool {
	t := strings.TrimSpace(text)
	return t != "" && t[0] != ';'
}

// Edited reports whether this app has left any mark in the file.
func (d *Doc) Edited() bool {
	if d.Baked {
		return true
	}
	for _, l := range d.Lines {
		if l.HasWas || l.State == OffBake || l.State == OffUser || l.State == OffCredit {
			return true
		}
	}
	return false
}
