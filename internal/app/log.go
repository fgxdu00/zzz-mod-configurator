package app

import (
	"os"
	"sync"
	"time"
)

const maxLog = 1 << 20

// logger appends lines to a small file. When it is full, the older half goes.
func logger(path string) func(line string) {
	var mu sync.Mutex
	return func(line string) {
		mu.Lock()
		defer mu.Unlock()
		if b, err := os.ReadFile(path); err == nil && len(b) > maxLog {
			os.WriteFile(path, b[len(b)/2:], 0o644)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		defer f.Close()
		f.WriteString(time.Now().Format("2006-01-02 15:04:05 ") + line + "\n")
	}
}
