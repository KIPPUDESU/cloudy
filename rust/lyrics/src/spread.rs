use unicode_script::{Script, UNICODE_VERSION, UnicodeScript};

const _: () = assert!(matches!(UNICODE_VERSION, (17, 0, 0)));
const SPACE: u32 = 1 << 31;

struct Word {
    offset: u32,
    length_and_space: u32,
    chars: i64,
}

// White_Space in Unicode 17.0, independent of the compiler's Unicode version.
fn is_space(c: char) -> bool {
    matches!(c,
        '\u{9}'..='\u{d}' | ' ' | '\u{85}' | '\u{a0}' | '\u{1680}' | '\u{2000}'..='\u{200a}'
        | '\u{2028}'..='\u{2029}' | '\u{202f}' | '\u{205f}' | '\u{3000}')
}

// Each CJK character is sung separately. A run of other characters retains a
// single trailing space only when whitespace ended the run.
fn split_words(text: &str, words: &mut Vec<Word>) {
    let mut start = 0;
    let mut chars = 0;
    for (i, c) in text.char_indices() {
        let space = is_space(c);
        let cjk = !c.is_ascii()
            && matches!(
                c.script(),
                Script::Han | Script::Hangul | Script::Hiragana | Script::Katakana
            );
        if !space && !cjk {
            if chars == 0 {
                start = i;
            }
            chars += 1;
            continue;
        }
        if chars != 0 {
            words.push(Word {
                offset: start as u32,
                length_and_space: (i - start) as u32 | if space { SPACE } else { 0 },
                chars,
            });
            chars = 0;
        }
        if cjk {
            words.push(Word {
                offset: i as u32,
                length_and_space: c.len_utf8() as u32,
                chars: 1,
            });
        }
    }
    if chars != 0 {
        words.push(Word {
            offset: start as u32,
            length_and_space: (text.len() - start) as u32,
            chars,
        });
    }
}

fn take<const N: usize>(input: &mut &[u8]) -> Option<[u8; N]> {
    let (value, tail) = input.split_first_chunk()?;
    *input = tail;
    Some(*value)
}

pub(crate) fn encode(mut input: &[u8]) -> Option<Vec<u8>> {
    let n = u32::from_le_bytes(take(&mut input)?);
    if n as usize > input.len() / 20 {
        return None;
    }
    let mut out = n.to_le_bytes().to_vec();
    let mut words = Vec::new();
    for _ in 0..n {
        let start = i64::from_le_bytes(take(&mut input)?);
        let end = i64::from_le_bytes(take(&mut input)?);
        let size = u32::from_le_bytes(take(&mut input)?);
        if size >= SPACE {
            return None;
        }
        let (text, tail) = input.split_at_checked(size as usize)?;
        input = tail;
        words.clear();
        split_words(std::str::from_utf8(text).ok()?, &mut words);
        out.try_reserve(4 + words.len() * 24).ok()?;
        out.extend_from_slice(&(words.len() as u32).to_le_bytes());
        let total: i64 = words.iter().map(|w| w.chars).sum();
        let span = (end.wrapping_sub(start) as f64 * 0.85) as i64;
        let mut at = start;
        for word in &words {
            let until = at.wrapping_add(span.wrapping_mul(word.chars) / total);
            out.extend_from_slice(&at.to_le_bytes());
            out.extend_from_slice(&until.to_le_bytes());
            out.extend_from_slice(&word.offset.to_le_bytes());
            out.extend_from_slice(&word.length_and_space.to_le_bytes());
            at = until;
        }
    }
    input.is_empty().then_some(out)
}

#[cfg(test)]
mod tests {
    use super::*;

    // CJK uses Script, not the block or Script_Extensions. Combining marks and
    // the common-script long vowel mark can therefore share a Latin word.
    #[test]
    fn scripts_and_spaces() {
        let text = "雨　かーA\u{301}\t　한\u{31350}。";
        let mut words = Vec::new();
        split_words(text, &mut words);
        let got: Vec<_> = words
            .iter()
            .map(|word| {
                let from = word.offset as usize;
                let len = (word.length_and_space & !SPACE) as usize;
                (
                    &text[from..from + len],
                    word.length_and_space & SPACE != 0,
                    word.chars,
                )
            })
            .collect();
        assert_eq!(
            got,
            [
                ("雨", false, 1),
                ("か", false, 1),
                ("ーA\u{301}", true, 3),
                ("한", false, 1),
                ("\u{31350}", false, 1),
                ("。", false, 1)
            ]
        );
    }

    // Unexpected bytes, invalid UTF-8 and truncated rows decline the entire batch.
    #[test]
    fn invalid_batch() {
        let mut input = 1_u32.to_le_bytes().to_vec();
        input.extend_from_slice(&[0; 16]);
        input.extend_from_slice(&1_u32.to_le_bytes());
        assert!(encode(&input).is_none());
        input.push(0xff);
        assert!(encode(&input).is_none());
        *input.last_mut().unwrap() = b'a';
        assert!(encode(&input).is_some());
        input.push(0);
        assert!(encode(&input).is_none());
    }
}
