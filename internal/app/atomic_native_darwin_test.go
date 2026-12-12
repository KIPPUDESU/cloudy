//go:build darwin

package app

import (
	"os"
	"path/filepath"
	"testing"
)

// Native storage writes the complete file and leaves no temporary part behind.
func TestNativeAtomicWrite(t *testing.T) {
	resources := os.Getenv("CLOUDY_TEST_AUDIO_RESOURCES")
	if resources == "" {
		t.Skip("set CLOUDY_TEST_AUDIO_RESOURCES to staged resources")
	}
	old := nativeStorage.Swap(0)
	t.Cleanup(func() { nativeStorage.Store(old) })
	if err := loadNativeStorage(resources); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "state.json")
	if err := writeFileAtomic(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("got %q", got)
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Fatalf("temporary file remains: %v", err)
	}
}
