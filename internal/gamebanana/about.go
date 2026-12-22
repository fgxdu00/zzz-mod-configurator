package gamebanana

import (
	"context"
	"slices"
	"strings"
	"sync"
	"unicode"
)

const aboutPages = 16

// nicknames are what authors call characters whose own page has another name.
var nicknames = map[string][]string{
	"alexandrina sebastiane": {"rina"}, "luciana de montefio": {"lucy"}, "nekomiya mana": {"nekomata", "neko"},
	"soldier 0 anby": {"soldier 0", "s0"}, "soldier 11": {"soldier 11", "s11"}, "starlight billy": {"starlight"},
	"ju fufu": {"jufufu"}, "zhu yuan": {"zhuyuan"},
}

// filler are parts of names that also stand in the names of other mods.
var filler = strings.Fields("von de the kid king wheel ben jane")

// Words returns the names under which mods mention the character with this category number.
func Words(cats []Category, id int) []string {
	used, self := map[string]int{}, ""
	var walk func([]Category)
	walk = func(cs []Category) {
		for _, c := range cs {
			n := strings.ToLower(c.Name)
			for _, w := range strings.Fields(n) {
				used[w]++
			}
			if c.ID == id {
				self = n
			}
			walk(c.Kids)
		}
	}
	walk(cats)
	if self == "" {
		return nil
	}
	out, parts := slices.Clone(nicknames[self]), strings.Fields(self)
	for _, w := range parts {
		if len(w) > 2 && used[w] == 1 && !slices.Contains(filler, w) {
			out = append(out, w)
		}
	}
	if len(out) == 0 { // "Anby Demara": there is another Anby and another Demara
		out = append(out, parts[0])
	}
	return out
}

// mentions looks for whole words, and for longer names also inside words, as in "MiyabiUI".
func mentions(text string, words []string) bool {
	plain := " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ") + " "
	return slices.ContainsFunc(words, func(w string) bool {
		return strings.Contains(plain, " "+w+" ") || len(w) > 4 && strings.Contains(plain, w)
	})
}

// About returns the mods of a small category whose names mention one of the words. The site
// cannot search for this, so the whole category is read; UI mods, for example, are a few pages.
func (c *Client) About(ctx context.Context, q Query, words []string) (*Page, error) {
	search := strings.Fields(strings.ToLower(q.Search))
	q.Search, q.Page = "", 1
	first, err := c.page(ctx, q)
	if err != nil {
		return nil, err
	}
	pages := make([]*Page, min(aboutPages, max(1, (first.Total+perPage-1)/perPage)))
	pages[0] = first
	var wg sync.WaitGroup
	var mu sync.Mutex
	var problem error
	for n := 1; n < len(pages); n++ {
		wg.Go(func() {
			one := q
			one.Page = n + 1
			p, err := c.page(ctx, one)
			mu.Lock()
			defer mu.Unlock()
			if pages[n] = p; err != nil {
				problem = err
			}
		})
	}
	wg.Wait()
	if problem != nil {
		return nil, problem
	}
	out, seen := &Page{Mods: []Card{}}, map[int]bool{}
	for _, p := range pages {
		for _, m := range p.Mods {
			text := strings.ToLower(m.Name + " " + m.Author)
			if !seen[m.ID] && mentions(m.Name, words) && !slices.ContainsFunc(search, func(w string) bool { return !strings.Contains(text, w) }) {
				seen[m.ID] = true
				out.Mods = append(out.Mods, m)
			}
		}
	}
	out.Total = len(out.Mods)
	return out, nil
}
