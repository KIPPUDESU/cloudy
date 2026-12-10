package player

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"slices"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

func checkEdgeValue(t *testing.T, got, want float64) {
	t.Helper()
	if got == want || math.IsNaN(got) && math.IsNaN(want) {
		return
	}
	if math.IsInf(want, 0) || !(math.Abs(got-want) <= 1e-10*max(1, math.Abs(want))) {
		t.Fatalf("edge value %g, want %g", got, want)
	}
}

// Complete windows accumulate over earlier windows, and a rejected window still produces the Go result.
func TestRustEdgeAccumulation(t *testing.T) {
	useTestRustAudio(t)
	m, ref := newEdgeMeter(16000, 0), newEdgeMeter(16000, 0)
	m.acc = m.acc[:keySize]
	ref.acc = m.acc
	for _, hz := range []float64{110, 660, 4800} {
		for i := range m.acc {
			m.acc[i] = float32(.25 * math.Sin(2*math.Pi*hz*float64(i)/16000))
		}
		ref.measureGo()
		if !m.measureNative() {
			t.Fatal("rejected a complete window")
		}
		for i, want := range ref.chroma {
			checkEdgeValue(t, m.chroma[i], want)
		}
		for i, want := range ref.energy {
			checkEdgeValue(t, m.energy[i], want)
		}
	}
	beforeChroma, beforeEnergy := m.chroma, m.energy
	m.acc[keySize-1] = float32(math.NaN())
	if m.measureNative() || m.chroma != beforeChroma || m.energy != beforeEnergy {
		t.Fatal("a rejected window changed the previous sums")
	}
	ref.measureGo()
	m.measure()
	for i, want := range ref.chroma {
		checkEdgeValue(t, m.chroma[i], want)
	}
	for i, want := range ref.energy {
		checkEdgeValue(t, m.energy[i], want)
	}
}

// The start and end scanners hear the same keys, band balance and join points as the Go implementation.
func TestRustEdgeStartAndEnd(t *testing.T) {
	useTestRustAudio(t)
	fn := nativeEdge.Load()
	if fn == 0 {
		t.Fatal("missing bundled smart mix edge function")
	}
	const rate, seconds = 12000, 52
	wav := wavFile(2, 16, false, false, rate)
	dataAt := bytes.Index(wav, []byte("data")) + 8
	pcm := make([]byte, rate*seconds*4)
	major := chord(131, 262, 330, 392)
	minor := chord(110, 220, 262, 330)
	for second := 1; second < seconds-2; second++ {
		notes, amp := major, .7
		if second >= 20 {
			notes = minor
		}
		if second == 1 || second == seconds-3 {
			amp *= .02 // A quiet entry and tail, still above the silence threshold.
		}
		for i := range rate {
			phase := float64(i) / rate
			v := notes(phase)
			offset := (second*rate + i) * 4
			binary.LittleEndian.PutUint16(pcm[offset:], uint16(int16(32767*amp*v)))
			binary.LittleEndian.PutUint16(pcm[offset+2:], uint16(int16(32767*amp*(v+.09*math.Sin(2*math.Pi*5000*phase)))))
		}
	}
	// Only count calls from this file. Mark one window in each of its two disjoint scans.
	const tag = 17243
	for _, frame := range []int{8 * keySize, (seconds-30)*rate + 8*keySize} {
		for i, v := range []int16{tag, -tag, tag} {
			binary.LittleEndian.PutUint16(pcm[4*(frame+i):], uint16(v))
			binary.LittleEndian.PutUint16(pcm[4*(frame+i)+2:], uint16(v))
		}
	}
	wav = append(wav[:dataAt], pcm...)
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	binary.LittleEndian.PutUint32(wav[dataAt-4:], uint32(len(pcm)))
	var calls atomic.Int64
	probe := purego.NewCallback(func(mono *float32, win *float64, classes, bands *int8, scratch *complex128, chroma, energy *float64) uint32 {
		status, _, _ := purego.SyscallN(fn, uintptr(unsafe.Pointer(mono)), uintptr(unsafe.Pointer(win)), uintptr(unsafe.Pointer(classes)), uintptr(unsafe.Pointer(bands)), uintptr(unsafe.Pointer(scratch)), uintptr(unsafe.Pointer(chroma)), uintptr(unsafe.Pointer(energy)))
		head := unsafe.Slice(mono, 3)
		if uint32(status) == 1 && head[0] == tag/32768.0 && head[1] == -head[0] && head[2] == head[0] {
			calls.Add(1)
		}
		return uint32(status)
	})
	t.Cleanup(func() { nativeEdge.Store(fn) })
	scan := func(symbol uintptr) (songStart, songEnd) {
		nativeEdge.Store(symbol)
		s := openWAVFile(t, wav)
		ctx := context.Background()
		n := preload{s: s, starting: ctx, started: make(chan struct{}), audio: make(chan struct{})}
		n.track.Duration = seconds * 1000
		close(n.audio)
		n.measureStart(nil, nil)
		if !n.startOK || symbol != 0 && calls.Load() != 1 {
			t.Fatalf("start: measured %t, accepted tagged windows %d", n.startOK, calls.Load())
		}
		end, _, ok := measureEnd(ctx, s, nil, false)
		if !ok || symbol != 0 && calls.Load() != 2 {
			t.Fatalf("end: measured %t, accepted tagged windows %d", ok, calls.Load())
		}
		return n.start, end
	}
	wantStart, wantEnd := scan(0)
	start, end := scan(probe)
	if start.lead != time.Second || start.rise != time.Second || start.hot || !end.hot ||
		end.quiet != 49*time.Second || end.end != 50*time.Second || end.length != seconds*time.Second {
		t.Fatalf("start lead %v rise %v hot %t; end quiet %v sound %v length %v hot %t", start.lead, start.rise, start.hot, end.quiet, end.end, end.length, end.hot)
	}
	if start.edge.key != 0 || !start.edge.major || end.edge.key != 9 || end.edge.major {
		t.Fatalf("start key %d major=%t; end key %d major=%t", start.edge.key, start.edge.major, end.edge.key, end.edge.major)
	}
	for _, pair := range [][2]edge{{start.edge, wantStart.edge}, {end.edge, wantEnd.edge}} {
		got, want := pair[0], pair[1]
		if got.key != want.key || got.major != want.major || got.bar != want.bar || !slices.Equal(got.beats, want.beats) {
			t.Fatal("different key, bar or beats")
		}
		checkEdgeValue(t, got.keyConf, want.keyConf)
		for i, v := range want.tone {
			checkEdgeValue(t, got.tone[i], v)
		}
	}
	if got, want := chooseStyle(end, start, true), chooseStyle(wantEnd, wantStart, true); got.style != want.style || got.key != want.key {
		t.Fatalf("style/key %v/%v, want %v/%v", got.style, got.key, want.style, want.key)
	}
}
