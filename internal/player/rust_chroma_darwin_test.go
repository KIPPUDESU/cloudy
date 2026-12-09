package player

import (
	"math"
	"strconv"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/audio"
)

// Each pitch class keeps its Go energy for a quiet and a loud chord, including rates with no eligible bins.
func TestRustChromaEnergy(t *testing.T) {
	useTestRustAudio(t)
	for _, rate := range []int{1, 8000, 44100, 48000, 192000, maxPCMRate} {
		t.Run(strconv.Itoa(rate), func(t *testing.T) {
			an := newAnalyzer(rate)
			an.keyAcc = an.keyAcc[:anKeySize]
			for _, amp := range []float64{0, 1e-8, .5} {
				for i := range an.keyAcc {
					phase := 2 * math.Pi * float64(i) / float64(rate)
					an.keyAcc[i] = float32(amp * (.7*math.Sin(440*phase) + .22*math.Cos(554.4*phase) - .08*math.Sin(659.3*phase)))
				}
				an.measureChromaGo()
				want := an.energy
				for i := range an.energy {
					an.energy[i] = -1
				}
				if !an.measureChromaNative() {
					t.Fatal("native chroma rejected a finite window")
				}
				for i, v := range want {
					got := an.energy[i]
					if !(got >= 0 && math.Abs(got-v) <= 1e-12+1e-10*v) {
						t.Fatalf("amplitude %g, pitch class %d: energy %g, want %g", amp, i, got, v)
					}
				}
			}
			an.keyAcc[54] = float32(math.NaN())
			before := an.energy
			if an.measureChromaNative() || an.energy != before {
				t.Fatal("nonfinite input replaced the pending energies")
			}
		})
	}
}

// Playback publishes chroma after four complete analysis chunks and counts only windows with audible pitch energy.
func TestRustChromaDuringPlayback(t *testing.T) {
	useTestRustAudio(t)
	fn := nativeChroma.Load()
	if fn == 0 {
		t.Fatal("missing chroma function")
	}
	const rate = 48000
	s := openWAVFile(t, wavFile(2, 16, false, false, rate)).(*wavStream)
	var calls int
	probe := purego.NewCallback(func(mono, window *float32, classes *int8, scratch *complex128, levels *float64) uint32 {
		// Other decoders can still run while this process-wide symbol is installed.
		if an := s.spec.analyzer(); an != nil && classes == &an.keyClass[0] {
			calls++
		}
		status, _, _ := purego.SyscallN(fn, uintptr(unsafe.Pointer(mono)), uintptr(unsafe.Pointer(window)), uintptr(unsafe.Pointer(classes)), uintptr(unsafe.Pointer(scratch)), uintptr(unsafe.Pointer(levels)))
		return uint32(status)
	})
	nativeChroma.Store(probe)
	t.Cleanup(func() { nativeChroma.Store(fn) })
	wasOn := analyzing.Swap(true)
	t.Cleanup(func() { SetAnalyzing(wasOn) })
	out := audio.NewPlayer(silence{})
	defer out.Close()
	p := Player{stream: s, out: out, playing: true, seeking: true}
	buf := make([]float32, 2*anKeySize)
	read := func(frames int) {
		t.Helper()
		if n, err := s.Read(buf[:frames*2]); n != frames*2 || err != nil {
			t.Fatalf("read %d frames: %d, %v", frames, n, err)
		}
	}
	read(anKeySize - 1)
	if _, sec := p.AnalysisChroma(); sec != 0 || calls != 0 {
		t.Fatalf("partial window: %g s, %d calls", sec, calls)
	}
	read(1)
	levels, sec := p.AnalysisChroma()
	const windowSeconds = float64(anKeySize) / rate
	loudest := 0
	for i, v := range levels {
		if v > levels[loudest] {
			loudest = i
		}
	}
	if calls != 1 || sec != windowSeconds || loudest != 11 {
		t.Fatalf("1 kHz: loudest pitch class %d, %g s, %d calls", loudest, sec, calls)
	}
	// Feed the same decoder's analyzer one silent window at a chunk boundary.
	clear(buf)
	s.spec.feed(anKeySize, buf)
	if got, sec := p.AnalysisChroma(); got != levels || sec != windowSeconds || calls != 2 {
		t.Fatalf("silence changed the measured key: %g s, %d calls", sec, calls)
	}
}
