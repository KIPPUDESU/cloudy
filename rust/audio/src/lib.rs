mod analysis;
mod chroma;
mod edge;
mod eq;
mod fft;
mod gain;
mod kweight;
mod resample;
mod spectrum;
mod stretch;
mod waveform;

use std::slice;

const FLOAT: u32 = 1;
const BIG_ENDIAN: u32 = 2;
const SIGNED_8: u32 = 4;
const I32_SCALE: f32 = 1.0 / 2147483648.0;

/// Converts whole interleaved WAV/AIFF frames to stereo, writing two samples
/// per frame. Mono is duplicated and surround uses the first two channels.
/// Flags select floating point (1), big endian (2) and signed 8-bit (4).
/// Returns 1 on success, or 0 with the destination untouched on invalid input.
///
/// # Safety
/// For nonempty buffers, `raw` must address `raw_len` readable bytes and
/// `dst` must address `samples` initialized, writable floats. The caller must
/// keep both allocations alive and exclusively own the output during the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_pcm_v1(
    raw: *const u8,
    raw_len: usize,
    dst: *mut f32,
    samples: usize,
    channels: u32,
    bits: u32,
    flags: u32,
) -> u32 {
    let float = flags & FLOAT != 0;
    if flags & !(FLOAT | BIG_ENDIAN | SIGNED_8) != 0
        || !(1..=32).contains(&channels)
        || !matches!((float, bits), (false, 8 | 16 | 24 | 32) | (true, 32 | 64))
    {
        return 0;
    }
    let channels = channels as usize;
    let frame_bytes = channels * (bits as usize / 8);
    if raw_len > isize::MAX as usize
        || samples > isize::MAX as usize / size_of::<f32>()
        || raw_len % frame_bytes != 0
        || samples % 2 != 0
        || raw_len / frame_bytes != samples / 2
    {
        return 0;
    }
    if raw_len == 0 {
        return 1;
    }
    if raw.is_null() || dst.is_null() || !dst.is_aligned() {
        return 0;
    }
    let src_start = raw.addr();
    let dst_start = dst.addr();
    if src_start < dst_start.saturating_add(samples * size_of::<f32>())
        && dst_start < src_start.saturating_add(raw_len)
    {
        return 0;
    }
    let raw = unsafe { slice::from_raw_parts(raw, raw_len) };
    let dst = unsafe { slice::from_raw_parts_mut(dst, samples) };
    if flags & BIG_ENDIAN != 0 {
        decode::<true>(raw, dst, channels, bits, flags);
    } else {
        decode::<false>(raw, dst, channels, bits, flags);
    }
    1
}

fn decode<const BIG: bool>(raw: &[u8], dst: &mut [f32], channels: usize, bits: u32, flags: u32) {
    match (flags & FLOAT != 0, bits) {
        (false, 8) => {
            let bias = if flags & SIGNED_8 == 0 { 0x80 } else { 0 };
            stereo(raw, dst, channels, |[v]| ((v ^ bias) as i8) as f32 / 128.0);
        }
        (false, 16) => stereo(raw, dst, channels, |b| {
            let v = if BIG {
                i16::from_be_bytes(b)
            } else {
                i16::from_le_bytes(b)
            };
            v as f32 / 32768.0
        }),
        (false, 24) => stereo(raw, dst, channels, |[a, b, c]| {
            // Left-align the signed value, then scale it as a 32-bit sample.
            let v = if BIG {
                i32::from_be_bytes([a, b, c, 0])
            } else {
                i32::from_le_bytes([0, a, b, c])
            };
            v as f32 * I32_SCALE
        }),
        (false, 32) => stereo(raw, dst, channels, |b| {
            let v = if BIG {
                i32::from_be_bytes(b)
            } else {
                i32::from_le_bytes(b)
            };
            v as f32 * I32_SCALE
        }),
        (true, 32) => stereo(raw, dst, channels, |b| {
            if BIG {
                f32::from_be_bytes(b)
            } else {
                f32::from_le_bytes(b)
            }
        }),
        (true, 64) => stereo(raw, dst, channels, |b| {
            let v = if BIG {
                f64::from_be_bytes(b)
            } else {
                f64::from_le_bytes(b)
            };
            v as f32
        }),
        _ => unreachable!(),
    }
}

// The common stereo case has contiguous samples, including at 24-bit widths.
fn stereo<const N: usize>(
    raw: &[u8],
    dst: &mut [f32],
    channels: usize,
    sample: impl Fn([u8; N]) -> f32,
) {
    match channels {
        1 => {
            for (bytes, pair) in raw.chunks_exact(N).zip(dst.chunks_exact_mut(2)) {
                pair.fill(sample(bytes.try_into().unwrap()));
            }
        }
        2 => {
            for (bytes, out) in raw.chunks_exact(N).zip(dst) {
                *out = sample(bytes.try_into().unwrap());
            }
        }
        _ => {
            for (frame, pair) in raw.chunks_exact(channels * N).zip(dst.chunks_exact_mut(2)) {
                pair[0] = sample(frame[..N].try_into().unwrap());
                pair[1] = sample(frame[N..2 * N].try_into().unwrap());
            }
        }
    }
}

#[cfg(test)]
mod tests;
