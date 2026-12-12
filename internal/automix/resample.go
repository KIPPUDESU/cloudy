package automix

import "netease-music-mygo/internal/resample"

type Resampler = resample.Resampler

func NewResampler(rate, channels, to int) *Resampler { return resample.New(rate, channels, to) }
