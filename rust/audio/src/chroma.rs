use super::fft::{Complex, WindowedFft};

const N: usize = 4096;
const CLASSES: usize = 12;
static FFT: WindowedFft<N> = WindowedFft::new();

fn energies(
    mono: &[f32; N],
    window: &[f32; N],
    classes: &[i8; N / 2],
    bins: &mut [Complex; N],
) -> Option<[f64; CLASSES]> {
    if !FFT.transform(mono, window, bins) {
        return None;
    }
    let mut levels = [0.0; CLASSES];
    for (&class, &[re, im]) in classes.iter().zip(bins.iter()) {
        if class == -1 {
            continue;
        }
        let level = levels.get_mut(class as usize)?;
        // Match the player's squared magnitude, including around its silence threshold.
        let m = re.hypot(im);
        *level += m * m;
    }
    Some(levels)
}

/// Sums the unnormalized energies of the twelve pitch classes in a 4096-frame block.
/// A bin class of -1 skips it. Returns 1 for a complete result or 0 with the output untouched.
/// Scratch may be changed in either case.
///
/// # Safety
/// Mono and window must each address 4096 readable floats, classes must address
/// 2048 readable signed bytes, scratch must hold 4096 initialized writable
/// pairs of doubles (real, imaginary), and out must address 12 writable doubles.
/// Keep all buffers alive and do not access scratch or out concurrently.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_chroma_4096_v1(
    mono: *const f32,
    window: *const f32,
    classes: *const i8,
    scratch: *mut [f64; 2],
    out: *mut f64,
) -> u32 {
    if mono.is_null()
        || !mono.is_aligned()
        || window.is_null()
        || !window.is_aligned()
        || classes.is_null()
        || scratch.is_null()
        || !scratch.is_aligned()
        || out.is_null()
        || !out.is_aligned()
    {
        return 0;
    }
    // Scratch is written while the inputs are still needed, including on a
    // rejected window. Require it to be separate from all input and output.
    let start = scratch.addr();
    let end = start.saturating_add(size_of::<[Complex; N]>());
    let overlaps = |ptr: usize, bytes| ptr < end && start < ptr.saturating_add(bytes);
    if overlaps(mono.addr(), size_of::<[f32; N]>())
        || overlaps(window.addr(), size_of::<[f32; N]>())
        || overlaps(classes.addr(), N / 2)
        || overlaps(out.addr(), size_of::<[f64; CLASSES]>())
    {
        return 0;
    }
    let result = unsafe {
        energies(
            &*mono.cast(),
            &*window.cast(),
            &*classes.cast(),
            &mut *scratch.cast(),
        )
    };
    if let Some(levels) = result {
        unsafe { out.cast::<[f64; CLASSES]>().write(levels) };
        1
    } else {
        0
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // A windowed impulse contributes its squared amplitude to every selected bin, even with reused scratch.
    #[test]
    fn sums_only_classified_bins() {
        let mut mono = [0.0; N];
        let window = [0.5; N];
        let mut classes = [-1; N / 2];
        classes[7] = 0;
        classes[37] = 0;
        classes[N / 2 - 1] = 11;
        let mut scratch = vec![[f64::NAN; 2]; N];
        let mut out = [-1.0; CLASSES];
        // The adjacent amplitudes straddle the player's 1e-6 single-bin silence threshold.
        let above = 0.002_f32;
        let below = f32::from_bits(above.to_bits() - 1);
        for amplitude in [above, below, 0.0] {
            mono[0] = amplitude;
            let rc = unsafe {
                cloudy_audio_chroma_4096_v1(
                    mono.as_ptr(),
                    window.as_ptr(),
                    classes.as_ptr(),
                    scratch.as_mut_ptr(),
                    out.as_mut_ptr(),
                )
            };
            let energy = f64::from(amplitude * window[0]).powi(2);
            let mut expected = [0.0; CLASSES];
            expected[0] = 2.0 * energy;
            expected[11] = energy;
            assert_eq!(rc, 1);
            assert_eq!(out, expected);
            assert_eq!(out[11] > 1e-6, amplitude == above);
        }
    }

    // A bad final sample or bin and overlapping scratch leave the complete output intact for Go fallback.
    #[test]
    fn rejection_preserves_output() {
        let mut mono = [1.0; N];
        let window = [2.0; N];
        let mut classes = [0; N / 2];
        let mut scratch = vec![[0.0; 2]; N];
        let mut out = [37.0; CLASSES];
        for (last, class) in [(f32::NAN, 0), (f32::MAX, 0), (1.0, -2), (1.0, 12)] {
            mono[N - 1] = last;
            classes[N / 2 - 1] = class;
            let rc = unsafe {
                cloudy_audio_chroma_4096_v1(
                    mono.as_ptr(),
                    window.as_ptr(),
                    classes.as_ptr(),
                    scratch.as_mut_ptr(),
                    out.as_mut_ptr(),
                )
            };
            assert_eq!(rc, 0);
            assert_eq!(out, [37.0; CLASSES]);
        }
        classes[N / 2 - 1] = 0;
        scratch.fill([37.0; 2]);
        let ptr = scratch.as_mut_ptr();
        let rc = unsafe {
            cloudy_audio_chroma_4096_v1(
                mono.as_ptr(),
                window.as_ptr(),
                classes.as_ptr(),
                ptr,
                ptr.cast(),
            )
        };
        assert_eq!(rc, 0);
        assert_eq!(&scratch[..CLASSES / 2], &[[37.0; 2]; CLASSES / 2]);
    }
}
