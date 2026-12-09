use crate::{write_header, write_word};
use std::borrow::Cow;
use xmlparser::{ElementEnd, Reference, StrSpan, Stream, Token, Tokenizer};

#[derive(Default)]
struct Attributes<'a> {
    begin: Option<Cow<'a, str>>,
    end: Option<Cow<'a, str>>,
    role: Option<Cow<'a, str>>,
}

// Text and attributes borrow the input unless a reference changes their bytes.
// Unknown entities and invalid numeric references use Go's lenient XML reader.
fn unescape(mut text: &str) -> Option<Cow<'_, str>> {
    if !text.contains('&') {
        return Some(Cow::Borrowed(text));
    }
    let mut decoded = String::with_capacity(text.len());
    while let Some(i) = text.find('&') {
        decoded.push_str(&text[..i]);
        let mut stream = Stream::from(&text[i..]);
        let Reference::Char(c) = stream.consume_reference().ok()? else {
            return None;
        };
        // xmlparser substitutes this character for out-of-range code points.
        // Go preserves the original reference in that case.
        if c == '\u{fffd}' {
            return None;
        }
        decoded.push(c);
        text = &text[i + stream.pos()..];
    }
    decoded.push_str(text);
    Some(Cow::Owned(decoded))
}

// Missing times are ordinary in TTML. Leave unusual Go ParseFloat forms
// (hexadecimal, infinities, out-of-range durations) to the original parser.
fn clock(value: &str) -> Result<i64, ()> {
    let value = value.trim();
    let mut seconds: f64 = 0.0;
    for field in value.strip_suffix('s').unwrap_or(value).split(':') {
        // Go can fuse the multiply and add on arm64. Integer hour/minute
        // fields have an exact product here on both Mac architectures.
        if seconds.fract() != 0.0 || seconds.abs() > (1u64 << 47) as f64 {
            return Err(());
        }
        if !field
            .bytes()
            .all(|c| c.is_ascii_digit() || matches!(c, b'.' | b'+' | b'-' | b'e' | b'E'))
        {
            return Err(());
        }
        seconds = seconds * 60.0 + field.parse::<f64>().map_err(|_| ())?;
    }
    let nanos = seconds * 1e9;
    if !(i64::MIN as f64..-(i64::MIN as f64)).contains(&nanos) {
        return Err(());
    }
    Ok(nanos as i64)
}

#[derive(PartialEq)]
enum Role {
    Sung,
    Translation,
    Omitted,
}

struct Word {
    start: i64,
    end: i64,
    text: String,
}

#[derive(Default)]
struct Line {
    start: i64,
    end: i64,
    words: Vec<Word>,
    roles: Vec<Role>,
    in_word: bool,
    translation: String,
}

impl Line {
    fn span(&mut self, attrs: &Attributes) -> Option<()> {
        let role = match attrs.role.as_deref() {
            Some("x-translation") => Role::Translation,
            Some("x-roman" | "x-bg") => Role::Omitted,
            _ if self.roles.last().is_some_and(|r| *r != Role::Sung) => Role::Omitted,
            _ => Role::Sung,
        };
        if role == Role::Sung {
            if let (Some(start), Some(end)) = (attrs.begin.as_deref(), attrs.end.as_deref()) {
                self.words.push(Word {
                    start: clock(start).ok()?,
                    end: clock(end).ok()?,
                    text: String::new(),
                });
                self.in_word = true;
            }
        }
        self.roles.push(role);
        Some(())
    }

    fn text(&mut self, text: &str) {
        match self.roles.last() {
            Some(Role::Translation) => self.translation.push_str(text),
            Some(Role::Omitted) => {}
            _ => {
                if let Some(word) = self.words.last_mut() {
                    if self.in_word || !text.trim().is_empty() {
                        word.text.push_str(text);
                    } else if !word.text.ends_with(' ') {
                        word.text.push(' ');
                    }
                }
            }
        }
    }

    fn write(mut self, out: &mut Vec<u8>, translations: &mut Vec<u8>) -> Option<bool> {
        self.words.retain(|w| !w.text.is_empty());
        if self.words.iter().all(|w| w.text.trim().is_empty()) {
            return Some(false);
        }
        if self.start == 0 || self.words[0].start < self.start {
            self.start = self.words[0].start;
        }
        self.end = self.end.max(self.words.last()?.end);
        write_header(out, self.start, self.end, self.words.len())?;
        for w in self.words {
            write_word(out, w.start, w.end, &w.text)?;
        }
        let tr = self.translation.trim();
        translations.extend_from_slice(&u32::try_from(tr.len()).ok()?.to_le_bytes());
        translations.extend_from_slice(tr.as_bytes());
        Some(true)
    }
}

struct Song {
    line: Option<Line>,
    count: u32,
    out: Vec<u8>,
    translations: Vec<u8>,
}

impl Song {
    fn open(&mut self, name: &str, attrs: &Attributes) -> Option<()> {
        match name {
            "p" => {
                self.line = Some(Line {
                    start: attrs
                        .begin
                        .as_deref()
                        .map(clock)
                        .transpose()
                        .ok()?
                        .unwrap_or(0),
                    end: attrs
                        .end
                        .as_deref()
                        .map(clock)
                        .transpose()
                        .ok()?
                        .unwrap_or(0),
                    ..Line::default()
                });
            }
            "span" => {
                if let Some(l) = &mut self.line {
                    l.span(attrs)?;
                }
            }
            _ => {}
        }
        Some(())
    }

    fn close(&mut self, name: &str) -> Option<()> {
        match name {
            "p" => {
                if let Some(l) = self.line.take() {
                    if l.write(&mut self.out, &mut self.translations)? {
                        self.count = self.count.checked_add(1)?;
                    }
                }
            }
            "span" => {
                if let Some(l) = &mut self.line {
                    l.roles.pop();
                    l.in_word = false;
                }
            }
            _ => {}
        }
        Some(())
    }
}

// encoding/xml keeps ":span" as a literal local name. xmlparser splits it
// into an empty prefix and "span"; leave such names to the original reader.
fn name<'a>(input: &str, prefix: StrSpan<'a>, local: StrSpan<'a>) -> Option<(&'a str, &'a str)> {
    if !prefix.is_ascii()
        || !local.is_ascii()
        || (prefix.is_empty() && input.as_bytes().get(local.start().checked_sub(1)?) == Some(&b':'))
    {
        return None;
    }
    Some((prefix.as_str(), local.as_str()))
}

pub(crate) fn encode(text: &str) -> Option<Vec<u8>> {
    // Go normalizes raw newlines, even in CDATA, before expanding references.
    let input = if text.contains('\r') {
        Cow::Owned(text.replace("\r\n", "\n").replace('\r', "\n"))
    } else {
        Cow::Borrowed(text)
    };
    let mut song = Song {
        line: None,
        count: 0,
        out: vec![0; 8],
        translations: Vec::new(),
    };
    let mut open = Vec::new();
    let mut pending = None;
    let mut attrs = Attributes::default();
    for token in Tokenizer::from(input.as_ref()) {
        match token.ok()? {
            Token::Declaration {
                version, encoding, ..
            } => {
                if version.as_str() != "1.0"
                    || encoding.is_some_and(|e| !e.as_str().eq_ignore_ascii_case("utf-8"))
                {
                    return None;
                }
            }
            // Leave DTDs and custom entities to encoding/xml.
            Token::DtdStart { .. }
            | Token::EmptyDtd { .. }
            | Token::DtdEnd { .. }
            | Token::EntityDeclaration { .. } => return None,
            Token::ProcessingInstruction { target, .. } => {
                if !target.is_ascii() || target.as_str().eq_ignore_ascii_case("xml") {
                    return None;
                }
            }
            Token::ElementStart { prefix, local, .. } => {
                pending = Some(name(&input, prefix, local)?);
                attrs = Attributes::default();
            }
            Token::Attribute {
                prefix,
                local,
                value,
                ..
            } => {
                let (prefix, local) = name(&input, prefix, local)?;
                let value = unescape(value.as_str())?;
                let slot = match local {
                    "begin" => &mut attrs.begin,
                    "end" => &mut attrs.end,
                    "role" => &mut attrs.role,
                    _ => continue,
                };
                if prefix == "xmlns" {
                    return None;
                }
                // The Go decoder looks up the first attribute by local name.
                slot.get_or_insert(value);
            }
            Token::ElementEnd {
                end: ElementEnd::Close(prefix, local),
                ..
            } => {
                // The tokenizer checks syntax; verify matching names before
                // accepting the song, including any partially parsed output.
                if open.pop()? != name(&input, prefix, local)? {
                    return None;
                }
                song.close(local.as_str())?;
            }
            Token::ElementEnd { end, .. } => {
                let name = pending.take()?;
                song.open(name.1, &attrs)?;
                if end == ElementEnd::Empty {
                    song.close(name.1)?;
                } else {
                    open.push(name);
                }
            }
            Token::Text { text } => {
                let text = unescape(text.as_str())?;
                if let Some(l) = &mut song.line {
                    l.text(&text);
                }
            }
            Token::Cdata { text, .. } => {
                if let Some(l) = &mut song.line {
                    l.text(text.as_str());
                }
            }
            Token::Comment { .. } => {}
        }
    }
    if !open.is_empty() || pending.is_some() {
        return None;
    }
    let offset = u32::try_from(song.out.len()).ok()?;
    song.out[..4].copy_from_slice(&offset.to_le_bytes());
    song.out[4..8].copy_from_slice(&song.count.to_le_bytes());
    song.out.extend(song.translations);
    Some(song.out)
}

#[cfg(test)]
mod tests {
    use super::*;

    // Malformed suffixes must not publish the already decoded first lyric.
    #[test]
    fn reject_incomplete_or_mismatched_markup() {
        let lyric = "<tt><p><span begin='1' end='2'>歌</span></p>";
        for tail in [
            "",
            "<span",
            "</other>",
            "<:span/></tt>",
            "<a :begin='9'/></tt>",
        ] {
            assert!(encode(&format!("{lyric}{tail}")).is_none());
        }
    }

    // Go leaves unknown and out-of-range references intact, including in attributes.
    #[test]
    fn entities_and_cdata() {
        assert_eq!(unescape("&amp;&#13;&#x266b;").as_deref(), Some("&\r♫"));
        for reference in ["&undeclared;", "&#x110000;", "&#0;"] {
            assert!(encode(&format!("<tt title='{reference}'/>")).is_none());
        }
        let result =
            encode("<p><span begin='1' end='2'>A&amp;B<![CDATA[<词>]]></span></p>").unwrap();
        assert!(
            result
                .windows("A&B<词>".len())
                .any(|w| w == "A&B<词>".as_bytes())
        );
    }
}
