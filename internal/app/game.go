package app

import (
	"errors"
	"sync"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/xxmi"
)

// Keys that ZZMI uses in game.
const (
	reloadKey = 10 // loads the mods again
	modsKey   = 6  // shows or hides all character mods
)

type game struct {
	look  func() xxmi.GameState
	press func(f int, old bool) error

	mu      sync.Mutex
	timer   *time.Timer
	waiting bool // a change is not loaded in the game yet
	old     bool // the game started before the loader's options were set, so it does not hear the app
}

const (
	settle = 700 * time.Millisecond // several changes in a row are loaded together
	retry  = 400 * time.Millisecond
	slower = 2 * time.Second // after the first minute
)

// changed notes that the game should load the mods again. It is called while a.mu is held.
func (a *App) changed() {
	g := &a.game
	g.mu.Lock()
	defer g.mu.Unlock()
	g.waiting = true
	if g.timer != nil {
		g.timer.Stop()
	}
	since := time.Now()
	g.timer = time.AfterFunc(settle, func() { a.reload(since) })
}

// reload presses the key as soon as it can reach the game: the app has to be the active window, or the
// game itself if the app runs as administrator, and the game must not be minimized. Until then it waits, as long as the game runs.
func (a *App) reload(since time.Time) {
	g := &a.game
	set, err := a.Store.Settings()
	state := g.look()
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.waiting {
		return
	}
	if err != nil || set.NoReload || !samePath(set.ModsDir, a.XXMI.Mods()) || !state.Running || g.old && !xxmi.Admin() {
		g.waiting = false
		return
	}
	if !state.Minimized {
		if err := g.press(reloadKey, g.old); !errors.Is(err, xxmi.ErrNotInFront) {
			g.waiting = false
			return
		}
	}
	pause := retry
	if time.Since(since) > time.Minute {
		pause = slower
	}
	g.timer = time.AfterFunc(pause, func() { a.reload(since) })
}

// PressInGame loads the mods again or shows and hides them, on request.
func (a *App) PressInGame(reload bool) error {
	g := &a.game
	switch state := g.look(); {
	case !state.Running:
		return errors.New("the game is not open")
	case state.Minimized:
		return errors.New("the game is minimized, so it cannot load anything. Open its window first")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.old {
		return errors.New("the game was started before this version of the app. Start it again once, or press the key in game")
	}
	if !reload {
		return g.press(modsKey, false)
	}
	g.waiting = false
	return g.press(reloadKey, false)
}

// tune sets the loader's options while XXMI is not busy with the same file.
func (a *App) tune(noCache bool, state xxmi.GameState) error {
	g := &a.game
	g.mu.Lock()
	defer g.mu.Unlock()
	if !state.Running {
		g.old = false
	}
	if a.settingUp() || a.XXMI.LauncherRunning() {
		return nil
	}
	changed, err := a.XXMI.Tune(!noCache)
	if changed && state.Running {
		g.old = true
	}
	return err
}
