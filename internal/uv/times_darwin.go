//go:build darwin

package uv

import (
	"os"
	"syscall"
	"time"
)

// fileTimes extracts access and birth times from a stat result.
func fileTimes(fi os.FileInfo) (accessed, born time.Time) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	accessed = time.Unix(st.Atimespec.Sec, st.Atimespec.Nsec)
	born = time.Unix(st.Birthtimespec.Sec, st.Birthtimespec.Nsec)
	return
}
