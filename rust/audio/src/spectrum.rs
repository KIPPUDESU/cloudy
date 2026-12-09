use std::{f64::consts::PI, sync::OnceLock};

pub(super) const N: usize = 1024;
const BANDS: usize = 24;
type Complex = [f64; 2]; // real and imaginary components

// For a radix-2 stage of width 2*h, the h roots start at h-1 in the table.
// Each stage keeps its roots in butterfly order for contiguous reads.
fn roots() -> &'static [Complex; N - 1] {
    static ROOTS: OnceLock<[Complex; N - 1]> = OnceLock::new();
    ROOTS.get_or_init(|| {
        let mut table = [[0.0; 2]; N - 1];
        let mut h = 1;
        while h < N {
            let (sin, cos) = (-PI / h as f64).sin_cos();
            let mut w = [1.0, 0.0];
            for entry in &mut table[h - 1..2 * h - 1] {
                *entry = w;
                w = [w[0] * cos - w[1] * sin, w[0] * sin + w[1] * cos];
            }
            h *= 2;
        }
        table
    })
}

// In-place forward FFT of bit-reversed input, with no scaling.
fn fft(bins: &mut [Complex; N]) {
    let roots = roots();
    let mut h = 1;
    while h < N {
        let stage = &roots[h - 1..2 * h - 1];
        for group in bins.chunks_exact_mut(2 * h) {
            let (left, right) = group.split_at_mut(h);
            for ((a, b), &[wr, wi]) in left.iter_mut().zip(right).zip(stage) {
                let [ar, ai] = *a;
                let [br, bi] = *b;
                let re = br * wr - bi * wi;
                let im = br * wi + bi * wr;
                *a = [ar + re, ai + im];
                *b = [ar - re, ai - im];
            }
        }
        h *= 2;
    }
}

// The visualizer and stereo analysis use the same windowed FFT and mean magnitude per band.
pub(super) fn band_magnitudes<const B: usize>(
    channel: &[f32; N],
    window: &[f32; N],
    edges: &[isize],
) -> Option<[f64; B]> {
    if edges.len() != B + 1
        || edges[0] < 0
        || edges[B] > N as isize
        || edges.windows(2).any(|w| w[0] >= w[1])
    {
        return None;
    }
    let mut bins = [[0.0; 2]; N];
    for i in 0..N {
        // Window in f32 before promoting, as the player does for this display.
        let value = channel[i] * window[i];
        if !value.is_finite() {
            return None;
        }
        let reversed = i.reverse_bits() >> (usize::BITS - N.ilog2());
        bins[reversed][0] = f64::from(value);
    }
    fft(&mut bins);

    let mut means = [0.0; B];
    for (b, range) in edges.windows(2).enumerate() {
        let band = &bins[range[0] as usize..range[1] as usize];
        // The largest finite f32 input times N is well within f64's range for squaring.
        let sum: f64 = band.iter().map(|[re, im]| (re * re + im * im).sqrt()).sum();
        means[b] = sum / band.len() as f64 / (N / 4) as f64;
    }
    Some(means)
}

fn spectrum(
    mono: &[f32; N],
    window: &[f32; N],
    edges: &[isize; BANDS + 1],
) -> Option<[f32; BANDS]> {
    let means = band_magnitudes::<BANDS>(mono, window, edges)?;
    let mut bands = [0.0; BANDS];
    for (b, mean) in means.into_iter().enumerate() {
        let tilted = mean * (1.0 + b as f64 / 6.0);
        let db = 20.0 * (tilted + 1e-9).log10();
        bands[b] = ((db + 60.0) / 52.0).clamp(0.0, 1.0) as f32;
    }
    Some(bands)
}

/// Measures the player's 24 visualizer bands from a mono block and its window.
/// Returns 1 on success, or 0 without changing the output.
///
/// # Safety
/// The inputs must address 1024 mono samples, 1024 window values and 25
/// machine-word bin edges. The output must address 24 writable floats.
/// Keep the inputs readable and do not access the output concurrently.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_spectrum_1024_v1(
    mono: *const f32,
    window: *const f32,
    edges: *const isize,
    out: *mut f32,
) -> u32 {
    if mono.is_null()
        || !mono.is_aligned()
        || window.is_null()
        || !window.is_aligned()
        || edges.is_null()
        || !edges.is_aligned()
        || out.is_null()
        || !out.is_aligned()
    {
        return 0;
    }
    let levels = unsafe { spectrum(&*mono.cast(), &*window.cast(), &*edges.cast()) };
    if let Some(levels) = levels {
        unsafe { out.cast::<[f32; BANDS]>().write(levels) };
        1
    } else {
        0
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // Compare the displayed bands with a direct DFT, including bins above Nyquist at low rates.
    #[test]
    fn bands_match_direct_transform() {
        let mono: [f32; N] = std::array::from_fn(|i| {
            let t = i as f64 / N as f64;
            (0.031 * (2.0 * PI * 17.3 * t).sin() + 0.047 * (2.0 * PI * 510.5 * t).cos()) as f32
        });
        let window: [f32; N] = std::array::from_fn(|i| {
            (0.5 - 0.5 * (2.0 * PI * i as f64 / (N - 1) as f64).cos()) as f32
        });
        for first in [1, 511] {
            let edges = std::array::from_fn(|b| first + b as isize);
            let actual = spectrum(&mono, &window, &edges).unwrap();
            for (b, &k) in edges[..BANDS].iter().enumerate() {
                let (mut re, mut im) = (0.0, 0.0);
                for i in 0..N {
                    let (sin, cos) = (-2.0 * PI * k as f64 * i as f64 / N as f64).sin_cos();
                    let sample = f64::from(mono[i] * window[i]);
                    re += sample * cos;
                    im += sample * sin;
                }
                let mag = re.hypot(im) * (1.0 + b as f64 / 6.0) / 256.0;
                let expected = ((20.0 * (mag + 1e-9).log10() + 60.0) / 52.0).clamp(0.0, 1.0);
                assert!((actual[b] as f64 - expected).abs() < 1e-6, "bin {k}");
            }
        }
    }

    // A bad edge or nonfinite windowed sample leaves the original display levels available for fallback.
    #[test]
    fn failure_preserves_output() {
        let mut mono = [1.0; N];
        let window = [1.0; N];
        for (sample, bad_edge) in [
            (f32::NAN, None),
            (f32::INFINITY, None),
            (0.0, Some((24, 1025))),
            (0.0, Some((7, 6))),
            (0.0, Some((0, -1))),
        ] {
            mono[123] = sample;
            let mut edges: [isize; BANDS + 1] = std::array::from_fn(|i| i as isize);
            if let Some((i, edge)) = bad_edge {
                edges[i] = edge;
            }
            let mut levels = [0.25; BANDS];
            let rc = unsafe {
                cloudy_audio_spectrum_1024_v1(
                    mono.as_ptr(),
                    window.as_ptr(),
                    edges.as_ptr(),
                    levels.as_mut_ptr(),
                )
            };
            assert_eq!(rc, 0);
            assert_eq!(levels, [0.25; BANDS]);
        }
    }
}
