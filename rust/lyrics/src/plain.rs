// A CR, LF, or CRLF ends a line. Delay a stanza break until the next
// nonempty line so leading and trailing whitespace leaves no empty records.
pub(crate) fn encode(text: &str) -> Option<Vec<u8>> {
    u32::try_from(text.len()).ok()?;
    let mut out = vec![0; 4];
    let mut stanza_break = false;
    for row in text.split('\n') {
        let row = row.strip_suffix('\r').unwrap_or(row);
        for raw in row.split('\r') {
            let line = raw.trim();
            if line.is_empty() {
                stanza_break = out.len() > 4;
                continue;
            }
            if stanza_break {
                out.extend_from_slice(&[0; 8]);
                stanza_break = false;
            }
            let start = line.as_ptr() as usize - text.as_ptr() as usize;
            out.extend_from_slice(&(start as u32).to_le_bytes());
            out.extend_from_slice(&((start + line.len()) as u32).to_le_bytes());
        }
    }
    let count = ((out.len() - 4) / 8) as u32;
    out[..4].copy_from_slice(&count.to_le_bytes());
    Some(out)
}

#[cfg(test)]
mod tests {
    use super::encode;

    // CRLF counts once, while a bare CR next to CRLF still separates stanzas.
    #[test]
    fn mixed_line_endings() {
        let input = "  一\r\n二\r\r\n　\n三　\r";
        let bytes = encode(input).unwrap();
        assert_eq!(bytes[..4], 4_u32.to_le_bytes());
        let lines: Vec<_> = bytes[4..]
            .chunks_exact(8)
            .map(|span| {
                let start = u32::from_le_bytes(span[..4].try_into().unwrap()) as usize;
                let end = u32::from_le_bytes(span[4..].try_into().unwrap()) as usize;
                &input[start..end]
            })
            .collect();
        assert_eq!(lines, ["一", "二", "", "三"]);
    }
}
