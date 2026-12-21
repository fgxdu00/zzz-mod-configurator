package keys

import "testing"

func TestFires(t *testing.T) {
	for _, c := range []struct {
		hotkey, press string
		want          bool
	}{
		{"1", "alt 1", true}, // a plain key also fires with a modifier held
		{"no_modifiers 1", "alt 1", false},
		{"alt 1", "ctrl 1", false},
		{"no_alt VK_LEFT", "LEFT", true},
		{"shift 1 R", "shift 1", false},
		{"shift 1", "shift 1 R", true},
	} {
		h, err1 := Parse(c.hotkey)
		p, err2 := Parse(c.press)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		if h.Fires(p) != c.want {
			t.Errorf("%q on pressing %q: want %v", c.hotkey, c.press, c.want)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, s := range []string{"", "banana", "ctrl no_ctrl 1"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}
