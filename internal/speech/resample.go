package speech

import "netease-music-mygo/internal/resample"

type resampler struct{ *resample.Resampler }

func newResampler(rate, channels int) *resampler {
	return &resampler{resample.New(rate, channels, SampleRate)}
}

func (r *resampler) push(out, in []float32) []float32 { return r.Push(out, in) }
