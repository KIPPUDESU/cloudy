use crate::decimal;
use regex::{Captures, Regex};
use std::sync::LazyLock;

pub(crate) fn clock_pattern(open: &str, close: &str) -> Regex {
    Regex::new(&format!(r"{open}([0-9]+):([0-9]+)(?:[.:]([0-9]+))?{close}")).unwrap()
}

pub(crate) static STAMP: LazyLock<Regex> = LazyLock::new(|| clock_pattern(r"\[", r"\]"));

pub(crate) struct Line {
    pub at: i64,
    pub start: u32,
    pub end: u32,
}

pub(crate) fn timestamp(stamp: &Captures<'_>) -> i64 {
    const SECOND: i64 = 1_000_000_000;
    let minutes = decimal(&stamp[1]).wrapping_mul(60 * SECOND);
    let seconds = decimal(&stamp[2]).wrapping_mul(SECOND);
    // The Go parser scales the integer to nanoseconds before moving the
    // decimal point. Preserve its signed rounding for oversized inputs.
    let fraction = stamp.get(3).map_or(0, |digits| {
        let mut nanos = decimal(digits.as_str()).wrapping_mul(SECOND);
        for _ in 0..digits.len() {
            nanos /= 10;
        }
        nanos
    });
    minutes.wrapping_add(seconds).wrapping_add(fraction)
}

pub(crate) fn parse(text: &str) -> Option<Vec<Line>> {
    // Text ranges in the v1 interface are 32-bit byte offsets into this input.
    u32::try_from(text.len()).ok()?;
    let mut lines = Vec::new();
    let mut offset = 0;
    for segment in text.split_inclusive('\n') {
        let raw = segment.strip_suffix('\n').unwrap_or(segment);
        let first = lines.len();
        let mut last_stamp = 0;
        for stamp in STAMP.captures_iter(raw) {
            last_stamp = stamp.get(0).unwrap().end();
            lines.push(Line {
                at: timestamp(&stamp),
                start: 0,
                end: 0,
            });
        }
        if first < lines.len() {
            // Each timestamp shares the text after the last one on this line.
            let body = raw[last_stamp..].trim_start();
            let start = offset + raw.len() - body.len();
            let end = start + body.trim_end().len();
            for line in &mut lines[first..] {
                line.start = start as u32;
                line.end = end as u32;
            }
        }
        offset += segment.len();
    }
    lines.sort_by_key(|line| line.at);
    Some(lines)
}

#[cfg(test)]
mod tests {
    use super::*;

    // Duplicate and out-of-order timestamps share the trimmed text of their source line.
    #[test]
    fn shared_text_and_stable_ties() {
        let text = "prefix[0:5]ignored[1:02:125]　晚安🌙 \r\n[0:05]再见\n[0:06]\n[０:７]ignored";
        let lines = parse(text).unwrap();
        let values: Vec<_> = lines
            .iter()
            .map(|line| (line.at, &text[line.start as usize..line.end as usize]))
            .collect();
        assert_eq!(
            values,
            [
                (5_000_000_000, "晚安🌙"),
                (5_000_000_000, "再见"),
                (6_000_000_000, ""),
                (62_125_000_000, "晚安🌙")
            ]
        );
        assert_eq!(lines[0].start, lines[3].start);
        assert_eq!(lines[0].end, lines[3].end);
    }

    // Long clock fields keep the original parser's signed duration and fractional rounding.
    #[test]
    fn oversized_fields() {
        let text = "[999999999999999999999:0]a\n[0:0.12345678901]b\n[0:0.000000001]c";
        let times: Vec<_> = parse(text)
            .unwrap()
            .into_iter()
            .map(|line| line.at)
            .collect();
        assert_eq!(times, [-60_000_000_000, -61_010_651, 1]);
    }
}
