package xxmi

import (
	"bytes"
	"errors"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

// KeyTitle is the title that the app's window has while it sends a key to the game. The mod loader
// only listens to keys while the game or a window of exactly this title is in front. The window has
// it just for that moment, or whatever is typed in the app would also work as mod hotkeys.
const KeyTitle = "ZZZ Mod Configurator sends a key to the game"

// Window is the process that has the app's window, if it is not this one.
var Window atomic.Uint32

// ErrNotInFront says that no key can be sent now, because of the window that is in front.
var ErrNotInFront = errors.New("the app's window is not in front")

// GameState tells what the game is doing.
type GameState struct {
	Running   bool `json:"running"`
	Minimized bool `json:"minimized"` // then it draws nothing and the mod loader sees no keys
}

// LauncherRunning tells if XXMI's own window or updater is at work.
func (h *Home) LauncherRunning() bool { return running(launcherExe) }

// Tune sets the options of the mod loader that the app needs, and tells if that changed the file.
// XXMI keeps them when it writes its own, but an update of ZZMI brings a new file.
func (h *Home) Tune(cache bool) (bool, error) {
	p := h.path("ZZMI/d3dx.ini")
	old, err := os.ReadFile(p)
	if err != nil {
		return false, err
	}
	on := "0"
	if cache {
		on = "1"
	}
	b := setOption(old, "Rendering", "cache_shaders", on)
	heard := setOption(b, "System", "additional_foreground_window", KeyTitle)
	if bytes.Equal(old, heard) {
		return false, nil
	}
	return !bytes.Equal(b, heard), write(p, bytes.NewReader(heard), time.Now())
}

var reSection = regexp.MustCompile(`^\s*\[([^\]]+)\]`)

// setOption gives an option a value and leaves every other byte as it is.
func setOption(b []byte, section, key, value string) []byte {
	lines := strings.SplitAfter(string(b), "\n")
	end := "\n"
	if strings.HasSuffix(lines[0], "\r\n") {
		end = "\r\n"
	}
	reKey := regexp.MustCompile(`(?i)^(\s*` + regexp.QuoteMeta(key) + `\s*=\s*)([^\r\n]*?)(\s*)$`)
	head, in := -1, false
	for i, l := range lines {
		if m := reSection.FindStringSubmatch(l); m != nil {
			if in = strings.EqualFold(m[1], section); in && head < 0 {
				head = i
			}
			continue
		}
		if m := reKey.FindStringSubmatch(l); in && m != nil {
			lines[i] = m[1] + value + m[3]
			return []byte(strings.Join(lines, ""))
		}
	}
	add := key + " = " + value + end
	if head < 0 {
		if last := lines[len(lines)-1]; last != "" {
			lines = append(lines, end)
		}
		return []byte(strings.Join(lines, "") + "[" + section + "]" + end + add)
	}
	if !strings.HasSuffix(lines[head], "\n") {
		lines[head] += end
	}
	lines[head] += add
	return []byte(strings.Join(lines, ""))
}

// Drive is a disk of this PC.
type Drive struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Free  int64  `json:"free"`
	Total int64  `json:"total"`
}
