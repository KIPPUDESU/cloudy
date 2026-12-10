use std::slice;

const SEEK: i32 = 160;
const WINDOW: usize = 512;
const STEP: usize = 2;
const LANES: usize = 8;

// The player sums left and right in f32 and pads a missing sample with zero.
fn mono(input: &[f32], frame: i64) -> f64 {
    let Ok(i) = usize::try_from(frame * 2) else {
        return 0.0;
    };
    let left = input.get(i).copied().unwrap_or_default();
    let right = input.get(i + 1).copied().unwrap_or_default();
    f64::from(left + right)
}

fn best_offset(input: &[f32], nominal: i64, natural: i64) -> i32 {
    if nominal < -i64::from(SEEK) {
        return 0; // No candidate reaches the start of the cache.
    }
    let first = (-nominal).max(-i64::from(SEEK)) as i32;
    let count = (SEEK - first + 1) as usize;
    let reference: [f64; WINDOW / STEP] =
        std::array::from_fn(|k| mono(input, natural + (k * STEP) as i64));

    // Adjacent candidates share all but one frame of their windows. Downmix
    // that span once, padding the last group for the vectorized inner loop.
    let mut candidates = [0.0; 2 * SEEK as usize + WINDOW + LANES];
    let start = nominal + i64::from(first);
    for (i, x) in candidates[..count + WINDOW - STEP].iter_mut().enumerate() {
        *x = mono(input, start + i as i64);
    }

    let mut best_score = f64::NEG_INFINITY;
    let mut best = 0;
    for base in (0..count).step_by(LANES) {
        let mut dot = [0.0; LANES];
        let mut energy = [0.0; LANES];
        // Score independent candidates together, retaining the accumulation
        // order within each. Products of the f32-valued inputs are exact in f64.
        let windows = candidates[base..].windows(LANES).step_by(STEP);
        for (&y, row) in reference.iter().zip(windows) {
            for lane in 0..LANES {
                let x = row[lane];
                dot[lane] += x * y;
                energy[lane] += x * x;
            }
        }
        for lane in 0..LANES.min(count - base) {
            let score = dot[lane] / (energy[lane] + 1e-9).sqrt();
            if score > best_score {
                best_score = score;
                best = first + (base + lane) as i32;
            }
        }
    }
    best
}

/// Finds the WSOLA splice nearest in sound to the previous piece. Both frame
/// positions are relative to the start of the interleaved stereo cache.
/// Returns an offset from nominal in [-160, 160], or 161 for invalid arguments.
///
/// # Safety
/// A nonempty cache must address sample_count readable, initialized floats and
/// remain valid and unmodified during this call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_stretch_match_v1(
    samples: *const f32,
    sample_count: usize,
    nominal: i64,
    natural: i64,
) -> i32 {
    // Leave room to address both channels of every frame in the search.
    let positions =
        (i64::MIN / 2 + i64::from(SEEK))..=(i64::MAX / 2 - i64::from(SEEK) - WINDOW as i64);
    if !positions.contains(&nominal)
        || !positions.contains(&natural)
        || sample_count > isize::MAX as usize / size_of::<f32>()
        || (sample_count != 0 && (samples.is_null() || !samples.is_aligned()))
    {
        return SEEK + 1;
    }
    let input = if sample_count == 0 {
        &[]
    } else {
        unsafe { slice::from_raw_parts(samples, sample_count) }
    };
    best_offset(input, nominal, natural)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::ptr;

    // The reference has only its first left sample; all missing samples count as silence.
    #[test]
    fn aligns_a_truncated_impulse() {
        let mut input = vec![0.0; 1501];
        input[1500] = 0.5;
        input[2 * 83 + 1] = 0.125;
        assert_eq!(best_offset(&input, 5, 750), 78);
        // With a two-frame silent prefix in the reference, the splice starts two frames earlier.
        input[0] = 0.5;
        assert_eq!(best_offset(&input, 100, -2), -19);
    }

    // Ties keep the first legal frame, while unordered scores leave the nominal splice intact.
    #[test]
    fn silence_ties_and_nonfinite_samples() {
        let mut tone = [0.25; 2600];
        assert_eq!(best_offset(&tone, 400, 700), -160);
        tone.fill(f32::NAN);
        assert_eq!(best_offset(&tone, 400, 700), 0);
        let empty = ptr::null();
        assert_eq!(
            unsafe { cloudy_audio_stretch_match_v1(empty, 0, 87, 5) },
            -87
        );
        assert_eq!(best_offset(&[], -160, 0), 160);
        assert_eq!(best_offset(&[], -161, 0), 0);
    }

    // Invalid buffers or offsets that would overflow sample indexing request the Go fallback.
    #[test]
    fn rejects_unaddressable_requests() {
        let sample = &1.0_f32 as *const f32;
        let misaligned = sample.cast::<u8>().wrapping_add(1).cast::<f32>();
        for (input, count, nominal, natural) in [
            (sample, usize::MAX, 0, 0),
            (ptr::null(), 1, 0, 0),
            (misaligned, 1, 0, 0),
            (sample, 1, i64::MIN, 0),
            (sample, 1, 0, i64::MAX),
        ] {
            assert_eq!(
                unsafe { cloudy_audio_stretch_match_v1(input, count, nominal, natural) },
                SEEK + 1
            );
        }
    }
}
