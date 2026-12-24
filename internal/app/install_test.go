package app

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

// site is a small stand-in for GameBanana.
type site struct {
	archive []byte
	md5     string
	updated int64
	cut     atomic.Int32 // how many downloads break off halfway
	resumed atomic.Int32
	slow    atomic.Bool
	unsafe  string
	shots   atomic.Pointer[[]string] // the pictures on the page: a color each, "gone" or "busy"
}

func (s *site) images(base string) []any {
	out, l := []any{}, s.shots.Load()
	if l == nil {
		l = &[]string{"a.png"}
	}
	for _, n := range *l {
		out = append(out, map[string]any{"_sBaseUrl": base + "/img", "_sFile": n})
	}
	return out
}

func (s *site) set(files map[string]string) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, c := range files {
		w, _ := z.CreateHeader(&zip.FileHeader{Name: n}) // not compressed
		w.Write([]byte(c))
	}
	z.Close()
	h := md5.Sum(b.Bytes())
	s.archive, s.md5 = b.Bytes(), hex.EncodeToString(h[:])
}

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	base := "http://" + r.Host
	switch r.URL.Path {
	case "/apiv11/Mod/77/ProfilePage":
		json.NewEncoder(w).Encode(map[string]any{
			"_idRow": 77, "_sName": "Coat: Red / Blue?", "_tsDateAdded": 1.7e9, "_tsDateUpdated": s.updated, "_sVersion": "2.0",
			"_aSubmitter": map[string]any{"_idRow": 5, "_sName": "Maker"}, "_aCategory": map[string]any{"_sName": "Anna", "_sProfileUrl": "https://gamebanana.com/mods/cats/9"},
			"_aPreviewMedia": map[string]any{"_aImages": s.images(base)},
			"_aFiles":        []any{map[string]any{"_idRow": 700, "_sFile": "coat.zip", "_nFilesize": len(s.archive), "_sMd5Checksum": s.md5, "_sDownloadUrl": base + "/dl/700", "_sAvResult": s.unsafe}},
		})
	case "/dl/700":
		http.Redirect(w, r, "/files/coat.zip", http.StatusFound)
	case "/files/coat.zip":
		if r.Header.Get("Range") != "" {
			s.resumed.Add(1)
		}
		if s.slow.Load() {
			w.Header().Set("Content-Length", fmt.Sprint(len(s.archive)))
			w.Write(s.archive[:10])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		if s.cut.Add(-1) >= 0 {
			w.Header().Set("Content-Length", fmt.Sprint(len(s.archive)))
			w.Write(s.archive[:len(s.archive)/2])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "coat.zip", time.Time{}, bytes.NewReader(s.archive))
	case "/img/busy":
		w.WriteHeader(http.StatusServiceUnavailable)
	case "/img/red", "/img/blue", "/img/green":
		img := image.NewRGBA(image.Rect(0, 0, 40, 30))
		c := map[string]color.RGBA{"red": {200, 0, 0, 255}, "blue": {0, 0, 200, 255}, "green": {0, 200, 0, 255}}[path.Base(r.URL.Path)]
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		png.Encode(w, img)
	default:
		http.NotFound(w, r)
	}
}

const jacket = "[Constants]\nglobal persist $look = 0\n\n[KeyLook]\nkey = 1\ntype = cycle\n$look = 0,1,2\n"

func shop(t *testing.T) (*App, *site, string) {
	t.Helper()
	root := t.TempDir()
	mods := filepath.Join(root, "ZZMI", "Mods")
	if err := os.MkdirAll(filepath.Join(mods, "anna"), 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	s := &site{updated: 1.75e9}
	s.set(map[string]string{"Coat v1/coat.ini": jacket, "Coat v1/tex/a.dds": "one", "Coat v1/setup.exe": "MZ"})
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	a := New(st)
	t.Cleanup(a.Close) // it may still write its queue, and Windows cannot delete the folder then
	a.GB.Site, a.GB.Pause, a.queue.breaks = srv.URL, time.Millisecond, nil
	if err := a.SetFolder(mods); err != nil {
		t.Fatal(err)
	}
	return a, s, mods
}

func finish(t *testing.T, a *App, r InstallRequest) Download {
	t.Helper()
	d, err := a.Install(r)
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
	t.Fatal("the install does not end")
	return Download{}
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func gone(p ...string) bool { _, err := os.Stat(filepath.Join(p...)); return os.IsNotExist(err) }

func TestInstall(t *testing.T) {
	a, s, mods := shop(t)
	s.cut.Store(2) // the connection breaks twice
	r := InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat: Red / Blue?", Category: "Anna"}
	d := finish(t, a, r)
	if d.State != "done" || d.Name != "Coat - Red - Blue" || d.Category != "anna" || len(d.LeftOut) != 1 || s.resumed.Load() != 2 {
		t.Fatalf("%+v, resumed %d", d, s.resumed.Load())
	}
	dir := filepath.Join(mods, "anna", "DISABLED_Coat - Red - Blue")
	if read(t, dir, "coat.ini") != jacket || read(t, dir, "tex", "a.dds") != "one" || !gone(dir, "setup.exe") {
		t.Error("wrong content")
	}
	m := a.Mod(d.Key)
	if m == nil || m.Active || m.Author != "Maker" || m.URL != "https://gamebanana.com/mods/77" || m.Updated != time.Now().Format(time.DateOnly) {
		t.Fatalf("%+v", m)
	}
	// Once more: a new folder, and the first one stays.
	r.On = true
	if d = finish(t, a, r); d.Name != "Coat - Red - Blue (2)" || !a.Mod(d.Key).Active {
		t.Errorf("%+v", d)
	}
	if es, _ := os.ReadDir(filepath.Join(a.Store.Dir, "downloads")); len(es) != 0 {
		t.Error("leftovers:", es)
	}
}

func TestUpdateAndUndo(t *testing.T) {
	a, s, mods := shop(t)
	first := finish(t, a, InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna", On: true})
	dir := filepath.Join(mods, "anna", "Coat")
	yes := true
	m := a.Mod(first.Key)
	if _, err := a.Apply([]ModChange{{Mod: m.ID, Bake: &yes, Files: map[string]FileEdit{"coat.ini": {Hash: m.Files[0].Hash, Values: map[string]string{"look": "2"}}}}}); err != nil {
		t.Fatal(err)
	}
	baked := read(t, dir, "coat.ini")
	os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("note"), 0o644)
	os.WriteFile(filepath.Join(dir, "preview.jpg"), []byte("my picture"), 0o644)

	s.set(map[string]string{"coat.ini": jacket + "; new\n", "tex/b.dds": "two"})
	d := finish(t, a, InstallRequest{Mod: 77, Files: []int{700}, Name: "x", Category: "y", Replace: m.ID})
	if d.State != "done" || d.Key != first.Key || !d.On {
		t.Fatalf("%+v", d)
	}
	if read(t, dir, "coat.ini") != jacket+"; new\n" || !gone(dir, "tex", "a.dds") || read(t, dir, "preview.jpg") != "my picture" {
		t.Error("the update is not complete")
	}
	if !a.Mod(d.Key).Lost {
		t.Error("the app does not offer to put the look back")
	}
	if err := a.Undo(d.Entry, false); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, "coat.ini") != baked || read(t, dir, "mine.txt") != "note" || read(t, dir, "tex", "a.dds") != "one" || !gone(dir, "tex", "b.dds") {
		t.Error("undo did not bring the old version back")
	}
	if a.Undo(d.Entry, false) == nil {
		t.Error("undone twice")
	}
	h, _ := a.Store.History()
	if err := a.Undo(h[0].ID, false); err != nil { // undo the undo
		t.Fatal(err)
	}
	if read(t, dir, "tex", "b.dds") != "two" {
		t.Error("the update did not come back")
	}
	h, _ = a.Store.History()
	if err := a.Undo(h[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if err := a.Undo(first.Entry, false); err != nil { // and the first install
		t.Fatal(err)
	}
	if !gone(dir) || a.Mod(first.Key) != nil {
		t.Error("the mod is still there")
	}
}

func TestReinstall(t *testing.T) {
	a, _, _ := shop(t)
	first := finish(t, a, InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna", On: true})
	dir := a.Mod(first.Key).Dir()
	os.WriteFile(filepath.Join(dir, "broken.txt"), nil, 0o644)
	d := finish(t, a, InstallRequest{Mod: 77, Files: []int{700}, Name: "x", Category: "y", Replace: first.Key, Again: true})
	m := a.Mod(first.Key)
	if d.State != "done" || !d.Again || d.Key != first.Key || !gone(dir, "broken.txt") || len(m.Picked) != 1 || m.Picked[0] != 700 {
		t.Fatalf("%+v %+v", d, m)
	}
	if h, _ := a.Store.History(); h[0].Title != "Reinstalled Coat" {
		t.Error(h[0].Title)
	}
	if err := a.Undo(d.Entry, false); err != nil || gone(dir, "broken.txt") {
		t.Error("undo", err)
	}
}

func TestInstallProblems(t *testing.T) {
	a, s, mods := shop(t)
	r := InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna"}
	empty := func(what string) {
		t.Helper()
		if es, _ := os.ReadDir(filepath.Join(mods, "anna")); len(es) != 0 {
			t.Errorf("%s: %v is in the mods folder", what, es)
		}
	}
	good := s.md5
	s.md5 = strings.Repeat("0", 32)
	if d := finish(t, a, r); d.State != "failed" || d.Error != gamebanana.ErrChecksum.Error() {
		t.Errorf("checksum: %+v", d)
	}
	empty("checksum")
	s.md5, s.unsafe = good, "infected"
	if d := finish(t, a, r); d.State != "failed" || !strings.Contains(d.Error, "virus") {
		t.Errorf("virus: %+v", d)
	}
	s.unsafe = ""
	r.Files = []int{701}
	if d := finish(t, a, r); !strings.Contains(d.Error, "took this file down") {
		t.Errorf("file gone: %+v", d)
	}
	r.Files, r.Mod = []int{700}, 78
	if d := finish(t, a, r); d.Error != gamebanana.ErrGone.Error() {
		t.Errorf("mod gone: %+v", d)
	}
	r.Mod = 77
	s.slow.Store(true)
	d, err := a.Install(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Install(r); err == nil {
		t.Error("the same file twice at the same time")
	}
	time.Sleep(50 * time.Millisecond)
	a.Drop(d.ID)
	for end := time.Now().Add(5 * time.Second); !a.queue.idle() && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if !a.queue.idle() {
		t.Error("cancelling does not stop the download")
	}
	empty("cancel")
	for _, name := range []string{"", "..", "/", "???"} {
		if _, err := a.Install(InstallRequest{Mod: 77, Files: []int{700}, Name: name, Category: "Anna"}); err == nil {
			t.Errorf("name %q", name)
		}
		if _, err := a.Install(InstallRequest{Mod: 77, Files: []int{700}, Name: "x", Category: name}); err == nil && name != "/" && name != "???" {
			t.Errorf("category %q", name)
		}
	}
	h, _ := a.Store.History()
	if len(h) != 0 {
		t.Error("failed installs are in the history")
	}
}

func TestRecover(t *testing.T) {
	a, s, mods := shop(t)
	first := finish(t, a, InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna", On: true})
	s.set(map[string]string{"coat.ini": jacket})
	d := finish(t, a, InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna", Replace: first.Key})
	e, _ := a.Store.Entry(d.Entry)
	kept := filepath.Join(a.Store.Dir, filepath.FromSlash(e.Swap.Kept))
	parked := filepath.Join(mods, "anna", "DISABLED_zmc-"+filepath.Base(kept))
	coatDir := filepath.Join(mods, "anna", "Coat")

	os.Rename(kept, parked) // stopped before the old version was put away
	a.Recover()
	if gone(kept) || !gone(parked) || gone(coatDir) {
		t.Error("the old version was not put away")
	}
	os.Rename(kept, parked) // stopped before the new version came in
	os.RemoveAll(coatDir)
	a.Recover()
	if read(t, coatDir, "tex", "a.dds") != "one" || !gone(parked) {
		t.Error("the old version did not come back")
	}
}

func TestPictureSizes(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1920, 1080)))
	img, _, _ := image.Decode(&b)
	out, err := encode(img, crop(img.Bounds(), 600, 722), 600, 722)
	c, kind, e := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || e != nil || kind != "jpeg" || c.Width != 600 || c.Height != 722 {
		t.Error(kind, c, err, e)
	}
}

func TestRemoveAndBringBack(t *testing.T) {
	l := newLab(t)
	mods := l.lib.Dir
	id := l.lib.Mods[0].ID
	dir := filepath.Join(mods, filepath.FromSlash(id))
	e, err := l.Remove(id)
	if err != nil || !gone(dir) || l.lib.Find(id) != nil {
		t.Fatal("not removed", err)
	}
	if n, size := kept(l.App); n != 1 || size == 0 {
		t.Error("kept", n, size)
	}
	if _, err := l.Remove(id); err == nil {
		t.Error("removed twice")
	}
	// Meanwhile a mod of the same name came in, switched off.
	category, name, _ := strings.Cut(id, "/")
	other := filepath.Join(mods, category, "DISABLED_"+name)
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, "a.ini"), []byte("[Constants]"), 0o644)
	if err := l.Undo(e.ID, false); err != nil {
		t.Fatal(err)
	}
	if gone(dir+" (2)") || gone(other) {
		t.Error("the mod did not come back next to the new one")
	}
	if n, _ := kept(l.App); n != 0 {
		t.Error("still kept", n)
	}
	if err := l.Undo(e.ID, false); err == nil {
		t.Error("undone twice")
	}
}

func (q *queue) idle() (idle bool) {
	q.change(func() { idle = q.busy == nil })
	return idle
}

// look tells the color of each picture of a mod, in order, and of the small one.
func look(t *testing.T, dir string) string {
	t.Helper()
	out := []string{}
	for _, n := range []string{"minitile.jpg", "preview.jpg", "preview-01.jpg", "preview-02.jpg"} {
		f, err := os.Open(filepath.Join(dir, n))
		if err != nil {
			out = append(out, "-")
			continue
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		r, g, b, _ := img.At(5, 5).RGBA()
		switch {
		case r > g && r > b:
			out = append(out, "red")
		case g > b:
			out = append(out, "green")
		default:
			out = append(out, "blue")
		}
	}
	return strings.Join(out, " ")
}

// The preview changes with an update, and can be updated alone.
func TestPreviewFollowsThePage(t *testing.T) {
	a, s, mods := shop(t)
	s.shots.Store(&[]string{"red", "gone", "red", "red"})
	r := InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna", On: true}
	d := finish(t, a, r)
	dir := filepath.Join(mods, "anna", "Coat")
	is := func(want string) {
		t.Helper()
		if got := look(t, dir); got != want {
			t.Errorf("%s instead of %s", got, want)
		}
	}
	is("red red red red")
	s.shots.Store(&[]string{"blue", "red"})
	r.Replace = d.Key
	d = finish(t, a, r)
	is("blue blue red -")
	if err := a.Undo(d.Entry, false); err != nil {
		t.Fatal(err)
	}
	is("red red red red")
	// Without the new pictures, the update goes through and the old ones stay.
	s.shots.Store(&[]string{"blue", "busy"})
	if d = finish(t, a, r); d.State != "done" {
		t.Fatal(d.Error)
	}
	is("red red red red")
	if _, err := a.UpdatePictures(t.Context(), d.Key); err == nil {
		t.Error("half of the pictures were taken")
	}
	is("red red red red")

	os.WriteFile(filepath.Join(dir, "MyPreview.png"), []byte("the author's"), 0o644)
	ini := read(t, dir, "coat.ini")
	s.shots.Store(&[]string{"green", "blue"})
	p, err := a.UpdatePictures(t.Context(), d.Key)
	if err != nil || !p.Changed || p.Entry == "" {
		t.Fatal(p, err)
	}
	is("green green blue -")
	if read(t, dir, "MyPreview.png") != "the author's" || read(t, dir, "coat.ini") != ini {
		t.Error("something else changed")
	}
	if again, err := a.UpdatePictures(t.Context(), d.Key); err != nil || again.Changed || again.Entry != "" {
		t.Error("the same pictures count as new", again, err)
	}
	if err := a.Store.Prune(); err != nil {
		t.Fatal(err)
	}
	if err := a.SetActive([]string{d.Key}, false); err != nil { // the folder has another name now
		t.Fatal(err)
	}
	dir = filepath.Join(mods, "anna", "DISABLED_Coat")
	if err := a.Undo(p.Entry, false); err != nil {
		t.Fatal(err)
	}
	is("red red red red")
	h, _ := a.Store.History()
	if err := a.Undo(h[0].ID, false); err != nil { // undo the undo
		t.Fatal(err)
	}
	is("green green blue -")
	os.WriteFile(filepath.Join(dir, "preview.jpg"), []byte("mine"), 0o644)
	h, _ = a.Store.History()
	if err := a.Undo(h[0].ID, false); !errors.Is(err, ErrChanged) {
		t.Error("a later change is lost without a question", err)
	}
	// With backups of mods off, nothing is kept.
	if err := a.BackUpMods(false); err != nil {
		t.Fatal(err)
	}
	n := len(h)
	if p, err = a.UpdatePictures(t.Context(), d.Key); err != nil || !p.Changed || p.Entry != "" {
		t.Error(p, err)
	}
	is("green green blue -")
	if h, _ = a.Store.History(); len(h) != n {
		t.Error("a backup was made")
	}
	s.shots.Store(&[]string{})
	if _, err := a.UpdatePictures(t.Context(), d.Key); err == nil {
		t.Error("no word about a page without pictures")
	}
	is("green green blue -")
}
