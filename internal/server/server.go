// Package server connects the window to the app over a private local address.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/app"
	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
	"github.com/fgxdu00/zzz-mod-configurator/internal/library"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
	"github.com/fgxdu00/zzz-mod-configurator/internal/update"
	"github.com/fgxdu00/zzz-mod-configurator/internal/xxmi"
)

const cookie = "zmc"

type Server struct {
	App  *app.App
	UI   fs.FS
	Open func(target string) error // opens a folder or an https address
	// Update is where a new version of the app arrives. Quit ends this one and starts it.
	Update *update.Updater
	Quit   func()

	token string
	host  string
}

// Listen starts the server on this computer only and returns the address to show.
func (s *Server) Listen(addr string) (string, error) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	s.token, s.host = hex.EncodeToString(b), l.Addr().String()
	go http.Serve(l, s.guard(s.routes()))
	return "http://" + s.host + "/?t=" + s.token, nil
}

// images is the only other site the window may load something from: pictures of mods.
func (s *Server) images() string {
	if s.App.GB.Site != gamebanana.Site {
		return s.App.GB.Site
	}
	return gamebanana.ImageSite
}

// guard keeps other programs and websites out: the window gets a secret cookie, and
// changes also need a header that other sites cannot send.
func (s *Server) guard(next http.Handler) http.Handler {
	ok := func(v string) bool { return subtle.ConstantTimeCompare([]byte(v), []byte(s.token)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' "+s.images()+"; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if r.Host != s.host {
			http.Error(w, "wrong address", http.StatusForbidden)
			return
		}
		if t := r.URL.Query().Get("t"); r.URL.Path == "/" && t != "" && ok(t) {
			http.SetCookie(w, &http.Cookie{Name: cookie, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie(cookie)
		if err != nil || !ok(c.Value) || r.Method != http.MethodGet && r.Header.Get("X-ZMC") != "1" {
			http.Error(w, "open the app from its icon", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusBadRequest
		out := map[string]any{"error": err.Error()}
		if errors.Is(err, app.ErrNoFolder) {
			out["needFolder"] = true
		}
		if errors.Is(err, app.ErrChanged) {
			out["changed"] = true
		}
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(out)
		return
	}
	json.NewEncoder(w).Encode(v)
}

// post reads a JSON body into a T, runs f and replies.
func post[T any](f func(T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in T
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&in); err != nil {
			reply(w, nil, err)
			return
		}
		v, err := f(in)
		reply(w, v, err)
	}
}

type none struct{}

func (s *Server) routes() http.Handler {
	a, mux := s.App, http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(s.UI))
	mux.HandleFunc("GET /api/library", func(w http.ResponseWriter, r *http.Request) {
		lib, err := a.Library()
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, map[string]any{"mods": lib.Mods, "dir": lib.Dir}, nil)
	})
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Version()
		reply(w, map[string]string{"version": v}, err)
	})
	mux.HandleFunc("GET /api/mod", func(w http.ResponseWriter, r *http.Request) {
		m := a.Mod(r.URL.Query().Get("id"))
		if m == nil {
			reply(w, nil, errors.New("that mod is not in the mods folder any more"))
			return
		}
		presets, err := a.Store.Presets()
		backups := map[string][]string{}
		for _, f := range m.Files {
			if b := app.OldBackups(f); len(b) > 0 {
				backups[f.Rel] = b
			}
		}
		list := presets[m.Key]
		if list == nil {
			list = []store.Preset{}
		}
		reply(w, map[string]any{"mod": m, "presets": list, "backups": backups, "pictures": m.Pictures()}, err)
	})
	mux.HandleFunc("GET /api/image", func(w http.ResponseWriter, r *http.Request) {
		if m := a.Mod(r.URL.Query().Get("id")); m != nil && m.ImagePath() != "" {
			w.Header().Set("Cache-Control", "private, max-age=600")
			http.ServeFile(w, r, m.ImagePath())
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /api/pictures", func(w http.ResponseWriter, r *http.Request) {
		m := a.Mod(r.URL.Query().Get("id"))
		if m == nil {
			reply(w, nil, errors.New("that mod is not in the mods folder any more"))
			return
		}
		reply(w, m.Pictures(), nil)
	})
	mux.HandleFunc("POST /api/pictures/update", func(w http.ResponseWriter, r *http.Request) {
		post(func(in struct{ Key string }) (any, error) { return a.UpdatePictures(r.Context(), in.Key) })(w, r)
	})
	mux.HandleFunc("GET /api/picture", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		if m := a.Mod(r.URL.Query().Get("id")); m != nil && slices.ContainsFunc(m.Pictures(), func(p library.Picture) bool { return p.Name == name }) {
			w.Header().Set("Cache-Control", "private, max-age=600")
			http.ServeFile(w, r, filepath.Join(m.Dir(), name))
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /api/conflicts", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Conflicts()
		reply(w, v, err)
	})
	mux.HandleFunc("GET /api/backups", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Backups()
		reply(w, v, err)
	})
	mux.HandleFunc("GET /api/keys", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		out := map[string]any{"free": a.FreeKeys(), "clashes": []string{}}
		var err error
		if q.Get("combo") != "" {
			out["clashes"], err = a.CheckKeys(q.Get("combo"), q.Get("mod"))
		}
		reply(w, out, err)
	})
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Settings()
		reply(w, map[string]any{"settings": v, "dataDir": a.Store.Dir, "isAdmin": xxmi.Admin()}, err)
	})

	mux.HandleFunc("GET /api/xxmi", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Loader()
		reply(w, v, err)
	})
	mux.HandleFunc("GET /api/xxmi/look", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Look(r.Context(), r.URL.Query().Get("dir"))
		reply(w, v, err)
	})
	mux.HandleFunc("POST /api/xxmi/setup", post(func(in struct {
		Install bool
		From    string
	}) (any, error) {
		return none{}, a.SetUp(in.Install, in.From)
	}))
	mux.HandleFunc("POST /api/xxmi/stop", post(func(none) (any, error) { a.StopSetUp(); return none{}, nil }))
	mux.HandleFunc("POST /api/xxmi/check", post(func(none) (any, error) { return none{}, a.CheckXXMI() }))
	mux.HandleFunc("POST /api/xxmi/own", post(func(none) (any, error) { return none{}, a.UseOwn() }))
	mux.HandleFunc("POST /api/xxmi/skip", post(func(in struct{ On bool }) (any, error) {
		v, err := a.Store.Settings()
		if err != nil {
			return nil, err
		}
		v.SkipLauncher = in.On
		return none{}, a.Store.SaveSettings(v)
	}))
	mux.HandleFunc("POST /api/xxmi/tune", post(func(in struct{ Cache, Reload *bool }) (any, error) {
		return none{}, a.Tuning(in.Cache, in.Reload)
	}))
	mux.HandleFunc("POST /api/game", post(func(in struct{ Reload bool }) (any, error) { return none{}, a.PressInGame(in.Reload) }))
	mux.HandleFunc("GET /api/sets", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Sets()
		set, e := a.Store.Settings()
		reply(w, map[string]any{"sets": v, "current": set.CurrentSet}, errors.Join(err, e))
	})
	mux.HandleFunc("POST /api/sets/current", post(func(in struct{ ID string }) (any, error) { return none{}, a.FollowSet(in.ID) }))
	mux.HandleFunc("POST /api/sets/save", post(func(in struct {
		ID, Name string
		Mods     []string
	}) (any, error) {
		return a.SaveSet(in.ID, in.Name, in.Mods)
	}))
	mux.HandleFunc("POST /api/sets/delete", post(func(in struct{ ID string }) (any, error) { return none{}, a.DeleteSet(in.ID) }))
	mux.HandleFunc("POST /api/sets/use", post(func(in struct {
		ID   string
		Mods []string // instead of a preset, for undo
	}) (any, error) {
		if in.ID == "" {
			return a.UseMods(in.Mods)
		}
		return a.UseSet(in.ID)
	}))
	mux.HandleFunc("POST /api/play", post(func(in struct{ Update bool }) (any, error) { return none{}, a.Play(in.Update) }))
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) {
		reply(w, struct {
			update.State
			Busy bool `json:"busy"`
		}{s.Update.State(), a.Busy()}, nil)
	})
	// restart ends this version and starts the one that f put in its place.
	restart := func(f func() error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			err := a.Stop(f)
			reply(w, none{}, err)
			if err == nil {
				http.NewResponseController(w).Flush()
				s.Quit()
			}
		}
	}
	mux.HandleFunc("POST /api/restart", restart(func() error { return nil }))
	mux.HandleFunc("POST /api/update", restart(s.Update.Apply))
	mux.HandleFunc("POST /api/update/back", restart(s.Update.Return))
	mux.HandleFunc("POST /api/update/check", post(func(none) (any, error) { return none{}, s.Update.Check(context.Background()) }))
	mux.HandleFunc("POST /api/update/get", post(func(none) (any, error) {
		go s.Update.Get(context.Background())
		return none{}, nil
	}))
	mux.HandleFunc("POST /api/update/mode", post(func(in struct{ Mode string }) (any, error) { return none{}, s.Update.SetMode(in.Mode) }))

	s.browse(mux)

	mux.HandleFunc("POST /api/preview", post(func(in []app.ModChange) (any, error) { return a.Preview(in) }))
	mux.HandleFunc("POST /api/apply", post(func(in []app.ModChange) (any, error) { return a.Apply(in) }))
	mux.HandleFunc("POST /api/active", post(func(in struct {
		Mods []string
		On   bool
	}) (any, error) {
		return none{}, a.SetActive(in.Mods, in.On)
	}))
	mux.HandleFunc("POST /api/part", post(func(in struct {
		Mod, Part string
		On        bool
	}) (any, error) {
		return none{}, a.SetPart(in.Mod, in.Part, in.On)
	}))
	mux.HandleFunc("POST /api/undo", post(func(in struct {
		ID    string
		Force bool
	}) (any, error) {
		return none{}, a.Undo(in.ID, in.Force)
	}))
	mux.HandleFunc("POST /api/preset", post(func(in struct {
		Mod    string
		Preset store.Preset
	}) (any, error) {
		return none{}, a.SavePreset(in.Mod, in.Preset)
	}))
	mux.HandleFunc("POST /api/preset/delete", post(func(in struct{ Mod, Name string }) (any, error) {
		return none{}, a.DeletePreset(in.Mod, in.Name)
	}))
	mux.HandleFunc("POST /api/folder", post(func(in struct{ Dir string }) (any, error) {
		return none{}, a.SetFolder(in.Dir)
	}))
	mux.HandleFunc("POST /api/admin", post(func(in struct{ On bool }) (any, error) { // counts from the next start
		v, err := a.Store.Settings()
		if err != nil {
			return nil, err
		}
		v.Admin = in.On
		return none{}, a.Store.SaveSettings(v)
	}))
	mux.HandleFunc("POST /api/blur", post(func(in struct{ On bool }) (any, error) {
		v, err := a.Store.Settings()
		if err != nil {
			return nil, err
		}
		v.BlurNSFW = in.On
		return none{}, a.Store.SaveSettings(v)
	}))
	mux.HandleFunc("POST /api/sort", post(func(in struct {
		Sort    string
		Reverse bool
	}) (any, error) {
		v, err := a.Store.Settings()
		if err != nil {
			return nil, err
		}
		v.Sort, v.Reverse = in.Sort, in.Reverse
		return none{}, a.Store.SaveSettings(v)
	}))
	mux.HandleFunc("POST /api/browse", post(func(in struct {
		Sort      *string
		HideAdult *bool
		EnableNew *bool
		NoVisits  *bool
	}) (any, error) {
		v, err := a.Store.Settings()
		if err != nil {
			return nil, err
		}
		if in.Sort != nil {
			v.BrowseSort = *in.Sort
		}
		if in.HideAdult != nil {
			v.HideAdult = *in.HideAdult
		}
		if in.EnableNew != nil {
			v.EnableNew = *in.EnableNew
		}
		if in.NoVisits != nil {
			v.NoVisits = *in.NoVisits
		}
		return none{}, a.Store.SaveSettings(v)
	}))
	mux.HandleFunc("POST /api/connections", post(func(in struct {
		Fast  *bool
		Count *int
	}) (any, error) {
		v, err := a.Store.Settings()
		if err != nil {
			return nil, err
		}
		if in.Fast != nil {
			v.OneConnection = !*in.Fast
		}
		if in.Count != nil {
			v.Connections = max(1, min(*in.Count, 16))
		}
		return none{}, a.Store.SaveSettings(v)
	}))
	mux.HandleFunc("POST /api/open", post(func(in struct{ Mod, What string }) (any, error) {
		if in.What == "data" {
			return none{}, s.Open(a.Store.Dir)
		}
		if in.What == "mods" {
			set, err := a.Store.Settings()
			if err != nil {
				return nil, err
			}
			if set.ModsDir == "" {
				return nil, app.ErrNoFolder
			}
			return none{}, s.Open(set.ModsDir)
		}
		if in.What == "xxmi" {
			return none{}, s.Open(a.XXMI.Dir)
		}
		if in.What == "kept" {
			return none{}, s.Open(filepath.Join(a.Store.Dir, "kept"))
		}
		m := a.Mod(in.Mod)
		if m == nil {
			return nil, errors.New("that mod is not in the mods folder any more")
		}
		if in.What == "page" {
			if !strings.HasPrefix(m.URL, "https://") {
				return nil, errors.New("this mod has no web page")
			}
			return none{}, s.Open(m.URL)
		}
		return none{}, s.Open(m.Dir())
	}))
	return mux
}

// browse holds everything about finding and installing mods from GameBanana.
func (s *Server) browse(mux *http.ServeMux) {
	a := s.App
	get := func(path string, f func(r *http.Request, num func(string) int) (any, error)) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			v, err := f(r, func(k string) int { n, _ := strconv.Atoi(r.URL.Query().Get(k)); return n })
			if r.Context().Err() == nil { // else the page was left already
				reply(w, v, err)
			}
		})
	}
	get("/api/gb/categories", func(r *http.Request, _ func(string) int) (any, error) { return a.Categories(r.Context()) })
	get("/api/gb/list", func(r *http.Request, num func(string) int) (any, error) {
		q := r.URL.Query()
		in := gamebanana.Query{Category: num("cat"), Member: num("member"), Search: q.Get("q"),
			Sort: q.Get("sort"), Page: num("page"), Fresh: q.Get("fresh") != ""}
		if who := num("who"); who > 0 {
			cats, err := a.Categories(r.Context())
			if err != nil {
				return nil, err
			}
			return a.GB.About(r.Context(), in, gamebanana.Words(cats, who))
		}
		return a.GB.List(r.Context(), in)
	})
	get("/api/gb/mod", func(r *http.Request, num func(string) int) (any, error) {
		return a.GB.Mod(r.Context(), num("id"), r.URL.Query().Get("fresh") != "")
	})
	get("/api/gb/comments", func(r *http.Request, num func(string) int) (any, error) {
		list, more, err := a.GB.Comments(r.Context(), num("id"), num("page"))
		return map[string]any{"comments": list, "more": more}, err
	})
	get("/api/gb/installed", func(r *http.Request, _ func(string) int) (any, error) {
		return a.InstalledCards(r.Context(), r.FormValue("fresh") != "")
	})
	get("/api/downloads", func(*http.Request, func(string) int) (any, error) { return a.Downloads(), nil })
	get("/api/traffic", func(*http.Request, func(string) int) (any, error) { return a.Traffic(), nil })
	get("/api/drives", func(*http.Request, func(string) int) (any, error) {
		set, err := a.Store.Settings()
		return map[string]any{"drives": xxmi.Drives(), "mods": set.ModsDir}, err
	})
	one := func(path string, f func(id int) error) {
		mux.HandleFunc("POST /api/downloads/"+path, post(func(in struct{ ID int }) (any, error) { return none{}, f(in.ID) }))
	}
	one("pause", a.Pause)
	one("resume", a.Resume)
	one("told", func(id int) error { a.Tell(id); return nil })
	one("clear", func(int) error { a.ClearDone(); return nil })

	get("/api/favorites", func(*http.Request, func(string) int) (any, error) { return a.Store.Favorites() })
	get("/api/favorites/renew", func(r *http.Request, _ func(string) int) (any, error) { return a.RenewFavorites(r.Context()) })
	mux.HandleFunc("POST /api/favorites", func(w http.ResponseWriter, r *http.Request) {
		post(func(in struct {
			Mod int
			Key string
			On  bool
		}) (any, error) {
			return none{}, a.SetFavorite(r.Context(), in.Mod, in.Key, in.On)
		})(w, r)
	})
	get("/api/broken", func(*http.Request, func(string) int) (any, error) { return a.Store.Broken() })
	mux.HandleFunc("POST /api/broken", post(func(in struct {
		Key  string
		Page int
		On   bool
	}) (any, error) {
		return none{}, a.SetBroken(in.Key, in.Page, in.On)
	}))
	get("/api/visits", func(*http.Request, func(string) int) (any, error) { return a.Store.Visits() })
	mux.HandleFunc("POST /api/visits", post(func(in struct{ Mod int }) (any, error) { return none{}, a.Viewed(in.Mod) }))
	mux.HandleFunc("POST /api/visits/forget", post(func(in struct {
		Mod  int // 0 is all of them
		What string
		Time time.Time
	}) (any, error) {
		return none{}, a.Store.ForgetVisits(func(v store.Visit) bool {
			return in.Mod == 0 || v.Mod == in.Mod && v.What == in.What && v.Time.Equal(in.Time)
		})
	}))
	mux.HandleFunc("POST /api/backups/keep", post(func(in struct {
		app.Keep
		Try bool
	}) (any, error) {
		n, size, err := a.SetKeep(in.Keep, in.Try)
		return map[string]any{"count": n, "size": size}, err
	}))
	mux.HandleFunc("POST /api/backups/auto", post(func(in struct{ On bool }) (any, error) { return none{}, a.BackUpMods(in.On) }))
	mux.HandleFunc("POST /api/backups/delete", post(func(in struct{ IDs []string }) (any, error) { return none{}, a.DeleteBackups(in.IDs) }))
	mux.HandleFunc("POST /api/remove", post(func(in struct{ Mod string }) (any, error) { return a.Remove(in.Mod) }))
	mux.HandleFunc("POST /api/install", post(func(in app.InstallRequest) (any, error) { return a.Install(in) }))
	mux.HandleFunc("POST /api/add/start", post(func(none) (any, error) {
		id, err := a.AddStart()
		return map[string]string{"id": id}, err
	}))
	mux.HandleFunc("POST /api/add/file", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("path") == "" && !q.Has("picture") {
			reply(w, nil, errors.New("the file has no name"))
			return
		}
		reply(w, none{}, a.AddFile(q.Get("id"), q.Get("path"), r.Body))
	})
	mux.HandleFunc("POST /api/add/finish", post(func(in app.AddRequest) (any, error) { return a.AddFinish(in) }))
	mux.HandleFunc("POST /api/add/cancel", post(func(in struct{ ID string }) (any, error) { a.AddCancel(in.ID); return none{}, nil }))
	mux.HandleFunc("POST /api/downloads/drop", post(func(in struct{ ID int }) (any, error) {
		a.Drop(in.ID)
		return none{}, nil
	}))
	mux.HandleFunc("POST /api/downloads/want", post(func(in struct {
		ID int
		On bool
	}) (any, error) {
		return none{}, a.Want(in.ID, in.On)
	}))
	one("over", a.StartOver)
	mux.HandleFunc("POST /api/downloads/move", post(func(in struct{ ID, Before int }) (any, error) { return none{}, a.Move(in.ID, in.Before) }))
	mux.HandleFunc("POST /api/downloads/retry", post(func(in struct{ ID int }) (any, error) { return a.Retry(in.ID) }))
	mux.HandleFunc("POST /api/web", post(func(in struct{ URL string }) (any, error) {
		if u, err := url.Parse(in.URL); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return nil, errors.New("only https links can be opened")
		}
		return none{}, s.Open(in.URL)
	}))
}
