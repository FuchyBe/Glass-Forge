package kbd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"glassforge/internal/keyfile"
)

const testRoot = "../../testdata/users/nic"

// loadKeyFile reads the tester's key file or skips the test.
func loadKeyFile(t *testing.T) *keyfile.File {
	t.Helper()
	kf, err := keyfile.ReadFile(filepath.Join(testRoot, "BMS - Auto.key"))
	if err != nil {
		t.Skipf("tester key file not available: %v", err)
	}
	return kf
}

// callbacks lists the real BMS callbacks bound to the key (third-party
// SimDoNothing reference lines are not callbacks).
func callbacks(kf *keyfile.File, k Key) []string {
	var out []string
	for _, l := range kf.KeyLines(k.Scan, k.Mods) {
		if l.Callback != "SimDoNothing" {
			out = append(out, l.Callback)
		}
	}
	return out
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("tester file not available: %v", err)
	}
	return b
}

func join(s []string) string { return strings.Join(s, ",") }
