package player

func (e *waveEnergy) add(samples []float32, channels int) {
	if channels <= 0 || len(samples) < channels {
		return
	}
	if len(samples)/channels >= 512 && e.addNative(samples, channels) {
		return
	}
	for i := 0; i+channels <= len(samples); i += channels {
		var m float32
		for _, v := range samples[i : i+channels] {
			m += v
		}
		m /= float32(channels)
		e.sum += float64(m * m)
	}
}
