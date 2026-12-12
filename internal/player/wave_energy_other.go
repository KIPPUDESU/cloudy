//go:build !darwin

package player

type waveEnergyCall struct{}

func (*waveEnergy) addNative([]float32, int) bool { return false }
