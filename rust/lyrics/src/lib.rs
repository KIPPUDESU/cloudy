mod align;
mod display;
mod format;
mod keep;
mod krc;
mod krc_file;
mod lrc;
mod plain;
mod spread;
mod ttml;
mod word_lrc;
mod yrc;

use std::{panic, ptr, slice, str};

// strconv.Atoi, as used for Go's 64-bit timestamps, saturates on overflow.
fn decimal(digits: &str) -> i64 {
    digits.bytes().fold(0_i64, |n, d| {
        n.saturating_mul(10).saturating_add(i64::from(d - b'0'))
    })
}

// A timed row counts words, and each word counts its UTF-8 text bytes.
fn write_header(out: &mut Vec<u8>, start: i64, end: i64, count: usize) -> Option<()> {
    out.extend_from_slice(&start.to_le_bytes());
    out.extend_from_slice(&end.to_le_bytes());
    out.extend_from_slice(&u32::try_from(count).ok()?.to_le_bytes());
    Some(())
}

fn write_word(out: &mut Vec<u8>, start: i64, end: i64, text: &str) -> Option<()> {
    write_header(out, start, end, text.len())?;
    out.extend_from_slice(text.as_bytes());
    Some(())
}

// Each line and each word starts with two i64 times and a u32 count.
fn encode_timed(lines: &[yrc::Line<'_>], trailer_size: usize) -> Option<Vec<u8>> {
    const HEADER: usize = 8 + 8 + 4;
    let mut size = 4_usize.checked_add(trailer_size)?;
    for line in lines {
        size = size.checked_add(HEADER)?;
        size = size.checked_add(line.words.len().checked_mul(HEADER)?)?;
        for word in &line.words {
            size = size.checked_add(word.text.len())?;
        }
    }
    let mut out = Vec::new();
    out.try_reserve_exact(size).ok()?;
    out.extend_from_slice(&u32::try_from(lines.len()).ok()?.to_le_bytes());
    for line in lines {
        write_header(&mut out, line.at, line.end, line.words.len())?;
        for word in &line.words {
            write_word(&mut out, word.start, word.end, &word.text)?;
        }
    }
    Some(out)
}

fn encode_lrc(text: &str) -> Option<Vec<u8>> {
    let lines = lrc::parse(text)?;
    let count = u32::try_from(lines.len()).ok()?;
    let mut out = Vec::new();
    out.try_reserve_exact(lines.len().checked_mul(16)?.checked_add(4)?)
        .ok()?;
    out.extend_from_slice(&count.to_le_bytes());
    for line in lines {
        out.extend_from_slice(&line.at.to_le_bytes());
        out.extend_from_slice(&line.start.to_le_bytes());
        out.extend_from_slice(&line.end.to_le_bytes());
    }
    Some(out)
}

/// Parses one UTF-8 YRC document. The result starts with a u32 line count.
/// Each line contains i64 start and end times, then a u32 word count. Each
/// word contains i64 start and end times, then a u32 UTF-8 byte count and
/// its text bytes. Times are in nanoseconds; all integers are little endian.
/// The result's byte length is written to out_len. Failure returns null and
/// a length of zero.
///
/// # Safety
/// out_len must point to writable usize storage. input must be readable for
/// len bytes during this call; null is allowed when len is zero. The caller
/// must release the returned buffer with cloudy_lyrics_free_v1.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_yrc_v1(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
) -> *mut u8 {
    unsafe {
        parse_document(input, len, out_len, |text| {
            encode_timed(&yrc::parse(text), 0)
        })
    }
}

/// Parses one UTF-8 LRC document. The result starts with a u32 line count,
/// followed by records of i64 time in nanoseconds and two u32 byte offsets
/// bounding the trimmed text in the input (start inclusive, end exclusive).
/// All integers are little endian. Failure returns null and a length of zero.
///
/// # Safety
/// The pointer and ownership requirements are the same as for cloudy_lyrics_yrc_v1.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_lrc_v1(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
) -> *mut u8 {
    unsafe { parse_document(input, len, out_len, encode_lrc) }
}

/// Reads untimed UTF-8 lyrics. A little-endian u32 count is followed by
/// pairs of u32 byte offsets into the input (start inclusive, end exclusive).
/// An empty span separates stanzas. Invalid UTF-8 uses the Go fallback.
///
/// # Safety
/// The pointer and ownership requirements are the same as for cloudy_lyrics_yrc_v1.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_plain_v1(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
) -> *mut u8 {
    unsafe { parse_document(input, len, out_len, plain::encode) }
}

/// Parses enhanced LRC. Word-timed rows use the YRC record layout. A row
/// with a zero word count instead has two u32 offsets for its trimmed text
/// in the input. All integers are little endian.
///
/// # Safety
/// The pointer and ownership requirements are the same as for cloudy_lyrics_yrc_v1.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_word_lrc_v1(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
) -> *mut u8 {
    unsafe { parse_document(input, len, out_len, word_lrc::encode) }
}

/// Parses UTF-8 KRC text into timed records, including empty lyric lines.
/// The last eight bytes are two little-endian u32 offsets bounding the final
/// language tag's payload in the input (both zero when there is no tag).
///
/// # Safety
/// The pointer and ownership requirements are the same as for cloudy_lyrics_yrc_v1.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_krc_v1(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
) -> *mut u8 {
    unsafe { parse_document(input, len, out_len, krc::encode) }
}

/// Parses UTF-8 TTML. A u32 offset separates a YRC-format timed result
/// from its translations, one u32 byte length and UTF-8 string per line.
/// XML outside the supported dialect returns null for the Go parser.
///
/// # Safety
/// The pointer and ownership requirements are the same as for cloudy_lyrics_yrc_v1.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_ttml_v1(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
) -> *mut u8 {
    unsafe { parse_document(input, len, out_len, ttml::encode) }
}

/// Estimates word times for a batch of plain lyric lines. The binary input
/// and output both start with a little-endian u32 line count. Each input line
/// is an i64 start and end in nanoseconds, a u32 length, then UTF-8 text.
/// Each output line is a u32 word count followed by records of i64 start/end,
/// u32 byte offset in that line and u32 byte length. Bit 31 of the length
/// requests a trailing ASCII space, normalized from source whitespace.
///
/// # Safety
/// The pointer and ownership requirements are the same as for cloudy_lyrics_yrc_v1.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_spread_v1(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
) -> *mut u8 {
    unsafe { with_input(input, len, out_len, spread::encode) }
}

/// Unpacks the base64 krc1 container. The caller receives the uncompressed
/// bytes, which can include a BOM or non-UTF-8 text. An empty file, invalid
/// stream or output at the Go reader's limit goes through its original decoder.
///
/// # Safety
/// The pointer and ownership requirements are the same as for cloudy_lyrics_yrc_v1.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_unpack_krc_v1(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
) -> *mut u8 {
    unsafe { parse_document(input, len, out_len, krc_file::unpack) }
}

unsafe fn parse_document(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
    encode: fn(&str) -> Option<Vec<u8>>,
) -> *mut u8 {
    unsafe { with_input(input, len, out_len, |b| encode(str::from_utf8(b).ok()?)) }
}

unsafe fn with_input(
    input: *const u8,
    len: usize,
    out_len: *mut usize,
    encode: impl FnOnce(&[u8]) -> Option<Vec<u8>> + panic::UnwindSafe,
) -> *mut u8 {
    if out_len.is_null() {
        return ptr::null_mut();
    }
    unsafe { out_len.write(0) };
    if len > isize::MAX as usize || (len != 0 && input.is_null()) {
        return ptr::null_mut();
    }
    let bytes = if len == 0 {
        &[]
    } else {
        unsafe { slice::from_raw_parts(input, len) }
    };
    // A Rust panic must not unwind across the Go call.
    match panic::catch_unwind(|| encode(bytes)) {
        Ok(Some(bytes)) => {
            let bytes = bytes.into_boxed_slice();
            unsafe { out_len.write(bytes.len()) };
            Box::into_raw(bytes).cast::<u8>()
        }
        _ => ptr::null_mut(),
    }
}

/// Releases the buffer for a parsed document.
///
/// # Safety
/// ptr and len must be the pair returned by a v1 parser, passed exactly
/// once. A null pointer is ignored.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_free_v1(ptr: *mut u8, len: usize) {
    if !ptr.is_null() {
        let slice = ptr::slice_from_raw_parts_mut(ptr, len);
        drop(unsafe { Box::from_raw(slice) });
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // A Go caller can read the entire song and release it with its byte length.
    #[test]
    fn ffi_song() {
        let song = "[12,34](13,30,0)雨🎵".as_bytes();
        let mut len = 0;
        unsafe {
            let buf = cloudy_lyrics_yrc_v1(song.as_ptr(), song.len(), &mut len);
            assert!(!buf.is_null());
            let bytes = slice::from_raw_parts(buf, len).to_vec();
            cloudy_lyrics_free_v1(buf, len);
            assert_eq!(
                bytes,
                [
                    &1_u32.to_le_bytes()[..],
                    &12_000_000_i64.to_le_bytes(),
                    &46_000_000_i64.to_le_bytes(),
                    &1_u32.to_le_bytes(),
                    &13_000_000_i64.to_le_bytes(),
                    &43_000_000_i64.to_le_bytes(),
                    &7_u32.to_le_bytes(),
                    "雨🎵".as_bytes(),
                ]
                .concat()
            );
        }
    }

    // Empty input returns a zero line count; invalid UTF-8 reports failure.
    #[test]
    fn ffi_empty_and_invalid() {
        let mut len = 0;
        for parse in [
            cloudy_lyrics_yrc_v1,
            cloudy_lyrics_lrc_v1,
            cloudy_lyrics_word_lrc_v1,
        ] {
            unsafe {
                let buf = parse(ptr::null(), 0, &mut len);
                assert!(!buf.is_null());
                assert_eq!(slice::from_raw_parts(buf, len), [0_u8; 4]);
                cloudy_lyrics_free_v1(buf, len);
                assert!(parse([0xff].as_ptr(), 1, &mut len).is_null());
                assert_eq!(len, 0);
                assert!(parse(ptr::null(), 1, &mut len).is_null());
                assert_eq!(len, 0);
            }
        }
    }
}
