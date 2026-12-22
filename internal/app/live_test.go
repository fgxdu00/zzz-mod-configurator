package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

// TestLive installs real mods from GameBanana into a new folder, ZMC_LIVE_OUT. ZMC_LIVE is a
// text file with one "mod file" pair of numbers per line.
func TestLive(t *testing.T) {
	list, out := os.Getenv("ZMC_LIVE"), os.Getenv("ZMC_LIVE_OUT")
	if list == "" || out == "" {
		t.Skip("ZMC_LIVE is not set")
	}
	mods := filepath.Join(out, "ZZMI", "Mods")
	if err := os.MkdirAll(mods, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(out, "data"))
	if err != nil {
		t.Fatal(err)
	}
	a := New(st)
	if err := a.SetFolder(mods); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(read(t, list)), "\n") {
		f := strings.Fields(line)
		id, file := atoi(f[0]), atoi(f[1])
		m, err := a.GB.Mod(t.Context(), id, false)
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		if _, err := a.Install(InstallRequest{Mod: id, Files: []int{file}, Name: m.Name, Category: m.Folder}); err != nil {
			t.Errorf("%s %s: %v", line, m.Name, err)
		}
	}
	for start := time.Now(); time.Since(start) < 50*time.Minute; time.Sleep(time.Second) {
		busy := false
		for _, d := range a.Downloads() {
			busy = busy || d.State != "done" && d.State != "failed"
		}
		if !busy {
			break
		}
	}
	for _, d := range a.Downloads() {
		if d.State != "done" {
			t.Logf("%s %d/%v %s: %s", d.State, d.Mod, d.want.Files, d.Name, d.Error)
			continue
		}
		m := a.Mod(d.Key)
		if m == nil {
			t.Errorf("%d %s is installed but not in the library", d.Mod, d.Name)
			continue
		}
		missing, keys := []string{}, 0
		for _, f := range m.Files {
			missing = append(missing, f.Missing...)
			keys += len(f.Hotkeys)
		}
		t.Logf("done %d/%v %s | %d configs, %d hotkeys, picture %v, left out %v, missing %v", d.Mod, d.want.Files, m.ID, len(m.Files), keys, m.Image, d.LeftOut, missing)
	}
}

func atoi(s string) (n int) {
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}
