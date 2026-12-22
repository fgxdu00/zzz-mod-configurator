// Package unpack takes mods out of zip, 7z, rar and tar files without trusting them.
package unpack

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
	"github.com/ulikunitz/xz"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
)

var (
	ErrPassword = errors.New("this archive has a password, so the app cannot unpack it")
	ErrDamaged  = errors.New("this archive is damaged")
	ErrNoMod    = errors.New("there is no mod config (.ini) in this file, so the game would not load it")
	ErrLoader   = errors.New("this file contains a mod loader, not a mod")
	ErrTooBig   = errors.New("this archive unpacks to more than the app allows")
	ErrFormat   = errors.New("this file is not an archive the app knows (zip, 7z, rar or tar)")
)

// Limits stop an archive that would fill the disk.
var (
	MaxBytes int64 = 8 << 30
	MaxFiles       = 20000
)

const depth = 3 // archives inside archives

type Result struct {
	Files   int
	LeftOut []string // programs and scripts, which a mod does not need
}

type entry struct {
	name   string
	size   int64
	dir    bool
	odd    bool // a link or a device
	locked bool
	when   time.Time
	open   func() (io.ReadCloser, error)
}

type job struct {
	ctx    context.Context
	bytes  int64
	files  int
	done   func(int64)
	result Result
}

// Archive is a file to unpack. Name is the folder it gets if a mod comes in several files.
type Archive struct{ Path, Name string }

// Mod unpacks into dir, which must be empty. The files of a single archive are directly in it,
// several archives get a folder each. progress gets the number of bytes written so far.
func Mod(ctx context.Context, list []Archive, dir string, progress func(int64)) (Result, error) {
	j := &job{ctx: ctx, done: progress}
	for _, a := range list {
		to := dir
		if len(list) > 1 {
			name := cmp.Or(CleanName(a.Name), "part")
			to = filepath.Join(dir, name)
			for n := 2; os.Mkdir(to, 0o755) != nil; n++ {
				if n > 100 {
					return j.result, fmt.Errorf("the folder %s cannot be made", to)
				}
				to = filepath.Join(dir, fmt.Sprintf("%s (%d)", name, n))
			}
		}
		if err := j.one(a.Path, to); err != nil {
			return j.result, err
		}
	}
	return j.check(dir)
}

// Folder does the same for files that are in dir already: it unpacks the archives there if
// there is no mod yet.
func Folder(ctx context.Context, dir string, progress func(int64)) (Result, error) {
	j := &job{ctx: ctx, done: progress}
	if err := j.inner(dir, depth); err != nil {
		return j.result, err
	}
	return j.check(dir)
}

func (j *job) check(dir string) (Result, error) {
	if has(dir, func(n string) bool { return strings.EqualFold(n, "d3dx.ini") }) {
		return j.result, ErrLoader
	}
	if !has(dir, isINI) {
		return j.result, ErrNoMod
	}
	j.result.Files = j.files
	return j.result, nil
}

// Wanted cleans the path of a file for a mod. It is empty for a file nobody needs, and ok is
// false for a program or script.
func Wanted(path string) (name string, ok bool) {
	if name = Clean(path); name == "" || junk(name) || !filepath.IsLocal(filepath.FromSlash(name)) {
		return "", false
	}
	return name, !risky(name)
}

// one unpacks an archive, and the archives in it if there is no mod yet.
func (j *job) one(archive, dir string) error {
	if err := j.archive(archive, dir); err != nil {
		return err
	}
	return j.inner(dir, depth-1)
}

func (j *job) inner(dir string, depth int) error {
	for range depth {
		if has(dir, isINI) {
			break
		}
		inner := find(dir, isArchive)
		if len(inner) == 0 {
			break
		}
		for _, p := range inner {
			to := strings.TrimSuffix(p, filepath.Ext(p))
			if _, err := os.Lstat(to); err == nil {
				to = p + "_"
			}
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
			if err := j.archive(p, to); err != nil {
				return err
			}
			if err := os.Remove(p); err != nil {
				return err
			}
		}
	}
	return flatten(dir)
}

func (j *job) archive(p, dir string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	switch {
	case bytes.HasPrefix(head, []byte("PK")):
		return j.zip(f, st.Size(), dir)
	case bytes.HasPrefix(head, []byte("7z\xbc\xaf\x27\x1c")):
		return j.sevenZip(f, st.Size(), dir)
	case bytes.HasPrefix(head, []byte("Rar!\x1a\x07")):
		return j.rar(f, dir)
	case isTar(head):
		return j.tar(f, dir)
	case bytes.HasPrefix(head, []byte("\x1f\x8b")):
		r, err := gzip.NewReader(f)
		return j.packed(dir, r, err)
	case bytes.HasPrefix(head, []byte("BZh")):
		return j.packed(dir, bzip2.NewReader(f), nil)
	case bytes.HasPrefix(head, []byte("\xfd7zXZ\x00")):
		r, err := xz.NewReader(f)
		return j.packed(dir, r, err)
	}
	return ErrFormat
}

func isTar(head []byte) bool { return len(head) >= 262 && string(head[257:262]) == "ustar" }

// packed reads a tar inside gzip, bzip2 or xz.
func (j *job) packed(dir string, r io.Reader, err error) error {
	if err != nil {
		return problem(err)
	}
	in := bufio.NewReaderSize(r, 64<<10)
	if head, _ := in.Peek(512); !isTar(head) {
		return ErrFormat
	}
	return j.tar(in, dir)
}

// tar is what some authors upload under the name .zip.
func (j *job) tar(in io.Reader, dir string) error {
	r := tar.NewReader(in)
	for {
		e, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return problem(err)
		}
		mode := e.FileInfo().Mode()
		err = j.write(dir, entry{name: decode(e.Name), size: e.Size, dir: mode.IsDir(), odd: odd(mode) || e.Typeflag == tar.TypeLink, when: e.ModTime,
			open: func() (io.ReadCloser, error) { return io.NopCloser(r), nil }})
		if err != nil {
			return err
		}
	}
}

func (j *job) zip(f *os.File, size int64, dir string) error {
	r, err := zip.NewReader(f, size)
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrDamaged, err)
	}
	for _, e := range r.File {
		name := e.Name
		if e.NonUTF8 || !utf8.ValidString(name) {
			name = decode(name)
		}
		err := j.write(dir, entry{name: name, size: int64(e.UncompressedSize64), dir: e.FileInfo().IsDir(), odd: odd(e.Mode()),
			locked: e.Flags&1 != 0, when: e.Modified, open: e.Open})
		if err != nil {
			return err
		}
	}
	return nil
}

// decode reads names from old zip programs, which do not say which alphabet they used.
func decode(name string) string {
	if utf8.ValidString(name) {
		return name
	}
	if s, err := simplifiedchinese.GB18030.NewDecoder().String(name); err == nil && !strings.ContainsRune(s, utf8.RuneError) {
		return s
	}
	s, _ := charmap.CodePage437.NewDecoder().String(name)
	return s
}

func (j *job) sevenZip(f *os.File, size int64, dir string) (err error) {
	defer func() { // the library can stop on broken files
		if p := recover(); p != nil {
			err = fmt.Errorf("%w (%v)", ErrDamaged, p)
		}
	}()
	r, err := sevenzip.NewReader(f, size)
	if err != nil {
		return problem(err)
	}
	for _, e := range r.File {
		err := j.write(dir, entry{name: e.Name, size: int64(e.UncompressedSize), dir: e.FileInfo().IsDir(), odd: odd(e.Mode()), when: e.Modified, open: e.Open})
		if err != nil {
			return err
		}
	}
	return nil
}

func (j *job) rar(f *os.File, dir string) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%w (%v)", ErrDamaged, p)
		}
	}()
	r, err := rardecode.NewReader(f, rardecode.MaxDictionarySize(1<<30))
	if err != nil {
		return problem(err)
	}
	for {
		e, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return problem(err)
		}
		err = j.write(dir, entry{name: e.Name, size: e.UnPackedSize, dir: e.IsDir, odd: odd(e.Mode()), locked: e.Encrypted || e.HeaderEncrypted,
			when: e.ModificationTime, open: func() (io.ReadCloser, error) { return io.NopCloser(r), nil }})
		if err != nil {
			return err
		}
	}
}

func problem(err error) error {
	var locked *sevenzip.ReadError
	if errors.As(err, &locked) && locked.Encrypted || errors.Is(err, rardecode.ErrArchiveEncrypted) || errors.Is(err, rardecode.ErrArchivedFileEncrypted) || errors.Is(err, rardecode.ErrBadPassword) {
		return ErrPassword
	}
	var disk *fs.PathError
	if errors.As(err, &disk) || errors.Is(err, context.Canceled) || errors.Is(err, ErrTooBig) {
		return err
	}
	return fmt.Errorf("%w (%v)", ErrDamaged, err)
}

func odd(m fs.FileMode) bool { return m&(fs.ModeType&^fs.ModeDir) != 0 }

func (j *job) write(dir string, e entry) error {
	if err := j.ctx.Err(); err != nil {
		return err
	}
	name := Clean(e.name)
	if name == "" || e.odd || junk(name) {
		return nil
	}
	if e.locked {
		return ErrPassword
	}
	to := filepath.Join(dir, filepath.FromSlash(name))
	if rel, err := filepath.Rel(dir, to); err != nil || !filepath.IsLocal(rel) {
		return ErrDamaged
	}
	if e.dir {
		return os.MkdirAll(to, 0o755)
	}
	if risky(name) {
		j.result.LeftOut = append(j.result.LeftOut, name)
		return nil
	}
	if j.files++; j.files > MaxFiles || e.size > MaxBytes {
		return ErrTooBig
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil // the same name twice: the first one counts
	}
	if err != nil {
		return err
	}
	in, err := e.open()
	if err == nil {
		_, err = io.Copy(io.MultiWriter(out, j), in)
		err = errors.Join(err, in.Close())
	}
	if err != nil {
		out.Close()
		return problem(err)
	}
	if err := out.Close(); err != nil {
		return err
	}
	if !e.when.IsZero() && e.when.Year() > 1980 {
		os.Chtimes(to, e.when, e.when)
	}
	return nil
}

// Write counts unpacked bytes.
func (j *job) Write(b []byte) (int, error) {
	if j.bytes += int64(len(b)); j.bytes > MaxBytes {
		return 0, ErrTooBig
	}
	if j.done != nil {
		j.done(j.bytes)
	}
	return len(b), j.ctx.Err()
}

var (
	badChars = regexp.MustCompile(`[<>:"|?*\x00-\x1f]`)
	reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)
)

// Clean turns a path from an archive into a safe relative path for Windows.
func Clean(name string) string {
	parts := []string{}
	for _, p := range strings.Split(strings.ReplaceAll(name, `\`, "/"), "/") {
		if p = CleanName(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "/")
}

// CleanName makes one file or folder name valid on Windows. "." and ".." become "".
func CleanName(p string) string {
	p = strings.TrimRight(badChars.ReplaceAllString(strings.ToValidUTF8(p, "_"), "_"), " .")
	if reserved.MatchString(p) {
		p = "_" + p
	}
	return p
}

func ext(n string) string { return strings.ToLower(filepath.Ext(n)) }

func junk(name string) bool {
	base := strings.ToLower(filepath.Base(name))
	return strings.HasPrefix(name, "__MACOSX/") || name == "__MACOSX" || strings.HasPrefix(base, "._") || slices.Contains([]string{".ds_store", "thumbs.db", "desktop.ini"}, base)
}

var programs = strings.Fields(".exe .dll .com .scr .pif .cpl .sys .msi .msp .bat .cmd .ps1 .psm1 .vbs .vbe .js .jse .wsf .wsh .hta .lnk .url .reg .jar .py .pyw .pyc .inf .chm .appref-ms .application .gadget .msc")

func risky(name string) bool { return slices.Contains(programs, ext(name)) }

func isINI(n string) bool { return ext(n) == ".ini" }
func isArchive(n string) bool {
	return slices.Contains([]string{".zip", ".7z", ".rar", ".tar", ".tgz"}, ext(n))
}

func find(dir string, want func(string) bool) []string {
	out := []string{}
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() && want(e.Name()) {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func has(dir string, want func(string) bool) bool { return len(find(dir, want)) > 0 }

// flatten removes folders that only hold one other folder, so the mod is not buried.
func flatten(dir string) error {
	for range 16 {
		es, err := os.ReadDir(dir)
		if err != nil || len(es) != 1 || !es[0].IsDir() {
			return err
		}
		outer := filepath.Join(dir, es[0].Name())
		tmp := filepath.Join(dir, ".zmc-unpack")
		if err := rename(outer, tmp); err != nil {
			return err
		}
		inner, err := os.ReadDir(tmp)
		if err != nil {
			return err
		}
		for _, e := range inner {
			if err := rename(filepath.Join(tmp, e.Name()), filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
		if err := os.Remove(tmp); err != nil {
			return err
		}
	}
	return nil
}

// rename tries for a moment, because a virus scanner may still look at the new files.
func rename(from, to string) (err error) {
	for range 20 {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}
