package update

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

func TestCompare(t *testing.T) {
	list := strings.Fields("x 0.9 2.6.4 2.7 2.7.1 2.10 3")
	for i, a := range list {
		for j, b := range list {
			if got := Compare(a, b); (got < 0) != (i < j) || (got > 0) != (i > j) {
				t.Errorf("%s and %s: %d", a, b, got)
			}
		}
	}
	if Compare("2.7", "2.7.0") != 0 {
		t.Error("2.7 is not 2.7.0")
	}
}

func TestReleases(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "x.exe")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w", "-o", exe, module)
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	app, _ := os.ReadFile(exe)
	v := fileVersion(exe) // the version of the source
	var file bytes.Buffer
	z := zip.NewWriter(&file)
	w, _ := z.Create("ZZZ Mod Configurator/ZZZ Mod Configurator.exe")
	w.Write(app)
	z.Close()

	type asset map[string]any
	var srv *httptest.Server
	release := func(v string, more map[string]any, digest string) map[string]any {
		r := map[string]any{"tag_name": "v" + v, "body": "notes of " + v, "assets": []asset{{"name": "ZZZ-Mod-Configurator-" + v + ".zip", "size": file.Len(), "digest": digest, "browser_download_url": srv.URL + "/f.zip"}}}
		for k, x := range more {
			r[k] = x
		}
		return r
	}
	good := fmt.Sprintf("sha256:%x", sha256.Sum256(file.Bytes()))
	list, loads, down := []map[string]any{}, 0, false
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case down:
			w.WriteHeader(403)
		case r.URL.Path == "/releases":
			json.NewEncoder(w).Encode(list)
		default:
			loads++
			w.Write(file.Bytes())
		}
	}))
	defer srv.Close()
	start := func(version string) *Updater {
		st, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		loads = 0
		return New(At(filepath.Join(t.TempDir(), "App.exe"), version), st, srv.URL)
	}

	elsewhere := release("96", nil, good) // a file that is not the owner's
	elsewhere["assets"].([]asset)[0]["browser_download_url"] = "https://github.com/someone/app/releases/download/v96/f.zip"
	list = []map[string]any{release("0.1", nil, good), release(v, nil, good), release("98", map[string]any{"draft": true}, good), release("99", map[string]any{"prerelease": true}, good), release("97", nil, ""), elsewhere}
	u := start("1.0")
	if err := u.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := u.State(); !s.Ready || s.Waiting != v || s.Newest != v || len(s.News) != 1 || loads != 1 || s.Loading || s.Error != "" {
		t.Errorf("%+v, loaded %d times", s, loads)
	}
	if es, _ := os.ReadDir(u.dir); len(es) != 1 {
		t.Error("files are left over", es)
	}
	u.Check(t.Context())
	if loads != 1 {
		t.Error("loaded again")
	}

	u = start("50") // newer than all releases
	u.Check(t.Context())
	u.Get(t.Context())
	if s := u.State(); s.Ready || s.Newest != "" || loads != 0 {
		t.Errorf("an older version: %+v", s)
	}

	u = start("1.0")
	u.SetMode("tell")
	u.Check(t.Context())
	if s := u.State(); s.Ready || s.Newest != v || loads != 0 {
		t.Errorf("only tell: %+v", s)
	}
	if u.Get(t.Context()); !u.Ready() {
		t.Error("not there after a click")
	}

	u = start("1.0") // went back from it
	set, _ := u.Store.Settings()
	set.SkipUpdate = v
	u.Store.SaveSettings(set)
	u.Check(t.Context())
	if s := u.State(); s.Ready || !s.Skipped || loads != 0 {
		t.Errorf("went back: %+v", s)
	}

	for name, r := range map[string]map[string]any{"checksum": release(v, nil, "sha256:"+strings.Repeat("0", 64)), "version": release("96", nil, good)} {
		list, u = []map[string]any{r}, start("1.0")
		if u.Check(t.Context()) == nil || u.Ready() || u.State().Error == "" {
			t.Error("wrong", name, "was taken")
		}
		if es, _ := os.ReadDir(u.dir); len(es) != 0 {
			t.Error("files are left over", es)
		}
	}
	down = true
	if u = start("1.0"); u.Check(t.Context()) == nil || !strings.Contains(u.State().Error, "GitHub") {
		t.Error("no error")
	}
}
