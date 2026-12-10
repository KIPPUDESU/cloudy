//! Extract tag fields from the bounded metadata blocks the host reads.
//! Descriptors borrow offsets into that block, including for album artwork.
use crate::byte_range;
use std::slice;

#[repr(u32)]
#[derive(Clone, Copy)]
enum Field {
    Title = 1,
    Artist,
    Album,
    AlbumArtist,
    Track,
    Disc,
    TrackOverride,
    DiscOverride,
    Lyrics,
    VorbisLyrics,
    Uslt,
    Sylt,
    SongId,
    UserText,
    Comment,
    Id3Comment,
    Picture,
    ShortPicture,
    Mp4Jpeg,
    Mp4Png,
}
#[repr(u32)]
#[derive(Clone, Copy)]
enum Encoding {
    Raw,
    Id3,
    Riff,
    Utf16Le,
    Dword,
    Be16,
    Fixed,
    Trim,
}

#[repr(C)]
pub struct TagField {
    kind: u32,
    encoding: u32,
    start: u32,
    len: u32,
    aux: u32,
    aux_len: u32,
}

struct Fields<'a> {
    data: &'a [u8],
    out: *mut TagField,
    capacity: usize,
    count: usize,
}

impl Fields<'_> {
    fn write(&mut self, kind: Field, format: u32, value: &[u8], aux: &[u8]) {
        if self.count < self.capacity {
            // Every nonempty value is a subslice of the caller's block.
            let offset = |s: &[u8]| {
                if s.is_empty() {
                    0
                } else {
                    (s.as_ptr().addr() - self.data.as_ptr().addr()) as u32
                }
            };
            let row = TagField {
                kind: kind as u32,
                encoding: format,
                start: offset(value),
                len: value.len() as u32,
                aux: offset(aux),
                aux_len: aux.len() as u32,
            };
            unsafe { self.out.add(self.count).write(row) };
        }
        self.count += 1;
    }
    fn text(&mut self, kind: Field, enc: Encoding, v: &[u8]) {
        self.write(kind, enc as u32, v, &[]);
    }
}

fn u16le(b: &[u8]) -> usize {
    u16::from_le_bytes(b[..2].try_into().unwrap()) as usize
}
fn u32le(b: &[u8]) -> usize {
    u32::from_le_bytes(b[..4].try_into().unwrap()) as usize
}
fn u32be(b: &[u8]) -> usize {
    u32::from_be_bytes(b[..4].try_into().unwrap()) as usize
}

fn after_description(b: &[u8], enc: u8) -> Option<&[u8]> {
    if enc == 1 || enc == 2 {
        let i = b.chunks_exact(2).position(|pair| pair == [0, 0])?;
        b.get(2 * i + 2..)
    } else {
        let i = b.iter().position(|&byte| byte == 0)?;
        b.get(i + 1..)
    }
}

fn id3_picture(out: &mut Fields, b: &[u8], short: bool) -> Option<()> {
    let enc = *b.first()?;
    let (mime, rest) = if short {
        (b.get(1..4)?, b.get(4..)?)
    } else {
        let end = b.get(1..)?.iter().position(|&byte| byte == 0)? + 1;
        (&b[1..end], b.get(end + 1..)?)
    };
    let (&typ, desc) = rest.split_first()?;
    let image = after_description(desc, enc)?;
    if !image.is_empty() {
        out.write(
            if short {
                Field::ShortPicture
            } else {
                Field::Picture
            },
            typ as u32,
            image,
            mime,
        );
    }
    Some(())
}

fn id3_frames(out: &mut Fields, version: u32) {
    use Field::*;
    let mut b = out.data;
    let head = if version == 2 { 6 } else { 10 };
    while b.len() >= head && b[0] != 0 {
        let (name, size) = if version == 2 {
            (
                &b[..3],
                ((b[3] as usize) << 16) | ((b[4] as usize) << 8) | b[5] as usize,
            )
        } else if version == 4 {
            (
                &b[..4],
                b[4..8].iter().fold(0, |n, x| n << 7 | (x & 0x7f) as usize),
            )
        } else {
            (&b[..4], u32be(&b[4..]))
        };
        if size == 0 || size > b.len() - head {
            break;
        }
        let value = &b[head..head + size];
        let field = match name {
            b"TIT2" | b"TT2" => Some(Title),
            b"TPE1" | b"TP1" => Some(Artist),
            b"TALB" | b"TAL" => Some(Album),
            b"TPE2" | b"TP2" => Some(AlbumArtist),
            b"TRCK" | b"TRK" => Some(Track),
            b"TPOS" | b"TPA" => Some(Disc),
            b"USLT" | b"ULT" => Some(Uslt),
            b"SYLT" | b"SLT" => Some(Sylt),
            b"TXXX" => Some(UserText),
            b"COMM" | b"COM" => Some(Id3Comment),
            b"APIC" | b"PIC" => {
                id3_picture(out, value, name == b"PIC");
                None
            }
            _ => None,
        };
        if let Some(field) = field {
            out.text(field, Encoding::Id3, value);
        }
        b = &b[head + size..];
    }
}

fn length_field<'a>(data: &mut &'a [u8], big: bool) -> Option<&'a [u8]> {
    let prefix = data.get(..4)?;
    let len = if big { u32be(prefix) } else { u32le(prefix) };
    let value = data.get(4..)?.get(..len)?;
    *data = &data[4 + len..];
    Some(value)
}

fn vorbis(out: &mut Fields) -> Option<()> {
    use Field::*;
    let mut b = out.data;
    length_field(&mut b, false)?;
    let count = u32le(b.get(..4)?);
    b = &b[4..];
    for _ in 0..count {
        let Some(v) = length_field(&mut b, false) else {
            break;
        };
        let Some(sep) = v.iter().position(|&c| c == b'=') else {
            continue;
        };
        let key = &v[..sep];
        let value = &v[sep + 1..];
        // The old reader uses Go Unicode uppercase on unusual non-ASCII keys.
        if !key.is_ascii() {
            return None;
        }
        let field = [
            (b"TITLE".as_slice(), Title),
            (b"ARTIST", Artist),
            (b"ALBUM", Album),
            (b"ALBUMARTIST", AlbumArtist),
            (b"ALBUM ARTIST", AlbumArtist),
            (b"TRACKNUMBER", Track),
            (b"DISCNUMBER", Disc),
            (b"NETEASE_ID", SongId),
            (b"DESCRIPTION", Comment),
            (b"COMMENT", Comment),
            (b"LYRICS", VorbisLyrics),
            (b"UNSYNCEDLYRICS", VorbisLyrics),
            (b"UNSYNCED LYRICS", VorbisLyrics),
            (b"SYNCEDLYRICS", VorbisLyrics),
        ]
        .into_iter()
        .find(|(name, _)| key.eq_ignore_ascii_case(name));
        if let Some((_, field)) = field {
            out.text(field, Encoding::Raw, value)
        }
    }
    Some(())
}

fn flac_picture(out: &mut Fields) -> Option<()> {
    let mut b = out.data;
    let typ = u32be(b.get(..4)?);
    b = &b[4..];
    let mime = length_field(&mut b, true)?;
    length_field(&mut b, true)?;
    b = b.get(16..)?;
    let data = length_field(&mut b, true)?;
    if !data.is_empty() {
        out.write(Field::Picture, typ.min(255) as u32, data, mime)
    }
    Some(())
}

fn riff(out: &mut Fields) {
    let mut b = out.data;
    while b.len() >= 8 {
        let n = u32le(&b[4..]);
        if n > b.len() - 8 {
            break;
        }
        let f = match &b[..4] {
            b"INAM" => Some(Field::Title),
            b"IART" => Some(Field::Artist),
            b"IPRD" => Some(Field::Album),
            b"ITRK" | b"IPRT" => Some(Field::Track),
            _ => None,
        };
        if let Some(f) = f {
            out.text(f, Encoding::Riff, &b[8..8 + n]);
        }
        b = &b[(8 + n + (n & 1)).min(b.len())..];
    }
}

// One AIFF text chunk, including its on-disk header and excluding alignment padding.
fn aiff_text(out: &mut Fields) -> Option<()> {
    let header = out.data.get(..8)?;
    let value = &out.data[8..];
    if value.is_empty() || value.len() >= 1024 || u32be(&header[4..]) != value.len() {
        return None;
    }
    let field = match &header[..4] {
        b"NAME" => Field::Title,
        b"AUTH" => Field::Artist,
        _ => return None,
    };
    out.text(field, Encoding::Riff, value);
    Some(())
}

fn atom<'a>(b: &mut &'a [u8]) -> Option<(&'a [u8], &'a [u8])> {
    let typ = b.get(4..8)?;
    let (head, size) = match u32be(b) {
        0 => (8, b.len()),
        1 => (
            16,
            usize::try_from(u64::from_be_bytes(b.get(8..16)?.try_into().ok()?)).ok()?,
        ),
        size => (8, size),
    };
    let body = b.get(head..size)?;
    *b = &b[size..];
    Some((typ, body))
}

fn itunes(out: &mut Fields) {
    use Field::*;
    let mut b = out.data;
    for _ in 0..4096 {
        let Some((typ, mut data)) = atom(&mut b) else {
            break;
        };
        for _ in 0..4096 {
            let Some((key, v)) = atom(&mut data) else {
                break;
            };
            if key != b"data" {
                continue;
            }
            if v.len() >= 8 {
                let kind = u32be(v) & 0xffffff;
                let field = match typ {
                    b"\xa9nam" => Some((Title, Encoding::Trim)),
                    b"\xa9ART" => Some((Artist, Encoding::Trim)),
                    b"aART" => Some((AlbumArtist, Encoding::Trim)),
                    b"\xa9alb" => Some((Album, Encoding::Trim)),
                    b"\xa9lyr" => Some((Lyrics, Encoding::Raw)),
                    b"trkn" => Some((TrackOverride, Encoding::Be16)),
                    b"disk" => Some((DiscOverride, Encoding::Be16)),
                    b"covr" => Some((if kind == 14 { Mp4Png } else { Mp4Jpeg }, Encoding::Raw)),
                    _ => None,
                };
                if let Some((field, enc)) = field {
                    out.text(field, enc, &v[8..]);
                }
            }
            break;
        }
    }
}

fn asf(out: &mut Fields, extended: bool) -> Option<()> {
    let mut b = out.data;
    if !extended {
        let lens = b.get(..10)?;
        b = &b[10..];
        for (i, field) in [Field::Title, Field::Artist].into_iter().enumerate() {
            let n = u16le(&lens[2 * i..]);
            if let Some(v) = b.get(..n) {
                out.text(field, Encoding::Utf16Le, v);
                b = &b[n..];
            }
        }
        return Some(());
    }
    let count = u16le(b.get(..2)?);
    b = &b[2..];
    for _ in 0..count {
        let n = u16le(b.get(..2)?);
        let name = b.get(2..2 + n)?;
        b = b.get(2 + n..)?;
        let kind = u16le(b.get(..2)?);
        let len = u16le(b.get(2..4)?);
        let value = b.get(4..4 + len)?;
        b = &b[4 + len..];
        let units = name
            .chunks_exact(2)
            .map(|u| u16le(u) as u16)
            .take_while(|&ch| ch != 0);
        let name = String::from_utf16_lossy(&units.collect::<Vec<_>>());
        let field = match name.trim() {
            "WM/AlbumTitle" => Field::Album,
            "WM/AlbumArtist" => Field::AlbumArtist,
            "WM/Track" | "WM/TrackNumber" => Field::Track,
            _ => continue,
        };
        match kind {
            0 => out.text(field, Encoding::Utf16Le, value),
            3 if value.len() >= 4 => out.text(field, Encoding::Dword, value),
            _ => {}
        }
    }
    Some(())
}

/// Parse one host-delimited tag block. On success return the field count;
/// a negative result requests the compatibility reader. Ignore output on failure.
///
/// # Safety
/// Nonempty input must be readable for len bytes, with capacity writable
/// descriptors in out. Keep both allocations live and disjoint during the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_library_tags_v1(
    mode: u32,
    data: *const u8,
    len: usize,
    out: *mut TagField,
    capacity: usize,
) -> isize {
    let (Some(input), Some(output)) = (
        byte_range(data, len),
        byte_range(out.cast_const(), capacity),
    ) else {
        return -1;
    };
    if len > u32::MAX as usize || (input.start < output.end && output.start < input.end) {
        return -1;
    }
    let data = if len == 0 {
        &[]
    } else {
        unsafe { slice::from_raw_parts(data, len) }
    };
    let mut f = Fields {
        data,
        out,
        capacity,
        count: 0,
    };
    match mode {
        1 if data.len() == 128 && &data[..3] == b"TAG" => {
            for (field, v) in [
                (Field::Title, &data[3..33]),
                (Field::Artist, &data[33..63]),
                (Field::Album, &data[63..93]),
            ] {
                f.text(field, Encoding::Fixed, v);
            }
        }
        2..=4 => id3_frames(&mut f, mode),
        5 => {
            if vorbis(&mut f).is_none() {
                return -1;
            }
        }
        6 => {
            flac_picture(&mut f);
        }
        7 => riff(&mut f),
        8 => itunes(&mut f),
        9 | 10 => {
            asf(&mut f, mode == 10);
        }
        11 => {
            if aiff_text(&mut f).is_none() {
                return -1;
            }
        }
        _ => return -1,
    }
    if f.count > capacity {
        -1
    } else {
        f.count as isize
    }
}

#[cfg(test)]
mod aiff_tests {
    use super::*;

    // A borrowed NAME/AUTH descriptor must exactly fit a bounded AIFF text chunk.
    #[test]
    fn accepts_only_complete_aiff_text_chunks() {
        let parse = |b: &[u8]| {
            let mut result = std::mem::MaybeUninit::<TagField>::uninit();
            let n =
                unsafe { cloudy_library_tags_v1(11, b.as_ptr(), b.len(), result.as_mut_ptr(), 1) };
            if n == 1 {
                let row = unsafe { result.assume_init() };
                Some((row.kind, row.encoding, row.start, row.len))
            } else {
                assert_eq!(n, -1);
                None
            }
        };
        let mut chunk = b"NAME\0\0\x03\xff".to_vec();
        chunk.resize(8 + 1023, 65);
        assert_eq!(
            parse(&chunk),
            Some((Field::Title as u32, Encoding::Riff as u32, 8, 1023))
        );
        assert_eq!(
            parse(b"AUTH\0\0\0\x01 "),
            Some((Field::Artist as u32, Encoding::Riff as u32, 8, 1))
        );
        for bad in [
            &chunk[..chunk.len() - 1],
            b"AUTH",
            b"IGNR\0\0\0\x01x",
            b"NAME\0\0\0\0",
            b"AUTH\0\0\0\x01xx",
        ] {
            assert!(parse(bad).is_none());
        }
        chunk[4..8].copy_from_slice(&1024u32.to_be_bytes());
        chunk.push(65);
        assert!(parse(&chunk).is_none());
    }
}
