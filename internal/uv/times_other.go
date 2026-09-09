//go:build !darwin && !linux && !windows

package uv

import (
	"os"
	"time"
)

func fileTimes(fi os.FileInfo) (accessed, born time.Time) { return }
