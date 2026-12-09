package player

import "math"

// Each decoder owns its K-weighting filters. The fields through peak match
// cloudy_audio_kweight_v1; the remaining storage holds the call arguments.
type kWeightBlock struct {
	preB, rlbB [5]float64       // b0, b1, b2, a1, a2
	history    [2][2][4]float64 // channel, filter, then x1, x2, y1, y2
	sum, peak  float64
	call       kWeightCall
}

func newKWeight(rate int) *kWeightBlock {
	b := new(kWeightBlock)
	fs := float64(rate)
	// The high shelf that models the head, and the high pass of the RLB
	// curve, at any rate, as libebur128 works them out.
	f0, gain, q := 1681.974450955533, 3.999843853973347, 0.7071752369554196
	k := math.Tan(math.Pi * f0 / fs)
	vh := math.Pow(10, gain/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	b.preB = [5]float64{(vh + vb*k/q + k*k) / a0, 2 * (k*k - vh) / a0, (vh - vb*k/q + k*k) / a0, 2 * (k*k - 1) / a0, (1 - k/q + k*k) / a0}
	f0, q = 38.13547087602444, 0.5003270373238773
	k = math.Tan(math.Pi * f0 / fs)
	a0 = 1 + k/q + k*k
	b.rlbB = [5]float64{1, -2, 1, 2 * (k*k - 1) / a0, (1 - k/q + k*k) / a0}
	return b
}

func kStage(c *[5]float64, s *[4]float64, x float64) float64 {
	y := c[0]*x + c[1]*s[0] + c[2]*s[1] - c[3]*s[2] - c[4]*s[3]
	s[1], s[0] = s[0], x
	s[3], s[2] = s[2], y
	return y
}

// scanGo measures every channel's peak and sums the energy of the front pair.
func (b *kWeightBlock) scanGo(samples []float32, channels int) {
	sum, peak := b.sum, b.peak
	for i := 0; i+channels <= len(samples); i += channels {
		for c := range channels {
			x := float64(samples[i+c])
			if a := math.Abs(x); a > peak {
				peak = a
			}
			if c < 2 {
				st := &b.history[c]
				y := kStage(&b.rlbB, &st[1], kStage(&b.preB, &st[0], x))
				sum += y * y
			}
		}
	}
	b.sum, b.peak = sum, peak
}

// planarMeanSquare carries both filters across the analysis pane's windows,
// and starts a fresh energy sum for each complete stereo window.
func (b *kWeightBlock) planarMeanSquare(left, right []float32) float32 {
	b.sum = 0
	if !b.measureNative(left, right, len(left), 2) {
		var sum float64
		for c, samples := range [2][]float32{left, right} {
			st := &b.history[c]
			for _, v := range samples {
				y := kStage(&b.rlbB, &st[1], kStage(&b.preB, &st[0], float64(v)))
				sum += y * y
			}
		}
		b.sum = sum
	}
	return float32(b.sum / float64(len(left)))
}
