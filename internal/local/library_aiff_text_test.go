package local

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// The last readable AIFF text chunk wins, even when blank, but ID3 fields always take precedence.
func TestLibraryAIFFText(t *testing.T) {
	chunk := func(kind string, data []byte) []byte {
		b := make([]byte, 8+len(data)+len(data)%2)
		copy(b, kind)
		binary.BigEndian.PutUint32(b[4:8], uint32(len(data)))
		copy(b[8:], data)
		return b
	}
	read := func(chunks ...[]byte) Song {
		body := bytes.Join(chunks, nil)
		file := append([]byte("FORM\x00\x00\x00\x00AIFC"), body...)
		binary.BigEndian.PutUint32(file[4:8], uint32(len(file)-8))
		var song Song
		readAIFF(bytes.NewReader(file), int64(len(file)), &song)
		return song
	}
	name := chunk("NAME", []byte{0xd6, 0xd0, 0xce, 0xc4, 0}) // 中文 in GBK
	artist := chunk("AUTH", []byte("Author"))
	blank := chunk("AUTH", []byte{' ', 0})
	if song := read(chunk("NAME", []byte("old")), name, chunk("NAME", bytes.Repeat([]byte{'a'}, 1024)),
		chunk("NAME", nil), artist, blank); song.Title != "中文" || song.Artist != "" {
		t.Fatalf("plain AIFF: title %q artist %q", song.Title, song.Artist)
	}
	id3 := chunk("ID3 ", mp3With(id3Frame("TIT2", []byte{3, 'x'}), id3Frame("TPE1", []byte{3, 'y'})))
	for _, song := range []Song{read(name, artist, id3), read(id3, name, artist)} {
		if song.Title != "x" || song.Artist != "y" {
			t.Fatalf("embedded ID3: title %q artist %q", song.Title, song.Artist)
		}
	}
}
