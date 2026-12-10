use super::fft::{Complex, FFT_4096};

const N: usize = 4096;

/// Adds one smart-transition analysis window to the running chroma and tone.
/// A class of -1 skips the pitch measurement. Band indices range from 0 to 2.
/// Bin zero does not contribute. Returns 0 on rejection, preserving both sums.
///
/// # Safety
/// Mono and window must each hold 4096 initialized samples, classes and bands
/// 2048 entries each. Scratch must hold 4096 writable initialized pairs of
/// doubles. Chroma and energy must hold 12 and 3 initialized, writable doubles.
/// Keep the buffers alive and exclusively own the writable buffers during
/// the call. Scratch may be overwritten even on rejection.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_edge_4096_v1(
    mono: *const f32,
    window: *const f64,
    classes: *const i8,
    bands: *const i8,
    scratch: *mut Complex,
    chroma: *mut f64,
    energy: *mut f64,
) -> u32 {
    if mono.is_null()
        || !mono.is_aligned()
        || window.is_null()
        || !window.is_aligned()
        || classes.is_null()
        || bands.is_null()
        || scratch.is_null()
        || !scratch.is_aligned()
        || chroma.is_null()
        || !chroma.is_aligned()
        || energy.is_null()
        || !energy.is_aligned()
    {
        return 0;
    }
    let buffers = [
        (mono.addr(), size_of::<[f32; N]>()),
        (window.addr(), size_of::<[f64; N]>()),
        (classes.addr(), N / 2),
        (bands.addr(), N / 2),
        (scratch.addr(), size_of::<[Complex; N]>()),
        (chroma.addr(), size_of::<[f64; 12]>()),
        (energy.addr(), size_of::<[f64; 3]>()),
    ];
    // Each writable buffer must be separate from all previous ones.
    for i in 4..buffers.len() {
        let (start, bytes) = buffers[i];
        if buffers[..i].iter().any(|&(other, n)| {
            other < start.saturating_add(bytes) && start < other.saturating_add(n)
        }) {
            return 0;
        }
    }
    let mono = unsafe { &*mono.cast::<[f32; N]>() };
    let window = unsafe { &*window.cast::<[f64; N]>() };
    let bins = unsafe { &mut *scratch.cast::<[Complex; N]>() };
    if !FFT_4096.transform_with(|i| f64::from(mono[i]) * window[i], bins) {
        return 0;
    }
    let classes = unsafe { &*classes.cast::<[i8; N / 2]>() };
    let bands = unsafe { &*bands.cast::<[i8; N / 2]>() };
    // Carry each bin into the existing sum in order. A bad final bin can
    // still reject this window without partially updating either array.
    let mut tones = unsafe { energy.cast::<[f64; 3]>().read() };
    let mut pitches = unsafe { chroma.cast::<[f64; 12]>().read() };
    for k in 1..N / 2 {
        let Some(band) = tones.get_mut(bands[k] as usize) else {
            return 0;
        };
        let [re, im] = bins[k];
        let power = re * re + im * im;
        *band += power;
        if classes[k] != -1 {
            let Some(pitch) = pitches.get_mut(classes[k] as usize) else {
                return 0;
            };
            *pitch += power.sqrt();
        }
    }
    unsafe {
        energy.cast::<[f64; 3]>().write(tones);
        chroma.cast::<[f64; 12]>().write(pitches);
    }
    1
}

#[cfg(test)]
mod tests {
    use super::*;

    // Every non-DC bin hears an impulse: pitch accumulates magnitude and bands accumulate power.
    #[test]
    fn carries_windowed_energy_and_magnitude() {
        let mut mono = [0.0; N];
        mono[0] = 1.0;
        let mut window = [0.0; N];
        window[0] = 2.0 + 2_f64.powi(-25); // Narrowing to f32 would lose this term.
        let mut classes = [-1; N / 2];
        let mut bands = [0; N / 2];
        classes[0] = 5;
        classes[11] = 11;
        bands[11] = 2;
        let mut scratch = vec![[f64::NAN; 2]; N];
        let mut chroma = [1.0; 12];
        let mut energy = [2_f64.powi(57), 8.0, 3.0];
        for _ in 0..2 {
            let rc = unsafe {
                cloudy_audio_edge_4096_v1(
                    mono.as_ptr(),
                    window.as_ptr(),
                    classes.as_ptr(),
                    bands.as_ptr(),
                    scratch.as_mut_ptr(),
                    chroma.as_mut_ptr(),
                    energy.as_mut_ptr(),
                )
            };
            assert_eq!(rc, 1);
        }
        let mut expected = [1.0; 12];
        expected[11] = 1.0 + 2.0 * window[0];
        assert_eq!(chroma, expected);
        assert_eq!(energy, [2_f64.powi(57), 8.0, 3.0 + 2.0 * window[0].powi(2)]);
    }

    // A bad map entry at the very end, a bad sample, or aliased outputs preserve both accumulators.
    #[test]
    fn declines_without_updating_either_sum() {
        let mut mono = [1.0; N];
        let window = [0.25; N];
        let mut classes = [9; N / 2];
        let mut bands = [0; N / 2];
        let mut scratch = vec![[0.0; 2]; N];
        let mut chroma = [5.0; 12];
        let mut energy = [1.0; 3];
        for (sample, class, band, alias) in [
            (1.0, -2, 0, false),
            (1.0, 12, 0, false),
            (1.0, 9, 3, false),
            (f32::NAN, 9, 0, false),
            (1.0, 9, 0, true),
        ] {
            classes[N / 2 - 1] = class;
            bands[N / 2 - 1] = band;
            mono[N - 1] = sample;
            let out = if alias {
                chroma.as_mut_ptr()
            } else {
                energy.as_mut_ptr()
            };
            let rc = unsafe {
                cloudy_audio_edge_4096_v1(
                    mono.as_ptr(),
                    window.as_ptr(),
                    classes.as_ptr(),
                    bands.as_ptr(),
                    scratch.as_mut_ptr(),
                    chroma.as_mut_ptr(),
                    out,
                )
            };
            assert_eq!(rc, 0);
            assert_eq!(energy, [1.0; 3]);
            assert_eq!(chroma, [5.0; 12]);
        }
    }
}
