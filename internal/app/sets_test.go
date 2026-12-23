package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/xxmi"
)

func ready(t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 500 {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("this does not happen: " + what)
}

func TestSets(t *testing.T) {
	a, _, mods := shop(t)
	for _, d := range []string{"anna/Red", "anna/DISABLED_Blue", "bella/Hat"} {
		os.MkdirAll(filepath.Join(mods, d), 0o755)
		os.WriteFile(filepath.Join(mods, d, "m.ini"), []byte(jacket), 0o644)
	}
	home, err := a.SaveSet("", " Home ", []string{"anna/blue", "anna/DISABLED_Blue", "nobody/none"})
	if err != nil || home.Name != "Home" || len(home.Mods) != 1 || home.Mods[0].Name != "Blue" {
		t.Fatal(home, err)
	}
	if _, err := a.SaveSet("", "home", nil); err == nil {
		t.Error("two presets with one name")
	}
	u, err := a.UseSet(home.ID)
	if err != nil || u.On != 1 || u.Off != 2 || len(u.Missing) != 0 || !slices.Equal(u.Before, []string{"anna/red", "bella/hat"}) {
		t.Fatal(u, err)
	}
	if gone(mods, "anna/Blue") || gone(mods, "anna/DISABLED_Red") || gone(mods, "bella/DISABLED_Hat") {
		t.Error("the wrong mods are on")
	}
	if _, err := a.UseMods(u.Before); err != nil || gone(mods, "anna/DISABLED_Blue") || gone(mods, "anna/Red") || gone(mods, "bella/Hat") {
		t.Error("undo", err)
	}
	// A mod that is gone stays in the preset, and is reported.
	os.RemoveAll(filepath.Join(mods, "anna", "DISABLED_Blue"))
	if home, err = a.SaveSet(home.ID, "Home", []string{"anna/blue", "bella/hat"}); err != nil || len(home.Mods) != 2 {
		t.Fatal(home, err)
	}
	if u, err = a.UseSet(home.ID); err != nil || !slices.Equal(u.Missing, []string{"Blue"}) || u.Off != 1 || u.On != 0 {
		t.Error(u, err)
	}
	if err := a.DeleteSet(home.ID); err != nil {
		t.Error(err)
	}
	if _, err := a.UseSet(home.ID); err == nil {
		t.Error("a deleted preset was used")
	}
}

func TestReload(t *testing.T) {
	a, _, _ := shop(t)
	mods := a.XXMI.Mods()
	os.MkdirAll(filepath.Join(mods, "anna", "Red"), 0o755)
	os.WriteFile(filepath.Join(mods, "anna", "Red", "m.ini"), []byte(jacket), 0o644)
	if err := a.SetFolder(mods); err != nil {
		t.Fatal(err)
	}
	var pressed, tries atomic.Int32
	var state atomic.Value
	state.Store(xxmi.GameState{Running: true, Minimized: true})
	a.game.look = func() xxmi.GameState { return state.Load().(xxmi.GameState) }
	a.game.press = func(f int, _ bool) error {
		if tries.Add(1) == 1 {
			return xxmi.ErrNotInFront // the user looks at another window at first
		}
		pressed.Add(1)
		return nil
	}
	flip := func() {
		t.Helper()
		for _, on := range []bool{false, true} { // two changes, one reload
			if err := a.SetActive([]string{"anna/red"}, on); err != nil {
				t.Fatal(err)
			}
		}
	}
	flip()
	time.Sleep(settle + retry + 100*time.Millisecond)
	if tries.Load() != 0 {
		t.Fatal("a key was sent to a minimized game")
	}
	if a.PressInGame(true) == nil {
		t.Error("no word about the minimized game")
	}
	state.Store(xxmi.GameState{Running: true})
	ready(t, "one reload", func() bool { return pressed.Load() == 1 })
	time.Sleep(settle + retry)
	if pressed.Load() != 1 || tries.Load() != 2 {
		t.Error("pressed", pressed.Load(), "tries", tries.Load())
	}
	off := false
	if err := a.Tuning(nil, &off); err != nil {
		t.Fatal(err)
	}
	flip()
	time.Sleep(settle + retry)
	if pressed.Load() != 1 {
		t.Error("reloaded although it is switched off")
	}
	if err := a.PressInGame(false); err != nil || pressed.Load() != 2 {
		t.Error("the button does not work", err)
	}
}

func TestPause(t *testing.T) {
	a, s, mods := shop(t)
	s.slow.Store(true)
	r := InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna", On: true}
	d, err := a.Install(r)
	if err != nil {
		t.Fatal(err)
	}
	now := func() Download {
		for _, x := range a.Downloads() {
			if x.ID == d.ID {
				return x
			}
		}
		return Download{}
	}
	part := a.partFile(700)
	ready(t, "the first bytes", func() bool { return now().Got == 10 })
	if now().Picture == "" || now().Size != int64(len(s.archive)) {
		t.Errorf("%+v", now())
	}
	if err := a.Pause(d.ID); err != nil {
		t.Fatal(err)
	}
	ready(t, "pause", func() bool { return now().State == "paused" })
	if b, _ := os.ReadFile(part); len(b) != 10 {
		t.Error("the part is", len(b))
	}
	if err := a.Stop(func() error { return os.ErrInvalid }); err != os.ErrInvalid {
		t.Error("a paused download keeps the app from updating:", err)
	}

	// The app is closed and opened again. The paused one waits, one that ran goes on.
	a.Close()
	again := New(a.Store)
	again.GB.Site, again.GB.Pause = a.GB.Site, time.Millisecond
	if err := again.GoOn(); err != nil || len(again.Downloads()) != 1 || again.Downloads()[0].State != "paused" {
		t.Fatal(again.Downloads(), err)
	}
	a, d = again, &again.Downloads()[0]
	a.Resume(d.ID)
	ready(t, "it runs again", func() bool { return now().State == "downloading" && now().Got >= 10 })
	a.Close()
	if now().State != "paused" || gone(part) {
		t.Fatalf("%+v", now())
	}
	s.slow.Store(false)
	before := s.resumed.Load()
	again = New(a.Store)
	again.GB.Site, again.GB.Pause = a.GB.Site, time.Millisecond
	a = again
	if err := a.GoOn(); err != nil {
		t.Fatal(err)
	}
	ready(t, "the end", func() bool { ds := a.Downloads(); return len(ds) == 1 && ds[0].State == "done" })
	if s.resumed.Load() == before {
		t.Error("it started from the beginning")
	}
	if x := a.Downloads()[0]; x.Written <= x.Size || gone(mods, "anna", "Coat", "coat.ini") {
		t.Errorf("%+v", x)
	}
	ready(t, "an empty queue", func() bool { q, err := a.Store.Queue(); return err == nil && len(q) == 0 })

	// Cancelling a paused one leaves nothing behind.
	s.slow.Store(true)
	if d, err = a.Install(r); err != nil {
		t.Fatal(err)
	}
	ready(t, "the first bytes", func() bool { return now().Got == 10 })
	a.Pause(0)
	ready(t, "pause", func() bool { return now().State == "paused" })
	a.Drop(d.ID)
	if !gone(part) || len(a.Downloads()) != 0 {
		t.Error("something is left", a.Downloads())
	}
}

func TestTune(t *testing.T) {
	a, _, _ := shop(t)
	p := filepath.Join(a.XXMI.Dir, "ZZMI", "d3dx.ini")
	os.MkdirAll(filepath.Dir(p), 0o755)
	const old = "; cache_shaders = 5\r\n[System]\r\ncheck_foreground_window = 1\r\n\r\n[Rendering]\r\n; text\r\ncache_shaders = 0\r\n\r\n[Other]\r\ncache_shaders=0\r\n"
	os.WriteFile(p, []byte(old), 0o644)
	want := strings.Replace(strings.Replace(old, "[System]\r\n", "[System]\r\nadditional_foreground_window = "+xxmi.KeyTitle+"\r\n", 1), "\r\ncache_shaders = 0", "\r\ncache_shaders = 1", 1)
	if changed, err := a.XXMI.Tune(true); err != nil || !changed || read(t, p) != want {
		t.Fatalf("%v %v %q", changed, err, read(t, p))
	}
	if changed, err := a.XXMI.Tune(true); err != nil || changed {
		t.Error("written twice", err)
	}
	if deaf, err := a.XXMI.Tune(false); err != nil || deaf || read(t, p) != strings.Replace(want, "cache_shaders = 1", "cache_shaders = 0", 1) {
		t.Errorf("%v %q", err, read(t, p))
	}
	os.WriteFile(p, []byte("[Loader]"), 0o644)
	if _, err := a.XXMI.Tune(true); err != nil || read(t, p) != "[Loader]\n[Rendering]\ncache_shaders = 1\n[System]\nadditional_foreground_window = "+xxmi.KeyTitle+"\n" {
		t.Errorf("%v %q", err, read(t, p))
	}
}

// GameBanana has breaks. A download waits for the end of one by itself, and others go on meanwhile.
func TestBreaks(t *testing.T) {
	a, s, _ := shop(t)
	var down atomic.Bool
	down.Store(true)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/files") && down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		s.ServeHTTP(w, r)
	}))
	defer front.Close()
	a.GB.Site, a.queue.breaks = front.URL, []time.Duration{time.Hour, time.Hour}
	d, err := a.Install(InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna"})
	if err != nil {
		t.Fatal(err)
	}
	ready(t, "the wait", func() bool { x := a.Downloads()[0]; return x.State == "waiting" && x.Retry > 3000 })
	if !a.queue.idle() {
		t.Error("it keeps others from loading")
	}
	down.Store(false)
	if _, err := a.Retry(d.ID); err != nil {
		t.Fatal(err)
	}
	ready(t, "the end", func() bool { return a.Downloads()[0].State == "done" })
}

// One at a time, in the order of the list, and the order can change while one loads.
func TestQueue(t *testing.T) {
	a, _, _ := shop(t)
	var mu sync.Mutex
	log, ends := []string{}, map[int]chan struct{}{}
	add := func(id int) *Download {
		var d *Download
		ctx, stop := context.WithCancel(context.Background())
		end := make(chan struct{})
		a.queue.change(func() {
			d = a.queue.add(InstallRequest{Mod: id, Files: []int{id}, Name: "m", Category: "c"})
			d.State, d.stop = "waiting", stop
		})
		ends[id] = end
		go a.run(ctx, d, func(ctx context.Context, set func(func())) error {
			set(func() { d.State = "downloading" })
			mu.Lock()
			log = append(log, fmt.Sprint(id))
			mu.Unlock()
			select {
			case <-end:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		return d
	}
	runs := func(want string) {
		t.Helper()
		ready(t, want, func() bool {
			mu.Lock()
			defer mu.Unlock()
			n := 0
			for _, d := range a.Downloads() {
				if d.State == "downloading" {
					n++
				}
			}
			if n > 1 {
				t.Fatal("several at once")
			}
			return strings.Join(log, " ") == want
		})
	}
	one := add(1)
	runs("1")
	two, three, four := add(2), add(3), add(4)
	time.Sleep(20 * time.Millisecond)
	a.Move(four.ID, two.ID) // 1 4 2 3
	time.Sleep(20 * time.Millisecond)
	runs("1")
	a.Move(three.ID, one.ID) // 3 1 4 2: the third one goes first now
	runs("1 3")
	if a.Downloads()[1].State != "waiting" {
		t.Error("the first one is", a.Downloads()[1].State)
	}
	close(ends[3])
	runs("1 3 1")
	a.Pause(one.ID)
	runs("1 3 1 4")
	a.Move(four.ID, 0) // 3 1 2 4
	runs("1 3 1 4 2")
	a.Drop(two.ID)
	runs("1 3 1 4 2 4")
	close(ends[4])
	ready(t, "the end", a.queue.idle)
	if ds := a.Downloads(); len(ds) != 3 || ds[1].State != "paused" || ds[2].State != "done" {
		t.Errorf("%+v", ds)
	}
}

// The buttons of a row: enable or disable before it is installed, start over, install again.
func TestRowButtons(t *testing.T) {
	a, _, mods := shop(t)
	r := InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "anna"}
	d := &Download{}
	rest := func() bool {
		ds := a.Downloads()
		return !slices.ContainsFunc(ds, func(d Download) bool { return d.State != "done" && d.State != "failed" })
	}
	a.queue.change(func() { d = a.queue.add(r) }) // paused
	part := a.partFile(700)
	os.MkdirAll(filepath.Dir(part), 0o755)
	os.WriteFile(part, []byte("old rubbish"), 0o644)
	if err := a.Want(d.ID, true); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.Store.Queue(); len(list) != 1 || !list[0].On {
		t.Errorf("not saved: %+v", list)
	}
	if err := a.StartOver(d.ID); err != nil {
		t.Fatal(err)
	}
	ready(t, "the install", rest)
	x := a.Downloads()[0]
	if _, err := os.Stat(filepath.Join(mods, "anna", "Coat")); err != nil || x.State != "done" || !x.On {
		t.Fatalf("%v %+v", err, x)
	}
	if a.Want(d.ID, false) == nil || a.StartOver(d.ID) == nil {
		t.Error("a finished one cannot change")
	}

	// It is disabled while its update waits, which gives its folder another name.
	a.queue.change(func() {
		d = a.queue.add(InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "anna", Replace: "anna/Coat", Again: true})
	})
	if err := a.SetActive([]string{"anna/Coat"}, false); err != nil {
		t.Fatal(err)
	}
	a.Resume(d.ID)
	ready(t, "the reinstall", rest)
	if x = a.Downloads()[1]; x.State != "done" || x.On || x.Old != "anna/coat" {
		t.Fatalf("%+v", x)
	}

	if _, err := a.Remove("anna/DISABLED_Coat"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Retry(d.ID); err != nil {
		t.Fatal(err)
	}
	ready(t, "the new install", rest)
	if _, err := os.Stat(filepath.Join(mods, "anna", "DISABLED_Coat")); err != nil {
		t.Error(err, a.Downloads())
	}
}

// Starting over while it loads keeps the turn.
func TestStartOver(t *testing.T) {
	a, _, _ := shop(t)
	var mu sync.Mutex
	log := ""
	ids := []int{}
	for k := range 2 {
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		var d *Download
		a.queue.change(func() {
			d = a.queue.add(InstallRequest{Mod: k + 1, Files: []int{k + 1}, Name: "m", Category: "c"})
			d.State, d.stop = "waiting", stop
		})
		ids = append(ids, d.ID)
		go a.run(ctx, d, func(ctx context.Context, set func(func())) error {
			fresh := false
			set(func() { d.State, fresh, d.fresh = "downloading", d.fresh, false })
			mu.Lock()
			log += fmt.Sprint(k+1, fresh, " ")
			mu.Unlock()
			<-ctx.Done()
			return ctx.Err()
		})
		time.Sleep(20 * time.Millisecond)
	}
	if err := a.StartOver(ids[0]); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	a.Drop(ids[0])
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if want := "1 false 1 true 2 false "; log != want {
		t.Errorf("%q, not %q", log, want)
	}
}

func TestNoModBackups(t *testing.T) {
	a, _, mods := shop(t)
	r := InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "anna", On: true}
	if d := finish(t, a, r); d.State != "done" {
		t.Fatalf("%+v", d)
	}
	keeps := func() int {
		es, _ := os.ReadDir(filepath.Join(a.Store.Dir, "kept"))
		return len(es)
	}
	if err := a.BackUpMods(false); err != nil {
		t.Fatal(err)
	}
	r.Replace, r.Again = "anna/Coat", true
	if d := finish(t, a, r); d.State != "done" || d.Entry != "" || keeps() != 0 {
		t.Errorf("%d are kept, %+v", keeps(), d)
	}
	if e, err := a.Remove("anna/Coat"); err != nil || e.ID != "" || keeps() != 0 {
		t.Error(e, err, keeps())
	}
	if es, _ := os.ReadDir(filepath.Join(mods, "anna")); len(es) != 0 {
		t.Error("something is left", es)
	}
	a.BackUpMods(true)
	r.Replace, r.Again = "", false
	finish(t, a, r)
	if e, err := a.Remove("anna/Coat"); err != nil || e.ID == "" || keeps() != 1 || a.Undo(e.ID, false) != nil {
		t.Error("not kept", e, err, keeps())
	}
}

// A finished download is loaded in the game when the app's window is in front again.
func TestReloadAfterDownload(t *testing.T) {
	a, _, _ := shop(t)
	os.MkdirAll(a.XXMI.Mods(), 0o755)
	if err := a.SetFolder(a.XXMI.Mods()); err != nil {
		t.Fatal(err)
	}
	var front atomic.Bool
	var pressed atomic.Int32
	a.game.look = func() xxmi.GameState { return xxmi.GameState{Running: true} }
	a.game.press = func(f int, _ bool) error {
		if !front.Load() {
			return xxmi.ErrNotInFront
		}
		pressed.Add(int32(f))
		return nil
	}
	finish(t, a, InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "anna", On: true})
	time.Sleep(settle + retry)
	if pressed.Load() != 0 {
		t.Error("pressed behind another window")
	}
	front.Store(true)
	ready(t, "the reload", func() bool { return pressed.Load() == reloadKey })
}
