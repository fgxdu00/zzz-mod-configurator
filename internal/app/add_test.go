package app

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// add sends files as the window does. The names are paths, and "" is the picture.
func add(t *testing.T, a *App, r AddRequest, files map[string]string) Download {
	t.Helper()
	id, err := a.AddStart()
	if err != nil {
		t.Fatal(err)
	}
	for p, body := range files {
		if err := a.AddFile(id, p, strings.NewReader(body)); err != nil {
			t.Fatal(p, err)
		}
	}
	r.ID = id
	d, err := a.AddFinish(r)
	if err != nil {
		t.Fatal(err)
	}
	for range 500 {
		for _, x := range a.Downloads() {
			if x.ID == d.ID && (x.State == "done" || x.State == "failed") {
				return x
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("it never ends")
	return Download{}
}

func zipOf(t *testing.T, files map[string]string) string {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, body := range files {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	z.Close()
	return b.String()
}

func TestAddOwnMods(t *testing.T) {
	a, _, mods := shop(t)
	var pic bytes.Buffer
	png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 40, 30)))

	// An archive, with the mod two folders down.
	d := add(t, a, AddRequest{Name: "My: Coat", Category: "Anna", On: true}, map[string]string{
		"mod.zip": zipOf(t, map[string]string{"a/b/coat.ini": jacket, "a/b/tex/a.dds": "one", "a/b/run.exe": "MZ"}), "": pic.String()})
	if d.State != "done" || !d.On || d.Mod >= 0 || len(d.LeftOut) != 1 {
		t.Fatalf("%+v", d)
	}
	m := a.Mod(d.Key)
	dir := m.Dir()
	if read(t, dir, "coat.ini") != jacket || read(t, dir, "tex", "a.dds") != "one" || gone(dir, "minitile.jpg") || m.URL != "" {
		t.Error("the mod is not complete", m)
	}

	// A folder replaces it. The picture stays, and undo brings the old one back.
	d2 := add(t, a, AddRequest{Name: "x", Category: "Anna", Replace: m.ID}, map[string]string{
		"coat.ini": jacket + "; new\n", "sub/b.dds": "two", "../../evil.txt": "x", "Thumbs.db": "x", "fix.py": "x"})
	if d2.State != "done" || d2.Key != d.Key || !d2.Update || !d2.On || len(d2.LeftOut) != 1 {
		t.Fatalf("%+v", d2)
	}
	if read(t, dir, "sub", "b.dds") != "two" || !gone(dir, "tex") || gone(dir, "preview.jpg") || gone(dir, "evil.txt") || !gone(dir, "Thumbs.db") {
		t.Error("the new version is not right")
	}
	if err := a.Undo(d2.Entry, false); err != nil || read(t, dir, "tex", "a.dds") != "one" {
		t.Error("undo", err)
	}

	// A mod that knows its page keeps it, and a lone picture becomes its picture.
	d = add(t, a, AddRequest{Name: "Known", Category: "Anna"}, map[string]string{
		"mod.json": `{"url":"https://gamebanana.com/mods/77","dateUpdated":"2025-01-02","mine":1}`, "x.ini": jacket, "shot.png": pic.String()})
	if m = a.Mod(d.Key); m.URL != "https://gamebanana.com/mods/77" || m.Updated != "2025-01-02" || !m.Image || m.Active || !strings.Contains(read(t, m.Dir(), "mod.json"), `"mine"`) {
		t.Errorf("%+v", m)
	}

	// Things that are no mod.
	for want, files := range map[string]map[string]string{
		"no mod config":  {"readme.txt": "x"},
		"not an archive": {"mod.zip": "hello"},
		"mod loader":     {"d3dx.ini": "x"},
		"picture":        {"x.ini": jacket, "": "hello"},
	} {
		if d := add(t, a, AddRequest{Name: "Bad", Category: "Anna"}, files); d.State != "failed" || !strings.Contains(d.Error, want) {
			t.Errorf("%s: %+v", want, d)
		}
	}
	if !gone(mods, "anna", "DISABLED_Bad") {
		t.Error("a broken mod is in the mods folder")
	}

	id, _ := a.AddStart()
	a.AddFile(id, "x.ini", strings.NewReader(jacket))
	a.AddCancel(id)
	if a.AddFile(id, "y.ini", strings.NewReader("")) == nil {
		t.Error("goes on after cancelling")
	}
	if _, err := a.AddFinish(AddRequest{ID: id, Name: "x", Category: "Anna"}); err == nil {
		t.Error("added after cancelling")
	}
	time.Sleep(50 * time.Millisecond)
	if es, _ := os.ReadDir(filepath.Join(a.Store.Dir, "downloads")); len(es) != 0 {
		t.Error("leftovers:", es)
	}
}
