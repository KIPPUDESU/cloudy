use aes::Aes128;
use aes::cipher::{BlockEncrypt, KeyInit, generic_array::GenericArray};
use md5::{Digest, Md5};
use std::slice;

const KEY: &[u8; 16] = b"e82ckenh8dichen8";

fn span<'a>(p: *const u8, n: usize) -> Option<&'a [u8]> {
    if n > isize::MAX as usize || (n != 0 && p.is_null()) {
        return None;
    }
    Some(unsafe { slice::from_raw_parts(p, n) })
}

/// Encrypt an EAPI path and JSON body into the uppercase hexadecimal AES-ECB envelope.
/// Returns the number of output bytes, or -1 on invalid pointers/capacity.
///
/// # Safety
/// The path and JSON pointers must address their declared readable lengths, and
/// the output pointer must address `out_cap` writable bytes. The buffers must
/// remain valid and non-overlapping for the duration of the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_netease_eapi_v1(
    path: *const u8,
    path_len: usize,
    json: *const u8,
    json_len: usize,
    out: *mut u8,
    out_cap: usize,
) -> isize {
    let (Some(path), Some(json)) = (span(path, path_len), span(json, json_len)) else {
        return -1;
    };
    if out_cap > isize::MAX as usize || (out_cap != 0 && out.is_null()) {
        return -1;
    }
    let mut digest = Md5::new();
    digest.update(b"nobody");
    digest.update(path);
    digest.update(b"use");
    digest.update(json);
    digest.update(b"md5forencrypt");
    let digest = hex::encode(digest.finalize());
    let mut plain = Vec::with_capacity(path_len + json_len + 64);
    plain.extend_from_slice(path);
    plain.extend_from_slice(b"-36cd479b6b5-");
    plain.extend_from_slice(json);
    plain.extend_from_slice(b"-36cd479b6b5-");
    plain.extend_from_slice(digest.as_bytes());
    let pad = 16 - (plain.len() % 16);
    plain.resize(plain.len() + pad, pad as u8);
    let need = plain.len().saturating_mul(2);
    if need > out_cap || need > isize::MAX as usize {
        return -1;
    }
    let cipher = Aes128::new(GenericArray::from_slice(KEY));
    let dst = unsafe { slice::from_raw_parts_mut(out, need) };
    for (i, block) in plain.chunks_exact(16).enumerate() {
        let mut b = GenericArray::clone_from_slice(block);
        cipher.encrypt_block(&mut b);
        for (j, byte) in b.iter().enumerate() {
            let x = *byte;
            dst[32 * i + 2 * j] = b"0123456789ABCDEF"[(x >> 4) as usize];
            dst[32 * i + 2 * j + 1] = b"0123456789ABCDEF"[(x & 15) as usize];
        }
    }
    need as isize
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn matches_known_shape() {
        let mut out = vec![0; 1024];
        let n = unsafe {
            cloudy_netease_eapi_v1(
                b"/api/test".as_ptr(),
                9,
                b"{}".as_ptr(),
                2,
                out.as_mut_ptr(),
                out.len(),
            )
        };
        assert!(n > 0 && n % 32 == 0);
        assert!(out[..n as usize].iter().all(u8::is_ascii_hexdigit));
        assert!(out[..n as usize].iter().all(|b| !b.is_ascii_lowercase()));
    }
}
