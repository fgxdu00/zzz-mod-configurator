package xxmi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// exe is the smallest file that has a version like a Windows program.
func exe(a, b, c byte) []byte {
	x := make([]byte, 0x400)
	copy(x, "MZ")
	x[0x3c] = 0x40
	copy(x[0x40:], "PE\x00\x00\x64\x86\x01\x00")
	x[0x40+20] = 0 // no optional header
	s := x[0x58:]
	copy(s, ".rsrc")
	s[8], s[16+1], s[20+1] = 0x40, 2, 2 // 0x200 bytes from 0x200
	copy(x[0x210:], []byte{0xBD, 0x04, 0xEF, 0xFE, 0, 0, 1, 0, b, 0, a, 0, 0, 0, c, 0})
	return x
}

func pack(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, data := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// github is a stand-in with small packages that are signed with a key made for the test.
type github struct {
	*httptest.Server
	files  map[string][]byte // by asset name
	tags   map[string]string // by repository
	broken string            // an asset that arrives changed
}

func newGitHub(t *testing.T) *github {
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	old := slices.Clone(parts)
	for i := range parts {
		parts[i].key = base64.StdEncoding.EncodeToString(der)
	}
	t.Cleanup(func() { parts = old })
	g := &github{files: map[string][]byte{}, tags: map[string]string{}}
	g.release(t, "2.5.0", "1.4.6", "1.53")
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, ok := strings.CutPrefix(r.URL.Path, "/dl/"); ok {
			b := slices.Clone(g.files[name])
			if name == g.broken {
				b[len(b)/2] ^= 1
			}
			w.Write(b)
			return
		}
		for _, p := range parts {
			if r.URL.Path != "/repos/"+p.repo+"/releases/latest" {
				continue
			}
			name := fmt.Sprintf(p.asset, g.tags[p.repo])
			sum := sha256.Sum256(g.files[name])
			sig, _ := ecdsa.SignASN1(rand.Reader, key, sum[:])
			head := "## Signature"
			if p.sign == reExtra {
				head += "\r\n- bm90IHRoaXMgb25l\r\n\r\n## Signature Extra"
			}
			assets := []map[string]string{{"name": name, "browser_download_url": g.URL + "/dl/" + name}}
			if p.repo == dlls.repo {
				assets = append(assets, map[string]string{"name": "Manifest.json", "browser_download_url": g.URL + "/dl/Manifest.json"})
			}
			json.NewEncoder(w).Encode(map[string]any{"tag_name": "v" + g.tags[p.repo], "assets": assets,
				"body": "## Bugfixes\r\n- Some\r\n\r\n" + head + "\r\n- " + base64.StdEncoding.EncodeToString(sig) + "\r\n"})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *github) release(t *testing.T, launch, lib, ini string) {
	n := func(v string) (a, b, c byte) { return v[0] - '0', v[2] - '0', v[4] - '0' }
	z := string(ini[0]) + "." + string(ini[2]) + "." + string(ini[3])
	g.tags = map[string]string{launcher.repo: launch, dlls.repo: lib, zzmi.repo: z}
	g.files["XXMI-Launcher-Portable-v"+launch+".zip"] = pack(t, map[string][]byte{"Resources/Bin/" + launcherExe: exe(n(launch)), "Themes/a.json": []byte("{}")})
	g.files["XXMI-PACKAGE-v"+lib+".zip"] = pack(t, map[string][]byte{"d3d11.dll": exe(n(lib)), "3dmloader.dll": []byte("x")})
	g.files["ZZMI-PACKAGE-v"+z+".zip"] = pack(t, map[string][]byte{"d3dx.ini": []byte("[Include]\n"), "Core/ZZMI/main.ini": []byte("[Constants]\nglobal $version = " + ini + "\n")})
	g.files["Manifest.json"] = []byte(`{"version": "` + lib + `", "signatures": {"d3d11.dll": "x"}}`)
}

func quiet(string, int64, int64) {}

func put(t *testing.T, p, s string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(s), 0o644)); err != nil {
		t.Fatal(err)
	}
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

// tree lists every file with its content and date.
func tree(dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err == nil {
			i, _ := os.Stat(p)
			rel, _ := filepath.Rel(dir, p)
			out[filepath.ToSlash(rel)] = i.ModTime().String() + read(p)
		}
		return nil
	})
	return out
}

func TestInstall(t *testing.T) {
	g := newGitHub(t)
	h := At(filepath.Join(t.TempDir(), "XXMI"))
	h.API = g.URL
	if h.Installed() {
		t.Fatal("installed before")
	}
	for _, bad := range []string{"ZZMI-PACKAGE-v1.5.3.zip", "XXMI-Launcher-Portable-v2.5.0.zip"} {
		g.broken = bad
		if err := h.Install(t.Context(), quiet); err == nil || h.Installed() || exists(h.path("ZZMI")) {
			t.Fatalf("a changed %s was installed: %v", bad, err)
		}
	}
	g.broken = ""
	if err := h.Install(t.Context(), quiet); err != nil {
		t.Fatal(err)
	}
	want := Versions{"2.5.0", "1.4.6", "1.5.3"}
	if v := h.Versions(); v != want || !h.Installed() {
		t.Fatalf("versions %+v", v)
	}
	if !strings.Contains(read(h.path("Resources/Packages/ZZMI/Manifest.json")), "ZZMI-PACKAGE-v1.5.3.zip") || !strings.Contains(read(h.path("Resources/Packages/XXMI/Manifest.json")), "d3d11.dll") {
		t.Error("the launcher would not find the signatures")
	}
	if exists(h.path(".download")) {
		t.Error("downloads are left over")
	}

	// A repair with newer versions keeps mods and settings.
	put(t, filepath.Join(h.Mods(), "Anna", "Coat", "mod.ini"), "mine")
	put(t, h.path(configFile), `{"mine": 1}`)
	g.release(t, "2.6.0", "1.4.6", "1.60")
	now, err := h.Latest(t.Context())
	if err != nil || !now.Newer(h.Versions()) || want.Newer(now) {
		t.Fatalf("latest %+v %v", now, err)
	}
	if err := h.Install(t.Context(), quiet); err != nil {
		t.Fatal(err)
	}
	if v := h.Versions(); v != now || now.Newer(v) {
		t.Errorf("after the repair %+v, wanted %+v", v, now)
	}
	if read(filepath.Join(h.Mods(), "Anna", "Coat", "mod.ini")) != "mine" || read(h.path(configFile)) != `{"mine": 1}` {
		t.Error("the repair touched mods or settings")
	}
	g.Close()
	if _, err := h.Latest(t.Context()); err == nil {
		t.Error("no error without a connection")
	}
}

func TestZipOutside(t *testing.T) {
	dir := t.TempDir()
	h := At(filepath.Join(dir, "XXMI"))
	f := filepath.Join(dir, "a.zip")
	os.WriteFile(f, pack(t, map[string][]byte{"../../out.txt": []byte("x")}), 0o644)
	if err := h.unpack(t.Context(), f, h.path("ZZMI")); err == nil || exists(filepath.Join(dir, "out.txt")) {
		t.Fatal("a file was written outside the folder")
	}
}

func TestImport(t *testing.T) {
	root := filepath.Join(t.TempDir(), "FlairX", "app", "XXMI")
	mods := filepath.Join(root, "ZZMI", "Mods")
	put(t, filepath.Join(mods, "Anna", "Coat", "deep", "mod.ini"), "coat")
	put(t, filepath.Join(mods, "Anna", "Coat", "mod.json"), "{}")
	put(t, filepath.Join(mods, "Anna", "DISABLED_Hat ⋆", "mod.ini"), "hat")
	put(t, filepath.Join(mods, "Anna", "catmini.jpg"), "picture")
	put(t, filepath.Join(mods, "loose.ini"), "loose")
	os.MkdirAll(filepath.Join(mods, "Empty"), 0o755)
	put(t, filepath.Join(root, "ZZMI", "d3dx_user.ini"), "looks")
	put(t, filepath.Join(root, configFile), `{"Packages": {"packages": {"ZZMI": {"latest_version": "9"}}}, "Launcher": {"auto_update": false, "active_importer": "GIMI"},
		"Importers": {"GIMI": {"a": 1}, "ZZMI": {"Importer": {"game_folder": "D:\\Game", "importer_folder": "C:/other", "deployed_migoto_signatures": {"d3d11.dll": "x"}}}}}`)
	day := time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)
	filepath.WalkDir(mods, func(p string, _ fs.DirEntry, _ error) error { return os.Chtimes(p, day, day) })
	before := tree(root)

	h := At(filepath.Join(t.TempDir(), "XXMI"))
	os.MkdirAll(h.Mods(), 0o755)
	if err := h.firstConfig(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Look(t.Context(), h.Mods()); err == nil {
		t.Error("the app's own folder was accepted")
	}
	s, err := h.Look(t.Context(), mods)
	if err != nil || s.Mods != 2 || s.Have != 0 || s.Bytes != int64(len("coat{}hatpictureloose")) {
		t.Fatalf("%+v %v", s, err)
	}

	// Stopped in the middle: nothing half done stays, and it goes on afterwards.
	ctx, stop := context.WithCancel(t.Context())
	if err := h.Import(ctx, s, func(_ string, done, _ int64) {
		if done > 0 {
			stop()
		}
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("stop: %v", err)
	}
	if exists(h.path(".import")) {
		t.Error("a half copy is left over")
	}
	if s, err = h.Look(t.Context(), mods); err != nil {
		t.Fatal(err)
	}
	if err := h.Import(t.Context(), s, quiet); err != nil {
		t.Fatal(err)
	}
	a, b := tree(mods), tree(h.Mods())
	delete(a, ".")
	delete(b, ".")
	for p, v := range a {
		w := b[p]
		if i, err := os.Stat(filepath.Join(h.Mods(), p)); err == nil && i.IsDir() && !strings.Contains(p, "/") {
			continue // the date of a category changes when mods are added
		}
		if v != w {
			t.Errorf("%s: %q instead of %q", p, w, v)
		}
	}
	if len(a) != len(b) {
		t.Errorf("%d files instead of %d", len(b), len(a))
	}
	if after := tree(root); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Error("the import changed the other manager's folder")
	}
	if read(h.path("ZZMI/d3dx_user.ini")) != "looks" || h.GameDir() != `D:\Game` {
		t.Error("looks or settings did not come along")
	}
	c := read(h.path(configFile))
	for _, no := range []string{"latest_version", "C:/other", "deployed_migoto", `"active_importer": "GIMI"`} {
		if strings.Contains(c, no) {
			t.Errorf("the settings still have %s", no)
		}
	}
	if !strings.Contains(c, `"auto_update": false`) {
		t.Error("a setting is lost")
	}

	// Again: mods that are here stay as they are, also when they were switched since.
	os.Rename(filepath.Join(h.Mods(), "Anna", "Coat"), filepath.Join(h.Mods(), "Anna", "DISABLED_Coat"))
	put(t, filepath.Join(h.Mods(), "Anna", "DISABLED_Coat", "mod.json"), "changed")
	put(t, filepath.Join(mods, "Bella", "New", "mod.ini"), "new")
	if s, err = h.Look(t.Context(), mods); err != nil || s.Mods != 1 || s.Have != 2 {
		t.Fatalf("second time %+v %v", s, err)
	}
	if err := h.Import(t.Context(), s, quiet); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(h.Mods(), "Anna", "Coat")) || read(filepath.Join(h.Mods(), "Anna", "DISABLED_Coat", "mod.json")) != "changed" || read(filepath.Join(h.Mods(), "Bella", "New", "mod.ini")) != "new" {
		t.Error("the second import is wrong")
	}
	s.Free = 1
	if err := h.Import(t.Context(), s, quiet); err == nil || !strings.Contains(err.Error(), "free space") {
		t.Errorf("full drive: %v", err)
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.10.0", "1.9.9", true}, {"1.5.3", "1.5.3", false}, {"1.5.2", "1.5.3", false}, {"", "1.0.0", false}, {"1.0.0", "", false}} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("newer(%q, %q)", c.a, c.b)
		}
	}
}
