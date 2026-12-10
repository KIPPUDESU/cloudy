package player

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"testing"

	"github.com/ebitengine/purego"
)

func useTestRustAudio(t testing.TB) {
	t.Helper()
	resources := os.Getenv("CLOUDY_TEST_AUDIO_RESOURCES")
	if resources == "" {
		t.Skip("set CLOUDY_TEST_AUDIO_RESOURCES to the staged or bundled resources")
	}
	old := nativeAudio.Swap(0)
	oldSpectrum := nativeSpectrum.Swap(0)
	oldStereo := nativeStereo.Swap(0)
	oldChroma := nativeChroma.Swap(0)
	oldKWeight := nativeKWeight.Swap(0)
	oldStretchMatch := nativeStretchMatch.Swap(0)
	oldEdge := nativeEdge.Swap(0)
	t.Cleanup(func() {
		nativeEdge.Store(oldEdge)
		nativeStretchMatch.Store(oldStretchMatch)
		nativeKWeight.Store(oldKWeight)
		nativeChroma.Store(oldChroma)
		nativeStereo.Store(oldStereo)
		nativeSpectrum.Store(oldSpectrum)
		nativeAudio.Store(old)
	})
	if err := LoadNativeAudio(resources); err != nil {
		t.Fatal(err)
	}
}

// PCM conversion keeps each sample's float32 bits, including signed zero and NaNs,
// and selects the same front channels from mono, stereo and surround files.
func TestRustPCMFormats(t *testing.T) {
	useTestRustAudio(t)
	rng := rand.New(rand.NewPCG(419, 187))
	for _, format := range []struct {
		bits              int
		floating, signed8 bool
	}{{8, false, false}, {8, false, true}, {16, false, false}, {24, false, false}, {32, false, false}, {32, true, false}, {64, true, false}} {
		for _, be := range []bool{false, true} {
			for _, channels := range []int{1, 2, 6, 32} {
				signed8 := format.signed8 || (format.bits != 8 && be)
				name := fmt.Sprintf("%d-bit/float=%t/big=%t/signed8=%t/%d-ch", format.bits, format.floating, be, signed8, channels)
				t.Run(name, func(t *testing.T) {
					const frames = 129
					s := wavStream{wavFormat: wavFormat{channels: channels, bits: format.bits, valid: format.bits,
						float: format.floating, bigEndian: be, signed8: signed8, align: channels * format.bits / 8}}
					// File chunks need not be aligned to the width of a sample.
					raw := make([]byte, 1+frames*s.align)[1:]
					for i := range raw {
						raw[i] = byte(rng.Uint32())
					}
					var order binary.ByteOrder = binary.LittleEndian
					if be {
						order = binary.BigEndian
					}
					if format.floating {
						if format.bits == 32 {
							for i, v := range []uint32{0, 1 << 31, 1, 0x7f7fffff, 0x7f800000, 0xff800000, 0x7fc01234, 0xff801001} {
								order.PutUint32(raw[i*s.align:], v)
							}
						} else {
							for i, v := range []uint64{0, 1 << 63, 1, 0x7fefffffffffffff, 0x7ff0000000000000, 0xfff0000000000000, 0x7ff8123456789abc, 0xfff0000200000001} {
								order.PutUint64(raw[i*s.align:], v)
							}
						}
					}
					want := make([]float32, frames*2)
					s.decodePCMGo(raw, want)
					got := make([]float32, frames*2+2)
					got[0], got[len(got)-1] = 5, 6
					if !s.decodePCMNative(raw, got[1:len(got)-1]) {
						t.Fatal("native decoder rejected a supported format")
					}
					if got[0] != 5 || got[len(got)-1] != 6 {
						t.Fatal("decoder wrote beyond the output block")
					}
					for i, x := range want {
						if g, w := math.Float32bits(got[i+1]), math.Float32bits(x); g != w {
							t.Fatalf("sample %d: got bits %08x, want %08x", i, g, w)
						}
					}
				})
			}
		}
	}
}

// A file read after a seek emits only complete stereo frames, measures their
// spectrum at the new position, and leaves the unused destination alone.
func TestRustPCMSeekRead(t *testing.T) {
	useTestRustAudio(t)
	// WAVE_FORMAT_EXTENSIBLE carries 20 valid bits left-aligned in 24.
	wav := wavFile(6, 24, false, true, 48000)
	fmtStart := bytes.Index(wav, []byte("fmt ")) + 8
	binary.LittleEndian.PutUint16(wav[fmtStart+18:], 20)
	for i := bytes.Index(wav, []byte("data")) + 8; i < len(wav); i += 3 {
		wav[i] &= 0xf0
	}
	for name, file := range map[string][]byte{
		"extensible WAV": wav,
		"AIFF":           aiffFile(2, 24, "", 48000),
		"sowt AIFC":      aiffFile(1, 16, "sowt", 48000),
	} {
		t.Run(name, func(t *testing.T) {
			file = file[:len(file)-1]
			s := openWAVFile(t, file).(*wavStream)
			if name == "extensible WAV" {
				if _, bits := s.format(); bits != 20 || s.bits != 24 {
					t.Fatalf("got %d valid bits in a %d-bit sample", bits, s.bits)
				}
			}
			const start = 3 * fftSize
			if err := s.SetPosition(start); err != nil {
				t.Fatal(err)
			}
			out := make([]float32, 4*fftSize+1)
			out[len(out)-1] = 7
			n, err := s.Read(out)
			if err != nil || n != len(out)-1 || out[n] != 7 {
				t.Fatalf("read %d samples of %d: %v", n, len(out), err)
			}
			want := make([]float32, n)
			rawStart := s.start + start*int64(s.align)
			s.decodePCMGo(file[rawStart:rawStart+int64(n/2*s.align)], want)
			for i := range want {
				if out[i] != want[i] {
					t.Fatalf("sample %d after seek: got %g want %g", i, out[i], want[i])
				}
			}
			bands, measured := s.spec.at(start)
			if !measured || bands == ([Bands]float32{}) {
				t.Fatal("decoded tone missing from its spectrum at the seek position")
			}
			if err := s.SetPosition(47998); err != nil {
				t.Fatal(err)
			}
			out[2] = 7
			if n, err = s.Read(out); n != 2 || err != nil || out[2] != 7 {
				t.Fatalf("last complete frame: samples=%d err=%v", n, err)
			}
			if n, err = s.Read(out); n != 0 || err != io.EOF {
				t.Fatalf("incomplete frame: samples=%d err=%v", n, err)
			}
		})
	}
}

// A truncated download with an odd byte tail dispatches just its complete
// frames, preserving the same samples if the bundled decoder declines the block.
func TestPCMReadDispatchFallback(t *testing.T) {
	old := nativeAudio.Swap(0)
	t.Cleanup(func() { nativeAudio.Store(old) })
	if err := LoadNativeAudio(t.TempDir()); err == nil || nativeAudio.Load() != 0 {
		t.Fatal("missing library did not leave the Go decoder available")
	}
	calls := 0
	var inputBytes, outputSamples uintptr
	var accept bool
	decoder := purego.NewCallback(func(_ *byte, rawLen uintptr, dst *float32, samples uintptr, _, _, _ uint32) uint32 {
		calls++
		inputBytes, outputSamples = rawLen, samples
		if accept {
			*dst = 3 // Distinguish the native output from the Go reference.
			return 1
		}
		return 0
	})
	for _, task := range []struct {
		symbol            uintptr
		frames, wantCalls int
		accept            bool
	}{{0, 4096, 0, false}, {decoder, 1, 0, false}, {decoder, 4096, 1, false}, {decoder, 4096, 1, true}} {
		accept = task.accept
		nativeAudio.Store(task.symbol)
		calls = 0
		raw := bytes.Repeat([]byte{0x00, 0x40, 0x00, 0xc0}, task.frames)
		raw = append(raw, 0xff)
		s := wavStream{wavFormat: wavFormat{channels: 2, bits: 16, valid: 16, align: 4}, frames: int64(task.frames + 1), r: bufio.NewReader(bytes.NewReader(raw))}
		out := make([]float32, 2*task.frames+2)
		out[len(out)-2] = 9
		n, err := s.Read(out)
		if calls != task.wantCalls || err != nil || n != 2*task.frames || s.pos != int64(task.frames) || out[n] != 9 {
			t.Fatalf("after %d complete frames: calls %d, samples %d, position %d, err %v", task.frames, calls, n, s.pos, err)
		}
		if calls > 0 && (inputBytes != uintptr(task.frames*4) || outputSamples != uintptr(n)) {
			t.Fatalf("native block included partial frame: bytes %d, samples %d", inputBytes, outputSamples)
		}
		if accept {
			if out[0] != 3 {
				t.Fatal("native output was discarded despite a successful result")
			}
			continue
		}
		for i := 0; i < n; i += 2 {
			if out[i] != 0.5 || out[i+1] != -0.5 {
				t.Fatalf("fallback frame %d: %g, %g", i/2, out[i], out[i+1])
			}
		}
		if n, err = s.Read(out); n != 0 || err != io.EOF {
			t.Fatalf("read past truncated block: %d, %v", n, err)
		}
	}
}
