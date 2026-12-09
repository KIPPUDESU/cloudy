use crate::{write_header, write_word};
use std::borrow::Cow;
use xml::{
    attribute::OwnedAttribute,
    common::XmlVersion,
    name::OwnedName,
    reader::{ParserConfig, XmlEvent},
};

fn attribute<'a>(attrs: &'a [OwnedAttribute], name: &str) -> Option<&'a str> {
    attrs
        .iter()
        .find(|a| a.name.local_name == name)
        .map(|a| a.value.as_str())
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
    fn span(&mut self, attrs: &[OwnedAttribute]) -> Option<()> {
        let role = match attribute(attrs, "role") {
            Some("x-translation") => Role::Translation,
            Some("x-roman" | "x-bg") => Role::Omitted,
            _ if self.roles.last().is_some_and(|r| *r != Role::Sung) => Role::Omitted,
            _ => Role::Sung,
        };
        if role == Role::Sung {
            if let (Some(start), Some(end)) = (attribute(attrs, "begin"), attribute(attrs, "end")) {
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

fn ascii_name(name: &OwnedName) -> bool {
    name.local_name.is_ascii() && name.prefix.as_deref().is_none_or(str::is_ascii)
}

pub(crate) fn encode(text: &str) -> Option<Vec<u8>> {
    // encoding/xml does not expand DTDs. Let it handle those itself. Both
    // decoders must see XML's normalized newlines, including inside CDATA.
    if text.contains("<!DOCTYPE") {
        return None;
    }
    let input = if text.contains('\r') {
        Cow::Owned(text.replace("\r\n", "\n").replace('\r', "\n"))
    } else {
        Cow::Borrowed(text)
    };
    let reader = ParserConfig::new()
        .ignore_comments(false)
        .coalesce_characters(false)
        .create_reader(input.as_bytes());
    let mut line: Option<Line> = None;
    let mut count = 0u32;
    let mut out = vec![0; 8];
    let mut translations = Vec::new();
    for event in reader {
        match event.ok()? {
            XmlEvent::StartDocument {
                version, encoding, ..
            } if version != XmlVersion::Version10 || !encoding.eq_ignore_ascii_case("utf-8") => {
                return None;
            }
            XmlEvent::ProcessingInstruction { name, .. } if !name.is_ascii() => return None,
            XmlEvent::StartElement {
                name,
                attributes,
                namespace,
            } => {
                // Go exposes namespace declarations as attributes and uses
                // an older XML name table. Keep its behaviour for these cases.
                if !ascii_name(&name)
                    || attributes.iter().any(|a| !ascii_name(&a.name))
                    || namespace
                        .0
                        .keys()
                        .any(|p| !p.is_ascii() || matches!(p.as_str(), "role" | "begin" | "end"))
                {
                    return None;
                }
                match name.local_name.as_str() {
                    "p" => {
                        line = Some(Line {
                            start: attribute(&attributes, "begin")
                                .map(clock)
                                .transpose()
                                .ok()?
                                .unwrap_or(0),
                            end: attribute(&attributes, "end")
                                .map(clock)
                                .transpose()
                                .ok()?
                                .unwrap_or(0),
                            ..Line::default()
                        })
                    }
                    "span" => {
                        if let Some(l) = &mut line {
                            l.span(&attributes)?;
                        }
                    }
                    _ => {}
                }
            }
            XmlEvent::EndElement { name } => match name.local_name.as_str() {
                "p" => {
                    if let Some(l) = line.take() {
                        if l.write(&mut out, &mut translations)? {
                            count = count.checked_add(1)?;
                        }
                    }
                }
                "span" => {
                    if let Some(l) = &mut line {
                        l.roles.pop();
                        l.in_word = false;
                    }
                }
                _ => {}
            },
            XmlEvent::Characters(s) | XmlEvent::CData(s) | XmlEvent::Whitespace(s) => {
                if let Some(l) = &mut line {
                    l.text(&s);
                }
            }
            _ => {}
        }
    }
    let offset = u32::try_from(out.len()).ok()?;
    out[..4].copy_from_slice(&offset.to_le_bytes());
    out[4..8].copy_from_slice(&count.to_le_bytes());
    out.extend(translations);
    Some(out)
}
