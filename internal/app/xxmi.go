package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/xxmi"
)

// Job is an installation of XXMI or a copy of mods that is under way, or how it ended.
type Job struct {
	Stage string `json:"stage"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	State string `json:"state"` // running, done, stopped or failed
	Error string `json:"error,omitempty"`
}

type setup struct {
	mu     sync.Mutex
	job    *Job
	cancel context.CancelFunc
	asked  time.Time // when GitHub was last asked for new versions
	latest xxmi.Versions
}

// Loader is everything the window shows about the app's own XXMI.
type Loader struct {
	Dir       string         `json:"dir"`
	Mods      string         `json:"mods"`
	Installed bool           `json:"installed"`
	Own       bool           `json:"own"` // the app shows the mods this XXMI loads
	Versions  xxmi.Versions  `json:"versions"`
	Latest    xxmi.Versions  `json:"latest"`
	Update    bool           `json:"update"`
	Game      string         `json:"game"`
	Skip      bool           `json:"skip"`
	Cache     bool           `json:"cache"`  // the mod loader keeps the shaders it made
	Reload    bool           `json:"reload"` // changes are loaded in the running game
	Playing   xxmi.GameState `json:"playing"`
	Admin     bool           `json:"admin"`   // the app can load changes while the game is in front
	Listens   bool           `json:"listens"` // the running game hears the app
	Job       *Job           `json:"job"`
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func (a *App) Loader() (*Loader, error) {
	set, err := a.Store.Settings()
	if err != nil {
		return nil, err
	}
	h, s := a.XXMI, &a.setup
	l := &Loader{Dir: h.Dir, Mods: h.Mods(), Installed: h.Installed(), Own: samePath(set.ModsDir, h.Mods()),
		Versions: h.Versions(), Game: h.GameDir(), Skip: set.SkipLauncher, Cache: !set.NoCache, Reload: !set.NoReload, Playing: a.game.look(), Admin: xxmi.Admin()}
	if l.Installed {
		a.tune(set.NoCache, l.Playing) // what fails now is tried again the next time
	}
	a.game.mu.Lock()
	l.Listens = l.Installed && l.Own && l.Playing.Running && !a.game.old
	a.game.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil {
		j := *s.job
		l.Job = &j
	}
	l.Latest = s.latest
	l.Update = l.Installed && s.latest.Newer(l.Versions)
	if l.Installed && time.Since(s.asked) > 6*time.Hour {
		s.asked = time.Now()
		go a.checkXXMI()
	}
	return l, nil
}

// checkXXMI looks for new versions in the background. Without internet it says nothing.
func (a *App) checkXXMI() error {
	v, err := a.XXMI.Latest(context.Background())
	if err == nil {
		a.setup.mu.Lock()
		a.setup.latest, a.setup.asked = v, time.Now()
		a.setup.mu.Unlock()
	}
	return err
}

// CheckXXMI does the same on request and tells about problems.
func (a *App) CheckXXMI() error { return a.checkXXMI() }

// Look measures the mods that could be copied from another manager. Without a folder it
// takes the one the app shows now.
func (a *App) Look(ctx context.Context, dir string) (*xxmi.Source, error) {
	if dir == "" {
		set, err := a.Store.Settings()
		if err != nil {
			return nil, err
		}
		dir = set.ModsDir
	}
	mods := findMods(dir)
	if mods == "" {
		return nil, errNoMods
	}
	return a.XXMI.Look(ctx, mods)
}

// SetUp installs XXMI if install is set, copies the mods of another manager if from is
// set, and then shows the app's own mods. It works in the background.
func (a *App) SetUp(install bool, from string) error {
	s := &a.setup
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil && s.job.State == "running" {
		return errors.New("this is already under way")
	}
	if !install && !a.XXMI.Installed() {
		return errors.New("XXMI is not installed yet")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.job, s.cancel = &Job{Stage: "Starting", State: "running"}, cancel
	go func() {
		defer cancel()
		err := a.setUp(ctx, install, from)
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case err == nil:
			s.job.State = "done"
		case ctx.Err() != nil:
			s.job.State = "stopped"
		default:
			s.job.State, s.job.Error = "failed", err.Error()
		}
	}()
	return nil
}

func (a *App) setUp(ctx context.Context, install bool, from string) error {
	say := func(stage string, done, total int64) {
		a.setup.mu.Lock()
		a.setup.job.Stage, a.setup.job.Done, a.setup.job.Total = stage, done, total
		a.setup.mu.Unlock()
	}
	if install {
		if err := a.XXMI.Install(ctx, say); err != nil {
			return err
		}
	}
	if from != "" {
		say("Looking at the mods", 0, 0)
		src, err := a.Look(ctx, from)
		if err != nil {
			return err
		}
		if err := a.XXMI.Import(ctx, src, say); err != nil {
			return err
		}
	}
	return a.UseOwn()
}

// UseOwn shows the mods that the app's own XXMI loads.
func (a *App) UseOwn() error {
	if err := os.MkdirAll(a.XXMI.Mods(), 0o755); err != nil {
		return err
	}
	return a.SetFolder(a.XXMI.Mods())
}

func (a *App) StopSetUp() {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	if a.setup.cancel != nil {
		a.setup.cancel()
	}
}

func (a *App) settingUp() bool {
	a.setup.mu.Lock()
	defer a.setup.mu.Unlock()
	return a.setup.job != nil && a.setup.job.State == "running"
}

// Play starts the game with mods, or the launcher so that it updates.
func (a *App) Play(update bool) error {
	if a.settingUp() {
		return errors.New("wait until the setup is done")
	}
	set, err := a.Store.Settings()
	if err != nil {
		return err
	}
	if a.XXMI.Installed() {
		a.tune(set.NoCache, a.game.look()) // the game also starts without it
	}
	return a.XXMI.Play(set.SkipLauncher, update)
}

// Tuning changes how the mod loader works with the game. What is nil stays.
func (a *App) Tuning(cache, reload *bool) error {
	set, err := a.Store.Settings()
	if err != nil {
		return err
	}
	if cache != nil {
		set.NoCache = !*cache
	}
	if reload != nil {
		set.NoReload = !*reload
	}
	if err := a.Store.SaveSettings(set); err != nil || !a.XXMI.Installed() {
		return err
	}
	return a.tune(set.NoCache, a.game.look())
}
