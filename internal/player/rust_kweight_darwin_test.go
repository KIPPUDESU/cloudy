package player

import (
	"bytes"
	"encoding/binary"
	"math"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/audio"
)

// Count calls accepted by this meter; other decoders may still be running.
func traceKWeight(t *testing.T, target *kWeightBlock, planar bool) *int {
	t.Helper()
	fn := nativeKWeight.Load()
	if fn == 0 {
		t.Fatal("missing bundled K-weighting function")
	}
	var calls int
	probe := purego.NewCallback(func(first, second *float32, frames, channels uintptr, b *kWeightBlock) uint32 {
		status, _, _ := purego.SyscallN(fn, uintptr(unsafe.Pointer(first)), uintptr(unsafe.Pointer(second)), frames, channels, uintptr(unsafe.Pointer(b)))
		if b == target && (second != nil) == planar && uint32(status) == 1 {
			calls++
		}
		return uint32(status)
	})
	nativeKWeight.Store(probe)
	t.Cleanup(func() { nativeKWeight.Store(fn) })
	return &calls
}

func checkKWeightValue(t *testing.T, name string, got, want float64) {
	t.Helper()
	if got == want || math.IsNaN(got) && math.IsNaN(want) {
		return
	}
	if !(math.Abs(got-want) <= 1e-9*math.Max(1, math.Abs(want))) || math.IsInf(want, 0) {
		t.Fatalf("%s: got %.12g, want %.12g", name, got, want)
	}
}

// Scanning preserves each channel's filter history across decoder reads and
// 100 ms step boundaries; surround channels count toward peak but not gain.
func TestRustKWeightScan(t *testing.T) {
	useTestRustAudio(t)
	for _, ch := range []int{1, 2, 6} {
		t.Run(strconv.Itoa(ch), func(t *testing.T) {
			const rate = 44100
			m := newLoudMeter(rate, ch)
			ref := newLoudMeter(rate, min(2, ch))
			samples := make([]float32, (6*m.step+m.step/2+1)*ch)
			var front []float32
			for i := range len(samples) / ch {
				phase := 2 * math.Pi * float64(i) / rate
				samples[i*ch] = float32(.15 * math.Sin(317*phase))
				if ch > 1 {
					samples[i*ch+1] = float32(.06 * math.Cos(2947*phase))
				}
				if ch > 2 {
					samples[i*ch+ch-1] = float32(2*(i%2)-1) * .875
				}
				front = append(front, samples[i*ch:i*ch+ref.channels]...)
			}
			fn := nativeKWeight.Swap(0)
			ref.feed(front)
			nativeKWeight.Store(fn)
			calls := traceKWeight(t, m.kWeightBlock, false)
			// Leave one frame before a step ends, then span multiple boundaries.
			off := (m.step - 1) * ch
			m.feed(samples[:off])
			m.feed(nil)
			m.feed(samples[off : off+2*ch])
			m.feed(samples[off+2*ch:])
			if *calls == 0 || m.n != m.step/2+1 || len(m.steps) != 6 {
				t.Fatalf("calls %d, tail frames %d, steps %d", *calls, m.n, len(m.steps))
			}
			wantPeak := ref.peak
			if ch > 2 {
				wantPeak = .875
			}
			checkKWeightValue(t, "peak", m.peak, wantPeak)
			checkKWeightValue(t, "partial step", m.sum, ref.sum)
			for i, v := range ref.steps {
				checkKWeightValue(t, "complete step", m.steps[i], v)
			}
			got, ok := m.integrated()
			want, refOK := ref.integrated()
			if !ok || !refOK {
				t.Fatal("missing integrated loudness")
			}
			checkKWeightValue(t, "integrated LUFS", got, want)
		})
	}
}

// A nonfinite sample keeps the same peak and energy as the Go scanner,
// including when the offending sample is outside the audible stereo pair.
func TestRustKWeightNonfinite(t *testing.T) {
	useTestRustAudio(t)
	for _, bad := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))} {
		for _, channel := range []int{0, 2} {
			m, ref := newLoudMeter(48000, 3), newLoudMeter(48000, 3)
			samples := make([]float32, 3*1024)
			samples[0], samples[1], samples[3*731+channel] = .5, -.2, bad
			ref.scanGo(samples, 3)
			m.feed(samples)
			checkKWeightValue(t, "peak after bad sample", m.peak, ref.peak)
			checkKWeightValue(t, "energy after bad sample", m.sum, ref.sum)
			for c := range ref.history {
				for stage := range ref.history[c] {
					for i, want := range ref.history[c][stage] {
						checkKWeightValue(t, "filter history", m.history[c][stage][i], want)
					}
				}
			}
		}
	}
}

// After a seek, momentary and short-term LUFS become available only when
// playback has decoded both windows, and a quiet last second affects them differently.
func TestRustKWeightPlayback(t *testing.T) {
	useTestRustAudio(t)
	old := analyzing.Swap(true)
	t.Cleanup(func() { SetAnalyzing(old) })
	const rate = 8192 // eight 1024-frame windows per second
	wav := wavFile(2, 16, false, false, rate)
	data := bytes.Index(wav, []byte("data")) + 8
	pcm := bytes.Repeat(wav[data:], 6)
	for i := 5 * rate * 4; i < len(pcm); i += 2 {
		v := int16(binary.LittleEndian.Uint16(pcm[i:]))
		binary.LittleEndian.PutUint16(pcm[i:], uint16(v/8))
	}
	wav = append(wav[:data], pcm...)
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	binary.LittleEndian.PutUint32(wav[data-4:], uint32(len(pcm)))
	s := openWAVFile(t, wav).(*wavStream)
	out := audio.NewPlayer(silence{})
	defer out.Close()
	p := Player{stream: s, out: out, playing: true, seeking: true}
	if err := s.SetPosition(12*fftSize + 1); err != nil {
		t.Fatal(err)
	}
	ref := newSpectrum(rate, 0)
	buf := make([]float32, 2*fftSize)
	read := func(frames int) {
		t.Helper()
		at := s.pos
		if n, err := s.Read(buf[:2*frames]); n != 2*frames || err != nil {
			t.Fatalf("read %d frames: %d, %v", frames, n, err)
		}
		fn := nativeKWeight.Swap(0)
		ref.feed(at, buf[:2*frames])
		nativeKWeight.Store(fn)
	}
	read(fftSize) // skip the pre-boundary frames and keep one sample of chunk 13
	calls := traceKWeight(t, s.spec.analyzer().weight, true)
	read(fftSize - 1)
	p.seekTo = time.Second * (13*fftSize + fftSize/2) / rate
	if _, _, ok := p.AnalysisLoudness(); ok || *calls != 1 {
		t.Fatalf("one complete chunk: ready %t, calls %d", ok, *calls)
	}
	for range 34 {
		read(fftSize)
	}
	p.seekTo = time.Second * (47*fftSize + fftSize/2) / rate
	momentary, short, ok := p.AnalysisLoudness()
	if !ok || *calls != 35 || !(momentary < short-10 && short > -20 && short < 0) {
		t.Fatalf("LUFS momentary %g and short-term %g, ready %t, calls %d", momentary, short, ok, *calls)
	}
	for _, w := range []struct {
		chunks int
		lufs   float64
	}{{3, momentary}, {24, short}} {
		ms, ok := ref.analyzer().loudness(47, w.chunks)
		if !ok {
			t.Fatal("missing Go reference window")
		}
		checkKWeightValue(t, "playback LUFS", w.lufs, lufsOf(ms))
	}
}
