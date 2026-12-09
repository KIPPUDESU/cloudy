use super::*;

fn convert(raw: &[u8], out: &mut [f32], channels: u32, bits: u32, flags: u32) -> u32 {
    unsafe {
        cloudy_audio_pcm_v1(
            raw.as_ptr(),
            raw.len(),
            out.as_mut_ptr(),
            out.len(),
            channels,
            bits,
            flags,
        )
    }
}

// WAV and AIFF use different midpoints for 8-bit samples; both duplicate mono into stereo.
#[test]
fn mono_signed_and_unsigned() {
    let mut out = [0.0; 6];
    assert_eq!(convert(&[0, 128, 255], &mut out, 1, 8, 0), 1);
    assert_eq!(out, [-1.0, -1.0, 0.0, 0.0, 127.0 / 128.0, 127.0 / 128.0]);
    assert_eq!(
        convert(&[0, 128, 255], &mut out, 1, 8, BIG_ENDIAN | SIGNED_8),
        1
    );
    assert_eq!(out, [0.0, 0.0, -1.0, -1.0, -1.0 / 128.0, -1.0 / 128.0]);
}

// Both byte orders sign-extend packed 24-bit PCM and skip additional channels in each frame.
#[test]
fn packed_multichannel() {
    let be = [
        [0x80, 0, 0],
        [0, 0, 1],
        [1, 1, 1],
        [0xff; 3],
        [0x7f, 0xff, 0xff],
        [2, 2, 2],
    ];
    for flags in [SIGNED_8, SIGNED_8 | BIG_ENDIAN] {
        let mut data = be;
        if flags & BIG_ENDIAN == 0 {
            for value in &mut data {
                value.reverse();
            }
        }
        let mut out = [0.0; 4];
        assert_eq!(convert(data.as_flattened(), &mut out, 3, 24, flags), 1);
        let lsb = 1.0 / 8388608.0;
        assert_eq!(out, [-1.0, lsb, -lsb, 1.0 - lsb]);
    }
}

// Loading binary32 samples preserves all bits, including signed silence and NaN payloads.
#[test]
fn float_stereo() {
    let words = [0x8000_0000_u32, 0x7fc1_2345, 0xff80_0000, 0x7f80_0000];
    for flags in [FLOAT, FLOAT | BIG_ENDIAN] {
        let raw = words.map(|word| {
            if flags & BIG_ENDIAN != 0 {
                word.to_be_bytes()
            } else {
                word.to_le_bytes()
            }
        });
        let mut out = [0.0_f32; 4];
        assert_eq!(convert(raw.as_flattened(), &mut out, 2, 32, flags), 1);
        assert_eq!(out.map(f32::to_bits), words);
    }
}

// Incomplete frames, bad formats, mismatched lengths and overlapping buffers leave output alone.
#[test]
fn invalid_requests_do_not_write() {
    let raw = [0; 16];
    let mut out = [0.75; 8];
    for (length, samples, channels, bits, flags) in [
        (15, 8, 2, 16, 0),
        (16, 7, 2, 16, 0),
        (16, 2, 2, 16, 0),
        (8, 4, 0, 16, 0),
        (8, 4, 33, 16, 0),
        (0, 0, 1, 7, 0),
        (16, 2, 2, 64, 0),
        (8, 4, 2, 16, FLOAT),
        (8, 4, 2, 16, 8),
    ] {
        assert_eq!(
            convert(&raw[..length], &mut out[..samples], channels, bits, flags),
            0
        );
        assert_eq!(out, [0.75; 8]);
    }
    let p = out.as_mut_ptr();
    assert_eq!(
        unsafe { cloudy_audio_pcm_v1(p.cast(), 4, p, 2, 2, 16, 0) },
        0
    );
    assert_eq!(out, [0.75; 8]);

    assert_eq!(
        unsafe { cloudy_audio_pcm_v1(std::ptr::null(), 0, std::ptr::null_mut(), 0, 2, 16, 0) },
        1
    );
}
