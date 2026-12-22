// Package xxmi installs the official XXMI launcher with its ZZZ part, tells its versions,
// starts it, and copies the mods of another mod manager into it.
package xxmi

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	launcherExe = "XXMI Launcher.exe"
	configFile  = "XXMI Launcher Config.json"
	GameExe     = "ZenlessZoneZero.exe"
)

// Versions of the three parts that XXMI consists of. An empty one is not installed.
type Versions struct {
	Launcher string `json:"launcher"`
	Library  string `json:"library"`
	ZZMI     string `json:"zzmi"`
}

// Newer tells if v has a part that is newer than in old.
func (v Versions) Newer(old Versions) bool {
	return newer(v.Launcher, old.Launcher) || newer(v.Library, old.Library) || newer(v.ZZMI, old.ZZMI)
}

func newer(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// Home is one XXMI folder.
type Home struct {
	Dir string
	API string // where releases are listed; another address only in tests

	mu    sync.Mutex
	files map[string]fileVersion
}

type fileVersion struct {
	size    int64
	time    time.Time
	version string
}

func At(dir string) *Home {
	return &Home{Dir: dir, API: "https://api.github.com", files: map[string]fileVersion{}}
}

func (h *Home) path(rel string) string { return filepath.Join(h.Dir, filepath.FromSlash(rel)) }

func (h *Home) Launcher() string { return h.path("Resources/Bin/" + launcherExe) }
func (h *Home) Mods() string     { return h.path("ZZMI/Mods") }

// Installed tells if all three parts are there. The launcher itself is always put in last.
func (h *Home) Installed() bool {
	v := h.Versions()
	return v.Launcher != "" && v.Library != "" && v.ZZMI != ""
}

func (h *Home) Versions() Versions {
	return Versions{
		Launcher: h.version(h.Launcher(), exeVersion),
		Library:  h.version(h.path("Resources/Packages/XXMI/d3d11.dll"), exeVersion),
		ZZMI:     h.version(h.path("ZZMI/Core/ZZMI/main.ini"), iniVersion),
	}
}

// version reads a file again only after it changed.
func (h *Home) version(path string, read func(string) (string, error)) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if f, ok := h.files[path]; ok && f.size == st.Size() && f.time.Equal(st.ModTime()) {
		return f.version
	}
	v, err := read(path)
	if err != nil {
		return ""
	}
	h.files[path] = fileVersion{st.Size(), st.ModTime(), v}
	return v
}

// exeVersion reads the version number that Windows shows in a file's properties.
func exeVersion(path string) (string, error) {
	f, err := pe.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	s := f.Section(".rsrc")
	if s == nil {
		return "", errors.New("no version")
	}
	b, err := s.Data()
	if err != nil {
		return "", err
	}
	i := bytes.Index(b, []byte{0xBD, 0x04, 0xEF, 0xFE}) // starts VS_FIXEDFILEINFO
	if i < 0 || len(b) < i+16 {
		return "", errors.New("no version")
	}
	hi, lo := binary.LittleEndian.Uint32(b[i+8:]), binary.LittleEndian.Uint32(b[i+12:])
	return fmt.Sprintf("%d.%d.%d", hi>>16, hi&0xFFFF, lo>>16), nil
}

var reVersion = regexp.MustCompile(`(?m)^global \$version = (\d+)\.?(\d)(\d*)`)

func iniVersion(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	m := reVersion.FindSubmatch(b)
	if m == nil {
		return "", errors.New("no version")
	}
	last := string(m[3])
	if last == "" {
		last = "0"
	}
	return fmt.Sprintf("%s.%s.%s", m[1], m[2], last), nil
}

// GameDir is the game folder the launcher uses, if it knows one already.
func (h *Home) GameDir() string {
	var c struct {
		Importers struct {
			ZZMI struct {
				Importer struct {
					Dir string `json:"game_folder"`
				}
			}
		}
	}
	b, err := os.ReadFile(h.path(configFile))
	if err != nil || json.Unmarshal(b, &c) != nil {
		return ""
	}
	return c.Importers.ZZMI.Importer.Dir
}

// Args are the launcher's arguments. Without its window it starts the game right away.
func Args(skip, update bool) []string {
	switch {
	case update:
		return []string{"--xxmi", "ZZMI", "--update"}
	case skip:
		return []string{"--nogui", "--xxmi", "ZZMI"}
	}
	return []string{"--xxmi", "ZZMI"}
}

// Play starts the launcher, which starts the game.
func (h *Home) Play(skip, update bool) error {
	if !h.Installed() {
		return errors.New("XXMI is not installed yet")
	}
	if running(GameExe) {
		return errors.New("the game is already open. Close it first, because XXMI would end it")
	}
	if running(launcherExe) {
		return errors.New("an XXMI window is already open. Close it first")
	}
	return start(h.Launcher(), Args(skip, update))
}
