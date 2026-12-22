package gamebanana

import (
	"cmp"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
)

// number accepts 5, "5", null and false, because the site is not strict about it.
type number int64

func (n *number) UnmarshalJSON(b []byte) error {
	f, err := strconv.ParseFloat(strings.Trim(string(b), `"`), 64)
	if err == nil {
		*n = number(f)
	}
	return nil
}

// list accepts [] as well as {"0": …} and skips entries it cannot read.
type list[T any] []T

func (l *list[T]) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) != nil {
			return nil
		}
		for _, k := range slices.Sorted(maps.Keys(m)) {
			raw = append(raw, m[k])
		}
	}
	for _, r := range raw {
		var v T
		if json.Unmarshal(r, &v) == nil {
			*l = append(*l, v)
		}
	}
	return nil
}

// lenient reads an object and leaves it empty if the site sent something else.
func lenient(b []byte, v any) error {
	if len(b) > 0 && b[0] == '{' {
		return json.Unmarshal(b, v)
	}
	return nil
}

type named struct {
	ID   int
	Name string
	URL  string
}

func (n *named) UnmarshalJSON(b []byte) error {
	var v struct {
		ID   number `json:"_idRow"`
		Name string `json:"_sName"`
		URL  string `json:"_sProfileUrl"`
	}
	err := lenient(b, &v)
	*n = named{int(v.ID), v.Name, v.URL}
	return err
}

func (n named) id() int {
	if n.ID != 0 {
		return n.ID
	}
	return lastNumber(n.URL)
}

type image struct {
	Base    string `json:"_sBaseUrl"`
	File    string `json:"_sFile"`
	File220 string `json:"_sFile220"`
	File100 string `json:"_sFile100"`
	File530 string `json:"_sFile530"`
	Caption string `json:"_sCaption"`
}

// at returns the address of the picture in about the given width; 0 is the original.
func (i image) at(width int) string {
	f := i.File
	switch {
	case width == 220 && i.File220 != "":
		f = i.File220
	case width == 220 && i.File100 != "": // only the first picture has all sizes
		f = i.File100
	case width == 530 && i.File530 != "":
		f = i.File530
	}
	if f == "" || i.Base == "" {
		return ""
	}
	return strings.TrimSuffix(i.Base, "/") + "/" + f
}

type media struct{ Images list[image] }

func (m *media) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		return m.Images.UnmarshalJSON(b)
	}
	var v struct {
		Images list[image] `json:"_aImages"`
	}
	err := lenient(b, &v)
	m.Images = v.Images
	return err
}

type file struct {
	ID        number `json:"_idRow"`
	Name      string `json:"_sFile"`
	Note      string `json:"_sDescription"`
	Version   string `json:"_sVersion"`
	Size      number `json:"_nFilesize"`
	Added     number `json:"_tsDateAdded"`
	Downloads number `json:"_nDownloadCount"`
	URL       string `json:"_sDownloadUrl"`
	MD5       string `json:"_sMd5Checksum"`
	Result    string `json:"_sAnalysisResult"`
	Verbose   string `json:"_sAnalysisResultVerbose"`
	Virus     string `json:"_sAvResult"`
	Archived  bool   `json:"_bIsArchived"`
}

func (f file) clean(old bool) File {
	out := File{ID: int(f.ID), Name: f.Name, Note: f.Note, Version: f.Version, Size: int64(f.Size), Added: int64(f.Added),
		Downloads: int(f.Downloads), URL: f.URL, MD5: strings.ToLower(f.MD5), Old: old || f.Archived}
	for _, r := range []string{f.Virus, f.Result} {
		if s := strings.ToLower(r); strings.Contains(s, "infect") || strings.Contains(s, "malware") || strings.Contains(s, "malicious") || strings.Contains(s, "virus") {
			out.Unsafe = r
		}
	}
	return out
}

type record struct {
	ID         number     `json:"_idRow"`
	Name       string     `json:"_sName"`
	Added      number     `json:"_tsDateAdded"`
	Updated    number     `json:"_tsDateUpdated"`
	Media      media      `json:"_aPreviewMedia"`
	Submitter  named      `json:"_aSubmitter"`
	Category   named      `json:"_aCategory"`
	Sub        named      `json:"_aSubCategory"`
	Root       named      `json:"_aRootCategory"`
	Super      named      `json:"_aSuperCategory"`
	Likes      number     `json:"_nLikeCount"`
	Views      number     `json:"_nViewCount"`
	Downloads  number     `json:"_nDownloadCount"`
	Posts      number     `json:"_nPostCount"`
	Version    string     `json:"_sVersion"`
	Summary    string     `json:"_sDescription"`
	Text       string     `json:"_sText"`
	Old        bool       `json:"_bIsObsolete"`
	NSFW       bool       `json:"_bIsNsfw"`
	Visibility string     `json:"_sInitialVisibility"`
	Files      list[file] `json:"_aFiles"`
	OldFiles   list[file] `json:"_aArchivedFiles"`
}

func (r record) card() Card {
	c := Card{ID: int(r.ID), Name: strings.TrimSpace(r.Name), Author: r.Submitter.Name, Category: r.Category.Name, Added: int64(r.Added),
		Updated: int64(max(r.Updated, r.Added)), Likes: int(r.Likes), Views: int(r.Views), Downloads: int(r.Downloads), Old: r.Old}
	root := cmp.Or(r.Root.Name, r.Super.Name)
	c.Category = cmp.Or(c.Category, r.Sub.Name, root)
	c.Folder = folder(root, c.Category)
	if len(r.Media.Images) > 0 {
		c.Image = r.Media.Images[0].at(530)
	}
	// "warn" is for things like swimsuits. The other lists have no such level, only yes or no.
	c.Adult = r.Visibility == "hide" || r.Visibility == "" && r.NSFW
	return c
}

// folder names the folder like the mod manager does: characters have their own, the rest goes by kind.
func folder(root, category string) string {
	if strings.HasSuffix(category, "Skins") {
		return "Other Misc" // for no character in particular
	}
	if root != "" && !strings.HasSuffix(root, "Skins") {
		category = root
	}
	return strings.ReplaceAll(category, "/", " ")
}

func lastNumber(address string) int {
	n, _ := strconv.Atoi(path.Base(strings.TrimSuffix(address, "/")))
	return n
}

// ModID reads the mod number from an address such as https://gamebanana.com/mods/697601.
func ModID(address string) int {
	rest, ok := strings.CutPrefix(address, Site+"/mods/")
	if !ok {
		return 0
	}
	rest, _, _ = strings.Cut(rest, "?")
	rest, _, _ = strings.Cut(rest, "#")
	n, _ := strconv.Atoi(strings.Trim(rest, "/"))
	return n
}

func sortedValues(m map[string]any) []any {
	out := []any{}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, m[k])
	}
	return out
}
