use super::spectrum::{N, band_magnitudes};

const BANDS: usize = 64;

#[repr(C)]
#[cfg_attr(test, derive(Clone, Debug, PartialEq))]
pub struct StereoLevels {
    l: [u8; BANDS],
    r: [u8; BANDS],
    rms_l: f32,
    rms_r: f32,
    peak: f32,
    corr: f32,
    low: f32,
}

// The analysis pane has its own frequency tilt and dB range.
fn level(mean: f64, band: usize) -> f64 {
    let tilted = mean * (1.0 + band as f64 / 24.0);
    let db = 20.0 * (tilted + 1e-9).log10();
    ((db + 62.0) / 70.0).clamp(0.0, 1.0)
}

fn stereo_levels(
    left: &[f32; N],
    right: &[f32; N],
    window: &[f32; N],
    edges: &[isize; BANDS + 1],
    low_bands: usize,
) -> Option<StereoLevels> {
    if !(1..=BANDS).contains(&low_bands) {
        return None;
    }
    let mut sl = 0.0;
    let mut sr = 0.0;
    let mut slr = 0.0;
    let mut peak = 0.0_f32;
    for (&a, &b) in left.iter().zip(right) {
        // Go rounds each raw sample product to f32 before adding in f64.
        sl += f64::from(a * a);
        sr += f64::from(b * b);
        slr += f64::from(a * b);
        peak = peak.max(a.abs()).max(b.abs());
    }
    if !sl.is_finite() || !sr.is_finite() || !slr.is_finite() {
        return None;
    }
    let left = band_magnitudes::<BANDS>(left, window, edges)?;
    let right = band_magnitudes::<BANDS>(right, window, edges)?;
    let mut l = [0; BANDS];
    let mut r = [0; BANDS];
    let mut low = 0.0;
    for b in 0..BANDS {
        let vl = level(left[b], b);
        let vr = level(right[b], b);
        l[b] = (vl * 255.0 + 0.5) as u8;
        r[b] = (vr * 255.0 + 0.5) as u8;
        if b < low_bands {
            low += (vl + vr) / 2.0;
        }
    }
    let den = (sl * sr).sqrt();
    Some(StereoLevels {
        l,
        r,
        rms_l: (sl / N as f64).sqrt() as f32,
        rms_r: (sr / N as f64).sqrt() as f32,
        peak,
        corr: if den > 1e-9 { (slr / den) as f32 } else { 0.0 },
        low: (low / low_bands as f64) as f32,
    })
}

/// Measures the stereo bands, unwindowed levels, phase correlation and averaged low bands.
/// Returns 1 on success, or 0 with no output written for an unsupported block.
///
/// # Safety
/// Each audio channel and window must address 1024 readable floats, edges
/// must address 65 readable machine words, and out must address one writable
/// StereoLevels. Do not access the output concurrently with this call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_stereo_1024_v1(
    left: *const f32,
    right: *const f32,
    window: *const f32,
    edges: *const isize,
    low_bands: usize,
    out: *mut StereoLevels,
) -> u32 {
    if left.is_null()
        || !left.is_aligned()
        || right.is_null()
        || !right.is_aligned()
        || window.is_null()
        || !window.is_aligned()
        || edges.is_null()
        || !edges.is_aligned()
        || out.is_null()
        || !out.is_aligned()
    {
        return 0;
    }
    let result = unsafe {
        stereo_levels(
            &*left.cast(),
            &*right.cast(),
            &*window.cast(),
            &*edges.cast(),
            low_bands,
        )
    };
    if let Some(levels) = result {
        unsafe { out.write(levels) };
        1
    } else {
        0
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // A windowed impulse has the same magnitude in every bin; phase and peak use the raw channels.
    #[test]
    fn impulse_levels_in_both_channels() {
        let mut left = [0.0; N];
        let mut right = [0.0; N];
        left[123] = 2.0;
        right[123] = -1.0;
        let window = [0.75; N];
        let edges = std::array::from_fn(|i| 511 + i as isize);
        let levels = stereo_levels(&left, &right, &window, &edges, 17).unwrap();
        assert_eq!(
            (levels.rms_l, levels.rms_r, levels.peak, levels.corr),
            (0.0625, 0.03125, 2.0, -1.0)
        );
        let mut low = 0.0;
        for b in 0..BANDS {
            let expected = |amplitude: f64| {
                let mag = amplitude * 0.75 / 256.0 * (1.0 + b as f64 / 24.0);
                ((20.0 * (mag + 1e-9).log10() + 62.0) / 70.0).clamp(0.0, 1.0)
            };
            let vl = expected(2.0);
            let vr = expected(1.0);
            assert_eq!(
                (levels.l[b], levels.r[b]),
                ((255.0 * vl).round() as u8, (255.0 * vr).round() as u8)
            );
            if b < 17 {
                low += (vl + vr) * 0.5;
            }
        }
        assert!((levels.low as f64 - low / 17.0).abs() < 1e-7);
        left[123] = 1e-6;
        right[123] = 1e-6;
        assert_eq!(
            stereo_levels(&left, &right, &window, &edges, 17)
                .unwrap()
                .corr,
            0.0
        );
    }

    // A bad second channel, an overflowing raw product or an invalid band selection leaves every field intact.
    #[test]
    fn rejected_block_preserves_levels() {
        let left = [0.0; N];
        let window = [1.0; N];
        let sentinel = StereoLevels {
            l: [210; BANDS],
            r: [80; BANDS],
            rms_l: -1.0,
            rms_r: -1.0,
            peak: -1.0,
            corr: -1.0,
            low: -1.0,
        };
        for (sample, low, last) in [
            (f32::NAN, 17, 64),
            (f32::INFINITY, 17, 64),
            (f32::MAX, 17, 64),
            (1.0, 17, 63),
            (1.0, 17, 1025),
            (1.0, 0, 64),
            (1.0, 65, 64),
        ] {
            let mut edges: [isize; BANDS + 1] = std::array::from_fn(|i| i as isize);
            edges[BANDS] = last;
            let mut right = [0.0; N];
            right[N - 1] = sample;
            let mut out = sentinel.clone();
            let rc = unsafe {
                cloudy_audio_stereo_1024_v1(
                    left.as_ptr(),
                    right.as_ptr(),
                    window.as_ptr(),
                    edges.as_ptr(),
                    low,
                    &mut out,
                )
            };
            assert_eq!(rc, 0);
            assert_eq!(out, sentinel);
        }
    }
}
