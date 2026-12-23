package update

import (
	"archive/zip"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

const (
	// Repo is where the releases are.
	Repo = "https://github.com/fgxdu00/zzz-mod-configurator"
	api  = "https://api.github.com/repos/fgxdu00/zzz-mod-configurator"

	userAgent  = "Mozilla/5.0 (compatible; ModBrowser/1.0)"
	checkEvery = 6 * time.Hour
	checkAgain = 10 * time.Minute // after an error
	maxFile    = 300 << 20
	quiet      = 30 * time.Second // without any data
)

var (
	errOffline = errors.New("GitHub cannot be reached. Check the internet connection and try again")
	errBusy    = errors.New("GitHub is not answering properly right now. Try again later")
)

// Release is a published version of the app.
type Release struct {
	Version string    `json:"version"`
	Notes   string    `json:"notes"`
	Page    string    `json:"page"`
	Time    time.Time `json:"time"`

	file, sum string // address and SHA-256 of the .zip
	size      int64
}

// State is what the window shows.
type State struct {
	Version  string    `json:"version"`
	Mode     string    `json:"mode"`     // "" installs updates by itself, "tell" only tells about them, "off" does not look
	Ready    bool      `json:"ready"`    // a new version waits for a restart
	Waiting  string    `json:"waiting"`  // that version
	Previous string    `json:"previous"` // the version to go back to
	Skipped  bool      `json:"skipped"`  // the user went back from the newest version
	Newest   string    `json:"newest"`   // a newer version than this one, if there is one
	News     []Release `json:"news"`     // the newer versions, or this one
	Checking bool      `json:"checking"`
	Checked  time.Time `json:"checked,omitzero"`
	Loading  bool      `json:"loading"`
	Got      int64     `json:"got"`
	Total    int64     `json:"total"`
	Error    string    `json:"error"`
	Updated  bool      `json:"updated"` // this is the first start of this version
}

// Updater looks for releases and gets them.
type Updater struct {
	Place
	Store *store.Store
	API   string // the address of the repository in GitHub's API
	Files string // what the address of a file has to start with
	HTTP  *http.Client

	updated bool
	work    sync.Mutex // one check or download at a time

	mu       sync.Mutex
	list     []Release
	checking bool
	checked  time.Time
	tried    time.Time
	loading  bool
	got      int64
	total    int64
	failed   error
}

// New makes an updater. test is the address of a stand-in for GitHub, or empty.
func New(p Place, st *store.Store, test string) *Updater {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: 15 * time.Second}).DialContext
	t.ResponseHeaderTimeout = quiet
	u := &Updater{Place: p, Store: st, API: api, Files: Repo + "/releases/download/", HTTP: &http.Client{Transport: t}}
	if test != "" {
		u.API, u.Files = test, test+"/"
	}
	if set, err := st.Settings(); err == nil && set.Last != p.Version {
		u.updated = Compare(p.Version, set.Last) > 0 && parse(set.Last) != nil
		set.Last = p.Version
		st.SaveSettings(set)
	}
	return u
}

// Run looks for updates now and every few hours, until ctx ends.
func (u *Updater) Run(ctx context.Context) {
	os.Remove(u.part()) // from a download that was cut off
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if set, err := u.Store.Settings(); err == nil && set.Updates != "off" && u.due() {
			u.Check(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (u *Updater) due() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.failed != nil {
		return time.Since(u.tried) > checkAgain
	}
	return time.Since(u.tried) > checkEvery
}

// Check looks for a new version. It also gets it if the user wants that.
func (u *Updater) Check(ctx context.Context) error {
	if !u.work.TryLock() {
		return nil // it is under way
	}
	defer u.work.Unlock()
	u.set(func() { u.checking, u.failed, u.tried = true, nil, time.Now() })
	list, err := u.releases(ctx)
	u.set(func() {
		u.checking, u.failed = false, err
		if err == nil {
			u.list, u.checked = list, time.Now()
		}
	})
	if err != nil {
		return err
	}
	set, err := u.Store.Settings()
	if err != nil || set.Updates != "" {
		return err
	}
	if r := u.newest(); r != nil && Compare(r.Version, set.SkipUpdate) > 0 {
		return u.get(ctx, *r)
	}
	return nil
}

// Get downloads the newest version because the user asked for it.
func (u *Updater) Get(ctx context.Context) error {
	if !u.work.TryLock() {
		return nil
	}
	defer u.work.Unlock()
	if r := u.newest(); r != nil {
		return u.get(ctx, *r)
	}
	return nil
}

// newest is the newest release if it is newer than this version. The one that runs may be newer than
// all releases, and is never replaced by an older one.
func (u *Updater) newest() *Release {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.list) == 0 || Compare(u.list[0].Version, u.Version) <= 0 {
		return nil
	}
	r := u.list[0]
	return &r
}

func (u *Updater) set(f func()) { u.mu.Lock(); defer u.mu.Unlock(); f() }

// State tells how things are.
func (u *Updater) State() State {
	set, _ := u.Store.Settings()
	s := State{Version: u.Version, Mode: set.Updates, Ready: u.Ready(), Previous: u.Previous(), Updated: u.updated, News: []Release{}}
	if s.Ready {
		s.Waiting = fileVersion(u.new())
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	s.Checking, s.Checked, s.Loading, s.Got, s.Total = u.checking, u.checked, u.loading, u.got, u.total
	if u.failed != nil {
		s.Error = u.failed.Error()
	}
	for _, r := range u.list {
		if Compare(r.Version, u.Version) > 0 {
			s.News = append(s.News, r)
		}
	}
	if len(s.News) > 0 {
		s.Newest = s.News[0].Version
		s.Skipped = Compare(s.Newest, set.SkipUpdate) <= 0
		return s
	}
	for _, r := range u.list {
		if Compare(r.Version, u.Version) == 0 {
			s.News = append(s.News, r)
		}
	}
	return s
}

// SetMode saves how the app handles updates.
func (u *Updater) SetMode(mode string) error {
	if mode != "" && mode != "tell" && mode != "off" {
		return errors.New("there is no such choice")
	}
	set, err := u.Store.Settings()
	if err != nil {
		return err
	}
	set.Updates = mode
	return u.Store.SaveSettings(set)
}

// Return puts the previous version back. The app then does not get the newer ones that are known now
// by itself again.
func (u *Updater) Return() error {
	set, err := u.Store.Settings()
	if err != nil {
		return err
	}
	skip := u.Version
	if u.Ready() && Compare(fileVersion(u.new()), skip) > 0 {
		skip = fileVersion(u.new())
	}
	if r := u.newest(); r != nil && Compare(r.Version, skip) > 0 {
		skip = r.Version
	}
	if err := u.GoBack(); err != nil {
		return err
	}
	set.SkipUpdate = skip
	u.Store.SaveSettings(set) // without it, the newer version is offered once more
	return nil
}

func (u *Updater) ask(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := u.HTTP.Do(req)
	if err != nil {
		return nil, errOffline
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, errBusy
	}
	return res, nil
}

// releases lists the published versions, newest first. Drafts and test versions do not count, and
// neither do releases without a file for this app.
func (u *Updater) releases(ctx context.Context) ([]Release, error) {
	ctx, stop := context.WithTimeout(ctx, time.Minute)
	defer stop()
	res, err := u.ask(ctx, u.API+"/releases?per_page=30")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var raw []struct {
		Tag        string    `json:"tag_name"`
		Body       string    `json:"body"`
		Page       string    `json:"html_url"`
		Time       time.Time `json:"published_at"`
		Draft      bool      `json:"draft"`
		Prerelease bool      `json:"prerelease"`
		Assets     []struct {
			Name   string `json:"name"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
			URL    string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&raw) != nil {
		return nil, errBusy
	}
	list := []Release{}
	for _, x := range raw {
		v := strings.TrimPrefix(x.Tag, "v")
		if x.Draft || x.Prerelease || parse(v) == nil {
			continue
		}
		for _, f := range x.Assets {
			sum, ok := strings.CutPrefix(f.Digest, "sha256:")
			if ok && len(sum) == 64 && f.Name == "ZZZ-Mod-Configurator-"+v+".zip" && strings.HasPrefix(f.URL, u.Files) && f.Size > 0 && f.Size < maxFile {
				list = append(list, Release{Version: v, Notes: x.Body, Page: x.Page, Time: x.Time, file: f.URL, sum: sum, size: f.Size})
				break
			}
		}
	}
	sortReleases(list)
	return list, nil
}

func (p Place) part() string { return filepath.Join(p.dir, "download.zip") }

// get puts a release where the app takes it at the next start.
func (u *Updater) get(ctx context.Context, r Release) (err error) {
	if u.Ready() && Compare(fileVersion(u.new()), r.Version) >= 0 {
		return nil // it is there, or an even newer one
	}
	u.set(func() { u.loading, u.failed, u.got, u.total = true, nil, 0, r.size })
	defer func() { u.set(func() { u.loading, u.failed = false, err }) }()
	if err := os.MkdirAll(u.dir, 0o755); err != nil {
		return fmt.Errorf("the update cannot be saved next to the app: %w", err)
	}
	defer os.Remove(u.part())
	for try := range 3 {
		if try > 0 {
			select {
			case <-time.After(time.Duration(try) * 2 * time.Second):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err = u.load(ctx, r); err == nil {
			return u.unpack(r)
		}
	}
	return err
}

func (u *Updater) load(ctx context.Context, r Release) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	watch := time.AfterFunc(quiet, stop)
	defer watch.Stop()
	res, err := u.ask(ctx, r.file)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	f, err := os.Create(u.part())
	if err != nil {
		return fmt.Errorf("the update cannot be saved next to the app: %w", err)
	}
	defer f.Close()
	u.set(func() { u.got = 0 })
	h, buf := sha256.New(), make([]byte, 64<<10)
	for n := int64(0); ; {
		k, err := res.Body.Read(buf)
		if k > 0 {
			watch.Reset(quiet)
			if n += int64(k); n > r.size {
				return errBusy
			}
			h.Write(buf[:k])
			if _, err := f.Write(buf[:k]); err != nil {
				return err
			}
			u.set(func() { u.got = n })
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return errOffline
		}
	}
	if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(r.sum) {
		return errors.New("the update did not arrive as it was published, so it was not used")
	}
	return f.Close()
}

// unpack takes the app out of the .zip. The name changes last, so nobody sees half a file.
func (u *Updater) unpack(r Release) error {
	z, err := zip.OpenReader(u.part())
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		if path.Base(f.Name) != filepath.Base(u.new()) || f.UncompressedSize64 > maxFile {
			continue
		}
		tmp := u.new() + ".part"
		defer os.Remove(tmp)
		if err := copyOut(f, tmp); err != nil {
			return err
		}
		if !whole(tmp) || Compare(fileVersion(tmp), r.Version) != 0 {
			break
		}
		os.Remove(u.new())
		return os.Rename(tmp, u.new())
	}
	return fmt.Errorf("the release %s does not contain that version of the app", r.Version)
}

func copyOut(f *zip.File, to string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, maxFile))
	return cmp.Or(err, out.Sync(), out.Close())
}
