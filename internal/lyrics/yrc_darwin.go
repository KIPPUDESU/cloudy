package lyrics

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// One call parses a whole song. Rust owns the returned bytes until free.
type yrcLibrary struct {
	decode func(*byte, uintptr, *uintptr) *byte
	free   func(*byte, uintptr)
}

var nativeYRC atomic.Pointer[yrcLibrary]

// LoadYRCParser loads the parser from MyGo's resource directory before the
// player starts. A bundle has flat resources; a worktree has one directory
// per target. Keep the library loaded for as long as its functions are used.
func LoadYRCParser(resources string) error {
	const name = "libcloudy_lyrics.dylib"
	path := filepath.Join(resources, name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		path = filepath.Join(resources, "darwin-"+runtime.GOARCH, name)
	}
	lib, err := loadYRCLibrary(path)
	if err == nil {
		nativeYRC.Store(lib)
	}
	return err
}

func loadYRCLibrary(path string) (*yrcLibrary, error) {
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	decode, err := purego.Dlsym(h, "cloudy_lyrics_yrc_v1")
	if err != nil {
		purego.Dlclose(h)
		return nil, err
	}
	free, err := purego.Dlsym(h, "cloudy_lyrics_free_v1")
	if err != nil {
		purego.Dlclose(h)
		return nil, err
	}
	lib := new(yrcLibrary)
	purego.RegisterFunc(&lib.decode, decode)
	purego.RegisterFunc(&lib.free, free)
	return lib, nil
}

func (lib *yrcLibrary) parse(text string) ([]Line, bool) {
	var size uintptr
	buf := lib.decode(unsafe.StringData(text), uintptr(len(text)), &size)
	runtime.KeepAlive(text)
	if buf == nil {
		return nil, false
	}
	defer lib.free(buf, size)
	// One Go-owned copy backs every word, so the UI keeps no Rust pointers.
	return readYRCResult(string(unsafe.Slice(buf, size)))
}

// The v1 result starts with a little-endian line count. Line and word
// headers have the same layout: two nanosecond timestamps and a count.
// A line counts word records; a word counts the UTF-8 bytes after it.
const yrcHeaderSize = 20

type yrcResult string

func (r *yrcResult) header() (time.Duration, time.Duration, int, bool) {
	if len(*r) < yrcHeaderSize {
		return 0, 0, 0, false
	}
	b := []byte((*r)[:yrcHeaderSize])
	*r = (*r)[yrcHeaderSize:]
	start := time.Duration(binary.LittleEndian.Uint64(b))
	end := time.Duration(binary.LittleEndian.Uint64(b[8:]))
	return start, end, int(binary.LittleEndian.Uint32(b[16:])), true
}

func readYRCResult(data string) ([]Line, bool) {
	if len(data) < 4 {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint32([]byte(data[:4])))
	r := yrcResult(data[4:])
	if n == 0 {
		return nil, len(r) == 0
	}
	if n > len(r)/yrcHeaderSize {
		return nil, false
	}
	lines := make([]Line, n)
	for i := range lines {
		start, end, count, ok := r.header()
		if !ok || count == 0 || count > len(r)/yrcHeaderSize {
			return nil, false
		}
		l := Line{At: start, End: end, Timed: true, Words: make([]Word, count)}
		var text strings.Builder
		for j := range l.Words {
			start, end, size, ok := r.header()
			if !ok || size > len(r) {
				return nil, false
			}
			w := string(r[:size])
			r = r[size:]
			l.Words[j] = Word{Text: w, Start: start, End: end}
			text.WriteString(w)
		}
		l.Text = strings.TrimSpace(text.String())
		lines[i] = l
	}
	return lines, len(r) == 0
}

func parseYRC(text string) []Line {
	if lib := nativeYRC.Load(); lib != nil {
		if lines, ok := lib.parse(text); ok {
			return lines
		}
	}
	return parseYRCGo(text)
}
