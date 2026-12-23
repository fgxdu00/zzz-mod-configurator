package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestApply(t *testing.T) {
	dir := t.TempDir()
	p := At(filepath.Join(dir, "App.exe"), "1.0")
	write := func(path string, b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(p.Target, []byte("old"))
	if p.Ready() || p.Apply() == nil {
		t.Fatal("ready without a new version")
	}

	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w", "-o", p.new(), module)
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	full, err := os.ReadFile(p.new())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 100, 4096, len(full) / 2, len(full) - 1000} {
		write(p.new(), full[:n])
		if p.Ready() {
			t.Fatalf("a file with %d of %d bytes counts as complete", n, len(full))
		}
	}
	write(p.new(), full)
	write(p.old(), []byte("left over"))
	if !p.Ready() {
		t.Fatal("the new version is not seen")
	}
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p.Target); len(b) != len(full) {
		t.Fatal("the app was not replaced")
	}
	if b, _ := os.ReadFile(p.old()); string(b) != "old" {
		t.Fatal("the old version was not set aside")
	}
	if p.Ready() {
		t.Fatal("still ready afterwards")
	}
	p.Clean()
	if es, _ := os.ReadDir(p.dir); len(es) != 0 {
		t.Fatal("files are left over")
	}
	if b, _ := os.ReadFile(p.kept); string(b) != "old" {
		t.Fatal("the old version is gone")
	}
	if p.Previous() != "" || p.GoBack() == nil {
		t.Fatal("it goes back to something that is not this app")
	}
	v := fileVersion(p.Target)
	if parse(v) == nil {
		t.Fatalf("version %q", v)
	}

	// An older version is not an update, but the way back.
	p.Version = "99.0"
	write(p.new(), full)
	if p.Ready() {
		t.Fatal("an older version counts as new")
	}
	write(p.kept, full)
	write(p.Target, []byte("99"))
	if p.Previous() != v {
		t.Fatalf("previous %q", p.Previous())
	}
	if err := p.GoBack(); err != nil {
		t.Fatal(err)
	}
	if fileVersion(p.Target) != v || whole(p.new()) {
		t.Fatal("not back")
	}
	p.Clean()
	if b, _ := os.ReadFile(p.kept); string(b) != "99" {
		t.Fatal("the newer version is gone")
	}
}
