/// Process interleaved stereo samples through the configured biquad filters.
/// Coefficients are five f64 values per filter, and state is four f64 values
/// per filter/channel in x1,x2,y1,y2 order.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_biquad_v1(
    samples: *mut f32,
    frames: usize,
    coeffs: *const f64,
    states: *mut f64,
    filters: usize,
) -> u32 {
    if filters == 0
        || filters > 64
        || filters > isize::MAX as usize / 8
        || frames > isize::MAX as usize / 2
        || samples.is_null()
        || coeffs.is_null()
        || states.is_null()
    {
        return 0;
    }
    let xs = unsafe { std::slice::from_raw_parts_mut(samples, frames.saturating_mul(2)) };
    let cs = unsafe { std::slice::from_raw_parts(coeffs, filters.saturating_mul(5)) };
    let st = unsafe { std::slice::from_raw_parts_mut(states, filters.saturating_mul(8)) };
    for frame in xs.chunks_exact_mut(2) {
        for channel in 0..2 {
            let mut x = f64::from(frame[channel]);
            for k in 0..filters {
                let c = &cs[k * 5..k * 5 + 5];
                if c[0] == 1.0 && c[1] == 0.0 && c[2] == 0.0 && c[3] == 0.0 && c[4] == 0.0 {
                    continue;
                }
                let q = &mut st[k * 8 + channel * 4..k * 8 + channel * 4 + 4];
                let y = c[0] * x + c[1] * q[0] + c[2] * q[1] - c[3] * q[2] - c[4] * q[3];
                q[1] = q[0];
                q[0] = x;
                q[3] = q[2];
                q[2] = y;
                x = y;
            }
            frame[channel] = x as f32;
        }
    }
    1
}
