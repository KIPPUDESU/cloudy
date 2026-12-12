package player

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	"netease-music-mygo/internal/native"
	"netease-music-mygo/internal/resample"
)

// Each stream reuses the seven ABI arguments just as it reuses its raw sample buffer.
type pcmCall [7]uintptr

var nativeAudio atomic.Uintptr

// LoadNativeAudio loads the PCM converter and any available audio processing functions.
func LoadNativeAudio(resources string) error {
	handle, err := native.OpenLibrary(resources, "libcloudy_audio.dylib")
	if err != nil {
		return err
	}
	pcm, err := purego.Dlsym(handle, "cloudy_audio_pcm_v1")
	if err != nil {
		purego.Dlclose(handle)
		return err
	}
	// Older audio libraries may provide only a subset of the audio processing functions.
	spectrum, _ := purego.Dlsym(handle, "cloudy_audio_spectrum_1024_v1")
	stereo, _ := purego.Dlsym(handle, "cloudy_audio_stereo_1024_v1")
	chroma, _ := purego.Dlsym(handle, "cloudy_audio_chroma_4096_v1")
	kweight, _ := purego.Dlsym(handle, "cloudy_audio_kweight_v1")
	stretchMatch, _ := purego.Dlsym(handle, "cloudy_audio_stretch_match_v1")
	edge, _ := purego.Dlsym(handle, "cloudy_audio_edge_4096_v1")
	resample.Register(handle)
	wave, _ := purego.Dlsym(handle, "cloudy_audio_wave_energy_v1")
	nativeWaveEnergy.Store(wave)
	registerNativeBiquad(handle)
	registerNativeGain(handle)
	nativeEdge.Store(edge)
	nativeStretchMatch.Store(stretchMatch)
	nativeKWeight.Store(kweight)
	nativeChroma.Store(chroma)
	nativeStereo.Store(stereo)
	nativeSpectrum.Store(spectrum)
	nativeAudio.Store(pcm)
	return nil
}

func (s *wavStream) decodePCMNative(raw []byte, out []float32) bool {
	pcm := nativeAudio.Load()
	if pcm == 0 {
		return false
	}
	var flags uintptr
	if s.float {
		flags |= 1
	}
	if s.bigEndian {
		flags |= 2
	}
	if s.signed8 {
		flags |= 4
	}
	// The ABI takes plain addresses. Pin both slices while the arguments
	// live in the stream's reusable array, including across the native call.
	var pin runtime.Pinner
	pin.Pin(unsafe.SliceData(raw))
	pin.Pin(unsafe.SliceData(out))
	defer pin.Unpin()
	s.pcm = pcmCall{
		uintptr(unsafe.Pointer(unsafe.SliceData(raw))), uintptr(len(raw)),
		uintptr(unsafe.Pointer(unsafe.SliceData(out))), uintptr(len(out)),
		uintptr(s.channels), uintptr(s.bits), flags,
	}
	status, _, _ := purego.SyscallN(pcm, s.pcm[:]...)
	s.pcm[0], s.pcm[2] = 0, 0
	return uint32(status) == 1
}
