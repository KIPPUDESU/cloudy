use std::{borrow::Cow, fmt::Write, ptr, slice, str};

use crate::byte_range;

const ONLINE: u8 = 1;
const SIDECAR: u8 = 2;
const EMBEDDED: u8 = 3;

#[repr(C)]
pub struct LyricSources {
    stem_len: usize,
    order: [u8; 3],
}

/// Plans the sources after the listener's own lyrics. Directory dots never
/// count as extensions. A Unix path is a byte string, including non-UTF-8.
///
/// # Safety
/// The path must be readable for len bytes and out writable for one plan.
/// Keep these buffers alive and disjoint for the duration of the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_library_lyric_sources_v1(
    path: *const u8,
    len: usize,
    id: i64,
    out: *mut LyricSources,
) -> u32 {
    let (Some(bytes), Some(plan)) = (byte_range(path, len), byte_range(out, 1)) else {
        return 0;
    };
    if bytes.start < plan.end && plan.start < bytes.end {
        return 0;
    }
    let path = if len == 0 {
        &[]
    } else {
        unsafe { slice::from_raw_parts(path, len) }
    };
    let stem_len = match path.iter().rposition(|&b| b == b'.' || b == b'/') {
        Some(i) if path[i] == b'.' => i,
        _ => len,
    };
    let order = match (id > 0, path.is_empty()) {
        (true, false) => [ONLINE, SIDECAR, EMBEDDED],
        (false, false) => [SIDECAR, EMBEDDED, 0],
        (true, true) => [ONLINE, 0, 0],
        (false, true) => [0; 3],
    };
    unsafe { out.write(LyricSources { stem_len, order }) };
    1
}

// Split an ID3 description or lyric piece at its encoding's nul terminator.
fn split_text(bytes: &[u8], encoding: u8) -> Option<(&[u8], &[u8])> {
    let (pos, width) = if matches!(encoding, 1 | 2) {
        (2 * bytes.chunks_exact(2).position(|s| s == [0, 0])?, 2)
    } else {
        (bytes.iter().position(|&v| v == 0)?, 1)
    };
    Some((&bytes[..pos], &bytes[pos + width..]))
}

// Preserve the tag reader's little-endian default. Only encoding 1 checks
// the BOM. An invalid raw UTF-8 field is left to the byte-preserving host.
fn text_of(bytes: &[u8], encoding: u8) -> Option<Cow<'_, str>> {
    match encoding {
        0 => {
            let end = bytes.iter().rposition(|&v| v != 0).map_or(0, |i| i + 1);
            Some(Cow::Owned(
                bytes[..end].iter().map(|&v| char::from(v)).collect(),
            ))
        }
        1 | 2 => {
            let (big, bytes) = match (encoding, bytes) {
                (1, [0xfe, 0xff, rest @ ..]) => (true, rest),
                (1, [0xff, 0xfe, rest @ ..]) => (false, rest),
                _ => (false, bytes),
            };
            let units = bytes.chunks_exact(2).map(|v| {
                if big {
                    u16::from_be_bytes([v[0], v[1]])
                } else {
                    u16::from_le_bytes([v[0], v[1]])
                }
            });
            let mut text: String = char::decode_utf16(units)
                .map(|r| r.unwrap_or(char::REPLACEMENT_CHARACTER))
                .collect();
            text.truncate(text.trim_end_matches('\0').len());
            Some(Cow::Owned(text))
        }
        _ => Some(Cow::Borrowed(
            str::from_utf8(bytes).ok()?.trim_end_matches('\0'),
        )),
    }
}

fn id3_lyrics(bytes: &[u8], synced: bool) -> Option<String> {
    let header = if synced { 6 } else { 4 };
    if bytes.len() <= header || (synced && bytes[4] != 2) {
        return Some(String::new());
    }
    let enc = bytes[0];
    let Some((_, mut rest)) = split_text(&bytes[header..], enc) else {
        return Some(String::new());
    };
    if !synced {
        return Some(text_of(rest, enc)?.trim().to_owned());
    }

    let mut pieces = Vec::new();
    let mut has_breaks = false;
    while let Some((text, tail)) = split_text(rest, enc) {
        let Some((stamp, next)) = tail.split_first_chunk::<4>() else {
            break;
        };
        let text = text_of(text, enc)?;
        has_breaks |= text.contains(['\r', '\n']);
        pieces.push((u32::from_be_bytes(*stamp), text));
        rest = next;
    }
    let mut output = String::new();
    let mut line = String::new();
    let mut at: Option<u32> = None;
    let flush = |out: &mut String, at: u32, line: &str| {
        writeln!(
            out,
            "[{:02}:{:02}.{:02}]{}",
            at / 60_000,
            at / 1000 % 60,
            at % 1000 / 10,
            line.trim()
        )
        .unwrap();
    };
    for (stamp, text) in pieces {
        if at.is_none() || !has_breaks || text.starts_with(['\r', '\n']) {
            if let Some(previous) = at {
                flush(&mut output, previous, &line);
            }
            line.clear();
            at = Some(stamp);
            line.extend(
                text.trim_start_matches(['\n', '\r'])
                    .chars()
                    .map(|c| if c == '\n' { ' ' } else { c }),
            );
        } else {
            line.extend(text.chars().map(|c| if c == '\n' { ' ' } else { c }));
        }
    }
    if let Some(at) = at {
        flush(&mut output, at, &line);
    }
    Some(output)
}

/// Decodes an ID3 USLT (0) or SYLT (1) frame. Returns the output length.
/// An undersized buffer is untouched; usize::MAX asks the host to decode.
///
/// # Safety
/// The frame must be readable for len bytes; out must hold cap writable
/// bytes. Do not modify or release the buffers while decoding.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_library_id3_lyrics_v1(
    synced: u32,
    frame: *const u8,
    len: usize,
    out: *mut u8,
    cap: usize,
) -> usize {
    let (Some(input), Some(output)) = (byte_range(frame, len), byte_range(out, cap)) else {
        return usize::MAX;
    };
    if synced > 1 || (input.start < output.end && output.start < input.end) {
        return usize::MAX;
    }
    let bytes = if len == 0 {
        &[]
    } else {
        unsafe { slice::from_raw_parts(frame, len) }
    };
    let Some(text) = id3_lyrics(bytes, synced != 0) else {
        return usize::MAX;
    };
    if !text.is_empty() && text.len() <= cap {
        unsafe { ptr::copy_nonoverlapping(text.as_ptr(), out, text.len()) };
    }
    text.len()
}

#[cfg(test)]
mod tests {
    use super::*;

    // A sidecar inherits the last component's raw stem, including dotfiles.
    #[test]
    fn matches_sources_and_preserves_path_bytes() {
        for (path, id, stem, order) in [
            (&b"dir.ext/foo"[..], 1, 11, [ONLINE, SIDECAR, EMBEDDED]),
            (&b"dir/\xff.name.mp3"[..], -6, 10, [SIDECAR, EMBEDDED, 0]),
            (&b"dir/.hidden"[..], 0, 4, [SIDECAR, EMBEDDED, 0]),
            (&b""[..], 5, 0, [ONLINE, 0, 0]),
        ] {
            let mut p = LyricSources {
                stem_len: 99,
                order: [0; 3],
            };
            assert_eq!(
                unsafe { cloudy_library_lyric_sources_v1(path.as_ptr(), path.len(), id, &mut p) },
                1
            );
            assert_eq!((p.stem_len, p.order), (stem, order));
        }
    }

    // Millisecond SYLT pieces merge only when a line break establishes grouping.
    #[test]
    fn groups_syllables_and_discards_partial_trailing_stamp() {
        let mut frame = vec![3, b'z', b'h', b'o', 2, 1, 0];
        for (t, s) in [
            (1500u32, "故事的"),
            (2000, "小黄花"),
            (65250, "\n从出生那年"),
            (66000, "就飘着"),
        ] {
            frame.extend_from_slice(s.as_bytes());
            frame.push(0);
            frame.extend_from_slice(&t.to_be_bytes());
        }
        frame.extend_from_slice(b"unfinished\0\0\0");
        assert_eq!(
            id3_lyrics(&frame, true).unwrap(),
            "[00:01.50]故事的小黄花\n[01:05.25]从出生那年就飘着\n"
        );
    }

    // Small output buffers are left intact, and invalid raw UTF-8 can fall back byte-for-byte.
    #[test]
    fn preserves_small_output_and_declines_invalid_raw_text() {
        let frame = b"\x03zho\0 twelve ";
        let mut out = [99u8; 2];
        let call = |input: &[u8], out: &mut [u8]| unsafe {
            cloudy_library_id3_lyrics_v1(
                0,
                input.as_ptr(),
                input.len(),
                out.as_mut_ptr(),
                out.len(),
            )
        };
        assert_eq!(call(frame, &mut out), 6);
        assert_eq!(out, [99, 99]);
        assert_eq!(call(b"\x03eng\0\xff", &mut out), usize::MAX);
    }
}
