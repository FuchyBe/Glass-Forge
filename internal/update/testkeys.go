package update

import "testing"

// TrustKeysForTesting replaces the trusted public keys (hex) by keys until
// the end of the test t, so that tests of other packages can sign their
// manifests with a test key. It panics outside a test binary.
func TrustKeysForTesting(t interface{ Cleanup(func()) }, keys ...string) {
	if !testing.Testing() {
		panic("update.TrustKeysForTesting outside tests")
	}
	old := trustedKeys
	trustedKeys = append([]string(nil), keys...)
	t.Cleanup(func() { trustedKeys = old })
}
