package lyrics

import (
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

type nativeDecode func(*byte, uintptr, *uintptr) *byte

type lyricsLibrary struct {
	decodeYRC     nativeDecode
	decodeLRC     nativeDecode
	decodeKRC     nativeDecode
	decodeWordLRC nativeDecode
	decodeTTML    nativeDecode
	free          func(*byte, uintptr)
}

var nativeLyrics atomic.Pointer[lyricsLibrary]

// LoadNativeParser loads the library before the player starts. MyGo bundles
// have flat resources; worktrees stage the library in a target directory.
func LoadNativeParser(resources string) error {
	const name = "libcloudy_lyrics.dylib"
	path := filepath.Join(resources, name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		path = filepath.Join(resources, "darwin-"+runtime.GOARCH, name)
	}
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return err
	}
	yrc, err := purego.Dlsym(h, "cloudy_lyrics_yrc_v1")
	if err != nil {
		purego.Dlclose(h)
		return err
	}
	free, err := purego.Dlsym(h, "cloudy_lyrics_free_v1")
	if err != nil {
		purego.Dlclose(h)
		return err
	}
	lib := new(lyricsLibrary)
	purego.RegisterFunc(&lib.decodeYRC, yrc)
	purego.RegisterFunc(&lib.free, free)
	// Older libraries can still parse the formats they export.
	if lrc, err := purego.Dlsym(h, "cloudy_lyrics_lrc_v1"); err == nil {
		purego.RegisterFunc(&lib.decodeLRC, lrc)
	}
	if wordLRC, err := purego.Dlsym(h, "cloudy_lyrics_word_lrc_v1"); err == nil {
		purego.RegisterFunc(&lib.decodeWordLRC, wordLRC)
	}
	if krc, err := purego.Dlsym(h, "cloudy_lyrics_krc_v1"); err == nil {
		purego.RegisterFunc(&lib.decodeKRC, krc)
	}
	if ttml, err := purego.Dlsym(h, "cloudy_lyrics_ttml_v1"); err == nil {
		purego.RegisterFunc(&lib.decodeTTML, ttml)
	}
	// Readers can hold these function pointers for the life of the app.
	nativeLyrics.Store(lib)
	return nil
}

// Rust owns the result only for the duration of read. Each reader returns
// Go-owned lyric text, either copied or sliced directly from the input.
func (lib *lyricsLibrary) parse(text string, decode nativeDecode, read func(string, []byte) ([]Line, bool)) ([]Line, bool) {
	if decode == nil {
		return nil, false
	}
	var size uintptr
	buf := decode(unsafe.StringData(text), uintptr(len(text)), &size)
	runtime.KeepAlive(text)
	if buf == nil {
		return nil, false
	}
	defer lib.free(buf, size)
	return read(text, unsafe.Slice(buf, size))
}
