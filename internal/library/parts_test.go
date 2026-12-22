package library

import (
	"fmt"
	"testing"
)

func TestParts(t *testing.T) {
	for _, c := range []struct {
		files []string
		want  string
	}{
		{[]string{"a.ini"}, "[]"},
		{[]string{"dracaene_-_x/D.ini", "DISABLED_eldreda_-_x/E.ini", "DISABLED_eldreda_-_x/sub/F.ini", "lindverne_-_x_7ef85/L.ini"},
			"[{dracaene_-_x Dracaene - x true} {DISABLED_eldreda_-_x Eldreda - x false} {lindverne_-_x_7ef85 Lindverne - x true}]"},
		{[]string{"Outer/Hair/h.ini", "Outer/Body.ini"}, "[{Outer/Body.ini Body true} {Outer/Hair Hair true}]"},
		{[]string{"mod.ini", "DISABLED_mod.ini", "DISABLED_BACKUP_1.mod.ini", "Disabled/old.ini"}, "[]"},
		{[]string{"DISABLED Outer/a.ini", "DISABLED Outer/b.ini"}, "[]"},
	} {
		fs := []*File{}
		for _, r := range c.files {
			fs = append(fs, &File{Rel: r})
		}
		if got := fmt.Sprint(parts(fs)); got != c.want {
			t.Errorf("%v\n got %s\nwant %s", c.files, got, c.want)
		}
	}
	if PartKey("DISABLED_Eldreda_7ef85") != PartKey("eldreda") || PartKey("a/DISABLED_b.ini") != "a/b.ini" {
		t.Error("keys")
	}
}
