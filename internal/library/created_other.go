//go:build !windows

package library

import (
	"io/fs"
	"time"
)

func created(st fs.FileInfo) time.Time { return st.ModTime() }
