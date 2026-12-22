package gamebanana

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var ErrNoFile = errors.New("this file is missing on GameBanana's server. Try another file, or ask the author")

// ErrFiles is common: the files are on other servers than the site, and those have their own breaks.
var ErrFiles = errors.New("GameBanana's file server is not answering. This is usually over in a few minutes, so try again later")

var ErrChecksum = errors.New("the download arrived damaged. Try again")

const (
	stall     = 30 * time.Second // without any data
	fileTries = 6                // about 20 seconds
)

// trusted allows only the site itself, so a changed answer cannot send the app elsewhere.
func (c *Client) trusted(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	if strings.HasPrefix(address, c.Site+"/") {
		return true
	}
	return u.Scheme == "https" && u.User == nil && (u.Host == "gamebanana.com" || strings.HasSuffix(u.Host, ".gamebanana.com"))
}

// Download saves a file to path. It goes on where it stopped if the connection breaks.
func (c *Client) Download(ctx context.Context, f File, path string, progress func(got, total int64)) error {
	if !c.trusted(f.URL) {
		return fmt.Errorf("the download address does not belong to GameBanana")
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	pause, idle := c.Pause, 0
	for {
		got, err := out.Seek(0, io.SeekEnd)
		if err != nil {
			return err
		}
		if f.Size <= 0 || got != f.Size {
			err = c.part(ctx, f, out, got, progress)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		now, _ := out.Seek(0, io.SeekEnd)
		if err == nil {
			if f.Size > 0 && now != f.Size {
				err = ErrFiles
			} else if err = check(out, f.MD5); err == nil {
				return nil
			}
			if now >= f.Size {
				if e := out.Truncate(0); e != nil {
					return e
				}
			}
		}
		if errors.Is(err, ErrNoFile) || errors.As(err, new(*os.PathError)) {
			return err
		}
		if now > got && !errors.Is(err, ErrChecksum) {
			idle, pause = 0, c.Pause
		} else if idle++; idle >= fileTries {
			return err
		}
		if sleep(ctx, pause) != nil {
			return ctx.Err()
		}
		pause *= 2
	}
}

func (c *Client) part(ctx context.Context, f File, out *os.File, got int64, progress func(got, total int64)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	watch := time.AfterFunc(stall, stop)
	defer watch.Stop()
	head := map[string]string{}
	if got > 0 {
		head["Range"] = fmt.Sprintf("bytes=%d-", got)
	}
	res, err := c.Do(ctx, f.URL, head)
	if err != nil {
		return ErrFiles
	}
	defer res.Body.Close()
	if !c.trusted(res.Request.URL.String()) {
		return fmt.Errorf("GameBanana sent the download to another site, so it was stopped: %s", res.Request.URL.Host)
	}
	switch {
	case res.StatusCode == http.StatusPartialContent && strings.HasPrefix(res.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", got)):
	case res.StatusCode == http.StatusOK:
		got = 0
		if err := out.Truncate(0); err != nil {
			return err
		}
		if _, err := out.Seek(0, io.SeekStart); err != nil {
			return err
		}
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrNoFile
	case res.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		return errors.Join(ErrBusy, out.Truncate(0))
	default:
		return ErrBusy
	}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		return ErrBusy // a page instead of the file
	}
	total := f.Size
	if total <= 0 && res.ContentLength > 0 {
		total = got + res.ContentLength
	}
	buf := make([]byte, 256<<10)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			watch.Reset(stall)
			if _, e := out.Write(buf[:n]); e != nil {
				return e
			}
			got += int64(n)
			progress(got, total)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return ErrFiles
		}
	}
}

func check(f *os.File, want string) error {
	if want == "" {
		return nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return ErrChecksum
	}
	return nil
}

// Picture downloads one picture of a mod.
func (c *Client) Picture(ctx context.Context, address string) ([]byte, error) {
	if !c.trusted(address) {
		return nil, fmt.Errorf("the picture is on another site")
	}
	ctx, stop := context.WithTimeout(ctx, stall)
	defer stop()
	res, err := c.Do(ctx, address, nil)
	if err != nil {
		return nil, ErrOffline
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, ErrBusy
	}
	return io.ReadAll(io.LimitReader(res.Body, 40<<20))
}
