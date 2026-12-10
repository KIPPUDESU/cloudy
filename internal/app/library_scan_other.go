//go:build !darwin

package app

import (
	"os"

	"netease-music-mygo/internal/download"
)

func tryNativeLibraryScanPaths([]string, int, []int) bool { return false }

type libraryScanStamps struct{}

func (*libraryScanStamps) tryReuse([]download.Item, []int, []os.FileInfo, []byte) bool { return false }
