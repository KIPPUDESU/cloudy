package lyrics

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"

	"netease-music-mygo/internal/native"
)

type nativeDecode func(*byte, uintptr, *uintptr) *byte

type lyricsLibrary struct {
	keepText      nativeKeep
	displayLines  nativeDisplay
	detectFormat  func(*byte, uintptr) uint32
	alignLines    nativeAlign
	decodeYRC     nativeDecode
	decodeLRC     nativeDecode
	decodePlain   nativeDecode
	decodeKRC     nativeDecode
	unpackKRC     nativeDecode
	decodeWordLRC nativeDecode
	decodeTTML    nativeDecode
	spreadWords   nativeDecode
	free          func(*byte, uintptr)
}

var nativeLyrics atomic.Pointer[lyricsLibrary]

// LoadNativeParser loads the library before the player starts. MyGo bundles
// have flat resources; worktrees stage the library in a target directory.
func LoadNativeParser(resources string) error {
	h, err := native.OpenLibrary(resources, "libcloudy_lyrics.dylib")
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
	// Older libraries can still provide each operation they export.
	registerOptional := func(name string, fn any) {
		if sym, err := purego.Dlsym(h, name); err == nil {
			purego.RegisterFunc(fn, sym)
		}
	}
	registerOptional("cloudy_lyrics_lrc_v1", &lib.decodeLRC)
	registerOptional("cloudy_lyrics_plain_v1", &lib.decodePlain)
	registerOptional("cloudy_lyrics_word_lrc_v1", &lib.decodeWordLRC)
	registerOptional("cloudy_lyrics_krc_v1", &lib.decodeKRC)
	registerOptional("cloudy_lyrics_unpack_krc_v1", &lib.unpackKRC)
	registerOptional("cloudy_lyrics_ttml_v1", &lib.decodeTTML)
	registerOptional("cloudy_lyrics_align_v1", &lib.alignLines)
	registerOptional("cloudy_lyrics_keep_v1", &lib.keepText)
	registerOptional("cloudy_lyrics_display_v1", &lib.displayLines)
	registerOptional("cloudy_lyrics_format_v1", &lib.detectFormat)
	registerOptional("cloudy_lyrics_spread_v1", &lib.spreadWords)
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
