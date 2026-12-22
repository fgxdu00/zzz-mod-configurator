package gamebanana

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// MaxConnections is how many connections one file may use.
const MaxConnections = 8

const pieceTries = 3 // without any new data, before a connection gives up

// piece is a part of the file that still has to arrive.
type piece struct{ at, end int64 }

// many downloads the rest of a file in pieces, over several connections at the same time. The
// file servers send each connection only a little per second. Whatever goes wrong, the start of the
// file that has no holes is left at path, and Download goes on from there with one connection.
func (c *Client) many(ctx context.Context, f File, path string, conns int, progress func(got, total int64)) error {
	var from int64
	if i, err := os.Stat(path); err == nil {
		from = i.Size()
	}
	if f.Size-from < 2*c.Piece {
		return nil
	}
	// It has another name while it has holes: its size would say that it is complete.
	holes := path + "s"
	os.Remove(holes)
	if err := os.Rename(path, holes); err != nil && !os.IsNotExist(err) {
		return nil
	}
	out, err := os.OpenFile(holes, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}

	var mu sync.Mutex
	todo, got := []piece{}, from
	for at := from; at < f.Size; at += c.Piece {
		todo = append(todo, piece{at, min(at+c.Piece, f.Size)})
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var failed error // of the disk
	next := func() *piece {
		mu.Lock()
		defer mu.Unlock()
		if len(todo) == 0 || ctx.Err() != nil {
			return nil
		}
		p := todo[0]
		todo = todo[1:]
		return &p
	}
	write := func(p *piece, b []byte) error {
		_, err := out.WriteAt(b, p.at)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			failed = err
			stop()
			return err
		}
		p.at, got = p.at+int64(len(b)), got+int64(len(b))
		progress(got, f.Size)
		return nil
	}
	// work loads pieces until none is left or the server does not want this connection.
	work := func(address string, first func(address string)) {
		found := first == nil
		started := func(final string) {
			address = final
			if !found {
				found = true
				first(final)
			}
		}
		for p := next(); p != nil; p = next() {
			pause := c.Pause
			for tries := 0; p.at < p.end; {
				was := p.at
				err := c.piece(ctx, address, f.Size, p, write, started)
				if p.at > was {
					tries, pause = 0, c.Pause
				} else {
					tries++
				}
				if p.at < p.end && (tries >= pieceTries || !found || err == errWhole || sleep(ctx, pause) != nil) {
					mu.Lock()
					todo = append([]piece{*p}, todo...) // for the others
					mu.Unlock()
					return
				}
				pause *= 2
			}
		}
	}

	// The first connection finds the server that has the file. The others go straight there.
	var all sync.WaitGroup
	all.Go(func() {
		work(f.URL, func(address string) {
			for range conns - 1 {
				all.Go(func() { work(address, nil) })
			}
		})
	})
	all.Wait()

	whole := f.Size
	for _, p := range todo {
		whole = min(whole, p.at)
	}
	err = failed
	if e := out.Truncate(whole); err == nil {
		err = e
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if e := os.Rename(holes, path); err == nil {
		err = e
	}
	return err
}

// errWhole says that the server does not send parts of this file.
var errWhole = fmt.Errorf("the server only sends whole files")

// piece loads the rest of p. started gets the final address as soon as the server agrees to send parts.
func (c *Client) piece(ctx context.Context, address string, size int64, p *piece, write func(*piece, []byte) error, started func(string)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	watch := time.AfterFunc(stall, stop)
	defer watch.Stop()
	res, err := c.send(ctx, c.Files, address, map[string]string{"Range": fmt.Sprintf("bytes=%d-%d", p.at, p.end-1)})
	if err != nil {
		return ErrFiles
	}
	defer res.Body.Close()
	final := res.Request.URL.String()
	switch {
	case !c.trusted(final) || res.StatusCode == http.StatusOK:
		return errWhole
	case res.StatusCode != http.StatusPartialContent || strings.HasPrefix(res.Header.Get("Content-Type"), "text/html"):
		return ErrBusy
	case res.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", p.at, p.end-1, size):
		return errWhole
	}
	started(final)
	buf := make([]byte, 128<<10)
	for p.at < p.end {
		n, err := res.Body.Read(buf[:min(int64(len(buf)), p.end-p.at)])
		if n > 0 {
			watch.Reset(stall)
			if e := write(p, buf[:n]); e != nil {
				return e
			}
		}
		if err != nil && p.at < p.end {
			return ErrFiles
		}
	}
	io.Copy(io.Discard, io.LimitReader(res.Body, 1)) // to the end, so the connection can be used again
	return nil
}
