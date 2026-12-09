use std::slice;

type History = [[f64; 4]; 2]; // Each stage keeps x1, x2, y1, y2.

#[repr(C)]
#[cfg_attr(test, derive(Clone, PartialEq, Debug))]
pub struct KBlock {
    pre: [f64; 5],
    rlb: [f64; 5],
    history: [History; 2],
    sum: f64,
    peak: f64,
}

// Match the Go player's rounding: the arm64 build fuses multiply-adds,
// while the baseline Intel build rounds each multiplication.
#[inline]
fn add_product(a: f64, b: f64, sum: f64) -> f64 {
    #[cfg(target_arch = "aarch64")]
    {
        a.mul_add(b, sum)
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        sum + a * b
    }
}

#[inline]
fn stage(c: &[f64; 5], s: &mut [f64; 4], x: f64) -> f64 {
    let y = add_product(c[1], s[0], c[0] * x);
    let y = add_product(c[2], s[1], y);
    let y = add_product(-c[3], s[2], y);
    let y = add_product(-c[4], s[3], y);
    *s = [x, s[0], y, s[2]];
    y
}

#[inline]
fn weighted(pre: &[f64; 5], rlb: &[f64; 5], history: &mut History, x: f64) -> f64 {
    let y = stage(pre, &mut history[0], x);
    stage(rlb, &mut history[1], y)
}

#[inline]
fn update_peak(peak: &mut f64, x: f64) {
    if x.abs() > *peak {
        *peak = x.abs();
    }
}

impl KBlock {
    fn channel<const PEAK: bool>(&mut self, ch: usize, samples: &[f32]) {
        let mut history = self.history[ch];
        for &sample in samples {
            let x = f64::from(sample);
            if PEAK {
                update_peak(&mut self.peak, x);
            }
            let y = weighted(&self.pre, &self.rlb, &mut history, x);
            self.sum = add_product(y, y, self.sum);
        }
        self.history[ch] = history;
    }

    fn interleaved(&mut self, samples: &[f32], channels: usize) {
        if channels == 1 {
            self.channel::<true>(0, samples);
            return;
        }
        let [mut left, mut right] = self.history;
        for frame in samples.chunks_exact(channels) {
            // The offline meter takes peaks from every channel, and energy
            // from the first two, in frame order.
            for &sample in frame {
                update_peak(&mut self.peak, f64::from(sample));
            }
            let l = weighted(&self.pre, &self.rlb, &mut left, f64::from(frame[0]));
            let r = weighted(&self.pre, &self.rlb, &mut right, f64::from(frame[1]));
            self.sum = add_product(l, l, self.sum);
            self.sum = add_product(r, r, self.sum);
        }
        self.history = [left, right];
    }
}

/// Advances the two K-weighting filters and accumulates squared output into
/// the caller's block. A null second input selects interleaved samples and
/// updates peak; separate left and right planes accumulate in channel order.
/// Returns 1 on success or 0 without modifying the block on invalid arguments.
///
/// # Safety
/// The block must be initialized and exclusively writable. Nonempty input
/// must be readable for frames * channels floats when interleaved, or frames
/// floats per plane. The caller must keep all buffers alive during the call.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_kweight_v1(
    first: *const f32,
    second: *const f32,
    frames: usize,
    channels: usize,
    block: *mut KBlock,
) -> u32 {
    if block.is_null()
        || !block.is_aligned()
        || channels == 0
        || (!second.is_null() && channels != 2)
    {
        return 0;
    }
    if frames == 0 {
        return 1;
    }
    let stride = if second.is_null() { channels } else { 1 };
    let Some(count) = frames.checked_mul(stride) else {
        return 0;
    };
    if count > isize::MAX as usize / size_of::<f32>() {
        return 0;
    }
    let buf_ok = |p: *const f32| {
        !p.is_null()
            && p.is_aligned()
            && (p.addr().saturating_add(count * size_of::<f32>()) <= block.addr()
                || block.addr().saturating_add(size_of::<KBlock>()) <= p.addr())
    };
    if !buf_ok(first) || (!second.is_null() && !buf_ok(second)) {
        return 0;
    }
    let first = unsafe { slice::from_raw_parts(first, count) };
    let block = unsafe { &mut *block };
    if second.is_null() {
        block.interleaved(first, channels);
    } else {
        let second = unsafe { slice::from_raw_parts(second, count) };
        block.channel::<false>(0, first);
        block.channel::<false>(1, second);
    }
    1
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::ptr;

    fn meter() -> KBlock {
        KBlock {
            pre: [1.0, 0.5, 0.0, -0.25, 0.0],
            rlb: [1.0, 0.0, 0.0, 0.5, 0.0],
            history: [[[0.0; 4]; 2]; 2],
            sum: 2.0,
            peak: 0.125,
        }
    }

    // Known impulse tails continue across calls, with the rear channel contributing only to peak.
    #[test]
    fn impulse_tail_in_both_layouts() {
        let mut interleaved = meter();
        for frame in [[1.0, -2.0, -11.0], [0.0, 0.0, f32::NAN]] {
            let rc = unsafe {
                cloudy_audio_kweight_v1(frame.as_ptr(), ptr::null(), 1, 3, &mut interleaved)
            };
            assert_eq!(rc, 1);
        }
        // Left filter output is 1, then 0.25; the right channel is twice as loud and inverted.
        assert_eq!(interleaved.sum, 2.0 + 5.0 + 5.0 * 0.25 * 0.25);
        assert_eq!(interleaved.peak, 11.0);
        let mut planar = meter();
        let left = [1.0, 0.0];
        let right = [-2.0, 0.0];
        let rc =
            unsafe { cloudy_audio_kweight_v1(left.as_ptr(), right.as_ptr(), 2, 2, &mut planar) };
        assert_eq!(rc, 1);
        assert_eq!(planar.history, interleaved.history);
        assert_eq!(planar.sum, interleaved.sum);
        assert_eq!(planar.peak, 0.125);
    }

    // Nonfinite samples keep the native meter's peak comparison and IEEE filter history across calls.
    #[test]
    fn nonfinite_mono() {
        let mut m = meter();
        for (sample, peak) in [
            (f32::NAN, 0.125),
            (-2.0, 2.0),
            (f32::INFINITY, f64::INFINITY),
        ] {
            let rc = unsafe { cloudy_audio_kweight_v1(&sample, ptr::null(), 1, 1, &mut m) };
            assert_eq!(rc, 1);
            assert_eq!(m.peak, peak);
            assert!(m.sum.is_nan());
            assert!(m.history[0][1][2].is_nan());
            assert_eq!(m.history[1], [[0.0; 4]; 2]);
        }
    }

    // Invalid geometry or aliasing leaves both the accumulated output and filter history intact.
    #[test]
    fn rejects_before_filtering() {
        let mut m = meter();
        let before = m.clone();
        let sample = &1.0_f32 as *const f32;
        let overlap = ptr::addr_of!(m.rlb).cast::<f32>();
        for (left, right, frames, channels) in [
            (sample, sample, 1, 1),
            (sample, ptr::null(), 1, 0),
            (ptr::null(), ptr::null(), 1, 1),
            (sample, ptr::null(), usize::MAX, 2),
            (sample, overlap, 1, 2),
        ] {
            let rc = unsafe { cloudy_audio_kweight_v1(left, right, frames, channels, &mut m) };
            assert_eq!(rc, 0);
            assert_eq!(m, before);
        }
    }
}
