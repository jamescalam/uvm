//go:build linux

package uv

import (
	"os"
	"syscall"
	"time"
)

// fileTimes extracts the access time from a stat result. Linux's stat(2)
// carries no birth time, so callers fall back to mtime for "created".
func fileTimes(fi os.FileInfo) (accessed, born time.Time) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	accessed = time.Unix(st.Atim.Sec, st.Atim.Nsec)
	return
}
