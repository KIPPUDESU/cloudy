//go:build !darwin

package netease

func LoadNativeEAPI(string) error                     { return nil }
func nativeEAPIEncrypt(string, []byte) (string, bool) { return "", false }
