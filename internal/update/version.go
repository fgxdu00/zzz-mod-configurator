package update

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// parse reads a version such as 2.7.0. It returns nil for anything else.
func parse(v string) []int {
	out := []int{}
	for s := range strings.SplitSeq(v, ".") {
		n, err := strconv.ParseUint(s, 10, 31)
		if err != nil {
			return nil
		}
		out = append(out, int(n))
	}
	for len(out) > 0 && out[len(out)-1] == 0 {
		out = out[:len(out)-1] // 2.7 is 2.7.0
	}
	return out
}

// Compare tells which version is newer, like cmp.Compare. An unknown version is older than all others.
func Compare(a, b string) int { return slices.Compare(parse(a), parse(b)) }

func sortReleases(list []Release) {
	slices.SortStableFunc(list, func(a, b Release) int { return Compare(b.Version, a.Version) })
}

// fileVersion reads the version that Windows shows for a program. It is empty if there is none.
func fileVersion(path string) string {
	f, err := pe.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	s := f.Section(".rsrc")
	if s == nil {
		return ""
	}
	b, err := s.Data()
	if err != nil {
		return ""
	}
	key := []byte{}
	for _, r := range utf16.Encode([]rune("ProductVersion\x00")) {
		key = binary.LittleEndian.AppendUint16(key, r)
	}
	i := bytes.Index(b, key)
	if i < 0 {
		return ""
	}
	text := []uint16{}
	for b = b[i+len(key):]; len(b) >= 2 && len(text) < 40; b = b[2:] {
		c := binary.LittleEndian.Uint16(b)
		if c == 0 {
			if len(text) > 0 {
				break
			}
			continue // the space before the value
		}
		text = append(text, c)
	}
	v := string(utf16.Decode(text))
	if parse(v) == nil {
		return ""
	}
	return v
}
