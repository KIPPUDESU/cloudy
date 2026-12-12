/// Accumulate squared mono energy from interleaved samples.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn cloudy_audio_wave_energy_v1(
    samples: *const f32,
    count: usize,
    channels: usize,
    sum: *mut f64,
) -> u32 {
    if channels == 0
        || sum.is_null()
        || count > isize::MAX as usize
        || (count != 0 && samples.is_null())
    {
        return 0;
    }
    let input = unsafe { std::slice::from_raw_parts(samples, count) };
    let total = unsafe { &mut *sum };
    for frame in input.chunks_exact(channels) {
        let mut mono = 0.0f32;
        for sample in frame {
            mono += *sample;
        }
        mono /= channels as f32;
        *total += f64::from(mono * mono);
    }
    1
}
