// ZZZ Mod Configurator changes the options and hotkeys of installed Zenless Zone Zero mods.
package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/fgxdu00/zzz-mod-configurator/internal/app"
	"github.com/fgxdu00/zzz-mod-configurator/internal/server"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

//go:embed web
var web embed.FS

const appName = "ZZZ Mod Configurator"

func main() {
	mods := flag.String("mods", "", "mods folder to use (saved for next time)")
	data := flag.String("data", "", "folder for settings, presets and backups")
	addr := flag.String("addr", "127.0.0.1:0", "local address")
	site := flag.String("site", "", "address of a test server to use instead of GameBanana")
	headless := flag.Bool("no-window", false, "print the address instead of opening a window")
	flag.Parse()

	if err := run(*mods, *data, *addr, *site, *headless); err != nil {
		fail(err)
		os.Exit(1)
	}
}

func run(mods, data, addr, site string, headless bool) error {
	if data == "" {
		var err error
		if data, err = dataDir(); err != nil {
			return err
		}
	}
	st, err := store.Open(data)
	if err != nil {
		return fmt.Errorf("the data folder %s cannot be used: %w", data, err)
	}
	release, err := single(data)
	if err != nil {
		return err
	}
	defer release()
	removeOldCopies()
	a := app.New(st)
	if site != "" {
		a.GB.Site = site
	}
	if mods != "" {
		if err := a.SetFolder(mods); err != nil {
			return err
		}
	}
	a.Recover()
	ui, err := fs.Sub(web, "web")
	if err != nil {
		return err
	}
	s := &server.Server{App: a, UI: ui, Open: openTarget}
	url, err := s.Listen(addr)
	if err != nil {
		return err
	}
	if headless {
		fmt.Println(url)
		select {}
	}
	return window(url, data)
}

var reCopy = regexp.MustCompile(`^` + appName + ` \d+(\.\d+)+\.exe$`)

// removeOldCopies deletes copies of this app such as "ZZZ Mod Configurator 1.3.exe" next to
// the main file. An update is saved under such a name while the app is open.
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
