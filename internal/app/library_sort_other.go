//go:build !darwin

package app

import "netease-music-mygo/internal/download"

func loadNativeLibrary(string) error            { return nil }
func tryNativeLibrarySort([]download.Item) bool { return false }
