use std::{
    f64::consts::{PI, TAU},
    ops::Range,
    slice,
};

// The Blackman-windowed sinc in automix and speech. Go owns the mono input
// history. Each output uses the original absolute input time, including its
// fractional part after many pushes.
struct Filter {
    half: i64,
    cutoff: f64,
}

impl Filter {
    fn tap(&self, x: f64) -> f64 {
        if x.abs() >= self.half as f64 {
            return 0.0;
        }
        let sinc = if x == 0.0 {
            2.0 * self.cutoff
        } else {
            (TAU * self.cutoff * x).sin() / (PI * x)
        };
        let angle = PI * (x / self.half as f64 + 1.0);
        sinc * (0.42 - 0.5 * angle.cos() + 0.08 * (2.0 * angle).cos())
    }

    // Within a window x decreases exactly one frame per tap. Advance its
    // two sinusoids by fixed rotations so only the beginning of the window
    // needs transcendental functions. Close to the sinc's removable zero,
    // evaluate it directly: division there would amplify rotation error.
    fn sample(
        &self,
        input: &[f32],
        base: i64,
        t: f64,
        sinc_step: (f64, f64),
        window_step: (f64, f64),
    ) -> f32 {
        let center = t.floor() as i64;
        let first = center - self.half + 1;
        let phase = t - first as f64;
        let omega = TAU * self.cutoff;
        let (mut sin, mut cos) = (omega * phase).sin_cos();
        let (mut ws, mut wc) = (PI * phase / self.half as f64).sin_cos();
        let (mut acc, mut norm) = (0.0, 0.0);
        for j in first..=center + self.half {
            let x = t - j as f64;
            let w = if x.abs() < 0.5 || x.abs() >= self.half as f64 {
                self.tap(x)
            } else {
                // cos(pi + a) = -cos(a); cos(2a) = 2cos(a)^2 - 1.
                sin / (PI * x) * (0.34 + wc * (0.5 + 0.16 * wc))
            };
            norm += w;
            if j >= base {
                acc += w * f64::from(input[(j - base) as usize]);
            }
            (sin, cos) = (
                sin * sinc_step.1 + cos * sinc_step.0,
                cos * sinc_step.1 - sin * sinc_step.0,
            );
            (ws, wc) = (
                ws * window_step.1 + wc * window_step.0,
                wc * window_step.1 - ws * window_step.0,
            );
        }
        (acc / norm) as f32
    }

    fn render(&self, input: &[f32], base: i64, mut t: f64, step: f64, out: &mut [f32]) {
        // Common integer ratios (including 48→16 kHz) use one exact kernel
        // throughout a block. A fixed scratch array avoids a heap allocation.
        let mut weights = [0.0; 256];
        if step.fract() == 0.0 && t.fract() == 0.0 && self.half <= weights.len() as i64 / 2 {
            let weights = &mut weights[..2 * self.half as usize];
            let mut norm = 0.0;
            for (i, w) in weights.iter_mut().enumerate() {
                *w = self.tap((self.half - 1 - i as i64) as f64);
                norm += *w;
            }
            for sample in out {
                let first = t as i64 - self.half + 1 - base;
                let taps = &weights[(-first).max(0) as usize..];
                let samples = &input[first.max(0) as usize..];
                let mut acc = 0.0;
                for (&w, &v) in taps.iter().zip(samples) {
                    acc += w * f64::from(v);
                }
                *sample = (acc / norm) as f32;
                t += step;
            }
        } else {
            let sinc_step = (-TAU * self.cutoff).sin_cos();
            let window_step = (-PI / self.half as f64).sin_cos();
            for sample in out {
                *sample = self.sample(input, base, t, sinc_step, window_step);
                t += step;
            }
        }
    }
}

fn span<T>(p: *const T, len: usize) -> Option<Range<usize>> {
    if len > isize::MAX as usize / size_of::<T>() || (len != 0 && (p.is_null() || !p.is_aligned()))
    {
        return None;
    }
    Some(p.addr()..p.addr().checked_add(len * size_of::<T>())?)
}

fn overlap(a: &Range<usize>, b: &Range<usize>) -> bool {
    !a.is_empty() && !b.is_empty() && a.start < b.end && b.start < a.end
}

/// Emits all mono samples with a complete right half-window, returning their
/// count. 'base' and '*phase' are absolute input-frame positions. On success
/// phase advances by repeated f64 additions of step (passed as IEEE bits),
/// exactly as in Go. Rejected geometry or insufficient capacity returns -1
/// without changing phase or any output. No memory is retained.
///
/// # Safety
/// The three buffers must be live and disjoint. mono holds len initialized
/// floats; dst holds capacity writable initialized floats. phase points to an
/// exclusively writable initialized double. Empty sample buffers may be null.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_resample_v1(
    mono: *const f32,
    len: usize,
    dst: *mut f32,
    capacity: usize,
    step_bits: u64,
    base: i64,
    phase: *mut f64,
) -> isize {
    let (Some(input), Some(output), Some(clock)) =
        (span(mono, len), span(dst, capacity), span(phase, 1))
    else {
        return -1;
    };
    if overlap(&input, &output) || overlap(&clock, &input) || overlap(&clock, &output) {
        return -1;
    }
    let step = f64::from_bits(step_bits);
    let half = (8.0 * step.max(1.0)).ceil();
    let t = unsafe { *phase };
    // Frame indices through 2^53 are exactly representable by the f64 clock.
    const LIMIT: i64 = 1 << 53;
    if !step.is_finite()
        || step <= 0.0
        || half > LIMIT as f64
        || base < 0
        || base > LIMIT - len as i64
        || !(base as f64..=LIMIT as f64).contains(&t)
    {
        return -1;
    }
    let stop = (base + len as i64 - half as i64) as f64;
    let mut next = t;
    let mut count = 0;
    while next < stop {
        let advanced = next + step;
        if count == capacity || advanced <= next || advanced > LIMIT as f64 {
            return -1;
        }
        count += 1;
        next = advanced;
    }
    if count > 0 {
        let input = unsafe { slice::from_raw_parts(mono, len) };
        let output = unsafe { slice::from_raw_parts_mut(dst, count) };
        Filter {
            half: half as i64,
            cutoff: 0.45 / step.max(1.0),
        }
        .render(input, base, t, step, output);
        unsafe {
            *phase = next;
        }
    }
    count as isize
}
