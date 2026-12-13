//go:build !darwin

package player

type waveEnergy struct {
	sum float64
}

type waveEnergyCall struct{}

func (*waveEnergy) addNative([]float32, int) bool { return false }
