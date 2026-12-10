package local

import (
	"encoding/binary"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

var tagReader atomic.Uintptr

// RegisterNativeTags binds the optional parser from the library opened by the app.
func RegisterNativeTags(handle uintptr) bool {
	var fn uintptr
	if handle != 0 {
		fn, _ = purego.Dlsym(handle, "cloudy_library_tags_v1")
	}
	tagReader.Store(fn)
	return fn != 0
}

// Field numbers and descriptors are shared with rust/library/src/tags.rs.
const (
	fieldTitle = iota + 1
	fieldArtist
	fieldAlbum
	fieldAlbumArtist
	fieldTrack
	fieldDisc
	fieldTrackOverride
	fieldDiscOverride
	fieldLyrics
	fieldVorbisLyrics
	fieldUSLT
	fieldSYLT
	fieldSongID
	fieldUserText
	fieldComment
	fieldID3Comment
	fieldPicture
	fieldShortPicture
	fieldMP4JPEG
	fieldMP4PNG
)

type tagField struct{ kind, encoding, start, length, aux, auxLength uint32 }

func (f tagField) text(b []byte) string {
	switch f.encoding {
	case 1:
		return id3Text(b)
	case 2:
		return riffText(b)
	case 3:
		return utf16le(b)
	case 4:
		if len(b) >= 4 {
			return strconv.FormatUint(uint64(binary.LittleEndian.Uint32(b)), 10)
		}
	case 6:
		return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
	case 7:
		return strings.TrimSpace(string(b))
	default:
		return string(b)
	}
	return ""
}

// Rust returns offsets into the bounded tag block. Validate the entire plan
// before applying any field so the compatibility reader can start cleanly.
func tryNativeTags(mode int, data []byte, s *Song) bool {
	fn := tagReader.Load()
	if fn == 0 || len(data) == 0 {
		return false
	}
	var fields [32]tagField
	var pin runtime.Pinner
	pin.Pin(unsafe.SliceData(data))
	pin.Pin(&fields[0])
	defer pin.Unpin()
	n, _, _ := purego.SyscallN(fn, uintptr(mode), uintptr(unsafe.Pointer(unsafe.SliceData(data))), uintptr(len(data)), uintptr(unsafe.Pointer(&fields[0])), uintptr(len(fields)))
	if n > uintptr(len(fields)) {
		return false
	}
	for _, f := range fields[:n] {
		if f.kind < fieldTitle || f.kind > fieldMP4PNG || uint64(f.start)+uint64(f.length) > uint64(len(data)) || uint64(f.aux)+uint64(f.auxLength) > uint64(len(data)) {
			return false
		}
	}
	for _, f := range fields[:n] {
		b := data[int(f.start) : int(f.start)+int(f.length)]
		switch f.kind {
		case fieldTitle:
			s.Title = first(s.Title, f.text(b))
		case fieldArtist:
			s.Artist = first(s.Artist, f.text(b))
		case fieldAlbum:
			s.Album = first(s.Album, f.text(b))
		case fieldAlbumArtist:
			s.AlbumArtist = first(s.AlbumArtist, f.text(b))
		case fieldTrack:
			if s.Track == 0 {
				s.Track = number(f.text(b))
			}
		case fieldDisc:
			if s.Disc == 0 {
				s.Disc = number(f.text(b))
			}
		case fieldTrackOverride, fieldDiscOverride:
			if len(b) >= 4 {
				v := int(binary.BigEndian.Uint16(b[2:4]))
				if f.kind == fieldTrackOverride {
					s.Track = v
				} else {
					s.Disc = v
				}
			}
		case fieldLyrics:
			s.Lyrics = first(s.Lyrics, string(b))
		case fieldVorbisLyrics:
			value := string(b)
			if s.Lyrics == "" || !timed(s.Lyrics) && timed(value) {
				s.Lyrics = value
			}
		case fieldUSLT:
			if s.Lyrics == "" {
				s.Lyrics = readUSLT(b)
			}
		case fieldSYLT:
			if l := readSYLT(b); l != "" {
				s.Lyrics = l
			}
		case fieldSongID:
			s.NeteaseID, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		case fieldUserText:
			readTXXX(b, s)
		case fieldComment:
			if s.NeteaseID == 0 {
				s.NeteaseID = neteaseKeyID(string(b))
			}
		case fieldID3Comment:
			if s.NeteaseID == 0 && len(b) > 4 {
				s.NeteaseID = neteaseKeyID(id3Text(append([]byte{b[0]}, b[4:]...)))
			}
		case fieldPicture, fieldShortPicture:
			mime := string(data[int(f.aux) : int(f.aux)+int(f.auxLength)])
			if f.kind == fieldShortPicture {
				mime = "image/" + strings.ToLower(strings.TrimSpace(mime))
				if mime == "image/jpg" {
					mime = "image/jpeg"
				}
			}
			if mode == tagFLACPicture && mime == "" {
				mime = "image/jpeg"
			}
			setPicture(s, byte(f.encoding), mime, b)
		case fieldMP4JPEG, fieldMP4PNG:
			if s.Picture == nil {
				s.Picture = append([]byte(nil), b...)
				s.PictureMIME = "image/jpeg"
				if f.kind == fieldMP4PNG {
					s.PictureMIME = "image/png"
				}
			}
		}
	}
	return true
}
