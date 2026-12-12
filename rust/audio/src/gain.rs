/// Apply an equal-power fade to interleaved stereo samples.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_gain_v1(
    samples: *mut f32,
    frames: usize,
    from: i64,
    length: i64,
    position: i64,
    mode: u32,
) -> u32 {
    if samples.is_null() || frames > isize::MAX as usize || length <= 0 || !(mode == 1 || mode == 2)
    {
        return 0;
    }
    let xs = unsafe { std::slice::from_raw_parts_mut(samples, frames.saturating_mul(2)) };
    let pi = std::f64::consts::PI;
    for (i, frame) in xs.chunks_exact_mut(2).enumerate() {
        let u = ((position + i as i64 - from) as f64 / length as f64).clamp(0.0, 1.0);
        let gain = if mode == 1 {
            (u * pi / 2.0).cos()
        } else {
            (u * pi / 2.0).sin()
        } as f32;
        frame[0] *= gain;
        frame[1] *= gain;
    }
    1
}
