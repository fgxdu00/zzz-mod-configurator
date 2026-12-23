package gamebanana

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestManyConnections(t *testing.T) {
	data := make([]byte, 1<<20+77)
	for i := range data {
		data[i] = byte(rand.Uint32())
	}
	sum := md5.Sum(data)
	for _, mode := range []string{"good", "one", "whole files", "two at most", "breaks", "wrong parts", "started before", "no checksum"} {
		t.Run(mode, func(t *testing.T) {
			var now, most, parts, redirects, broken atomic.Int32
			c := fake(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/dl/1" {
					redirects.Add(1)
					http.Redirect(w, r, "/files/a.zip", http.StatusFound)
					return
				}
				n := now.Add(1)
				defer now.Add(-1)
				for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
				}
				var from, to int
				if k, _ := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to); k == 2 {
					parts.Add(1)
				}
				time.Sleep(5 * time.Millisecond)
				switch {
				case mode == "whole files":
					r.Header.Del("Range")
				case mode == "two at most" && n > 2:
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				case mode == "breaks" && to > 0 && broken.Add(1)%3 == 0:
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
					w.Header().Set("Content-Length", fmt.Sprint(to-from+1))
					w.WriteHeader(http.StatusPartialContent)
					w.Write(data[from : from+(to-from)/2+1])
					w.(http.Flusher).Flush()
					panic(http.ErrAbortHandler)
				case mode == "wrong parts" && from > 0 && to > 0:
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
					w.WriteHeader(http.StatusPartialContent)
					w.Write(data[:to-from+1])
					return
				}
				http.ServeContent(w, r, "a.zip", time.Time{}, bytes.NewReader(data))
			})
			c.Piece = 64 << 10
			f := File{URL: c.Site + "/dl/1", Size: int64(len(data)), MD5: hex.EncodeToString(sum[:])}
			if mode == "no checksum" {
				f.MD5 = ""
			}
			conns, path := 4, filepath.Join(t.TempDir(), "1.part")
			if mode == "one" {
				conns = 1
			}
			if mode == "started before" {
				os.WriteFile(path, data[:100_001], 0o644)
			}
			var last int64
			if err := c.Download(t.Context(), f, path, conns, func(got, total int64) { last = got }); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(path); !bytes.Equal(b, data) {
				t.Error("wrong content")
			}
			if last != f.Size {
				t.Error("the progress ends at", last)
			}
			if _, err := os.Stat(path + "s"); !os.IsNotExist(err) {
				t.Error("the file with holes is left over")
			}
			if m := most.Load(); mode == "good" && (m < 2 || m > 4) || mode == "one" && (m != 1 || parts.Load() != 0) {
				t.Error("connections:", m, "parts:", parts.Load(), "redirects:", redirects.Load())
			}
		})
	}
}

// GameBanana offers HTTP/2, which the parts of a file must not use.
func TestManyConnectionsOverTLS(t *testing.T) {
	data := bytes.Repeat([]byte("abc"), 1<<18)
	var most, now, other atomic.Int32
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := now.Add(1); n > most.Load() {
			most.Store(n)
		}
		defer now.Add(-1)
		if r.ProtoMajor != 1 {
			other.Add(1)
		}
		time.Sleep(5 * time.Millisecond)
		http.ServeContent(w, r, "a.zip", time.Time{}, bytes.NewReader(data))
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	http.DefaultTransport.(*http.Transport).Clone() // sets up HTTP/2 there, as in the app
	c := New()
	c.Site, c.Pause, c.Piece = s.URL, time.Millisecond, 64<<10
	roots := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	for _, h := range []*http.Client{c.HTTP, c.Files} {
		tr := h.Transport.(*http.Transport)
		if tr.TLSClientConfig == nil {
			tr.TLSClientConfig = &tls.Config{}
		}
		tr.TLSClientConfig.RootCAs = roots
	}
	path := filepath.Join(t.TempDir(), "1.part")
	if err := c.Download(t.Context(), File{URL: s.URL + "/dl/1", Size: int64(len(data))}, path, 4, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, data) || most.Load() < 2 || other.Load() != 0 {
		t.Error("connections:", most.Load(), "requests over HTTP/2:", other.Load())
	}
}

func TestManyConnectionsCancel(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 1<<20)
	var n atomic.Int32
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) > 6 {
			<-r.Context().Done()
			return
		}
		http.ServeContent(w, r, "a.zip", time.Time{}, bytes.NewReader(data))
	})
	c.Piece = 64 << 10
	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	path := filepath.Join(t.TempDir(), "1.part")
	err := c.Download(ctx, File{URL: c.Site + "/dl/1", Size: int64(len(data))}, path, 4, func(int64, int64) {})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	f := File{URL: c.Site + "/dl/1", Size: int64(len(data))}
	had := Have(f, path)
	if had == 0 || had == f.Size {
		t.Fatal("left:", had)
	}
	// The next try only loads what is missing, also with one connection.
	n.Store(-1000)
	first := int64(-1)
	if err := c.Download(t.Context(), f, path, 1, func(got, _ int64) {
		if first < 0 {
			first = got
		}
	}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, data) || first <= had {
		t.Error("started over:", had, first)
	}
	if es, _ := os.ReadDir(filepath.Dir(path)); len(es) != 1 {
		t.Error("files are left over:", es)
	}
}

// One of the servers is very slow and one says nothing at all. Connections move to the good one.
func TestSlowServers(t *testing.T) {
	t.Parallel()
	data := make([]byte, 24<<20)
	for i := range data {
		data[i] = byte(i * i >> 7)
	}
	var asked atomic.Int32
	slow := func(perSecond int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(&dripping{w, r, perSecond}, r, "a.zip", time.Time{}, bytes.NewReader(data))
		}
	}
	serve := func(h http.HandlerFunc) string {
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return s.URL
	}
	servers := []string{serve(slow(20_000)), serve(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }), serve(slow(1_500_000))}
	c := fake(t, nil)
	files := serve(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, servers[int(asked.Add(1)-1)%3]+"/a.zip", http.StatusFound)
	})
	c.Site = serve(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, files+"/a.zip", http.StatusFound) })
	c.trust = func(string) bool { return true }
	sum := md5.Sum(data)
	start, path := time.Now(), filepath.Join(t.TempDir(), "1.part")
	if err := c.Download(t.Context(), File{URL: c.Site + "/dl/1", Size: int64(len(data)), MD5: hex.EncodeToString(sum[:])}, path, 6, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, data) {
		t.Error("wrong content")
	}
	t.Log("took", time.Since(start), "servers asked for", asked.Load())
	if time.Since(start) > 40*time.Second {
		t.Error("slow connections were not replaced")
	}
}

// dripping sends so many bytes per second.
type dripping struct {
	http.ResponseWriter
	r         *http.Request
	perSecond int
}

func (d *dripping) Write(b []byte) (int, error) {
	done := 0
	for step := max(1, d.perSecond/20); done < len(b); {
		n, err := d.ResponseWriter.Write(b[done:min(len(b), done+step)])
		if done += n; err != nil {
			return done, err
		}
		d.ResponseWriter.(http.Flusher).Flush()
		select {
		case <-time.After(50 * time.Millisecond):
		case <-d.r.Context().Done():
			return done, d.r.Context().Err()
		}
	}
	return done, nil
}

// The server needs long before it sends anything, and every new request waits that long again.
// Later one connection gets stuck with the last piece.
func TestPatience(t *testing.T) {
	t.Parallel()
	data := bytes.Repeat([]byte("0123456789abcdef"), 1<<19)
	var n, early atomic.Int32
	var sent atomic.Bool
	c := fake(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if !sent.Load() {
			early.Add(1)
			select {
			case <-time.After(24 * time.Second):
			case <-r.Context().Done():
				return
			}
			sent.Store(true)
		} else if n.Load()%5 == 0 {
			<-r.Context().Done() // stuck
			return
		}
		http.ServeContent(w, r, "a.zip", time.Time{}, bytes.NewReader(data))
	})
	start, path := time.Now(), filepath.Join(t.TempDir(), "1.part")
	if err := c.Download(t.Context(), File{URL: c.Site + "/dl/1", Size: int64(len(data))}, path, 16, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	t.Log("took", time.Since(start), "requests", n.Load(), "before the first data", early.Load())
	if !bytes.Equal(b, data) || time.Since(start) > 34*time.Second || early.Load() > 10 {
		t.Error("the app did not wait, or the end took too long")
	}
}
