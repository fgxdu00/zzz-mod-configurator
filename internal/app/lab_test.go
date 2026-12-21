package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgxdu00/zzz-mod-configurator/internal/ini"
)

// TestLab runs over copies of real mods. Point ZMC_LAB at a folder with .ini files.
func TestLab(t *testing.T) {
	lab := os.Getenv("ZMC_LAB")
	if lab == "" {
		t.Skip("ZMC_LAB is not set")
	}
	yes, no, n, nk := true, false, 0, 0
	filepath.WalkDir(lab, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.Contains(strings.ToLower(p), ".ini") {
			return nil
		}
		b, _ := os.ReadFile(p)
		d := ini.Parse(b)
		if string(d.Bytes()) != string(b) {
			t.Errorf("%s: reading and writing changes the file", p)
		}
		if d.ZZBMHeader != "" {
			return nil
		}
		n++
		if err := d.Apply(ini.Change{Bake: &yes, Hide: &yes}, nil); err != nil {
			t.Errorf("%s: %v", p, err)
		}
		baked := d.Bytes()
		d = ini.Parse(baked)
		for _, k := range d.Model().Keys {
			nk++
			if k.State == ini.Live {
				t.Errorf("%s: %s is still on after baking", p, k.Section)
			}
		}
		for _, v := range d.Model().Vars {
			if v.Persist {
				t.Errorf("%s: $%s can still be overwritten after baking", p, v.Name)
			}
		}
		d.Apply(ini.Change{Bake: &no, Hide: &no}, nil)
		if string(d.Bytes()) != string(b) {
			t.Errorf("%s: unbaking does not give the original back", p)
		}
		d = ini.Parse(baked)
		d.Apply(ini.Change{Reset: true}, nil)
		if string(d.Bytes()) != string(b) {
			t.Errorf("%s: reset does not give the original back", p)
		}
		return nil
	})
	t.Logf("%d files, %d hotkeys", n, nk)
}

// TestLabOldBakes unbakes files of ZZ Bind Manager and compares them with its backups.
func TestLabOldBakes(t *testing.T) {
	lab := os.Getenv("ZMC_LAB")
	if lab == "" {
		t.Skip("ZMC_LAB is not set")
	}
	no, n := false, 0
	filepath.WalkDir(lab, func(p string, e os.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(p, ".ini") {
			return nil
		}
		b, _ := os.ReadFile(p)
		d := ini.Parse(b)
		if d.ZZBMHeader == "" {
			return nil
		}
		var old []byte
		es, _ := os.ReadDir(filepath.Dir(p))
		for _, x := range es {
			if strings.EqualFold(x.Name(), filepath.Base(p)+".zzbm.bak") {
				old, _ = os.ReadFile(filepath.Join(filepath.Dir(p), x.Name()))
			}
		}
		if old == nil {
			t.Logf("no backup: %s", p)
			return nil
		}
		n++
		bak := ini.Parse(old)
		vals := map[string]string{}
		for _, v := range bak.Model().Vars {
			if v.Value != "" {
				vals[strings.ToLower(v.Name)] = v.Value
			}
		}
		if err := d.Apply(ini.Change{Bake: &no}, bak); err != nil {
			t.Error(err)
		}
		// With the backup's values filled in, the result must equal the backup.
		for _, v := range d.Model().Vars {
			if want, ok := vals[strings.ToLower(v.Name)]; ok && v.Value != "" && want != v.Value {
				l := &d.Lines[v.Line]
				l.Text = strings.TrimSuffix(l.Text, v.Value) + want
			}
		}
		if lf := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }; lf(string(d.Bytes())) != lf(string(old)) {
			t.Errorf("%s differs from its backup", p)
			for i, l := range Diff(string(old), string(d.Bytes())) {
				if i < 14 {
					t.Logf("  %s %s", l.Op, l.Text)
				}
			}
		}
		return nil
	})
	t.Logf("%d old bakes", n)
}
