package library

import (
	"io/fs"
	"syscall"
	"time"
)

// created is when the folder appeared on this PC. Renaming it does not change that.
func created(st fs.FileInfo) time.Time {
	if d, ok := st.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.CreationTime.Nanoseconds())
	}
	return st.ModTime()
}
