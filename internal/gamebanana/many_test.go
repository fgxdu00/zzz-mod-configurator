package gamebanana

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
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
			if m := most.Load(); mode == "good" && (m < 2 || m > 4 || redirects.Load() != 1) || mode == "one" && (m != 1 || parts.Load() != 0) {
				t.Error("connections:", m, "parts:", parts.Load(), "redirects:", redirects.Load())
			}
		})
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
	// What is left has no holes, so the next try can go on from there.
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 || len(b) == len(data) || bytes.Count(b, []byte("x")) != len(b) {
		t.Error(len(b), err)
	}
}
