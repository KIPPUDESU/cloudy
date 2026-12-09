use regex::Regex;
use std::{borrow::Cow, sync::LazyLock};

static LINE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^\[([0-9]+),([0-9]+)\]").unwrap());
static WORD: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"\(([0-9]+),([0-9]+),[0-9]+\)([^(]*)").unwrap());

pub(crate) struct Line<'a> {
    pub at: i64,
    pub end: i64,
    pub words: Vec<Word<'a>>,
}

pub(crate) struct Word<'a> {
    pub text: Cow<'a, str>,
    pub start: i64,
    pub end: i64,
}

// Go reads an overflowing positive integer as MaxInt64, then converts
// milliseconds to a signed time.Duration in nanoseconds.
fn nanos(digits: &str) -> i64 {
    let millis = digits.bytes().fold(0_i64, |n, d| {
        n.saturating_mul(10).saturating_add(i64::from(d - b'0'))
    });
    millis.wrapping_mul(1_000_000)
}

pub(crate) fn parse(text: &str) -> Vec<Line<'_>> {
    let mut lines = Vec::new();
    for raw in text.split('\n') {
        let Some(header) = LINE.captures(raw) else {
            continue;
        };
        let (header, [at, duration]) = header.extract();
        let at = nanos(at);
        let mut words: Vec<Word<'_>> = Vec::new();
        for token in WORD.captures_iter(&raw[header.len()..]) {
            let (_, [start, duration, text]) = token.extract();
            if text.trim().is_empty() {
                if let Some(previous) = words.last_mut() {
                    previous.text.to_mut().push(' ');
                }
                continue;
            }
            let start = nanos(start);
            words.push(Word {
                text: Cow::Borrowed(text),
                start,
                end: start.wrapping_add(nanos(duration)),
            });
        }
        if words.is_empty() {
            continue;
        }
        lines.push(Line {
            at,
            end: at.wrapping_add(nanos(duration)),
            words,
        });
    }
    lines.sort_by_key(|line| line.at);
    lines
}

#[cfg(test)]
mod tests {
    use super::*;

    // A whitespace token joins the preceding word without changing its times.
    #[test]
    fn whitespace_and_absolute_word_times() {
        let lines = parse("[140,1000](150,300,0)　(450,200,0)我(650,10,0)　(660,480,0)愛你\r\n");
        let l = &lines[0];
        assert_eq!((l.at, l.end), (140_000_000, 1_140_000_000));
        assert_eq!(l.words.len(), 2);
        assert_eq!(l.words[0].text, "我 ");
        assert_eq!(
            (l.words[0].start, l.words[0].end),
            (450_000_000, 650_000_000)
        );
        assert_eq!(l.words[1].text, "愛你\r");
    }

    // Unusable lines are skipped; lines with matching times keep their order.
    #[test]
    fn stable_order_with_mixed_input() {
        let lines = parse(
            "{\"t\":0}\n[2,1](2,1,0)a\n[1,1]bad(1,1,0)先\n[2,1](?,1,0)bad(2,1,0)b\n[0,1](0,1,0) ",
        );
        let texts: Vec<_> = lines.iter().map(|l| l.words[0].text.as_ref()).collect();
        assert_eq!(texts, ["先", "a", "b"]);
    }

    // Oversized timestamps retain the signed duration used by Go.
    #[test]
    fn duration_overflow() {
        let lines = parse("[99999999999999999999999999,2](9223372036854775807,1,0)x");
        assert_eq!((lines[0].at, lines[0].end), (-1_000_000, 1_000_000));
        assert_eq!(
            (lines[0].words[0].start, lines[0].words[0].end),
            (-1_000_000, 0)
        );
    }
}
