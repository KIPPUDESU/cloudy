use std::{f64::consts::PI, sync::OnceLock};

pub(super) type Complex = [f64; 2]; // real and imaginary components
pub(super) static FFT_4096: WindowedFft<4096> = WindowedFft::new();

// Each FFT size initializes its own roots on first use.
pub(super) struct WindowedFft<const N: usize> {
    roots: OnceLock<Box<[Complex]>>,
}

impl<const N: usize> WindowedFft<N> {
    pub(super) const fn new() -> Self {
        Self {
            roots: OnceLock::new(),
        }
    }

    pub(super) fn transform(
        &self,
        samples: &[f32; N],
        window: &[f32; N],
        bins: &mut [Complex; N],
    ) -> bool {
        // The visualizer rounds the windowed sample to f32 before the FFT.
        self.transform_with(|i| f64::from(samples[i] * window[i]), bins)
    }

    pub(super) fn transform_with(
        &self,
        sample: impl Fn(usize) -> f64,
        bins: &mut [Complex; N],
    ) -> bool {
        for i in 0..N {
            let value = sample(i);
            if !value.is_finite() {
                return false;
            }
            let reversed = i.reverse_bits() >> (usize::BITS - N.ilog2());
            bins[reversed] = [value, 0.0];
        }
        // Forward radix-2 FFT of the bit-reversed input, with no scaling.
        let roots = self.roots.get_or_init(|| {
            let mut table = vec![[0.0; 2]; N - 1].into_boxed_slice();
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
        });
        let mut h = 1;
        while h < N {
            // For a stage of width 2*h, the h roots start at h-1.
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
        true
    }
}
