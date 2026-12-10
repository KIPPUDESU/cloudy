//go:build !darwin

package app

import "netease-music-mygo/internal/download"

func loadNativeLibrarySort(string) error        { return nil }
func tryNativeLibrarySort([]download.Item) bool { return false }
