package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"testing"
	"time"
	"unsafe"
)

// A stereo excerpt reaches the detector as mono at 16 kHz and stops at the requested episode time.
func TestTranscribeResampledExcerpt(t *testing.T) {
	const rate = 48000
	pcm := make([]byte, 4*rate)
	for i := range rate {
		v := int16(12000 * math.Sin(2*math.Pi*440*float64(i)/rate))
		right := v
		if i < rate/4 {
			right = -v
		}
		binary.LittleEndian.PutUint16(pcm[4*i:], uint16(v))
		binary.LittleEndian.PutUint16(pcm[4*i+2:], uint16(right))
	}
	src := &wavSource{r: bytes.NewReader(pcm), rate: rate, ch: 2}
	old := sherpa
	t.Cleanup(func() { sherpa = old })
	var mono []float32
	sherpa.vadAccept = func(_ uintptr, x *float32, n int32) {
		mono = append(mono, unsafe.Slice(x, n)...)
	}
	sherpa.vadEmpty = func(uintptr) int32 { return 1 }
	sherpa.vadDetected = func(uintptr) int32 { return 0 }
	sherpa.vadReset = func(uintptr) {}
	sherpa.vadFlush = func(uintptr) {}
	from := 20 * time.Minute
	until := from + 750*time.Millisecond
	var heard time.Duration
	if err := new(Recognizer).Transcribe(context.Background(), src, from, until,
		func(Segment) { t.Fatal("a silent detector returned a segment") },
		func(pos time.Duration) { heard = pos }); err != nil {
		t.Fatal(err)
	}
	if len(mono) != 3*SampleRate/4 || heard != until {
		t.Fatalf("detector got %d samples, heard to %v; want %d, %v", len(mono), heard, 3*SampleRate/4, until)
	}
	for i, v := range mono[:SampleRate/4-32] {
		if v != 0 {
			t.Fatalf("opposite-phase channels at %d mixed to %g", i, v)
		}
	}
	for i := SampleRate/4 + 32; i < len(mono); i++ {
		want := (12000.0 / 32768) * math.Sin(2*math.Pi*440*float64(i)/SampleRate)
		if math.Abs(float64(mono[i])-want) > 0.0001 {
			t.Fatalf("detector sample %d = %g, want %.6f", i, mono[i], want)
		}
	}
}
