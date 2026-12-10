use crate::{lrc, word_lrc, yrc};
use std::{slice, str};

fn format(text: &str) -> u32 {
    // For YRC the header and a word marker must be on the same line. Most
    // plain and LRC files have no parenthesized word marker at all.
    if text.as_bytes().contains(&b'(')
        && text
            .split('\n')
            .any(|line| yrc::LINE.is_match(line.trim_start()) && yrc::WORD.is_match(line))
    {
        return 4;
    }
    if !lrc::STAMP.is_match(text) {
        return 1;
    }
    if word_lrc::WORD_STAMP.is_match(text) {
        3
    } else {
        2
    }
}

/// Identifies the source grammar: plain (1), LRC (2), enhanced LRC (3),
/// or YRC (4). Zero asks the host to read a document outside this ABI.
///
/// # Safety
/// Input must be readable for len bytes during the call, or null if empty.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_lyrics_format_v1(input: *const u8, len: usize) -> u32 {
    if len == 0 {
        return 1;
    }
    if input.is_null() || len > isize::MAX as usize || input.addr().checked_add(len).is_none() {
        return 0;
    }
    let bytes = unsafe { slice::from_raw_parts(input, len) };
    str::from_utf8(bytes).map_or(0, format)
}
