use base64::{Engine, engine::general_purpose::STANDARD};
use miniz_oxide::inflate::decompress_to_vec_zlib_with_limit;

const KEY: [u8; 16] = [
    64, 71, 97, 119, 94, 50, 116, 71, 81, 54, 49, 45, 206, 210, 110, 105,
];
const LIMIT: usize = 4 << 20;

pub(crate) fn unpack(content: &str) -> Option<Vec<u8>> {
    // The Go reader also accepts line-wrapped base64 and reports its precise
    // syntax errors. The fast path handles the single line sent by Kugou.
    let mut raw = STANDARD.decode(content.trim()).ok()?;
    if !raw.starts_with(b"krc1") {
        return None;
    }
    let stream = &mut raw[4..];
    for (i, b) in stream.iter_mut().enumerate() {
        *b ^= KEY[i % KEY.len()];
    }
    let text = decompress_to_vec_zlib_with_limit(stream, LIMIT).ok()?;
    // At the boundary Go's LimitReader decides which bytes and errors are
    // visible. An empty successful result would have no addressable bytes.
    (!text.is_empty() && text.len() < LIMIT).then_some(text)
}
