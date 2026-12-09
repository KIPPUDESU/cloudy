package player

import (
	"fmt"
	"testing"
)

// Compare both converters on the same buffers, including the native call.
func BenchmarkPCM(b *testing.B) {
	useTestRustAudio(b)
	for _, tc := range []struct {
		name   string
		format wavFormat
	}{
		{"WAV16Stereo", wavFormat{channels: 2, bits: 16}},
		{"AIFF24Stereo", wavFormat{channels: 2, bits: 24, bigEndian: true, signed8: true}},
		{"WAV8Mono", wavFormat{channels: 1, bits: 8}},
		{"Float32Stereo", wavFormat{channels: 2, bits: 32, float: true}},
	} {
		s := &wavStream{wavFormat: tc.format}
		s.align = s.channels * s.bits / 8
		for _, frames := range []int{8, 16, 32, 64, 256, 1024} {
			raw := make([]byte, frames*s.align)
			out := make([]float32, frames*2)
			for i := range raw {
				raw[i] = byte(i)
			}
			name := fmt.Sprintf("%s/%d", tc.name, frames)
			b.Run(name+"/Go", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					s.decodePCMGo(raw, out)
				}
			})
			b.Run(name+"/Rust", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if !s.decodePCMNative(raw, out) {
						b.Fatal("native converter rejected block")
					}
				}
			})
		}
	}
}
