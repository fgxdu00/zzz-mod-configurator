// ZZZ Mod Configurator changes the options and hotkeys of installed Zenless Zone Zero mods.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/app"
	"github.com/fgxdu00/zzz-mod-configurator/internal/server"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
	"github.com/fgxdu00/zzz-mod-configurator/internal/update"
)

//go:embed web
var web embed.FS

// The version is in one place only: the file that also gives it to Windows.
//
//go:embed winres/winres.json
var winres []byte

func version() string {
	var v struct {
		Types map[string]map[string]struct {
			Info map[string]map[string]string `json:"info"`
		} `json:"RT_VERSION"`
	}
	json.Unmarshal(winres, &v)
	return v.Types["#1"]["0000"].Info["0409"]["ProductVersion"]
}

const appName = "ZZZ Mod Configurator"

func main() {
	mods := flag.String("mods", "", "mods folder to use (saved for next time)")
	data := flag.String("data", "", "folder for settings, presets and backups")
	addr := flag.String("addr", "127.0.0.1:0", "local address")
	site := flag.String("site", "", "address of a test server to use instead of GameBanana")
	releases := flag.String("releases", "", "address of a test server to use instead of GitHub")
	headless := flag.Bool("no-window", false, "print the address instead of opening a window")
	// The app passes these to itself.
	show := flag.String("show", "", "only show the window, for this address")
	asked := flag.Bool("asked", false, "do not ask for administrator rights again")
	again := flag.Bool("restarted", false, "wait for the window of the version before")
	flag.Parse()

	place, err := place() // before an update renames this file
	if err == nil && *data == "" {
		*data, err = dataDir()
	}
	if err == nil {
		*data, err = filepath.Abs(*data)
	}
	if err == nil && *show != "" {
		showOnly(*show, *data)
		return
	}
	if err == nil {
		wait := *again || os.Getenv(restarted) != ""
		what := asAdmin
		for what == asAdmin && err == nil {
			what, err = run(place, *mods, *data, *addr, *site, *releases, *headless, *asked, wait)
			if what == asAdmin && err == nil {
				// The data folder is given, because an administrator may write where the user can't.
				args := append(ownArgs(), "-asked", "-data", *data)
				if wait {
					args = append(args, "-restarted")
				}
				if elevate(place.Target, args) == nil {
					return
				}
				*asked = true // the answer was no: go on without
			}
		}
		if err == nil && what != closed {
			err = restart(place.Target, what == noAdmin)
		}
	}
	if err != nil {
		fail(err)
		os.Exit(1)
	}
}

// next says what to do when run returns.
type next int

const (
	closed  next = iota
	again        // start the app, or a new version that took its place
	noAdmin      // the same, without the administrator rights that this process has
	asAdmin      // start it as administrator
)

// run shows the app until it is closed.
func run(place update.Place, mods, data, addr, site, releases string, headless, asked, wait bool) (next, error) {
	st, err := store.Open(data)
	if err != nil {
		return closed, fmt.Errorf("the data folder %s cannot be used: %w", data, err)
	}
	release, err := single(data)
	if err != nil {
		return closed, err
	}
	defer release()
	set, err := st.Settings()
	if err != nil {
		return closed, err
	}
	if set.Admin && !admin() && !asked && !headless {
		return asAdmin, nil
	}
	if place.Ready() && place.Apply() == nil { // else this version still works
		return again, nil
	}
	if wait {
		waitForWindow(data)
	}
	go place.Clean()
	removeOldCopies()
	a := app.New(st)
	if site != "" {
		a.GB.Site = site
	}
	if mods != "" {
		if err := a.SetFolder(mods); err != nil {
			return closed, err
		}
	}
	a.Recover()
	a.CleanBackups() // what fails is tried again at the next start
	a.GoOn()         // so is this
	defer a.Close()
	ui, err := fs.Sub(web, "web")
	if err != nil {
		return closed, err
	}
	news := update.New(place, st, releases)
	quit := make(chan struct{})
	s := &server.Server{App: a, UI: ui, Open: openTarget, Update: news, Quit: func() { close(quit) }}
	url, err := s.Listen(addr)
	if err != nil {
		return closed, err
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go news.Run(ctx)
	if headless {
		fmt.Println(url)
		<-quit
		return again, nil
	}
	err = window(url, data, quit)
	select {
	case <-quit:
		if now, e := st.Settings(); e == nil && set.Admin && !now.Admin && admin() {
			return noAdmin, err
		}
		return again, err
	default:
		return closed, err
	}
}

// restarted is set for a new version that the old one starts.
const restarted = "ZMC_RESTARTED"

// place finds the file that an update replaces: this app, or the main file next to a copy.
func place() (update.Place, error) {
	exe, err := os.Executable()
	if err != nil {
		return update.Place{}, err
	}
	if reCopy.MatchString(filepath.Base(exe)) {
		exe = filepath.Join(filepath.Dir(exe), appName+".exe")
	}
	return update.At(exe, version()), nil
}

// ownArgs are the arguments that the user gave. An older version does not know the others.
func ownArgs() []string {
	return slices.DeleteFunc(slices.Clone(os.Args[1:]), func(a string) bool { return a == "-asked" || a == "-restarted" })
}

func restart(exe string, asUser bool) error {
	if asUser && startAsUser(append([]string{exe, "-restarted"}, ownArgs()...)...) == nil {
		return nil
	}
	cmd := exec.Command(exe, ownArgs()...)
	cmd.Env = append(os.Environ(), restarted+"=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Start()
}

// waitForWindow lets the old version's window close, because two versions cannot share its files.
func waitForWindow(data string) {
	for range 50 {
		if _, err := os.Stat(filepath.Join(data, "webview", "EBWebView", "lockfile")); err != nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

var reCopy = regexp.MustCompile(`^` + appName + ` \d+(\.\d+)+\.exe$`)

// removeOldCopies deletes copies of this app such as "ZZZ Mod Configurator 1.3.exe" next to
// the main file. Updates were saved under such names before version 1.8.1.
func removeOldCopies() {
	exe, err := os.Executable()
	if err != nil || filepath.Base(exe) != appName+".exe" {
		return
	}
	es, _ := os.ReadDir(filepath.Dir(exe))
	for _, e := range es {
		if e.Type().IsRegular() && reCopy.MatchString(e.Name()) {
			os.Remove(filepath.Join(filepath.Dir(exe), e.Name())) // still open: next time
		}
	}
}

// dataDir is a "data" folder next to the app, or in the user's profile if that is read-only.
func dataDir() (string, error) {
	exe, err := os.Executable()
	if err == nil {
		d := filepath.Join(filepath.Dir(exe), "data")
		if os.MkdirAll(d, 0o755) == nil {
			if f, err := os.CreateTemp(d, "check"); err == nil {
				f.Close()
				os.Remove(f.Name())
				return d, nil
			}
		}
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, appName), nil
}
