package gamebanana

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// MaxConnections is how many connections one file may use.
const MaxConnections = 16

const (
	pieceTries = 3         // without any new data, before a connection gives up
	smallPiece = 512 << 10 // a smaller one is not worth a connection of its own
	bigPiece   = 16 << 20
	gentle     = 4                // connections until the first data arrives
	racers     = 3                // connections that may load the same piece at the end
	patience   = 75 * time.Second // for a server that has not answered yet. They often need long to find a file.
	hung       = 90 * time.Second // without any data at all
	window     = 5                // seconds over which speed is measured
	tooSlow    = 100_000          // bytes per second: always worth asking for another server
	saveEvery  = 5                // seconds
	maxHops    = 6
)

// piece is a part of the file that still has to arrive.
type piece struct {
	At  int64 `json:"at"`
	End int64 `json:"end"`

	joined time.Time // when the last connection began with it
}

// A file that is loaded over several connections has holes until it is done. It is called path+"s"
// then, because its size would say that it is complete, and holes lists what is missing. So it can
// go on where it was, even after a crash.
type holes struct {
	Size int64   `json:"size"`
	MD5  string  `json:"md5"`
	Todo []piece `json:"todo"`
}

func holesFile(path string) string { return path + "s.json" }

// readHoles returns what is missing, or nil if there is nothing to go on with.
func readHoles(f File, path string) []piece {
	var h holes
	b, err := os.ReadFile(holesFile(path))
	if err != nil || json.Unmarshal(b, &h) != nil || h.Size != f.Size || h.MD5 != f.MD5 || len(h.Todo) == 0 {
		return nil
	}
	i, err := os.Stat(path + "s")
	if err != nil {
		return nil
	}
	reach := h.Size // what lies before the last missing piece has to be there
	if last := h.Todo[len(h.Todo)-1]; last.End == h.Size {
		reach = last.At
	}
	if i.Size() < reach {
		return nil
	}
	for i, p := range h.Todo {
		if p.At < 0 || p.At >= p.End || p.End > h.Size || i > 0 && p.At < h.Todo[i-1].End {
			return nil
		}
	}
	return h.Todo
}

// Have tells how much of a file is there already.
func Have(f File, path string) int64 {
	if todo := readHoles(f, path); todo != nil {
		return f.Size - remaining(todo)
	}
	return length(path)
}

// Discard deletes what was loaded of a file.
func Discard(path string) {
	for _, p := range []string{path, path + "s", holesFile(path)} {
		os.Remove(p)
	}
}

func remaining(todo []piece) (n int64) {
	for _, p := range todo {
		n += p.End - p.At
	}
	return n
}

// swarm loads one file over several connections. The file servers differ a lot, and the same one can
// send one connection a hundred times as much as the next. So every connection asks for a server of
// its own, and slow ones are replaced.
type swarm struct {
	c        *Client
	f        File
	by       *http.Client // does not follow redirects by itself
	out      *os.File
	progress func(got, total int64)
	stop     context.CancelFunc

	mu      sync.Mutex
	todo    []*piece // in order
	live    []*conn
	got     int64
	moved   time.Time          // when the last data arrived
	door    string             // the address that hands out the servers
	opened  func()             // called once when the door is known
	servers map[string]float64 // the last speed of each server
	failed  error              // of the disk
	whole   bool               // the servers do not send parts of this file
	allowed int                // connections that may load right now
	conns   int
	from    int64 // what was there at the start
	fails   int   // errors since the last data
	ticks   int   // seconds without any data
	dead    error // nothing comes any more
}

// conn is one of the connections.
type conn struct {
	p       *piece
	busy    bool
	address string // the server it uses; empty to ask for one
	host    string
	cut     context.CancelFunc
	since   time.Time // the start of the request
	fresh   time.Time // the last data
	first   bool      // the server has not sent anything yet
	bytes   int64
	seen    []int64 // bytes, second by second
	rate    float64 // the last speed that was measured, in bytes per second
	patient time.Duration
}

func (n *conn) speed() float64 {
	if len(n.seen) < 3 {
		return n.rate
	}
	return float64(n.seen[len(n.seen)-1]-n.seen[0]) / float64(len(n.seen)-1)
}

var (
	// errWhole says that the server does not send parts of this file.
	errWhole = errors.New("the server only sends whole files")
	errSlow  = errors.New("another server may be faster")
	errHung  = fmt.Errorf("%w. It accepts the connection, but sends nothing", ErrFiles)
)

// many downloads the rest of a file over several connections at the same time. If the servers do not
// allow that, the start of the file that has no holes is left at path, for one connection.
func (c *Client) many(ctx context.Context, f File, path string, conns int, progress func(got, total int64)) error {
	parts := path + "s"
	todo := readHoles(f, path)
	if todo == nil {
		from := length(path)
		if f.Size-from < 2*min(c.Piece, smallPiece) {
			return nil
		}
		os.Remove(parts)
		os.Remove(holesFile(path))
		if err := os.Rename(path, parts); err != nil && !os.IsNotExist(err) {
			return nil
		}
		todo = []piece{{At: from, End: f.Size}}
	}
	// A busy server lets every request wait for seconds, so a few big ones are better than many small ones.
	size := min(max(f.Size/int64(conns), smallPiece), max(c.Piece, min(f.Size/64, bigPiece)))
	cut := []*piece{}
	for _, p := range todo {
		for ; p.At < p.End; p.At += size {
			cut = append(cut, &piece{At: p.At, End: min(p.At+size, p.End)})
		}
	}
	out, err := os.OpenFile(parts, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	by := *c.Files
	by.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	s := &swarm{c: c, f: f, by: &by, out: out, progress: progress, stop: stop, todo: cut, conns: conns, allowed: min(conns, gentle), moved: time.Now(), servers: map[string]float64{}}
	s.from = f.Size - remaining(todo)
	s.got = s.from

	var all sync.WaitGroup
	var last error
	run := func() {
		if err := s.work(ctx); err != nil {
			s.mu.Lock()
			last = err
			s.mu.Unlock()
		}
	}
	// The first connection finds the address that hands out the servers. The others start there.
	s.opened = sync.OnceFunc(func() {
		for range conns - 1 {
			all.Go(run)
		}
	})
	watched := make(chan struct{})
	go func() { s.watch(ctx, path); close(watched) }()
	all.Go(run)
	all.Wait()
	stop()
	<-watched

	err = s.failed
	left := s.missing()
	switch {
	case err != nil:
		s.save(path)
		return errors.Join(err, out.Close())
	case len(left) > 0 && !s.whole:
		s.save(path)
		out.Close()
		return cmp.Or(s.dead, last, ErrFiles)
	}
	if len(left) > 0 {
		err = out.Truncate(left[0].At)
	} else {
		err = out.Truncate(f.Size)
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if err := os.Rename(parts, path); err != nil {
		return err
	}
	os.Remove(holesFile(path))
	return nil
}

// missing lists what has not arrived, in order.
func (s *swarm) missing() []piece {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := append([]*piece{}, s.todo...)
	for _, n := range s.live {
		if n.busy && n.p.At < n.p.End && !slices.Contains(all, n.p) {
			all = insert(all, n.p)
		}
	}
	out := []piece{}
	for _, p := range all {
		out = append(out, *p)
	}
	// Neighbours become one.
	k := 0
	for _, p := range out {
		if k > 0 && out[k-1].End == p.At {
			out[k-1].End = p.End
			continue
		}
		out[k] = p
		k++
	}
	return out[:k]
}

func insert(list []*piece, p *piece) []*piece {
	i := 0
	for i < len(list) && list[i].At < p.At {
		i++
	}
	return append(list[:i:i], append([]*piece{p}, list[i:]...)...)
}

// save writes down what is missing. The data goes to the disk first, so the list never promises too much.
func (s *swarm) save(path string) {
	h := holes{Size: s.f.Size, MD5: s.f.MD5, Todo: s.missing()}
	if s.out.Sync() != nil {
		return
	}
	b, err := json.Marshal(h)
	tmp := holesFile(path) + ".tmp"
	if err == nil && os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, holesFile(path))
	}
}

// next gives a connection something to load. Without a waiting piece it takes half of the biggest one
// that another connection is busy with, and at the end it races for the last pieces. It returns false
// when there is nothing left to do.
func (s *swarm) next(ctx context.Context, n *conn) bool {
	for {
		s.mu.Lock()
		if ctx.Err() != nil || s.whole || s.failed != nil || s.dead != nil {
			s.mu.Unlock()
			return false
		}
		busy := 0
		for _, o := range s.live {
			if o.busy {
				busy++
			}
		}
		if busy == 0 && len(s.todo) == 0 {
			s.mu.Unlock()
			return false
		}
		if busy < s.allowed {
			if n.p = s.pick(n); n.p != nil {
				n.busy, n.p.joined = true, time.Now()
				s.mu.Unlock()
				return true
			}
		}
		s.mu.Unlock()
		sleep(ctx, 100*time.Millisecond)
	}
}

func (s *swarm) pick(n *conn) *piece {
	if len(s.todo) > 0 {
		p := s.todo[0]
		s.todo = s.todo[1:]
		return p
	}
	var big *piece
	for _, o := range s.live {
		if o.busy && (big == nil || o.p.End-o.p.At > big.End-big.At) {
			big = o.p
		}
	}
	if big == nil {
		return nil
	}
	if rest := big.End - big.At; rest >= min(2*smallPiece, s.c.Piece) {
		p := &piece{At: big.End - rest/2, End: big.End}
		big.End = p.At
		return p
	}
	// The last pieces are on their way. If one takes long, another connection loads it too, and the
	// first that has it wins.
	for _, o := range s.live {
		if !o.busy || o.p.At >= o.p.End || time.Since(o.p.joined) < 1500*time.Millisecond {
			continue
		}
		many, speed := 0, 0.0
		for _, x := range s.live {
			if x.busy && x.p == o.p {
				many++
				if !x.first {
					speed = max(speed, x.speed())
				}
			}
		}
		if many < racers && float64(o.p.End-o.p.At) > 2*speed {
			return o.p
		}
	}
	return nil
}

// work is one connection. It loads pieces until none is left or it gets nothing at all.
func (s *swarm) work(ctx context.Context) error {
	n := &conn{patient: window * time.Second}
	s.mu.Lock()
	s.live = append(s.live, n)
	s.mu.Unlock()
	pause, tries := s.c.Pause, 0
	for s.next(ctx, n) {
		was, start := n.bytes, time.Now()
		err := s.load(ctx, n)
		s.mu.Lock()
		n.busy = false
		came, p := n.bytes-was, n.p
		if err == nil && came >= smallPiece/2 {
			n.rate = float64(came) / max(0.001, time.Since(n.since).Seconds()) // since the first data
			s.servers[n.host] = float64(came) / max(0.001, time.Since(start).Seconds())
		}
		alone := true // with this piece
		for _, o := range s.live {
			if o.busy && o.p == p {
				if alone = false; p.At >= p.End {
					o.cut() // it lost the race
				}
			}
		}
		if p.At < p.End && alone {
			s.todo = insert(s.todo, p)
		}
		lost := err == errSlow && p.At >= p.End
		if came > 0 {
			s.fails = 0
		} else if err != nil && err != errSlow {
			s.fails++
		}
		if s.got == s.f.Size {
			s.stop() // also for those that wait
		}
		if err == errWhole {
			s.whole = true
			s.stop()
		}
		// All of them get nothing but errors.
		if s.fails >= pieceTries*min(len(s.live), gentle) && (s.got == s.from || time.Since(s.moved) > stall) {
			s.dead = err
			s.stop()
		}
		s.mu.Unlock()
		if ctx.Err() != nil {
			return nil
		}
		if came > 0 {
			pause, tries = s.c.Pause, 0
		}
		if err == nil {
			continue
		}
		n.address, n.rate = "", 0 // maybe another server is better
		if lost {
			continue
		}
		if err == errSlow {
			sleep(ctx, 250*time.Millisecond) // a free connection may take the piece
			continue
		}
		if tries++; tries >= pieceTries {
			// The servers may allow this connection again later.
			pause = max(pause, 5*time.Second)
		}
		if sleep(ctx, pause) != nil {
			return nil
		}
		pause = min(2*pause, stall)
	}
	return nil
}

// load gets the rest of the piece that n has. The end can come closer while it runs.
func (s *swarm) load(ctx context.Context, n *conn) error {
	all := ctx
	ctx, cut := context.WithCancel(ctx)
	defer cut()
	s.mu.Lock()
	n.cut, n.since, n.fresh, n.first, n.seen = cut, time.Now(), time.Now(), true, nil
	at, end := n.p.At, n.p.End
	asked := end
	s.mu.Unlock()
	res, err := s.ask(ctx, n, at, end)
	// The one that watches cut it, and not the user.
	slow := func() bool { return ctx.Err() != nil && all.Err() == nil }
	if err != nil {
		if slow() {
			return errSlow
		}
		return err
	}
	defer res.Body.Close()
	buf := make([]byte, 128<<10)
	for {
		k, err := res.Body.Read(buf[:min(int64(len(buf)), end-at)])
		if k > 0 {
			_, e := s.out.WriteAt(buf[:k], at)
			s.mu.Lock()
			if e != nil {
				s.failed = e
				s.stop()
				s.mu.Unlock()
				return e
			}
			end = n.p.End
			at = min(at+int64(k), end)
			s.got += max(0, at-n.p.At)
			n.bytes += int64(k)
			n.p.At = max(n.p.At, at)
			if n.first { // the wait does not count as slow
				n.first, n.seen, n.since = false, nil, time.Now()
			}
			n.fresh = time.Now()
			s.moved = n.fresh
			s.progress(s.got, s.f.Size)
			s.mu.Unlock()
		}
		if at >= end {
			if end == asked {
				io.Copy(io.Discard, io.LimitReader(res.Body, 1)) // to the end, so the connection can be used again
			}
			return nil
		}
		if err != nil {
			if slow() {
				return errSlow
			}
			return ErrFiles
		}
	}
}

// ask requests a part of the file. It follows the redirects by hand to learn who hands out the servers.
func (s *swarm) ask(ctx context.Context, n *conn, at, end int64) (*http.Response, error) {
	s.mu.Lock()
	address := cmp.Or(n.address, s.door, s.f.URL)
	s.mu.Unlock()
	again := 0
	for range maxHops {
		res, err := s.c.send(ctx, s.by, address, map[string]string{"Range": fmt.Sprintf("bytes=%d-%d", at, end-1)})
		if err != nil {
			return nil, ErrFiles
		}
		if res.StatusCode >= 300 && res.StatusCode < 400 {
			to, err := res.Location()
			io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
			res.Body.Close()
			if err != nil {
				return nil, ErrBusy
			}
			if !s.c.trusted(to.String()) {
				return nil, errWhole // the plain way says what is wrong
			}
			s.mu.Lock()
			s.door = address
			second := address != s.f.URL
			poor := s.poor(to.Host)
			n.host = to.Host
			s.mu.Unlock()
			if second {
				s.opened()
			}
			if poor && again < 3 {
				again++ // ask once more, it may be another one
				continue
			}
			address = to.String()
			continue
		}
		switch {
		case res.StatusCode == http.StatusOK:
			err = errWhole
		case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
			err = ErrNoFile
		case res.StatusCode != http.StatusPartialContent || strings.HasPrefix(res.Header.Get("Content-Type"), "text/html"):
			err = ErrBusy
		case res.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", at, end-1, s.f.Size):
			err = errWhole
		}
		if err != nil {
			res.Body.Close()
			return nil, err
		}
		s.mu.Lock()
		n.address = address
		if u, e := url.Parse(address); e == nil {
			n.host = u.Host
		}
		s.mu.Unlock()
		s.opened()
		return res, nil
	}
	return nil, ErrBusy
}

// poor tells if a server was slow the last time.
func (s *swarm) poor(host string) bool {
	v, known := s.servers[host]
	best := 0.0
	for _, x := range s.servers {
		best = max(best, x)
	}
	return known && (v < best/3 || v < tooSlow)
}

// watch looks at the speed of every connection, replaces slow ones and saves what is missing.
func (s *swarm) watch(ctx context.Context, path string) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for k := 1; ; k++ {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.look(time.Now())
		if k == 2 || k%10 == 0 {
			s.note(k)
		}
		if k%saveEvery == 0 {
			s.save(path)
		}
	}
}

// note writes down what every connection gets, to find out what makes a download slow.
func (s *swarm) note(second int) {
	if s.c.Log == nil {
		return
	}
	s.mu.Lock()
	b, sum := &strings.Builder{}, 0.0
	for _, n := range s.live {
		if !n.busy {
			continue
		}
		host, _, _ := strings.Cut(n.host, ".")
		if n.first {
			fmt.Fprintf(b, " %s:waits %.0fs", host, time.Since(n.since).Seconds())
			continue
		}
		sum += n.speed()
		fmt.Fprintf(b, " %s:%.0f", host, n.speed()/1000)
	}
	line := fmt.Sprintf("%3ds %.1f of %.1f MB, %.1f MB/s, KB/s per connection:%s", second, float64(s.got)/1e6, float64(s.f.Size)/1e6, sum/1e6, b)
	s.mu.Unlock()
	s.c.Log(line)
}

func (s *swarm) look(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	recent := now.Sub(s.moved) < window*time.Second
	if s.got > s.from {
		s.allowed = s.conns
	} else if s.ticks++; s.ticks%window == 0 {
		s.allowed = min(s.allowed+1, s.conns) // one more now and then; it may get another server
	}
	if now.Sub(s.moved) >= hung {
		s.dead = errHung
		s.stop()
		return
	}
	sum, busy := 0.0, 0
	for _, n := range s.live {
		if !n.busy {
			continue
		}
		if n.first {
			continue
		}
		if n.seen = append(n.seen, n.bytes); len(n.seen) > window+1 {
			n.seen = n.seen[1:]
		}
		v := n.speed()
		if len(n.seen) > 2 && n.host != "" {
			s.servers[n.host], n.rate = v, v
		}
		sum += v
		busy++
	}
	// One at a time, the slowest first.
	var worst *conn
	for _, n := range s.live {
		if !n.busy || n.cut == nil {
			continue
		}
		age, v := now.Sub(n.since), n.speed()
		if n.first {
			// Most servers that say nothing are looking for the file. Starting over would only make
			// them begin again, so that is done when others are quicker, or after a long time.
			if age >= 3*window*time.Second && recent && n.host != "" {
				s.servers[n.host] = 0
			}
			if age >= patience || age >= 6*window*time.Second && recent {
				worst = n
			}
			continue
		}
		silent := now.Sub(n.fresh)
		dead := silent >= 4*window*time.Second || silent >= 2*window*time.Second && recent
		if !dead && age < n.patient {
			continue
		}
		others := 0.0
		if busy > 1 {
			others = (sum - v) / float64(busy-1)
		}
		if !dead && (len(n.seen) <= window || v >= tooSlow && v >= others/4) {
			continue
		}
		if worst == nil || v < worst.speed() {
			worst = n
		}
	}
	if worst != nil {
		// Someone with a slow line should not lose time by starting over again and again.
		worst.patient = min(2*worst.patient, time.Minute)
		worst.address = ""
		worst.cut()
	}
}
