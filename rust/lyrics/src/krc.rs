use crate::{
    encode_timed,
    yrc::{LINE, Line, Word, nanos},
};
use regex::Regex;
use std::{borrow::Cow, sync::LazyLock};

static WORD: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"<([0-9]+),([0-9]+),[0-9]+>([^<]*)").unwrap());

pub(crate) fn encode(text: &str) -> Option<Vec<u8>> {
    u32::try_from(text.len()).ok()?;
    let mut lines = Vec::new();
    let mut language = 0..0;
    for raw in text.split('\n').map(str::trim) {
        if let Some((tag, _)) = raw
            .strip_prefix("[language:")
            .and_then(|s| s.split_once(']'))
        {
            let start = tag.as_ptr() as usize - text.as_ptr() as usize;
            language = start as u32..(start + tag.len()) as u32;
            continue;
        }
        let Some(header) = LINE.captures(raw) else {
            continue;
        };
        let (header, [start, length]) = header.extract();
        let start = nanos(start);
        let end = start.wrapping_add(nanos(length));
        let mut words = Vec::new();
        for token in WORD.captures_iter(&raw[header.len()..]) {
            let (_, [offset, length, body]) = token.extract();
            if !body.is_empty() {
                let at = start.wrapping_add(nanos(offset));
                words.push(Word {
                    start: at,
                    end: at.wrapping_add(nanos(length)),
                    text: Cow::Borrowed(body),
                });
            }
        }
        lines.push(Line {
            at: start,
            end,
            words,
        });
    }
    let mut bytes = encode_timed(&lines, 8)?;
    bytes.extend_from_slice(&language.start.to_le_bytes());
    bytes.extend_from_slice(&language.end.to_le_bytes());
    Some(bytes)
}
