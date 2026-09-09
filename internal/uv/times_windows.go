//go:build windows

package uv

import (
	"os"
	"syscall"
	"time"
)

func fileTimes(fi os.FileInfo) (accessed, born time.Time) {
	st, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return
	}
	accessed = time.Unix(0, st.LastAccessTime.Nanoseconds())
	born = time.Unix(0, st.CreationTime.Nanoseconds())
	return
}
