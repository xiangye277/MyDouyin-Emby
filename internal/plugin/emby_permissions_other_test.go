//go:build !windows

package plugin

import (
	"os"
	"testing"
)

func assertEmbyPrivateFile(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatalf("Emby secret file mode = %v, want a regular 0600 file", info.Mode())
	}
}
