//go:build darwin

package netease

import (
	"encoding/json"
	"os"
	"testing"
)

// Rust EAPI encryption matches the Go AES-ECB envelope byte for byte.
func TestNativeEAPIEncryptMatchesGo(t *testing.T) {
	resources := os.Getenv("CLOUDY_TEST_NETEASE_RESOURCES")
	if resources == "" {
		t.Skip("set CLOUDY_TEST_NETEASE_RESOURCES to staged resources")
	}
	old := nativeEAPI.Swap(0)
	t.Cleanup(func() { nativeEAPI.Store(old) })
	if err := LoadNativeEAPI(resources); err != nil {
		t.Fatal(err)
	}
	path := "/api/test"
	data := map[string]any{"hello": "世界", "n": 42}
	text, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	want, ok := nativeEAPIEncrypt(path, text)
	if !ok {
		t.Fatal("native symbol unavailable")
	}
	old = nativeEAPI.Swap(0)
	got, err := eapiEncrypt(path, data)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("native and Go EAPI differ")
	}
	nativeEAPI.Store(old)
}
