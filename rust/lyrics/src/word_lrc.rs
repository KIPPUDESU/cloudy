use crate::{lrc, write_header, write_word, yrc::Word};
use regex::Regex;
use std::{borrow::Cow, ops::Range, sync::LazyLock};

pub(crate) static WORD_STAMP: LazyLock<Regex> = LazyLock::new(|| lrc::clock_pattern("<", ">"));

// Several square timestamps on one physical line share its text and word
// marks. A word before the first mark starts at the square timestamp.
enum Body<'a> {
    Plain(Range<u32>),
    Timed { words: Vec<Word<'a>>, lead: bool },
}

fn append_word<'a>(words: &mut Vec<Word<'a>>, word: Word<'a>) {
    if word.text.trim().is_empty() {
        if let Some(previous) = words.last_mut() {
            previous.text.to_mut().push(' ');
        }
    } else {
        words.push(word);
    }
}

impl<'a> Body<'a> {
    fn parse(text: &'a str, offset: usize) -> Option<Self> {
        let mut marks = WORD_STAMP.captures_iter(text).peekable();
        let Some(first) = marks.peek() else {
            let trimmed = text.trim_start();
            let start = offset + text.len() - trimmed.len();
            let len = trimmed.trim_end().len();
            return (len != 0).then(|| Self::Plain(start as u32..(start + len) as u32));
        };
        let prefix = &text[..first.get(0).unwrap().start()];
        let lead = !prefix.trim().is_empty();
        let mut pending = lead.then_some(Word {
            start: 0,
            end: 0,
            text: Cow::Borrowed(prefix),
        });
        let mut words = Vec::new();
        while let Some(mark) = marks.next() {
            let at = lrc::timestamp(&mark);
            if let Some(w) = &mut pending {
                if w.end == 0 {
                    w.end = at;
                }
            }
            let end = marks
                .peek()
                .map_or(text.len(), |m| m.get(0).unwrap().start());
            let fragment = &text[mark.get(0).unwrap().end()..end];
            if !fragment.is_empty() {
                let word = Word {
                    start: at,
                    end: 0,
                    text: Cow::Borrowed(fragment),
                };
                if let Some(previous) = pending.replace(word) {
                    append_word(&mut words, previous);
                }
            }
        }
        if let Some(last) = pending {
            append_word(&mut words, last);
        }
        (!words.is_empty()).then_some(Self::Timed { words, lead })
    }

    fn size(&self) -> Option<usize> {
        match self {
            Self::Plain(_) => Some(28),
            Self::Timed { words, .. } => words.iter().try_fold(20_usize, |n, w| {
                n.checked_add(20)?.checked_add(w.text.len())
            }),
        }
    }

    fn write(&self, out: &mut Vec<u8>, at: i64, until: i64) -> Option<()> {
        match self {
            Self::Plain(range) => {
                write_header(out, at, until, 0)?;
                out.extend_from_slice(&range.start.to_le_bytes());
                out.extend_from_slice(&range.end.to_le_bytes());
            }
            Self::Timed { words, lead } => {
                let last = words.last().unwrap();
                let last_start = if *lead && words.len() == 1 {
                    at
                } else {
                    last.start
                };
                // With no closing mark, the word ends with the line or its own start.
                let end = if last.end == 0 {
                    until.max(last_start)
                } else {
                    last.end
                };
                write_header(out, at, end, words.len())?;
                for (i, w) in words.iter().enumerate() {
                    let start = if *lead && i == 0 { at } else { w.start };
                    let stop = if i + 1 == words.len() { end } else { w.end };
                    write_word(out, start, stop, &w.text)?;
                }
            }
        }
        Some(())
    }
}

pub(crate) fn encode(text: &str) -> Option<Vec<u8>> {
    u32::try_from(text.len()).ok()?;
    let mut bodies = Vec::new();
    let mut rows = Vec::new();
    let mut size = 4_usize;
    let mut offset = 0;
    for segment in text.split_inclusive('\n') {
        let raw = segment.strip_suffix('\n').unwrap_or(segment);
        let first = rows.len();
        let mut last_stamp = 0;
        for stamp in lrc::STAMP.captures_iter(raw) {
            last_stamp = stamp.get(0).unwrap().end();
            rows.push((lrc::timestamp(&stamp), bodies.len()));
        }
        if rows.len() > first {
            if let Some(body) = Body::parse(&raw[last_stamp..], offset + last_stamp) {
                if let Body::Timed { words, lead: false } = &body {
                    for (at, _) in &mut rows[first..] {
                        *at = (*at).min(words[0].start);
                    }
                }
                size = size.checked_add(body.size()?.checked_mul(rows.len() - first)?)?;
                bodies.push(body);
            } else {
                rows.truncate(first);
            }
        }
        offset += segment.len();
    }
    rows.sort_by_key(|&(at, _)| at);
    let mut out = Vec::new();
    out.try_reserve_exact(size).ok()?;
    out.extend_from_slice(&u32::try_from(rows.len()).ok()?.to_le_bytes());
    for (i, &(at, body)) in rows.iter().enumerate() {
        let cap = at.wrapping_add(6_000_000_000);
        let until = rows.get(i + 1).map_or(cap, |&(next, _)| next.min(cap));
        bodies[body].write(&mut out, at, until)?;
    }
    Some(out)
}

#[cfg(test)]
mod tests {
    use super::*;

    // An empty mark closes the previous word; a separate space joins its predecessor.
    #[test]
    fn empty_marks_and_spaces() {
        let Some(Body::Timed { lead, words }) =
            Body::parse("前<0:01><0:02>星<0:03>　<0:04>月<0:05>", 0)
        else {
            panic!("expected word-timed lyrics");
        };
        assert!(lead);
        let got: Vec<_> = words.iter().map(|w| (w.text.as_ref(), w.end)).collect();
        assert_eq!(
            got,
            [
                ("前", 1_000_000_000),
                ("星 ", 3_000_000_000),
                ("月", 5_000_000_000)
            ]
        );
    }

    // A repeated lead starts at each line's own time; intervening empty lines do not cut it short.
    #[test]
    fn repeated_lead_and_plain_line() {
        let input = "[0:03][0:01]风<0:05>\n[0:02]<0:02>\n[0:06]　雨";
        let bytes = encode(input).unwrap();
        let mut want = 3_u32.to_le_bytes().to_vec();
        for at in [1_000_000_000, 3_000_000_000] {
            write_header(&mut want, at, 5_000_000_000, 1).unwrap();
            write_word(&mut want, at, 5_000_000_000, "风").unwrap();
        }
        write_header(&mut want, 6_000_000_000, 12_000_000_000, 0).unwrap();
        want.extend_from_slice(&(input.find('雨').unwrap() as u32).to_le_bytes());
        want.extend_from_slice(&(input.len() as u32).to_le_bytes());
        assert_eq!(bytes, want);
    }
}
