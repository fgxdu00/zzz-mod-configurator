package unpack

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type item struct{ name, body string }

func pack(t *testing.T, items ...item) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, i := range items {
		w, err := z.CreateHeader(&zip.FileHeader{Name: i.name, NonUTF8: true, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(i.body))
	}
	z.Close()
	p := filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func files(dir string) []string {
	out := []string{}
	for _, p := range find(dir, func(string) bool { return true }) {
		rel, _ := filepath.Rel(dir, p)
		out = append(out, filepath.ToSlash(rel))
	}
	return out
}

func body(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMod(t *testing.T) {
	inner := body(t, pack(t, item{"Deep/x.ini", "i"}, item{"Deep/t.dds", "t"}))
	for _, c := range []struct {
		name  string
		items []item
		want  []string
		left  int
		err   error
	}{
		{"plain", []item{{"mod.ini", "a"}, {"tex/a.dds", "b"}}, []string{"mod.ini", "tex/a.dds"}, 0, nil},
		{"one outer folder", []item{{"A/B/", ""}, {"A/B/mod.ini", "a"}, {"A/B/tex/a.dds", "b"}}, []string{"mod.ini", "tex/a.dds"}, 0, nil},
		{"outer folder with the same name inside", []item{{"A/A/A.ini", "a"}, {"A/A/A/x.dds", "b"}}, []string{"A/x.dds", "A.ini"}, 0, nil},
		{"backslashes", []item{{`A\mod.ini`, "a"}, {`A\tex\a.dds`, "b"}}, []string{"mod.ini", "tex/a.dds"}, 0, nil},
		{"outside", []item{{"../../evil.ini", "a"}, {"/abs/b.ini", "b"}, {`C:\c.ini`, "c"}}, []string{"C_/c.ini", "abs/b.ini", "evil.ini"}, 0, nil},
		{"programs and junk", []item{{"m.ini", "a"}, {"Fix.EXE", "x"}, {"run.bat", "x"}, {"__MACOSX/._m.ini", "x"}, {"desktop.ini", "x"}}, []string{"m.ini"}, 2, nil},
		{"names Windows refuses", []item{{"m.ini", "a"}, {"con.dds", "b"}, {"what?. ", "c"}}, []string{"_con.dds", "m.ini", "what_"}, 0, nil},
		{"Chinese names", []item{{"\xd6\xd0\xce\xc4.ini", "a"}}, []string{"中文.ini"}, 0, nil},
		{"archive in archive", []item{{"Read me.txt", "r"}, {"inner.zip", inner}}, []string{"Read me.txt", "inner/Deep/t.dds", "inner/Deep/x.ini"}, 0, nil},
		{"only an archive", []item{{"inner.zip", inner}}, []string{"t.dds", "x.ini"}, 0, nil},
		{"no mod", []item{{"photo.jpg", "a"}}, nil, 0, ErrNoMod},
		{"loader", []item{{"d3dx.ini", "a"}, {"d3d11.dll", "a"}}, nil, 1, ErrLoader},
	} {
		dir := t.TempDir()
		r, err := Mod(context.Background(), []Archive{{Path: pack(t, c.items...)}}, dir, nil)
		if !errors.Is(err, c.err) || err == nil && !slices.Equal(files(dir), c.want) || len(r.LeftOut) != c.left {
			t.Errorf("%s: %v, %v, left out %v", c.name, files(dir), err, r.LeftOut)
		}
	}
}

func TestLimitsAndDamage(t *testing.T) {
	old := MaxBytes
	MaxBytes = 1000
	big := pack(t, item{"a.ini", string(make([]byte, 5000))})
	if _, err := Mod(context.Background(), []Archive{{Path: big}}, t.TempDir(), nil); !errors.Is(err, ErrTooBig) {
		t.Error("too big:", err)
	}
	MaxBytes = old
	b := []byte(body(t, big))
	for i := 40; i < 60 && i < len(b); i++ {
		b[i] ^= 0xff
	}
	broken := filepath.Join(t.TempDir(), "b.zip")
	os.WriteFile(broken, b, 0o644)
	if _, err := Mod(context.Background(), []Archive{{Path: broken}}, t.TempDir(), nil); !errors.Is(err, ErrDamaged) {
		t.Error("damaged:", err)
	}
	os.WriteFile(broken, []byte("<html>"), 0o644)
	if _, err := Mod(context.Background(), []Archive{{Path: broken}}, t.TempDir(), nil); !errors.Is(err, ErrFormat) {
		t.Error("not an archive:", err)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := Mod(ctx, []Archive{{Path: big}}, t.TempDir(), nil); !errors.Is(err, context.Canceled) {
		t.Error("cancel:", err)
	}
}

// The samples hold Sample/mod.ini and Sample/Textures/body.dds.
func TestOtherFormats(t *testing.T) {
	samples, _ := filepath.Glob("testdata/*")
	if len(samples) < 2 {
		t.Fatal("samples are missing")
	}
	for _, p := range samples {
		dir := t.TempDir()
		if _, err := Mod(context.Background(), []Archive{{Path: p}}, dir, nil); err != nil || !slices.Equal(files(dir), []string{"Textures/body.dds", "mod.ini"}) {
			t.Errorf("%s: %v %v", p, files(dir), err)
		}
	}
}

func TestSeveralArchives(t *testing.T) {
	dir := t.TempDir()
	core, assets := pack(t, item{"Core/a.ini", "a"}), pack(t, item{"Assets/tex/a.dds", "b"}, item{"Assets/tex2/b.dds", "b"})
	_, err := Mod(context.Background(), []Archive{{core, "core"}, {assets, "assets"}, {core, "core"}}, dir, nil)
	if want := []string{"assets/tex/a.dds", "assets/tex2/b.dds", "core/a.ini", "core (2)/a.ini"}; err != nil || !slices.Equal(files(dir), want) {
		t.Error(files(dir), err)
	}
}

func TestTarUnderAnotherName(t *testing.T) {
	var plain, packed bytes.Buffer
	w := tar.NewWriter(&plain)
	for _, h := range []tar.Header{{Name: "Coat/", Typeflag: tar.TypeDir}, {Name: "Coat/a.ini", Size: 1}, {Name: "Coat/../../b.dds", Size: 1}, {Name: "Coat/run.exe", Size: 1},
		{Name: "Coat/link.ini", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}, {Name: "Coat/hard.ini", Typeflag: tar.TypeLink, Linkname: "Coat/a.ini"}} {
		h.Mode, h.Format = 0o644, tar.FormatGNU
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("x")[:h.Size])
	}
	w.Close()
	z := gzip.NewWriter(&packed)
	z.Write(plain.Bytes())
	z.Close()
	for _, b := range [][]byte{plain.Bytes(), packed.Bytes()} {
		p, dir := filepath.Join(t.TempDir(), "coat.zip"), t.TempDir()
		os.WriteFile(p, b, 0o644)
		r, err := Mod(context.Background(), []Archive{{Path: p}}, dir, nil)
		if want := []string{"a.ini", "b.dds"}; err != nil || !slices.Equal(files(dir), want) || len(r.LeftOut) != 1 {
			t.Error(files(dir), r, err)
		}
		os.WriteFile(p, b[:len(b)/3], 0o644)
		if _, err := Mod(context.Background(), []Archive{{Path: p}}, t.TempDir(), nil); err == nil {
			t.Error("half an archive was taken")
		}
	}
}
