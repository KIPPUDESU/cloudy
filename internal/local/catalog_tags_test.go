package local

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// A standard FLAC picture encodes its type as a 32-bit integer; keep the front cover even when the back comes first.
func TestLibraryFrontCover(t *testing.T) {
	var song Song
	for _, typ := range []uint32{4, 3, 4} {
		var pic bytes.Buffer
		for _, v := range []uint32{typ, 0, 0, 0, 0, 0, 0, 2} {
			writeBE(&pic, v)
		}
		pic.Write([]byte{byte(typ), 42})
		readFLACPicture(pic.Bytes(), &song)
	}
	if !bytes.Equal(song.Picture, []byte{3, 42}) || song.PictureMIME != "image/jpeg" {
		t.Fatalf("cover %v %q", song.Picture, song.PictureMIME)
	}
}

// A truncated ID3 chunk inside a WAV should still allow the valid INFO title to be read.
func TestLibraryDamagedTags(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("RIFF\x00\x00\x00\x00WAVE")
	chunk := func(kind string, body []byte) {
		buf.WriteString(kind)
		binary.Write(&buf, binary.LittleEndian, uint32(len(body)))
		buf.Write(body)
		if len(body)%2 != 0 {
			buf.WriteByte(0)
		}
	}
	chunk("id3 ", []byte{'I', 'D', '3', 3, 0, 0, 0, 0, 5, 0, 0})
	chunk("LIST", []byte("INFOINAM\x04\x00\x00\x00Song"))
	var song Song
	readWAV(bytes.NewReader(buf.Bytes()), int64(buf.Len()), &song)
	if song.Title != "Song" {
		t.Fatalf("title %q", song.Title)
	}
}
