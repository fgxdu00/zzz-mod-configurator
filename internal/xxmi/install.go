package xxmi

import (
	"archive/zip"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// part is one of the packages XXMI consists of. The keys are the ones the official
// launcher has built in for the same check.
type part struct {
	name, repo, asset string
	key               string
	sign              *regexp.Regexp // finds the signature in the release notes
	to                string         // folder inside Home
	manifest          string         // where the launcher looks for the signatures
}

const signature = `[\r\n]+- ([A-Za-z0-9+/]+={0,2})\r?$`

var (
	reSign  = regexp.MustCompile(`(?m)^## Signature` + signature)
	reExtra = regexp.MustCompile(`(?m)^## Signature Extra` + signature)
	reTag   = regexp.MustCompile(`\d+\.\d+\.\d+`)
)

var (
	dlls = part{
		name: "XXMI library", repo: "SpectrumQT/XXMI-Libs-Package", asset: "XXMI-PACKAGE-v%s.zip", sign: reSign,
		key: "MHYwEAYHKoZIzj0CAQYFK4EEACIDYgAEYac352uRGKZh6LOwK0fVDW/TpyECEfnRtUp+bP2PJPP63SWOkJ3a/d9pAnPfYezRVJ1hWjZtpRTT8HEAN/b4mWpJvqO43SAEV/1Q6vz9Rk/VvRV3jZ6B/tmqVnIeHKEb",
		to:  "Resources/Packages/XXMI", manifest: "Resources/Packages/XXMI/Manifest.json",
	}
	zzmi = part{
		name: "ZZMI", repo: "leotorrez/ZZMI-Package", asset: "ZZMI-PACKAGE-v%s.zip", sign: reSign,
		key: "MHYwEAYHKoZIzj0CAQYFK4EEACIDYgAEb11GjbKQS6SmRe8TcIc5VMu5Ob3moo5v2YeD+s53xEe4bVPGcToUNLu3Jgqo0OwWZ4RsNy1nR0HId6pR09HedyEMifxebsyPT3T5PH82QozEXHQlTDySklWUfGItoOdf",
		to:  "ZZMI", manifest: "Resources/Packages/ZZMI/Manifest.json",
	}
	launcher = part{
		name: "XXMI Launcher", repo: "SpectrumQT/XXMI-Launcher", asset: "XXMI-Launcher-Portable-v%s.zip", sign: reExtra,
		key: "MHYwEAYHKoZIzj0CAQYFK4EEACIDYgAEYac352uRGKZh6LOwK0fVDW/TpyECEfnRtUp+bP2PJPP63SWOkJ3a/d9pAnPfYezRVJ1hWjZtpRTT8HEAN/b4mWpJvqO43SAEV/1Q6vz9Rk/VvRV3jZ6B/tmqVnIeHKEb",
	}
	parts = []part{zzmi, dlls, launcher} // the launcher last: it completes the installation
)

type release struct {
	Tag    string `json:"tag_name"`
	Body   string `json:"body"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func (r *release) version() string { return reTag.FindString(r.Tag) }

func (r *release) url(name string) string {
	for _, a := range r.Assets {
		if a.Name == name {
			return a.URL
		}
	}
	return ""
}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ModBrowser/1.0)")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("GitHub cannot be reached: %w", err)
	}
	if r.StatusCode != http.StatusOK {
		r.Body.Close()
		if r.StatusCode == http.StatusForbidden || r.StatusCode == http.StatusTooManyRequests {
			return nil, errors.New("GitHub allows only a few requests per hour and the limit is reached. Try again in an hour")
		}
		return nil, fmt.Errorf("GitHub answered with %s", r.Status)
	}
	return r, nil
}

func (h *Home) latest(ctx context.Context, p part) (*release, error) {
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	r, err := get(ctx, h.API+"/repos/"+p.repo+"/releases/latest")
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var rel release
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&rel); err != nil || rel.version() == "" {
		return nil, fmt.Errorf("GitHub gave no usable answer about %s", p.name)
	}
	return &rel, nil
}

// Latest asks GitHub for the newest versions.
func (h *Home) Latest(ctx context.Context) (Versions, error) {
	var out Versions
	for p, to := range map[*part]*string{&launcher: &out.Launcher, &dlls: &out.Library, &zzmi: &out.ZZMI} {
		r, err := h.latest(ctx, *p)
		if err != nil {
			return Versions{}, err
		}
		*to = r.version()
	}
	return out, nil
}

// Progress tells what is being done and how far it is, in bytes.
type Progress func(stage string, done, total int64)

// Install downloads the newest official packages, checks their signatures and puts them
// into place. On top of an older installation it repairs the program files; mods and the
// launcher's settings stay as they are.
func (h *Home) Install(ctx context.Context, say Progress) error {
	tmp := h.path(".download")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	type ready struct {
		part
		file     string
		manifest []byte
	}
	var all []ready
	for _, p := range parts {
		rel, err := h.latest(ctx, p)
		if err != nil {
			return err
		}
		name := fmt.Sprintf(p.asset, rel.version())
		sig := p.sign.FindStringSubmatch(rel.Body)
		if sig == nil || rel.url(name) == "" {
			return fmt.Errorf("the newest release of %s has another form than expected, so nothing was installed", p.name)
		}
		r := ready{part: p, file: filepath.Join(tmp, name)}
		if err := download(ctx, rel.url(name), r.file, func(done, total int64) { say("Downloading "+p.name, done, total) }); err != nil {
			return err
		}
		if err := verify(p.key, sig[1], r.file); err != nil {
			return fmt.Errorf("the download of %s is damaged or not the official one, so nothing was installed", p.name)
		}
		if p.manifest != "" {
			if url := rel.url("Manifest.json"); url != "" {
				f := filepath.Join(tmp, "manifest")
				if err := download(ctx, url, f, func(int64, int64) {}); err != nil {
					return err
				}
				if r.manifest, err = os.ReadFile(f); err != nil {
					return err
				}
			} else {
				r.manifest, _ = json.MarshalIndent(map[string]any{
					"version": rel.version(), "signatures": map[string]string{name: sig[1]},
				}, "", "    ")
			}
		}
		all = append(all, r)
	}
	for _, r := range all {
		say("Installing "+r.name, 0, 0)
		if err := h.unpack(ctx, r.file, h.path(r.to)); err != nil {
			return err
		}
		if r.part.manifest == "" {
			continue
		}
		m := h.path(r.part.manifest)
		if err := errors.Join(os.MkdirAll(filepath.Dir(m), 0o755), os.WriteFile(m, r.manifest, 0o644)); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(h.Mods(), 0o755); err != nil {
		return err
	}
	if err := h.firstConfig(nil); err != nil {
		return err
	}
	h.mu.Lock()
	clear(h.files)
	h.mu.Unlock()
	if !h.Installed() {
		return errors.New("some XXMI files disappeared right after installing. An antivirus often does that to mod loaders. Allow the folder " + h.Dir + " there and try again")
	}
	return nil
}

func download(ctx context.Context, url, to string, say func(done, total int64)) error {
	r, err := get(ctx, url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	c := &counter{ctx: ctx, say: func(n int64) { say(n, r.ContentLength) }}
	n, err := io.Copy(f, io.TeeReader(r.Body, c))
	if err = errors.Join(err, f.Close()); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("the download stopped: %w", err)
	}
	if r.ContentLength >= 0 && n != r.ContentLength {
		return errors.New("the download stopped before its end")
	}
	return nil
}

// counter reports how many bytes went by and stops when the user cancels.
type counter struct {
	ctx context.Context
	n   int64
	say func(int64)
}

func (c *counter) Write(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	c.n += int64(len(b))
	c.say(c.n)
	return len(b), nil
}

func verify(key, sig, file string) error {
	der, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return err
	}
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return err
	}
	s, err := base64.StdEncoding.DecodeString(sig)
	if err != nil {
		return err
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return err
	}
	if k, ok := pub.(*ecdsa.PublicKey); !ok || !ecdsa.VerifyASN1(k, sum.Sum(nil), s) {
		return errors.New("wrong signature")
	}
	return nil
}

// unpack puts the content of a zip into a folder, over older files of the same name.
// The launcher's .exe comes last, because it is what makes an installation complete.
func (h *Home) unpack(ctx context.Context, file, to string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	var last []*zip.File
	put := func(f *zip.File) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := filepath.FromSlash(strings.ReplaceAll(f.Name, `\`, "/"))
		if !filepath.IsLocal(rel) {
			return fmt.Errorf("the archive has a file with a wrong path: %s", f.Name)
		}
		dst := filepath.Join(to, rel)
		if f.FileInfo().IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		defer r.Close()
		if err := write(dst, r, f.Modified); err != nil {
			return fmt.Errorf("%s cannot be written. Close XXMI and the game and try again (%w)", filepath.Base(dst), err)
		}
		return nil
	}
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, launcherExe) {
			last = append(last, f)
		} else if err := put(f); err != nil {
			return err
		}
	}
	for _, f := range last {
		if err := put(f); err != nil {
			return err
		}
	}
	return nil
}

// write replaces a file only once its new content is complete.
func write(dst string, r io.Reader, t time.Time) error {
	tmp := dst + ".new"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if err = errors.Join(err, f.Close()); err == nil {
		os.Chtimes(tmp, t, t)
		if err = os.Rename(tmp, dst); err == nil {
			return nil
		}
	}
	os.Remove(tmp)
	return err
}

// firstConfig writes the launcher's settings if there are none yet: from another
// installation, or just enough to open it on ZZZ.
func (h *Home) firstConfig(from []byte) error {
	to := h.path(configFile)
	if from == nil {
		if _, err := os.Stat(to); err == nil {
			return nil
		}
	}
	c := map[string]any{}
	if from != nil {
		if err := json.Unmarshal(from, &c); err != nil {
			return err
		}
	}
	delete(c, "Packages") // versions and release notes of the other installation
	child := func(m map[string]any, k string) map[string]any {
		v, ok := m[k].(map[string]any)
		if !ok {
			v = map[string]any{}
			m[k] = v
		}
		return v
	}
	l := child(c, "Launcher")
	l["active_importer"], l["enabled_importers"] = "ZZMI", []string{"ZZMI"}
	z := child(child(child(c, "Importers"), "ZZMI"), "Importer")
	z["importer_folder"], z["shortcut_deployed"] = "ZZMI/", true
	delete(z, "deployed_migoto_signatures")
	b, err := json.MarshalIndent(c, "", "    ")
	if err != nil {
		return err
	}
	return write(to, strings.NewReader(string(b)), time.Now())
}
