// Package gamebanana reads mods, pictures and files from gamebanana.com.
package gamebanana

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	Site      = "https://gamebanana.com"
	ImageSite = "https://images.gamebanana.com"
	GameID    = 19567 // Zenless Zone Zero

	userAgent = "Mozilla/5.0 (compatible; ModBrowser/1.0)"
	perPage   = 50
	keepFor   = 5 * time.Minute // answers are reused this long
	keepOld   = 24 * time.Hour  // and shown this long if the site is down
	tries     = 4
)

var (
	ErrOffline = errors.New("GameBanana cannot be reached. Check the internet connection and try again")
	ErrBusy    = errors.New("GameBanana is not answering properly right now. Try again in a minute")
	ErrGone    = errors.New("this mod is not on GameBanana any more, or it is private")
)

type Client struct {
	Site   string
	HTTP   *http.Client
	Files  *http.Client      // for several connections per file
	Piece  int64             // how much of a file one connection takes at a time
	Pause  time.Duration     // before the second try; doubles after that
	Log    func(line string) // may be nil
	slots  chan struct{}
	mu     sync.Mutex
	cache  map[string]*answer
	gone   map[int]bool              // mods that no longer exist
	paused time.Time                 // the site asked us to wait until then
	trust  func(address string) bool // for tests with several servers
}

type answer struct {
	ready chan struct{}
	at    time.Time
	body  []byte
	err   error
}

func New() *Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	t.TLSHandshakeTimeout = 10 * time.Second
	t.ResponseHeaderTimeout = 20 * time.Second
	t.MaxIdleConnsPerHost = 8
	// HTTP/2 would put all parts of a file into one connection.
	one := t.Clone()
	one.ResponseHeaderTimeout = patience
	one.ForceAttemptHTTP2, one.Protocols = false, new(http.Protocols)
	one.Protocols.SetHTTP1(true)
	one.TLSClientConfig, one.TLSNextProto = nil, nil // the copy would still offer HTTP/2 to the server
	return &Client{Site: Site, HTTP: &http.Client{Transport: t}, Files: &http.Client{Transport: one}, Piece: 4 << 20, Pause: 600 * time.Millisecond, slots: make(chan struct{}, 4), cache: map[string]*answer{}, gone: map[int]bool{}}
}

// get returns the JSON at path. Equal requests at the same time share one download, recent
// answers are reused, and an older answer is better than an error.
func (c *Client) get(ctx context.Context, path string, fresh bool) ([]byte, error) {
	c.mu.Lock()
	old := c.cache[path]
	if old != nil {
		select {
		case <-old.ready:
			if !fresh && time.Since(old.at) < keepFor {
				c.mu.Unlock()
				return old.body, old.err
			}
		default:
			c.mu.Unlock()
			return old.wait(ctx)
		}
	}
	a := &answer{ready: make(chan struct{})}
	c.cache[path] = a
	c.trim()
	c.mu.Unlock()

	// The download goes on if the page is left, so coming back is instant.
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), 75*time.Second)
		defer stop()
		body, err := c.fetch(ctx, path)
		c.mu.Lock()
		defer c.mu.Unlock()
		a.at, a.body, a.err = time.Now(), body, err
		if err != nil {
			delete(c.cache, path)
			if old != nil && old.err == nil && time.Since(old.at) < keepOld && !errors.Is(err, ErrGone) {
				a.body, a.err = old.body, nil
				c.cache[path] = old
			}
		}
		close(a.ready)
	}()
	return a.wait(ctx)
}

func (a *answer) wait(ctx context.Context) ([]byte, error) {
	select {
	case <-a.ready:
		return a.body, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// forget drops a finished answer, so the next request goes to the site.
func (c *Client) forget(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a := c.cache[path]; a != nil {
		select {
		case <-a.ready:
			delete(c.cache, path)
		default:
		}
	}
}

// trim forgets the oldest answers once there are many.
func (c *Client) trim() {
	for len(c.cache) > 400 {
		first, when := "", time.Now()
		for k, a := range c.cache {
			select {
			case <-a.ready:
				if a.at.Before(when) {
					first, when = k, a.at
				}
			default:
			}
		}
		if first == "" {
			return
		}
		delete(c.cache, first)
	}
}

func (c *Client) fetch(ctx context.Context, path string) (body []byte, err error) {
	pause := c.Pause
	for n := range tries {
		if n > 0 {
			if e := sleep(ctx, pause); e != nil {
				return nil, err
			}
			pause *= 2
		}
		var again bool
		if body, again, err = c.once(ctx, path); err == nil || !again {
			return body, err
		}
	}
	return nil, err
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) once(ctx context.Context, path string) (body []byte, again bool, err error) {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return nil, false, ErrOffline
	}
	c.mu.Lock()
	wait := time.Until(c.paused)
	c.mu.Unlock()
	if wait > 0 && sleep(ctx, wait) != nil {
		return nil, false, ErrBusy
	}
	ctx, stop := context.WithTimeout(ctx, 25*time.Second)
	defer stop()
	res, err := c.Do(ctx, c.Site+path, nil)
	if err != nil {
		return nil, true, ErrOffline
	}
	defer res.Body.Close()
	body, err = io.ReadAll(io.LimitReader(res.Body, 16<<20))
	switch {
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable:
		if s, e := strconv.Atoi(res.Header.Get("Retry-After")); e == nil && s > 0 {
			c.mu.Lock()
			c.paused = time.Now().Add(time.Duration(min(s, 20)) * time.Second)
			c.mu.Unlock()
		}
		return nil, true, ErrBusy
	case res.StatusCode >= 500:
		return nil, true, ErrBusy
	case err == nil && refused(body) != nil:
		return nil, false, refused(body)
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return nil, false, ErrGone
	case err != nil:
		return nil, true, ErrOffline
	case res.StatusCode != http.StatusOK || !json.Valid(body): // an empty answer, or a page that checks for robots
		return nil, true, ErrBusy
	}
	return body, false, nil
}

// A refusal is an error message from the site itself, for example about a mod that was deleted.
type refusal struct{ body string }

func (r *refusal) Error() string { return ErrGone.Error() }
func (r *refusal) Unwrap() error { return ErrGone }

func refused(body []byte) error {
	var v struct {
		Code string `json:"_sErrorCode"`
	}
	if lenient(body, &v) == nil && v.Code != "" {
		return &refusal{string(body)}
	}
	return nil
}

// Do sends one plain GET request. The caller closes the body.
func (c *Client) Do(ctx context.Context, address string, header map[string]string) (*http.Response, error) {
	return c.send(ctx, c.HTTP, address, header)
}

func (c *Client) send(ctx context.Context, by *http.Client, address string, header map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	return by.Do(req)
}

/* ---------- lists ---------- */

type Query struct {
	Category int
	Member   int
	Search   string
	Sort     string
	Page     int
	Fresh    bool
}

type Page struct {
	Mods  []Card `json:"mods"`
	Total int    `json:"total"`
	More  bool   `json:"more"`

	Similar bool `json:"similar"` // nothing matches exactly, so these are close ones
}

type Card struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Author    string `json:"author"`
	Category  string `json:"category"`
	Folder    string `json:"folder"` // where the mod manager would put it
	Image     string `json:"image"`
	Added     int64  `json:"added"`
	Updated   int64  `json:"updated"`
	Likes     int    `json:"likes"`
	Views     int    `json:"views"`
	Downloads int    `json:"downloads"`
	Adult     bool   `json:"adult"`
	Old       bool   `json:"old"` // marked as obsolete by its author
}

var sorts = map[string]string{
	"updated": "Generic_NewAndUpdated", "new": "Generic_Newest", "downloads": "Generic_MostDownloaded",
	"likes": "Generic_MostLiked", "views": "Generic_MostViewed",
}

// List returns one page of mods. The site only finds a text as a whole and only in names, so
// several words are looked up one by one here.
func (c *Client) List(ctx context.Context, q Query) (*Page, error) {
	q.Search = strings.Join(strings.Fields(strings.ReplaceAll(q.Search, ",", " ")), " ")
	if strings.Contains(q.Search, " ") {
		return c.words(ctx, q)
	}
	p, err := c.page(ctx, q)
	if err == nil && len(p.Mods) == 0 && q.Search != "" && q.Page <= 1 && q.Category == 0 && q.Member == 0 {
		return c.search(ctx, q)
	}
	return p, err
}

const wordPages = 6

// words finds the mods that have every word in their name, character or author.
func (c *Client) words(ctx context.Context, q Query) (*Page, error) {
	words := strings.Fields(strings.ToLower(q.Search))
	if len(words) > 5 {
		words = words[:5]
	}
	out, seen := &Page{Mods: []Card{}}, map[int]bool{}
	pages := make([][wordPages]*Page, len(words))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var problem error
	load := func(w, n int) *Page {
		one := q
		one.Search, one.Page = words[w], n+1
		p, err := c.page(ctx, one)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			problem = err
			return nil
		}
		pages[w][n] = p
		return p
	}
	for w := range words {
		wg.Go(func() {
			first := load(w, 0)
			if first == nil {
				return
			}
			for n := 1; n < min(wordPages, (first.Total+perPage-1)/perPage); n++ {
				wg.Go(func() { load(w, n) })
			}
		})
	}
	wg.Wait()
	if problem != nil {
		return nil, problem
	}
	for _, list := range pages {
		for _, p := range list {
			if p == nil {
				continue
			}
			for _, m := range p.Mods {
				text := strings.ToLower(m.Name + " " + m.Category + " " + m.Author)
				if !seen[m.ID] && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
					seen[m.ID] = true
					out.Mods = append(out.Mods, m)
				}
			}
		}
	}
	if len(out.Mods) == 0 && q.Category == 0 && q.Member == 0 {
		return c.search(ctx, q)
	}
	rank := func(m Card) int64 {
		switch q.Sort {
		case "new":
			return m.Added
		case "likes":
			return int64(m.Likes)
		case "views", "downloads": // lists have no download numbers
			return int64(m.Views)
		}
		return m.Updated
	}
	slices.SortStableFunc(out.Mods, func(a, b Card) int { return cmp.Compare(rank(b), rank(a)) })
	out.Total = len(out.Mods)
	return out, nil
}

// search uses the site's own search, which also looks into descriptions and forgives typing errors.
func (c *Client) search(ctx context.Context, q Query) (*Page, error) {
	v := url.Values{"_sModelName": {"Mod"}, "_sOrder": {"best_match"}, "_idGameRow": {strconv.Itoa(GameID)}, "_sSearchString": {q.Search}, "_nPage": {"1"}, "_nPerpage": {"15"}}
	p, err := c.records(ctx, "/apiv11/Util/Search/Results?"+v.Encode(), q.Fresh)
	if errors.Is(err, ErrGone) {
		return &Page{Mods: []Card{}}, nil // the text is too short
	}
	if err == nil {
		p = &Page{Mods: p.Mods, Total: len(p.Mods), Similar: true}
	}
	return p, err
}

func (c *Client) page(ctx context.Context, q Query) (*Page, error) {
	v := url.Values{}
	v.Set("_nPerpage", strconv.Itoa(perPage))
	v.Set("_nPage", strconv.Itoa(max(q.Page, 1)))
	v.Set("_aFilters[Generic_Game]", strconv.Itoa(GameID))
	if q.Category > 0 {
		v.Set("_aFilters[Generic_Category]", strconv.Itoa(q.Category))
	}
	if q.Member > 0 {
		v.Set("_aFilters[Generic_Submitter]", strconv.Itoa(q.Member))
	}
	if q.Search != "" {
		v.Set("_aFilters[Generic_Name]", "contains,"+q.Search)
	}
	if s := sorts[q.Sort]; s != "" {
		v.Set("_sSort", s)
	}
	return c.records(ctx, "/apiv11/Mod/Index?"+v.Encode(), q.Fresh)
}

func (c *Client) records(ctx context.Context, path string, fresh bool) (*Page, error) {
	b, err := c.get(ctx, path, fresh)
	if err != nil {
		return nil, err
	}
	var in struct {
		Meta struct {
			Count int  `json:"_nRecordCount"`
			Done  bool `json:"_bIsComplete"`
		} `json:"_aMetadata"`
		Records list[record] `json:"_aRecords"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, ErrBusy
	}
	p := &Page{Mods: []Card{}, Total: in.Meta.Count, More: !in.Meta.Done && len(in.Records) > 0}
	for _, r := range in.Records {
		p.Mods = append(p.Mods, r.card())
	}
	return p, nil
}

/* ---------- one mod ---------- */

type Picture struct {
	Small   string `json:"small"`
	Large   string `json:"large"`
	Caption string `json:"caption"`
}

type File struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Note      string `json:"note"`
	Version   string `json:"version"`
	Size      int64  `json:"size"`
	Added     int64  `json:"added"`
	Downloads int    `json:"downloads"`
	Unsafe    string `json:"unsafe,omitempty"` // what the site's virus check found
	Old       bool   `json:"old"`
	URL       string `json:"-"`
	MD5       string `json:"-"`
}

type Mod struct {
	Card
	MemberID   int       `json:"memberId"`
	CategoryID int       `json:"categoryId"`
	URL        string    `json:"url"`
	Version    string    `json:"version"`
	Summary    string    `json:"summary"`
	Text       string    `json:"text"` // HTML written by the author; the window cleans it
	Pictures   []Picture `json:"pictures"`
	Files      []File    `json:"files"`
	Comments   int       `json:"comments"`
}

func (c *Client) Mod(ctx context.Context, id int, fresh bool) (*Mod, error) {
	b, err := c.get(ctx, fmt.Sprintf("/apiv11/Mod/%d/ProfilePage", id), fresh)
	if err != nil {
		return nil, err
	}
	var r record
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, ErrBusy
	}
	if r.ID == 0 {
		return nil, ErrGone
	}
	m := &Mod{
		Card: r.card(), MemberID: r.Submitter.ID, CategoryID: r.Category.id(), Version: r.Version, Summary: r.Summary,
		Text: r.Text, Comments: int(r.Posts), Pictures: []Picture{}, Files: []File{}, URL: fmt.Sprintf("%s/mods/%d", Site, r.ID),
	}
	for _, i := range r.Media.Images {
		m.Pictures = append(m.Pictures, Picture{Small: i.at(220), Large: i.at(0), Caption: i.Caption})
	}
	for n, list := range [][]file{r.Files, r.OldFiles} {
		for _, f := range list {
			m.Files = append(m.Files, f.clean(n == 1))
		}
	}
	return m, nil
}

/* ---------- comments ---------- */

type Comment struct {
	Author string `json:"author"`
	Text   string `json:"text"`
	Added  int64  `json:"added"`
	Likes  int    `json:"likes"`
}

type post struct {
	Text   string `json:"_sText"`
	Added  number `json:"_tsDateAdded"`
	Likes  number `json:"_nLikeCount"`
	Poster named  `json:"_aPoster"`
}

func (c *Client) Comments(ctx context.Context, id, page int) ([]Comment, bool, error) {
	b, err := c.get(ctx, fmt.Sprintf("/apiv11/Mod/%d/Posts?_nPage=%d&_nPerpage=15&_sSort=popular", id, max(page, 1)), false)
	if err != nil {
		return nil, false, err
	}
	var in struct {
		Meta struct {
			Done bool `json:"_bIsComplete"`
		} `json:"_aMetadata"`
		Records list[post] `json:"_aRecords"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, false, ErrBusy
	}
	out := []Comment{}
	for _, r := range in.Records {
		if r.Text != "" {
			out = append(out, Comment{Author: r.Poster.Name, Text: r.Text, Added: int64(r.Added), Likes: int(r.Likes)})
		}
	}
	return out, !in.Meta.Done && len(in.Records) > 0, nil
}

/* ---------- installed mods ---------- */

// Many returns the cards of the given mods. Mods that are gone are left out.
// With fresh, only a new answer counts, so it fails when the site cannot be reached.
func (c *Client) Many(ctx context.Context, ids []int, fresh bool) ([]Card, error) {
	out := []Card{}
	for len(ids) > 0 {
		part := ids[:min(len(ids), perPage)]
		ids = ids[len(part):]
		cards, err := c.some(ctx, part, fresh)
		if err != nil {
			return nil, err
		}
		out = append(out, cards...)
	}
	return out, nil
}

var missing = regexp.MustCompile(`Mod\.(\d+)`)

// some asks for up to one page of mods. The site refuses the whole request if one of them does
// not exist, so those are taken out and the rest is asked for again.
func (c *Client) some(ctx context.Context, ids []int, fresh bool) ([]Card, error) {
	if fresh { // a page can come back
		c.mu.Lock()
		for _, id := range ids {
			delete(c.gone, id)
		}
		c.mu.Unlock()
	}
	for {
		c.mu.Lock()
		ids = slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return c.gone[id] })
		c.mu.Unlock()
		if len(ids) == 0 {
			return nil, nil
		}
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = strconv.Itoa(id)
		}
		path := "/apiv6/Mod/Multi?_csvRowIds=" + strings.Join(names, ",") +
			"&_csvProperties=_idRow,_sName,_sProfileUrl,_tsDateAdded,_tsDateUpdated,_aPreviewMedia,_aSubmitter,_aCategory,_bIsNsfw,_bIsObsolete,_nLikeCount,_nViewCount,_nDownloadCount"
		if fresh {
			c.forget(path)
		}
		b, err := c.get(ctx, path, false)
		var no *refusal
		if errors.As(err, &no) {
			found := false
			c.mu.Lock()
			for _, m := range missing.FindAllStringSubmatch(no.body, -1) {
				id, _ := strconv.Atoi(m[1])
				if slices.Contains(ids, id) {
					c.gone[id], found = true, true
				}
			}
			c.mu.Unlock()
			if found {
				continue
			}
		}
		if err != nil {
			return nil, err
		}
		var rs list[record]
		if err := json.Unmarshal(b, &rs); err != nil {
			return nil, ErrBusy
		}
		out := []Card{}
		for _, r := range rs {
			if r.ID != 0 {
				out = append(out, r.card())
			}
		}
		return out, nil
	}
}

/* ---------- categories ---------- */

type Category struct {
	ID    int        `json:"id"`
	Name  string     `json:"name"`
	Icon  string     `json:"icon"`
	Count int        `json:"count"`
	Kids  []Category `json:"kids"`
}

func (c *Client) Categories(ctx context.Context) ([]Category, []byte, error) {
	b, err := c.get(ctx, fmt.Sprintf("/apiv13/Util/ModCategory/NestedStructure?_idGameRow=%d", GameID), false)
	if err != nil {
		return nil, nil, err
	}
	cs := ParseCategories(b)
	if len(cs) == 0 {
		return nil, nil, ErrBusy
	}
	return cs, b, nil
}

// ParseCategories finds the category tree in the answer, whatever the lists in it are called.
func ParseCategories(b []byte) []Category {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	return tree(v)
}

func tree(v any) []Category {
	switch v := v.(type) {
	case []any:
		out := []Category{}
		for _, x := range v {
			out = append(out, tree(x)...)
		}
		return out
	case map[string]any:
		str := func(k string) string { s, _ := v[k].(string); return s }
		num := func(k string) int { n, _ := v[k].(float64); return int(n) }
		kids := []Category{}
		for _, x := range sortedValues(v) {
			switch x.(type) {
			case []any, map[string]any:
				kids = append(kids, tree(x)...)
			}
		}
		c := Category{ID: num("_idRow"), Name: strings.TrimSpace(str("_sName")), Icon: str("_sIconUrl"), Count: num("_nItemCount"), Kids: kids}
		if c.ID == 0 {
			c.ID = lastNumber(str("_sProfileUrl") + str("_sUrl"))
		}
		if c.ID == 0 || c.Name == "" {
			return kids
		}
		return []Category{c}
	}
	return nil
}
